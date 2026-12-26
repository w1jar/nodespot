package dv

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

// The timeslot arbitration of the Homebrew modes with statics (DMR+,
// BrandMeister over Homebrew and TGIF; docs/DMR_STATICS.md). The network plays
// one call per slot at a time, keeps the slot for the talkgroup heard last
// during the call hang, and plays only the tuned talkgroup while one is
// tuned. The mode adds the end of a tune (holdForLocked):
//
//   - A tune held by voice (voiceHoldLocked: a static talkgroup on
//     BrandMeister over Homebrew or DMR+) lasts the mode's Tune hold
//     (KeyTuneHold, minutes) after the tune, the last keyup or the last call
//     with speech on it (a kerchunk does not count), so a net you only listen
//     to keeps it. When it lapses the slot plays every talkgroup again.
//     Nothing is sent.
//   - A dynamic talkgroup on BrandMeister over Homebrew or DMR+ lasts
//     TuneHold after the tune or the last keyup only: the master drops it
//     then, whatever is heard.
//   - A TGIF tune never lapses: it lasts until it is changed, released (the
//     X) or unlinked (TG 4000), as TGIF keeps the link.
//
// A keyup with no talkgroup and nothing tuned goes to the call hang's
// talkgroup, else to the slot's only static (onlyStaticLocked).

// DefaultTuneHold is how long a dynamic tune lasts without a keyup
// (Options.TuneHold).
const DefaultTuneHold = 15 * time.Minute

// NoTuneNote is the note of a keyup with no talkgroup to go to: nothing
// tuned, no call hang and not exactly one static.
const NoTuneNote = "Tune a talkgroup to talk"

// arbitrates reports whether the mode's network arbitrates its timeslots.
func (m *Mode) arbitrates() bool {
	return m.cfg.Mode == ctl.ModeDMR || m.cfg.Mode == ctl.ModeTGIF
}

// dynamicTunes reports whether a tune is a dynamic talkgroup the master
// drops after a while (BrandMeister over Homebrew and DMR+, ctl.ModeDMR).
// TGIF keeps a link until it is changed or unlinked, with no timeout: its
// tune comes back on activation like the other modes' targets.
//
// An IPSC3 tune does not lapse either: its link drops after seconds, and the
// client links it again at the next key-up (ipsc3.go).
func (m *Mode) dynamicTunes() bool { return m.cfg.Mode == ctl.ModeDMR && !m.ipsc3 }

// StartsOpen is mode.OpenStarter: a mode with dynamic tunes starts with
// nothing tuned, as after a tune lapses.
func (m *Mode) StartsOpen() bool { return m.dynamicTunes() }

// holdLocked notes a tune or keyup on slot: its hold starts again now.
func (m *Mode) holdLocked(slot int) {
	m.held[m.rxKey(slot)] = m.Now()
}

// tunedKeyLocked reports whether index k (rxKey) has a tune.
func (m *Mode) tunedKeyLocked(k int) bool {
	_, ok := m.tuneKeyLocked(k)
	return ok
}

// tuneKeyLocked is the tune of index k (rxKey: 0 is the mode's one tune, 1
// and 2 a slot's), false when it has none.
func (m *Mode) tuneKeyLocked(k int) (ctl.Target, bool) {
	if k == 0 {
		if m.target == nil {
			return ctl.Target{}, false
		}
		return m.nt, true
	}
	st, ok := m.tunes[k]
	return st.nt, ok
}

// voiceHoldLocked reports whether the tune nt is held by voice: a group call
// to a talkgroup that is a known static on its slot (BrandMeister over
// Homebrew, with its profile read, and DMR+). A TGIF tune is not timed.
func (m *Mode) voiceHoldLocked(nt ctl.Target) bool {
	if nt.Private || nt.TG == 0 || m.cfg.Mode != ctl.ModeDMR {
		return false
	}
	return m.staticsLocked().Has(nt.Slot, nt.TG)
}

