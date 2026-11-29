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
