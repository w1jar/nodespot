package node

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Listen: a tap on what the node hears, for the browser (docs/API.md "Listen
// in the browser"). The engine publishes the audio that goes to the radio
// (network RX after gain and AGC, tones and the ID) and the radio's own
// conditioned RX; the audio socket (listensock.go) relays it to the web
// server. The audio loop only ever does non-blocking sends.

const (
	// MaxListeners bounds the audio connections open at once.
	MaxListeners = 4
	// listenQueue is how many frames a listener may fall behind (one second)
	// before frames are dropped for it.
	listenQueue = 50
	// listenStall is how many frames in a row may be dropped before the
	// listener is disconnected (two seconds).
	listenStall = 100
)

// ListenFrame is one 20 ms frame of what the node hears. Slot is 1 or 2 on a
// two-slot radio when the audio belongs to one, else 0.
type ListenFrame struct {
	Slot uint8
	PCM  audio.Frame
	// Wide is the same audio at 48 kHz, when it came that way (docs/OPUS.md);
	// the listeners share it.
	Wide *audio.Wide
}

// Listener receives the tap's frames on C. Done is closed when the hub drops
// it for being too slow or when it is closed.
type Listener struct {
	C    chan ListenFrame
	Done chan struct{}

	hub     *ListenHub
	dropped int // frames dropped in a row (under hub.mu)
	once    sync.Once
}

// Close removes the listener from the hub.
func (l *Listener) Close() { l.hub.remove(l) }

// ListenHub fans the tap out to its listeners. The zero value is ready to
// use.
type ListenHub struct {
	n   atomic.Int32 // listeners, so an idle node pays one atomic load
	mu  sync.Mutex
	ls  map[*Listener]struct{}
	max int // 0: MaxListeners
	// tap, when set, sees every frame given to Publish (the debug capture,
	// listenwav.go); it must never block.
	tap atomic.Pointer[func(int, *audio.Frame)]

	// emph is on when the frames given to Publish get the two-way radio
	// pre-emphasis (the engine sets it for an MMDVM hat and with no radio, where
	// Listen's audio is flat; an analog radio's Step audio carries it already).
	// emu guards em,
	// the filter of each tag (its memory is per stream) and emAt, when each
	// tag last got a frame: a gap ends the stream and clears the memory, so
	// one call does not bleed into the next.
	emph atomic.Bool
	emu  sync.Mutex
	em   map[int]*audio.Emphasis
	emAt map[int]time.Time
}

// listenEmphGap is the silence on a tag after which its next frame starts a
// new stream (a call ends; the listeners are fed one frame per 20 ms while
// anything plays).
const listenEmphGap = 200 * time.Millisecond

// SetEmphasis turns the pre-emphasis of Publish on or off.
func (h *ListenHub) SetEmphasis(on bool) {
	if h.emph.Swap(on) != on {
		h.ResetEmphasis(-1)
	}
}

// Emphasised reports whether Publish adds the pre-emphasis.
func (h *ListenHub) Emphasised() bool { return h.emph.Load() }

// ResetEmphasis clears the emphasis memory of tag, or of every tag when tag
// is negative: a call began or ended.
func (h *ListenHub) ResetEmphasis(tag int) {
	h.emu.Lock()
	defer h.emu.Unlock()
	for t, e := range h.em {
		if tag < 0 || t == tag {
			e.Reset()
		}
	}
}

// emphasise runs the pre-emphasis of tag over f.
func (h *ListenHub) emphasise(tag int, f *audio.Frame) {
	now := time.Now()
	h.emu.Lock()
	defer h.emu.Unlock()
	if h.em == nil {
		h.em, h.emAt = map[int]*audio.Emphasis{}, map[int]time.Time{}
	}
	e := h.em[tag]
	if e == nil {
		e = audio.NewPreemphasisNode()
		h.em[tag] = e
	} else if now.Sub(h.emAt[tag]) > listenEmphGap {
		e.Reset()
	}
	h.emAt[tag] = now
	e.Process(f)
}

// Active reports whether anybody listens.
func (h *ListenHub) Active() bool { return h.n.Load() > 0 }

// Add registers a listener, or returns false when the limit is reached.
func (h *ListenHub) Add() (*Listener, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	limit := h.max
	if limit <= 0 {
		limit = MaxListeners
	}
	if len(h.ls) >= limit {
		return nil, false
	}
	if h.ls == nil {
		h.ls = map[*Listener]struct{}{}
	}
	l := &Listener{C: make(chan ListenFrame, listenQueue), Done: make(chan struct{}), hub: h}
	h.ls[l] = struct{}{}
	h.n.Store(int32(len(h.ls)))
	return l, true
}

func (h *ListenHub) remove(l *Listener) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(l)
}

