package node

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// "Now calling" follows the air. A network call shows as talking (Status,
// NowCalling, the talk events the panel's strip and Last heard fold) while
// its audio is on the node's radio, not while the network sends it:
//
//   - On a hat that relays the active mode (rf.Endpoint.SetAirHandler), from
//     when its first burst is on the air until its terminator has played out
//     of the hat's buffer (rf.AirOn, rf.AirOff). A call queued behind another
//     on the same slot shows once the first has finished. A call that never
//     reaches the air (the slot was busy) is listed as heard; one with no
//     speech at all (the speech gate never opened) is listed as heard with
//     "no audio" (mode.Heard.NoAudio).
//   - On a sound-chip radio, while the transmitter is keyed (PTT).
//   - Otherwise (no radio carries the mode) as the network sends it.
//
// The network's own talk events of the active mode (Talker.Via "") go to the
// air view instead of the last-heard list and the event stream; RF and local
// talkers pass as before. The air view keeps its own lock and never calls the
// engine's or the endpoint's: the endpoint calls it with its lock held.

// airGov says what decides when the active mode's network calls are on the air.
type airGov int

const (
	airNone airGov = iota // nothing: the network's timing
	airHat                // the hat's air reports
	airPTT                // the sound-chip radio's PTT
)

// The air view's timing.
const (
	// airFlushHat is how long a network call that ended without reaching the
	// hat's air may wait for it (it may be queued behind another call) before
	// it is listed as heard.
	airFlushHat = time.Minute
	// airFlushPTT is the same for a sound-chip radio, and airPTTLate how long
	// after its end a call still counts as on the air when the PTT keys.
	airFlushPTT = 5 * time.Second
	airPTTLate  = 3 * time.Second
	// airStuck ends a call still shown on the air this long after the
	// network ended it (an air report that never came).
	airStuck = time.Minute
	// airClaim is how long an entry made from an air report waits for the
	// network's own talk event of the same call (its name and place).
	airClaim = 30 * time.Second
)

// airSource is the RF endpoint's air reporting (*rf.Endpoint).
type airSource interface {
	SetAirHandler(func(rf.AirEvent))
	ReportsAir() bool
}

// airCall is one network call of the active mode.
type airCall struct {
	mode    string
	t       mode.Talker // as the network reported it (Since: its start)
	slot    int         // the last-heard slot key (1 or 2, or -1)
	ended   time.Time   // the network ended it (zero while it sends)
	netEnd  bool        // the network's talk event ended it
	aired   bool        // on the air now, or was
	airAt   time.Time   // when it went on the air
	done    bool        // finished: listed, nothing more to do
	doneAt  time.Time   //
	hdr     uint64      // the network call id, from the air report (0 until one)
	fromAir bool        // made from an air report before the network's talk event
	resumed bool        // the network keyed it again while it was on the air
	cut     bool        // ended by a move of the link while the hat still plays it out
}

// airView holds the active mode's network calls until they are on the air.
type airView struct {
	e       *Engine
	mu      sync.Mutex
	calls   []*airCall
	perSlot map[string]bool // modes whose talk events carry a slot key
	once    sync.Once
}

func (e *Engine) initAir() {
	e.air = &airView{e: e, perSlot: map[string]bool{}}
	if src, ok := e.o.RF.(airSource); ok && src.ReportsAir() {
		e.airRF = true
		src.SetAirHandler(e.air.onAir)
	}
}

// startAir starts the air view's housekeeping.
func (e *Engine) startAir() {
	e.air.once.Do(func() {
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-e.ctx.Done():
					return
				case <-t.C:
					e.air.tick(e.now())
				}
			}
		}()
	})
}

// airGovOfLocked is what decides the air of mode in's network calls: nothing
// for a mode the node's radio never plays (offRadio), whose calls show as the
// network times them, else airGovLocked. In Split each slot's mode
// has its own answer. Called with mu.
func (e *Engine) airGovOfLocked(in *instance) airGov {
	if e.offRadio(in) {
		return airNone
	}
	return e.airGovLocked()
}

// airGovLocked is what decides the air of the active mode's network calls.
// Called with mu.
func (e *Engine) airGovLocked() airGov {
	switch {
	case e.active == nil && e.active1 == nil:
		return airNone
	case e.airLinked.Load():
		return airHat
	case e.running.Load() && e.o.RF == nil && radio.Canonical(radio.Preset(e.cfg.Station.Radio.Preset)) != radio.PresetMMDVM && !e.o.RadioAbsent:
		return airPTT
	}
	return airNone
}

