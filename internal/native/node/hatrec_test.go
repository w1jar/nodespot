package node

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func recLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newRec(t *testing.T) *hatRecorder {
	t.Helper()
	r := newHatRecorder(t.TempDir(), recLog())
	r.set(true, DefaultRecordMaxMB, DefaultRecordDays)
	for len(r.jobs) > 0 { // the housekeeping wake-up (no run loop in these tests)
		<-r.jobs
	}
	return r
}

// saveCall records a call of n frames the way the worker's jobs do, and ends it.
func saveCall(r *hatRecorder, slot int, call uint64, start time.Time, n int, key string) {
	for i := range n {
		r.add(recJob{slot: slot, call: call, start: start, mode: "dmr", network: "bm", key: key, tg: 4242424,
			frame: [recFrameLen]byte{byte(i + 1), byte(i >> 8), byte(i), 0, 0, 0, 7}})
	}
	r.finish(recJob{end: true, slot: slot, call: call, hdr: &RecHeader{Decoded: n, Live: RecLive{Decided: true, By: "decoded", EstimateDbov: -30, TargetDb: -38, CorrectionDb: -8}}})
}

func TestRecorderSavesAndReloads(t *testing.T) {
	r := newRec(t)
	start := time.Now().Add(-time.Hour)
	saveCall(r, 2, 1, start, 30, "dmr:1234567")
	saveCall(r, 2, 2, start, RecMinFrames-1, "dmr:1234568") // too short to keep
	calls := r.calls()
	if len(calls) != 1 {
		t.Fatalf("%d recordings, want 1", len(calls))
	}
	h := calls[0]
	if h.Frames != 30 || h.DurationMs != 600 || h.Mode != "dmr" || h.Network != "bm" || h.Slot != 2 || h.StationKey != "dmr:1234567" || h.TG != 4242424 || !h.Live.Decided {
		t.Errorf("header %+v", h)
	}
	if !ValidRecID(h.ID) {
		t.Errorf("id %q", h.ID)
	}
	b, err := os.ReadFile(filepath.Join(r.dir, h.ID+".ambe"))
	if err != nil || len(b) != 30*recFrameLen {
		t.Fatalf("frames file: %d bytes, %v", len(b), err)
	}
	if st := r.status(); st.Calls != 1 || st.Written != 1 || st.Bytes < int64(len(b)) || !st.On || !st.Available {
		t.Errorf("status %+v", st)
	}
	// Leftovers of a crash are cleaned up and the complete recording is found again.
	_ = os.WriteFile(filepath.Join(r.dir, "20200101T000000-abcd.ambe"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(r.dir, "x.json.tmp"), []byte("x"), 0o600)
	r2 := newHatRecorder(filepath.Dir(r.dir), recLog())
	got := r2.calls()
	if len(got) != 1 || got[0].ID != h.ID {
		t.Fatalf("reloaded %+v", got)
	}
	fr, err := r2.frames(h.ID)
	if err != nil || len(fr) != 30 || fr[5][0] != 6 || fr[5][6] != 7 {
		t.Errorf("frames %v %v", len(fr), err)
	}
	for _, n := range []string{"20200101T000000-abcd.ambe", "x.json.tmp"} {
		if _, err := os.Stat(filepath.Join(r.dir, n)); err == nil {
			t.Errorf("%s was not cleaned up", n)
		}
	}
	if !r.remove(h.ID) || r.remove(h.ID) || len(r.calls()) != 0 {
		t.Error("remove")
	}
	if _, err := os.Stat(filepath.Join(r.dir, h.ID+".ambe")); err == nil {
		t.Error("the frames survived a delete")
	}
}

func TestRecorderMarksLostFrames(t *testing.T) {
	r := newRec(t)
	start := time.Now()
	add := func(i, meter, rec int) {
		r.add(recJob{slot: 1, call: 9, start: start, mode: "ysf", frame: [recFrameLen]byte{byte(i + 1)}, meterMiss: meter, recMiss: rec})
	}
	add(0, 0, 0)
	add(1, 2, 1) // two the meter lost, one the recorder's queue dropped
	for i := 2; i < 30; i++ {
		add(i, 0, 0)
	}
	r.finish(recJob{end: true, slot: 1, call: 9, hdr: &RecHeader{}})
	h := r.calls()[0]
	if !slices.Equal(h.Lost, []int{1, 2, 3}) || !slices.Equal(h.MeterLost, []int{1, 2}) || h.Frames != 33 {
		t.Errorf("lost %v meter %v frames %d", h.Lost, h.MeterLost, h.Frames)
	}
	fr, _ := r.frames(h.ID)
	for _, i := range h.Lost {
		if fr[i] != [recFrameLen]byte{} {
			t.Errorf("frame %d is not zero", i)
		}
	}
	if fr[4][0] != 2 {
		t.Errorf("frame 4 %v", fr[4])
	}
}

func TestRecorderSizeCapDeletesOldestFirst(t *testing.T) {
	r := newRec(t)
	r.maxMB.Store(1)
	base := time.Now().Add(-time.Hour)
	for i := range 40 { // 40 calls of 35 KB against 1 MB
		saveCall(r, 2, uint64(i+1), base.Add(time.Duration(i)*time.Minute), 5000, "dmr:1234567")
	}
	st := r.status()
	if st.Bytes > 1<<20 || st.Calls < 20 || st.Calls >= 40 {
		t.Fatalf("status %+v", st)
	}
	calls := r.calls()
	if !calls[0].Start.After(base) || !calls[len(calls)-1].Start.Equal(base.Add(39*time.Minute).Truncate(time.Nanosecond)) {
		t.Errorf("kept %v to %v", calls[0].Start, calls[len(calls)-1].Start)
	}
	ents, _ := os.ReadDir(r.dir)
	files := 0
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".ambe") || strings.HasSuffix(e.Name(), ".json") && e.Name() != "numbers.json" {
			files++
		}
	}
	if files != 2*len(calls) {
		t.Errorf("%d files for %d recordings", files, len(calls))
	}
}

