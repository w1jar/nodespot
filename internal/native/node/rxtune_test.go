package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

type testTuner struct {
	mode          string
	mu            sync.Mutex
	again, closed int
}

func (t *testTuner) Status() RXTune {
	return RXTune{Mode: t.mode, State: "done", OffsetHz: 300, Result: &RXTuneResult{OffsetHz: 300, LoHz: 200, HiHz: 400}}
}
func (t *testTuner) Again() { t.mu.Lock(); t.again++; t.mu.Unlock() }
func (t *testTuner) Close() { t.mu.Lock(); t.closed++; t.mu.Unlock() }
func (t *testTuner) counts() (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.again, t.closed
}

// tuneEngine is an engine on the mmdvm preset with a config file; tn, when
// set, is the tuner of the tuning mode (no modem then).
func tuneEngine(t *testing.T, tn RXTuner, freq uint32) (*Engine, string, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	cfg := quietConfig()
	cfg.Modes = nil
	cfg.Station.DMRID = 1234567
	cc, off := 3, 100
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{RXFreqHz: freq, TXFreqHz: freq, DMRRXOffsetHz: &off, ColorCode: &cc}}
	path := filepath.Join(dir, "node.json")
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	var restarts atomic.Int32
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	o := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, ConfigPath: path,
		StateDir: dir, RadioChanged: func() { restarts.Add(1) }, Now: time.Now, RXTuner: tn,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil }}
	if tn == nil {
		m := &testModem{st: radio.ModemStatus{Open: true}}
		o.Modem, o.ModemConfig = m, cfg.Station.Radio.MMDVM.ResolvedFor(cfg.Station)
	}
	e, err := New(cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, dir, &restarts
}

func waitCount(t *testing.T, c *atomic.Int32, n int32) {
	t.Helper()
	for i := 0; i < 200 && c.Load() < n; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if got := c.Load(); got != n {
		t.Fatalf("%d restarts, want %d", got, n)
	}
}

func TestRXTuneStartWritesMarker(t *testing.T) {
	e, dir, restarts := tuneEngine(t, nil, 433_500_000)
	s := NewServer(e, ServerOptions{})
	r := do(t, s, OpRXTune, map[string]any{"action": "status"})
	if !r.OK {
		t.Fatal(r.Error)
	}
	b := string(mustJSON(t, r.Data))
	for _, k := range []string{`"active":false`, `"savedHz":100`, `"rxFreqHz":433500000`, `"colorCode":3`} {
		if !strings.Contains(b, k) {
			t.Errorf("status lacks %s: %s", k, b)
		}
	}
	if strings.Contains(b, "unavailable") {
		t.Errorf("unavailable: %s", b)
	}
	for _, a := range []string{"save", "discard", "again"} {
		if r := do(t, s, OpRXTune, map[string]any{"action": a, "offsetHz": 5}); r.OK {
			t.Errorf("%s outside the tuning mode succeeded", a)
		}
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "start"}); !r.OK {
		t.Fatal(r.Error)
	}
	waitCount(t, restarts, 1)
	if !TakeRXTuneMarker(dir, time.Now()) {
		t.Error("no fresh marker after start")
	}
	if _, err := os.Stat(filepath.Join(dir, RXTuneMarker)); !os.IsNotExist(err) {
		t.Error("the marker is still there after it was taken")
	}
	if TakeRXTuneMarker(dir, time.Now()) {
		t.Error("the marker was taken twice")
	}
}

func TestRXTuneUnavailable(t *testing.T) {
	e, _, restarts := tuneEngine(t, nil, 0)
	if u := e.RXTune().Unavailable; !strings.Contains(u, "receive frequency") {
		t.Errorf("unavailable %q", u)
	}
	if err := e.StartRXTune(); err == nil {
		t.Error("started with no receive frequency")
	}
	time.Sleep(20 * time.Millisecond)
	if restarts.Load() != 0 {
		t.Error("restarted")
	}
}

