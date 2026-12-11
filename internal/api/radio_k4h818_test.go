package api_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
)

// k4h818Fake stands in for the node's K4H818 sessions.
type k4h818Fake struct {
	mu    sync.Mutex
	calls []*k4h818.Settings
	fail  error
}

func (f *k4h818Fake) run(rc radio.Config, s *k4h818.Settings) (k4h818.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
	if f.fail != nil {
		return k4h818.Result{}, f.fail
	}
	res := k4h818.Result{Firmware: "K4H818 V1.0", At: time.Now(), ReadBack: k4h818.Registers{RxFreq: 446100, TxFreq: 446100}}
	if s != nil {
		res.Settings, res.Programmed = *s, true
		_ = k4h818.SaveState(rc.K4H818StatePath, k4h818.State{Version: 1, Programmed: &k4h818.Programmed{At: res.At, Settings: *s}, Last: &res})
	}
	return res, nil
}

func (f *k4h818Fake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

func k4h818Env(t *testing.T, f *k4h818Fake) *env {
	iface, err := radio.Resolve(radio.PresetK4H818USB, radio.Overrides{}, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := testNodeConfig()
	cfg.Station.Radio = node.RadioConfig{Preset: string(radio.PresetK4H818USB), K4H818: &node.K4H818Config{RxMHz: 446.1, RxTone: "100.0"}}
	return newEnv(t, opts{nodeCfg: cfg, radioInfo: &radio.Info{Present: true, Detected: true, Interface: iface}, k4h818: f.run})
}

func TestK4H818Routes(t *testing.T) {
	t.Parallel()
	f := &k4h818Fake{}
	e := k4h818Env(t, f)

	var got api.K4H818JSON
	if c := e.do("admin", "GET", "/api/radio/k4h818", nil, &got); c != 200 || !got.Available || !got.Untested || got.Port != "usb" || got.Reset != "dtr" || got.Programmed != nil {
		t.Fatalf("%d %+v", c, got)
	}
	// Program writes the saved settings; the state then shows them.
	if c := e.do("admin", "POST", "/api/radio/program", nil, nil); c != 200 {
		t.Fatal(c)
	}
	if f.count() != 1 {
		t.Fatalf("sessions = %d", f.count())
	}
	if c := e.do("admin", "GET", "/api/radio/k4h818", nil, &got); c != 200 || got.Programmed == nil || got.Programmed.Settings.RxKHz != 446100 || got.Last == nil {
		t.Fatalf("%d %+v", c, got)
	}
	// Read sends no settings and is audited.
	var res k4h818.Result
	if c := e.do("admin", "POST", "/api/radio/k4h818/read", nil, &res); c != 200 || res.Firmware != "K4H818 V1.0" || res.ReadBack.RxFreq != 446100 {
		t.Fatalf("%d %+v", c, res)
	}
	if f.count() != 2 || f.calls[1] != nil {
		t.Fatalf("read sent settings: %+v", f.calls)
	}
	aud, _ := e.st.ListAudit(20)
	found := false
	for _, a := range aud {
		found = found || a.Action == "radio.k4h818.read"
	}
	if !found {
		t.Errorf("read not audited: %v", aud)
	}
	// A bad setting is refused with the node's words and sends nothing.
	var st map[string]any
	e.do("admin", "GET", "/api/station", nil, &st)
	st["radio"].(map[string]any)["k4h818"] = map[string]any{"rxMHz": 446.1, "squelch": 16}
	expectErr(t, e, "admin", "PUT", "/api/station", st, 409, "node_refused")
	if f.count() != 2 {
		t.Fatalf("sessions = %d", f.count())
	}
}

func TestK4H818ReadError(t *testing.T) {
	t.Parallel()
	f := &k4h818Fake{fail: &k4h818.ConnectError{Attempts: 3, Err: k4h818.ErrNoReady}}
	e := k4h818Env(t, f)
	expectErr(t, e, "admin", "POST", "/api/radio/k4h818/read", nil, 409, "node_refused")
	expectErr(t, e, "admin", "POST", "/api/radio/program", nil, 409, "node_refused")
	if !errors.Is(f.fail, k4h818.ErrNoReady) {
		t.Fatal("fake error changed")
	}
}

// Without a K4H818 the card reports none and a read is refused.
func TestK4H818RoutesWithoutModule(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var got api.K4H818JSON
	if c := e.do("admin", "GET", "/api/radio/k4h818", nil, &got); c != 200 || got.Available || got.Programmed != nil {
		t.Fatalf("%d %+v", c, got)
	}
	expectErr(t, e, "admin", "POST", "/api/radio/k4h818/read", nil, 409, "node_refused")
}