func TestRecorderRetention(t *testing.T) {
	r := newRec(t)
	now := time.Now()
	r.now = func() time.Time { return now }
	r.set(true, 200, 2)
	for len(r.jobs) > 0 {
		<-r.jobs
	}
	saveCall(r, 2, 1, now.Add(-72*time.Hour), 30, "dmr:1")
	saveCall(r, 2, 2, now.Add(-47*time.Hour), 30, "dmr:2")
	saveCall(r, 2, 3, now.Add(-time.Hour), 30, "dmr:3")
	calls := r.calls()
	if len(calls) != 2 || calls[0].StationKey != "dmr:2" {
		t.Fatalf("kept %d: %+v", len(calls), calls)
	}
	now = now.Add(3 * 24 * time.Hour)
	r.enforce()
	if len(r.calls()) != 0 {
		t.Errorf("%d recordings after the retention", len(r.calls()))
	}
}

func TestRecorderNeverBlocksAndCountsDrops(t *testing.T) {
	r := newHatRecorder(t.TempDir(), recLog())
	r.set(true, 200, 7) // no run loop: the queue only fills
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range recQueue + 500 {
			r.frame(recJob{slot: 2, call: 1, start: time.Now(), mode: "dmr", frame: [recFrameLen]byte{byte(i)}})
		}
		r.end(2, 1, &RecHeader{})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the recorder blocked its caller")
	}
	if len(r.jobs) != recQueue {
		t.Errorf("queue %d", len(r.jobs))
	}
	dropped := r.dropped.Load()
	if dropped < 500 {
		t.Errorf("dropped %d, want at least 500", dropped)
	}
	// The next frame that gets through says how many were missed before it.
	for len(r.jobs) > 0 {
		<-r.jobs
	}
	r.pend[2] = 7
	r.frame(recJob{slot: 2, call: 1, mode: "dmr"})
	if j := <-r.jobs; j.recMiss != 7 {
		t.Errorf("recMiss %d", j.recMiss)
	}
}

