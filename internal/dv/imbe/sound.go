// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

import (
	"math"

	"github.com/w1jar/nodespot/internal/dv/mbe"
)

// The sound of a frame. The reference gives the harmonics phases that have
// nothing to do with the voice, which makes it buzz; package mbe gives them
// those that go with the amplitudes.

// play is the 20 ms of the frame just decoded.
func (d *Decoder) play() (out [160]int16) {
	p := &d.param
	f := mbe.Frame{Pitch: float64(p.fundFreq) / (1 << 32), L: int(p.numHarms)}
	for i := range f.L {
		f.LogM[i] = min(max(float64(d.saPrev1[i+1])/(1<<22), mbe.Silence), 15) // a damaged frame can say anything
	}
	if !breath(&f) {
		for i := range f.L {
			f.Voiced[i] = p.vUvDsn[i] != 0
		}
	}
	for i, v := range d.syn.Play(&f) {
		out[i] = int16(math.RoundToEven(soft(v)))
	}
	return out
}

// breath tells whether f is a breath or another noise that the encoder took for
// a very low voice. The open-source encoder does so (ours is a port of it), now
// and then for a single frame, which would sound like a knock. A voice has most
// of its power under 1 kHz.
func breath(f *mbe.Frame) bool {
	const (
		pitch = 80. / 8000
		most  = 2. // times the power above 1 kHz
	)
	if f.Pitch >= pitch {
		return false
	}
	var low, high float64
	for i, a := range f.LogM[:f.L] {
		if f.Pitch*float64(i+1) < 1./8 {
			low += math.Exp2(2 * a)
		} else {
			high += math.Exp2(2 * a)
		}
	}
	return low < most*high
}

// tone is the Synth's: the chip's, and 1.5 dB more from 1.5 kHz up. With it
// speech has the balance it had before it was coded.
func tone(hz float64) float64 {
	return mbe.ChipTone(hz) + .25*min(max((hz-500)/1000, 0), 1)
}

// soft keeps a sample in range. The peaks of loud speech can be over it, for
// they are sharper than the reference's: they are rounded off, not cut off.
func soft(v float64) float64 {
	const (
		knee = 24000.
		room = math.MaxInt16 - knee
	)
	if a := math.Abs(v); a > knee {
		return math.Copysign(knee+room*math.Tanh((a-knee)/room), v)
	}
	return v
}
