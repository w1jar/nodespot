package audio

import (
	"math"
	"testing"
)

// toneGainDb is the gain of l for a tone of hz.
func toneGainDb(l *LowPass, hz float64) float64 {
	l.Reset()
	const amp = 16000
	var in, out float64
	for n := 0; n < 20; n++ {
		var w Wide
		for i := range w {
			w[i] = int16(amp * math.Sin(2*math.Pi*hz*float64(n*len(w)+i)/WideRate))
		}
		x := w
		l.Process(&w)
		if n < 2 {
			continue
		}
		for i := range w {
			in += float64(x[i]) * float64(x[i])
			out += float64(w[i]) * float64(w[i])
		}
	}
	return 10 * math.Log10(max(out, 1e-9)/in)
}

// The limit is the highest sound that gets through, and up to 600 Hz below it
// nothing changes.
func TestLowPass(t *testing.T) {
	for _, limit := range []float64{5000, 5500, 6000} {
		l := NewLowPass(limit)
		for _, hz := range []float64{100, 1000, 3000, limit - 600} {
			if db := toneGainDb(l, hz); math.Abs(db) > 0.05 {
				t.Errorf("limit %.0f: %.0f Hz changes by %+.2f dB", limit, hz, db)
			}
		}
		for _, hz := range []float64{limit, limit + 500, 8000, 12000, 20000} {
			if db := toneGainDb(l, hz); db > -60 {
				t.Errorf("limit %.0f: %.0f Hz is only %.1f dB down", limit, hz, db)
			}
		}
	}
}

// Changing the rate adds no other sounds to a tone that gets through: none of
// 16 kHz minus the tone, for one.
func TestLowPassAddsNothing(t *testing.T) {
	for _, hz := range []float64{300, 1000, 2950, 5400} {
		l := NewLowPass(6000)
		var left, all float64
		for n := 0; n < 10; n++ {
			var w Wide
			for i := range w {
				w[i] = int16(math.Round(30000 * math.Sin(2*math.Pi*hz*float64(n*len(w)+i)/WideRate)))
			}
			out := l.run(&w)
			if n < 3 {
				continue
			}
			var c, s float64 // 20 ms hold a whole number of periods
			for i, v := range out {
				p := 2 * math.Pi * hz * float64(i) / WideRate
				c, s = c+v*math.Cos(p)*2/WideSamples, s+v*math.Sin(p)*2/WideSamples
			}
			for i, v := range out {
				p := 2 * math.Pi * hz * float64(i) / WideRate
				d := v - c*math.Cos(p) - s*math.Sin(p)
				left, all = left+d*d, all+v*v
			}
		}
		if db := 10 * math.Log10(left/all); db > -65 {
			t.Errorf("%.0f Hz: other sounds are only %.1f dB down", hz, db)
		}
	}
}

// Audio far over full scale comes out below the limit and without clipping;
// audio that fits is only filtered.
func TestAirLimit(t *testing.T) {
	var quiet, loud float64
	a, l := NewAirLimit(5500), NewLowPass(5500)
	var late []int16
	var got []int16
	for n := 0; n < 20; n++ {
		var w Wide
		for i := range w {
			w[i] = int16(20000 * math.Sin(2*math.Pi*900*float64(n*len(w)+i)/WideRate))
		}
		x := w
		a.Process(&w)
		l.Process(&x)
		got, late = append(got, w[:]...), append(late, x[:]...)
	}
	for i := airBlock; i < len(got); i++ {
		if got[i] != late[i-airBlock] {
			t.Fatalf("sample %d of audio that fits is changed", i)
		}
	}
	a = NewAirLimit(5500)
	for n := 0; n < 40; n++ {
		var w Wide
		for i := range w { // a full square wave of 2500 Hz, which starts and stops
			v := math.Sin(2 * math.Pi * 2500 * float64(n*len(w)+i) / WideRate)
			if n%8 < 5 {
				w[i] = int16(math.Copysign(32767, v))
			}
		}
		a.Process(&w)
		var c, s, c1, s1 float64
		for i, v := range w {
			if v == math.MaxInt16 || v == math.MinInt16 {
				t.Fatalf("frame %d clips", n)
			}
			p := 2 * math.Pi * float64(i) / WideRate
			c, s = c+float64(v)*math.Cos(7500*p), s+float64(v)*math.Sin(7500*p)
			c1, s1 = c1+float64(v)*math.Cos(2500*p), s1+float64(v)*math.Sin(2500*p)
		}
		if n%8 == 3 {
			quiet, loud = max(quiet, math.Hypot(c, s)), math.Hypot(c1, s1)
		}
	}
	if db := 20 * math.Log10(quiet/loud); db > -60 {
		t.Errorf("the third harmonic is only %.1f dB down", db)
	}
}

func BenchmarkLowPass(b *testing.B) {
	l := NewLowPass(5500)
	var w Wide
	for i := range w {
		w[i] = int16(i * 7)
	}
	for b.Loop() {
		l.Process(&w)
	}
}