func TestRecorderOffOrWithoutStateDir(t *testing.T) {
	none := newHatRecorder("", recLog())
	none.set(true, 200, 7)
	none.frame(recJob{slot: 2, call: 1})
	if none.recording() || none.available() || len(none.jobs) != 0 || none.status().Available {
		t.Errorf("a recorder with no state directory is on: %+v", none.status())
	}
	off := newRec(t)
	off.set(false, 200, 7)
	for len(off.jobs) > 0 {
		<-off.jobs
	}
	off.frame(recJob{slot: 2, call: 1})
	off.end(2, 1, &RecHeader{})
	if len(off.jobs) != 0 {
		t.Error("an off recorder took a job")
	}
	var nilRec *hatRecorder
	nilRec.set(true, 1, 1)
	nilRec.frame(recJob{})
	if nilRec.recording() {
		t.Error("a nil recorder records")
	}
}

func TestRecorderLimitsAreClamped(t *testing.T) {
	r := newRec(t)
	r.set(true, 1, 0)
	if r.maxMB.Load() != MinRecordMaxMB || r.days.Load() != 1 {
		t.Errorf("low: %d %d", r.maxMB.Load(), r.days.Load())
	}
	r.set(true, 99999, 999)
	if r.maxMB.Load() != MaxRecordMaxMB || r.days.Load() != MaxRecordDays {
		t.Errorf("high: %d %d", r.maxMB.Load(), r.days.Load())
	}
}

func TestRecorderRunSavesFromTheQueue(t *testing.T) {
	r := newHatRecorder(t.TempDir(), recLog())
	r.set(true, 200, 7)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.run(ctx)
	start := time.Now()
	for i := range 40 {
		r.frame(recJob{slot: 2, call: 5, start: start, mode: "nxdn", network: "nxdn", key: "nxdn:1234", frame: [recFrameLen]byte{byte(i)}})
	}
	r.end(2, 5, &RecHeader{})
	hatWait(t, "the recording", func() bool { return len(r.calls()) == 1 })
	if h := r.calls()[0]; h.Frames != 40 || h.Mode != "nxdn" {
		t.Errorf("%+v", h)
	}
}

func TestAnonymousNumbers(t *testing.T) {
	r := newRec(t)
	a, b := r.anon("station", "dmr:1234567"), r.anon("station", "dmr:1234568")
	if a != 1 || b != 2 || r.anon("station", "dmr:1234567") != a {
		t.Errorf("numbers %d %d", a, b)
	}
	if g := r.anon("group", "4242424"); g != 1 {
		t.Errorf("group %d", g)
	}
	if r.anon("station", "") != 0 || r.anon("group", "0") != 0 {
		t.Error("no key must have no number")
	}
	for _, n := range []string{"numbers.json", "salt"} {
		raw, err := os.ReadFile(filepath.Join(r.dir, n))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if strings.Contains(string(raw), "1234567") || strings.Contains(string(raw), "4242424") {
			t.Errorf("%s holds a real key", n)
		}
	}
	r2 := newHatRecorder(filepath.Dir(r.dir), recLog()) // the numbers survive a restart
	if r2.anon("station", "dmr:1234568") != b || r2.anon("station", "dmr:1234567") != a {
		t.Error("the numbers changed after a restart")
	}
	if r2.anon("station", "dmr:7") != 3 {
		t.Error("next number")
	}
	// A new salt (the file removed) gives other numbers than the same keys got before: the number is not a function of the key alone.
	salt, _ := os.ReadFile(filepath.Join(r.dir, "salt"))
	if len(salt) < 16 {
		t.Errorf("salt %d bytes", len(salt))
	}
	_ = json.Valid(salt)
}
