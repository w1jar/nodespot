// SPDX-License-Identifier: GPL-3.0-or-later

// Package ambe2400 is a software vocoder for D-Star: AMBE 3600x2400, 48 bits
// of voice and 24 of error correction every 20 ms, as an AMBE-3000 chip codes
// at the D-Star rate.
//
// The decoder was fitted to a chip (an AMBE-3000F, 2026-12-28): made-up frames
// were played on it, and what follows, unless it says otherwise, is what its
// sound shows. The encoder was written for nodespot, on the analysis of the P25
// codec (internal/dv/imbe), and has not been checked against a chip.
//
// A frame is nine codebook indexes, b0 to b8:
//
//	b0 pitch (7 bits), with the number of harmonics; 124 to 127 are special
//	b1 voicing of eight bands (4)
//	b2 gain (6)
//	b3, b4 the means of four blocks of harmonics, by halves (9, 7)
//	b5 to b8 the shape inside each block (4, 4, 4, 4; the lowest bit of b8
//	is not sent and is 0)
//
// The shape is what is left of the log2 amplitudes after 0.8 of the last
// frame's, so both ends keep the last frame (history).
//
// The codebooks for the gain and the shape are mbelib's (tables.go), and the
// dequantiser started as the one of the DM-32 firmware
// (github.com/donttellmeimcute/dm32-nxdn-p25, src/dstar/ambe2400.c,
// GPL-3.0-or-later, Copyright (c) 2026 lyra XE1POC), which follows mbelib. The
// chip is not like mbelib in the pitch, the number of harmonics, the 0.8 (0.65
// there), the gain (there it adds half the last one's), the level of unvoiced
// sounds and the edges of the voicing bands.
//
// Pitches 120 to 123 are speech: radios send them for most unvoiced sounds.
// mbelib plays them as silence.
package ambe2400

import (
	"math"

	"github.com/w1jar/nodespot/internal/dv/imbe"
)

const (
	// FrameBytes is a frame with its FEC, the voice part of a D-Star frame.
	FrameBytes = 9

	q11 = 2048.0 // the scale of the codebooks

	// levelOffset is the log2 level of the codebooks' 0 on the amplitudes the
	// encoder's analysis finds (imbe.Model).
	levelOffset = 1.88
	// hissOffset is how much more unvoiced harmonics are sent at.
	hissOffset = .37

	// headroom is HeadroomDb in log2.
	headroom = 2

	predictor = 0.8  // of the last frame's shape
	floor     = -8.0 // the lowest log2 amplitude the encoder asks for

	pitches  = 124
	sent     = 120 // the encoder keeps to the pitches below: other software plays 120 to 123 as silence
	b0Silent = 124 // a frame with no pitch: all unvoiced, and silent as D-Star's own is sent
	b0Bad    = 125 // and above: b0 of a frame its sender marked bad
	b0Noise  = 80  // the pitch the encoder sends an unvoiced frame with
	maxHarm  = imbe.MaxHarmonics
	maxCoef  = 6 // coefficients sent of a block
	maxBlock = 17
)

// HeadroomDb is how far under its real level the Decoder plays a call: some
// senders are so loud that the peaks of their speech are 10 dB over full scale.
const HeadroomDb = 20 * headroom * math.Ln2 / math.Ln10

// indexes are b0 to b8.
type indexes [9]int

// history is what a frame is coded against: the last frame.
type history struct {
	l    int // harmonics, 0: none
	logm [maxHarm]float64
}

// pitchOf is the pitch of b0 (up to b0Silent), in cycles per sample.
func pitchOf(b0 int) float64 {
	if b0 == b0Silent {
		return 1. / 32
	}
	return math.Exp2(-4.25843638 - .02176808*float64(b0))
}

// harmonicsAt is the number of harmonics at the pitch w0, harmonicsOf at b0.
func harmonicsAt(w0 float64) int { return min(max(int(.4627/w0), 9), maxHarm) }

func harmonicsOf(b0 int) int { return harmonicsAt(pitchOf(b0)) }

// cosines[n][k][i] is cos(pi k (i+1/2) / n).
var cosines = func() (t [maxBlock + 1][8][maxBlock]float64) {
	for n := 1; n <= maxBlock; n++ {
		for k := range t[n] {
			for i := range n {
				t[n][k][i] = math.Cos(math.Pi * float64(k) * (float64(i) + .5) / float64(n))
			}
		}
	}
	return
}()

