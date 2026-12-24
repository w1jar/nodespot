package nowcalling

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

type clk struct{ t time.Time }

func (c *clk) now() time.Time      { return c.t }
func (c *clk) add(d time.Duration) { c.t = c.t.Add(d) }

func newT() (*Tracker, *clk, *int) {
	c := &clk{t: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)}
	tr := New()
	tr.Now = c.now
	n := 0
	tr.OnChange = func(Snapshot) { n++ }
	return tr, c, &n
}

func TestTalkStartEnd(t *testing.T) {
	tests := []struct {
		name    string
		mode    string
		talker  mode.Talker
		hold    time.Duration
		recent  int
		call    string
		node    string
		dmrID   string
		endMode string
	}{
		{"dmr call", mode.BM, mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "91"}, 3 * time.Second, 1, "N0CALL", "", "1234567", mode.BM},
		{"allstar node", mode.AllStar, mode.Talker{Callsign: "1999"}, 2 * time.Second, 1, "", "1999", "", mode.AllStar},
		{"glitch", mode.YSF, mode.Talker{Callsign: "N1CALL"}, 100 * time.Millisecond, 0, "N1CALL", "", "", mode.YSF},
		{"end any", mode.M17, mode.Talker{Callsign: "N1CALL"}, time.Second, 1, "N1CALL", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr, c, _ := newT()
			tr.TalkStart(tt.mode, tt.talker)
			s := tr.Snapshot()
			if s.Current == nil || s.Current.Call != tt.call || s.Current.Node != tt.node || s.Current.DMRID != tt.dmrID || !s.Current.Active {
				t.Fatalf("current %+v", s.Current)
			}
			c.add(tt.hold)
			tr.TalkEnd(tt.endMode)
			s = tr.Snapshot()
			if s.Current != nil || len(s.Recent) != tt.recent {
				t.Fatalf("after end: %+v", s)
			}
		})
	}
}

func TestDurationMs(t *testing.T) {
	tr, c, _ := newT()
	c.add(900 * time.Millisecond)
	st := c.t
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N0CALL"})
	if got := tr.Snapshot().Current.DurationMs; got != 0 {
		t.Fatalf("talking: %d ms", got)
	}
	c.add(1200 * time.Millisecond)
	tr.TalkEnd(mode.BM)
	tr.Heard(mode.Heard{Mode: mode.BM, Callsign: "N1CALL", Start: st.Add(-time.Minute), End: st.Add(-time.Minute + 1500*time.Millisecond)})
	tr.Seed([]mode.Heard{{Mode: mode.BM, Callsign: "N2CALL", Start: st.Add(-time.Hour), End: st.Add(-time.Hour + 2500*time.Millisecond)}})
	r := tr.Snapshot().Recent
	if len(r) != 3 || r[0].DurationMs != 1200 || r[1].DurationMs != 1500 || r[2].DurationMs != 2500 {
		t.Fatalf("recent %+v", r)
	}
}

func TestOtherModeEndIgnored(t *testing.T) {
	tr, c, _ := newT()
	tr.TalkStart(mode.YSF, mode.Talker{Callsign: "N0CALL"})
	c.add(time.Second)
	tr.TalkEnd(mode.BM)
	if tr.Snapshot().Current == nil {
		t.Fatal("an end on another mode ended the call")
	}
}

func TestNewTalkerReplaces(t *testing.T) {
	tr, c, _ := newT()
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N0CALL"})
	c.add(2 * time.Second)
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N1CALL"})
	s := tr.Snapshot()
	if s.Current.Call != "N1CALL" || len(s.Recent) != 1 || s.Recent[0].Call != "N0CALL" {
		t.Fatalf("%+v", s)
	}
}

