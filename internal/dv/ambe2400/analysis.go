// SPDX-License-Identifier: GPL-3.0-or-later

package ambe2400

import (
	"math"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/mbe"
)

// The encoder's analysis: pitch, voicing and amplitudes of a frame.
//
// It was made to choose what an AMBE-3000F chip chooses (2026-12-28), from the
// frames the chip gave for four minutes of speech and test signals. The chip's
// amplitudes are the power around each harmonic, voiced or not, and its window
// is the one below: with the chip's own pitch, voicing and last frame the encoder
// picks the same entry as the chip 7 to 9 times in 10, in each codebook. How the chip finds
// the pitch and the voicing does not show; what is here is not its way, but
// agrees with it: on speech it was not fitted to, 7 % of the frames differ in
// being voiced at all, and the pitch of 1 % of the voiced ones is an octave off.

const (
	fftLen = mbe.FFTLen
	bins   = fftLen/2 + 1

	// The windows' middles, in samples from the frame's start: the frame's own,
	// and halfway to the next frame's, for the pitch alone.
	middle = -97
	halfOn = middle + 80
	wide   = 321             // samples of the window for the pitch and the voicing
	narrow = 265             // and for the amplitudes
	before = wide/2 - middle // samples kept from the frames before

	// speechLevel is the log2 level of the codebooks' 0 on the amplitudes.
	speechLevel = .326

	// The pitch tracker (track). Pitches are in half steps of b0, and go on down
	// to 61 Hz: a voice that falls lower than a frame can say has to be followed
	// there too.
	lowest   = 127
	tracked  = 2*lowest + 1
	pitchLow = 60                // Hz: the lowest frequency it looks at
	pitchTop = 128               // and the bin over the highest, 2 kHz
	turnCost = 2 * .02176808 / 2 // of half a step of b0 in half a frame
	leapCost = 1                 // the most a change costs
	fade     = .9
	// octaveCost is how much worse a period twice as long is taken to fit: a
	// steady sound repeats after two periods as well as after one.
	octaveCost = .05

	bandCount = 4 // of voicing, 1 kHz each
	features  = 46
)

// analysis finds the parameters of one frame after the other.
type analysis struct {
	*tables
	dcIn, dcOut float64
	pcm         [before + 160]float64
	re, im      [fftLen]float64

	best [tracked]float64 // of the ways to each pitch so far
	came [tracked]uint8   // the pitch each came from, half a frame before

	loudest float64                  // log10 power, follows the speech
	last    [3*bandCount + 1]float64 // the last frame's features
}

// tables is what the analysis needs worked out, once, when a call is first coded.
type tables struct {
	wide, narrow []float64 // windows

	// lobe is the spectrum of the wide window from its middle on, lobeStep
	// points a bin.
	lobe [lobeBins*lobeStep + 1]float64

	// likeness is what the pitch tracker compares spectra with: for each pitch
	// and bin the cosine that peaks at the pitch's harmonics. fair makes up for
	// the window, which makes long periods look less alike: fair[0] for the
	// spectrum, fair[1] for the flattened one.
	likeness [tracked][pitchTop]float32
	fair     [2][tracked]float64
	// lowPass is the weight of the bins in those two.
	lowPass [2][pitchTop]float64
	// auto is how alike the window's periods are, for each b0 (voices).
	auto [lowest + 1]float64
}

const (
	lobeStep = 16
	lobeBins = 16
)