// voiceHold is how long a tune held by voice lasts with no keyup and no call
// with speech: Options.VoiceHold when set (< 0: forever), else the mode's
// Tune hold setting in minutes (0: forever).
func (m *Mode) voiceHold() time.Duration {
	if m.opt.VoiceHold != 0 {
		return m.opt.VoiceHold
	}
	return TuneHoldOf(m.s)
}

// holdForLocked is how long the tune nt lasts after its hold time (held);
// <= 0 when it never lapses.
func (m *Mode) holdForLocked(nt ctl.Target) time.Duration {
	if m.ipsc3 {
		return 0 // an IPSC3 tune never lapses: the server drops its links itself
	}
	if m.voiceHoldLocked(nt) {
		return m.voiceHold()
	}
	if m.dynamicTunes() {
		return m.opt.TuneHold
	}
	return 0
}

// minHold is the shortest hold any tune of the mode can have (0: none
// lapses), so housekeeping skips the statics check while no tune can be due.
func (m *Mode) minHold() time.Duration {
	if m.cfg.Mode != ctl.ModeDMR || m.ipsc3 {
		return 0
	}
	h := m.voiceHold()
	if d := m.opt.TuneHold; m.dynamicTunes() && d > 0 && (h <= 0 || d < h) {
		h = d
	}
	return h
}

// heardSpeech is told by the network n (network.SpeechTeller) that a group
// call with speech to tg on slot ended: when it is the tuned talkgroup there
// and that tune is held by voice, its hold starts again.
func (m *Mode) heardSpeech(n network.Network, slot int, tg uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n != n || !m.arbitrates() {
		return
	}
	if !m.muted {
		m.heard = heardLast{tg: tg, slot: slot, at: m.Now()}
	}
	k := m.rxKey(slot)
	nt, ok := m.tuneKeyLocked(k)
	if !ok || nt.TG != tg || !slotsMatch(nt.Slot, slot) || !m.voiceHoldLocked(nt) {
		return
	}
	m.held[k] = m.Now()
}

// heardLast is the last group call with speech, for LastHeard.
type heardLast struct {
	tg      uint32
	slot    int
	at      time.Time
	offered bool
}

// LastHeard implements mode.LastHearer: the talkgroup heard last while nothing
// is tuned. Nil with a tune per slot, whose radio (a hat) chooses the
// talkgroup itself.
func (m *Mode) LastHeard() *mode.Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.heard
	if !m.arbitrates() || m.perSlot || !m.loggedIn || m.target != nil || h.tg == 0 || h.offered ||
		m.Now().Sub(h.at) >= mode.LastHeardFor {
		return nil
	}
	return &mode.Target{ID: strconv.FormatUint(uint64(h.tg), 10)}
}

