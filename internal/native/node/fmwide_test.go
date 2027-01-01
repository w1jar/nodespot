package node

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// fmLevel is the level in dB of a tone of hz, of an Opus call with a tone of
// in Hz, in what the radio plays, against the tone as it came.
func fmLevel(g *rig, as *opusFake, in, hz float64) float64 {
	callTone(g, as, in)
	ws := g.r.PlayedWide()
	return 10 * math.Log10(max(powerAt(joinWide(ws[30:50]), hz, audio.WideRate), 1e-9)/(6000*6000/4))
}

// With a limit picked an SA818 or K4H818 gets an Opus call up to the limit and
// nothing from there on, and is keyed for it as always.
func TestFMAudioLimit(t *testing.T) {
	for _, preset := range []radio.Preset{radio.PresetSHARIUSB, radio.PresetK4H818USB} {
		for _, limit := range FMAudioLimits {
			level := func(hz float64) float64 {
				g, as := wideStationRig(t, preset, radio.Overrides{}, func(s *Station) {
					s.Radio.FMAudioHz, s.Radio.FrequencyMHz = limit, 446.1
					s.Advanced.FlatAudio = bp(false)
				})
				db := fmLevel(g, as, hz, hz)
				if rx, tx := g.r.IsWide(); rx || !tx {
					t.Fatalf("%s: wide from the radio %v, to it %v", preset, rx, tx)
				}
				if len(g.r.PlayedWide()) != len(g.r.Played()) || keyings(g.r.PTTLog()) != 1 {
					t.Fatalf("%s: %d frames, %d at 48 kHz, PTT %v", preset, len(g.r.Played()), len(g.r.PlayedWide()), g.r.PTTLog())
				}
				return db
			}
			if db := level(float64(limit) - 600); math.Abs(db) > 0.5 {
				t.Errorf("%s, limit %d: a tone 600 Hz below is %+.1f dB off", preset, limit, db)
			}
			for _, hz := range []float64{float64(limit), 7000, 12000} {
				if db := level(hz); db > -60 {
					t.Errorf("%s, limit %d: a tone of %.0f Hz is only %.1f dB down", preset, limit, hz, db)
				}
			}
		}
	}
}

// The pre-emphasis is on the 48 kHz audio as on the 8 kHz audio, and the
// sounds its clipping adds stay below the limit too.
func TestFMAudioPreEmphasis(t *testing.T) {
	rigFor := func(gain float64) (*rig, *opusFake) {
		return wideStationRig(t, radio.PresetSHARIUSB, radio.Overrides{}, func(s *Station) {
			s.Radio.FMAudioHz, s.Radio.FrequencyMHz = 5500, 446.1
			s.Advanced.FlatAudio = bp(true)
			s.Advanced.TxGainDB = gain
		})
	}
	// 6 dB per octave over 300 Hz, 0 dB at 1 kHz.
	want := func(hz float64) float64 {
		g := func(f float64) float64 { return 10 * math.Log10(1+(f/300)*(f/300)) }
		return g(hz) - g(1000)
	}
	for _, hz := range []float64{300, 1000, 2500} {
		g, as := rigFor(0)
		if db := fmLevel(g, as, hz, hz); math.Abs(db-want(hz)) > 1 {
			t.Errorf("%.0f Hz is played at %+.1f dB, want %+.1f", hz, db, want(hz))
		}
	}
	// Far too loud: clipped, and the harmonics are not transmitted.
	g, as := rigFor(12)
	if in := fmLevel(g, as, 2500, 2500); in < 9 {
		t.Fatalf("the loud tone is played at %+.1f dB", in)
	}
	for _, w := range g.r.PlayedWide() {
		for _, v := range w {
			if v > 32700 || v < -32700 {
				t.Fatal("the radio gets clipped audio")
			}
		}
	}
	g, as = rigFor(12)
	if h := fmLevel(g, as, 2500, 7500); h > -45 {
		t.Errorf("the clipped tone's third harmonic is transmitted at %+.1f dB", h)
	}
}

// Nothing changes where the limit is not for the radio in use.
func TestFMAudioOnlyOnAModule(t *testing.T) {
	sa818 := true
	for _, tt := range []struct {
		name   string
		p      radio.Preset
		over   radio.Overrides
		narrow bool
		mhz    float64
		want   int
	}{
		{"SHARI", radio.PresetSHARIUSB, radio.Overrides{}, false, 446.1, 5500},
		{"SHARI that is not programmed", radio.PresetSHARIUSB, radio.Overrides{}, false, 0, 0},
		{"SHARI, narrow channel", radio.PresetSHARIUSB, radio.Overrides{}, true, 446.1, 0},
		{"K4H818, Narrow left from a SHARI", radio.PresetK4H818USB, radio.Overrides{}, true, 446.1, 5500},
		{"URI", radio.PresetURI, radio.Overrides{}, false, 446.1, 0},
		{"URI with an SA818", radio.PresetURI, radio.Overrides{SA818: &sa818}, false, 446.1, 5500},
		{"hat", radio.PresetMMDVM, radio.Overrides{}, false, 446.1, 0},
	} {
		in, err := radio.Resolve(tt.p, tt.over, false)
		if err != nil {
			t.Fatal(err)
		}
		c := quietConfig()
		c.Station.Radio.FMAudioHz, c.Station.Radio.Narrow, c.Station.Radio.FrequencyMHz = 5500, tt.narrow, tt.mhz
		if p := paramsFor(c, in); p.fmAudio != tt.want {
			t.Errorf("%s: limit %d, want %d", tt.name, p.fmAudio, tt.want)
		}
	}
	g, as := wideStationRig(t, radio.PresetURI, radio.Overrides{}, func(s *Station) { s.Radio.FMAudioHz = 5500 })
	callTone(g, as, 2500)
	if rx, tx := g.r.IsWide(); len(g.r.PlayedWide()) != 0 || rx || tx {
		t.Fatalf("an external radio got %d frames at 48 kHz", len(g.r.PlayedWide()))
	}
}

// The module's own low-pass would undo the limit, so it is programmed off with
// it and as it was set without it.
func TestFMAudioModuleFilters(t *testing.T) {
	r := RadioConfig{FrequencyMHz: 446.1, K4H818: &K4H818Config{RxMHz: 446.1}}
	wide := r
	wide.FMAudioHz = 6000
	narrow := wide
	narrow.Narrow = true
	if !r.Filters().LowPass || wide.Filters().LowPass || !narrow.Filters().LowPass {
		t.Errorf("SA818 low-pass %v, with a limit %v, narrow %v", r.Filters().LowPass, wide.Filters().LowPass, narrow.Filters().LowPass)
	}
	a, err := r.k4h818Settings()
	b, err2 := wide.k4h818Settings()
	if err != nil || err2 != nil || !a.Filters.VoiceLowPass || b.Filters.VoiceLowPass {
		t.Errorf("K4H818 low-pass %v, with a limit %v (%v, %v)", a.Filters.VoiceLowPass, b.Filters.VoiceLowPass, err, err2)
	}
	if !channelChanged(r, wide) || !k4h818Changed(r, wide) {
		t.Error("the module is not programmed when a limit is picked")
	}
}

func TestFMAudioConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	c := &Config{Version: ConfigVersion, Station: Station{Callsign: "N0CALL"}}
	c.Station.Radio.FMAudioHz = 5500
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil || got.Station.Radio.FMAudioHz != 5500 {
		t.Fatalf("loaded %+v, %v", got, err)
	}
	c.Station.Radio.FMAudioHz = 15000
	if err := c.Validate(); err == nil {
		t.Fatal("15 kHz was accepted")
	}
}
