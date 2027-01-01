// SPDX-License-Identifier: GPL-3.0-or-later

package dv

import (
	"math"
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// quality is the counters behind NetQuality.
type quality struct {
	counted                                    atomic.Bool
	frames, lost, filled, stale, jumps, bitErr atomic.Uint64
	decoded                                    atomic.Uint64 // frames decoded for the radio
}

// Decoded is how many received frames have been decoded for the radio.
func (m *Mode) Decoded() uint64 { return m.qual.decoded.Load() }

// count notes a received voice frame.
func (q *quality) count(f *network.VoiceFrame) {
	if f.Fill {
		return
	}
	q.frames.Add(1)
	p := f.Pkt
	if p == nil {
		return
	}
	q.counted.Store(true)
	q.lost.Add(uint64(p.Lost))
	q.bitErr.Add(uint64(p.BitErrs))
	if p.Stale {
		q.stale.Add(1)
	}
	if p.Jump {
		q.jumps.Add(1)
	}
}

// NetQuality implements mode.NetQualityer.
func (m *Mode) NetQuality() mode.NetQuality {
	q := &m.qual
	return mode.NetQuality{Counted: q.counted.Load(), Frames: q.frames.Load(), Lost: q.lost.Load(),
		Filled: q.filled.Load(), Stale: q.stale.Load(), Jumps: q.jumps.Load(), BitErrs: q.bitErr.Load()}
}

// holdLevel is how many decoded frames wait for the radio when a packet
// comes in, averaged over a call's packets.
type holdLevel struct {
	n   int
	avg float64
}

func (h *holdLevel) add(q int) {
	h.n++
	h.avg += (float64(q) - h.avg) / float64(min(h.n, 4))
}

// fillLost makes up frames for the packets lost just before j, so that the
// voice after them keeps its place and the frames held against jitter do not
// shrink with every packet lost. When the radio has run out meanwhile, it
// gives no more than are missing from what is held: for the rest of the hole
// the radio has already played something (the engine's own fill), and more
// would only add delay.
func (m *Mode) fillLost(j job, fill *audio.Concealer, h *holdLevel) {
	q := len(m.Recv())
	lost := j.pkt.LostFrames
	if lost == 0 {
		h.add(q)
		return
	}
	n := lost
	if q == 0 || j.pkt.Guess {
		n = min(int(math.Round(h.avg))-q, lost)
	}
	if n <= 0 || !m.rxPlays(j) {
		return
	}
	for i := range lost {
		var f audio.Frame
		fill.Missing(&f)
		if i >= lost-n {
			m.Deliver(f)
		}
	}
	m.qual.filled.Add(uint64(n))
}
