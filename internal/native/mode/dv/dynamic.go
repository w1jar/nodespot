package dv

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// BMFactsFresh is how long a BrandMeister profile fetch is trusted over the
// key-up guess.
const BMFactsFresh = 2 * time.Minute

// StaticFactsFresh is how long the static talkgroups of the last successful
// BrandMeister fetch count as known. A static talkgroup changes only when the
// operator changes it in SelfCare or the card, so it is trusted much longer
// than the dynamic facts (BMFactsFresh).
const StaticFactsFresh = 15 * time.Minute

// DynamicHold is how long BrandMeister keeps a dynamic talkgroup of a
// duplex hotspot after the last local key-up.
const DynamicHold = 15 * time.Minute

// dynKey is a talkgroup on a slot (0: the mode's own slot).
type dynKey struct {
	tg   uint32
	slot int
}

// dynamicTimer remembers the last local key-up per talkgroup and slot, for
// a Homebrew connection to a BrandMeister master. It feeds the expiry check
// (BMExpiry); the status text does not show it.
type dynamicTimer struct {
	last map[dynKey]time.Time
	// dropped is when "Drop dynamics" succeeded on a slot (0: every slot).
	dropped map[int]time.Time
	// facts is the last BrandMeister profile and when it was fetched.
	facts   []bmapi.Subscription
	factsAt time.Time
}

// slotsMatch is true when two slots may be the same one (0 is the mode's own
// slot or every slot, so it matches any).
func slotsMatch(a, b int) bool { return a == 0 || b == 0 || a == b }

// lastKey is the most recent key-up on tg on a slot matching slot.
func (t *dynamicTimer) lastKey(tg uint32, slot int) time.Time {
	var at time.Time
	for k, v := range t.last {
		if k.tg == tg && slotsMatch(k.slot, slot) && v.After(at) {
			at = v
		}
	}
	return at
}

// lastDrop is the most recent drop on a slot matching slot.
func (t *dynamicTimer) lastDrop(slot int) time.Time {
	var at time.Time
	for s, v := range t.dropped {
		if slotsMatch(s, slot) && v.After(at) {
			at = v
		}
	}
	return at
}

// text is the status line of tg on slot (0: the mode's own) at now: the
// plain talkgroup, "(static in SelfCare)" while a fresh profile lists it as a
// static on the slot, or "(dropped; ...)" after "Drop dynamics". Nothing
// says dynamic or auto-static, and nothing counts down: the last talkgroup
// keyed on BrandMeister is auto-static anyway.
func (t *dynamicTimer) text(tg uint32, slot int, now time.Time) string {
	base := fmt.Sprintf("TG %d", tg)
	drop := t.lastDrop(slot)
	if !drop.IsZero() && t.lastKey(tg, slot).Before(drop) && (t.factsAt.IsZero() || t.factsAt.Before(drop)) {
		return base + " (dropped; key up to bring it back)"
	}
	if t.factsAt.IsZero() || now.Sub(t.factsAt) >= BMFactsFresh {
		return base
	}
	for i := range t.facts {
		f := &t.facts[i]
		if f.Talkgroup == int(tg) && slotsMatch(f.Slot, slot) {
			if f.Kind == bmapi.KindStatic {
				return base + " (static in SelfCare)"
			}
			break
		}
	}
	return base
}

// staticElsewhere says on which slot tg is static when it is static on the
// other slot only (never on slot), by the last fetch when it is at most
// StaticFactsFresh old. 0: not known, or not static on the other slot.
func (t *dynamicTimer) staticElsewhere(tg uint32, slot int, now time.Time) int {
	if t.factsAt.IsZero() || now.Sub(t.factsAt) >= StaticFactsFresh || (slot != 1 && slot != 2) {
		return 0
	}
	other := 0
	for _, f := range t.facts {
		if f.Kind != bmapi.KindStatic || f.Talkgroup != int(tg) || (f.Slot != 1 && f.Slot != 2) {
			continue
		}
		if f.Slot == slot {
			return 0
		}
		other = f.Slot
	}
	return other
}

// keyUp records a local key-up (an RF call or a tune) on tg.
func (t *dynamicTimer) keyUp(tg uint32, slot int, now time.Time) {
	if tg == 0 {
		return
	}
	if t.last == nil {
		t.last = map[dynKey]time.Time{}
	}
	t.last[dynKey{tg, slot}] = now
}

