package mode

import (
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// WideMode is a mode whose link can carry audio at 48 kHz (AllStar with Opus,
// docs/OPUS.md). Its 8 kHz side (Send, Recv) works as in any mode; a frame
// received comes from Recv or from RecvWide, never from both.
type WideMode interface {
	// SetWide says whether the node takes RecvWide. While it does not, all
	// received audio comes from Recv.
	SetWide(on bool)
	RecvWide() <-chan audio.Wide
	// WideTx reports whether the link keeps the full bandwidth of SendWide
	// now. SendWide works without it too: the mode then sends 8 kHz.
	WideTx() bool
	SendWide(w audio.Wide)
}

// WideRecv is the receive side of a WideMode, to embed in one that embeds
// Base.
type WideRecv struct {
	on   atomic.Bool
	ch   chan audio.Wide
	down *audio.Down // DeliverWide's
}

// InitWide prepares the receive side.
func (r *WideRecv) InitWide() {
	r.ch, r.down = make(chan audio.Wide, RecvBuffer), audio.NewDown()
}

// SetWide implements WideMode.
func (r *WideRecv) SetWide(on bool) {
	if r.on.Swap(on) == on || !on {
		return
	}
	for { // what was left from the last time
		select {
		case <-r.ch:
		default:
			return
		}
	}
}

// RecvWide implements WideMode.
func (r *WideRecv) RecvWide() <-chan audio.Wide { return r.ch }

// DeliverWide queues one received frame for the node, on RecvWide or at 8 kHz
// on b's Recv, as Base.Deliver does. One goroutine calls it at a time.
func (r *WideRecv) DeliverWide(b *Base, w audio.Wide) {
	switch {
	case !r.on.Load():
		b.Deliver(r.down.Frame(&w))
	case !b.muted.Load():
		pushOldest(r.ch, w, &b.overflow)
	}
}

// pushOldest queues v on c, dropping (and counting) the oldest entry when c is
// full.
func pushOldest[T any](c chan T, v T, dropped *atomic.Uint64) {
	select {
	case c <- v:
		return
	default:
	}
	select {
	case <-c:
		dropped.Add(1)
	default:
	}
	select {
	case c <- v:
	default:
		dropped.Add(1)
	}
}
