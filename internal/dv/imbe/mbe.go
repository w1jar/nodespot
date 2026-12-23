// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

// The speech model under the IMBE frame, for another codec of the same
// family (internal/dv/ambe2400): the analysis without the P25 quantiser and
// the synthesis without its dequantiser. None of this is in the reference;
// Encode and Decode do not use it.

// MaxHarmonics is the most harmonics a Model can have.
const MaxHarmonics = numHarmsMax

// Model is the speech model of one 20 ms frame.
type Model struct {
	W0     int32               // fundamental in cycles per sample, Q32
	L      int                 // harmonics, 9..MaxHarmonics
	Voiced [MaxHarmonics]bool  // of the first L
	Amp    [MaxHarmonics]int16 // spectral amplitudes of the first L, >= 0
}

// mbeState is what Analyze and Estimate keep: the voicing state the frame
// started with, so that a frame can be estimated more than once, and the
// harmonic count vUvDet has to use (0: its own).
type mbeState struct {
	thMax    int32
	vUvDsn   [numBandsMax]int16
	numHarms int16
}

// Analyze takes the next frame of PCM and returns its fundamental in cycles
// per sample, Q32. An Encoder is used either with Analyze and Estimate or
// with Encode, not with both.
func (e *Encoder) Analyze(pcm *[160]int16) int32 {
	e.analyze(pcm)
	e.mbe.thMax, e.mbe.vUvDsn = e.thMax, e.vUvDsn
	return e.param.fundFreq
}

// Estimate finds the voicing and the amplitudes of the analyzed frame at the
// fundamental m.W0 with m.L harmonics (the ones the caller's codec can
// send). It reports whether any harmonic is voiced.
func (e *Encoder) Estimate(m *Model) (voiced bool) {
	p := &e.param
	e.thMax, e.vUvDsn = e.mbe.thMax, e.mbe.vUvDsn
	p.fundFreq, e.mbe.numHarms = m.W0, int16(m.L)
	e.vUvDet(p, e.fftBuf[:])
	for i := range m.L {
		m.Voiced[i] = p.vUvDsn[i] == 1
		m.Amp[i] = p.sa[i]
	}
	return p.lUv != p.numHarms
}

// EstimateUnvoiced is Estimate for a frame Estimate found unvoiced, on
// another grid (m.W0, m.L): the frame stays unvoiced whatever is found there.
func (e *Encoder) EstimateUnvoiced(m *Model) {
	keep := e.vUvDsn
	e.Estimate(m)
	e.vUvDsn = keep
	m.Voiced = [MaxHarmonics]bool{}
}

// Synthesize plays one frame of m, continuing from the frame before it.
func (d *Decoder) Synthesize(m *Model) [160]int16 {
	p := &d.param
	p.fundFreq, p.numHarms = m.W0, int16(m.L)
	p.lUv = 0
	vZap(p.vUvDsn[:])
	for i := range m.L {
		p.sa[i] = m.Amp[i]
		if m.Voiced[i] {
			p.vUvDsn[i] = 1
		} else {
			p.lUv++
		}
	}
	p.divOneByNumHarmSh = normS(p.numHarms)
	p.divOneByNumHarm = divS(0x4000, p.numHarms<<uint(p.divOneByNumHarmSh))

	var snd, uv [frameLen]int16
	saEnh(p)
	d.vSynt(p, &snd)
	d.uvSynt(p, &uv)
	for j := range snd {
		snd[j] = add(snd[j], uv[j])
	}
	return snd
}

// GolayEncode is the Golay(23,12) code word of the 12 bits u, data first.
func GolayEncode(u uint32) uint32 { return golay23Encode(u) }

// GolayDecode corrects up to three errors in a Golay(23,12) code word and
// returns its 12 data bits and the number of errors corrected.
func GolayDecode(cw uint32) (uint32, int) { return golay23Decode(cw) }
