package rf

import (
	"log/slog"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// ParrotConfig configures a Parrot.
type ParrotConfig struct {
	// Mode is the Parrot (echo test) mode the radio reaches. Its audio path
	// is not used: the Parrot carries the radio's frames itself.
	Mode mode.Mode
	// MaxFrames caps one recording; frames after the cap are not recorded
	// (the echo test's MaxFrames).
	MaxFrames int
	// Delay is the pause between the end of the radio's call and the playback.
	Delay time.Duration
	// StationID is the source ID of the playback: the node's own DMR ID, as
	// for any network call it transmits on the hat (0: the radio's ID). It
	// may equal the radio's: the Parrot is exempt from the loop guard.
	StationID uint32
	// Callsign is the name of the playback in the heard list.
	Callsign string
	// Tick is the playback interval (default audio.FrameDuration, the DMR
	// frame rate). A negative Tick runs no goroutine: the caller calls Step.
	Tick   time.Duration
	Now    func() time.Time
	Logger *slog.Logger
}

type parrotPhase int

const (
	parrotIdle parrotPhase = iota
	parrotRecording
	parrotWaiting
	parrotPlaying
)

// Parrot makes the Parrot usable from a DMR radio with no vocoder. It is a
// mode.FrameMode of codec AMBE, like Bridge: the RF endpoint links it to a
// slot, hands it the radio's call, and takes the playback from RecvFrames.
//
// A radio call is recorded as it comes: its header and AMBE frames, in order.
// After the call ends and Delay has passed, the same frames are played back
// at the frame rate as a DMR call to the same talkgroup on the same slot,
// from StationID. The recording is capped at MaxFrames.
//
// A key-up while the playback runs is ignored (the call is consumed). A
// key-up while the recording waits for its delay replaces it, as the analog
// Parrot does.
//
// The mode.Mode methods (Name, Status, Connect...) are the mode's own.
type Parrot struct {
	mode.Mode
	c   ParrotConfig
	log *slog.Logger
	out chan mode.FrameEvent

	mu     sync.Mutex
	on     bool
	ph     parrotPhase
	hdr    network.CallHeader
	rec    [][]byte
	endAt  time.Time
	pos    int
	start  time.Time // the playback's first frame is due here
	call   uint64
	ids    uint64
	capped bool
	stop   chan struct{}
	done   chan struct{}
}

var _ mode.FrameMode = (*Parrot)(nil)

// NewParrot returns the Parrot of c.
func NewParrot(c ParrotConfig) *Parrot {
	if c.Tick == 0 {
		c.Tick = audio.FrameDuration
	}
	if c.MaxFrames <= 0 {
		c.MaxFrames = 3000
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	return &Parrot{Mode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512)}
}

// LoopGuardExempt is true: the playback is not a loop, whatever ID it carries.
func (p *Parrot) LoopGuardExempt() bool { return true }

// FrameCodec is AMBE+2: what the radio carries.
func (p *Parrot) FrameCodec() (network.Codec, bool) { return network.CodecAMBE, true }

// RecvFrames carries the playback as a DMR call.
func (p *Parrot) RecvFrames() <-chan mode.FrameEvent { return p.out }

// SetFrames starts the Parrot (on) or stops it, dropping any recording.
func (p *Parrot) SetFrames(on bool) {
	p.mu.Lock()
	if p.on == on {
		p.mu.Unlock()
		return
	}
	p.on = on
	if !on {
		stop, done := p.stop, p.done
		p.stop, p.done = nil, nil
		p.resetLocked()
		p.mu.Unlock()
		if stop != nil {
			close(stop)
			<-done
		}
		return
	}
	p.resetLocked()
	drain(p.out)
	if p.c.Tick > 0 {
		p.stop, p.done = make(chan struct{}), make(chan struct{})
		go p.run(p.stop, p.done, p.c.Tick)
	}
	p.mu.Unlock()
}

func (p *Parrot) resetLocked() {
	p.ph, p.rec, p.pos, p.call, p.capped = parrotIdle, nil, 0, 0, false
}

func (p *Parrot) run(stop, done chan struct{}, d time.Duration) {
	defer close(done)
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			p.Step(p.c.Now())
		}
	}
}

// SendHeader starts recording the radio's call, replacing one that waits for
// its playback. While the playback runs the call is consumed and not recorded.
func (p *Parrot) SendHeader(h network.CallHeader) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on {
		return mode.ErrCallConsumed
	}
	if p.ph == parrotPlaying {
		p.log.Info("rf: RF call not recorded: the Parrot is playing back", "src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	p.ph, p.hdr, p.rec, p.capped = parrotRecording, h, nil, false
	return nil
}

// SendFrame records one AMBE frame of the radio's call. It never blocks.
func (p *Parrot) SendFrame(f network.VoiceFrame) error {
	if len(f.Data) != dmr.AMBELen {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ph != parrotRecording {
		return nil
	}
	if len(p.rec) >= p.c.MaxFrames {
		if !p.capped {
			p.capped = true
			p.log.Info("rf: the Parrot recording is full: the rest of the call is not recorded", "frames", p.c.MaxFrames)
		}
		return nil
	}
	p.rec = append(p.rec, append([]byte(nil), f.Data...))
	return nil
}

// EndFrames ends the recording; the playback follows after the delay.
func (p *Parrot) EndFrames() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ph != parrotRecording {
		return nil
	}
	if len(p.rec) == 0 {
		p.ph = parrotIdle
		return nil
	}
	p.ph, p.endAt = parrotWaiting, p.c.Now()
	return nil
}

// Step moves the Parrot on at now: it starts the playback once the delay has
// passed, and sends the frames that are due, one per frame time. The ticker
// calls it every Tick.
func (p *Parrot) Step(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on {
		return
	}
	if p.ph == parrotWaiting && !now.Before(p.endAt.Add(p.c.Delay)) {
		p.ids++
		p.call = p.ids
		p.ph, p.pos, p.start = parrotPlaying, 0, now
		h := p.hdr
		h.Call, h.Src = p.call, p.c.Callsign
		if p.c.StationID != 0 {
			h.SrcID = p.c.StationID // else the radio's own ID stays
		}
		p.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: p.call, Header: h})
	}
	if p.ph != parrotPlaying {
		return
	}
	due := int(now.Sub(p.start)/audio.FrameDuration) + 1
	for p.pos < len(p.rec) && p.pos < due && len(p.out) < cap(p.out)-1 {
		p.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: p.call,
			Frame: network.VoiceFrame{Call: p.call, Codec: network.CodecAMBE, Data: p.rec[p.pos]}})
		p.pos++
	}
	if p.pos >= len(p.rec) {
		p.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: p.call})
		p.resetLocked()
	}
}

// push queues ev for the endpoint; it never blocks.
func (p *Parrot) push(ev mode.FrameEvent) {
	select {
	case p.out <- ev:
	default:
		p.log.Warn("rf: Parrot queue full, an event was lost", "kind", ev.Kind)
	}
}
