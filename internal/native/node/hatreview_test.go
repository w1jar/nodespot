package node

import (
	"context"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reviewEngine is a node with the recorder on and two recorded calls from two
// stations (a loud one and a quiet one).
func reviewEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	hatTestState = t.TempDir()
	hatTestMC = func(mc *MMDVMConfig) { mc.RecordCalls = bp(true) }
	t.Cleanup(func() { hatTestState, hatTestMC = "", nil })
	e, r := hatModeEngine(t, &toneAMBE{}, "", nil)
	r.tg = 4242424
	r.hi = 0xF0 // a gain index that reads as speech, as the hold's start needs
	r.netCall(1, 1234567, 999, 150, 150)
	r.netCall(2, 1234568, 999, 150, 3)
	hatWait(t, "the recordings", func() bool { return e.HatLevelNow().Recorder.Calls == 2 })
	return e, hatTestState
}

func review[T any](t *testing.T, e *Engine, a ReviewArgs) *T {
	t.Helper()
	v, err := e.HatReview(context.Background(), a)
	if err != nil {
		t.Fatalf("%s: %v", a.Action, err)
	}
	out, ok := v.(*T)
	if !ok {
		t.Fatalf("%s: %T", a.Action, v)
	}
	return out
}

// hasCaller checks that the JSON of v names the caller and the talkgroup
// (and carries no station key).
func hasCaller(t *testing.T, what string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	for _, want := range []string{"\"caller\":\"1234567\"", "\"callerId\":1234567", "\"tg\":4242424"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s: %.300s", what, want, b)
		}
	}
	if strings.Contains(string(b), "stationKey") {
		t.Errorf("%s shows the station key", what)
	}
}

func TestReviewCaller(t *testing.T) {
	for _, c := range []struct {
		h  RecHeader
		cs string
		id uint32
	}{
		{RecHeader{Mode: "dmr", StationKey: "dmr:1234567"}, "1234567", 1234567},
		{RecHeader{Mode: "dmr", StationKey: "dmr:1234567", Src: " n0call ", SrcID: 1234567}, "N0CALL", 1234567},
		{RecHeader{Mode: "nxdn", StationKey: "nxdn:1234"}, "1234", 1234},
		{RecHeader{Mode: "ysf", StationKey: "ysf:N1CALL"}, "N1CALL", 0},
		{RecHeader{Mode: "dmr"}, "", 0},
	} {
		if cs, id := reviewCaller(c.h); cs != c.cs || id != c.id {
			t.Errorf("%+v: %q %d, want %q %d", c.h, cs, id, c.cs, c.id)
		}
	}
}

