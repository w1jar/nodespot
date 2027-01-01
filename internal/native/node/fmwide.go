package node

import "github.com/w1jar/nodespot/internal/native/audio"

// fmWide makes the 48 kHz audio an SA818 or K4H818 transmits with FMAudioHz
// set. Its own low-pass is then off, so what limits the width of the signal on
// the air is here: everything the module gets (the call, tones, the ID) goes
// through the last filter, after all that can add sounds above the limit (the
// pre-emphasis, whose peaks are clipped, the AGC and the mixing). Guarded by
// Engine.mu.
type fmWide struct {
	hz int // the limit of first and last
	// first takes the sounds above the limit off a call before the
	// pre-emphasis lifts them and the AGC counts them.
	first *audio.LowPass
	pre   *audio.Emphasis
	agc   *audio.AGC
	last  *audio.AirLimit
}

// setup gets the filters ready for the limit hz.
func (f *fmWide) setup(hz int) {
	if f.hz == hz {
		return
	}
	f.hz = hz
	f.first, f.last = audio.NewLowPass(float64(hz)), audio.NewAirLimit(float64(hz))
	f.pre, f.agc = audio.NewPreemphasis(audio.WideRate), audio.NewAGC()
}

// net is the 48 kHz side of a call as the radio gets it: what the step does to
// the 8 kHz side for the radio, on a copy, as w is also Listen's.
func (f *fmWide) net(w audio.Wide, p stepParams, agc audio.AGCParams) *audio.Wide {
	f.setup(p.fmAudio)
	f.first.Process(&w)
	if p.flatAudio {
		f.pre.ProcessWide(&w)
	}
	if p.modeAGC {
		f.agc.ProcessWide(&w, agc)
	}
	return &w
}

// air is the last step before the radio, for all its audio.
func (f *fmWide) air(w *audio.Wide, hz int) {
	f.setup(hz)
	f.last.Process(w)
}

// reset forgets the last call; the last filter runs on, as the transmitter may.
func (f *fmWide) reset() {
	if f.hz != 0 {
		f.first.Reset()
		f.pre.Reset()
		f.agc.Reset()
	}
}