// dct is the first len(out) coefficients of in.
func dct(out, in []float64) {
	n := len(in)
	for k := range out {
		s := 0.0
		for i, v := range in {
			s += v * cosines[n][k][i]
		}
		out[k] = s / float64(n)
	}
}

// idct is point at of the n points with the coefficients c.
func idct(c []float64, at, n int) float64 {
	s := c[0]
	for k := 1; k < len(c); k++ {
		s += 2 * c[k] * cosines[n][k][at]
	}
	return s
}

// voicedAt tells whether harmonic i (from 0) is voiced with the pattern b1 at
// the pitch w0. A harmonic in the upper half of a band is also voiced when the
// next band is.
func voicedAt(b1, i int, w0 float64) bool {
	x := 16 * w0 * float64(i+1)
	return voicing[b1][min(int(x), 7)]|voicing[b1][min(int(x+.5), 7)] == 1
}

// predict puts in out the shape the last frame gives this one: its log
// amplitudes at out's harmonics, with no mean.
func (h *history) predict(out []float64) {
	clear(out)
	if h.l == 0 {
		return
	}
	n, mean := float64(len(out)), 0.0
	for i := range out {
		out[i] = predictor * stretched(h.logm[:h.l], float64((i+1)*h.l)/n)
		mean += out[i]
	}
	mean /= n
	for i := range out {
		out[i] -= mean
	}
}

// dequant is the log2 amplitudes of a frame (b0 <= b0Silent), in h.logm: h is
// the frame's history for the next one.
func (h *history) dequant(b *indexes) []float64 {
	n := harmonicsOf(b[0])
	var buf [maxHarm]float64
	shape := buf[:n]
	h.predict(shape)
	var g [8]float64
	for i, v := range prba24[b[3]] {
		g[i+1] = float64(v) / q11
	}
	for i, v := range prba58[b[4]] {
		g[i+4] = float64(v) / q11
	}
	at, sum := 0, 0.0
	for bl, cnt := range blocks[n] {
		cnt := int(cnt)
		lo, hi := idct(g[:], 2*bl, 8), idct(g[:], 2*bl+1, 8)
		c := [maxCoef]float64{(lo + hi) / 2, (lo - hi) / (2 * math.Sqrt2)}
		for k, v := range higher[bl][b[5+bl]] {
			c[k+2] = float64(v) / q11
		}
		for i := range cnt {
			shape[at] += idct(c[:min(cnt, maxCoef)], i, cnt)
			sum += shape[at]
			at++
		}
	}
	off := 2*float64(gainStep[b[2]])/q11 - math.Log2(float64(n))/2 - sum/float64(n)
	h.l = n
	for i, v := range shape {
		h.logm[i] = v + off
	}
	return h.logm[:n]
}

// Encoder codes speech. It keeps state from frame to frame: one Encoder per
// call. It is not safe for concurrent use.
type Encoder struct {
	enc   *imbe.Encoder
	h     history
	m     imbe.Model
	quiet int // frames of digital silence in a row, up to 2
}

// NewEncoder returns an Encoder for a new call.
func NewEncoder() *Encoder { return &Encoder{enc: imbe.NewEncoder()} }

// Encode codes 20 ms of 8 kHz PCM. Digital silence is sent as D-Star's
// silent frame.
func (e *Encoder) Encode(pcm *[160]int16) [FrameBytes]byte {
	w0 := e.enc.Analyze(pcm) // silence too: it keeps the last frames
	if *pcm != [160]int16{} {
		e.quiet = 0
	} else if e.quiet++; e.quiet >= 2 { // the first one still has the end of the speech
		e.quiet = 2
		e.h = history{}
		return Silence
	}
	b := e.quantize(w0)
	return pack(&b)
}

