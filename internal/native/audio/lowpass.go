package audio

import "math"

// LowPass keeps the sounds below a limit, on 48 kHz audio: for a radio module
// whose own low-pass is off (docs/OPUS.md). It is a linear-phase FIR (Kaiser
// window, as the converters'), flat to lowPassEdge below the limit and about
// 60 dB down from the limit on, so the limit is the highest sound that gets
// through. It delays the audio by 4 ms. It is not safe for concurrent use.
type LowPass struct {
	h    [lowPassHalf + 1]float64 // the first half and the middle tap; the rest mirrors it
	hist [2 * lowPassHalf]float64
}

const (
	lowPassHalf = 192 // taps on each side of the middle one
	lowPassEdge = 540.0
)

// NewLowPass returns a filter that passes nothing from limitHz on.
func NewLowPass(limitHz float64) *LowPass {
	l := &LowPass{}
	fc := (limitHz - lowPassEdge/2) / WideRate // the middle of the slope, cycles per sample
	var sum float64
	for i := range l.h {
		x := float64(i - lowPassHalf)
		sinc := 2 * fc
		if x != 0 {
			sinc = math.Sin(2*math.Pi*fc*x) / (math.Pi * x)
		}
		r := x / lowPassHalf
		l.h[i] = sinc * bessel0(resBeta*math.Sqrt(1-r*r)) / bessel0(resBeta)
		sum += 2 * l.h[i]
	}
	sum -= l.h[lowPassHalf] // there is one middle tap
	for i := range l.h {
		l.h[i] /= sum
	}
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
	var buf [2*lowPassHalf + len(w)]float64
	copy(buf[:], l.hist[:])
	for i, s := range w {
		buf[len(l.hist)+i] = float64(s)
	}
	copy(l.hist[:], buf[len(w):])
	for i := range w {
		x := buf[i : i+2*lowPassHalf+1]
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
		out[i] = a + b + c + d + l.h[lowPassHalf]*x[lowPassHalf]
	}
	return out
}

// Reset forgets the audio before the next frame: a new stream starts.
func (l *LowPass) Reset() { clear(l.hist[:]) }

// AirLimit is a LowPass for the very last step before a transmitter: nothing
// after it may clip, as that would make sounds above the limit again. Where the
// filtered audio is over full scale it turns it down instead, on a gain without
// steps, for which it looks 5 ms ahead. It delays the audio by 9 ms in all. It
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
