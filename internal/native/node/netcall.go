// SPDX-License-Identifier: GPL-3.0-or-later

package node

import (
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// netCall sums up a network call the sound-chip radio plays, for one log line
// at its end: what could be heard as a click, and where it came from.
type netCall struct {
	m      mode.Mode // nil: no call
	name   string
	start  time.Time
	played int // frames of the call that went out
	// late is the ticks with no frame to play in the middle of the call, run
	// those since the last frame played (at a call's end they are no hole).
	late, run int
	q0        mode.NetQuality
	xruns0    uint64
}

// netCallTick follows the call on m: talking says it goes on, got that a
// frame of it is played on this tick, late that one should have been. Called
// with mu.
func (e *Engine) netCallTick(now time.Time, m mode.Mode, talking, got, late bool) {
	c := &e.sx.call
	if c.m != nil && (c.m != m || !talking) {
		e.netCallEnd(now)
	}
	if !talking {
		return
	}
	if c.m == nil {
		*c = netCall{m: m, name: e.activeNameLocked(), start: now, q0: netQuality(m), xruns0: e.playXruns()}
	}
	switch {
	case got:
		c.played++
		c.late += c.run
		c.run = 0
	case late:
		c.run++
	}
}

// netCallEnd writes the line of the call that ended. Only a mode that counts
// its network's voice has one.
func (e *Engine) netCallEnd(now time.Time) {
	c := e.sx.call
	e.sx.call = netCall{}
	if _, ok := c.m.(mode.NetQualityer); !ok || c.played == 0 {
		return
	}
	q := netQuality(c.m)
	args := []any{"mode", c.name, "seconds", int(now.Sub(c.start).Seconds()), "frames", q.Frames - c.q0.Frames,
		"played", c.played, "late", c.late, "underruns", e.playXruns() - c.xruns0}
	if q.Counted {
		args = append(args, "lost_packets", q.Lost-c.q0.Lost, "filled", q.Filled-c.q0.Filled,
			"out_of_order", q.Stale-c.q0.Stale, "voice_jumps", q.Jumps-c.q0.Jumps, "bit_errors", q.BitErrs-c.q0.BitErrs)
	}
	e.log.Info("network call audio", args...)
}

func netQuality(m mode.Mode) (q mode.NetQuality) {
	if n, ok := m.(mode.NetQualityer); ok {
		q = n.NetQuality()
	}
	return q
}

// playXruns is how often the sound chip ran out of audio while it played.
func (e *Engine) playXruns() uint64 {
	if x, ok := e.o.Radio.(radio.PlayXrunner); ok {
		return x.PlayXruns()
	}
	return 0
}
