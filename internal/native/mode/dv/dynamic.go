package dv

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"context"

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
// than the dynamic and not-subscribed facts (BMFactsFresh).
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
// a Homebrew connection to a BrandMeister master. nodespot cannot see the
// static talkgroups of SelfCare, so its text only says "dynamic" and names
// SelfCare as the way out.
type dynamicTimer struct {
	last map[dynKey]time.Time
	// dropped is when "Drop dynamics" succeeded on a slot (0: every slot).
	dropped map[int]time.Time
	// facts is the last BrandMeister profile and when it was fetched.
	facts   []bmapi.Subscription
	factsAt time.Time
	// cleanAt is when this node emptied a slot's dynamics (a kerchunk to
	// TG 4000 or Drop dynamics); the slot holds only the key-ups since. A
	// login forgets it.
	cleanAt map[int]time.Time
}

// profileLag is how long BrandMeister's profile may lag behind a change: a
// fetch made less than this after a local change on a slot says nothing
// sure of that slot.
const profileLag = 30 * time.Second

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

// text is the status line of tg on slot (0: the mode's own) at now. The key-up guess's input is the last key-up on tg on any slot.
func (t *dynamicTimer) text(tg uint32, slot int, now time.Time) string {
	base := fmt.Sprintf("TG %d", tg)
	keyed, _ := t.since(tg)
	drop := t.lastDrop(slot)
	if !drop.IsZero() && t.lastKey(tg, slot).Before(drop) && (t.factsAt.IsZero() || t.factsAt.Before(drop)) {
		return base + " (dropped; key up to bring it back)"
	}
	if t.factsAt.IsZero() || now.Sub(t.factsAt) >= BMFactsFresh {
		return DynamicText(tg, keyed, now)
	}
	var found *bmapi.Subscription
	for i := range t.facts {
		f := &t.facts[i]
		if f.Talkgroup == int(tg) && slotsMatch(f.Slot, slot) {
			found = f
			break
		}
	}
	if found == nil {
		if keyed.After(t.factsAt) {
			return DynamicText(tg, keyed, now) // a key-up resubscribes
		}
		return base + " (not subscribed; key up to bring it back)"
	}
	switch found.Kind {
	case bmapi.KindStatic:
		return base + " (static in SelfCare)"
	case bmapi.KindAutoStatic:
		return base + " (auto-static)"
	}
	if found.ExpiresAt != nil {
		if left := found.ExpiresAt.Sub(now); left > 0 {
			return fmt.Sprintf("%s (dynamic, BrandMeister drops it in %d min)", base, int((left+time.Minute-1)/time.Minute))
		}
	}
	return DynamicText(tg, keyed, now)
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

// DynamicText is the status line for talkgroup tg when the last local
// key-up was at keyed (zero: never keyed since the mode started) and it is
// now.
func DynamicText(tg uint32, keyed, now time.Time) string {
	base := fmt.Sprintf("TG %d", tg)
	left := DynamicHold - now.Sub(keyed)
	if keyed.IsZero() || left <= 0 {
		return base + " (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)"
	}
	min := int((left + time.Minute - 1) / time.Minute)
	return fmt.Sprintf("%s (dynamic, drops in %d min unless you key up or it is static in SelfCare)", base, min)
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
// it is fresh (BMFactsFresh) the status line uses it instead of the key-up
// guess.
func (m *Mode) BMFacts(subs []bmapi.Subscription, fetched time.Time) {
	m.mu.Lock()
	m.dyn.facts = append([]bmapi.Subscription(nil), subs...)
	m.dyn.factsAt = fetched
	m.mu.Unlock()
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
	now := m.Now()
	m.dyn.dropped[slot] = now
	for _, s := range []int{1, 2} {
		if slotsMatch(slot, s) {
			m.dyn.markClean(s, now)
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
		var text string
		if !nt.Private && nt.TG != 0 {
			text = m.dyn.text(nt.TG, nt.Slot, m.Now())
		}
		m.mu.Unlock()
		if text != "" {
			d = text
			if m.env.RFBothSlots && (nt.Slot == 1 || nt.Slot == 2) {
				// Both slots are in use: name the slot of this target.
				tg := fmt.Sprintf("TG %d", nt.TG)
				d = strings.Replace(d, tg, tg+" · TS"+strconv.Itoa(nt.Slot), 1)
			}
			if n := m.tgName(strconv.FormatUint(uint64(nt.TG), 10)); n != "" {
				// The name follows the number; the dynamic text goes on as before.
				tg := fmt.Sprintf("TG %d", nt.TG)
				d = strings.Replace(d, tg, tg+" "+n, 1)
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

// markClean notes that slot holds no dynamic talkgroup at now: the key-ups
// on it are forgotten, and so are its dynamic entries of the profile.
func (t *dynamicTimer) markClean(slot int, now time.Time) {
	if t.cleanAt == nil {
		t.cleanAt = map[int]time.Time{}
	}
	t.cleanAt[slot] = now
	for k := range t.last {
		if k.slot == slot {
			delete(t.last, k)
		}
	}
	kept := make([]bmapi.Subscription, 0, len(t.facts))
	for _, f := range t.facts {
		if f.Kind != bmapi.KindDynamic || f.Slot != slot {
			kept = append(kept, f)
		}
	}
	t.facts = kept
}

// dynamicsOn is what the node knows of the dynamic talkgroups on slot: has is
// true when tg is one of them, others when another one may be, and known
// when the node can tell that there are no others (others false). It knows
// from a fresh profile (BMFactsFresh) or from the slot having been emptied
// by this node, plus the local key-ups since; with neither, it does not know.
func (t *dynamicTimer) dynamicsOn(slot int, tg uint32, now time.Time) (has, others, known bool) {
	clean := t.cleanAt[slot]
	since := clean
	if !t.factsAt.IsZero() && now.Sub(t.factsAt) < BMFactsFresh && t.factsAt.Sub(clean) >= profileLag {
		known = true
		since = t.factsAt.Add(-profileLag)
		for _, f := range t.facts {
			if f.Kind != bmapi.KindDynamic || !slotsMatch(f.Slot, slot) {
				continue
			}
			if f.Talkgroup == int(tg) {
				has = true
			} else {
				others = true
			}
		}
	} else if !clean.IsZero() {
		known = true
	}
	for k, v := range t.last {
		if k.slot != slot || v.Before(since) || now.Sub(v) >= DynamicHold {
			continue
		}
		if k.tg == tg {
			has = true
		} else {
			others = true
		}
	}
	return has, others, known
}

// staticOn is true when the last fetch (at most StaticFactsFresh old) says
// tg is static on slot.
func (t *dynamicTimer) staticOn(tg uint32, slot int, now time.Time) bool {
	if t.factsAt.IsZero() || now.Sub(t.factsAt) >= StaticFactsFresh {
		return false
	}
	for _, f := range t.facts {
		if f.Kind == bmapi.KindStatic && f.Talkgroup == int(tg) && f.Slot == slot {
			return true
		}
	}
	return false
}

// dropPlan is what a tune of tg on slot drops first: other is the slot where
// tg is dynamic too (0: none), own is true when slot may hold dynamics
// besides tg.
type dropPlan struct {
	other int
	own   bool
}

func (t *dynamicTimer) plan(tg uint32, slot int, now time.Time) dropPlan {
	if (slot != 1 && slot != 2) || t.staticOn(tg, slot, now) {
		return dropPlan{}
	}
	var p dropPlan
	if has, _, _ := t.dynamicsOn(3-slot, tg, now); has {
		p.other = 3 - slot
	}
	_, others, known := t.dynamicsOn(slot, tg, now)
	p.own = !known || others
	return p
}

// dropBeforeTune keeps one dynamic talkgroup per slot of BrandMeister over
// Homebrew on both slots of a duplex hat: before the kerchunk that tunes tg
// on nt.Slot, a kerchunk to TG 4000 drops the other dynamics of that slot
// (skipped when the node knows there are none), and another one on the
// other slot when tg is dynamic there, so it moves rather than doubles.
// Statics are not touched. It does nothing when the tune sends no kerchunk
// (tune_kerchunk off, or tg already static on the slot), for any other mode
// or connection, and returns whether it dropped anything.
func (m *Mode) dropBeforeTune(ctx context.Context, n network.Network, nt ctl.Target) bool {
	if !m.d.homebrewBM(m.env, m.s) || !m.env.RFBothSlots || nt.Private || nt.TG == 0 || nt.TG == unlinkTG ||
		(nt.Slot != 1 && nt.Slot != 2) || m.cfg.Options["tune_kerchunk"] == "false" {
		return false
	}
	dd, ok := n.(network.DynamicDropper)
	if !ok {
		return false
	}
	m.mu.Lock()
	p := m.dyn.plan(nt.TG, nt.Slot, m.Now())
	m.mu.Unlock()
	log := m.env.Logger()
	did := false
	drop := func(slot int) bool {
		if err := dd.DropDynamics(ctx, slot); err != nil {
			log.Warn("BrandMeister: dropping dynamics on TS"+strconv.Itoa(slot)+" failed", "err", err)
			return false
		}
		m.mu.Lock()
		m.dyn.markClean(slot, m.Now())
		m.mu.Unlock()
		did = true
		select { // a short pause so the next transmission is a separate call
		case <-ctx.Done():
		case <-time.After(m.opt.DropGap):
		}
		return ctx.Err() == nil
	}
	if p.other != 0 {
		log.Info(fmt.Sprintf("BrandMeister: TG %d moved from TS%d to TS%d", nt.TG, p.other, nt.Slot))
		if !drop(p.other) {
			return did
		}
	}
	if p.own {
		log.Info(fmt.Sprintf("BrandMeister: dropping dynamics on TS%d before tuning TG %d", nt.Slot, nt.TG))
		drop(nt.Slot)
	}
	return did
}

// OnBMChange sets the function called after a tune dropped dynamic
// talkgroups on BrandMeister, so the node can fetch the profile again.
func (m *Mode) OnBMChange(f func()) {
	m.mu.Lock()
	m.onBMChange = f
	m.mu.Unlock()
}

func (m *Mode) bmChanged() {
	m.mu.Lock()
	f := m.onBMChange
	m.mu.Unlock()
	if f != nil {
		f()
	}
}
