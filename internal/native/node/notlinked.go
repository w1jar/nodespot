package node

import (
	"errors"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// A local transmission on an analog (sound-chip) radio or into a YSF hat while
// the active mode has nothing linked goes nowhere: neither radio says where its
// call is to go, and neither shows that it went nowhere. While it lasts the
// status carries RxNotLinked (the Dashboard's tile flashes), and after it the
// node says "Not linked, transmission was not sent" on the air, under the same
// setting as the mode names (the dial plan's Announce). Not on the other hats, whose radios send a talkgroup, and not
// with no mode active: that node is switched off.

// overMin is the shortest transmission that is answered: a key-up to open a
// repeater or to look at the tile is not.
const overMin = time.Second

// The announcement is said at most notLinkedMax times in a row. It starts
// again once something was linked or no such transmission came for
// notLinkedQuiet. Without this two nodes on one frequency would answer each
// other's announcement forever, and a node left on a busy frequency would
// answer everyone on it.
const (
	notLinkedMax   = 3
	notLinkedQuiet = time.Minute
)

// txLinker is a mode that can tell whether audio sent to it now goes
// anywhere (dv.Mode, AllStar, EchoLink). A mode that cannot (the Parrot, which
// links to nothing) always takes it.
type txLinker interface {
	TxLinked() bool
}

// txLinked reports whether audio sent to mode m now goes anywhere.
func txLinked(m mode.Mode) bool {
	r, ok := m.(txLinker)
	return !ok || r.TxLinked()
}

// rfOver is what is known of the local transmission in progress. Guarded by
// Engine.mu.
type rfOver struct {
	start  time.Time
	linked bool // it had somewhere to go, if only for a moment
	sound  bool // it had sound
	cmd    bool // a DTMF command was keyed in it
}

// notLinkedLimit counts the announcements said in a row. Guarded by Engine.mu.
type notLinkedLimit struct {
	n    int
	last time.Time // when the last transmission that went nowhere ended
}

// measuringRF reports whether the local transmission is for a measurement
// (the guided audio test or the receive auto-set), not for the network.
// Called with mu.
func (e *Engine) measuringRF() bool { return e.sx.tune != nil || e.sx.auto != nil }

// goesNowhere reports whether the local transmission, now being received for
// mode m, has nowhere to go. Called with mu, from the step.
func (e *Engine) goesNowhere(m mode.Mode) bool {
	if e.hatRadio() {
		return false
	}
	if txLinked(m) {
		e.sx.over.linked = true
		return false
	}
	return !e.measuringRF()
}

// setNotLinked sets the status's RxNotLinked and tells the watchers when it
// changes. Called with mu.
func (e *Engine) setNotLinked(on bool, now time.Time) {
	if on != e.sx.notLinked {
		e.sx.notLinked = on
		e.publishOn(EventNotLinked, on, now)
	}
}

// overEnd is the end of the local transmission into mode m (nil for none): it
// asks for the announcement when all of it went nowhere. Called with mu, from
// the step.
func (e *Engine) overEnd(now time.Time, m mode.Mode) {
	s := &e.sx
	o := s.over
	s.over = rfOver{}
	if o.linked {
		s.nlSaid = notLinkedLimit{}
		return
	}
	if m == nil || e.hatRadio() || e.measuringRF() || o.cmd || !o.sound || now.Sub(o.start) < overMin {
		return
	}
	if !e.mayNotLinked(now) {
		return
	}
	// Off the step: the clip is read from disk, and speak takes mu.
	name := e.activeNameLocked()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.sayNotLinked(name, m)
	}()
}

// sayNotLinked says that a transmission into mode m (named name) went nowhere:
// "Not linked, last node 2 0 0 1" when m remembers whom it heard last, and
// then the call hang of that node or talkgroup starts, so that the next keyup
// goes to it: the operator has heard where. Else the plain sentence.
func (e *Engine) sayNotLinked(name string, m mode.Mode) {
	if h, ok := m.(mode.LastHearer); ok {
		if t := h.LastHeard(); t != nil {
			if w := lastHeardWords(name, t); w != nil {
				e.speakThen("not linked", w, nil, func() { h.OfferHang(*t) })
				return
			}
		}
	}
	e.speak("not linked", []string{prompts.WordNotLinked}, nil)
}

