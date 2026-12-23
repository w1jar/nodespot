package audio

import "math"

const (
	essTaps  = 65     // of the band split, a linear phase: 4 ms of delay
	essHz    = 1800.0 // the split: only what is above is ever turned down
	essBlock = 40     // 5 ms: the gain is decided once a block

	essBelow  = 0.4  // power (-4 dB): what a hissy sound may have above the split, next to the speech
	essMaxCut = 0.25 // -12 dB: the most it is turned down
	// essSpeech is the speech level (power, about -26 dBFS) a call starts
	// with: what the listen AGC gives after the pre-emphasis.
	essSpeech = 0.0025
	essQuiet  = 1e-5 // power (-50 dBFS): quieter blocks do not count as speech
)

// DeEsser turns down hissy sounds ("s", "sh") in audio that gets the
// pre-emphasis afterwards, which lifts them the most: the band above essHz is
// held to essBelow of the speech level, but only where it outweighs the
// rest, so vowels keep their treble. It decides on the audio as it will be
// after the pre-emphasis. It is not safe for concurrent use.
type DeEsser struct {
	line [essTaps]float64 // the last samples, a ring
	at   int
	// hi and lo are the two bands with the pre-emphasis, for the decision.
	hi, lo *Emphasis
	// eHi and eLo are their powers, smoothed, and speech that of the sounds
	// in which the low band is the stronger.
	eHi, eLo, speech float64
	gain             float64
}

// NewDeEsser returns a DeEsser for a new call.
func NewDeEsser() *DeEsser {
	d := &DeEsser{hi: NewPreemphasisNode(), lo: NewPreemphasisNode()}
	d.Reset()
	return d
}

// Reset starts a new call.
func (d *DeEsser) Reset() {
	d.line, d.at = [essTaps]float64{}, 0
	d.hi.Reset()
	d.lo.Reset()
	d.eHi, d.eLo, d.speech, d.gain = 0, 0, essSpeech, 1
}

// essHigh is the high-pass of the split (a Hamming window), 1 at 4 kHz. The
// low band is the rest, so the two add up to the audio.
var essHigh = func() (h [essTaps]float64) {
	const mid = essTaps / 2
	sum := 0.0
	for i := range h {
		k := float64(i - mid)
		v := 1 - 2.0*essHz/SampleRate
		if i != mid {
			v = -math.Sin(2*math.Pi*essHz/SampleRate*k) / (math.Pi * k)
		}
		h[i] = v * (0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/(essTaps-1)))
		sum += h[i] * math.Cos(math.Pi*k)
	}
	for i := range h {
		h[i] /= sum
	}
	return h
}()

// Process filters f in place.
func (d *DeEsser) Process(f *Frame) {
	for b := 0; b < len(f); b += essBlock {
		d.block(f[b : b+essBlock])
	}
}

func (d *DeEsser) block(f []int16) {
	var hi, lo [essBlock]float64
	var pHi, pLo float64
	for i, s := range f {
		d.line[d.at] = float64(s) / 32768
		d.at = (d.at + 1) % essTaps // the oldest sample now
		k := d.at
		for _, c := range essHigh { // symmetric: either order
			hi[i] += c * d.line[k]
			if k++; k == essTaps {
				k = 0
			}
		}
		lo[i] = d.line[(d.at+essTaps/2)%essTaps] - hi[i]
		h, l := d.hi.step(hi[i]), d.lo.step(lo[i])
		pHi += h * h / essBlock
		pLo += l * l / essBlock
	}
	if pLo > pHi && pLo+pHi > essQuiet {
		d.speech += .02 * (pLo + pHi - d.speech)
	}
	follow := func(e *float64, p, up, down float64) {
		if p < *e {
			up = down
		}
		*e += up * (p - *e)
	}
	follow(&d.eHi, pHi, .6, .15)
	follow(&d.eLo, pLo, .6, .3)
	want := 1.0
	if most := max(essBelow*d.speech, 2*d.eLo); d.eHi > most {
		want = max(math.Sqrt(most/d.eHi), essMaxCut)
	}
	step := (want - d.gain) / essBlock
	for i := range f {
		d.gain += step
		f[i] = toInt16(softClip(lo[i] + d.gain*hi[i]))
	}
}