func TestReviewListAndReplay(t *testing.T) {
	e, dir := reviewEngine(t)
	l := review[ReviewList](t, e, ReviewArgs{Action: "list"})
	if len(l.Calls) != 2 || !l.Recorder.On || !l.Recorder.Available || l.Recorder.Written != 2 || l.Recorder.Dropped != 0 {
		t.Fatalf("list %+v", l.Recorder)
	}
	c := l.Calls[1] // newest first
	if c.Caller != "1234567" || c.CallerID != 1234567 || l.Calls[0].Caller != "1234568" || c.TG != 4242424 || c.Mode != "dmr" || c.Frames != 150 || c.DurationMs != 3000 || c.Replay != nil {
		t.Errorf("call %+v", c)
	}
	hasCaller(t, "list", l.Calls[1])

	r := review[ReviewList](t, e, ReviewArgs{Action: "replay"})
	quiet, loud := r.Calls[0], r.Calls[1]
	if loud.Replay == nil || loud.Replay.Start != StartHeld || loud.Replay.AvgGainDb > -8 || loud.Replay.CallDbov == nil || loud.Replay.OutDbov == nil || loud.Replay.Hold != "decoded" {
		t.Errorf("loud %+v", loud.Replay)
	}
	if quiet.Replay == nil || quiet.Replay.AvgGainDb <= 0 {
		t.Errorf("quiet %+v", quiet.Replay)
	}
	if got := *loud.Replay.OutDbov; math.Abs(got-DefaultLevelParams().TargetDb) > 5 {
		t.Errorf("loud out %v", got)
	}
	if len(r.Summary.Replay) != 1 || r.Summary.Replay[0].Mode != "dmr" || r.Summary.Replay[0].Calls != 2 || r.Summary.Calls != 2 {
		t.Errorf("summary %+v", r.Summary)
	}
	hasCaller(t, "replay", r.Calls[1])

	// Other settings give other numbers: a different target.
	p := DefaultLevelParams()
	p.TargetDb = -30
	r2 := review[ReviewList](t, e, ReviewArgs{Action: "replay", Params: &p})
	if r2.Params.TargetDb != -30 || r2.Calls[1].Replay.AvgGainDb <= loud.Replay.AvgGainDb {
		t.Errorf("target -30: %+v", r2.Calls[1].Replay)
	}
	// The real key is on the node, in the header only.
	hdr, _ := os.ReadFile(filepath.Join(dir, "levelreview", c.ID+".json"))
	if !strings.Contains(string(hdr), "dmr:1234567") {
		t.Errorf("header %s", hdr)
	}
	// The on-disk files are under the state directory, not anywhere else.
	if _, err := os.Stat(filepath.Join(dir, "levelreview", c.ID+".ambe")); err != nil {
		t.Error(err)
	}
}

func TestReviewWAVAndPlay(t *testing.T) {
	e, _ := reviewEngine(t)
	id := review[ReviewList](t, e, ReviewArgs{Action: "list"}).Calls[1].ID
	w := review[ReviewWAV](t, e, ReviewArgs{Action: "wav", ID: id})
	if len(w.WAV) < 44 || string(w.WAV[:4]) != "RIFF" || string(w.WAV[8:12]) != "WAVE" || w.Seconds < 2.9 {
		t.Fatalf("wav %d bytes %v s", len(w.WAV), w.Seconds)
	}
	if rate := binary.LittleEndian.Uint32(w.WAV[24:28]); rate != 8000 {
		t.Errorf("rate %d", rate)
	}
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "wav", ID: "20200101T000000-abcd"}); err == nil {
		t.Error("an unknown id")
	}
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "wav", ID: "../../etc/passwd"}); err == nil {
		t.Error("a path as the id")
	}
	// The test radio has no announce path: playing on the radio is refused, not faked.
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "play", ID: id}); err == nil {
		t.Error("play on a node with no hat")
	}
}

