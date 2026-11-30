package node

import (
	"context"
	"encoding/json"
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
	return r.on[slot]
}

func slotEngine(t *testing.T, slots []int, mc *MMDVMConfig, envs map[string]mode.Env) (*Engine, *slotRF, map[string]*modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	cfg.Modes[mode.YSF] = mode.Settings{Reflectors: []mode.Target{{ID: "12345", Name: "Test", Host: "192.0.2.10", Port: 42000}}}
	mc.RXFreqHz = 441000000
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &slotRF{slots: slots}
	var mu sync.Mutex
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: rfl, Now: time.Now,
		Build: func(n string, env mode.Env, _ mode.Settings) (mode.Mode, error) {
			mu.Lock()
			defer mu.Unlock()
			f := modetest.New(n)
			fakes[n] = f
			if envs != nil {
				envs[n] = env
			}
			if n == mode.BM || n == mode.TGIF || n == mode.YSF {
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

// Old configs have no slots: today's behavior, the active mode on slot 2.
func TestSlotMigration(t *testing.T) {
	var m MMDVMConfig
	if err := json.Unmarshal([]byte(`{"duplex":true}`), &m); err != nil {
		t.Fatal(err)
	}
	s := m.Resolved().Slots
	if s[0].Dest != SlotNone || s[1].Dest != SlotSelected {
		t.Errorf("slots %+v", s)
	}
	if s[1].ReflectorTG != rf.DefaultReflectorTG || s[1].DialPrefix != rf.DefaultDialPrefix ||
		s[1].UnlinkTG != rf.DefaultUnlinkTG || s[1].StickS != 15 {
		t.Errorf("defaults %+v", s[1])
	}
}

func TestSlotValidate(t *testing.T) {
	bad := []MMDVMSlot{
		{Dest: "echolink"},
		{Dest: mode.BM, ReflectorMode: "m17"},
		{Dest: mode.BM, ReflectorMode: mode.YSF, Reflector: "123456"},
		{Dest: mode.BM, DialPrefix: ip(167)},
		{Dest: mode.BM, StickS: ip(0)},
		{Dest: mode.BM, ReflectorTG: ip(4000)},
		{Dest: mode.BM, UnlinkTG: ip(712345)},
		{Dest: mode.NXDN, Reflector: "70000"},
	}
	for i, s := range bad {
		if errs := s.validate(1); len(errs) == 0 {
			t.Errorf("%d: %+v accepted", i, s)
		}
	}
	good := MMDVMSlot{Dest: mode.TGIF, ReflectorMode: mode.YSF, Reflector: "12345", DialPrefix: ip(166), StickS: ip(300)}
	if errs := good.validate(2); len(errs) != 0 {
		t.Errorf("good: %v", errs)
	}
	on := true
	both := &MMDVMConfig{Duplex: &on, Slot1: &MMDVMSlot{Dest: mode.YSF}, Slot2: &MMDVMSlot{Dest: mode.BM, ReflectorMode: mode.YSF}}
	if errs := both.validate(); len(errs) == 0 {
		t.Error("YSF on both slots accepted")
	}
	sel := &MMDVMConfig{Duplex: &on, Slot1: &MMDVMSlot{Dest: SlotSelected, ReflectorMode: mode.YSF}, Slot2: &MMDVMSlot{ReflectorMode: mode.YSF}}
	if errs := sel.validate(); len(errs) == 0 {
		t.Error("YSF on both selected slots accepted")
	}
}

func TestSlotWarnings(t *testing.T) {
	s := (&MMDVMSlot{ReflectorMode: mode.YSF, UnlinkTG: ip(9)}).resolved(2)
	w := strings.Join(s.SlotWarnings(mode.BM), " ")
	if !strings.Contains(w, "unlink talkgroup 9 is BrandMeister's local talkgroup") || !strings.Contains(w, "700001 to 799999") {
		t.Errorf("BM warnings %q", w)
	}
	w = strings.Join(s.SlotWarnings(mode.TGIF), " ")
	if !strings.Contains(w, "TG 7 and 700001 to 799999") {
		t.Errorf("TGIF warnings %q", w)
	}
	if w := (&MMDVMSlot{}).resolved(2).SlotWarnings(mode.TGIF); len(w) != 0 {
		t.Errorf("no reflector mode: %v", w)
	}
}

// One DMR network on both slots of a duplex hat: one connection, with the
// slots passed through (RFBothSlots), linked to both endpoint slots.
func TestSlotsShareOneNetwork(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Slot1: &MMDVMSlot{Dest: SlotSelected}}, envs)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if !envs[mode.TGIF].RFBothSlots {
		t.Error("TGIF not built for both slots")
	}
	if rfl.at(1) == nil || rfl.at(2) == nil || rfl.at(1) == rfl.at(2) {
		t.Fatalf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	sl := e.ModemInfo().Slots
	if len(sl) != 2 || !sl[0].Live || !sl[1].Live || sl[0].Dest != mode.TGIF {
		t.Errorf("slots %+v", sl)
	}
	if st := e.Status().RFSlots; len(st) != 2 {
		t.Errorf("status slots %+v", st)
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
		e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Slot1: &MMDVMSlot{Dest: SlotSelected}}, envs)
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

// Different networks per slot: the active one is live, the other is not,
// with a note; neither is built for both slots.
func TestSlotsDifferentNetworks(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Slot1: &MMDVMSlot{Dest: mode.TGIF}, Slot2: &MMDVMSlot{Dest: mode.BM}}, envs)
	if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if envs[mode.BM].RFBothSlots || envs[mode.TGIF].RFBothSlots {
		t.Error("built for both slots")
	}
	if rfl.at(1) != nil || rfl.at(2) == nil {
		t.Errorf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	notes := strings.Join(e.ModemInfo().Notes, " ")
	if !strings.Contains(notes, "Slot 1 goes to TGIF, which is not the active mode") {
		t.Errorf("notes %q", notes)
	}
}

// A DMR slot with a reflector mode starts it beside the network and links
// the chosen reflector; a call to the reflector talkgroup goes there.
func TestSlotReflectorCompanion(t *testing.T) {
	e, rfl, fakes := slotEngine(t, []int{2}, &MMDVMConfig{Slot2: &MMDVMSlot{Dest: mode.BM, ReflectorMode: mode.YSF, Reflector: "12345"}}, nil)
	if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	y := fakes[mode.YSF]
	if y == nil || !y.Running() {
		t.Fatal("YSF not started")
	}
	if c := y.Connects(); len(c) != 1 || c[0].ID != "12345" || c[0].Host != "192.0.2.10" {
		t.Errorf("YSF connects %+v", c)
	}
	r, ok := rfl.at(2).(*rf.Router)
	if !ok {
		t.Fatalf("slot 2 is %T", rfl.at(2))
	}
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 7, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	sl := e.ModemInfo().Slots
	if len(sl) != 1 || sl[0].Owner != mode.YSF || sl[0].Reflector != "12345" || sl[0].ReflectorMode != mode.YSF {
		t.Errorf("slots %+v", sl)
	}
	// Selecting another mode releases the companion.
	if err := e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	if y.Running() {
		t.Error("YSF still running")
	}
}

// A reflector the mode does not list is found in the host lists.
func TestSlotReflectorFromHostLists(t *testing.T) {
	e, _, fakes := slotEngine(t, []int{2}, &MMDVMConfig{Slot2: &MMDVMSlot{Dest: mode.BM, ReflectorMode: mode.YSF, Reflector: "777"}}, nil)
	e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		if m == mode.YSF && ref == "00777" {
			return mode.Target{Name: "Lists", Host: "203.0.113.5", Port: 42000}, true
		}
		return mode.Target{}, false
	}
	if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if c := fakes[mode.YSF].Connects(); len(c) != 1 || c[0].ID != "00777" || c[0].Host != "203.0.113.5" {
		t.Errorf("YSF connects %+v", c)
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
	m := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000, RXOffsetHz: 100, TXOffsetHz: -50, ColorCode: ip(2), RFPower: ip(100)}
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
