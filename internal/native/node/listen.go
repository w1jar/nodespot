package node

import (
	"sync"
	"sync/atomic"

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
	if h.n.Load() == 0 {
		return
	}
	lf := ListenFrame{Slot: uint8(slot), PCM: *f}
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
