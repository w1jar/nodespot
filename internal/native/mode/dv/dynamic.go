package dv

import (
	"fmt"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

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

// statusDetail is the mode's detail line: the connection of the BrandMeister
// mode in front, and the dynamic timer in place of the plain "TG n" of a
// Homebrew connection to a BrandMeister master.
func (m *Mode) statusDetail(st mode.Status) string {
	d := st.Detail
	if m.dynamic && st.State == mode.StateConnected && st.Target != nil {
		m.mu.Lock()
		nt := m.nt
		keyed, _ := m.dyn.since(nt.TG)
		m.mu.Unlock()
		if !nt.Private && nt.TG != 0 {
			d = DynamicText(nt.TG, keyed, m.Now())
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
