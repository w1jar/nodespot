// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/mbe"
)

// vowel is n samples of a voice: pulses at f0 that ring at 500, 1500 and 2500 Hz.
func vowel(f0, level float64, n int) []int16 {
	x := make([]float64, n)
	sum := 0.0
	for at := 0.0; at < float64(n); at += 8000 / f0 {
		for i := int(math.Ceil(at)); i < min(n, int(at)+400); i++ {
			t := (float64(i) - at) / 8000
			x[i] += math.Exp(-400*t) * (math.Sin(2*math.Pi*500*t) + .5*math.Sin(2*math.Pi*1500*t) + .25*math.Sin(2*math.Pi*2500*t))
		}
	}
	for _, v := range x {
		sum += v * v
	}
	out := make([]int16, n)
	for i, v := range x {
		out[i] = int16(max(min(v*level/math.Sqrt(sum/float64(n)), math.MaxInt16), math.MinInt16))
	}
	return out
}

// through is x coded, and played by both decoders.
func through(x []int16) (ours, ref []int16) {
	e, d, r := NewEncoder(), NewDecoder(), newReference()
	for ; len(x) >= 160; x = x[160:] {
		f := e.Encode((*[160]int16)(x))
		a, b := d.Decode(&f), r.Decode(&f)
		ours, ref = append(ours, a[:]...), append(ref, b[:]...)
	}
	return
}

func rms(x []int16) float64 {
	s := 0.0
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
}

// crest is how far the peaks of each pitch period stand out, on average.
func crest(x []int16, period int) (c float64) {
	n := 0
	for ; len(x) >= 4*period; x = x[period:] {
		top := 0.0
		for _, v := range x[:period] {
			top = max(top, math.Abs(float64(v)))
		}
		c += top / rms(x[:period])
		n++
	}
	return c / float64(n)
}

// Voices and noise come back at their level, and the pulses of a low voice
// stand out more than those of the reference, which is what buzzes less. (The
// pulses of a high one are too close for that.)
func TestSound(t *testing.T) {
	db := func(a, b []int16) float64 { return 20 * math.Log10(rms(a)/rms(b)) }
	for _, f0 := range []float64{90, 120, 180, 240} {
		in := vowel(f0, 2000, 80*160)
		out, ref := through(in)
		in, out, ref = in[20*160:], out[20*160:], ref[20*160:]
		if d := db(out, in); math.Abs(d) > 2 {
			t.Errorf("%v Hz: %+.1f dB", f0, d)
		}
		p := int(8000 / f0)
		if a, b := crest(out, p), crest(ref, p); f0 < 150 && a < b*1.1 {
			t.Errorf("%v Hz: the pulses stand out %.2f, the reference's %.2f, before coding %.2f", f0, a, b, crest(in, p))
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	in := make([]int16, 80*160)
	for i := range in {
		in[i] = int16(r.NormFloat64() * 1000)
	}
	if out, _ := through(in); math.Abs(db(out[3200:], in[3200:])) > 2 {
		t.Errorf("noise: %+.1f dB", db(out[3200:], in[3200:]))
	}
}

// A very low voice is a breath if it has little power under 1 kHz.
func TestBreath(t *testing.T) {
	for _, c := range []struct {
		hz, low, high float64 // log2 amplitudes under and over 1 kHz
		want          bool
	}{
		{67, 5, 7, true},
		{67, 7, 7, true}, // most harmonics are over it
		{67, 9, 6, false},
		{85, 5, 7, false},
		{200, 5, 9, false},
	} {
		f := mbe.Frame{Pitch: c.hz / 8000}
		f.L = mbe.Harmonics(f.Pitch)
		for i := range f.L {
			f.LogM[i] = c.high
			if c.hz*float64(i+1) < 1000 {
				f.LogM[i] = c.low
			}
		}
		if got := breath(&f); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// Speech over full scale is not cut off, and nothing gets out of range.
func TestLoud(t *testing.T) {
	last := -1.
	for v := 0.; v < 200000; v += 100 {
		s := soft(v)
		if s < last || s > math.MaxInt16 || soft(-v) != -s || v <= 24000 && s != v {
			t.Fatalf("%v becomes %v after %v", v, s, last)
		}
		last = s
	}
	if out, _ := through(vowel(110, 15000, 80*160)); rms(out[3200:]) < 8000 {
		t.Errorf("a loud voice plays at %.0f", rms(out[3200:]))
	}
	// Frames that say anything do not leave the decoder deaf.
	r := rand.New(rand.NewPCG(3, 4))
	d, e := NewDecoder(), NewEncoder()
	for range 5000 {
		var f [11]byte
		for i := range f {
			f[i] = byte(r.UintN(256))
		}
		d.Decode(&f)
	}
	var out []int16
	for x := vowel(120, 2000, 100*160); len(x) >= 160; x = x[160:] {
		f := e.Encode((*[160]int16)(x))
		o := d.Decode(&f)
		out = append(out, o[:]...)
	}
	if l := rms(out[50*160:]); l < 1400 || l > 2800 {
		t.Errorf("after damaged frames a voice of 2000 plays at %.0f", l)
	}
}
