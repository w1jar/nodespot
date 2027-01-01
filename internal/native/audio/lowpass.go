package audio

import "math"

// LowPass keeps the sounds below a limit, on 48 kHz audio: for a radio module
// whose own low-pass is off (docs/OPUS.md). It is flat to lowPassEdge below the
// limit and about 60 dB down from the limit on, so the limit is the highest
// sound that gets through. Nothing above 8 kHz is left then, so the long filter
// runs at 16 kHz, between two short ones that change the rate: a quarter of the
// work at 48 kHz, which a Raspberry Pi feels. All are linear-phase FIRs (Kaiser
// window, as the converters'); they delay the audio by 5 ms. It is not safe for
// concurrent use.
type LowPass struct {
	h    [lowPassHalf + 1]float64 // the first half and the middle tap; the rest mirrors it
	in   [rateTaps - 1]float64    // the last audio at 48 kHz
	mid  [2 * lowPassHalf]float64 // and at 16 kHz, before the long filter
	back [ratePhase - 1]float64   // and after it
}

const (
	lowPassHalf = 64 // taps on each side of the middle one, at 16 kHz
	lowPassEdge = 540.0

	lowPassDown = 3 // 48 kHz to 16
	lowRate     = WideRate / lowPassDown
	lowSamples  = WideSamples / lowPassDown

	rateHalf  = 28 // of the filter that changes the rate, at 48 kHz
	rateTaps  = 2*rateHalf + 1
	ratePhase = rateTaps / lowPassDown // taps for each sample of the way back
)

// rateCoef passes 0-6 kHz and stops from 10 kHz on. What lies between folds to
// 6-8 kHz, which the long filter takes off.
var rateCoef = func() (h [rateTaps]float64) {
	kaiserLowPass(h[:], 8000.0/WideRate)
	return h
}()

// kaiserLowPass fills h, of an odd length, with a low-pass of gain 1 whose
// slope has its middle at fc cycles per sample.
func kaiserLowPass(h []float64, fc float64) {
	half := len(h) / 2
	var sum float64
	for i := range h {
		x := float64(i - half)
		sinc := 2 * fc
		if x != 0 {
			sinc = math.Sin(2*math.Pi*fc*x) / (math.Pi * x)
		}
		r := x / float64(half)
		h[i] = sinc * bessel0(resBeta*math.Sqrt(1-r*r)) / bessel0(resBeta)
		sum += h[i]
	}
	for i := range h {
		h[i] /= sum
	}
}

// NewLowPass returns a filter that passes nothing from limitHz on, which is at
// most 6000.
func NewLowPass(limitHz float64) *LowPass {
	var h [2*lowPassHalf + 1]float64
	kaiserLowPass(h[:], (limitHz-lowPassEdge/2)/lowRate)
	l := &LowPass{}
	copy(l.h[:], h[:])
	return l
}

// Process filters w in place.
func (l *LowPass) Process(w *Wide) {
	out := l.run(w)
	for i, v := range out {
		w[i] = clip16(v)
	}
}

// run is w filtered, which may be over full scale: a clipped sound is louder
// without its harmonics.
func (l *LowPass) run(w *Wide) (out [WideSamples]float64) {
	var in [rateTaps - 1 + WideSamples]float64
	copy(in[:], l.in[:])
	for i, s := range w {
		in[len(l.in)+i] = float64(s)
	}
	copy(l.in[:], in[WideSamples:])
	var mid [2*lowPassHalf + lowSamples]float64
	copy(mid[:], l.mid[:])
	for i := range lowSamples {
		x := in[i*lowPassDown : i*lowPassDown+rateTaps]
		v := rateCoef[rateHalf] * x[rateHalf]
		for j := 0; j < rateHalf; j++ {
			v += rateCoef[j] * (x[j] + x[rateTaps-1-j])
		}
		mid[len(l.mid)+i] = v
	}
	copy(l.mid[:], mid[lowSamples:])
	var back [ratePhase - 1 + lowSamples]float64
	copy(back[:], l.back[:])
	for i := range lowSamples {
		x := mid[i : i+2*lowPassHalf+1]
		// Four sums at once: the multiplications need not wait for each other.
		var a, b, c, d float64
		for j := 0; j < lowPassHalf; j += 4 {
			h := l.h[j : j+4 : j+4]
			lo := x[j : j+4 : j+4]
			hi := x[2*lowPassHalf-j-3 : 2*lowPassHalf-j+1]
			a += h[0] * (lo[0] + hi[3])
			b += h[1] * (lo[1] + hi[2])
			c += h[2] * (lo[2] + hi[1])
			d += h[3] * (lo[3] + hi[0])
		}
		back[len(l.back)+i] = lowPassDown * (a + b + c + d + l.h[lowPassHalf]*x[lowPassHalf])
	}
	copy(l.back[:], back[lowSamples:])
	// Two of every three samples the way back would be zero; they are left out.
	for i := range lowSamples {
		x := back[i : i+ratePhase]
		var a, b, c float64
		for j, v := range x {
			h := rateCoef[rateTaps-lowPassDown*(j+1) : rateTaps-lowPassDown*j]
			a += h[0] * v
			b += h[1] * v
			c += h[2] * v
		}
		o := out[i*lowPassDown : i*lowPassDown+lowPassDown]
		o[0], o[1], o[2] = a, b, c
	}
	return out
}

// Reset forgets the audio before the next frame: a new stream starts.
func (l *LowPass) Reset() {
	clear(l.in[:])
	clear(l.mid[:])
	clear(l.back[:])
}

// AirLimit is a LowPass for the very last step before a transmitter: nothing
// after it may clip, as that would make sounds above the limit again. Where the
// filtered audio is over full scale it turns it down instead, on a gain without
// steps, for which it looks 5 ms ahead. It delays the audio by 10 ms in all. It
// is not safe for concurrent use.
type AirLimit struct {
	lp   *LowPass
	pend [airBlock]float64 // the block that goes out next
	max  float64           // the gain pend allows
	gain float64           // the gain where pend begins
}

const (
	airBlock   = WideRate / 200 // 5 ms
	airCeiling = 32000
)

// NewAirLimit returns a filter that passes nothing from limitHz on.
func NewAirLimit(limitHz float64) *AirLimit {
	return &AirLimit{lp: NewLowPass(limitHz), max: 1, gain: 1}
}

// Process filters w in place.
func (a *AirLimit) Process(w *Wide) {
	in := a.lp.run(w)
	for at := 0; at < len(w); at += airBlock {
		next := in[at : at+airBlock]
		peak := 0.0
		for _, v := range next {
			peak = math.Max(peak, math.Abs(v))
		}
		most := 1.0
		if peak > airCeiling {
			most = airCeiling / peak
		}
		// The gain runs straight from one end of the block to the other, and
		// at both ends it is no more than the block allows.
		end := math.Min(a.max, most)
		step := (end - a.gain) / airBlock
		for i, v := range a.pend {
			w[at+i] = clip16(v * (a.gain + step*float64(i)))
		}
		copy(a.pend[:], next)
		a.max, a.gain = most, end
	}
}
