package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// switchRF is a slotRF that offers the mode switch hook and the notice, as
// the real RF endpoint does.
type switchRF struct {
	slotRF
	hmu     sync.Mutex
	hook    func(network.CallHeader) bool
	notices []notice
	busy    int // PrivateNotice reports busy this many more times
}

type notice struct {
	slot     int
	src, dst uint32
}

func (r *switchRF) SetModeSwitch(f func(network.CallHeader) bool) {
	r.hmu.Lock()
	r.hook = f
	r.hmu.Unlock()
}

func (r *switchRF) call(h network.CallHeader) bool {
	r.hmu.Lock()
	f := r.hook
	r.hmu.Unlock()
	return f != nil && f(h)
}

func (r *switchRF) PrivateNotice(_ context.Context, slot int, src, dst uint32) error {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	if r.busy > 0 {
		r.busy--
		return rfBusy()
	}
	r.notices = append(r.notices, notice{slot, src, dst})
	return nil
}

func (r *switchRF) got() []notice {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	return append([]notice(nil), r.notices...)
}

func switchEngine(t *testing.T, plan mode.DialPlan) (*Engine, *switchRF, map[string]*modetest.Fake) {
	t.Helper()
	e, srf, fakes := newSwitchEngine(t, func(c *Config) {
		c.Station.DMRID = 1234567
		c.DialPlan = plan
	})
	if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	return e, srf, fakes
}

func activeName(e *Engine) string {
	if a := e.activeInstance(); a != nil {
		return a.name
	}
	return ""
}

func TestModeSwitchByPrivateCall(t *testing.T) {
	e, rfl, _ := switchEngine(t, mode.DialPlan{SwitchIDs: []uint32{7654321}})
	// The station's own ID switches to YSF (code 9004) and is told.
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return activeName(e) == mode.YSF })
	waitFor(t, func() bool { return len(rfl.got()) == 1 })
	if n := rfl.got()[0]; n != (notice{2, 9004, 1234567}) {
		t.Errorf("notice %+v", n)
	}
	// An ID in the list may switch too.
	if !rfl.call(network.CallHeader{Private: true, SrcID: 7654321, TG: 9002, Slot: 1}) {
		t.Fatal("listed ID not swallowed")
	}
	waitFor(t, func() bool { return activeName(e) == mode.TGIF })
	waitFor(t, func() bool { return len(rfl.got()) == 2 })
}

func TestModeSwitchAlreadyActive(t *testing.T) {
	e, rfl, fakes := switchEngine(t, mode.DialPlan{})
	before := fakes[mode.BM]
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9001, Slot: 2}) {
		t.Fatal("not swallowed")
	}
	waitFor(t, func() bool { return len(rfl.got()) == 1 })
	if activeName(e) != mode.BM || fakes[mode.BM] != before {
		t.Error("an active mode was rebuilt")
	}
}

func TestModeSwitchRefusedAndPassThrough(t *testing.T) {
	e, rfl, _ := switchEngine(t, mode.DialPlan{})
	// Another ID: swallowed, nothing switches, no notice.
	if !rfl.call(network.CallHeader{Private: true, SrcID: 7654321, TG: 9004, Slot: 2}) {
		t.Fatal("refused call must be swallowed")
	}
	// A group call to 9004, and a private call to the echo number or to any
	// other number, go on as before.
	for _, h := range []network.CallHeader{
		{SrcID: 1234567, TG: 9004, Slot: 2},
		{Private: true, SrcID: 1234567, TG: 9990, Slot: 2},
		{Private: true, SrcID: 1234567, TG: 123, Slot: 2},
	} {
		if rfl.call(h) {
			t.Errorf("%+v intercepted", h)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if activeName(e) != mode.BM || len(rfl.got()) != 0 {
		t.Errorf("active %s, notices %v", activeName(e), rfl.got())
	}
}

func TestModeSwitchOffAndSimplexHatModes(t *testing.T) {
	off := false
	e, rfl, _ := switchEngine(t, mode.DialPlan{ModeSwitch: &off})
	if rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Error("intercepted with mode switch off")
	}
	if activeName(e) != mode.BM {
		t.Error("mode changed")
	}
	// Turning it on saves and applies at once.
	if err := e.SaveDialPlan(mode.DialPlan{}); err != nil {
		t.Fatal(err)
	}
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Error("not intercepted after saving")
	}
	waitFor(t, func() bool { return activeName(e) == mode.YSF })
}

func TestModeSwitchNoticeWaitsForBusySlot(t *testing.T) {
	_, rfl, _ := switchEngine(t, mode.DialPlan{})
	rfl.busy = 3
	rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9001, Slot: 2})
	waitFor(t, func() bool { return len(rfl.got()) == 1 })
}

