package dv

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// bmFactsMode is a Homebrew BrandMeister mode on a fake clock, tuned to TG 91.
func bmFactsMode(t *testing.T) (m *Mode, advance func(time.Duration), now func() time.Time) {
	t.Helper()
	var mu sync.Mutex
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	advance = func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() }
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, Now: now, IsBMMaster: func(string) bool { return true }}
	m, err := New(mode.BM, env, bmSettings(""), Options{})
	if err != nil {
		t.Fatal(err)
	}
	m.nt = ctl.Target{TG: 91}
	return m, advance, now
}

func detail(m *Mode) string {
	return m.statusDetail(mode.Status{State: mode.StateConnected, Target: &mode.Target{ID: "91"}})
}

func TestBMDroppedText(t *testing.T) {
	m, advance, _ := bmFactsMode(t)
	m.noteKeyUp(91, 2, false)
	advance(time.Minute)
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Fatalf("before the drop: %q", got)
	}
	m.BMDropped(2)
	advance(time.Second)
	if got := detail(m); got != "Homebrew · TG 91 (dropped; key up to bring it back)" {
		t.Fatalf("dropped: %q", got)
	}
	// A key-up brings it back.
	m.noteKeyUp(91, 2, false)
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Fatalf("after the key-up: %q", got)
	}
	// Simplex (slot 0) drops every slot.
	advance(time.Second)
	m.BMDropped(0)
	if got := detail(m); got != "Homebrew · TG 91 (dropped; key up to bring it back)" {
		t.Fatalf("drop on slot 0: %q", got)
	}
}

// A tune on the dropped slot clears "dropped"; a tune on another slot does not.
func TestBMDroppedClearedByTune(t *testing.T) {
	m, advance, _ := bmFactsMode(t)
	m.nt.Slot = 2
	m.BMDropped(2)
	advance(time.Second)
	want := "Homebrew · TG 91 (dropped; key up to bring it back)"
	if got := detail(m); got != want {
		t.Fatalf("dropped: %q", got)
	}
	m.noteTune(1)
	if got := detail(m); got != want {
		t.Fatalf("tune on slot 1 cleared a drop on slot 2: %q", got)
	}
	m.noteTune(2)
	if got := detail(m); got == want {
		t.Fatalf("after the tune: %q", got)
	}
}

func TestBMDroppedOtherSlot(t *testing.T) {
	m, advance, _ := bmFactsMode(t)
	m.nt.Slot = 1
	m.noteKeyUp(91, 1, false)
	advance(time.Second)
	m.BMDropped(2)
	if got := detail(m); got == "Homebrew · TG 91 (dropped; key up to bring it back)" {
		t.Fatalf("a drop on slot 2 dropped slot 1: %q", got)
	}
	m.BMDropped(1)
	if got := detail(m); got != "Homebrew · TG 91 (dropped; key up to bring it back)" {
		t.Fatalf("drop on slot 1: %q", got)
	}
}

func TestBMFactsText(t *testing.T) {
	m, advance, now := bmFactsMode(t)
	m.noteKeyUp(91, 2, false)
	m.nt.Slot = 2
	exp := now().Add(7*time.Minute + 30*time.Second)
	cases := []struct {
		name string
		subs []bmapi.Subscription
		want string
	}{
		{"static", []bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindStatic}}, "TG 91 (static in SelfCare)"},
		{"auto", []bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindAutoStatic}}, "TG 91"},
		{"dynamic", []bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindDynamic, ExpiresAt: &exp}}, "TG 91"},
		{"timed", []bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindTimed, ExpiresAt: &exp}}, "TG 91"},
		{"no expiry", []bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindDynamic}}, "TG 91"},
		{"other slot", []bmapi.Subscription{{Slot: 1, Talkgroup: 91, Kind: bmapi.KindStatic}}, "TG 91"},
		{"other tg", []bmapi.Subscription{{Slot: 2, Talkgroup: 92, Kind: bmapi.KindStatic}}, "TG 91"},
	}
	for _, c := range cases {
		m.BMFacts(c.subs, now())
		if got := detail(m); got != "Homebrew · "+c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	// A key-up after the fetch shows the plain talkgroup.
	m.BMFacts(nil, now())
	advance(time.Second)
	m.noteKeyUp(91, 2, false)
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Errorf("key-up after the fetch: %q", got)
	}

	// The facts go stale after BMFactsFresh: back to the plain talkgroup.
	m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindStatic}}, now())
	advance(BMFactsFresh - time.Second)
	if got := detail(m); got != "Homebrew · TG 91 (static in SelfCare)" {
		t.Errorf("still fresh: %q", got)
	}
	advance(time.Second)
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Errorf("stale: %q", got)
	}
}

// A profile fetched after a drop replaces the dropped state.
func TestBMFactsAfterDrop(t *testing.T) {
	m, advance, now := bmFactsMode(t)
	m.noteKeyUp(91, 0, false)
	advance(time.Second)
	m.BMDropped(0)
	advance(time.Second)
	m.BMFacts(nil, now())
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Errorf("fetched after the drop: %q", got)
	}
}

