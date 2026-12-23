package audio

import (
	"math"
	"math/rand/v2"
	"testing"
)

// essTone adds a tone of amplitude amp (1 is full scale) to frame k.
func essTone(f *Frame, k int, hz, amp float64) {
	for i := range f {
		f[i] += int16(32767 * amp * math.Sin(2*math.Pi*hz/SampleRate*float64(k*len(f)+i)))
	}
}

func essPower(f *Frame) (p float64) {
	for _, s := range f {
		p += float64(s) * float64(s)
	}
	return p
}

// A vowel comes through whole, only later; a hissy sound louder than the
// vowels is turned down, by essMaxCut at most, and the vowel after it is whole
// again.
func TestDeEsser(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	d := NewDeEsser()
	var last Frame
	var hissIn, hissOut float64
	for k := range 150 {
		var f Frame
		hiss := k >= 50 && k < 60
		if hiss {
			for i := range f {
				f[i] = int16(r.NormFloat64() * 6000)
			}
			// Noise has as much under the split; leave the top, as an "s".
			h := NewHighPass(2500, SampleRate)
			h.Process(&f)
		} else {
			essTone(&f, k, 500, .1)
			essTone(&f, k, 2500, .03)
		}
		in := f
		d.Process(&f)
		switch {
		case hiss && k >= 52:
			hissIn += essPower(&in)
			hissOut += essPower(&f)
		case k > 5 && k < 49, k > 75:
			both := append(last[:], in[:]...)
			for i, s := range f {
				if want := both[FrameSamples-essTaps/2+i]; math.Abs(float64(s)-float64(want)) > 3 {
					t.Fatalf("vowel, frame %d sample %d: %d, want %d", k, i, s, want)
				}
			}
		}
		last = in
	}
	if db := 10 * math.Log10(hissOut/hissIn); db > -6 || db < -12.5 {
		t.Fatalf("the hiss changed by %.1f dB", db)
	}
}

// With HeadroomDb, audio that comes in lower is leveled to the same, and what
// is under the gate is left alone.
func TestAGCHeadroom(t *testing.T) {
	a, b := NewAGC(), NewAGC()
	p := AGCParams{TargetDb: -22, MaxGainDb: 6}
	q := p
	q.HeadroomDb = 20 * math.Log10(4)
	for _, amp := range []float64{.6, .02} {
		a.Reset()
		b.Reset()
		for k := range 200 {
			var f, g Frame
			essTone(&f, k, 440, amp)
			essTone(&g, k, 440, amp/4)
			a.Process(&f, p)
			b.Process(&g, q)
			if x, y := math.Sqrt(essPower(&f)), math.Sqrt(essPower(&g)); k >= 150 && math.Abs(x-y) > .04*x {
				t.Fatalf("at %v, frame %d: %.0f and %.0f", amp, k, x, y)
			}
		}
	}
	b.Reset()
	for k := range 50 {
		var f Frame
		essTone(&f, k, 440, .002/4)
		b.Process(&f, q)
	}
	if b.GainDb() != 0 {
		t.Fatalf("noise is raised by %.1f dB", b.GainDb())
	}
}