func TestSaveDialPlanValidatesAndApplies(t *testing.T) {
	e, _, _ := switchEngine(t, mode.DialPlan{})
	if err := e.SaveDialPlan(mode.DialPlan{UnlinkTG: 9990}); err == nil {
		t.Error("unlink 9990 saved")
	}
	if err := e.SaveDialPlan(mode.DialPlan{UnlinkTG: 4100, SwitchIDs: []uint32{3, 3}}); err != nil {
		t.Fatal(err)
	}
	p := e.DialPlan()
	if p.Unlink() != 4100 || len(p.SwitchIDs) != 1 {
		t.Errorf("saved %+v", p)
	}
	if u := e.unlinkTG(); u != 4100 {
		t.Errorf("unlinkTG %d", u)
	}
	// The talk-through talkgroup: 7 until saved, never the unlink talkgroup.
	if tg := e.talkTG(); tg != 7 {
		t.Errorf("default talkTG %d", tg)
	}
	if err := e.SaveDialPlan(mode.DialPlan{UnlinkTG: 4100, TalkTG: &[]uint32{4100}[0]}); err == nil {
		t.Error("talk-through equal to the unlink talkgroup saved")
	}
	if err := e.SaveDialPlan(mode.DialPlan{TalkTG: &[]uint32{0}[0]}); err != nil || e.talkTG() != 0 {
		t.Errorf("talk-through off: %v %d", err, e.talkTG())
	}
	if info := dialPlanInfo(e.DialPlan(), 0, true, false); info.Talk != 0 {
		t.Errorf("info talk %d", info.Talk)
	}
	if info := dialPlanInfo(mode.DialPlan{}, 0, true, false); info.Talk != 7 {
		t.Errorf("default info talk %d", info.Talk)
	}
}

// A config saved by an older build moves its per-mode dial settings into the
// dial plan when it loads, and the file keeps nothing of the old keys.
func TestConfigMigratesLegacyDialSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	old := `{"version":1,"station":{"callsign":"N0CALL"},"modes":{
	"ysf":{"values":{"dmr_dial_prefix":"9","dmr_unlink_tg":"5000"}},
	"allstar":{"values":{"node":"1999","dmr_dial_prefix":"8"}}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.DialPlan.Unlink() != 5000 {
		t.Errorf("plan %+v", c.DialPlan)
	}
	for n, s := range c.Modes {
		for k := range s.Values {
			if strings.HasPrefix(k, "dmr_dial") || strings.HasPrefix(k, "dmr_unlink") {
				t.Errorf("%s keeps %s", n, k)
			}
		}
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "dmr_dial") || strings.Contains(string(b), "dmr_unlink") || !strings.Contains(string(b), `"dialPlan"`) {
		t.Errorf("saved file:\n%s", b)
	}
	c2, err := LoadConfig(path)
	if err != nil || c2.DialPlan.Unlink() != 5000 {
		t.Errorf("reload %v %+v", err, c2.DialPlan)
	}
	// A default config has no dial plan in its file.
	c3 := quietConfig()
	c3.DialPlan = mode.DialPlan{}
	c3.Normalize()
	if !c3.DialPlan.IsZero() {
		t.Errorf("default plan %+v", c3.DialPlan)
	}
}

// A config saved with the dial plan's "prefixes" (removed since) loads, drops
// them, and the file saved again has none.
func TestConfigDropsSavedPrefixes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	old := `{"version":1,"station":{"callsign":"N0CALL"},"modes":{},
	"dialPlan":{"unlinkTg":4100,"codes":{"bm":9100},"prefixes":{"ysf":9,"allstar":8}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.DialPlan.Unlink() != 4100 || c.DialPlan.Code(mode.BM) != 9100 {
		t.Errorf("plan %+v", c.DialPlan)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "prefix") || !strings.Contains(string(b), `"unlinkTg"`) {
		t.Errorf("saved file:\n%s", b)
	}
}

func TestConfigRejectsBadDialPlan(t *testing.T) {
	c := quietConfig()
	c.DialPlan = mode.DialPlan{UnlinkTG: 9990}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "dial plan") {
		t.Errorf("validate: %v", err)
	}
}

func rfBusy() error { return rf.ErrNoticeBusy }

// newSwitchEngine is slotEngine with an RF link that has the mode switch hook.
func newSwitchEngine(t *testing.T, set func(*Config)) (*Engine, *switchRF, map[string]*modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	set(cfg)
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &switchRF{}
	rfl.slots = []int{1, 2}
	var mu sync.Mutex
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now,
		Build: func(n string, env mode.Env, _ mode.Settings) (mode.Mode, error) {
			mu.Lock()
			defer mu.Unlock()
			f := modetest.New(n)
			fakes[n] = f
			if n == mode.BM || n == mode.TGIF || n == mode.YSF || n == mode.NXDN {
				return &frameFake{Fake: f, ch: make(chan mode.FrameEvent, 4)}, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl, fakes
}
