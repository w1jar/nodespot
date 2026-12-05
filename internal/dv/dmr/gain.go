package dmr

import (
	"math"
	"slices"
)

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

// GainAdjuster changes the level of the AMBE+2 frames of one call, lower or
// higher. It keeps state across frames, so use one per call and feed it every
// frame in order. The zero value (and NewGainAdjuster(0), NewGainShift(0))
// passes frames through unchanged. It tracks the decoder's gamma from the
// first frame on even with no shift, so the shift can change mid-call
// (SetShift) and the rewritten stream follows smoothly: the closed loop pulls
// the modified gamma to the new target through the decoder's own recursion.
// Raising is limited by the top of the AmbeDg table: a loud frame cannot be
// made louder than index 31 allows.
type GainAdjuster struct {
	shift       float64 // level change in gamma units: negative is quieter
	gOrig, gMod float64
	prev        int  // last index sent
	havePrev    bool // prev is valid
}

// gainHysteresis is how much worse (in gamma units) the previous index may be
// than the best one and still be kept, or gainHysteresisStep times the gap
// between the two indices when that is larger. The AmbeDg table is coarse at
// the low end, so under a deep cut quiet frames sit between two indices and the closed
// loop would alternate between them, which is heard as waviness. Keeping the
// previous index bounds the error by this tolerance, and the loop still
// corrects it, so the level does not drift.
const (
	gainHysteresis     = 0.1
	gainHysteresisStep = 0.3
)

// NewGainAdjuster returns an adjuster that lowers the level by -db decibels.
// db is 0 (no change) or negative; a positive db is treated as 0.
func NewGainAdjuster(db int) *GainAdjuster {
	if db >= 0 {
		return &GainAdjuster{}
	}
	return &GainAdjuster{shift: float64(db) / db6}
}

// NewGainShift returns an adjuster that changes the level by db decibels:
// negative lowers, positive raises, 0 and NaN leave frames unchanged.
func NewGainShift(db float64) *GainAdjuster {
	g := &GainAdjuster{}
	g.SetShift(db)
	return g
}

// SetShift changes the level change to db decibels (either sign) for the
// frames that follow.
func (g *GainAdjuster) SetShift(db float64) {
	if g == nil {
		return
	}
	if math.IsNaN(db) || math.IsInf(db, 0) {
		db = 0
	}
	g.shift = db / db6
}

// Adjust returns f with its gain index rewritten. Erasure (pitch 120 to 123)
// and tone (126, 127) frames are returned unchanged and do not move the
// tracked state; silence frames (124, 125) carry a normal gain field and are
// adjusted. Only the five gain bits can differ from f.
func (g *GainAdjuster) Adjust(f AMBE) AMBE {
	return g.adjust(f, gainHysteresis, gainHysteresisStep)
}

func (g *GainAdjuster) adjust(f AMBE, tol, step float64) AMBE {
	if g == nil {
		return f
	}
	if b0 := ambeIndex(f, ambeB0Bits[:]); (b0 >= 120 && b0 <= 123) || b0 >= 126 {
		return f
	}
	b2 := ambeIndex(f, ambeB2Bits[:])
	inSync := g.gMod == g.gOrig // the receiver's gamma follows the original's
	g.gOrig = ambeDg[b2] + 0.5*g.gOrig
	if g.shift == 0 && inSync {
		g.gMod = g.gOrig // the frame goes out as it is
		return f
	}
	target := g.gOrig + g.shift
	best, bestErr := 0, math.Inf(1)
	for i, dg := range ambeDg {
		if e := math.Abs(dg + 0.5*g.gMod - target); e < bestErr {
			best, bestErr = i, e
		}
	}
	if g.havePrev && best != g.prev &&
		math.Abs(ambeDg[g.prev]+0.5*g.gMod-target) <= bestErr+math.Max(tol, step*math.Abs(ambeDg[g.prev]-ambeDg[best])) {
		best = g.prev
	}
	g.prev, g.havePrev = best, true
	g.gMod = ambeDg[best] + 0.5*g.gMod
	for k, p := range ambeB2Bits {
		setBit(f[:], p, best&(1<<(4-k)) != 0)
	}
	return f
}

// GainMeterMaxFrames caps the voice frames a GainMeter stores (15 minutes of
// 20 ms frames). Frames after the cap still count in FramesDb and Frames but
// not in the active reading.
const GainMeterMaxFrames = 15 * 60 * 50

// ActiveWindowDb is how far below a call's loudest voice frame a frame may be
// and still count as active speech in GainMeter.
const ActiveWindowDb = 20.0

// SpeechFloorDb is the fixed level, on the gain scale, above which a voice
// frame counts as speech for MedianDb and MedianFrames. Unlike ActiveWindowDb
// it does not depend on the call's loudest frame, so a louder frame arriving
// later never changes which frames count. The scale runs from about -24 dB
// (index 0 held) to about 82 dB (index 31 held); a clean radio's speech reads
// near 40 dB (about -38 dBov through the usual gap) and key-up noise, breath
// and an open mic read well below 20 dB (about -56 dBov), so 20 dB keeps every
// speech level a call can usefully be judged at and drops the pauses.
const SpeechFloorDb = 20.0

