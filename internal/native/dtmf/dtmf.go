// Package dtmf decodes DTMF keypad tones from the node's audio: 8000 Hz,
// 160-sample (20 ms) frames. It is a Goertzel filter on the eight row and
// column tones, run once per frame, so it costs about 1,500 multiply-adds per
// frame.
//
// A frame holds a digit when
//   - the strongest row tone and the strongest column tone are each loud
//     enough (minAmp) and each at least rowColDom above the rest of their
//     group,
//   - the twist (column level against row level) is within maxTwistDb either
//     way,
//   - the pair holds at least minPairFrac of the frame's energy (voice and
//     noise spread their energy; a keypad does not), and
//   - the second harmonics of both tones are weak (maxHarmFrac of the tone),
//     which voice, with its harmonic series, fails.
//
// A digit is reported once per key press: after it has been present in
// MinFrames frames in a row (40 ms). The same digit is not reported again
// until the tones have been gone for GapFrames frames (40 ms); a different
// digit is a new press at once, with no gap needed.
package dtmf

import (
	"math"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Thresholds. The frame is 20 ms, so the frame counts are also 20 ms steps.
const (
	// MinFrames is the number of frames in a row a digit must be present
	// before it is reported (40 ms).
	MinFrames = 2
	// GapFrames is the number of frames without a digit that re-arms the
	// detector after a key press (40 ms).
	GapFrames = 2

	minAmp        = 150.0 // each tone's amplitude, of 32768 (about -47 dBFS)
	rowColDom     = 4.0   // the winner's power over the next of its group (6 dB)
	maxTwistDb    = 12.0  // either way: radio emphasis and filtering can cut the high tone 6-10 dB
	minPairFrac   = 0.6   // the two tones' share of the frame's energy
	maxHarmFrac   = 0.1   // second harmonic power over the tone's (-10 dB)
	silenceEnergy = 1e-9
)

var (
	rows = [4]float64{697, 770, 852, 941}
	cols = [4]float64{1209, 1336, 1477, 1633}
	keys = [4][4]byte{
		{'1', '2', '3', 'A'},
		{'4', '5', '6', 'B'},
		{'7', '8', '9', 'C'},
		{'*', '0', '#', 'D'},
	}
)

// goertzel is one filter: the coefficient 2cos(2*pi*f/fs).
type goertzel float64

func newGoertzel(f float64) goertzel {
	return goertzel(2 * math.Cos(2*math.Pi*f/audio.SampleRate))
}

// power is |X(f)|^2 over the frame.
func (c goertzel) power(x *[audio.FrameSamples]float64) float64 {
	var s1, s2 float64
	for _, v := range x {
		s0 := v + float64(c)*s1 - s2
		s2, s1 = s1, s0
	}
	return s1*s1 + s2*s2 - float64(c)*s1*s2
}

// Detector decodes digits from successive frames. The zero value is not
// ready: use New. It is not safe for concurrent use.
type Detector struct {
	row, col   [4]goertzel
	row2, col2 [4]goertzel // second harmonics

	cand  byte // the digit seen in the last frame (0: none)
	last  byte // the last digit reported, kept across a short gap (0: none)
	count int  // frames in a row it has been seen
	gap   int  // frames in a row with no digit since the last one
	armed bool // a press may be reported
}

// New returns a detector.
func New() *Detector {
	d := &Detector{}
	for i := range rows {
		d.row[i] = newGoertzel(rows[i])
		d.col[i] = newGoertzel(cols[i])
		d.row2[i] = newGoertzel(2 * rows[i])
		d.col2[i] = newGoertzel(2 * cols[i])
	}
	d.Reset()
	return d
}

// Reset forgets what it has seen, as at the start of a transmission.
func (d *Detector) Reset() {
	d.cand, d.last, d.count, d.gap, d.armed = 0, 0, 0, GapFrames, true
}

// Feed analyzes one frame. It returns the digit ('0'-'9', '*', '#', 'A'-'D')
// when a key press has just lasted long enough, and 0 otherwise.
func (d *Detector) Feed(f *audio.Frame) byte {
	g := d.frame(f)
	if g == 0 {
		d.cand, d.count = 0, 0
		d.gap++
		if d.gap >= GapFrames {
			d.armed, d.last = true, 0
		}
		return 0
	}
	d.gap = 0
	if g != d.cand {
		d.cand, d.count = g, 0
	}
	d.count++
	// A press is reported once it has lasted MinFrames: after a silent gap,
	// or at once when it is a different key from the last one reported (a fast
	// hand, or a radio that smears the gap). A one-frame blip of another tone
	// inside a held key never reaches MinFrames, so the held key is not
	// reported twice.
	if d.count == MinFrames && (d.armed || g != d.last) {
		d.armed, d.last = false, g
		return g
	}
	return 0
}

// frame is the digit in one frame, 0 when there is none.
func (d *Detector) frame(f *audio.Frame) byte {
	var x [audio.FrameSamples]float64
	var energy float64
	for i, v := range f {
		x[i] = float64(v)
		energy += x[i] * x[i]
	}
	if energy < silenceEnergy {
		return 0
	}
	var rp, cp [4]float64
	for i := range rp {
		rp[i] = d.row[i].power(&x)
		cp[i] = d.col[i].power(&x)
	}
	ri, ci := best(&rp), best(&cp)
	// A tone of amplitude A has power (A*N/2)^2 here and energy A^2*N/2.
	n := float64(audio.FrameSamples)
	minP := math.Pow(minAmp*n/2, 2)
	r, c := rp[ri], cp[ci]
	if r < minP || c < minP {
		return 0
	}
	for i := range rp {
		if i != ri && r < rowColDom*rp[i] || i != ci && c < rowColDom*cp[i] {
			return 0
		}
	}
	if db := 10 * math.Log10(c/r); db > maxTwistDb || db < -maxTwistDb {
		return 0
	}
	if 2*(r+c)/(n*energy) < minPairFrac {
		return 0
	}
	if d.row2[ri].power(&x) > maxHarmFrac*r || d.col2[ci].power(&x) > maxHarmFrac*c {
		return 0
	}
	return keys[ri][ci]
}

func best(p *[4]float64) int {
	b := 0
	for i := 1; i < len(p); i++ {
		if p[i] > p[b] {
			b = i
		}
	}
	return b
}
