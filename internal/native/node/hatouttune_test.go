package node

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// outTuneEngine is a DMR hat engine whose modes are fakes and whose config is
// saved to a file; set changes the MMDVM config and the config before it.
func outTuneEngine(t *testing.T, active string, set func(*Config)) (*Engine, *tapRF, string) {
	t.Helper()
	return outTuneEngineB(t, active, set, nil)
}

// outTuneEngineB is outTuneEngine with its own Build (nil: fakes).
func outTuneEngineB(t *testing.T, active string, set func(*Config), build func(string, mode.Env, mode.Settings) (mode.Mode, error)) (*Engine, *tapRF, string) {
	t.Helper()
	if build == nil {
		build = func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil }
	}
	cfg := quietConfig()
	delete(cfg.Modes, mode.BM) // its settings are incomplete, and a saved config is validated
	cfg.Modes[mode.EchoTest] = mode.Settings{}
	mc := &MMDVMConfig{RXFreqHz: 441000000, LevelerOn: bp(false)}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	if set != nil {
		set(cfg)
	}
	path := filepath.Join(t.TempDir(), "node.json")
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r := &tapRF{slotRF: slotRF{slots: []int{2}}}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, ConfigPath: path,
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: r, Now: time.Now, AMBE: &toneAMBE{},
		Build: build})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	r.meter = e.hatLvl
	if active != "" {
		if err := e.Select(context.Background(), active, nil); err != nil {
			t.Fatal(err)
		}
	}
	return e, r, path
}

// take sends one call of the radio of n frames (50 a second) at amplitude
// amp (in 100s) and waits until the test has counted it.
func outTake(t *testing.T, e *Engine, r *tapRF, id uint64, n int, amp byte) HatOutTune {
	t.Helper()
	before := len(e.HatOutStatus().Takes)
	r.call(id, n, amp, true)
	hatWait(t, "a take", func() bool { return len(e.HatOutStatus().Takes) == before+1 })
	return e.HatOutStatus()
}

func outActive(e *Engine) string {
	if in := e.activeInstance(); in != nil {
		return in.name
	}
	return ""
}

// Amplitudes (in 100s) and their levels: 12 is about -32.6 dBov, 40 -22.4 and
// 3 -44.9; the target is -38.
func TestHatOutTuneHappyPath(t *testing.T) {
	e, r, _ := outTuneEngine(t, mode.AllStar, nil)
	ctx := context.Background()
	if st := e.HatOutStatus(); st.State != HatOutIdle || len(st.Takes) != 0 {
		t.Fatalf("idle: %+v", st)
	}
	st, err := e.HatOutStart(ctx)
	if err != nil || st.State != HatOutRunning || !st.Parrot || st.Needed != 3 || st.Message == "" {
		t.Fatalf("start: %+v %v", st, err)
	}
	if outActive(e) != mode.EchoTest {
		t.Fatalf("active %q, want the Parrot", outActive(e))
	}
	for i, amp := range []byte{4, 4, 4} { // about -41.4 dBov
		st = outTake(t, e, r, uint64(i+1), 150, amp)
		if !st.Takes[i].OK || st.Takes[i].SpeechSec < 2 {
			t.Fatalf("take %d: %+v", i, st.Takes[i])
		}
	}
	want := toneDb(400)
	if st.State != HatOutResult || st.Result == nil || math.Abs(st.Result.LevelDb-want) > 1 {
		t.Fatalf("result: %+v, want about %.1f", st, want)
	}
	rs := st.Result
	if math.Abs(rs.DiffDb-(want+38)) > 1 || rs.SuggestDb != outSuggest(rs.LevelDb) || rs.TooFar || !strings.Contains(rs.Message, "quieter than the target") {
		t.Errorf("result %+v", rs)
	}
	if rs.SuggestDb <= 0 || rs.SuggestDb > 6 || math.Abs(rs.SuggestDb-(-38-rs.LevelDb)) > 0.26 {
		t.Errorf("suggestion %v for level %v", rs.SuggestDb, rs.LevelDb)
	}
}