// GainMeter reads the loudness of a call from the gain index of its AMBE+2
// frames, without decoding. It runs the decoder's recursion
// gamma(n) = AmbeDg[b2(n)] + 0.5*gamma(n-1) and reports levels as 6.0206*gamma
// dB. The scale is the decoder's own log2 amplitude, not calibrated to dBov:
// compare it with a measured level through a constant offset (the gap), not
// as an absolute number. Erasure (pitch 120 to 123) and tone (126, 127)
// frames are skipped and do not move gamma, as in the decoder. Use one meter
// per call; it is not safe for concurrent use.
type GainMeter struct {
	// SkipVoice is how many of the first voice frames Result leaves out of
	// the active reading, while the gamma recursion (which starts at 0) is
	// still settling. Set it before the first Add; the zero value skips none.
	SkipVoice int

	gamma  float64
	frames int
	sumDb  float64   // sum of the level of every counted frame
	voice  []float32 // level (dB) of each voice frame (not silence), capped
	// last is the level of the frame just added when it was a voice frame
	// (lastVoice), for LastSpeech.
	last      float64
	lastVoice bool
}

// GainReading is the result of a GainMeter.
//
// Levels are averaged in dB (the mean of the per-frame dB values), which is
// how the gain index behaves (each step is a ratio) and is steady against a
// few loud frames. FramesPowDb is the power-domain mean of the active frames,
// 10*log10(mean(10^(L/10))), which matches P.56 (a power measure) and sits
// above ActiveDb when the active frames vary.
type GainReading struct {
	// Frames is how many frames were counted (not erasure or tone), silence
	// frames included.
	Frames int
	// ActiveFrames is how many voice frames were within ActiveWindowDb of the
	// loudest one (0 when there was no voice frame).
	ActiveFrames int
	// FramesDb is the mean level over all counted frames, silence included.
	FramesDb float64
	// ActiveDb is the mean level over the active frames: an approximation of
	// speech only.
	ActiveDb float64
	// FramesPowDb is the power-domain mean over the active frames.
	FramesPowDb float64
	// MedianFrames is how many voice frames (after SkipVoice) were above
	// SpeechFloorDb.
	MedianFrames int
	// MedianDb is the median level of those frames (0 when there are none):
	// a robust reading that a few loud moments do not move, and that does not
	// depend on the call's loudest frame.
	MedianDb float64
}

// Add counts one frame of the call, in order.
func (m *GainMeter) Add(f AMBE) {
	m.lastVoice = false
	b0 := ambeIndex(f, ambeB0Bits[:])
	if (b0 >= 120 && b0 <= 123) || b0 >= 126 {
		return
	}
	m.gamma = ambeDg[ambeIndex(f, ambeB2Bits[:])] + 0.5*m.gamma
	l := db6 * m.gamma
	m.frames++
	m.sumDb += l
	if b0 >= 124 { // silence frame: counted in FramesDb, never active
		return
	}
	m.last, m.lastVoice = l, true
	if len(m.voice) < GainMeterMaxFrames {
		m.voice = append(m.voice, float32(l))
	}
}

// LastSpeech reports whether the frame just added was a speech frame: a voice
// frame (not silence, erasure or tone) above SpeechFloorDb. It is the test
// for the first word of a call, from the gain index alone, with no decoding.
func (m *GainMeter) LastSpeech() bool { return m.lastVoice && m.last > SpeechFloorDb }

// LastLevel is the level (dB, gain scale) of the frame just added and whether
// it was a voice frame (not silence, erasure or tone). It is the per-frame
// reading a limiter compares with the call's running level; unlike Result it
// is O(1).
func (m *GainMeter) LastLevel() (db float64, voice bool) { return m.last, m.lastVoice }

// VoiceFrames is how many voice frames (not silence) count toward the active
// reading so far, SkipVoice excluded. It is cheap, unlike Result.
func (m *GainMeter) VoiceFrames() int {
	return max(len(m.voice)-m.SkipVoice, 0)
}

// Result is the reading so far. It does not change the meter, so it may be
// asked again after more frames.
func (m *GainMeter) Result() GainReading {
	r := GainReading{Frames: m.frames}
	if m.frames > 0 {
		r.FramesDb = m.sumDb / float64(m.frames)
	}
	voice := m.voice[min(max(m.SkipVoice, 0), len(m.voice)):]
	if len(voice) == 0 {
		return r
	}
	hi := float64(voice[0])
	for _, l := range voice {
		hi = math.Max(hi, float64(l))
	}
	var sum, pow float64
	for _, l := range voice {
		if v := float64(l); v >= hi-ActiveWindowDb {
			r.ActiveFrames++
			sum += v
			pow += math.Pow(10, v/10)
		}
	}
	var sp []float64
	for _, l := range voice {
		if v := float64(l); v > SpeechFloorDb {
			sp = append(sp, v)
		}
	}
	if r.MedianFrames = len(sp); r.MedianFrames > 0 {
		slices.Sort(sp)
		r.MedianDb = sp[len(sp)/2]
		if len(sp)%2 == 0 {
			r.MedianDb = (sp[len(sp)/2-1] + sp[len(sp)/2]) / 2
		}
	}
	n := float64(r.ActiveFrames)
	r.ActiveDb = sum / n
	r.FramesPowDb = 10 * math.Log10(pow/n)
	return r
}
