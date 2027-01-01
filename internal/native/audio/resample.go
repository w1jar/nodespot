package audio

import "math"

// Wide audio (Opus links, the radio sound chip) runs at 48000 Hz and the rest
// of the node at 8000 Hz, a factor of six. Both directions use one linear-phase low-pass FIR (Kaiser window,
// about 70 dB stopband, passband flat to 3.4 kHz) applied as a polyphase
// structure.
const (
	resFactor   = WideRate / SampleRate // 6
	resPhaseLen = 33                    // taps per polyphase branch
	resTaps     = resFactor*resPhaseLen - 5
	resCutoff   = 3900.0
	resBeta     = 7.0
)

// resCoef holds the prototype filter, DC gain 1, zero padded to a whole
// number of polyphase branches.
var resCoef = designFilter()

func designFilter() []float64 {
	n := resFactor * resPhaseLen
	h := make([]float64, n)
	m := float64(resTaps-1) / 2
	fc := resCutoff / WideRate // cycles per sample
	var sum float64
	for i := 0; i < resTaps; i++ {
		x := float64(i) - m
		sinc := 2 * fc
		if x != 0 {
			sinc = math.Sin(2*math.Pi*fc*x) / (math.Pi * x)
		}
		r := x / m
		w := bessel0(resBeta*math.Sqrt(1-r*r)) / bessel0(resBeta)
		h[i] = sinc * w
		sum += h[i]
	}
	for i := range h {
		h[i] /= sum
	}
	return h
}

// bessel0 is the zeroth-order modified Bessel function of the first kind.
func bessel0(x float64) float64 {
	sum, term := 1.0, 1.0
	for k := 1; k < 50; k++ {
		term *= (x / (2 * float64(k))) * (x / (2 * float64(k)))
		sum += term
		if term < 1e-12*sum {
			break
		}
	}
	return sum
}

// The same filter in the shapes the converters use: its first half and middle
// tap, which the rest mirrors, and the taps of each output sample of Up, the
// one for the oldest input first.
var (
	resHalf   = resCoef[:resTaps/2+1]
	resPhases = func() (h [resFactor][resPhaseLen]float64) {
		for p := range h {
			for j := range h[p] {
				h[p][resPhaseLen-1-j] = resCoef[resFactor*j+p]
			}
		}
		return h
	}()
)

// mirrored is one output sample of a filter of 2n+1 taps with the same taps
// both ways: h is the first n+1 of them, n a multiple of 4, and x the 2n+1
// samples they are for.
func mirrored(h, x []float64) float64 {
	n := len(h) - 1
	x = x[:2*n+1]
	// Four sums at once: the multiplications need not wait for each other.
	var a, b, c, d float64
	for j := 0; j+4 <= n; j += 4 {
		k := h[j : j+4 : j+4]
		lo := x[j : j+4 : j+4]
		hi := x[2*n-j-3 : 2*n-j+1 : 2*n-j+1]
		a += k[0] * (lo[0] + hi[3])
		b += k[1] * (lo[1] + hi[2])
		c += k[2] * (lo[2] + hi[1])
		d += k[3] * (lo[3] + hi[0])
	}
	return a + b + c + d + h[n]*x[n]
}

func clip16(v float64) int16 {
	v = math.Round(v)
	if v > math.MaxInt16 {
		return math.MaxInt16
	}
	if v < math.MinInt16 {
		return math.MinInt16
	}
	return int16(v)
}

// Down converts 48 kHz samples to 8 kHz. It keeps filter state between
// calls, so input may arrive in any chunk size.
type Down struct {
	hist []float64 // last len(resCoef)-1 input samples
	next int       // index into the next input chunk of the next output
}

// NewDown returns a 48 kHz to 8 kHz converter.
func NewDown() *Down { return &Down{hist: make([]float64, len(resCoef)-1)} }

// Process appends the 8 kHz output for in to out and returns it.
func (d *Down) Process(in []int16, out []int16) []int16 {
	t := len(resCoef)
	buf := make([]float64, 0, len(d.hist)+len(in))
	buf = append(buf, d.hist...)
	for _, s := range in {
		buf = append(buf, float64(s))
	}
	j := d.next
	for ; j < len(in); j += resFactor {
		// Output sample for input index j: sum h[k] * x[j-k].
		base := t - 1 + j
		out = append(out, clip16(mirrored(resHalf, buf[base-resTaps+1:base+1])))
	}
	d.next = j - len(in)
	copy(d.hist, buf[len(buf)-len(d.hist):])
	return out
}

// Up converts 8 kHz samples to 48 kHz.
type Up struct {
	hist [resPhaseLen - 1]float64 // previous input samples, newest last
}

// NewUp returns an 8 kHz to 48 kHz converter.
func NewUp() *Up { return &Up{} }

// Process appends resFactor output samples per input sample to out.
func (u *Up) Process(in []int16, out []int16) []int16 {
	if u.hist == ([resPhaseLen - 1]float64{}) && silent(in) {
		// Silence after silence, which is most of what the node adds to a call.
		return append(out, make([]int16, len(in)*resFactor)...)
	}
	hl := len(u.hist)
	buf := make([]float64, 0, hl+len(in))
	buf = append(buf, u.hist[:]...)
	for _, s := range in {
		buf = append(buf, float64(s))
	}
	for i := range in {
		x := (*[resPhaseLen]float64)(buf[hl+i-resPhaseLen+1:])
		for p := range resPhases {
			h := &resPhases[p]
			a, b, c, d := h[resPhaseLen-1]*x[resPhaseLen-1], 0.0, 0.0, 0.0
			for j := 0; j+4 <= resPhaseLen; j += 4 {
				a += h[j] * x[j]
				b += h[j+1] * x[j+1]
				c += h[j+2] * x[j+2]
				d += h[j+3] * x[j+3]
			}
			out = append(out, clip16((a+b+c+d)*resFactor))
		}
	}
	copy(u.hist[:], buf[len(buf)-hl:])
	return out
}

func silent(in []int16) bool {
	for _, s := range in {
		if s != 0 {
			return false
		}
	}
	return true
}

// Frame converts one 20 ms frame.
func (d *Down) Frame(w *Wide) Frame {
	var f Frame
	d.Process(w[:], f[:0])
	return f
}

// Reset forgets the audio before the next chunk: a new stream starts.
func (d *Down) Reset() { clear(d.hist); d.next = 0 }

// Frame converts one 20 ms frame.
func (u *Up) Frame(f *Frame) Wide {
	var w Wide
	u.Process(f[:], w[:0])
	return w
}

// Reset forgets the audio before the next chunk: a new stream starts.
func (u *Up) Reset() { clear(u.hist[:]) }
