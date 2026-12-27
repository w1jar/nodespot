package node

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
)

func TestK4H818ConfigSettings(t *testing.T) {
	k := &K4H818Config{RxMHz: 446.1, RxTone: "100.0", TxTone: "d023n", TxSTE: true, Squelch: ip(3), Volume: ip(39), TxGain: ip(9),
		Filters: &K4H818Filters{Emphasis: bp(false)}}
	s, err := k.Settings()
	if err != nil {
		t.Fatal(err)
	}
	v1, v2, _ := k4h818.VolumeLevel(39)
	if s.RxKHz != 446100 || s.TxKHz != 446100 || s.TxTone != "D023N" || !s.TxSTE || s.Squelch != 3 || s.Volume1 != v1 || s.Volume2 != v2 ||
		s.TxGain != 9 || s.Filters.Emphasis || !s.Filters.VoiceHighPass {
		t.Fatalf("%+v", s)
	}
	k.TxMHz = 146.52
	if s, _ = k.Settings(); s.TxKHz != 146520 {
		t.Fatalf("split: %+v", s)
	}
	for name, bad := range map[string]*K4H818Config{
		"squelch":  {RxMHz: 446.1, Squelch: ip(16)},
		"volume":   {RxMHz: 446.1, Volume: ip(40)},
		"gain":     {RxMHz: 446.1, TxGain: ip(16)},
		"band":     {RxMHz: 300},
		"tone":     {RxMHz: 446.1, RxTone: "101.0"},
		"ste":      {RxMHz: 446.1, RxSTE: true},
		"reset":    {Reset: "rts"},
		"port":     {Port: "ttyUSB0"},
		"tx alone": {TxMHz: 446.1},
		// Only 144-148, 222-225 and 420-450 MHz, for TX and RX alike.
		"tx band":         {RxMHz: 446.1, TxMHz: 150},
		"rx 70 cm edge":   {RxMHz: 450.001},
		"tx 2 m edge":     {RxMHz: 146.52, TxMHz: 148.001},
		"not whole kHz":   {RxMHz: 146.5125},
		"tx not whole":    {RxMHz: 146.52, TxMHz: 146.5125},
		"rx tone missing": {RxMHz: 446.1, RxTone: "69.3"},
	} {
		if errs := bad.validate(); len(errs) == 0 {
			t.Errorf("%s: no error", name)
		}
	}
	for name, want := range map[string]struct {
		k    *K4H818Config
		text string
	}{
		"not whole kHz": {&K4H818Config{RxMHz: 146.5125}, "whole number of kHz"},
		"tx band":       {&K4H818Config{RxMHz: 446.1, TxMHz: 150}, "144-148, 222-225 or 420-450 MHz"},
		"rx tone":       {&K4H818Config{RxMHz: 446.1, RxTone: "69.3"}, "not supported yet"},
	} {
		if _, err := want.k.Settings(); err == nil || !strings.Contains(err.Error(), want.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s, err := (&K4H818Config{RxMHz: 146.52, TxMHz: 147.015}).Settings(); err != nil || s.RxKHz != 146520 || s.TxKHz != 147015 {
		t.Errorf("whole kHz refused: %+v %v", s, err)
	}
	if errs := (*K4H818Config)(nil).validate(); errs != nil {
		t.Fatal(errs)
	}
	if errs := (&K4H818Config{Port: "uart", Reset: "gpio19"}).validate(); errs != nil {
		t.Fatal(errs)
	}
}

// The port and reset method reach the preset overrides and the config is
// read from its JSON names.
func TestK4H818ConfigJSON(t *testing.T) {
	var r RadioConfig
	if err := json.Unmarshal([]byte(`{"preset":"k4h818-usb","k4h818":{"port":"/dev/ttyUSB1","reset":"GPIO19","rxMHz":446.1,"txMHz":441.1,"rxSte":true,"rxTone":"D023I"}}`), &r); err != nil {
		t.Fatal(err)
	}
	o := r.Overrides()
	if o.K4H818Port != "/dev/ttyUSB1" || o.K4H818Reset != "gpio19" {
		t.Fatalf("%+v", o)
	}
	iface, err := r.InterfaceFor(radio.PresetNone)
	if err != nil || !iface.K4H818 || iface.SA818 || iface.K4H818Port != "/dev/ttyUSB1" || iface.K4H818Reset != "gpio19" {
		t.Fatalf("%+v %v", iface, err)
	}
	if w := r.Wiring(); w.K4H818Port != "/dev/ttyUSB1" || w.K4H818Reset != "gpio19" {
		t.Fatalf("%+v", w)
	}
}

type k4h818Call struct {
	cfg      radio.Config
	settings *k4h818.Settings
	setup    bool
	ptt      bool
}

func newK4H818Engine(t *testing.T, k *K4H818Config, fail error) (*Engine, *[]k4h818Call, string) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes = nil
	cfg.Station.Radio = RadioConfig{Preset: string(radio.PresetK4H818USB), K4H818: k}
	state := filepath.Join(t.TempDir(), "k4h818.json")
	var calls []k4h818Call
	fake := radio.NewFake()
	var e *Engine
	run := func(rc radio.Config, s *k4h818.Settings) (k4h818.Result, error) {
		calls = append(calls, k4h818Call{cfg: rc, settings: s, setup: e.radioSetup.Load(), ptt: fake.PTT()})
		if fail != nil {
			return k4h818.Result{}, fail
		}
		res := k4h818.Result{Firmware: "K4H818 V1.0", At: time.Now()}
		if s != nil {
			res.Settings, res.Programmed = *s, true
			if err := k4h818.SaveState(rc.K4H818StatePath, k4h818.State{Version: 1, Programmed: &k4h818.Programmed{At: res.At, Settings: *s}, Last: &res}); err != nil {
				t.Error(err)
			}
		}
		return res, nil
	}
	e, err := New(cfg, Options{
		Radio: fake, RadioInfo: openInfo(radio.PresetK4H818USB, false), Now: time.Now, K4H818: run,
		RadioConfig: radio.Config{K4H818StatePath: state},
		Build:       func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, &calls, state
}

func TestK4H818Programming(t *testing.T) {
	e, calls, _ := newK4H818Engine(t, &K4H818Config{RxMHz: 446.1, RxTone: "100.0"}, nil)
	// At start: never programmed, so it is programmed once.
	if err := e.ProgramIfChanged(); err != nil {
		t.Fatal(err)
	}
	if err := e.ProgramIfChanged(); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls at start = %d", len(*calls))
	}
	c := (*calls)[0]
	if c.settings == nil || c.settings.RxKHz != 446100 || !c.setup || c.ptt || c.cfg.K4H818Port != "usb" || c.cfg.K4H818Reset != k4h818.ResetDTR {
		t.Fatalf("%+v", c)
	}
	if e.radioSetup.Load() {
		t.Fatal("setup flag left on")
	}
	// The Program button.
	if err := e.ProgramRadio(); err != nil || len(*calls) != 2 {
		t.Fatal(err, len(*calls))
	}
	// Saving the same settings sends nothing; a change programs.
	st := e.Config().Station
	if err := e.SaveStation(st); err != nil || len(*calls) != 2 {
		t.Fatal(err, len(*calls))
	}
	st.Radio.K4H818 = &K4H818Config{RxMHz: 446.1, RxTone: "100.0", Squelch: ip(7)}
	if err := e.SaveStation(st); err != nil || len(*calls) != 3 || (*calls)[2].settings.Squelch != 7 {
		t.Fatal(err, len(*calls))
	}
	// Reading sends no settings.
	res, err := e.ReadK4H818()
	if err != nil || res.Firmware == "" || len(*calls) != 4 || (*calls)[3].settings != nil {
		t.Fatal(err, res, len(*calls))
	}
	d := e.RadioInfo()
	if d.K4H818 == nil || d.K4H818.Untested || d.K4H818.Programmed == nil || d.K4H818.Programmed.Settings.Squelch != 7 {
		t.Fatalf("%+v", d.K4H818)
	}
	if d.SA818Programmed != nil {
		t.Fatal("SA818 state on a K4H818")
	}
}

// With a K4H818 the audio gets emphasis exactly once and the PL filter is on,
// whatever the station saved for the SHARI the board took the place of.
func TestK4H818SoftwareAudio(t *testing.T) {
	k4, shari := radio.Interface{K4H818: true}, radio.Interface{SA818: true}
	saved := []Advanced{{}, {FlatAudio: bp(true), PLFilter: bp(false)}, {FlatAudio: bp(false), PLFilter: bp(true)}}
	for _, tc := range []struct {
		k4   *K4H818Config
		flat bool
	}{
		{nil, false},
		{&K4H818Config{}, false},
		{&K4H818Config{Filters: &K4H818Filters{VoiceHighPass: bp(false)}}, false},
		{&K4H818Config{Filters: &K4H818Filters{Emphasis: bp(true)}}, false},
		{&K4H818Config{Filters: &K4H818Filters{Emphasis: bp(false)}}, true},
	} {
		for _, adv := range saved {
			var c Config
			c.Station.Advanced, c.Station.Radio.K4H818 = adv, tc.k4
			if p := paramsFor(&c, k4); p.flatAudio != tc.flat || !p.plFilter {
				t.Errorf("%+v %+v: emphasis %v, PL filter %v", tc.k4, adv, p.flatAudio, p.plFilter)
			}
			// K4H818 settings left in the config change nothing on an SA818.
			if p := paramsFor(&c, shari); p.flatAudio != adv.Flat(true, false) || p.plFilter != adv.PL(true) {
				t.Errorf("SA818, %+v: emphasis %v, PL filter %v", adv, p.flatAudio, p.plFilter)
			}
		}
	}
}

// Turning the module's emphasis off turns the node's on without a restart.
func TestK4H818EmphasisFollowsSave(t *testing.T) {
	e, _, _ := newK4H818Engine(t, &K4H818Config{RxMHz: 446.1}, nil)
	if e.params.flatAudio || !e.params.plFilter {
		t.Fatalf("at start: %+v", e.params)
	}
	st := e.Config().Station
	st.Advanced.FlatAudio, st.Advanced.PLFilter = bp(true), bp(false)
	if err := e.SaveStation(st); err != nil || e.params.flatAudio || !e.params.plFilter {
		t.Fatalf("%v: emphasis %v, PL filter %v", err, e.params.flatAudio, e.params.plFilter)
	}
	st.Radio.K4H818 = &K4H818Config{RxMHz: 446.1, Filters: &K4H818Filters{Emphasis: bp(false)}}
	if err := e.SaveStation(st); err != nil || !e.params.flatAudio {
		t.Fatalf("%v: emphasis %v", err, e.params.flatAudio)
	}
}

func TestK4H818ErrorsAreReadable(t *testing.T) {
	e, _, _ := newK4H818Engine(t, &K4H818Config{RxMHz: 446.1}, &k4h818.ConnectError{Attempts: 3, Err: k4h818.ErrNoReady})
	err := e.ProgramRadio()
	if err == nil || !strings.Contains(err.Error(), "K4H818") || strings.Contains(err.Error(), "%!") {
		t.Fatal(err)
	}
	if _, err := e.ReadK4H818(); err == nil {
		t.Fatal("read error lost")
	}
	if e.radioSetup.Load() {
		t.Fatal("setup flag left on after an error")
	}
	// No frequency: nothing to program at start, and the button says why.
	e, calls, _ := newK4H818Engine(t, nil, errors.New("unused"))
	if err := e.ProgramIfChanged(); err != nil || len(*calls) != 0 {
		t.Fatal(err, len(*calls))
	}
	if err := e.ProgramRadio(); err == nil || !strings.Contains(err.Error(), "frequency") {
		t.Fatal(err)
	}
}

// While a K4H818 session runs the engine never keys the transmitter, and
// it keys again once the session ends.
func TestK4H818HoldsPTT(t *testing.T) {
	g := newRig(t, quietConfig())
	g.e.radioSetup.Store(true)
	if err := g.e.TestTone(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	g.step(5)
	if g.r.PTT() {
		t.Fatal("PTT keyed during a K4H818 session")
	}
	g.e.radioSetup.Store(false)
	g.step(1)
	if !g.r.PTT() {
		t.Fatal("PTT did not key after the session")
	}
}