// since is the most recent key-up on tg on any slot.
func (t *dynamicTimer) since(tg uint32) (time.Time, bool) {
	var at time.Time
	for k, v := range t.last {
		if k.tg == tg && v.After(at) {
			at = v
		}
	}
	return at, !at.IsZero()
}

// connName is how the BrandMeister mode's connection shows in its status.
func (m *Mode) connName() string {
	if m.d.name != mode.BM || !m.env.Hat.Set {
		return ""
	}
	if m.d.homebrewBM(m.env, m.s) {
		return "Homebrew"
	}
	return "Rewind"
}

// noteKeyUp records a local key-up for the dynamic timer.
func (m *Mode) noteKeyUp(tg uint32, slot int, private bool) {
	if !m.dynamic || private || tg == 0 {
		return
	}
	m.mu.Lock()
	m.dyn.keyUp(tg, slot, m.Now())
	m.mu.Unlock()
}

// BMFacts gives the mode what BrandMeister's profile said at fetched. While
// it is fresh (BMFactsFresh) the status line shows a static from it.
func (m *Mode) BMFacts(subs []bmapi.Subscription, fetched time.Time) {
	m.mu.Lock()
	m.dyn.facts = append([]bmapi.Subscription(nil), subs...)
	m.dyn.factsAt = fetched
	if ss, ok := m.n.(network.StaticsSetter); ok {
		ss.SetStatics(m.staticsLocked())
	}
	m.mu.Unlock()
}

// staticsLocked is what the network is told of the statics: those of the DMR+
// settings (when there are any), or of the last BrandMeister profile on a
// Homebrew connection (static, auto-static and timed). Not known otherwise.
func (m *Mode) staticsLocked() network.Statics {
	var st network.Statics
	add := func(slot int, tg uint32) {
		if slot != 1 && slot != 2 {
			slot = 0
		}
		st.Slot[slot] = append(st.Slot[slot], tg)
	}
	switch {
	case m.ipsc3:
		return m.ipsc3Statics() // the server's call channel; the settings' statics are not sent
	case m.d.hasStatics():
		l := StaticsOf(m.s)
		if len(l) == 0 {
			return network.Statics{}
		}
		st.Known = true
		for _, s := range l {
			add(s.Slot, uint32(s.TG))
		}
	case m.dynamic && !m.dyn.factsAt.IsZero():
		st.Known = true
		for _, s := range m.dyn.facts {
			switch s.Kind {
			case bmapi.KindStatic, bmapi.KindAutoStatic, bmapi.KindTimed:
				if s.Talkgroup > 0 {
					add(s.Slot, uint32(s.Talkgroup))
				}
			}
		}
	}
	return st
}

// unwanted is told by the network of a group call it did not play: neither
// tuned nor static on its slot. The node reads the BrandMeister profile again
// (BMWantFacts), in case a static was added elsewhere.
func (m *Mode) unwanted(int, uint32) {
	m.mu.Lock()
	m.wantFacts = true
	m.mu.Unlock()
}

// BMWantFacts reports, once, whether a call was not played since it was last
// asked, so the BrandMeister profile should be read again.
func (m *Mode) BMWantFacts() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.wantFacts
	m.wantFacts = false
	return w && m.dynamic
}

// Expiry is when a dynamic talkgroup of a BrandMeister Homebrew connection
// should drop, as the mode knows it.
type Expiry struct {
	TG   int
	Slot int // the target's slot (0: not set, as on a simplex hat)
	// At is BrandMeister's own expiry from the last profile when it is newer
	// than the last key-up, else DynamicHold after the last key-up or tune.
	At time.Time
	// Keyed is the last local key-up or tune on TG.
	Keyed time.Time
}

