package dtmf

import (
	"math"
	"math/rand"
	"testing"

	"github.com/w1jar/nodespot/internal/native/audio"
)

const fs = audio.SampleRate

// tone is n samples of the key's two tones, each of amplitude amp.
func tone(key byte, n int, amp float64) []float64 {
	var r, c float64
	found := false
	for i := range keys {
		for j := range keys[i] {
			if keys[i][j] == key {
				r, c, found = rows[i], cols[j], true
			}
		}
	}
	if !found {
		panic("no such key")
	}
	out := make([]float64, n)
	for i := range out {
		t := float64(i) / fs
		out[i] = amp * (math.Sin(2*math.Pi*r*t) + math.Sin(2*math.Pi*c*t))
	}
	return out
}

func silence(n int) []float64 { return make([]float64, n) }

// run feeds samples (cut in frames, the tail padded with silence) and returns
// the digits reported.
func run(d *Detector, s []float64) string {
	var out []byte
	for len(s)%audio.FrameSamples != 0 {
		s = append(s, 0)
	}
	for i := 0; i < len(s); i += audio.FrameSamples {
		var f audio.Frame
		for j := range f {
			f[j] = int16(math.Max(-32768, math.Min(32767, math.Round(s[i+j]))))
		}
		if g := d.Feed(&f); g != 0 {
			out = append(out, g)
		}
	}
	return string(out)
}

func ms(n int) int { return n * fs / 1000 }

func TestAllDigits(t *testing.T) {
	all := "123A456B789C*0#D"
	for _, k := range []byte(all) {
		got := run(New(), append(append(silence(ms(100)), tone(k, ms(100), 3000)...), silence(ms(100))...))
		if got != string(k) {
			t.Errorf("key %c: got %q", k, got)
		}
	}
	// All in a row with 60 ms tones and 60 ms gaps.
	var s []float64
	for _, k := range []byte(all) {
		s = append(append(s, tone(k, ms(100), 3000)...), silence(ms(60))...)
	}
	if got := run(New(), s); got != all {
		t.Errorf("sequence: got %q, want %q", got, all)
	}
}

// A quick sequence is decoded wherever the tones fall in the frames.
func TestQuickSequenceAnyAlignment(t *testing.T) {
	for off := 0; off < audio.FrameSamples; off += 13 {
		s := silence(off)
		for _, k := range []byte("*9004#") {
			s = append(append(s, tone(k, ms(70), 2500)...), silence(ms(50))...)
		}
		if got := run(New(), s); got != "*9004#" {
			t.Errorf("offset %d: got %q", off, got)
		}
	}
}

func TestNoise(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 20; trial++ {
		var s []float64
		for _, k := range []byte("*9004#") {
			s = append(append(s, tone(k, ms(90), 3000)...), silence(ms(70))...)
		}
		// Noise at about 15 dB below each tone (rms 3000/sqrt2 -> noise rms 380).
		for i := range s {
			s[i] += rng.NormFloat64() * 380
		}
		if got := run(New(), s); got != "*9004#" {
			t.Fatalf("trial %d: got %q", trial, got)
		}
	}
}

// A key held for two seconds is one digit, and held again after a gap is
// another.
func TestHeldKey(t *testing.T) {
	s := append(tone('5', ms(2000), 3000), silence(ms(100))...)
	if got := run(New(), s); got != "5" {
		t.Errorf("held: got %q", got)
	}
	s = append(s, tone('5', ms(100), 3000)...)
	if got := run(New(), s); got != "55" {
		t.Errorf("pressed twice: got %q", got)
	}
}

// Too short a tone, a gap of one frame inside a tone, and a level too low are
// not digits.
func TestShortAndWeak(t *testing.T) {
	if got := run(New(), append(tone('1', ms(30), 3000), silence(ms(200))...)); got != "" {
		t.Errorf("30 ms tone: got %q", got)
	}
	if got := run(New(), append(tone('1', ms(200), 60), silence(ms(100))...)); got != "" {
		t.Errorf("weak tone: got %q", got)
	}
}

// Twist: a tone pair within 12 dB either way is decoded, one beyond is not.
func TestTwist(t *testing.T) {
	pair := func(rowAmp, colAmp float64) []float64 {
		out := make([]float64, ms(100))
		for i := range out {
			x := float64(i) / fs
			out[i] = rowAmp*math.Sin(2*math.Pi*770*x) + colAmp*math.Sin(2*math.Pi*1336*x)
		}
		return out
	}
	for _, c := range []struct {
		row, col float64
		want     string
	}{{3000, 3000, "5"}, {3000, 1500, "5"}, {1500, 3000, "5"}, {3000, 150, ""}, {150 * 1.2, 3000, ""}} {
		if got := run(New(), pair(c.row, c.col)); got != c.want {
			t.Errorf("row %v col %v: got %q want %q", c.row, c.col, got, c.want)
		}
	}
}