func TestRecentBoundedAndSeed(t *testing.T) {
	tr, c, _ := newT()
	base := c.t
	var heard []mode.Heard
	for i := 0; i < RecentMax+5; i++ {
		st := base.Add(-time.Duration(i+1) * time.Minute)
		heard = append(heard, mode.Heard{Mode: mode.DMR, Callsign: "N0CALL", Start: st, End: st.Add(5 * time.Second)})
	}
	heard = append(heard, mode.Heard{Mode: mode.DMR, Callsign: "N1CALL", Start: base}) // ongoing: skipped
	tr.Seed(heard)
	tr.Seed(heard) // idempotent
	s := tr.Snapshot()
	if len(s.Recent) != RecentMax || s.Current != nil {
		t.Fatalf("recent %d", len(s.Recent))
	}
	for i := 1; i < len(s.Recent); i++ {
		if s.Recent[i].start.After(s.Recent[i-1].start) {
			t.Fatal("not newest first")
		}
	}
}

func TestResolveAndRefill(t *testing.T) {
	tr, c, n := newT()
	tr.Resolve = func(c *Call) { c.Desc = "resolved" }
	tr.TalkStart(mode.YSF, mode.Talker{Callsign: "N0CALL"})
	c.add(time.Second)
	tr.TalkEnd(mode.YSF)
	before := *n
	tr.Refill(func(c *Call) bool { c.Name = "Pat"; return true })
	s := tr.Snapshot()
	if s.Recent[0].Desc != "resolved" || s.Recent[0].Name != "Pat" || *n != before+1 {
		t.Fatalf("%+v %d", s.Recent[0], *n)
	}
	tr.Refill(func(c *Call) bool { return true }) // all named now
	if *n != before+1 {
		t.Fatal("refill without change emitted")
	}
}

// An RF talker carries its via-RF marker and slot into the current call, the
// recent list and the seed from the last-heard list.
func TestViaRF(t *testing.T) {
	tr, c, _ := newT()
	tr.TalkStart(mode.BM, mode.Talker{ID: 1234567, Target: "91", Via: "rf", Slot: 2})
	if cur := tr.Snapshot().Current; cur == nil || cur.Via != "rf" || cur.Slot != 2 || cur.DMRID != "1234567" {
		t.Fatalf("current %+v", cur)
	}
	c.add(2 * time.Second)
	tr.TalkEnd(mode.BM)
	if r := tr.Snapshot().Recent; len(r) != 1 || r[0].Via != "rf" || r[0].Slot != 2 {
		t.Fatalf("recent %+v", r)
	}
	tr2, _, _ := newT()
	start := c.t.Add(-time.Minute)
	tr2.Seed([]mode.Heard{{Mode: mode.BM, ID: 1234567, Target: "91", Via: "rf", Slot: 2, Start: start, End: start.Add(3 * time.Second)}})
	if r := tr2.Snapshot().Recent; len(r) != 1 || r[0].Via != "rf" || r[0].Slot != 2 {
		t.Fatalf("seeded %+v", r)
	}
	// A network talker has neither.
	tr.TalkStart(mode.BM, mode.Talker{ID: 7654321, Target: "91"})
	if cur := tr.Snapshot().Current; cur == nil || cur.Via != "" || cur.Slot != 0 {
		t.Fatalf("network talker %+v", cur)
	}
}

// Calls on the two slots of one mode go on at once; each ends on its own.
func TestTwoSlots(t *testing.T) {
	tr, c, _ := newT()
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N1CALL", ID: 2345678, Target: "91", Slot: 2})
	c.add(time.Second)
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "3100", Slot: 1})
	s := tr.Snapshot()
	if s.Current == nil || s.Current.Call != "N0CALL" || len(s.Calls) != 2 || s.Calls[0].Slot != 1 || s.Calls[1].Slot != 2 {
		t.Fatalf("snapshot %+v", s)
	}
	c.add(time.Second)
	tr.TalkEndSlot(mode.BM, 1)
	s = tr.Snapshot()
	if s.Current == nil || s.Current.Call != "N1CALL" || len(s.Calls) != 0 || len(s.Recent) != 1 || s.Recent[0].Call != "N0CALL" {
		t.Fatalf("snapshot %+v", s)
	}
	// A new call on the same slot replaces it; one on another mode replaces all.
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N2CALL", ID: 3456789, Target: "91", Slot: 2})
	if s = tr.Snapshot(); s.Current.Call != "N2CALL" || len(s.Calls) != 0 {
		t.Fatalf("snapshot %+v", s)
	}
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "3100", Slot: 1})
	c.add(time.Second)
	tr.TalkStart(mode.YSF, mode.Talker{Callsign: "N3CALL"})
	if s = tr.Snapshot(); s.Current.Call != "N3CALL" || len(s.Calls) != 0 {
		t.Fatalf("snapshot %+v", s)
	}
	tr.TalkEnd("")
	if s = tr.Snapshot(); s.Current != nil {
		t.Fatalf("snapshot %+v", s)
	}
}

