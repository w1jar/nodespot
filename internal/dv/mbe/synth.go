// SPDX-License-Identifier: GPL-3.0-or-later

// Package mbe makes the sound of the MBE voice codecs, D-Star's AMBE
// (internal/dv/ambe2400) and P25's IMBE (internal/dv/imbe). Their frames say
// the same about 20 ms of speech: its pitch, how loud each harmonic of it is
// and which ones are voiced.
//
// It does so as an AMBE-3000 chip does for D-Star. That was measured on one
// (2026-12-28): 256 calls of made-up frames, and how each harmonic of the
// chip's sound goes. For steady voiced sounds this gives the chip's waveform
// with an error of 1 to 2 % of its power.
//
// A frame is played in two halves of 80 samples. The first half goes to the
// point midway between the last frame and this one, the second half to this
// one; between two points the sound of the one fades into that of the other,
// in a straight line.
package mbe

import "math"

const (
	// MaxHarm is the most harmonics a frame has.
	MaxHarm = 56
	// Silence is the log2 amplitude of silence.
	Silence = -8.
	// Unpitched is the pitch of a frame that has none.
	Unpitched = 1. / 32
	// FFTLen is the longest FFT.
	FFTLen = 512

	half    = 80  // samples between two points
	fftSize = 256 // of the noise

	// chipLevel is the log2 amplitude the chip plays the codebooks' 0 at.
	chipLevel = .992
	// noiseLevel is how much lower the chip plays unvoiced sounds, in log2.
	noiseLevel = -.05

	// The phases (see phases).
	regenReach = 19
	regenScale = .44
	regenEdge  = -.59 // log2 per harmonic, past the last one
	regenZero  = -.26 // the log2 amplitude at 0 Hz

	// pitchLag is how many samples the pitch runs behind the points.
	pitchLag = 16
)

// Frame is what a frame's sound is made from.
type Frame struct {
	Pitch  float64          // cycles per sample
	L      int              // harmonics
	LogM   [MaxHarm]float64 // log2 amplitudes as decoded
	Voiced [MaxHarm]bool

	loud [MaxHarm]float64 // LogM sharpened (enhance)
}

// point is the sound at the end of a half.
type point struct {
	l        int
	cos, sin [MaxHarm]float64 // of the voiced harmonics
	noise    [2 * half]float64
}

// Synth plays the frames of a call. It is not safe for concurrent use.
type Synth struct {
	tone  func(hz float64) float64
	last  Frame
	pt    point
	pitch [2]float64 // the pitch of the last frame, and of the one before it
	turn  float64    // the phase of the pitch, in turns
	seed  uint32
	white [fftSize + 2*half]float64 // the noise around the next points
}

// New returns a Synth for a new call. tone is how much louder it plays a
// frequency, in log2.
func New(tone func(hz float64) float64) *Synth {
	s := &Synth{tone: tone, seed: 1}
	s.last.Quiet()
	s.pitch = [2]float64{s.last.Pitch, s.last.Pitch}
	for i := range s.white {
		s.white[i] = s.random()
	}
	return s
}

// Quiet makes f silent.
func (f *Frame) Quiet() {
	*f = Frame{Pitch: Unpitched, L: Harmonics(Unpitched)}
	for i := range f.L {
		f.LogM[i], f.loud[i] = Silence, Silence
	}
}

// random is a sample of white noise, with a power of 1.
func (s *Synth) random() float64 {
	s.seed = s.seed*1664525 + 1013904223
	return (float64(s.seed)/(1<<31) - 1) * math.Sqrt(3)
}

// Harmonics is the number of harmonics at the pitch w0.
func Harmonics(w0 float64) int { return min(max(int(.4627/w0), 9), MaxHarm) }

// Play is the 20 ms of f.
func (s *Synth) Play(f *Frame) (out [160]float64) {
	enhance(f.loud[:f.L], f.LogM[:f.L], f.Pitch)
	var mid Frame
	if f.Pitch == Unpitched {
		mid = s.last // silence comes only in the second half
	} else {
		between(&mid, &s.last, f)
	}
	if !s.last.anyVoiced() { // it had no pitch to go from
		s.pitch = [2]float64{f.Pitch, f.Pitch}
	}
	w := [3]float64{s.pitch[1], s.pitch[0], f.Pitch}
	s.toPoint(&mid, out[:half], w, 0)
	s.toPoint(f, out[half:], w, half)
	s.pitch = [2]float64{f.Pitch, s.pitch[0]}
	s.last = *f
	return out
}