func TestReviewRatingsExportAndDelete(t *testing.T) {
	e, dir := reviewEngine(t)
	calls := review[ReviewList](t, e, ReviewArgs{Action: "list"}).Calls
	id0, id1 := calls[1].ID, calls[0].ID // the loud call and the quiet one
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "rate", ID: id0, Verdict: "great"}); err == nil {
		t.Error("a bad verdict")
	}
	p := DefaultLevelParams()
	p.TargetDb = -35
	long := strings.Repeat("x", 500)
	r1 := review[Rating](t, e, ReviewArgs{Action: "rate", ID: id0, Verdict: "good", Note: " fine ", Params: &p})
	review[Rating](t, e, ReviewArgs{Action: "rate", ID: id0, Verdict: "loud", Note: long})
	review[Rating](t, e, ReviewArgs{Action: "rate", ID: id1, Verdict: "quiet"})
	if r1.Note != "fine" || r1.Params.TargetDb != -35 || r1.CallID != id0 || r1.Caller != "1234567" || r1.At.IsZero() || r1.Result.Start == "" {
		t.Errorf("rating %+v", r1)
	}
	l := review[ReviewList](t, e, ReviewArgs{Action: "list"})
	if len(l.Calls[1].Ratings) != 2 || len(l.Calls[0].Ratings) != 1 || len(l.Calls[1].Ratings[1].Note) > RatingNoteMax {
		t.Errorf("ratings %+v", l.Calls[1].Ratings)
	}
	if l.Summary.Ratings != (RatingCounts{Good: 1, Quiet: 1, Loud: 1}) {
		t.Errorf("counts %+v", l.Summary.Ratings)
	}
	// Ratings are on disk and a restart finds them.
	if b, err := os.ReadFile(filepath.Join(dir, "levelreview", "ratings.jsonl")); err != nil || strings.Count(string(b), "\n") != 3 {
		t.Errorf("ratings.jsonl: %q %v", b, err)
	}

	x := review[ReviewExport](t, e, ReviewArgs{Action: "export"})
	if x.Format != "nodespot-level-review" || x.Version != 3 || x.NodeVersion == "" || len(x.Calls) != 2 || x.Live.Defaults != DefaultLevelParams() {
		t.Fatalf("export %+v", x)
	}
	ec := x.Calls[0] // the export is oldest first
	if ec.Replay == nil || len(ec.Curve) != 6 || len(ec.Ratings) != 2 || ec.Caller != "1234567" || ec.TG != 4242424 {
		t.Errorf("call %+v curve %d", ec.Replay, len(ec.Curve))
	}
	b, _ := json.Marshal(x)
	hasCaller(t, "export", x.Calls[0])
	for _, bad := range []string{"\"wav\"", "ambe", "frames\":[", "stationKey"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("export has %q", bad)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(string(ReviewCSV(x)))).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("csv %d rows: %v", len(rows), err)
	}
	for _, row := range rows {
		if len(row) != len(rows[0]) {
			t.Errorf("row %v", row)
		}
	}
	if h := strings.Join(rows[0][:7], ","); h != "id,start,mode,network,caller,caller_id,tg" || rows[1][4] != "1234567" || rows[1][6] != "4242424" {
		t.Errorf("csv caller columns %v", rows[:2])
	}

	// Deleting a recording keeps its ratings (as the export's orphans) and
	// deleting all clears the recordings.
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "delete", ID: id0}); err != nil {
		t.Fatal(err)
	}
	x = review[ReviewExport](t, e, ReviewArgs{Action: "export"})
	if len(x.Calls) != 1 || len(x.Orphaned) != 2 {
		t.Errorf("after delete: %d calls %d orphans", len(x.Calls), len(x.Orphaned))
	}
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "delete", All: true}); err != nil {
		t.Fatal(err)
	}
	if l := review[ReviewList](t, e, ReviewArgs{Action: "list"}); len(l.Calls) != 0 || l.Recorder.Calls != 0 || l.Recorder.Bytes != 0 {
		t.Errorf("after delete all: %+v", l.Recorder)
	}
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "delete", ID: id1}); err == nil {
		t.Error("deleting a deleted call")
	}
}

func TestReviewWithoutStateDirOrRecorder(t *testing.T) {
	hatTestState, hatTestMC = "", nil
	e, _ := hatModeEngine(t, &toneAMBE{}, "", nil)
	l := review[ReviewList](t, e, ReviewArgs{Action: "list"})
	if l.Recorder.Available || len(l.Calls) != 0 {
		t.Errorf("%+v", l.Recorder)
	}
	if _, err := e.HatReview(context.Background(), ReviewArgs{Action: "replay"}); err == nil {
		t.Error("a replay with no recorder")
	}
}

func TestRecorderOffRecordsNothing(t *testing.T) {
	hatTestState = t.TempDir()
	hatTestMC = nil
	t.Cleanup(func() { hatTestState = "" })
	e, r := hatModeEngine(t, &toneAMBE{}, "", nil)
	r.netCall(1, 1234567, 999, 60, 150)
	hatWait(t, "the meter", func() bool { return len(e.hatLvl.netJobs) == 0 })
	time.Sleep(100 * time.Millisecond)
	if st := e.HatLevelNow().Recorder; st.On || st.Calls != 0 || st.Written != 0 {
		t.Errorf("the recorder is off by default: %+v", st)
	}
}