// OfferHang implements mode.LastHearer.
func (m *Mode) OfferHang(t mode.Target) {
	m.mu.Lock()
	h, n := m.heard, m.n
	hs, ok := n.(network.HangStarter)
	ok = ok && m.arbitrates() && !m.perSlot && m.loggedIn && m.target == nil && !m.muted && !h.offered &&
		t.ID == strconv.FormatUint(uint64(h.tg), 10) && hs.StartHang(h.slot, h.tg)
	if ok {
		m.heard.offered = true
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	st := m.Status()
	m.Emit(mode.Event{Kind: mode.EventState, State: st.State, Text: st.Detail}) // the hang shows
}

// lapsedLocked is housekeeping's check of the tunes: the indexes whose tune
// has outlasted its hold (holdForLocked) and is not in use now (no call
// received on it, no transmission). Their held time is cleared, so each is
// released once (releaseTune).
func (m *Mode) lapsedLocked(now time.Time) []int {
	if !m.arbitrates() || m.pending || !m.loggedIn || m.tx != 0 {
		return nil
	}
	if now.Sub(m.lapseAt) < time.Second {
		return nil // the statics are not parsed every tick
	}
	m.lapseAt = now
	least := m.minHold()
	if least <= 0 {
		return nil
	}
	var out []int
	for k := range m.held {
		if m.held[k].IsZero() || now.Sub(m.held[k]) < least {
			continue
		}
		nt, ok := m.tuneKeyLocked(k)
		if !ok {
			m.held[k] = time.Time{}
			continue
		}
		if hold := m.holdForLocked(nt); hold <= 0 || now.Sub(m.held[k]) < hold {
			continue
		}
		if m.rx[k].on {
			continue // after the call
		}
		m.held[k] = time.Time{}
		out = append(out, k)
	}
	return out
}

// releaseTune ends the lapsed tune of index k (rxKey: 0 is the mode's one
// tune, 1 and 2 a slot's) and the slot plays every talkgroup again. Nothing
// is sent to the master and the talkgroup is not treated as unlinked
// (network.Releaser): a static stays static, a dynamic is dropped by the
// master itself (a TGIF tune never lapses). The node is told as for an
// unlink from RF, quietly. A tune, keyup or call with speech since
// lapsedLocked keeps it.
func (m *Mode) releaseTune(k int) {
	m.mu.Lock()
	nt, ok := m.tuneKeyLocked(k)
	if !m.held[k].IsZero() || !ok {
		m.mu.Unlock()
		return
	}
	hold := m.holdForLocked(nt)
	why := "no keyup for " + fmtHold(hold)
	if m.voiceHoldLocked(nt) {
		why = "no voice for " + fmtHold(hold)
	}
	var gone mode.Target
	var rest *slotTune
	if k == 0 {
		gone = *m.target
		m.target, m.tunes, m.pending = nil, nil, false
	} else {
		gone = m.tunes[k].t
		delete(m.tunes, k)
		if st, ok := m.tunes[3-k]; ok {
			rest = &st
			rt := st.t
			m.target, m.nt = &rt, st.nt
			m.tuneSt, m.tuneGen = st.st, st.gen
		} else {
			m.target, m.tunes = nil, nil
		}
	}
	if r, ok := m.n.(network.Releaser); ok {
		_ = r.ReleaseSlot(context.Background(), k) // k 0: every target
	}
	m.mu.Unlock()
	m.env.Logger().Info(m.d.name+": tune ended, "+why, "tg", describe(gone))
	if rest != nil {
		rt := rest.t
		m.SetTarget(&rt)
		m.SetState(mode.StateConnected, m.describe(rt), "")
	} else {
		m.SetTarget(nil)
		m.SetState(mode.StateReady, "", "")
	}
	m.retuned(k, nil)
}

func fmtHold(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	return d.String()
}

// hangOf is the call hang a keyup on slot goes to: that slot's, or with a
// tune per slot and no slot named, the one of either slot with the most
// time left. tg is 0 for none.
func (m *Mode) hangOf(n network.Network, slot int) (tg uint32, tgSlot int) {
	h, ok := n.(network.Hanger)
	if !ok {
		return 0, 0
	}
	slots := []int{slot}
	if m.perSlot && slot != 1 && slot != 2 {
		slots = []int{1, 2}
	}
	var best time.Duration
	for _, s := range slots {
		if t, ts, left := h.HangTG(s); t != 0 && left > best {
			tg, tgSlot, best = t, ts, left
		}
	}
	return tg, tgSlot
}

// keyupTGLocked is the talkgroup a keyup on slot with nothing tuned goes to:
// the call hang's (hangOf), else the slot's only static (onlyStaticLocked).
// tg is 0 for none; static tells the second.
func (m *Mode) keyupTGLocked(n network.Network, slot int) (tg uint32, tgSlot int, static bool) {
	if tg, tgSlot = m.hangOf(n, slot); tg != 0 {
		return tg, tgSlot, false
	}
	tg, tgSlot = m.onlyStaticLocked(slot)
	return tg, tgSlot, tg != 0
}

// knownStaticsLocked are the statics a keyup can go to: TGIF's from its API
// (TGIFStatics; the network is not told them, so a TGIF tune still links by
// a kerchunk), else the mode's (staticsLocked).
func (m *Mode) knownStaticsLocked() network.Statics {
	if m.cfg.Mode == ctl.ModeTGIF {
		return m.tgifStatics
	}
	return m.staticsLocked()
}

// onlyStaticLocked is the static a keyup on slot with nothing tuned and no
// call hang goes to, when there is exactly one to choose: with a tune per
// slot, the one static of that slot (one without a slot counts on it), or
// with no slot named the one of both slots; else the one static talkgroup
// of the login, whatever its slot. tg is 0 when the statics are unknown,
// none or more than one.
func (m *Mode) onlyStaticLocked(slot int) (tg uint32, tgSlot int) {
	st := m.knownStaticsLocked()
	if !st.Known {
		return 0, 0
	}
	type cand struct {
		tg   uint32
		slot int
	}
	var found []cand
	add := func(c cand) {
		for _, f := range found {
			if f == c {
				return
			}
		}
		found = append(found, c)
	}
	for i, l := range st.Slot {
		for _, t := range l {
			if t == 0 {
				continue
			}
			switch {
			case !m.perSlot:
				add(cand{tg: t})
			case slot == 1 || slot == 2:
				if i == 0 || i == slot {
					add(cand{tg: t, slot: slot})
				}
			case i == 0:
				add(cand{tg: t, slot: 1})
				add(cand{tg: t, slot: 2})
			default:
				add(cand{tg: t, slot: i})
			}
		}
	}
	if len(found) != 1 {
		return 0, 0
	}
	return found[0].tg, found[0].slot
}

// TGIFStatics tells the TGIF mode the statics of its ID on TGIF, from the
// TGIF API (the node's TGIF card): with exactly one, a keyup with nothing
// tuned and no call hang goes to it (onlyStaticLocked). A slot other than 1
// or 2 counts on either. Other modes ignore it.
func (m *Mode) TGIFStatics(l []tgifapi.Membership) {
	if m.cfg.Mode != ctl.ModeTGIF {
		return
	}
	st := network.Statics{Known: true}
	for _, s := range l {
		k := s.Slot
		if k != 1 && k != 2 {
			k = 0
		}
		if s.Talkgroup > 0 {
			st.Slot[k] = append(st.Slot[k], uint32(s.Talkgroup))
		}
	}
	m.mu.Lock()
	m.tgifStatics = st
	m.mu.Unlock()
}

// HangTarget is the talkgroup a keyup on slot with nothing tuned goes to:
// while such a keyup tunes it, that talkgroup (untunedKeyUp), else the call
// hang's or the only static (keyupTGLocked), as a target (with its slot on a per-slot login), or nil
// when there is none or the mode does not arbitrate. The browser's
// push-to-talk asks it before it refuses a slot with nothing tuned, and while
// it transmits with nothing tuned yet; its audio tunes the talkgroup in
// SendSlot (untunedKeyUp), as a keyup from the radio does.
func (m *Mode) HangTarget(slot int) *mode.Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n == nil {
		return nil
	}
	return m.hangTargetLocked(m.n, slot)
}

