package node

import "time"

// Debug lines that tell the causes of choppy Listen audio apart (nothing is
// logged below debug level, and nothing for a call nobody listened to).
//
//	listen: decode trouble  slot call heard failed timeouts why backlogMax cut
//	    a frame of a listened call did not decode; at most one line per call
//	    every listenLogEvery
//	listen: backlog cut     slot cut cutTotal kept
//	    the pacer cut a backlog (see listenpace.go); at most one line per slot
//	    every listenLogEvery
//	listen: call            slot call mode from heard unheard failed timeouts lost
//	                        pushed backlogMax cut released dropped discarded forgot
//	    one line when a call that was listened to ends. from is the talker;
//	    heard the frames decoded, unheard those of them decoded while nobody
//	    listened (not given to the pacer), lost the network frames the meter
//	    had no room for (a filled or silent frame keeps their place). The rest is the
//	    slot's pacer since the last call line of the slot: pushed the frames
//	    handed to it, released those given to the listeners, dropped those
//	    discarded in step with the radio side (the leveler's, the
//	    prebuffer's), cut those cut from a backlog, discarded those thrown away
//	    with no word from the radio side (the call ended first, or the last
//	    listener left), forgot the radio side's words no frame came for

// listenLogEvery is the shortest time between two lines of one kind for one
// call (or slot).
const listenLogEvery = 10 * time.Second

// listenStats is what the listeners got of one call (the worker only).
type listenStats struct {
	heard    int // frames decoded
	unheard  int // of those, the frames decoded while nobody listened (not handed to the pacer)
	failed   int // frames that did not decode while someone listened
	timeouts int // of those, the vocoder's timeouts
	logAt    time.Time
}

// listenTag is the slot tag of the listeners' frames (see Engine.listenTagOf):
// the slot only for a call on a per-timeslot tile, else 0. The listen AGC and
// the follow state stay keyed by the real slot.
func (m *hatMeter) listenTag(slot int) int { return m.e.listenTagOf(slot) }

// listenMiss notes a frame of c that did not decode, while someone listens.
func (m *hatMeter) listenMiss(c *hatCall, now time.Time) {
	if !c.net || !m.e.listen.Active() {
		return
	}
	c.lst.failed++
	if m.decWhy == "timeout" {
		c.lst.timeouts++
	}
	if now.Sub(c.lst.logAt) < listenLogEvery {
		return
	}
	c.lst.logAt = now
	peak, cut := m.pace.peek(m.listenTag(c.slot))
	m.e.log.Debug("listen: decode trouble", "slot", c.slot, "call", c.call, "heard", c.lst.heard,
		"failed", c.lst.failed, "timeouts", c.lst.timeouts, "why", m.decWhy, "backlogMax", peak, "cut", cut)
}

// listenEnd logs the end of a call that was listened to.
func (m *hatMeter) listenEnd(c *hatCall) {
	m.pace.end(m.listenTag(c.slot), c.call)
	if c.lst.heard == 0 && c.lst.failed == 0 {
		return
	}
	tag := m.listenTag(c.slot)
	st := m.pace.take(tag)
	m.e.log.Debug("listen: call", "slot", c.slot, "call", c.call, "mode", c.mode, "from", c.from, "heard", c.lst.heard,
		"unheard", c.lst.unheard, "failed", c.lst.failed, "timeouts", c.lst.timeouts, "lost", m.netLost.Load()-c.lost0,
		"pushed", st.pushed, "backlogMax", st.peak, "cut", st.cut, "released", st.released, "dropped", st.dropped,
		"discarded", st.discarded, "forgot", st.forgot)
}