func (f *Frame) anyVoiced() bool {
	for _, v := range f.Voiced[:f.L] {
		if v {
			return true
		}
	}
	return false
}

// between puts in m the frame midway from a to b, by their logarithms. Its
// voicing is still a's.
func between(m, a, b *Frame) {
	m.Pitch = math.Sqrt(a.Pitch * b.Pitch)
	m.L = Harmonics(m.Pitch)
	ra, rb := float64(a.L)/float64(m.L), float64(b.L)/float64(m.L)
	for i := range m.L {
		xa, xb := float64(i+1)*ra, float64(i+1)*rb
		m.LogM[i] = (Stretched(a.LogM[:a.L], xa) + Stretched(b.LogM[:b.L], xb)) / 2
		m.loud[i] = (Stretched(a.loud[:a.L], xa) + Stretched(b.loud[:b.L], xb)) / 2
		m.Voiced[i] = a.Voiced[min(max(int(math.Round(xa)), 1), a.L)-1]
	}
}

// Stretched is v, whose first value is harmonic 1's, at harmonic x.
func Stretched(v []float64, x float64) float64 {
	o := int(x)
	fr := x - float64(o)
	a, b := min(max(o-1, 0), len(v)-1), min(o, len(v)-1)
	return v[a]*(1-fr) + v[b]*fr
}

// toPoint plays the half that goes from the last point to f, samples at and on
// of the frame. w is the pitch of the frame before the last, the last and this.
func (s *Synth) toPoint(f *Frame, out []float64, w [3]float64, at int) {
	var p point
	s.voice(&p, f)
	s.hiss(&p, f)
	for i := range out {
		t := float64(at + i)
		// The pitch goes from one frame's to the next in a straight line of its
		// logarithm.
		from, to, x := w[0], w[1], (t+.5+2*half-pitchLag)/(2*half)
		if x >= 1 {
			from, to, x = w[1], w[2], x-1
		}
		u := float64(i) / half
		sn, cs := math.Sincos(2 * math.Pi * s.turn)
		out[i] = (1-u)*(s.pt.at(cs, sn)+s.pt.noise[half+i]) + u*(p.at(cs, sn)+p.noise[i])
		s.turn += from * math.Pow(to/from, x)
		s.turn -= math.Floor(s.turn)
	}
	s.pt = p
}

// at is the voiced sound of p where the pitch's phase has the cosine cs and
// the sine sn (Clenshaw's sum).
func (p *point) at(cs, sn float64) float64 {
	var a1, a2, b1, b2 float64
	c := 2 * cs
	for i := p.l - 1; i >= 0; i-- {
		a1, a2 = p.cos[i]+c*a1-a2, a1
		b1, b2 = p.sin[i]+c*b1-b2, b1
	}
	return a1*cs - a2 + b1*sn
}

// voice puts the voiced harmonics of f in p.
func (s *Synth) voice(p *point, f *Frame) {
	p.l = 0
	for i, v := range f.Voiced[:f.L] {
		if v {
			p.l = i + 1
		}
	}
	if p.l == 0 {
		return
	}
	var ph [MaxHarm]float64
	phases(ph[:f.L], f.LogM[:f.L])
	for i := range p.l {
		if !f.Voiced[i] {
			continue
		}
		hz := 8000 * f.Pitch * float64(i+1)
		k := hz / 3000
		sn, cs := math.Sincos(ph[i] + 153/hz - .3*k*k*k)
		a := math.Exp2(f.loud[i] + chipLevel + s.tone(hz))
		p.cos[i], p.sin[i] = a*cs, -a*sn
	}
}

// ChipTone is the tone (New) of an AMBE-3000: it takes away the lowest sounds and
// raises the highest.
func ChipTone(hz float64) float64 {
	switch {
	case hz < 130:
		x := (130 - hz) / 60
		return -x * x
	case hz > 2450:
		return (hz - 2450) * .557 / 1225
	}
	return 0
}

