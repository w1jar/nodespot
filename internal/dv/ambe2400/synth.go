// SPDX-License-Identifier: GPL-3.0-or-later

package ambe2400

import "math"

// The sound of a frame, made as an AMBE-3000 chip makes it. Everything here
// was measured on one (2026-12-28): 256 calls of made-up frames, and how each
// harmonic of the chip's sound goes. For steady voiced sounds this gives the
// chip's waveform with an error of 1 to 2 % of its power.
//
// A frame is played in two halves of 80 samples. The first half goes to the
// point midway between the last frame and this one, the second half to this
// one; between two points the sound of the one fades into that of the other,
// in a straight line.

const (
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

// frame is what a frame's sound is made from.
type frame struct {
	w0     float64 // cycles per sample
	l      int
	logm   [maxHarm]float64 // log2 amplitudes as decoded
	loud   [maxHarm]float64 // and sharpened (enhance)
	voiced [maxHarm]bool
}

// point is the sound at the end of a half.
type point struct {
	l        int
	cos, sin [maxHarm]float64 // of the voiced harmonics
	noise    [2 * half]float64
}

// synth plays frames. Its zero value is not ready: see newSynth.
type synth struct {
	last  frame
	pt    point
	pitch [2]float64 // the pitch of the last frame, and of the one before it
	turn  float64    // the phase of the pitch, in turns
	seed  uint32
	white [fftSize + 2*half]float64 // the noise around the next points
}

func newSynth() *synth {
	s := &synth{seed: 1}
	s.last.quiet()
	s.pitch = [2]float64{s.last.w0, s.last.w0}
	for i := range s.white {
		s.white[i] = s.random()
	}
	return s
}

// quiet makes f silent.
func (f *frame) quiet() {
	*f = frame{w0: pitchOf(b0Silent), l: harmonicsOf(b0Silent)}
	for i := range f.l {
		f.logm[i], f.loud[i] = floor, floor
	}
}

// random is a sample of white noise, with a power of 1.
func (s *synth) random() float64 {
	s.seed = s.seed*1664525 + 1013904223
	return (float64(s.seed)/(1<<31) - 1) * math.Sqrt(3)
}

// play is the 20 ms of f, scaled by gain.
func (s *synth) play(f *frame, gain float64) (out [160]int16) {
	var mid frame
	if f.w0 == pitchOf(b0Silent) {
		mid = s.last // silence comes only in the second half
	} else {
		between(&mid, &s.last, f)
	}
	if !s.last.anyVoiced() { // it had no pitch to go from
		s.pitch = [2]float64{f.w0, f.w0}
	}
	w := [3]float64{s.pitch[1], s.pitch[0], f.w0}
	var snd [2 * half]float64
	s.toPoint(&mid, snd[:half], w, 0)
	s.toPoint(f, snd[half:], w, half)
	s.pitch = [2]float64{f.w0, s.pitch[0]}
	s.last = *f
	for i, v := range snd {
		out[i] = int16(max(min(math.RoundToEven(v*gain), math.MaxInt16), math.MinInt16))
	}
	return out
}

func (f *frame) anyVoiced() bool {
	for _, v := range f.voiced[:f.l] {
		if v {
			return true
		}
	}
	return false
}

// between puts in m the frame midway from a to b, by their logarithms. Its
// voicing is still a's.
func between(m, a, b *frame) {
	m.w0 = math.Sqrt(a.w0 * b.w0)
	m.l = harmonicsAt(m.w0)
	ra, rb := float64(a.l)/float64(m.l), float64(b.l)/float64(m.l)
	for i := range m.l {
		xa, xb := float64(i+1)*ra, float64(i+1)*rb
		m.logm[i] = (stretched(a.logm[:a.l], xa) + stretched(b.logm[:b.l], xb)) / 2
		m.loud[i] = (stretched(a.loud[:a.l], xa) + stretched(b.loud[:b.l], xb)) / 2
		m.voiced[i] = a.voiced[min(max(int(math.Round(xa)), 1), a.l)-1]
	}
}

// stretched is v, whose first value is harmonic 1's, at harmonic x.
func stretched(v []float64, x float64) float64 {
	o := int(x)
	fr := x - float64(o)
	a, b := min(max(o-1, 0), len(v)-1), min(o, len(v)-1)
	return v[a]*(1-fr) + v[b]*fr
}

// toPoint plays the half that goes from the last point to f, samples at and on
// of the frame. w is the pitch of the frame before the last, the last and this.
func (s *synth) toPoint(f *frame, out []float64, w [3]float64, at int) {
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
func (s *synth) voice(p *point, f *frame) {
	p.l = 0
	for i, v := range f.voiced[:f.l] {
		if v {
			p.l = i + 1
		}
	}
	if p.l == 0 {
		return
	}
	var ph [maxHarm]float64
	phases(ph[:f.l], f.logm[:f.l])
	for i := range p.l {
		if !f.voiced[i] {
			continue
		}
		hz := 8000 * f.w0 * float64(i+1)
		k := hz / 3000
		sn, cs := math.Sincos(ph[i] + 153/hz - .3*k*k*k)
		a := math.Exp2(f.loud[i] + chipLevel + tone(hz))
		p.cos[i], p.sin[i] = a*cs, -a*sn
	}
}

// tone is the chip's frequency response, in log2: it takes away the lowest
// sounds and raises the highest.
func tone(hz float64) float64 {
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
// logm: D-Star does not send them. A voice tract is close to minimum phase, so
// its phase follows from the slope of its log spectrum (a discrete Hilbert
// transform). The method is that of US patent 5,701,390, expired in 2015; what
// is past the ends of the spectrum is the chip's.
func phases(ph, logm []float64) {
	n := len(logm)
	var a [maxHarm + regenReach + 1]float64 // from 0 Hz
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
func (s *synth) hiss(p *point, f *frame) {
	var re, im [fftSize]float64
	copy(re[:], s.white[:fftSize])
	copy(s.white[:], s.white[half:])
	for i := len(s.white) - half; i < len(s.white); i++ {
		s.white[i] = s.random()
	}
	var gain [maxHarm]float64
	some := false
	for i := range f.l {
		if !f.voiced[i] {
			some = true
			// White noise of power 1 has a power of 2 w0 in the band of a harmonic.
			gain[i] = math.Exp2(f.loud[i]+chipLevel+noiseLevel+tone(8000*f.w0*float64(i+1))) / (2 * math.Sqrt(f.w0))
		}
	}
	if !some {
		return
	}
	fft(re[:], im[:])
	for k := range fftSize/2 + 1 {
		g := 0.0
		if i := int(math.Round(float64(k)/fftSize/f.w0)) - 1; i >= 0 && i < f.l {
			g = gain[i]
		}
		g /= fftSize
		re[k], im[k] = re[k]*g, -im[k]*g // conjugated, for the way back
		if k > 0 && k < fftSize/2 {
			re[fftSize-k], im[fftSize-k] = re[k], -im[k]
		}
	}
	fft(re[:], im[:])
	copy(p.noise[:], re[fftSize/2-half:])
}

// twiddle[k] is exp(-2 pi i k / fftLen).
var twiddle = func() (t [fftLen / 2][2]float64) {
	for k := range t {
		s, c := math.Sincos(-2 * math.Pi * float64(k) / fftLen)
		t[k] = [2]float64{c, s}
	}
	return
}()

// fft is the Fourier transform of re and im, in place: fftSize or fftLen of them.
func fft(re, im []float64) {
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
				t := twiddle[k*(fftLen/n)]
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
	var m, cs [maxHarm]float64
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