func TestRXTuneMarkerAge(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, RXTuneMarker)
	now := time.Now()
	for _, c := range []struct {
		at   time.Time
		want bool
	}{{now.Add(-time.Minute), true}, {now.Add(-RXTuneMarkerAge - time.Second), false}, {now.Add(time.Hour), false}} {
		if err := os.WriteFile(p, []byte(c.at.UTC().Format(time.RFC3339Nano)), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := TakeRXTuneMarker(dir, now); got != c.want {
			t.Errorf("marker at %v: %v", now.Sub(c.at), got)
		}
	}
	if err := os.WriteFile(p, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if TakeRXTuneMarker(dir, now) || TakeRXTuneMarker("", now) {
		t.Error("junk or no dir starts the tuner")
	}
}

func TestRXTuneSave(t *testing.T) {
	tn := &testTuner{mode: HatDMR}
	e, _, restarts := tuneEngine(t, tn, 433_500_000)
	s := NewServer(e, ServerOptions{})
	st := e.RXTune()
	if !st.Active || st.State != "done" || st.Result == nil || st.SavedHz != 100 || st.Until.IsZero() {
		t.Errorf("status %+v", st)
	}
	if mi := e.ModemInfo(); !mi.Tuning || mi.Running {
		t.Errorf("modem info %+v", mi)
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "start"}); r.OK {
		t.Error("start in the tuning mode succeeded")
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "again"}); !r.OK {
		t.Fatal(r.Error)
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "save"}); r.OK {
		t.Error("save without an offset succeeded")
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "save", "offsetHz": MaxMMDVMOffsetHz + 1}); r.OK {
		t.Error("save out of range succeeded")
	}
	if r := do(t, s, OpRXTune, map[string]any{"action": "save", "offsetHz": 300}); !r.OK {
		t.Fatal(r.Error)
	}
	waitCount(t, restarts, 1)
	c, err := LoadConfig(e.o.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := *c.Station.Radio.MMDVM.DMRRXOffsetHz; got != 300 {
		t.Errorf("saved %d", got)
	}
	if again, closed := tn.counts(); again != 1 || closed != 1 {
		t.Errorf("again %d, closed %d", again, closed)
	}
	// A second end restarts nothing more.
	if err := e.EndRXTune(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if restarts.Load() != 1 {
		t.Error("restarted twice")
	}
}

func TestRXTuneDiscard(t *testing.T) {
	tn := &testTuner{mode: HatDMR}
	e, _, restarts := tuneEngine(t, tn, 433_500_000)
	if r := do(t, NewServer(e, ServerOptions{}), OpRXTune, map[string]any{"action": "discard"}); !r.OK {
		t.Fatal(r.Error)
	}
	waitCount(t, restarts, 1)
	c, err := LoadConfig(e.o.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := *c.Station.Radio.MMDVM.DMRRXOffsetHz; got != 100 {
		t.Errorf("offset changed to %d", got)
	}
	if _, closed := tn.counts(); closed != 1 {
		t.Errorf("closed %d", closed)
	}
}

// The result is saved for the mode the tuner measured, also when the hat's
// mode was changed in the settings since.
func TestRXTuneSaveMode(t *testing.T) {
	tn := &testTuner{mode: HatNXDN}
	e, _, restarts := tuneEngine(t, tn, 433_500_000)
	if r := e.RXTune(); r.Mode != HatNXDN || r.SavedHz != 0 {
		t.Errorf("mode %q, saved %d; want nxdn, 0", r.Mode, r.SavedHz)
	}
	if r := do(t, NewServer(e, ServerOptions{}), OpRXTune, map[string]any{"action": "save", "offsetHz": 650}); !r.OK {
		t.Fatal(r.Error)
	}
	waitCount(t, restarts, 1)
	c, err := LoadConfig(e.o.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	m := c.Station.Radio.MMDVM
	if m.NXDNRXOffsetHz == nil || *m.NXDNRXOffsetHz != 650 || *m.DMRRXOffsetHz != 100 || m.HatMode != "" {
		t.Errorf("saved %+v", m)
	}
}
