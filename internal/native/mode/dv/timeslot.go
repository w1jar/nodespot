package dv

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The timeslot arbitration of the Homebrew modes with statics (DMR+,
// BrandMeister over Homebrew and TGIF; docs/DMR_STATICS.md). The network plays
// one call per slot at a time, keeps the slot for the talkgroup heard last
// during the call hang, and plays only the tuned talkgroup while one is
// tuned. The mode adds the end of a dynamic tune (not TGIF's): one with no
// keyup and no new tune for TuneHold lapses, and the slot plays every
// talkgroup again.

// DefaultTuneHold is how long a tune lasts without a keyup (Options.TuneHold).
const DefaultTuneHold = 15 * time.Minute

// NoTuneNote is the note of a keyup with no talkgroup to go to: nothing
// tuned and no call hang.
const NoTuneNote = "Tune a talkgroup to talk"

// arbitrates reports whether the mode's network arbitrates its timeslots.
func (m *Mode) arbitrates() bool {
	return m.cfg.Mode == ctl.ModeDMR || m.cfg.Mode == ctl.ModeTGIF
}

// dynamicTunes reports whether a tune is a dynamic talkgroup the master
// drops after a while (BrandMeister over Homebrew and DMR+, ctl.ModeDMR).
// TGIF keeps a link until it is changed or unlinked, with no timeout: its
// tune is treated as auto-static, so it never lapses and comes back on
// activation like the other modes' targets.
func (m *Mode) dynamicTunes() bool { return m.cfg.Mode == ctl.ModeDMR }

// StartsOpen is mode.OpenStarter: a mode with dynamic tunes starts with
// nothing tuned, as after a tune lapses.
func (m *Mode) StartsOpen() bool { return m.dynamicTunes() }

// holdLocked notes a tune or keyup on slot: its tune lasts TuneHold from now.
func (m *Mode) holdLocked(slot int) {
	m.held[m.rxKey(slot)] = m.Now()
}

// tunedKeyLocked reports whether index k (rxKey) has a tune.
func (m *Mode) tunedKeyLocked(k int) bool {
	if k == 0 {
		return m.target != nil
	}
	_, ok := m.tunes[k]
	return ok
}

// lapsedLocked is housekeeping's check of the tunes: the indexes whose tune
// had no keyup and no new tune for TuneHold, and is not in use now (no call
// received on it, no transmission). Their held time is cleared, so each is
// released once (releaseTune).
func (m *Mode) lapsedLocked(now time.Time) []int {
	if !m.dynamicTunes() || m.opt.TuneHold <= 0 || m.pending || !m.loggedIn || m.tx != 0 {
		return nil
	}
	var out []int
	for k := range m.held {
		if m.held[k].IsZero() || now.Sub(m.held[k]) < m.opt.TuneHold {
			continue
		}
		if !m.tunedKeyLocked(k) {
			m.held[k] = time.Time{}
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
// tune, 1 and 2 a slot's): nothing is sent to the master, the talkgroup is
// not treated as unlinked (network.Releaser), and the slot plays every
// talkgroup again. The node is told as for an unlink from RF, quietly. A
// tune or keyup since lapsedLocked keeps it.
func (m *Mode) releaseTune(k int) {
	m.mu.Lock()
	if !m.held[k].IsZero() || !m.tunedKeyLocked(k) {
		m.mu.Unlock()
		return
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
		} else {
			m.target, m.tunes = nil, nil
		}
	}
	if r, ok := m.n.(network.Releaser); ok {
		_ = r.ReleaseSlot(context.Background(), k) // k 0: every target
	}
	m.mu.Unlock()
	m.env.Logger().Info(m.d.name+": tune ended, no keyup for "+fmtHold(m.opt.TuneHold), "tg", describe(gone))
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

// HangTarget is the talkgroup a keyup on slot with nothing tuned goes to:
// while such a keyup tunes it, that talkgroup (untunedKeyUp), else the call
// hang's (hangOf), as a target (with its slot on a per-slot login), or nil
// when there is none or the mode does not arbitrate. The browser's
// push-to-talk asks it before it refuses a slot with nothing tuned, and while
// it transmits with nothing tuned yet; its audio tunes the talkgroup in
// SendSlot (untunedKeyUp), as a keyup from the radio does.
func (m *Mode) HangTarget(slot int) *mode.Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n == nil || !m.arbitrates() || !m.loggedIn || m.pending {
		return nil
	}
	if m.hangTuning && (!m.perSlot || slot != 1 && slot != 2 || m.hangTune.Slot == slot) {
		t := m.hangTune
		return &t
	}
	tg, tgSlot := m.hangOf(m.n, slot)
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
// during the call hang it tunes the talkgroup heard last (in the
// background; the audio before the link is lost), else it shows NoTuneNote,
// once per transmission.
func (m *Mode) untunedKeyUp(slot int) {
	m.mu.Lock()
	n := m.n
	if n == nil || m.hangTuning || m.noTuneNoted || !m.arbitrates() || !m.loggedIn || m.pending {
		m.mu.Unlock()
		return
	}
	tg, tgSlot := m.hangOf(n, slot)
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
		m.env.Logger().Info(m.d.name+": keyup during the call hang, tuned", "to", describe(t))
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
// of nt lasts without a keyup ("tuned 14 min"), or with no tune the call
// hang ("TG 3100 · hang 7 s"). "" when there is nothing to show.
func (m *Mode) arbDetail(st mode.Status, nt ctl.Target, slot int) string {
	if !m.arbitrates() {
		return ""
	}
	m.mu.Lock()
	k, now := m.rxKey(slot), m.Now()
	held, tuned := m.held[k], m.tunedKeyLocked(k)
	m.mu.Unlock()
	switch {
	case tuned && m.dynamicTunes() && st.State == mode.StateConnected && !nt.Private && nt.TG != 0 && !held.IsZero() && m.opt.TuneHold > 0:
		left := m.opt.TuneHold - now.Sub(held)
		mins := int((left + time.Minute - 1) / time.Minute)
		return fmt.Sprintf("tuned %d min", max(mins, 1))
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
