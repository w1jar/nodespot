package schedules

import "testing"

// A schedule's slot is kept and goes to the node with every command.
func TestSlotNormalizeAndCommands(t *testing.T) {
	for _, slot := range []int{0, 1, 2} {
		s := Schedule{Mode: "bm", Target: "91", Slot: slot, Action: ActionConnect, Days: []int{2}, Start: "19:00", End: "20:00"}
		if err := s.Normalize(); err != nil || s.Slot != slot {
			t.Fatalf("slot %d: %v %+v", slot, err, s)
		}
	}
	ts1 := Schedule{ID: 1, Enabled: true, Mode: "bm", Target: "3100", Slot: 1, Action: ActionConnect, Days: []int{2}, Start: "19:00", End: "20:30"}
	ts2 := Schedule{ID: 2, Enabled: true, Mode: "bm", Target: "91", Slot: 2, Action: ActionConnect, Days: []int{2}, Start: "19:30", End: "21:00"}
	h := newHarness(t, tue(18, 59, 50), ts1, ts2)
	same(t, h.at(tue(19, 0, 5)), "connect bm>3100@TS1")
	same(t, h.at(tue(19, 30, 5)), "connect bm>91@TS2")
	// The TS1 window ends: only TS1 is dropped.
	same(t, h.at(tue(20, 30, 5)), "disconnect bm>3100@TS1")
	same(t, h.at(tue(21, 0, 5)), "disconnect bm>91@TS2")
}

// A disconnect schedule with a slot looks at that slot only.
func TestSlotDisconnect(t *testing.T) {
	d := Schedule{ID: 1, Enabled: true, Mode: "bm", Slot: 2, Action: ActionDisconnect, Days: []int{2}, Start: "19:00"}
	h := newHarness(t, tue(18, 59, 50), d)
	h.lk.links[linkKey("bm", "", 2)] = "linked"
	same(t, h.at(tue(19, 0, 5)), "disconnect bm>@TS2")
}

// Windows of one mode with a talkgroup per slot on different slots run side
// by side; the same slot, no slot, or another kind of mode still clash.
func TestSlotConflicts(t *testing.T) {
	perSlot := func(m string) bool { return m == "bm" }
	w := func(id int64, m string, slot int) Schedule {
		return Schedule{ID: id, Enabled: true, Mode: m, Target: "91", Slot: slot, Action: ActionConnect, Days: []int{2}, Start: "19:00", End: "20:00"}
	}
	tests := []struct {
		name string
		a, b Schedule
		want bool
	}{
		{"two slots", w(1, "bm", 1), w(2, "bm", 2), false},
		{"same slot", w(1, "bm", 2), w(2, "bm", 2), true},
		{"one without a slot", w(1, "bm", 0), w(2, "bm", 2), true},
		{"not per slot", w(1, "ysf", 1), w(2, "ysf", 2), true},
		{"two modes", w(1, "bm", 1), w(2, "tgif", 2), true},
	}
	for _, tt := range tests {
		if got := len(ConflictsSlots(tt.a, []Schedule{tt.b}, perSlot)) > 0; got != tt.want {
			t.Errorf("%s: clash %v, want %v", tt.name, got, tt.want)
		}
		if len(Conflicts(tt.a, []Schedule{tt.b})) == 0 {
			t.Errorf("%s: no clash without knowing the per-slot modes", tt.name)
		}
	}
}

// In Split a window's slot is the radio slot (none is TS2): windows on
// different slots run side by side unless they are the same mode (it cannot
// run on both slots); the same slot clashes.
func TestSplitConflicts(t *testing.T) {
	w := func(id int64, m string, slot int) Schedule {
		return Schedule{ID: id, Enabled: true, Mode: m, Target: "91", Slot: slot, Action: ActionConnect, Days: []int{2}, Start: "19:00", End: "20:00"}
	}
	tests := []struct {
		name string
		a, b Schedule
		want bool
	}{
		{"two slots, two modes", w(1, "bm", 1), w(2, "ysf", 2), false},
		{"same mode on two slots", w(1, "bm", 1), w(2, "bm", 2), true},
		{"same mode, slot 1 and none", w(1, "bm", 1), w(2, "bm", 0), true},
		{"slot 1 and none", w(1, "bm", 1), w(2, "ysf", 0), false},
		{"none counts as TS2", w(1, "bm", 0), w(2, "ysf", 2), true},
		{"both none", w(1, "bm", 0), w(2, "ysf", 0), true},
		{"same slot 1", w(1, "bm", 1), w(2, "tgif", 1), true},
	}
	for _, tt := range tests {
		if got := len(ConflictsSplit(tt.a, []Schedule{tt.b}, nil, true)) > 0; got != tt.want {
			t.Errorf("%s: clash %v, want %v", tt.name, got, tt.want)
		}
		if len(ConflictsSplit(tt.a, []Schedule{tt.b}, nil, false)) == 0 {
			t.Errorf("%s: no clash in Duplex", tt.name)
		}
	}
}
