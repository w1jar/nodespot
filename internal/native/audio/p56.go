package audio

import "math"

// ITU-T P.56 active speech level, method B, for 8 kHz audio. It is the
// standard measure for speech codec levels: the energy of the speech over the
// time the speech is active, not over the pauses. Samples are taken against
// full scale (the overload point), so a full-scale sine reads -3.01 dBov.
//
// The method: the rectified signal goes through two cascaded one-pole
// filters (time constant 0.03 s) into an envelope. For 15 thresholds, 6.02
// dB apart (2^-15 to 2^-1 of full scale), a sample is active when the
// envelope is at or above the threshold, or within the 0.2 s hangover after
// it was. The active level at each threshold is the total energy over the
// active samples; the speech level is where that level sits 15.9 dB above the
// threshold, found by interpolation between the two thresholds around it.
const (
	p56TimeConstSec = 0.03
	p56HangSec      = 0.2
	p56MarginDb     = 15.9
	p56Thresholds   = 15
)

// P56 accumulates the active speech level of a signal. The zero value is not
// ready: use NewP56. It is not safe for concurrent use.
type P56 struct {
	p, q float64
	sq   float64 // energy of all samples
	n    int     // all samples
	act  [p56Thresholds]int
	hang [p56Thresholds]int
}

// NewP56 returns an empty measurement.
func NewP56() *P56 { m := &P56{}; m.Reset(); return m }

// Reset starts a new signal.
func (m *P56) Reset() {
	*m = P56{}
	for j := range m.hang {
		m.hang[j] = p56HangSamples // no activity before the first speech
	}
}

const p56HangSamples = int(p56HangSec * SampleRate)

var (
	p56Gain   = math.Exp(-1 / (p56TimeConstSec * SampleRate))
	p56Thresh = func() (c [p56Thresholds]float64) {
		for j := range c {
			c[j] = math.Pow(2, float64(j-15))
		}
		return
	}()
)

// Add counts one frame.
func (m *P56) Add(f *Frame) {
	for _, s := range f {
		x := float64(s) / 32768
		m.sq += x * x
		m.n++
		m.p = p56Gain*m.p + (1-p56Gain)*math.Abs(x)
		m.q = p56Gain*m.q + (1-p56Gain)*m.p
		for j, c := range p56Thresh {
			if m.q >= c {
				m.act[j]++
				m.hang[j] = 0
			} else if m.hang[j] < p56HangSamples {
				m.act[j]++
				m.hang[j]++
			}
		}
	}
}

// Level returns the active speech level in dBov and the activity factor (the
// share of the signal that was active, 0 to 1). ok is false when there was
// no speech to measure; the level is then FloorDb.
func (m *P56) Level() (levelDb, activity float64, ok bool) {
	if m.n == 0 || m.sq == 0 || m.act[0] == 0 {
		return FloorDb, 0, false
	}
	var adb, delta [p56Thresholds]float64
	last := 0
	for j := 0; j < p56Thresholds; j++ {
		if m.act[j] == 0 {
			break
		}
		adb[j] = 10 * math.Log10(m.sq/float64(m.act[j]))
		delta[j] = adb[j] - 20*math.Log10(p56Thresh[j])
		last = j
	}
	act := func(j int) float64 { return float64(m.act[j]) / float64(m.n) }
	j := 0
	for j <= last && delta[j] > p56MarginDb {
		j++
	}
	switch {
	case j == 0:
		return adb[0], act(0), true
	case j > last:
		// The margin is never reached: take the highest threshold with
		// activity.
		return adb[last], act(last), true
	}
	t := (p56MarginDb - delta[j-1]) / (delta[j] - delta[j-1])
	lvl := adb[j-1] + t*(adb[j]-adb[j-1])
	af := act(j-1) + t*(act(j)-act(j-1))
	return math.Max(lvl, FloorDb), af, true
}

// P56Of measures frames in one go.
func P56Of(frames []Frame) (levelDb, activity float64, ok bool) {
	m := NewP56()
	for i := range frames {
		m.Add(&frames[i])
	}
	return m.Level()
}