var makeTables = sync.OnceValue(func() *tables {
	t := &tables{wide: window(wide), narrow: window(narrow)}
	for i := range t.lobe {
		w := 2 * math.Pi * float64(i) / (fftLen * lobeStep)
		for k, v := range t.wide {
			t.lobe[i] += v * math.Cos(w*float64(k-wide/2))
		}
	}
	const n = 1024
	var power [2][n/2 + 1]float64 // of the window's spectrum, and flattened
	for k := range power[0] {
		a := 0.0
		for i, v := range t.wide {
			a += v * math.Cos(2*math.Pi*float64(k*(i-wide/2))/n)
		}
		power[0][k], power[1][k] = a*a, math.Sqrt(math.Abs(a))
	}
	for at := range tracked {
		period := 1 / pitchAt(float64(at)/2)
		for k := range pitchTop {
			t.likeness[at][k] = float32(math.Cos(2 * math.Pi * float64(k) * period / fftLen))
		}
		var auto, whole [2]float64
		for k := 1; k < n/2; k++ {
			c := math.Cos(2 * math.Pi * float64(k) * period / n)
			for i := range power {
				auto[i] += 2 * c * power[i][k]
				whole[i] += 2 * power[i][k]
			}
		}
		for i := range power {
			auto[i] += power[i][0]
			whole[i] += power[i][0]
			t.fair[i][at] = max(auto[i]/whole[i], .15)
		}
		if b0 := at / 2; at%2 == 0 {
			t.auto[b0] = auto[0] / whole[0]
		}
	}
	for i, top := range []float64{900, 1100} {
		for k := range pitchTop {
			if f := float64(k) * 8000 / fftLen; f > pitchLow {
				t.lowPass[i][k] = 1 / (1 + math.Pow(f/top, 8))
			}
		}
	}
	return t
})

// window is a Hamming window of n samples, with a power of 1.
func window(n int) []float64 {
	w, p := make([]float64, n), 0.0
	for i := range w {
		w[i] = .54 - .46*math.Cos(2*math.Pi*float64(i)/float64(n-1))
		p += w[i] * w[i]
	}
	for i := range w {
		w[i] /= math.Sqrt(p)
	}
	return w
}

// spectrum puts the spectrum of the window w around the sample mid (from the
// frame's start) in re and im, with the phases of its middle, and its power in
// p: one side, so that p adds up to the signal's.
func (a *analysis) spectrum(w []float64, mid int, p *[bins]float64) {
	clear(a.re[:])
	clear(a.im[:])
	at := before + mid - len(w)/2
	for i, v := range w {
		a.re[(i-len(w)/2)&(fftLen-1)] = v * a.pcm[at+i]
	}
	mbe.FFT(a.re[:], a.im[:])
	for k := range p {
		p[k] = (a.re[k]*a.re[k] + a.im[k]*a.im[k]) * 2 / fftLen
	}
}

// add takes the next frame of sound, without its DC.
func (a *analysis) add(pcm *[160]int16) {
	copy(a.pcm[:], a.pcm[160:])
	for i, v := range pcm {
		x := float64(v)
		a.dcOut = x - a.dcIn + .99*a.dcOut
		a.dcIn = x
		a.pcm[before+i] = a.dcOut
	}
}

// alike puts in s how well each pitch fits the power spectrum p: 1 where every
// period is the same.
func (a *analysis) alike(p *[bins]float64, s *[tracked]float64) {
	var y [2][pitchTop]float32
	var sum [2]float64
	for k := range pitchTop {
		for i, v := range [2]float64{p[k], math.Sqrt(math.Sqrt(p[k]))} {
			v *= a.lowPass[i][k]
			y[i][k] = float32(v)
			sum[i] += v
		}
	}
	for t := range s {
		var c [2]float32
		for k, v := range &a.likeness[t] {
			c[0] += v * y[0][k]
			c[1] += v * y[1][k]
		}
		s[t] = (float64(c[0])/(sum[0]+1e-6)/a.fair[0][t]+float64(c[1])/(sum[1]+1e-6)/a.fair[1][t])/2 - octaveCost*.02176808/2*float64(t)
	}
}

// track goes half a frame on, to where the pitches fit as s says: for each
// pitch it finds the best way there.
func (a *analysis) track(s *[tracked]float64) {
	top := 0
	for t, v := range a.best {
		if v > a.best[top] {
			top = t
		}
	}
	const reach = 46 // leapCost / turnCost
	var next [tracked]float64
	high := math.Inf(-1)
	for t := range next {
		v, from := a.best[top]-leapCost, top
		for q := max(t-reach, 0); q <= min(t+reach, tracked-1); q++ {
			if x := a.best[q] - turnCost*math.Abs(float64(t-q)); x > v {
				v, from = x, q
			}
		}
		next[t], a.came[t] = v*fade+s[t], uint8(from)
		high = max(high, next[t])
	}
	for t := range next {
		a.best[t] = next[t] - high
	}
}