func sameTalker(a, b mode.Talker) bool {
	return a.Callsign == b.Callsign && a.ID == b.ID
}

// take hands the air view a talk event of the active mode m (slot: its
// last-heard slot key). It reports whether the view took it: a network
// talker's start while gov is not airNone, or the end of one it holds.
// keyed is whether the sound-chip radio's PTT is keyed now.
func (v *airView) take(m string, slot int, ev mode.Event, gov airGov, keyed bool, now time.Time) bool {
	if ev.Talker == nil || ev.Talker.Via != "" {
		return false
	}
	switch ev.Kind {
	case mode.EventTalkStart:
		if gov == airNone {
			return false
		}
		v.netStart(m, slot, *ev.Talker, gov, keyed, now)
		return true
	case mode.EventTalkEnd:
		return v.netEnd(m, slot, *ev.Talker, ev.At)
	}
	return false
}

// netStart records a network talker of mode m.
func (v *airView) netStart(m string, slot int, t mode.Talker, gov airGov, keyed bool, now time.Time) {
	if t.Since.IsZero() {
		t.Since = now
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if slot > 0 {
		v.perSlot[m] = true
	}
	for _, c := range v.calls {
		if c.done || c.mode != m || c.netEnd || c.slot != slot || !sameTalker(c.t, t) {
			continue
		}
		if c.fromAir {
			break
		}
		// The same talker again: details that arrived late.
		v.update(c, t)
		return
	}
	// A call an air report announced first.
	for _, c := range v.calls {
		if c.fromAir && c.mode == m && (c.t.Slot == 0 || t.Slot == 0 || c.t.Slot == t.Slot) && now.Sub(c.t.Since) < airClaim && (matchHdr(c.t, t) || nameless(m, c.t)) {
			if nameless(m, c.t) {
				c.t.Target = t.Target // the header's talkgroup is the radio's, not the node
			}
			c.fromAir = false
			c.slot = slot
			if !c.done {
				v.update(c, t)
			}
			return
		}
	}
	// The same talker keying again while the call is still on the air: the
	// network paused briefly (an AllStar unkey after half a second of
	// silence) and the radio carried on in the same transmission, so no new
	// AirOn will come. The call goes on; if the radio does end the
	// transmission, its AirOff hands the talker to the next one.
	for _, c := range v.calls {
		if c.aired && !c.done && c.netEnd && !c.fromAir && c.mode == m && c.slot == slot && sameTalker(c.t, t) {
			c.netEnd, c.ended, c.resumed = false, time.Time{}, true
			v.update(c, t)
			return
		}
	}
	// Another AllStar talker keying while the last call is still on the
	// air: the link moved to another node and the hat carries on in the
	// same transmission, so no AirOn comes for it. The new talker takes
	// the transmission over (and, like a resumed call, hands over to the
	// next one if the hat ends it while the network still sends).
	if m == mode.AllStar && gov == airHat {
		for _, c := range v.calls {
			if (c.aired && !c.done && c.netEnd || c.cut) && !c.fromAir && c.mode == m && c.slot == slot {
				n := &airCall{mode: m, t: t, slot: slot, hdr: c.hdr, resumed: true}
				v.calls = append(v.calls, n)
				if c.cut {
					c.cut = false
				} else {
					v.end(c, now)
				}
				v.start(n, now)
				return
			}
		}
	}
	c := &airCall{mode: m, t: t, slot: slot}
	v.calls = append(v.calls, c)
	if gov == airPTT && keyed {
		v.endSlotLocked(m, slot, c, now)
		v.start(c, now)
	}
}

// retarget records that the AllStar link of mode m moved to node id. The
// calls of other nodes that the network has ended are over for the view at
// once, though the hat may still play their last second out: they would
// otherwise show as the new node's talker. Each remembers its transmission
// (cut), which a talker of the new node takes over (netStart).
func (v *airView) retarget(m, id string, now time.Time) {
	if m != mode.AllStar {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.calls {
		if c.aired && !c.done && c.netEnd && !c.fromAir && c.mode == m && c.t.Target != id {
			v.end(c, now)
			c.cut = true
		}
	}
}

// stopped records that mode m was stopped: its calls are over, and neither
// the network's end of them nor, for one that has not played, an air report
// comes any more. One on the air ends, one that waits is only listed.
func (v *airView) stopped(m string, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.calls {
		switch {
		case c.mode != m || c.done:
		case c.aired:
			v.end(c, now)
		default:
			v.heard(c, false, now)
		}
	}
	v.calls = slices.DeleteFunc(v.calls, func(c *airCall) bool { return c.mode == m })
}

// matchHdr reports whether the talker a made from an air report is the
// network's talker b.
func matchHdr(a, b mode.Talker) bool {
	if a.ID != 0 && a.ID == b.ID {
		return true
	}
	return a.Callsign != "" && strings.EqualFold(a.Callsign, b.Callsign)
}

// nameless reports whether a, made from an air report of mode m, names no
// one: an AllStar call whose audio reached the radio before the node's
// keyup (the radio header then carries no callsign). The next AllStar
// talker claims it.
func nameless(m string, a mode.Talker) bool { return m == mode.AllStar && a.Callsign == "" }

// update fills in late details of c's talker and, on the air, shows them.
func (v *airView) update(c *airCall, t mode.Talker) {
	if t.Name != "" {
		c.t.Name = t.Name
	}
	if t.Place != "" {
		c.t.Place = t.Place
	}
	if c.t.Callsign == "" {
		c.t.Callsign = t.Callsign
	}
	if t.Target != "" {
		// The network's target is the current one: a call that carries on
		// across a relink (two linked reflectors) is now on the new one.
		c.t.Target = t.Target
	}
	if c.aired && !c.done {
		at := c.t
		at.Since = c.airAt
		v.e.heard.update(c.mode, c.airAt, at)
		v.publishTalk(mode.EventTalkStart, c, c.airAt)
	}
}

// netEnd records that the network ended talker t of mode m, and reports
// whether the view holds that call.
func (v *airView) netEnd(m string, slot int, t mode.Talker, at time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.calls {
		if c.mode == m && !c.netEnd && !c.fromAir && sameTalker(c.t, t) && (slot < 0 || c.slot == slot) {
			c.netEnd = true
			if !c.done {
				c.ended = at
			}
			return true
		}
	}
	// A call the air report announced and the network's start never
	// claimed: still on the air, so the end waits for AirOff and is not
	// passed on to end the talker early.
	for _, c := range v.calls {
		if c.fromAir && c.aired && !c.done && c.mode == m && matchHdr(c.t, t) && (slot < 0 || c.slot < 0 || c.slot == slot) {
			c.ended = at
			return true
		}
	}
	return false
}

// onAir is the endpoint's air handler.
func (v *airView) onAir(ev rf.AirEvent) {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch ev.Kind {
	case rf.AirOn:
		c := v.match(ev)
		c.hdr = ev.Hdr.Call
		v.endSlotLocked(c.mode, c.slot, c, ev.At)
		v.start(c, ev.At)
	case rf.AirOff:
		for _, c := range v.calls {
			if c.cut && c.hdr == ev.Hdr.Call && c.mode == ev.Mode {
				c.cut = false // the transmission it was cut from is over
			}
			if c.aired && !c.done && c.hdr == ev.Hdr.Call && c.mode == ev.Mode {
				v.end(c, ev.At)
				if c.resumed && !c.netEnd {
					// The network still sends the call it resumed: the
					// radio's next transmission carries it.
					c.netEnd = true
					v.calls = append(v.calls, &airCall{mode: c.mode, t: c.t, slot: c.slot})
				}
			}
		}
	case rf.AirSilent, rf.AirSkip:
		c := v.match(ev)
		if c.ended.IsZero() {
			c.ended = ev.At
		}
		v.heard(c, ev.Kind == rf.AirSilent, ev.At)
	}
}

// match is the call of an air report that is not on the air yet: the oldest
// of its mode and slot with its caller, else the oldest of its mode and
// slot, else a new one made from the report's header. Called with mu.
func (v *airView) match(ev rf.AirEvent) *airCall {
	var first, same *airCall
	call := ev.Hdr.Callsign()
	for _, c := range v.calls {
		if c.done || c.aired || c.fromAir || c.mode != ev.Mode || c.t.Slot != 0 && c.t.Slot != ev.Slot {
			continue
		}
		if first == nil {
			first = c
		}
		if same == nil && (ev.Hdr.SrcID != 0 && c.t.ID == ev.Hdr.SrcID || call != "" && strings.EqualFold(c.t.Callsign, call)) {
			same = c
		}
	}
	if same != nil {
		return same
	}
	if first != nil {
		return first
	}
	slot := -1
	if v.perSlot[ev.Mode] {
		slot = ev.Slot
	}
	c := &airCall{mode: ev.Mode, slot: slot, fromAir: true, t: talkerOf(ev.Hdr, ev.Slot, ev.At)}
	v.calls = append(v.calls, c)
	return c
}

// talkerOf is the talker of a call header, for a call the network's talk
// event has not named yet.
func talkerOf(h network.CallHeader, slot int, at time.Time) mode.Talker {
	t := mode.Talker{Callsign: h.Callsign(), ID: h.SrcID, Slot: slot, Since: at}
	switch {
	case h.Room != "":
		t.Target = h.Room
	case h.TG != 0:
		t.Target = strconv.FormatUint(uint64(h.TG), 10)
	}
	return t
}

// endSlotLocked ends the call on the air on slot of mode m other than keep
// (a new call on the slot follows it).
func (v *airView) endSlotLocked(m string, slot int, keep *airCall, at time.Time) {
	for _, c := range v.calls {
		if c != keep && c.aired && !c.done && c.mode == m && c.slot == slot {
			v.end(c, at)
		}
	}
}

// start puts c on the air at at. Called with mu.
func (v *airView) start(c *airCall, at time.Time) {
	c.aired, c.airAt = true, at
	t := c.t
	t.Since = at
	v.e.heard.startSlot(c.mode, c.slot, t)
	v.publishTalk(mode.EventTalkStart, c, at)
}

// end takes c off the air at at. Called with mu.
func (v *airView) end(c *airCall, at time.Time) {
	c.done, c.doneAt = true, at
	v.e.heard.endAt(c.mode, c.airAt, at)
	v.publishTalk(mode.EventTalkEnd, c, at)
	if c.hdr != 0 {
		// The call hang runs from the end of what the radio played, not
		// from the network's end of the call (dv.Mode.CallAired). Not
		// under the endpoint's and the view's locks.
		go v.e.callAired(c.mode, c.hdr, at)
	}
}

// callAirer is a mode whose call hang follows the radio (dv.Mode).
type callAirer interface {
	CallAired(id uint64, at time.Time)
}

// callAired tells mode m that its call id finished playing on the radio.
func (e *Engine) callAired(m string, id uint64, at time.Time) {
	e.mu.Lock()
	in := e.modes[m]
	e.mu.Unlock()
	if in == nil {
		return
	}
	if a, ok := in.m.(callAirer); ok {
		a.CallAired(id, at)
	}
}

// heard lists c, which never reached the air, as heard (noAudio: it had no
// speech). Called with mu.
func (v *airView) heard(c *airCall, noAudio bool, at time.Time) {
	c.done, c.doneAt = true, at
	end := c.ended
	if end.IsZero() || end.Before(c.t.Since) {
		end = at
	}
	h := mode.Heard{
		Mode: c.mode, Callsign: c.t.Callsign, Name: c.t.Name, Place: c.t.Place, ID: c.t.ID,
		Target: c.t.Target, Slot: c.t.Slot, Start: c.t.Since, End: end, Duration: end.Sub(c.t.Since), NoAudio: noAudio,
	}
	v.e.heard.add(h)
	v.e.hub.publish(Event{Kind: EventHeard, At: at, Heard: &h})
}

func (v *airView) publishTalk(k mode.EventKind, c *airCall, at time.Time) {
	t := c.t
	t.Since = c.airAt
	ev := mode.Event{Kind: k, Mode: c.mode, At: at, Talker: &t}
	v.e.hub.publish(Event{Kind: EventMode, At: at, Mode: &ev})
}

// ptt is the sound-chip radio's PTT: keyed, one waiting network call of the
// active mode m is on the air (keyedLocked), and calls that ended before it
// without keying the transmitter are only listed; unkeyed, none is.
// It governs the air only when the sound chip does (gov is airPTT): on a
// hat node the engine's own PTT follows the network's audio and unkeys when
// the network ends the call, while the hat still plays it out; there only
// the hat's AirOff ends a call. Called with the engine's mu (gov is
// airGovLocked).
func (v *airView) ptt(on bool, m string, gov airGov, now time.Time) {
	if gov != airPTT {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	var onAir *airCall // the one call the transmitter carries
	if on {
		onAir = v.keyedLocked(m, now)
	}
	for _, c := range v.calls {
		switch {
		case c.done:
		case c == onAir:
			v.start(c, now)
		case onAir != nil && !c.aired && c.mode == m && !c.ended.IsZero():
			v.heard(c, false, now) // over before the transmitter keyed for onAir
		case !on && c.aired:
			v.end(c, now)
		}
	}
}

// keyedLocked is the waiting call of mode m that a keying transmitter
// carries: the newest one still sending, else the newest that ended less
// than airPTTLate ago (its audio plays late); nil when there is none.
func (v *airView) keyedLocked(m string, now time.Time) *airCall {
	var sending, late *airCall
	for _, c := range v.calls {
		switch {
		case c.done || c.aired || c.mode != m:
		case c.ended.IsZero():
			sending = c
		case now.Sub(c.ended) < airPTTLate:
			late = c
		}
	}
	if sending != nil {
		return sending
	}
	return late
}

// tick lists the calls that never reached the air, ends the ones whose end
// never came, and forgets finished ones.
func (v *airView) tick(now time.Time) {
	v.e.mu.Lock()
	gov := v.e.airGovLocked()
	v.e.mu.Unlock()
	flush := airFlushHat
	if gov != airHat {
		flush = airFlushPTT
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.calls {
		switch {
		case c.done:
		case !c.aired && !c.ended.IsZero() && now.Sub(c.ended) >= flush:
			v.heard(c, false, now)
		case c.aired && !c.ended.IsZero() && now.Sub(c.ended) >= airStuck:
			v.end(c, now)
		case c.fromAir && c.aired && gov == airNone:
			v.end(c, now)
		}
	}
	v.calls = slices.DeleteFunc(v.calls, func(c *airCall) bool {
		// Kept until the network's end of the call, which is the view's.
		return c.done && (c.netEnd || c.fromAir) && now.Sub(c.doneAt) >= airClaim || c.done && now.Sub(c.doneAt) >= time.Hour
	})
}

// onAirTalkers is who of mode m is on the air now, ordered by slot.
func (v *airView) onAirTalkers(m string) []mode.Talker {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []mode.Talker
	for _, c := range v.calls {
		if c.mode == m && c.aired && !c.done {
			t := c.t
			t.Since = c.airAt
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b mode.Talker) int { return a.Slot - b.Slot })
	return out
}

// holds reports whether the view holds a call of mode m that is not finished.
func (v *airView) holds(m string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.calls {
		if c.mode == m && !c.done {
			return true
		}
	}
	return false
}

// apply makes the talkers of st (mode m's status) follow the air: the
// network's talkers are replaced by the calls on the air.
func (v *airView) apply(m string, gov airGov, st *mode.Status) {
	if gov == airNone && !v.holds(m) {
		return
	}
	air := v.onAirTalkers(m)
	isNet := func(t *mode.Talker) bool { return t != nil && t.Via == "" }
	for i := range st.Slots {
		if isNet(st.Slots[i].Talker) {
			st.Slots[i].Talker = nil
		}
		if st.Slots[i].Talker == nil {
			for _, t := range air {
				if t.Slot == st.Slots[i].Slot {
					c := t
					st.Slots[i].Talker = &c
				}
			}
		}
	}
	var all []mode.Talker
	for _, t := range st.Talkers {
		if !isNet(&t) {
			all = append(all, t)
		}
	}
	if st.Talker != nil && !isNet(st.Talker) && !slices.ContainsFunc(all, func(t mode.Talker) bool { return sameTalker(t, *st.Talker) && t.Slot == st.Talker.Slot }) {
		all = append(all, *st.Talker)
	}
	all = append(all, air...)
	slices.SortStableFunc(all, func(a, b mode.Talker) int { return a.Slot - b.Slot })
	st.Talker = nil
	for i := range all {
		if st.Talker == nil || all[i].Since.After(st.Talker.Since) {
			c := all[i]
			st.Talker = &c
		}
	}
	st.Talkers = nil
	if len(all) > 1 {
		st.Talkers = all
	}
}