// quantize picks the indexes of the frame just analyzed.
func (e *Encoder) quantize(w0 int32) (b indexes) {
	m := &e.m
	grid := func(b0 int) {
		b[0], m.W0, m.L = b0, int32(pitchOf(b0)*(1<<32)), harmonicsOf(b0)
	}
	grid(nearestPitch(w0))
	if !e.enc.Estimate(m) {
		grid(b0Noise)
		e.enc.EstimateUnvoiced(m)
	}
	n, pitch := m.L, pitchOf(b[0])

	// Voicing: the pattern that is wrong for the least of the speech.
	var weight [maxHarm]float64
	for i := range n {
		weight[i] = math.Pow(float64(m.Amp[i])+1, .8)
	}
	least := math.Inf(1)
	for v := range voicing {
		wrong := 0.0
		for i := range n {
			if m.Voiced[i] != voicedAt(v, i, pitch) {
				wrong += weight[i]
			}
		}
		if wrong < least {
			least, b[1] = wrong, v
		}
	}

	// The log amplitudes, less what the last frame predicts.
	var buf [maxHarm]float64
	res := buf[:n]
	e.h.predict(res)
	mean := 0.0
	for i := range res {
		a := math.Log2(max(float64(m.Amp[i]), .5)) - levelOffset
		if !voicedAt(b[1], i, pitch) {
			a += hissOffset
		}
		res[i] = max(a, floor) - res[i]
		mean += res[i]
	}
	mean /= float64(n)
	for i := range res {
		res[i] -= mean
	}

	gain := [1]float64{(mean + math.Log2(float64(n))/2) / 2}
	b[2] = nearest(gain[:], len(gainStep), 1, func(i int) []int16 { return gainStep[i : i+1] })
	var pair [8]float64
	at := 0
	for bl, cnt := range blocks[n] {
		var c [maxCoef]float64
		need := min(int(cnt), maxCoef)
		dct(c[:need], res[at:at+int(cnt)])
		at += int(cnt)
		pair[2*bl], pair[2*bl+1] = c[0]+math.Sqrt2*c[1], c[0]-math.Sqrt2*c[1]
		if need > 2 {
			step := 1
			if bl == 3 {
				step = 2 // the lowest bit of b8 is not sent
			}
			b[5+bl] = nearest(c[2:need], 16, step, func(i int) []int16 { return higher[bl][i][:] })
		}
	}
	var g [8]float64
	dct(g[:], pair[:])
	b[3] = nearest(g[1:4], len(prba24), 1, func(i int) []int16 { return prba24[i][:] })
	b[4] = nearest(g[4:8], len(prba58), 1, func(i int) []int16 { return prba58[i][:] })
	e.h.dequant(&b) // what the other end has now
	return b
}

// nearestPitch is the b0 with the pitch nearest w0, by their ratio.
func nearestPitch(w0 int32) (b0 int) {
	least := math.Inf(1)
	for i := range sent {
		r := pitchOf(i) * (1 << 32) / float64(max(w0, 1))
		if r < 1 {
			r = 1 / r
		}
		if r < least {
			least, b0 = r, i
		}
	}
	return b0
}

// nearest is the one of every step-th of a codebook's count entries nearest
// want, which can be shorter than an entry.
func nearest(want []float64, count, step int, entry func(int) []int16) (best int) {
	least := math.Inf(1)
	for i := 0; i < count; i += step {
		v, s := entry(i), 0.0
		for j, x := range want {
			d := x - float64(v[j])/q11
			s += d * d
		}
		if s < least {
			best, least = i, s
		}
	}
	return best
}

// maxRepeats is how many bad frames in a row play the last good one again;
// after them the decoder is silent until a good one.
const maxRepeats = 3

// Decoder plays frames. It keeps state from frame to frame: one Decoder per
// call. It is not safe for concurrent use.
type Decoder struct {
	syn *synth
	h   history
	f   frame // the last frame played
	bad int   // bad frames in a row
}

// NewDecoder returns a Decoder for a new call.
func NewDecoder() *Decoder {
	d := &Decoder{syn: newSynth()}
	d.f.quiet()
	return d
}

// Decode plays one frame, HeadroomDb under its level. A frame with too many
// bit errors, or one its sender marked bad, repeats the last good one.
func (d *Decoder) Decode(f *[FrameBytes]byte) [160]int16 {
	b, ok := unpack(f)
	if ok && b[0] < b0Bad {
		d.bad = 0
		d.model(&b)
	} else if d.bad++; d.bad > maxRepeats {
		d.bad = maxRepeats
		d.f.quiet()
	}
	return d.syn.play(&d.f, 1./(1<<headroom))
}

// model is the sound of a frame of speech.
func (d *Decoder) model(b *indexes) {
	f := &d.f
	f.w0 = pitchOf(b[0])
	logm := d.h.dequant(b)
	f.l = len(logm)
	copy(f.logm[:], logm)
	enhance(f.loud[:f.l], logm, f.w0)
	for i := range logm {
		f.voiced[i] = b[0] < pitches && voicedAt(b[1], i, f.w0)
	}
}
