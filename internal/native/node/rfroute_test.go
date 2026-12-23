package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// slotRF records the mode linked to each slot.
type slotRF struct {
	mu    sync.Mutex
	slots []int
	on    map[int]mode.FrameMode
}

func (r *slotRF) Slots() []int { return r.slots }
func (r *slotRF) Link(slot int, m mode.FrameMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on == nil {
		r.on = map[int]mode.FrameMode{}
	}
	r.on[slot] = m
	return nil
}
func (r *slotRF) at(slot int) mode.FrameMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.on[slot]
	if a, ok := m.(interface {
		AnyOf() (mode.FrameMode, bool)
	}); ok {
		if in, ok := a.AnyOf(); ok {
			return in // a mode on one slot hears both (rf.ShareAny)
		}
	}
	return m
}

// rawAt is the view linked to slot, as linked (at unwraps a ShareAny view).
func (r *slotRF) rawAt(slot int) mode.FrameMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.on[slot]
}

func slotEngine(t *testing.T, slots []int, mc *MMDVMConfig, envs map[string]mode.Env, set ...func(*Config)) (*Engine, *slotRF, map[string]*modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	for _, f := range set {
		f(cfg)
	}
	mc.RXFreqHz = 441000000
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &slotRF{slots: slots}
	var mu sync.Mutex
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now,
		Build: func(n string, env mode.Env, _ mode.Settings) (mode.Mode, error) {
			mu.Lock()
			defer mu.Unlock()
			f := modetest.New(n)
			fakes[n] = f
			if envs != nil {
				envs[n] = env
			}
			if n == mode.BM || n == mode.TGIF || n == mode.Beacon || n == mode.YSF || n == mode.NXDN {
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

// The selected DMR network owns the radio: on a duplex hat it is linked to
// both slots (one connection, built for both slots), on a simplex hat to the
// one slot.
func TestSelectedModeGetsBothSlots(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, envs)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if !envs[mode.TGIF].RFBothSlots {
		t.Error("TGIF not built for both slots")
	}
	if rfl.at(1) == nil || rfl.at(2) == nil || rfl.at(1) == rfl.at(2) {
		t.Fatalf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	// Selecting no mode unlinks both.
	if err := e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	if rfl.at(1) != nil || rfl.at(2) != nil {
		t.Errorf("slots %v %v with no mode", rfl.at(1), rfl.at(2))
	}
}

func TestSimplexHatOneSlot(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{}, envs)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if envs[mode.TGIF].RFBothSlots {
		t.Error("built for both slots on a simplex hat")
	}
	if rfl.at(2) == nil || rfl.at(1) != nil {
		t.Errorf("slots %v %v", rfl.at(1), rfl.at(2))
	}
}

// Slot destinations were saved by a development build as slot1 and slot2 in
// the MMDVM settings. A config that still has them loads, they have no
// effect, and the next save drops them.
func TestOldSlotKeysIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	old := `{"version":1,"station":{"callsign":"N0CALL","radio":{"preset":"mmdvm","mmdvm":{"duplex":true,
		"slot1":{"dest":"tgif","stickS":15},"slot2":{"dest":"nxdn","reflectorMode":"ysf","reflector":"12345","dialPrefix":999}}}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "slot1") || strings.Contains(string(b), "slot2") {
		t.Errorf("saved config still has the old keys: %s", b)
	}
	if got := c.Station.Radio.MMDVM.Resolved(); !got.Duplex {
		t.Errorf("settings lost: %+v", got)
	}
}

// BrandMeister shares both slots only on its Homebrew connection: Rewind has
// one talkgroup on one slot.
func TestBMBothSlotsNeedsHomebrew(t *testing.T) {
	for _, c := range []struct {
		conn string
		want bool
	}{{"homebrew", true}, {"rewind", false}} {
		envs := map[string]mode.Env{}
		e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, envs)
		upd := mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "x", "address": "bm.example.net", "connection": c.conn}}
		if err := e.SaveMode(mode.BM, upd); err != nil {
			t.Fatal(err)
		}
		if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
			t.Fatal(err)
		}
		if got := envs[mode.BM].RFBothSlots; got != c.want {
			t.Errorf("%s: RFBothSlots %v, want %v", c.conn, got, c.want)
		}
	}
}

// The hat's login details: configured frequencies without the board offsets,
// simplex on one frequency, power only when the hat has the setting.
func TestHatDetailsForHomebrew(t *testing.T) {
	e := &Engine{}
	cfg := func(m *MMDVMConfig) *Config {
		c := quietConfig()
		c.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: m}
		return c
	}
	if h := e.hatFor(quietConfig()); h.Set {
		t.Errorf("no hat: %+v", h)
	}
	if h := e.hatFor(cfg(&MMDVMConfig{})); h.Set {
		t.Errorf("no receive frequency: %+v", h)
	}
	m := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000, DMRRXOffsetHz: ip(100), TXOffsetHz: -50, ColorCode: ip(2), RFPower: ip(100)}
	want := mode.Hat{Set: true, RXHz: 438800000, TXHz: 431200000, ColorCode: 2, PowerPct: 99}
	if h := e.hatFor(cfg(m)); h != want {
		t.Errorf("duplex %+v, want %+v", h, want)
	}
	m = &MMDVMConfig{Duplex: bp(false), RXFreqHz: 438800000, TXFreqHz: 431200000}
	want = mode.Hat{Set: true, RXHz: 438800000, TXHz: 438800000, ColorCode: DefaultMMDVMColorCode, PowerPct: -1}
	if h := e.hatFor(cfg(m)); h != want {
		t.Errorf("simplex %+v, want %+v", h, want)
	}
}

// The hat's package name for the Homebrew login is read from the modem when
// asked: plain MMDVM until the modem has answered, then its hardware name;
// none without a hat.
func TestHatPackageForHomebrew(t *testing.T) {
	tm := &testModem{}
	e := &Engine{o: Options{Modem: tm}}
	c := quietConfig()
	if f := e.hatPackageFor(c); f != nil {
		t.Fatalf("no hat: package %q", f())
	}
	c.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	f := e.hatPackageFor(c)
	if f == nil {
		t.Fatal("hat: no package lookup")
	}
	if got := f(); got != "MMDVM" {
		t.Errorf("before the modem answers: %q, want MMDVM", got)
	}
	tm.mu.Lock()
	tm.st.Description = "MMDVM_HS-v1.6.1 20231115 14.7456MHz dual ADF7021 FW by AUTHORS. GitID #7e16099"
	tm.mu.Unlock()
	if got := f(); got != "MMDVM_MMDVM_HS" {
		t.Errorf("after: %q, want MMDVM_MMDVM_HS", got)
	}
	tm.mu.Lock()
	tm.st.Description = "MMDVM 20200101 TCXO"
	tm.mu.Unlock()
	if got := f(); got != "MMDVM" {
		t.Errorf("full modem, duplex: %q, want MMDVM", got)
	}
	c.Station.Radio.MMDVM.Duplex = bp(false)
	if got := e.hatPackageFor(c)(); got != "MMDVM_DMO" {
		t.Errorf("full modem, simplex: %q, want MMDVM_DMO", got)
	}
}

func lastConnect(t *testing.T, f *modetest.Fake) mode.Target {
	t.Helper()
	c := f.Connects()
	if len(c) == 0 {
		t.Fatal("no connect")
	}
	return c[len(c)-1]
}

// On a mode that runs on both slots a target keeps the slot it names; with
// none it gets the slot last used on that mode, else slot 2. ModeInfo says
// both slots and the slot a target gets.
func TestTargetSlot(t *testing.T) {
	e, _, fakes := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	ctx := context.Background()
	if err := e.Select(ctx, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, fakes[mode.TGIF]); got.Slot != 2 {
		t.Errorf("default slot %d, want 2", got.Slot)
	}
	if err := e.Connect(ctx, mode.Target{ID: "92", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, fakes[mode.TGIF]); got.ID != "92" || got.Slot != 1 {
		t.Errorf("connect %+v, want slot 1", got)
	}
	// no slot: the one last used
	if err := e.Connect(ctx, mode.Target{ID: "93"}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, fakes[mode.TGIF]); got.Slot != 1 {
		t.Errorf("last-used slot %d, want 1", got.Slot)
	}
	for _, mi := range e.Modes() {
		if mi.Name == mode.TGIF && (len(mi.Slots) != 2 || mi.Slot != 1) {
			t.Errorf("ModeInfo slots %v slot %d", mi.Slots, mi.Slot)
		}
		if mi.Name == mode.AllStar && len(mi.Slots) != 0 {
			t.Errorf("allstar slots %v", mi.Slots)
		}
	}
}

// A single-slot connection (a simplex hat) ignores the slot and shows none.
func TestSingleSlotIgnoresSlot(t *testing.T) {
	e, _, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, fakes[mode.TGIF]); got.Slot != 0 {
		t.Errorf("slot %d on a simplex hat, want none", got.Slot)
	}
	for _, mi := range e.Modes() {
		if mi.Name == mode.TGIF && (len(mi.Slots) != 0 || mi.Slot != 0) {
			t.Errorf("ModeInfo slots %v slot %d", mi.Slots, mi.Slot)
		}
	}
}
