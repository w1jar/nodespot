package api

import (
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// A schedule with a slot looks at that slot's talkgroup on a mode with a
// talkgroup per slot, and at the single target otherwise.
func TestLinkedOnSlots(t *testing.T) {
	st := node.Status{Active: mode.BM, Mode: &mode.Status{State: mode.StateConnected, Target: &mode.Target{ID: "3100", Slot: 1},
		Slots: []mode.SlotStatus{
			{Slot: 1, Target: &mode.Target{ID: "3100", Slot: 1}, State: mode.StateConnected},
			{Slot: 2, Target: &mode.Target{ID: "91", Slot: 2}, State: mode.StateConnected},
		}}}
	cases := []struct {
		m, target string
		slot      int
		want      bool
	}{
		{mode.BM, "91", 2, true},
		{mode.BM, "91", 1, false},
		{mode.BM, "91", 0, true},
		{mode.BM, "", 2, true},
		{mode.BM, "3100", 0, true},
		{mode.BM, "92", 0, false},
		{mode.TGIF, "91", 2, false},
	}
	for _, c := range cases {
		if got := linkedOn(st, c.m, c.target, c.slot); got != c.want {
			t.Errorf("%s %q TS%d: %v, want %v", c.m, c.target, c.slot, got, c.want)
		}
	}
	if s := slotOf(st, mode.BM, "91"); s != 2 {
		t.Fatalf("slotOf %d", s)
	}
	st.Mode.Slots[1].Target = nil
	if linkedOn(st, mode.BM, "", 2) {
		t.Fatal("an empty slot is linked")
	}
	one := node.Status{Active: mode.YSF, Mode: &mode.Status{State: mode.StateConnected, Target: &mode.Target{ID: "12345"}}}
	if !linkedOn(one, mode.YSF, "12345", 2) {
		t.Fatal("a mode with one target ignores the slot")
	}
}