// Split timeslots: each slot runs its own mode. A call starting on one slot
// does not end the other slot's call, and ending one clears only its slot.
func TestSplitSlotsDifferentModes(t *testing.T) {
	tr, c, _ := newT()
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "91", Slot: 1})
	c.add(time.Second)
	tr.TalkStart(mode.AllStar, mode.Talker{Callsign: "50241", Slot: 2})
	s := tr.Snapshot()
	if len(s.Calls) != 2 || s.Calls[0].Kind != mode.BM || s.Calls[1].Kind != mode.AllStar {
		t.Fatalf("both calls should be active: %+v", s)
	}
	c.add(time.Second)
	tr.TalkEndSlot(mode.AllStar, 2)
	s = tr.Snapshot()
	if s.Current == nil || s.Current.Kind != mode.BM || !s.Current.Active || s.Current.Slot != 1 || len(s.Recent) != 1 || s.Recent[0].Kind != mode.AllStar {
		t.Fatalf("TS1 must stay active after TS2 ends: %+v", s)
	}
	// And the other way round.
	tr.TalkStart(mode.AllStar, mode.Talker{Callsign: "50241", Slot: 2})
	c.add(time.Second)
	tr.TalkEndSlot(mode.BM, 1)
	s = tr.Snapshot()
	if s.Current == nil || s.Current.Kind != mode.AllStar || s.Current.Slot != 2 || len(s.Calls) != 0 {
		t.Fatalf("TS2 must stay active after TS1 ends: %+v", s)
	}
	// A new call on a slot replaces that slot's call only.
	tr.TalkStart(mode.BM, mode.Talker{Callsign: "N2CALL", ID: 3456789, Target: "91", Slot: 1})
	c.add(time.Second)
	tr.TalkStart(mode.YSF, mode.Talker{Callsign: "N3CALL", Slot: 2})
	if s = tr.Snapshot(); len(s.Calls) != 2 || s.Calls[0].Call != "N2CALL" || s.Calls[1].Call != "N3CALL" {
		t.Fatalf("snapshot %+v", s)
	}
}

// A call the node lists as heard after it played (or never keyed, "no
// audio") goes into the recent list once, with its flag.
func TestHeardAdds(t *testing.T) {
	tr, c, n := newT()
	st := c.t.Add(-10 * time.Second)
	h := mode.Heard{Mode: mode.DMR, Callsign: "N0CALL", ID: 1234567, Target: "91", Start: st, End: st.Add(3 * time.Second), NoAudio: true}
	tr.Heard(h)
	tr.Heard(h) // the same call again: ignored
	s := tr.Snapshot()
	if len(s.Recent) != 1 || !s.Recent[0].NoAudio || s.Current != nil {
		t.Fatalf("recent %+v", s.Recent)
	}
	if *n != 1 {
		t.Fatalf("changes %d, want 1", *n)
	}
	tr.Heard(mode.Heard{Mode: mode.DMR, Callsign: "N1CALL", Start: c.t, End: c.t.Add(time.Second)})
	s = tr.Snapshot()
	if len(s.Recent) != 2 || s.Recent[0].NoAudio {
		t.Fatalf("recent %+v", s.Recent)
	}
}
