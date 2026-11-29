package dmr

import "math"

// Gain adjustment of AMBE+2 voice frames without decoding the audio.
//
// The decoder (mbelib ambe3600x2450.c, ISC) computes a frame's log2 amplitude
//
//	gamma(n) = AmbeDg[b2(n)] + 0.5 * gamma(n-1)
//
// from the 5-bit gain index b2, and the output level depends on gamma only.
// Rewriting b2 therefore changes the loudness of a frame and leaves every
// other parameter alone. The adjuster tracks the gamma the original stream
// produces and the gamma the receiving decoder will produce from the rewritten
// stream, and picks each new b2 so the second follows the first minus the
// requested attenuation (closed loop, so the recursion does not drift).

// ambeDg is the gain delta table (mbelib AmbeDg), indexed by b2.
var ambeDg = [32]float64{
	-2.0, -0.67, 0.297941, 0.663728, 1.036829, 1.438136, 1.890077, 2.227970,
	2.478289, 2.667544, 2.793619, 2.893261, 3.020630, 3.138586, 3.237579, 3.322570,
	3.432367, 3.571863, 3.696650, 3.814917, 3.920932, 4.022503, 4.123569, 4.228291,
	4.370569, 4.543700, 4.707695, 4.848879, 5.056757, 5.326468, 5.777581, 6.874496,
}

// db6 is 20*log10(2): one unit of gamma in decibels.
const db6 = 6.0206

// Bit positions in the 49-bit frame (mbelib ambe_d[] order).
var (
	ambeB0Bits = [7]int{0, 1, 2, 3, 37, 38, 39} // pitch, MSB first
	ambeB2Bits = [5]int{8, 9, 10, 11, 36}       // gain index, MSB first
)

func ambeIndex(f AMBE, pos []int) int {
	v := 0
	for _, p := range pos {
		v <<= 1
		if getBit(f[:], p) {
			v |= 1
		}
	}
	return v
}

// GainAdjuster lowers the level of the AMBE+2 frames of one call. It keeps
// state across frames, so use one per call and feed it every frame in order.
// The zero value (and NewGainAdjuster(0)) passes frames through unchanged.
type GainAdjuster struct {
	atten       float64 // attenuation in gamma units, >= 0
	gOrig, gMod float64
}

// NewGainAdjuster returns an adjuster that lowers the level by -db decibels.
// db is 0 (no change) or negative; a positive db is treated as 0.
func NewGainAdjuster(db int) *GainAdjuster {
	if db >= 0 {
		return &GainAdjuster{}
	}
	return &GainAdjuster{atten: -float64(db) / db6}
}

// Adjust returns f with its gain index rewritten. Erasure (pitch 120 to 123)
// and tone (126, 127) frames are returned unchanged and do not move the
// tracked state; silence frames (124, 125) carry a normal gain field and are
// adjusted. Only the five gain bits can differ from f.
func (g *GainAdjuster) Adjust(f AMBE) AMBE {
	if g == nil || g.atten == 0 {
		return f
	}
	if b0 := ambeIndex(f, ambeB0Bits[:]); (b0 >= 120 && b0 <= 123) || b0 >= 126 {
		return f
	}
	b2 := ambeIndex(f, ambeB2Bits[:])
	g.gOrig = ambeDg[b2] + 0.5*g.gOrig
	target := g.gOrig - g.atten
	best, bestErr := 0, math.Inf(1)
	for i, dg := range ambeDg {
		if e := math.Abs(dg + 0.5*g.gMod - target); e < bestErr {
			best, bestErr = i, e
		}
	}
	g.gMod = ambeDg[best] + 0.5*g.gMod
	for k, p := range ambeB2Bits {
		setBit(f[:], p, best&(1<<(4-k)) != 0)
	}
	return f
}