// BMExpiry is when the connected talkgroup (the one tuned last, with a tune
// per slot) is expected to drop. ok is false when it is not a dynamic of a
// BrandMeister Homebrew connection (not connected, a private call, a static
// or auto-static of the last profile, or no key-up or tune is known to count
// from).
func (m *Mode) BMExpiry() (x Expiry, ok bool) {
	if !m.bmExpiring() {
		return x, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.expiryLocked(m.nt)
}

// BMExpiries is BMExpiry for every linked slot: one per slot with a tune
// per slot, else at most the one of BMExpiry. Ordered by slot.
func (m *Mode) BMExpiries() []Expiry {
	if !m.bmExpiring() {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	nts := []ctl.Target{m.nt}
	if m.perSlot {
		nts = nts[:0]
		for s := 1; s <= 2; s++ {
			if st, ok := m.tunes[s]; ok {
				nts = append(nts, st.nt)
			}
		}
	}
	var out []Expiry
	for _, nt := range nts {
		if x, ok := m.expiryLocked(nt); ok {
			out = append(out, x)
		}
	}
	return out
}

// bmExpiring reports whether the mode is a connected BrandMeister Homebrew
// connection, the only kind with expiring dynamics.
func (m *Mode) bmExpiring() bool {
	if m.d.name != mode.BM || !m.dynamic {
		return false
	}
	st := m.Base.Status()
	return st.State == mode.StateConnected && st.Target != nil
}

// expiryLocked is the expiry of network target nt. Called with mu.
func (m *Mode) expiryLocked(nt ctl.Target) (x Expiry, ok bool) {
	if nt.Private || nt.TG == 0 {
		return x, false
	}
	keyed, _ := m.dyn.since(nt.TG)
	x = Expiry{TG: int(nt.TG), Slot: nt.Slot, Keyed: keyed}
	if !m.dyn.factsAt.IsZero() && !keyed.After(m.dyn.factsAt) {
		for _, f := range m.dyn.facts {
			if f.Talkgroup != x.TG || !slotsMatch(f.Slot, nt.Slot) {
				continue
			}
			switch {
			case f.Kind == bmapi.KindStatic || f.Kind == bmapi.KindAutoStatic:
				if m.Now().Sub(m.dyn.factsAt) < StaticFactsFresh {
					return x, false
				}
			case f.ExpiresAt != nil:
				x.At = *f.ExpiresAt
				return x, true
			}
			break
		}
	} else if !m.dyn.factsAt.IsZero() && !keyed.IsZero() {
		// The profile may predate the key-up: the later of BrandMeister's
		// expiry and the key-up's hold.
		x.At = keyed.Add(DynamicHold)
		for _, f := range m.dyn.facts {
			if f.Talkgroup == x.TG && slotsMatch(f.Slot, nt.Slot) && f.Kind != bmapi.KindStatic && f.Kind != bmapi.KindAutoStatic {
				if f.ExpiresAt != nil && f.ExpiresAt.After(x.At) {
					x.At = *f.ExpiresAt
				}
				break
			}
		}
		return x, true
	}
	if keyed.IsZero() {
		return x, false
	}
	x.At = keyed.Add(DynamicHold)
	return x, true
}

// slotBlock is why a call or tune of tg on slot must not go out, "" when it
// may: the slot is switched off (Timeslots), or tg is static on the other
// slot by the BrandMeister facts. Both apply to a mode on both slots of a
// duplex hat only. short is the text for the log, msg the one for the
// operator.
func (m *Mode) slotBlock(tg uint32, private bool, slot int) (short, msg string) {
	if !m.env.RFBothSlots || (slot != 1 && slot != 2) {
		return "", ""
	}
	if only := m.env.RFSlot; only != 0 && slot != only {
		short = fmt.Sprintf("TS%d is off (Timeslots: TS%d only)", slot, only)
		return short, short
	}
	if m.d.name != mode.BM || !m.dynamic || private || tg == 0 {
		return "", ""
	}
	m.mu.Lock()
	other := m.dyn.staticElsewhere(tg, slot, m.Now())
	m.mu.Unlock()
	if other == 0 {
		return "", ""
	}
	short = fmt.Sprintf("TG %d is static on TS%d; not sent on TS%d", tg, other, slot)
	return short, short + fmt.Sprintf(". Set the radio channel to TS%d.", other)
}

// BMDropped tells the mode that "Drop dynamics" succeeded on BrandMeister
// slot slot (0: simplex, the mode's own slot, or all): the key-ups on it no
// longer count until the next key-up.
func (m *Mode) BMDropped(slot int) {
	m.mu.Lock()
	if m.dyn.dropped == nil {
		m.dyn.dropped = map[int]time.Time{}
	}
	m.dyn.dropped[slot] = m.Now()
	m.mu.Unlock()
}

// noteTune forgets the "dropped" mark of a slot the mode is tuned to again
// (the slots that slotsMatch it), so the status line stops saying "dropped".
func (m *Mode) noteTune(slot int) {
	m.mu.Lock()
	for s := range m.dyn.dropped {
		if slotsMatch(s, slot) {
			delete(m.dyn.dropped, s)
		}
	}
	m.mu.Unlock()
}

// statusDetail is the mode's detail line: the connection of the BrandMeister
// mode in front, and the dynamic timer in place of the plain "TG n" of a
// Homebrew connection to a BrandMeister master.
func (m *Mode) statusDetail(st mode.Status) string {
	d := st.Detail
	if m.dynamic && st.State == mode.StateConnected && st.Target != nil {
		m.mu.Lock()
		nt := m.nt
		m.mu.Unlock()
		if text := m.dynDetail(nt); text != "" {
			d = text
		}
	}
	if !m.perSlot {
		m.mu.Lock()
		nt := m.nt
		m.mu.Unlock()
		if a := m.arbDetail(st, nt, nt.Slot); a != "" {
			if d == "" || st.State != mode.StateConnected {
				d = a
			} else {
				d += " · " + a
			}
		}
	}
	if c := m.connName(); c != "" && st.State != mode.StateIdle {
		if d == "" {
			return c
		}
		return c + " · " + d
	}
	return d
}

// dynDetail is the dynamic timer's line for network target nt, with the
// slot (both slots in use) and the talkgroup name after the number; "" for
// a private call or no talkgroup.
func (m *Mode) dynDetail(nt ctl.Target) string {
	if nt.Private || nt.TG == 0 {
		return ""
	}
	m.mu.Lock()
	d := m.dyn.text(nt.TG, nt.Slot, m.Now())
	m.mu.Unlock()
	tg := fmt.Sprintf("TG %d", nt.TG)
	if m.env.RFBothSlots && (nt.Slot == 1 || nt.Slot == 2) {
		// Both slots are in use: name the slot of this target.
		d = strings.Replace(d, tg, tg+" · TS"+strconv.Itoa(nt.Slot), 1)
	}
	if n := m.tgName(strconv.FormatUint(uint64(nt.TG), 10)); n != "" {
		// The name follows the number; the dynamic text goes on as before.
		d = strings.Replace(d, tg, tg+" "+n, 1)
	}
	return d
}

// slotStatus is Status.Slots of a mode with a tune per slot: TS1 and TS2,
// each with its own target, state, detail and talker. st is the mode's
// status.
func (m *Mode) slotStatus(st mode.Status) []mode.SlotStatus {
	m.mu.Lock()
	tunes := make(map[int]slotTune, len(m.tunes))
	for k, v := range m.tunes {
		tunes[k] = v
	}
	m.mu.Unlock()
	out := make([]mode.SlotStatus, 0, 2)
	for s := 1; s <= 2; s++ {
		ss := mode.SlotStatus{Slot: s}
		for i := range st.Talkers {
			if st.Talkers[i].Slot == s {
				tk := st.Talkers[i]
				ss.Talker = &tk
			}
		}
		tu, ok := tunes[s]
		if !ok {
			switch st.State {
			case mode.StateConnected, mode.StateConnecting, mode.StateReady:
				ss.State = mode.StateReady
				rs := mode.Status{State: mode.StateReady, Talker: ss.Talker}
				ss.Detail = m.arbDetail(rs, ctl.Target{}, s)
				ss.Hang = m.hangInfo(rs, s)
			default:
				ss.State = st.State
			}
			out = append(out, ss)
			continue
		}
		t := tu.t
		ss.Target, ss.State = &t, st.State
		switch {
		case st.State != mode.StateConnected:
			ss.Detail = st.Detail
		case m.dynamic:
			ss.Detail = m.dynDetail(tu.nt)
		}
		if ss.Detail == "" && st.State == mode.StateConnected {
			ss.Detail = m.describe(t)
		}
		if a := m.arbDetail(mode.Status{State: ss.State}, tu.nt, s); a != "" && ss.State == mode.StateConnected {
			ss.Detail += " · " + a
		}
		out = append(out, ss)
	}
	return out
}