// pitch is the b0 of the frame, up to lowest, and leaves the frame's spectrum in
// p, re and im. The tracker goes on by a frame, and what it finds half a frame
// later helps to choose.
func (a *analysis) pitch(p *[bins]float64) int {
	var s [tracked]float64
	a.spectrum(a.wide, middle, p)
	a.alike(p, &s)
	a.track(&s)
	mid := [2][bins]float64{[bins]float64(a.re[:bins]), [bins]float64(a.im[:bins])}
	var q [bins]float64
	a.spectrum(a.wide, halfOn, &q)
	copy(a.re[:], mid[0][:])
	copy(a.im[:], mid[1][:])
	a.alike(&q, &s)
	a.track(&s)
	top := 0
	for t, v := range a.best {
		if v > a.best[top] {
			top = t
		}
	}
	return int(math.RoundToEven(float64(a.came[top]) / 2))
}

// misfit is the power in each voicing band of what is left of the spectrum
// (spectrum's re and im, with power p) without the harmonics of w0.
func (a *analysis) misfit(p *[bins]float64, w0 float64, n int) (left [bandCount]float64) {
	rest := *p
	for h := 1; h <= n; h++ {
		mid := float64(h) * w0 * fftLen
		from, to := int(math.Ceil(mid-w0*fftLen/2)), min(int(math.Ceil(mid+w0*fftLen/2)), bins)
		var re, im, g2 float64
		for k := from; k < to; k++ {
			g := a.lobeAt(float64(k) - mid)
			re, im, g2 = re+g*a.re[k], im+g*a.im[k], g2+g*g
		}
		if g2 == 0 {
			continue
		}
		re, im = re/g2, im/g2
		for k := from; k < to; k++ {
			g := a.lobeAt(float64(k) - mid)
			x, y := a.re[k]-g*re, a.im[k]-g*im
			rest[k] = (x*x + y*y) * 2 / fftLen
		}
	}
	for b := range left {
		from, to := bandBins(b)
		for _, v := range rest[from:to] {
			left[b] += v
		}
	}
	return left
}

// lobeAt is the window's spectrum x bins from its middle.
func (a *analysis) lobeAt(x float64) float64 {
	return a.lobe[int(math.Abs(x)*lobeStep+.5)]
}

// bandBins are the bins of voicing band b, without the ones under 60 Hz and
// over 3850 Hz.
func bandBins(b int) (from, to int) {
	const khz = fftLen / 8
	return max(b*khz, 3), min((b+1)*khz, 246)
}

// voices is the voicing pattern (b1) of the frame with the spectrum p at the
// pitch b0: each band is voiced if the weighted sum of what is known about the
// frame and the last one says so.
func (a *analysis) voices(p *[bins]float64, b0 int) (b1 int) {
	w0 := pitchAt(float64(b0))
	left := a.misfit(p, w0, mbe.Harmonics(w0))
	period := 1 / w0
	var fit, corr, share, exact [bandCount]float64
	all := 1.0
	for b := range fit {
		from, to := bandBins(b)
		power, c := 1e-3, 0.0
		for k := from; k < to; k++ {
			power += p[k]
			c += p[k] * math.Cos(2*math.Pi*float64(k)*period/fftLen)
		}
		exact[b] = left[b]/power + .01
		fit[b], corr[b] = math.Log(exact[b]), c/power/a.auto[b0]
		share[b] = math.Log10(power)
		all += power
	}
	loud := math.Log10(all)
	if loud > a.loudest {
		a.loudest += (loud - a.loudest) / 2
	} else {
		a.loudest -= .004
	}
	level := max(loud-a.loudest, -4)

	var x [features]float64
	n := 0
	put := func(v ...float64) { n += copy(x[n:], v) }
	pitch := math.Log2(w0 * 8000 / 150)
	for b := range share {
		share[b] = max(share[b]-loud, -5)
	}
	put(fit[:]...)
	put(corr[:]...)
	put(pitch)
	put(share[:]...)
	put(level, pitch*pitch)
	for _, v := range fit {
		put(v * pitch)
	}
	for _, v := range corr {
		put(v * pitch)
	}
	put(a.last[:]...)
	put(level * level)
	for _, v := range corr {
		put(v * v)
	}
	put(exact[:]...)
	put(1)
	copy(a.last[:], fit[:])
	copy(a.last[bandCount:], corr[:])
	copy(a.last[2*bandCount:], share[:])
	a.last[3*bandCount] = level

	if loud < 1 {
		return 0 // next to nothing
	}
	for b := range voiceWeights {
		s := 0.0
		for i, w := range voiceWeights[b] {
			s += w * x[i]
		}
		b1 <<= 1
		if s > 0 {
			b1 |= 1 // the patterns are the four bands, two of voicing each
		}
	}
	return b1
}