// lastHeardWords is "Not linked, last node 2 0 0 1" for target t of mode name,
// nil when t cannot be said.
func lastHeardWords(name string, t *mode.Target) []string {
	w := LinkWords(name, t)
	if len(w) == 0 || w[0] != prompts.WordLinkedTo {
		return nil
	}
	return append([]string{prompts.WordNotLinkedLast}, w[1:]...)
}

// mayNotLinked reports whether the announcement may be said for a transmission
// that ended now, and counts it. Called with mu.
func (e *Engine) mayNotLinked(now time.Time) bool {
	l := &e.sx.nlSaid
	if now.Sub(l.last) >= notLinkedQuiet {
		l.n = 0
	}
	l.last = now
	if l.n >= notLinkedMax {
		return false
	}
	if l.n++; l.n == notLinkedMax {
		e.log.Info("announce: not linked: said often enough, silent until something is linked or the frequency is quiet for a minute")
	}
	return true
}

// ---- on a YSF hat ----

// notLinkedCall is the caller of the announcement on a YSF hat, which the
// radio may show: a YSF callsign has ten characters.
const notLinkedCall = "NOT LINKED"

// hatOver is the radio's transmission on a YSF hat as the step last saw it.
// Guarded by Engine.hatMu.
type hatOver struct {
	n     uint64    // rf.Over.N
	ended bool      // its end was dealt with
	in    *instance // the active mode when it began
	link  string    // what was linked then (linkUp)
}

// linkUp names what in is connected to now, "" for nothing.
func linkUp(in *instance) string {
	if in == nil {
		return ""
	}
	if st := in.m.Status(); st.Target != nil && st.State == mode.StateConnected {
		return st.Target.ID
	}
	return ""
}

// stepHatOver follows the radio's transmissions on a YSF hat and asks for the
// announcement after one that went nowhere. Called with hatMu, without mu.
func (e *Engine) stepHatOver(o rf.Over, now time.Time) {
	h := &e.hat.over
	if o.N == 0 {
		return
	}
	if o.N != h.n {
		in := e.activeInstance()
		*h = hatOver{n: o.N, in: in, link: linkUp(in)}
	}
	if o.On || h.ended {
		return
	}
	h.ended = true
	if o.Sent {
		e.mu.Lock()
		e.sx.nlSaid = notLinkedLimit{}
		e.mu.Unlock()
		return
	}
	if !o.Unlinked || o.Talk < overMin {
		return
	}
	e.mu.Lock()
	ok := e.mayNotLinked(now)
	e.mu.Unlock()
	if !ok {
		return
	}
	was := *h
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.sayNotLinkedHat(was)
	}()
}

// sayNotLinkedHat says that the transmission "was" went nowhere, unless the radio has
// transmitted again or something was linked since: it is no longer news then,
// and would be taken for the answer to that.
func (e *Engine) sayNotLinkedHat(was hatOver) {
	const name = "not linked"
	ann, ok := e.o.RF.(announcer)
	if !ok || !e.announceOn() {
		return
	}
	tokens := []string{prompts.WordNotLinked}
	frames := prompts.Compose(tokens...)
	if len(frames) == 0 {
		return
	}
	if h := e.annTokens; h != nil {
		h(tokens)
	}
	old := func() bool {
		if rs, ok := e.o.RF.(rfStatuser); ok {
			if st := rs.Status(); len(st) > 0 && st[len(st)-1].Over.N != was.n {
				return true
			}
		}
		in := e.activeInstance()
		now := linkUp(in)
		return in != was.in || now != "" && now != was.link
	}
	slots := e.o.RF.Slots()
	a := rf.Announcement{Slot: slots[len(slots)-1], Call: notLinkedCall}
	silent, err := 0, error(nil)
	if a.Frames, silent, err = e.hatEncode(e.ctx, a.Slot, frames); err != nil {
		if e.ctx.Err() == nil {
			e.log.Info("announce: not played: "+err.Error(), "mode", name)
		}
		return
	}
	err = e.sendAnnounce(ann, name, a, silent, old)
	if err != nil && !errors.Is(err, rf.ErrNoticeBusy) && e.ctx.Err() == nil {
		e.log.Info("announce: not played: "+err.Error(), "mode", name)
	}
}