// phases puts in ph the phases, in radians, that go with the log2 amplitudes
// logm: the frames do not have them. A voice tract is close to minimum phase, so
// its phase follows from the slope of its log spectrum (a discrete Hilbert
// transform). The method is that of US patent 5,701,390, expired in 2015; what
// is past the ends of the spectrum is the chip's.
func phases(ph, logm []float64) {
	n := len(logm)
	var a [MaxHarm + regenReach + 1]float64 // from 0 Hz
	a[0] = regenZero
	copy(a[1:], logm)
	for j := 1; j <= regenReach; j++ {
		a[n+j] = logm[n-1] + regenEdge*float64(j)
	}
	for i := range ph {
		x := 0.0
		for m := 1; m <= regenReach; m += 2 {
			x += (a[i+1+m] - a[max(i+1-m, m-i-1)]) / float64(m)
		}
		ph[i] = regenScale * x
	}
}

// hiss puts the noise of f's unvoiced harmonics in p: the same white noise for
// every point, with the spectrum of that point.
func (s *Synth) hiss(p *point, f *Frame) {
	var re, im [fftSize]float64
	copy(re[:], s.white[:fftSize])
	copy(s.white[:], s.white[half:])
	for i := len(s.white) - half; i < len(s.white); i++ {
		s.white[i] = s.random()
	}
	var gain [MaxHarm]float64
	some := false
	for i := range f.L {
		if !f.Voiced[i] {
			some = true
			// White noise of power 1 has a power of 2 w0 in the band of a harmonic.
			gain[i] = math.Exp2(f.loud[i]+chipLevel+noiseLevel+s.tone(8000*f.Pitch*float64(i+1))) / (2 * math.Sqrt(f.Pitch))
		}
	}
	if !some {
		return
	}
	FFT(re[:], im[:])
	for k := range fftSize/2 + 1 {
		g := 0.0
		if i := int(math.Round(float64(k)/fftSize/f.Pitch)) - 1; i >= 0 && i < f.L {
			g = gain[i]
		}
		g /= fftSize
		re[k], im[k] = re[k]*g, -im[k]*g // conjugated, for the way back
		if k > 0 && k < fftSize/2 {
			re[fftSize-k], im[fftSize-k] = re[k], -im[k]
		}
	}
	FFT(re[:], im[:])
	copy(p.noise[:], re[fftSize/2-half:])
}

// twiddle[k] is exp(-2 pi i k / FFTLen).
var twiddle = func() (t [FFTLen / 2][2]float64) {
	for k := range t {
		s, c := math.Sincos(-2 * math.Pi * float64(k) / FFTLen)
		t[k] = [2]float64{c, s}
	}
	return
}()

// FFT is the Fourier transform of re and im, in place. Their length is a power
// of 2 up to FFTLen.
func FFT(re, im []float64) {
	size := len(re)
	for i, j := 1, 0; i < size; i++ {
		b := size / 2
		for ; j&b != 0; b /= 2 {
			j ^= b
		}
		j |= b
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for n := 2; n <= size; n *= 2 {
		for at := 0; at < size; at += n {
			for k := range n / 2 {
				t := twiddle[k*(FFTLen/n)]
				a, b := at+k, at+k+n/2
				x := re[b]*t[0] - im[b]*t[1]
				y := re[b]*t[1] + im[b]*t[0]
				re[b], im[b] = re[a]-x, im[a]-y
				re[a], im[a] = re[a]+x, im[a]+y
			}
		}
	}
}

// enhance puts in loud the log2 amplitudes logm with the formants sharpened,
// as P25 does it (TIA-102.BABA, 8): the harmonics that stand out get up to
// 1.2 times louder and the others down to half, with the same power in all.
func enhance(loud, logm []float64, w0 float64) {
	var r0, r1 float64
	var m, cs [MaxHarm]float64
	for i, v := range logm {
		m[i], cs[i] = math.Exp2(v), math.Cos(2*math.Pi*w0*float64(i+1))
		r0 += m[i] * m[i]
		r1 += m[i] * m[i] * cs[i]
	}
	den := w0 * r0 * (r0*r0 - r1*r1)
	if !(den > 0) {
		copy(loud, logm)
		return
	}
	sum := 0.0
	for i := range logm {
		if 8*(i+1) > len(logm) {
			x := .48 * (r0*r0 + r1*r1 - 2*r0*r1*cs[i]) / den
			m[i] *= min(max(math.Sqrt(m[i]*math.Sqrt(x)), .5), 1.2)
		}
		sum += m[i] * m[i]
	}
	k := math.Log2(r0/sum) / 2
	for i := range loud {
		loud[i] = math.Log2(m[i]) + k
	}
}