// TxLinked reports whether audio sent now goes anywhere: a DMR network that is
// logged in has a talkgroup tuned, or one a keyup tunes (HangTarget); a
// reflector is linked. The node warns a local station when it does not.
func (m *Mode) TxLinked() bool {
	state := m.Base.Status().State
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.n == nil:
		return false
	case m.target == nil:
		return m.hangTargetLocked(m.n, 0) != nil
	case m.d.login:
		return !m.pending
	}
	return state == mode.StateConnected // the network refuses a call before
}

// hangTargetLocked is HangTarget on network n. Called with mu.
func (m *Mode) hangTargetLocked(n network.Network, slot int) *mode.Target {
	if !m.arbitrates() || !m.loggedIn || m.pending {
		return nil
	}
	if m.hangTuning && (!m.perSlot || slot != 1 && slot != 2 || m.hangTune.Slot == slot) {
		t := m.hangTune
		return &t
	}
	tg, tgSlot, _ := m.keyupTGLocked(n, slot)
	if tg == 0 {
		return nil
	}
	t := mode.Target{ID: strconv.FormatUint(uint64(tg), 10)}
	if m.perSlot {
		t.Slot = tgSlot
	}
	return &t
}

// untunedKeyUp is a keyup with nothing tuned to send it to (Send, SendSlot):
// during the call hang it tunes the talkgroup heard last, else the slot's
// only static (keyupTGLocked; in the background, the audio before the link
// is lost); with neither it shows NoTuneNote,
// once per transmission.
func (m *Mode) untunedKeyUp(slot int) {
	m.mu.Lock()
	n := m.n
	if n == nil || m.hangTuning || m.noTuneNoted || !m.arbitrates() || !m.loggedIn || m.pending {
		m.mu.Unlock()
		return
	}
	tg, tgSlot, static := m.keyupTGLocked(n, slot)
	if tg == 0 {
		m.noTuneNoted = true
		m.mu.Unlock()
		m.SetNote(NoTuneNote)
		return
	}
	t := mode.Target{ID: strconv.FormatUint(uint64(tg), 10)}
	rslot := 0
	if m.perSlot {
		t.Slot, rslot = tgSlot, tgSlot
	}
	m.hangTuning, m.hangTune = true, t
	m.mu.Unlock()
	go func() {
		defer func() {
			m.mu.Lock()
			m.hangTuning, m.hangTune = false, mode.Target{}
			m.mu.Unlock()
		}()
		how := "keyup during the call hang, tuned"
		if static {
			how = "keyup with nothing tuned, tuned the only static"
		}
		m.env.Logger().Info(m.d.name+": "+how, "to", describe(t))
		if err := m.Connect(context.Background(), t); err != nil {
			m.env.Logger().Info(m.d.name+": tune at keyup failed", "err", err)
			return
		}
		m.noteKeyUp(tg, tgSlot, false)
		m.mu.Lock()
		var now *mode.Target
		if st, ok := m.tunes[tgSlot]; ok && m.perSlot {
			c := st.t
			now = &c
		} else if m.target != nil {
			c := *m.target
			now = &c
		}
		m.mu.Unlock()
		m.retuned(rslot, now)
	}()
}