func TestHatOutTuneShortTakeRejected(t *testing.T) {
	e, r, _ := outTuneEngine(t, "", nil)
	if _, err := e.HatOutStart(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := outTake(t, e, r, 1, 75, 4) // 1.5 s
	tk := st.Takes[0]
	if tk.OK || st.Usable != 0 || tk.Message != "Too short: I heard 1.5 s of speech and need 2." {
		t.Errorf("take %+v usable %d", tk, st.Usable)
	}
	for i := range 3 {
		st = outTake(t, e, r, uint64(10+i), 150, 4)
	}
	if st.State != HatOutResult || len(st.Takes) != 4 || st.Usable != 3 {
		t.Errorf("after three good takes: %+v", st)
	}
}

func TestHatOutTuneSpreadAsksForMore(t *testing.T) {
	e, r, _ := outTuneEngine(t, "", nil)
	e.HatOutStart(context.Background())
	outTake(t, e, r, 1, 150, 4)        // -41.4
	outTake(t, e, r, 2, 150, 4)        // -41.4
	st := outTake(t, e, r, 3, 150, 12) // -32.6: spread 8.8 dB
	if st.State != HatOutRunning || st.Usable != 3 || st.Needed != 4 {
		t.Fatalf("after a wide spread: %+v", st)
	}
	st = outTake(t, e, r, 4, 150, 12)
	// 4 usable: -41.4 -41.4 -32.6 -32.6 spreads 8.8 still: ask for a fifth.
	if st.State != HatOutRunning || st.Needed != 5 {
		t.Fatalf("after the fourth: %+v", st)
	}
	st = outTake(t, e, r, 5, 150, 4)
	if st.State != HatOutResult || len(st.Takes) != 5 {
		t.Fatalf("after the fifth: %+v", st)
	}
	// Five takes: the median (-41.4), not the mean (-37.9).
	if want := toneDb(400); math.Abs(st.Result.LevelDb-want) > 1 {
		t.Errorf("level %v, want the median %.1f", st.Result.LevelDb, want)
	}
}

func TestHatOutResultMessages(t *testing.T) {
	for _, c := range []struct {
		level   float64
		sug     float64
		far     bool
		message string
	}{
		{-38, 0, false, "You're on target."},
		{-38.5, 0.5, false, "You're on target."},
		{-42, 4, false, "You're 4 dB quieter than the target."},
		{-34.2, -4, false, "You're 4 dB louder than the target."},
		{-46, 8 - 2, true, "You're 8 dB quieter than the target. Change your radio's mic gain one step and run the test again."},
		{-30, -8, true, "You're 8 dB louder than the target. Change your radio's mic gain one step and run the test again."},
		{-60, 6, true, "You're 22 dB quieter than the target. Change your radio's mic gain one step and run the test again."}, // clamped to +6
		{-10, -12, true, "You're 28 dB louder than the target. Change your radio's mic gain one step and run the test again."},
	} {
		r := hatOutResult(c.level)
		if r.Message != c.message || r.TooFar != c.far || r.SuggestDb != c.sug {
			t.Errorf("level %v: %+v, want %v %v %q", c.level, r, c.sug, c.far, c.message)
		}
	}
}

func TestHatOutApplySavesAndDoneRestores(t *testing.T) {
	e, r, path := outTuneEngine(t, mode.AllStar, nil)
	ctx := context.Background()
	if _, err := e.HatOutApply(ctx); err == nil {
		t.Error("apply with no result")
	}
	e.HatOutStart(ctx)
	for i := range 3 {
		outTake(t, e, r, uint64(i+1), 150, 4)
	}
	res := e.HatOutStatus().Result
	st, err := e.HatOutApply(ctx)
	if err != nil || st.State != HatOutDone || !st.Applied || st.Message != "Talk on the Parrot to hear it." || st.OutLevelDb != res.SuggestDb {
		t.Fatalf("apply: %+v %v", st, err)
	}
	if got := e.Config().Station.Radio.MMDVM.Resolved().OutLevelDb; got != res.SuggestDb {
		t.Errorf("config %v, want %v", got, res.SuggestDb)
	}
	saved, err := LoadConfig(path)
	if err != nil || saved.Station.Radio.MMDVM.Resolved().OutLevelDb != res.SuggestDb {
		t.Errorf("saved config: %v %+v", err, saved.Station.Radio.MMDVM)
	}
	r.mu.Lock()
	live := r.out
	r.mu.Unlock()
	if live != res.SuggestDb || e.HatLevelNow().OutLevelDb != res.SuggestDb {
		t.Errorf("live level %v", live)
	}
	if outActive(e) != mode.EchoTest {
		t.Errorf("active %q before Done", outActive(e))
	}
	st, err = e.HatOutEnd(ctx)
	if err != nil || st.State != HatOutIdle || outActive(e) != mode.AllStar {
		t.Errorf("done: %+v %v active %q", st, err, outActive(e))
	}
	if e.Config().Station.Active == nil || e.Config().Station.Active.Mode != mode.AllStar {
		t.Errorf("the saved active mode %+v", e.Config().Station.Active)
	}
}

func TestHatOutCancelRestoresAndChangesNothing(t *testing.T) {
	e, r, _ := outTuneEngine(t, mode.AllStar, func(c *Config) { c.Station.Radio.MMDVM.OutLevelDb = fp(2) })
	ctx := context.Background()
	e.HatOutStart(ctx)
	for i := range 3 {
		outTake(t, e, r, uint64(i+1), 150, 4)
	}
	st, err := e.HatOutEnd(ctx)
	if err != nil || st.State != HatOutIdle || len(st.Takes) != 0 || st.Applied || st.Result != nil {
		t.Fatalf("cancel: %+v %v", st, err)
	}
	if outActive(e) != mode.AllStar || e.Config().Station.Radio.MMDVM.Resolved().OutLevelDb != 2 {
		t.Errorf("active %q, out level %v", outActive(e), e.Config().Station.Radio.MMDVM.Resolved().OutLevelDb)
	}
	// A take after the end is not counted.
	r.call(9, 150, 4, true)
	time.Sleep(100 * time.Millisecond)
	if len(e.HatOutStatus().Takes) != 0 {
		t.Error("a take after the end")
	}
}

// With nothing active the node goes back to nothing; on the Parrot already it
// is not switched and stays there; a mode chosen meanwhile is not overridden.
func TestHatOutParrotSwitching(t *testing.T) {
	ctx := context.Background()
	e, _, _ := outTuneEngine(t, "", nil)
	e.HatOutStart(ctx)
	if outActive(e) != mode.EchoTest {
		t.Fatalf("active %q", outActive(e))
	}
	e.HatOutEnd(ctx)
	if outActive(e) != "" {
		t.Errorf("restored to %q, want none", outActive(e))
	}

	e, _, _ = outTuneEngine(t, mode.EchoTest, nil)
	e.HatOutStart(ctx)
	e.HatOutEnd(ctx)
	if outActive(e) != mode.EchoTest {
		t.Errorf("on the Parrot before: %q after", outActive(e))
	}

	e, _, _ = outTuneEngine(t, mode.AllStar, nil)
	e.HatOutStart(ctx)
	if err := e.Select(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	e.HatOutEnd(ctx)
	if outActive(e) != mode.BM {
		t.Errorf("the operator's choice was replaced by %q", outActive(e))
	}
}

func TestHatOutParrotNotSetUp(t *testing.T) {
	e, _, _ := outTuneEngineB(t, mode.AllStar, nil, func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
		if n == mode.EchoTest {
			return nil, context.DeadlineExceeded
		}
		return modetest.New(n), nil
	})
	st, err := e.HatOutStart(context.Background())
	if err != nil || st.State != HatOutRunning || st.Parrot || st.Notice == "" || outActive(e) != mode.AllStar {
		t.Errorf("%+v %v active %q", st, err, outActive(e))
	}
	e.HatOutEnd(context.Background())
	if outActive(e) != mode.AllStar {
		t.Errorf("active %q", outActive(e))
	}
}

// The takes are measured before the outgoing level, so the suggestion is the
// same whatever outLevelDb is set to now.
func TestHatOutSuggestionIgnoresCurrentLevel(t *testing.T) {
	e, r, _ := outTuneEngine(t, "", nil)
	ctx := context.Background()
	run := func(base uint64) float64 {
		t.Helper()
		e.HatOutStart(ctx)
		for i := range 3 {
			outTake(t, e, r, base+uint64(i), 150, 4)
		}
		return e.HatOutStatus().Result.SuggestDb
	}
	first := run(1)
	e.HatOutApply(ctx)
	e.HatOutEnd(ctx)
	if e.Config().Station.Radio.MMDVM.Resolved().OutLevelDb != first {
		t.Fatal("not applied")
	}
	if second := run(100); second != first {
		t.Errorf("the suggestion moved from %v to %v with the level set", first, second)
	}
}

func TestHatOutStartAgainAndStale(t *testing.T) {
	e, r, _ := outTuneEngine(t, mode.AllStar, nil)
	ctx := context.Background()
	e.HatOutStart(ctx)
	for i := range 3 {
		outTake(t, e, r, uint64(i+1), 150, 4)
	}
	st, _ := e.HatOutStart(ctx) // again from the result: takes are cleared, the mode to restore is kept
	if st.State != HatOutRunning || len(st.Takes) != 0 || st.Result != nil {
		t.Fatalf("again: %+v", st)
	}
	if e.hatOutStale(time.Now()) || !e.hatOutStale(time.Now().Add(HatOutIdleMax)) {
		t.Error("stale check")
	}
	e.HatOutEnd(ctx)
	if outActive(e) != mode.AllStar {
		t.Errorf("active %q", outActive(e))
	}
	if e.hatOutStale(time.Now().Add(time.Hour)) {
		t.Error("an idle test is stale")
	}
}

func TestHatOutNoHat(t *testing.T) {
	g := newRig(t, quietConfig())
	if _, err := g.e.HatOutStart(context.Background()); err == nil {
		t.Error("start without a hat")
	}
	if st := g.e.HatOutStatus(); st.State != HatOutIdle {
		t.Errorf("%+v", st)
	}
}