// BMExpiry is BrandMeister's own expiry when the last profile is newer than
// the last key-up, else DynamicHold after the key-up; never for a static.
func TestBMExpiry(t *testing.T) {
	m, advance, now := bmFactsMode(t)
	if _, ok := m.BMExpiry(); ok {
		t.Fatal("expiry while not connected")
	}
	m.SetTarget(&mode.Target{ID: "91"})
	m.SetState(mode.StateConnected, "TG 91", "")
	if _, ok := m.BMExpiry(); ok {
		t.Fatal("expiry with no key-up or tune known")
	}
	keyed := now()
	m.noteKeyUp(91, 0, false)
	x, ok := m.BMExpiry()
	if !ok || x.TG != 91 || !x.At.Equal(keyed.Add(DynamicHold)) || !x.Keyed.Equal(keyed) {
		t.Fatalf("by the key-up: %+v %v", x, ok)
	}
	advance(time.Minute)
	exp := now().Add(7 * time.Minute)
	m.BMFacts([]bmapi.Subscription{{Slot: 0, Talkgroup: 91, Kind: bmapi.KindDynamic, ExpiresAt: &exp}}, now())
	if x, ok = m.BMExpiry(); !ok || !x.At.Equal(exp) {
		t.Fatalf("by BrandMeister: %+v %v", x, ok)
	}
	// A profile that lacks it does not move the expiry: it may lag behind.
	m.BMFacts(nil, now())
	if x, ok = m.BMExpiry(); !ok || !x.At.Equal(keyed.Add(DynamicHold)) {
		t.Fatalf("not listed: %+v %v", x, ok)
	}
	// A key-up after the profile wins over its expiry.
	m.BMFacts([]bmapi.Subscription{{Slot: 0, Talkgroup: 91, Kind: bmapi.KindDynamic, ExpiresAt: &exp}}, now())
	advance(time.Second)
	m.noteKeyUp(91, 0, false)
	if x, ok = m.BMExpiry(); !ok || !x.At.Equal(now().Add(DynamicHold)) {
		t.Fatalf("after a key-up: %+v %v", x, ok)
	}
	// A static has none.
	m.BMFacts([]bmapi.Subscription{{Slot: 0, Talkgroup: 91, Kind: bmapi.KindStatic}}, now())
	if _, ok = m.BMExpiry(); ok {
		t.Fatal("expiry of a static")
	}
}

// A profile fetched before a key-up lags it: the later of BrandMeister's
// expiry and the key-up's hold counts, for the text and for BMExpiry.
func TestBMFactsKeyUpAfterFetch(t *testing.T) {
	m, advance, now := bmFactsMode(t)
	m.SetTarget(&mode.Target{ID: "91"})
	m.SetState(mode.StateConnected, "TG 91", "")
	m.nt.Slot = 2
	oldExp := now().Add(3 * time.Minute)
	m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindDynamic, ExpiresAt: &oldExp}}, now())
	advance(5 * time.Second)
	m.noteKeyUp(91, 2, false)
	want := "Homebrew · TG 91"
	if got := detail(m); got != want {
		t.Errorf("stale fetch, newer key-up: %q", got)
	}
	if x, ok := m.BMExpiry(); !ok || !x.At.Equal(now().Add(DynamicHold)) {
		t.Errorf("expiry: %+v %v", x, ok)
	}
	// BrandMeister's expiry wins when it is later.
	late := now().Add(40 * time.Minute)
	m.BMFacts(nil, now().Add(-time.Second))
	m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindTimed, ExpiresAt: &late}}, now().Add(-2*time.Second))
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Errorf("later BM expiry: %q", got)
	}
	if x, ok := m.BMExpiry(); !ok || !x.At.Equal(late) {
		t.Errorf("later BM expiry: %+v %v", x, ok)
	}
	// A key-up before the fetch keeps BrandMeister's value.
	m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindDynamic, ExpiresAt: &oldExp}}, now())
	if got := detail(m); got != "Homebrew · TG 91" {
		t.Errorf("key-up before the fetch: %q", got)
	}
	// A key-up after a drop clears "dropped" even with older facts.
	advance(time.Second)
	m.BMDropped(2)
	advance(time.Second)
	m.noteKeyUp(91, 2, false)
	if got := detail(m); got == "Homebrew · TG 91 (dropped; key up to bring it back)" {
		t.Errorf("still dropped after a key-up: %q", got)
	}
}

// The connected BrandMeister talkgroup shows plain: never "auto-static", never
// a countdown, whatever the profile says; a real static keeps its note.
func TestBMStatusNoAutoStaticOrCountdown(t *testing.T) {
	m, advance, now := bmFactsMode(t)
	m.noteKeyUp(91, 2, false)
	m.nt.Slot = 2
	exp := now().Add(5 * time.Minute)
	for _, k := range []string{bmapi.KindAutoStatic, bmapi.KindDynamic, bmapi.KindTimed} {
		m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: k, ExpiresAt: &exp}}, now())
		for _, d := range []time.Duration{0, 10 * time.Minute, time.Hour} {
			advance(d)
			got := detail(m)
			if got != "Homebrew · TG 91" || strings.Contains(got, "auto-static") || strings.Contains(got, "drops in") || strings.Contains(got, "dynamic") {
				t.Errorf("%s after %v: %q", k, d, got)
			}
		}
	}
	m.BMFacts([]bmapi.Subscription{{Slot: 2, Talkgroup: 91, Kind: bmapi.KindStatic}}, now())
	if got := detail(m); got != "Homebrew · TG 91 (static in SelfCare)" {
		t.Errorf("static: %q", got)
	}
}