func (h *ListenHub) removeLocked(l *Listener) {
	if _, ok := h.ls[l]; ok {
		delete(h.ls, l)
		h.n.Store(int32(len(h.ls)))
	}
	l.once.Do(func() { close(l.Done) })
}

// Publish hands a frame to every listener. It never blocks: a listener whose
// queue is full loses the frame, and one that keeps losing them is dropped.
func (h *ListenHub) Publish(slot int, f *audio.Frame) {
	h.publish(slot, f, nil, h.emph.Load())
}

// PublishWide is Publish for a frame that also came at 48 kHz (w, nil when it
// did not). w is not emphasised: it has its treble. emphasised says f
// already carries the pre-emphasis: it is never emphasised again.
func (h *ListenHub) PublishWide(slot int, f *audio.Frame, w *audio.Wide, emphasised bool) {
	h.publish(slot, f, w, !emphasised && h.emph.Load())
}

func (h *ListenHub) publish(slot int, f *audio.Frame, w *audio.Wide, emph bool) {
	if h.n.Load() == 0 {
		return
	}
	if emph {
		g := *f // the caller's frame stays as it is
		h.emphasise(slot, &g)
		f = &g
	}
	if t := h.tap.Load(); t != nil {
		(*t)(slot, f)
	}
	lf := ListenFrame{Slot: uint8(slot), PCM: *f, Wide: w}
	h.mu.Lock()
	defer h.mu.Unlock()
	for l := range h.ls {
		select {
		case l.C <- lf:
			l.dropped = 0
		default:
			if l.dropped++; l.dropped >= listenStall {
				h.removeLocked(l)
			}
		}
	}
}

// Listen returns the engine's tap.
func (e *Engine) Listen() *ListenHub { return &e.listen }

const (
	// listenGateDb is the level (RMS dBFS of the frame going in) under which
	// the listen AGC treats a frame as noise: it is not boosted, its gain
	// does not move, and the output fades to silence.
	listenGateDb = -50
	// listenMaxGainDb caps what the listen AGC may add.
	listenMaxGainDb = 12
)

// listenAGC levels what the browser hears. It works on copies only (never the
// audio that goes to the radio, the network or the meters), has a noise gate
// and a gain cap, and keeps its gain while gated, so silence does not wind it
// up.
type listenAGC struct {
	agc      *audio.AGC
	gate     float64 // 0..1: the fade of the last frame
	headroom float64 // dB: how far under its level the audio comes in
	maxGain  float64 // dB
}

func newListenAGC() *listenAGC { return &listenAGC{agc: audio.NewAGC(), maxGain: listenMaxGainDb} }

// Reset starts a new call.
func (l *listenAGC) Reset() { l.agc.Reset(); l.gate = 0 }

// GainDb is the AGC's gain.
func (l *listenAGC) GainDb() float64 { return l.agc.GainDb() }

// levelDb is the level of f, as if it came in without the headroom.
func (l *listenAGC) levelDb(f *audio.Frame) float64 {
	var sum float64
	for _, v := range f {
		x := float64(v) / 32768
		sum += x * x
	}
	return 20*math.Log10(math.Sqrt(sum/audio.FrameSamples)+1e-9) + l.headroom
}

// Process levels f in place.
func (l *listenAGC) Process(f *audio.Frame) {
	db := l.levelDb(f)
	g1 := 1.0
	if db >= listenGateDb {
		l.agc.Process(f, audio.AGCParams{TargetDb: audio.DefaultTargetDb, MaxGainDb: l.maxGain, HeadroomDb: l.headroom})
	} else if g1 = l.gate * 0.5; g1 < 0.01 { // gated: the gain stays, the sound fades out
		g1 = 0
	}
	if l.gate == 1 && g1 == 1 {
		return
	}
	g0 := l.gate
	for i := range f {
		g := g0 + (g1-g0)*float64(i+1)/float64(len(f))
		f[i] = int16(float64(f[i]) * g)
	}
	l.gate = g1
}
