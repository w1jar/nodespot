// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

import (
	"math"
	"testing"
)

func TestRegenPhases(t *testing.T) {
	if ph := regenPhases(nil); ph != [numHarmsMax]uint32{} {
		t.Errorf("no harmonics: %v", ph)
	}
	sa := make([]int16, 40)
	for i := range sa {
		sa[i] = 500
	}
	if ph := regenPhases(sa); ph != [numHarmsMax]uint32{} {
		t.Errorf("a flat spectrum has phases: %v", ph)
	}
	// Around a formant the phase goes from ahead to behind, as through a
	// resonance.
	for i := range sa {
		sa[i] = int16(8000 * math.Exp(-math.Abs(float64(i-20))/4))
	}
	ph := regenPhases(sa)
	if a, b, c := int32(ph[17]), int32(ph[20]), int32(ph[23]); a <= 0 || c >= 0 || b <= c || b >= a {
		t.Errorf("phases below, at and above a formant: %d, %d, %d", a, b, c)
	}
}

// A steady voice has the same pulse shape all along with RegeneratePhases;
// the reference's phases move when some of the harmonics are unvoiced.
func TestRegeneratePhasesSteady(t *testing.T) {
	const period = 80 // samples: 100 Hz, two periods a frame
	m := Model{W0: math.MaxInt32/period + 1, L: 36}
	for i := range m.L {
		m.Amp[i] = 300
		m.Voiced[i] = i < 18
	}
	change := func(d *Decoder) float64 {
		var last [160]int16
		diff, all := 0.0, 0.0
		for n := range 60 {
			// Only the voiced part: the noise changes in any case.
			d.Synthesize(&m)
			var out [160]int16
			c := *d
			c.vSynt(&c.param, &out)
			if n >= 10 {
				for j := range out {
					diff += math.Pow(float64(out[j])-float64(last[j]), 2)
					all += math.Pow(float64(out[j]), 2)
				}
			}
			last = out
		}
		return diff / all
	}
	d := NewDecoder()
	d.RegeneratePhases()
	if c := change(d); c > .001 {
		t.Errorf("a steady voice changes by %.4f of its power from frame to frame", c)
	}
	if c := change(NewDecoder()); c < .01 {
		t.Errorf("the reference's phases stand still (%.4f): the test sees nothing", c)
	}
}
