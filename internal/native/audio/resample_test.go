package audio

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func resSine(freq, rate float64, n int, amp float64) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(math.Round(amp * math.Sin(2*math.Pi*freq*float64(i)/rate)))
	}
	return out
}

// resTone returns the amplitude of the component at freq (Goertzel-like
// correlation) over x, ignoring the first skip samples.
func resTone(x []int16, freq, rate float64, skip int) float64 {
	var re, im float64
	n := 0
	for i := skip; i < len(x); i++ {
		w := 2 * math.Pi * freq * float64(i) / rate
		re += float64(x[i]) * math.Cos(w)
		im += float64(x[i]) * math.Sin(w)
		n++
	}
	return 2 * math.Hypot(re, im) / float64(n)
}

func resDb(r float64) float64 { return 20 * math.Log10(r) }

func TestFilterDCGain(t *testing.T) {
	var s float64
	for _, c := range resCoef {
		s += c
	}
	if math.Abs(s-1) > 1e-9 {
		t.Fatalf("DC gain = %v", s)
	}
	if len(resCoef) != resFactor*resPhaseLen {
		t.Fatalf("len = %d", len(resCoef))
	}
}

func TestDownFrequencyResponse(t *testing.T) {
	const amp = 10000.0
	tests := []struct {
		name     string
		freq     float64 // Hz at 48 kHz input
		alias    float64 // where it lands at 8 kHz
		minDB    float64
		maxDB    float64
		measured float64
	}{
		{"300 Hz", 300, 300, -0.3, 0.3, 0},
		{"1 kHz", 1000, 1000, -0.1, 0.1, 0},
		{"2 kHz", 2000, 2000, -0.2, 0.2, 0},
		{"3 kHz", 3000, 3000, -0.5, 0.2, 0},
		{"3.4 kHz", 3400, 3400, -1.5, 0.2, 0},
		{"5 kHz alias", 5000, 3000, math.Inf(-1), -60, 0},
		{"6 kHz alias", 6000, 2000, math.Inf(-1), -60, 0},
		{"7 kHz alias", 7000, 1000, math.Inf(-1), -60, 0},
		{"11 kHz alias", 11000, 3000, math.Inf(-1), -60, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := resSine(tc.freq, 48000, 48000, amp)
			out := NewDown().Process(in, nil)
			if len(out) != 8000 {
				t.Fatalf("len(out) = %d, want 8000", len(out))
			}
			g := resDb(resTone(out, tc.alias, 8000, 100) / amp)
			if g < tc.minDB || g > tc.maxDB {
				t.Errorf("gain = %.2f dB, want %.1f..%.1f", g, tc.minDB, tc.maxDB)
			}
		})
	}
}