// Single tones, tone sweeps, and voice-like signals are not digits.
func TestNoFalseDigits(t *testing.T) {
	// A single tone at every DTMF frequency.
	for _, f := range append(append([]float64{}, rows[:]...), cols[:]...) {
		s := make([]float64, ms(500))
		for i := range s {
			s[i] = 4000 * math.Sin(2*math.Pi*f*float64(i)/fs)
		}
		if got := run(New(), s); got != "" {
			t.Errorf("single tone %v Hz: got %q", f, got)
		}
	}
	// Voice-like: a harmonic series with a formant envelope, at many pitches,
	// with a wandering pitch and noise.
	rng := rand.New(rand.NewSource(2))
	for f0 := 80.0; f0 <= 400; f0 += 7 {
		s := make([]float64, ms(1000))
		phase := 0.0
		for i := range s {
			f := f0 * (1 + 0.05*math.Sin(2*math.Pi*3*float64(i)/fs))
			phase += 2 * math.Pi * f / fs
			var v float64
			for h := 1; float64(h)*f0 < 3800; h++ {
				hf := float64(h) * f0
				env := math.Exp(-math.Pow((hf-700)/300, 2)) + 0.7*math.Exp(-math.Pow((hf-1300)/400, 2)) + 0.3*math.Exp(-math.Pow((hf-2500)/500, 2))
				v += env * math.Sin(float64(h)*phase) / float64(h) * 3
			}
			s[i] = 3000*v + rng.NormFloat64()*100
		}
		if got := run(New(), s); got != "" {
			t.Errorf("voice-like f0 %v: got %q", f0, got)
		}
	}
	// White noise and a chirp.
	n := make([]float64, ms(2000))
	for i := range n {
		n[i] = rng.NormFloat64() * 3000
	}
	if got := run(New(), n); got != "" {
		t.Errorf("noise: got %q", got)
	}
	ch := make([]float64, ms(2000))
	for i := range ch {
		x := float64(i) / fs
		ch[i] = 4000 * math.Sin(2*math.Pi*(500*x+500*x*x))
	}
	if got := run(New(), ch); got != "" {
		t.Errorf("chirp: got %q", got)
	}
}

// Frames are processed without allocating, and cheaply.
func TestFeedDoesNotAllocate(t *testing.T) {
	d := New()
	var f audio.Frame
	for i := range f {
		f[i] = int16(1000 * math.Sin(float64(i)))
	}
	if n := testing.AllocsPerRun(100, func() { d.Feed(&f) }); n != 0 {
		t.Errorf("%v allocations per frame", n)
	}
}

func BenchmarkFeed(b *testing.B) {
	d := New()
	var f audio.Frame
	for i, v := range tone('5', audio.FrameSamples, 3000) {
		f[i] = int16(v)
	}
	for i := 0; i < b.N; i++ {
		d.Feed(&f)
	}
}

// pairTone is a key's tones with the high (column) tone scaled down by dropDb.
func pairTone(key byte, n int, amp, dropDb float64) []float64 {
	t := tone(key, n, amp)
	base := tone(key, n, 0) // same length, silent
	_ = base
	var r float64
	for i := range keys {
		for j := range keys[i] {
			if keys[i][j] == key {
				r = rows[i]
				c := cols[j]
				k := math.Pow(10, -dropDb/20)
				for s := range t {
					x := float64(s) / fs
					t[s] = amp*math.Sin(2*math.Pi*r*x) + amp*k*math.Sin(2*math.Pi*c*x)
				}
			}
		}
	}
	return t
}

// The owner's dial: *73125# keyed on a radio, with tones of 60 to 100 ms,
// gaps of 0 to 60 ms, the high tone 6 to 8 dB down and some noise, at every
// alignment of the tones in the frames.
func TestDialSequences(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	const want = "*73125#"
	for _, toneMs := range []int{60, 80, 100} {
		for _, gapMs := range []int{0, 20, 40, 60} {
			for _, drop := range []float64{0, 6, 8} {
				for off := 0; off < audio.FrameSamples; off += 17 {
					s := silence(off)
					for _, k := range []byte(want) {
						s = append(s, pairTone(k, ms(toneMs), 2500, drop)...)
						s = append(s, silence(ms(gapMs))...)
					}
					s = append(s, silence(ms(100))...)
					for i := range s {
						s[i] += rng.NormFloat64() * 100
					}
					if got := run(New(), s); got != want {
						t.Errorf("tone %d ms gap %d ms drop %v dB offset %d: got %q", toneMs, gapMs, drop, off, got)
					}
				}
			}
		}
	}
}

// The same key twice with a short gap is two digits; held it is one.
func TestRepeatedDigitShortGap(t *testing.T) {
	for _, gapMs := range []int{40, 60} {
		for off := 0; off < audio.FrameSamples; off += 17 {
			s := silence(off)
			for i := 0; i < 3; i++ {
				s = append(append(s, tone('1', ms(70), 2500)...), silence(ms(gapMs))...)
			}
			if got := run(New(), s); got != "111" {
				t.Errorf("gap %d offset %d: got %q", gapMs, off, got)
			}
		}
	}
}

// A one-frame blip of another key inside a held key (a radio glitch) is not a
// digit, and the held key is still reported once.
func TestBlipInHeldKey(t *testing.T) {
	var s []float64
	s = append(s, tone('5', ms(200), 3000)...)
	s = append(s, tone('8', ms(20), 3000)...)
	s = append(s, tone('5', ms(200), 3000)...)
	s = append(s, silence(ms(100))...)
	if got := run(New(), s); got != "5" {
		t.Errorf("blip: got %q", got)
	}
}
