package node

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

func fakeEngine(t *testing.T, preset radio.Preset, rc RadioConfig) (*Engine, *radio.Fake) {
	t.Helper()
	fake := radio.NewFake()
	cfg := quietConfig()
	cfg.Modes = nil
	cfg.Station.Radio = rc
	e, err := New(cfg, Options{
		Radio: fake, RadioInfo: openInfo(preset, false), Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, fake
}

// The SHARI's yellow LED follows the carrier, one write per change.
func TestCarrierLEDFollowsCarrier(t *testing.T) {
	for _, p := range []radio.Preset{radio.PresetSHARIUSB, radio.PresetSHARIPiHat} {
		t.Run(string(p), func(t *testing.T) {
			e, fake := fakeEngine(t, p, RadioConfig{})
			now := time.Now()
			for i := 0; i < 5; i++ {
				e.Step(now.Add(time.Duration(i) * 20 * time.Millisecond))
			}
			if got := fake.LEDLog(); len(got) != 0 {
				t.Fatalf("LED written with no carrier: %v", got)
			}
			fake.SetCarrier(true)
			for i := 5; i < 12; i++ {
				e.Step(now.Add(time.Duration(i) * 20 * time.Millisecond))
			}
			if got := fake.LEDLog(); !slices.Equal(got, []bool{true}) {
				t.Fatalf("LED log %v, want one write of on", got)
			}
			fake.SetCarrier(false)
			for i := 12; i < 16; i++ {
				e.Step(now.Add(time.Duration(i) * 20 * time.Millisecond))
			}
			if got := fake.LEDLog(); !slices.Equal(got, []bool{true, false}) {
				t.Fatalf("LED log %v, want on then off", got)
			}
			if len(fake.PTTLog()) != 0 {
				t.Errorf("PTT touched: %v", fake.PTTLog())
			}
		})
	}
}

// The presets without an LED never write one.
func TestNoLEDForOtherPresets(t *testing.T) {
	for _, p := range []radio.Preset{radio.PresetSA818, radio.PresetURI} {
		e, fake := fakeEngine(t, p, RadioConfig{})
		fake.SetCarrier(true)
		now := time.Now()
		for i := 0; i < 5; i++ {
			e.Step(now.Add(time.Duration(i) * 20 * time.Millisecond))
		}
		if got := fake.LEDLog(); len(got) != 0 {
			t.Errorf("%s wrote the LED: %v", p, got)
		}
	}
}

// The SA818 boards switch RX Boost off when the station has no setting; a
// setting of the station's wins; other presets leave it alone.
func TestSA818PresetsDefaultRxBoostOff(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		preset radio.Preset
		boost  *bool
		want   bool
	}{
		{radio.PresetSHARIUSB, nil, false},
		{radio.PresetSHARIPiHat, nil, false},
		{radio.PresetSA818, nil, false},
		{radio.PresetSHARIUSB, &yes, true},
		{radio.PresetSA818, &yes, true},
		{radio.PresetSHARIUSB, &no, false},
		{radio.PresetURI, nil, true}, // unset leaves it as it is
	}
	for _, tc := range tests {
		e, fake := fakeEngine(t, tc.preset, RadioConfig{RxBoost: tc.boost})
		fake.SetBoostAvailable(true)
		fake.SetBoost(true) // how the chip was left
		if err := e.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := e.Levels().Boost; got != tc.want {
			t.Errorf("%s boost=%v: chip boost %v, want %v", tc.preset, tc.boost, got, tc.want)
		}
	}
}

// The CM108 family's boost (the "Auto Gain Control" switch) was unknown to
// older versions, so a station without a setting keeps it as it is; a setting
// is applied.
func TestAGCBoostKeptOnUpgrade(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		boost *bool
		want  bool
	}{{nil, true}, {&no, false}, {&yes, true}} {
		e, fake := fakeEngine(t, radio.PresetSHARIUSB, RadioConfig{RxBoost: tc.boost})
		fake.SetBoostAGC()
		if err := e.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := e.Levels().Boost; got != tc.want {
			t.Errorf("boost=%v: chip boost %v, want %v", tc.boost, got, tc.want)
		}
		// Saving a station that is set up already does not decide it either.
		st := e.Config().Station
		st.Callsign = "N0CALL"
		st.DMRID = 1234567
		if err := e.SaveStation(st); err != nil {
			t.Fatal(err)
		}
		if got := e.Levels().Boost; got != tc.want {
			t.Errorf("boost=%v: chip boost %v after a save, want %v", tc.boost, got, tc.want)
		}
	}
}

// The first setup of a station on an SA818 board saves the boost as off,
// except on a CM119B, and the node still asks to tune the audio.
func TestNewStationBoostOff(t *testing.T) {
	yes := true
	for _, tc := range []struct {
		name   string
		preset radio.Preset // in use before the save
		pick   string       // chosen in the setup
		usb    string
		boost  *bool
		saved  *bool
		want   bool
	}{
		{"SHARI", radio.PresetSHARIUSB, "", "0d8c:0012", nil, new(bool), false},
		{"SHARI picked by hand", radio.PresetNone, "shari-usb", "0d8c:0012", nil, new(bool), false},
		{"CM119B", radio.PresetSHARIUSB, "", "0d8c:0013", nil, nil, true},
		{"another radio", radio.PresetSHARIUSB, "uri", "0d8c:0012", nil, nil, true},
		{"own setting", radio.PresetSHARIUSB, "", "0d8c:0012", &yes, &yes, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := radio.NewFake()
			fake.SetBoostAGC()
			fake.SetCaptureSteps(gainTable(35))
			info := openInfo(tc.preset, false)
			info.USBID, info.Guess = tc.usb, tc.preset
			cfg := &Config{Version: ConfigVersion, Modes: map[string]mode.Settings{}}
			e, err := New(cfg, Options{Radio: fake, RadioInfo: info, Now: time.Now})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { e.Close() })
			if err := e.SaveStation(Station{Callsign: "N0CALL", Radio: RadioConfig{Preset: tc.pick, RxBoost: tc.boost}}); err != nil {
				t.Fatal(err)
			}
			st := e.Config().Station
			if got := st.Radio.RxBoost; (got == nil) != (tc.saved == nil) || got != nil && *got != *tc.saved {
				t.Errorf("saved %v, want %v", got, tc.saved)
			}
			if got := e.Levels().Boost; got != tc.want {
				t.Errorf("chip boost %v, want %v", got, tc.want)
			}
			if tc.saved != nil && !*tc.saved && st.legacyTuned() {
				t.Error("the boost off counts as tuned: no reminder")
			}
		})
	}
}