func TestUpFrequencyResponse(t *testing.T) {
	const amp = 10000.0
	tests := []struct {
		name  string
		freq  float64
		image float64 // image frequency at 48 kHz, 0 for none
	}{
		{"500 Hz", 500, 7500},
		{"1 kHz", 1000, 7000},
		{"3 kHz", 3000, 5000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := resSine(tc.freq, 8000, 8000, amp)
			out := NewUp().Process(in, nil)
			if len(out) != 48000 {
				t.Fatalf("len(out) = %d", len(out))
			}
			g := resDb(resTone(out, tc.freq, 48000, 600) / amp)
			if math.Abs(g) > 0.5 {
				t.Errorf("gain = %.2f dB", g)
			}
			img := resDb(resTone(out, tc.image, 48000, 600) / amp)
			if img > -60 {
				t.Errorf("image at %.0f Hz = %.1f dB, want below -60", tc.image, img)
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	// 8k -> 48k -> 8k keeps the signal with a constant delay of
	// (len(h)-1)/6 = 32 samples (two filters of 96 samples at 48 kHz).
	const amp = 12000.0
	for _, freq := range []float64{400, 1000, 2500} {
		in := resSine(freq, 8000, 4000, amp)
		mid := NewUp().Process(in, nil)
		out := NewDown().Process(mid, nil)
		if len(out) != len(in) {
			t.Fatalf("len = %d", len(out))
		}
		const delay = 32
		var errSum, sigSum float64
		for i := 400; i < len(in)-delay; i++ {
			d := float64(out[i+delay]) - float64(in[i])
			errSum += d * d
			sigSum += float64(in[i]) * float64(in[i])
		}
		snr := 10 * math.Log10(sigSum/errSum)
		if snr < 50 {
			t.Errorf("%.0f Hz: round trip SNR = %.1f dB, want >= 50", freq, snr)
		}
	}
}

func TestChunkingIsTransparent(t *testing.T) {
	in := resSine(1000, 48000, 9600, 8000)
	whole := NewDown().Process(in, nil)
	d := NewDown()
	var parts []int16
	// Chunk sizes that are not multiples of 6 exercise the phase carry.
	for i := 0; i < len(in); {
		n := min(7+i%13, len(in)-i)
		parts = d.Process(in[i:i+n], parts)
		i += n
	}
	if len(parts) != len(whole) {
		t.Fatalf("len = %d, want %d", len(parts), len(whole))
	}
	for i := range whole {
		if parts[i] != whole[i] {
			t.Fatalf("sample %d: %d != %d", i, parts[i], whole[i])
		}
	}
	u1 := NewUp().Process(resSine(700, 8000, 400, 8000), nil)
	u := NewUp()
	var u2 []int16
	src := resSine(700, 8000, 400, 8000)
	for i := 0; i < len(src); i += 37 {
		u2 = u.Process(src[i:min(i+37, len(src))], u2)
	}
	for i := range u1 {
		if u1[i] != u2[i] {
			t.Fatalf("up sample %d differs", i)
		}
	}
}

func TestClipping(t *testing.T) {
	tests := []struct {
		in   float64
		want int16
	}{{0, 0}, {1.4, 1}, {1.6, 2}, {40000, 32767}, {-40000, -32768}}
	for _, tc := range tests {
		if got := clip16(tc.in); got != tc.want {
			t.Errorf("clip16(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestWideFrames(t *testing.T) {
	// Frame by frame is the same as in one piece, both ways.
	in := resSine(700, SampleRate, 5*FrameSamples, 8000)
	wantUp := NewUp().Process(in, nil)
	wantDown := NewDown().Process(wantUp, nil)
	u, d := NewUp(), NewDown()
	for i := 0; i < 5; i++ {
		var f Frame
		copy(f[:], in[i*FrameSamples:])
		w := u.Frame(&f)
		if !slices.Equal(w[:], wantUp[i*WideSamples:(i+1)*WideSamples]) {
			t.Fatalf("up: frame %d differs", i)
		}
		g := d.Frame(&w)
		if !slices.Equal(g[:], wantDown[i*FrameSamples:(i+1)*FrameSamples]) {
			t.Fatalf("down: frame %d differs", i)
		}
	}
	u.Reset()
	d.Reset()
	if w := u.Frame(&Frame{}); w != (Wide{}) {
		t.Error("up: sound after Reset")
	}
	if f := d.Frame(&Wide{}); f != (Frame{}) {
		t.Error("down: sound after Reset")
	}
}

func TestWideProcessingMatchesFrame(t *testing.T) {
	// The AGC and the gain do to a tone at 48 kHz what they do to it at
	// 8 kHz, and the 8 kHz side is what a plain Frame becomes.
	p := DefaultAGCParams()
	for _, hz := range []float64{100, 500, 1000, 2500} {
		in8 := resSine(hz, SampleRate, 50*FrameSamples, 1500)
		in48 := resSine(hz, WideRate, 50*WideSamples, 1500)
		a8, both := NewAGC(), NewSoundAGC()
		var f Frame
		s := Sound{Wide: new(Wide)}
		for i := 0; i < 50; i++ {
			copy(f[:], in8[i*FrameSamples:])
			s.PCM = f
			copy(s.Wide[:], in48[i*WideSamples:])
			ApplyGain(&f, 3)
			s.Gain(3)
			a8.Process(&f, p)
			both.Process(&s, p)
			if s.PCM != f || both.GainDb() != a8.GainDb() {
				t.Fatalf("%v Hz, frame %d: the 8 kHz side is not as without a 48 kHz one", hz, i)
			}
		}
		level := func(x []int16) float64 {
			var s float64
			for _, v := range x {
				s += float64(v) * float64(v)
			}
			return 10 * math.Log10(s/float64(len(x))+1e-9)
		}
		if l8, l48 := level(f[:]), level(s.Wide[:]); math.Abs(l8-l48) > 0.5 {
			t.Errorf("%v Hz: %.2f dB at 8 kHz, %.2f dB at 48 kHz", hz, l8, l48)
		}
	}
}

// Silence is not worked out, which must not cut the end of a sound off or
// change its start.
func TestUpSilence(t *testing.T) {
	u := NewUp()
	var f, zero Frame
	for i := range f {
		f[i] = int16(9000 * math.Sin(2*math.Pi*700*float64(i)/SampleRate))
	}
	var got []int16
	for _, x := range []*Frame{&zero, &f, &zero, &zero, &f} {
		got = u.Process(x[:], got)
	}
	// The same by hand: the filter over all of the input at once.
	in := make([]float64, len(u.hist), len(u.hist)+5*len(f))
	for _, x := range []*Frame{&zero, &f, &zero, &zero, &f} {
		for _, s := range x {
			in = append(in, float64(s))
		}
	}
	for i := range got {
		var v float64
		for j := range resPhaseLen {
			v += resCoef[resFactor*j+i%resFactor] * in[len(u.hist)+i/resFactor-j]
		}
		if want := clip16(v * resFactor); got[i] != want {
			t.Fatalf("sample %d is %d, want %d", i, got[i], want)
		}
	}
	if len(got) != 5*WideSamples || got[2*WideSamples] == 0 {
		t.Errorf("%d samples, the first after the sound is %d", len(got), got[2*WideSamples])
	}
}

// The converters work the filter out in another order than its formula, which
// must not change a sample.
func TestConvertersFollowTheFormula(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	in := make([]int16, 20*WideSamples)
	for i := range in {
		in[i] = int16(rng.IntN(65536) - 32768)
	}
	at := func(i int) float64 {
		if i < 0 {
			return 0
		}
		return float64(in[i])
	}
	for i, got := range NewDown().Process(in, nil) {
		var v float64
		for k, c := range resCoef {
			v += c * at(resFactor*i-k)
		}
		if want := clip16(v); got != want {
			t.Fatalf("down: sample %d is %d, want %d", i, got, want)
		}
	}
	for i, got := range NewUp().Process(in[:20*FrameSamples], nil) {
		var v float64
		for j := range resPhaseLen {
			v += resCoef[resFactor*j+i%resFactor] * at(i/resFactor-j)
		}
		if want := clip16(v * resFactor); got != want {
			t.Fatalf("up: sample %d is %d, want %d", i, got, want)
		}
	}
}

func BenchmarkDown(b *testing.B) {
	d := NewDown()
	w := Wide{1, 2, 3}
	for b.Loop() {
		d.Frame(&w)
	}
}

func BenchmarkUp(b *testing.B) {
	u := NewUp()
	f := Frame{1, 2, 3}
	for b.Loop() {
		u.Frame(&f)
	}
}