// amplitudes puts in out the log2 amplitudes of the frame at the pitch w0: the
// root of the power from halfway before each harmonic to halfway after it.
func (a *analysis) amplitudes(out []float64, w0 float64) {
	var p [bins]float64
	a.spectrum(a.narrow, middle, &p)
	var sum [bins + 1]float64 // of the bins before
	for k, v := range p {
		sum[k+1] = sum[k] + v
	}
	upTo := func(h float64) float64 {
		x := h*w0*fftLen + .5
		k := int(x)
		return sum[k] + (x-float64(k))*(sum[k+1]-sum[k])
	}
	from := upTo(.5)
	for i := range out {
		to := upTo(float64(i) + 1.5)
		out[i] = math.Log2(to-from+.02)/2 - speechLevel
		from = to
	}
}

// voiceWeights are the weights of voices, for each band.
var voiceWeights = [bandCount][features]float64{
	{
		-.533, -.276, -.464, -.384, // fit
		.316, -.36, -.613, -.418, // corr
		-.169,                   // pitch
		2.17, -.157, .142, -.45, // share
		-.16,                       // level
		-1.96,                      // pitch squared
		.0228, -.296, -.522, -.479, // pitch x fit
		1.03, -.896, .107, -.443, // pitch x corr
		-.663, .147, -.0804, .0431, // last fit
		.134, 1.14, .06, -.113, // last corr
		.285, .0876, .0592, -.146, // last share
		.19,                    // last level
		-.184,                  // level squared
		3.38, 2.04, 3.25, 4.38, // corr squared
		.495, .00376, -.691, .467, // e^fit
		-2.07, // 1
	},
	{
		.0518, -.616, -.272, .102, // fit
		.553, .251, -.443, -.247, // corr
		.254,                      // pitch
		2.52, .0647, .0208, -.635, // share
		.873,                    // level
		-1.17,                   // pitch squared
		.502, -.48, -.295, -.33, // pitch x fit
		-.0253, -.46, .318, -.238, // pitch x corr
		.0157, -.461, .000321, -.156, // last fit
		.191, .797, .139, -.19, // last corr
		-.176, .306, .254, .0217, // last share
		-.0763,                 // last level
		-.017,                  // level squared
		2.27, 4.63, 1.28, 3.78, // corr squared
		1.58, -.385, -.579, .0103, // e^fit
		-1.88, // 1
	},
	{
		.192, .196, -.332, -.241, // fit
		1.38, -.0081, .765, .0677, // corr
		.0282,                   // pitch
		1.73, .498, .559, -.741, // share
		1.05,                      // level
		-1.12,                     // pitch squared
		.298, .0957, -.302, .0115, // pitch x fit
		-.403, -.369, 1.07, .279, // pitch x corr
		.0688, -.0157, -.518, .191, // last fit
		.833, .255, .395, .232, // last corr
		1.14, -.0143, .432, -.0537, // last share
		-.0207,                 // last level
		-.00382,                // level squared
		1.07, .884, 3.91, 4.24, // corr squared
		.0543, -.706, .148, .664, // e^fit
		-1.44, // 1
	},
	{
		.413, .479, .195, -.21, // fit
		1.32, .00352, .668, .426, // corr
		.442,                     // pitch
		1.42, .0959, .441, .0889, // share
		1.24,                    // level
		-1.52,                   // pitch squared
		.404, .178, .216, .0223, // pitch x fit
		-.416, .19, .473, .838, // pitch x corr
		.162, .286, -.349, -.642, // last fit
		1.23, .282, .306, -.228, // last corr
		1.47, .0964, .0359, .042, // last share
		.175,                   // last level
		.0387,                  // level squared
		.821, .305, 1.73, 5.47, // corr squared
		-.886, -1.32, .481, -.0205, // e^fit
		.957, // 1
	},
}