// arbDetail is the arbitration's part of the detail line: how long the tune
// of nt lasts without a keyup, or for a tune held by voice without voice
// ("hang 14 min"), or with no tune the call
// hang ("TG 3100 · hang 7 s"). "" when there is nothing to show.
func (m *Mode) arbDetail(st mode.Status, nt ctl.Target, slot int) string {
	if !m.arbitrates() {
		return ""
	}
	m.mu.Lock()
	k, now := m.rxKey(slot), m.Now()
	held, tuned := m.held[k], m.tunedKeyLocked(k)
	var hold time.Duration
	if tuned && !nt.Private && nt.TG != 0 && !held.IsZero() {
		hold = m.holdForLocked(nt)
	}
	m.mu.Unlock()
	switch {
	case tuned && st.State == mode.StateConnected && hold > 0:
		left := hold - now.Sub(held)
		mins := int((left + time.Minute - 1) / time.Minute)
		return fmt.Sprintf("hang %d min", max(mins, 1))
	case !tuned:
		h := m.hangInfo(st, slot)
		if h == nil {
			return ""
		}
		s := fmt.Sprintf("TG %d", h.TG)
		if m.env.RFBothSlots {
			s += " · TS" + strconv.Itoa(h.Slot)
		}
		left := h.Until.Sub(now)
		return s + fmt.Sprintf(" · hang %d s", int((left+time.Second-1)/time.Second))
	}
	return ""
}

// hangInfo is the call hang of slot for the status (Status.Hang,
// SlotStatus.Hang): while the mode is logged in (st is ready) with nothing
// tuned on slot, the talkgroup heard last there and when its hang ends;
// nil when no hang runs or the mode does not arbitrate, and while st
// carries a call (Talker): the hang starts again when that call ends.
func (m *Mode) hangInfo(st mode.Status, slot int) *mode.Hang {
	if !m.arbitrates() || st.State != mode.StateReady || st.Talker != nil {
		return nil
	}
	m.mu.Lock()
	n, tuned, now := m.n, m.tunedKeyLocked(m.rxKey(slot)), m.Now()
	m.mu.Unlock()
	h, ok := n.(network.Hanger)
	if tuned || !ok {
		return nil
	}
	tg, ts, left := h.HangTG(slot)
	if tg == 0 {
		return nil
	}
	return &mode.Hang{TG: tg, Slot: ts, Until: now.Add(left)}
}
