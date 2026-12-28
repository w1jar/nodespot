// SPDX-License-Identifier: GPL-3.0-or-later

// Package ambe2400 is a software vocoder for D-Star: AMBE 3600x2400, 48 bits
// of voice and 24 of error correction every 20 ms, as an AMBE-3000 chip codes
// at the D-Star rate.
//
// The decoder was fitted to a chip (an AMBE-3000F, 2026-12-28): made-up frames
// were played on it, and what follows, unless it says otherwise, is what its
// sound shows. The encoder was fitted to the frames the same chip gave for speech
// (analysis.go).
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

	"github.com/w1jar/nodespot/internal/dv/mbe"
)

const (
	// FrameBytes is a frame with its FEC, the voice part of a D-Star frame.
	FrameBytes = 9

	q11 = 2048.0 // the scale of the codebooks

	// headroom is HeadroomDb in log2.
	headroom = 2

	predictor = 0.8 // of the last frame's shape

	pitches  = 124
	sent     = 120 // the encoder keeps to the pitches below: other software plays 120 to 123 as silence
	b0Silent = 124 // a frame with no pitch: all unvoiced, and silent as D-Star's own is sent
	b0Bad    = 125 // and above: b0 of a frame its sender marked bad
	b0Noise  = 34  // the pitch the encoder sends an unvoiced frame with, as the chip does
	maxHarm  = mbe.MaxHarm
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
		return mbe.Unpitched
	}
	return pitchAt(float64(b0))
}

// pitchAt is pitchOf for the numbers between and below.
func pitchAt(b0 float64) float64 { return math.Exp2(-4.25843638 - .02176808*b0) }

// harmonicsOf is the number of harmonics at b0.
func harmonicsOf(b0 int) int { return mbe.Harmonics(pitchOf(b0)) }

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
		out[i] = predictor * mbe.Stretched(h.logm[:h.l], float64((i+1)*h.l)/n)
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
	a     analysis
	h     history
	quiet int // frames of digital silence in a row, up to 3
}

// NewEncoder returns an Encoder for a new call.
func NewEncoder() *Encoder { return &Encoder{a: analysis{tables: makeTables()}} }

// Encode codes 20 ms of 8 kHz PCM. Digital silence is sent as D-Star's
// silent frame.
func (e *Encoder) Encode(pcm *[160]int16) [FrameBytes]byte {
	e.a.add(pcm)
	last := e.h
	b := e.quantize() // silence too: it keeps the last frames
	if *pcm != [160]int16{} {
		e.quiet = 0
	} else if e.quiet++; e.quiet >= 3 { // before that the end of the speech is still in it
		e.quiet = 3
		e.h = last
		e.h.dequant(&silence)
		return Silence
	}
	return pack(&b)
}

// quantize picks the indexes of the frame just added.
func (e *Encoder) quantize() (b indexes) {
	var p [bins]float64
	b[0] = e.a.pitch(&p)
	if b[1] = e.a.voices(&p, b[0]); b[1] == 0 {
		b[0] = b0Noise
	}
	b[0] = min(b[0], sent-1)
	n, w0 := harmonicsOf(b[0]), pitchOf(b[0])

	// The log amplitudes, less what the last frame predicts.
	var ampl, buf [maxHarm]float64
	e.a.amplitudes(ampl[:n], w0)
	res := buf[:n]
	e.h.predict(res)
	mean := 0.0
	for i := range res {
		res[i] = ampl[i] - res[i]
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
	syn *mbe.Synth
	h   history
	f   mbe.Frame // the last frame played
	bad int       // bad frames in a row
}

// NewDecoder returns a Decoder for a new call.
func NewDecoder() *Decoder {
	d := &Decoder{syn: mbe.New(mbe.ChipTone)}
	d.f.Quiet()
	return d
}

// Decode plays one frame, HeadroomDb under its level. A frame with too many
// bit errors, or one its sender marked bad, repeats the last good one.
func (d *Decoder) Decode(f *[FrameBytes]byte) (out [160]int16) {
	b, ok := unpack(f)
	if ok && b[0] < b0Bad {
		d.bad = 0
		d.model(&b)
	} else if d.bad++; d.bad > maxRepeats {
		d.bad = maxRepeats
		d.f.Quiet()
	}
	for i, v := range d.syn.Play(&d.f) {
		out[i] = int16(max(min(math.RoundToEven(v/(1<<headroom)), math.MaxInt16), math.MinInt16))
	}
	return out
}

// model is the sound of a frame of speech.
func (d *Decoder) model(b *indexes) {
	f := &d.f
	f.Pitch = pitchOf(b[0])
	logm := d.h.dequant(b)
	f.L = len(logm)
	copy(f.LogM[:], logm)
	for i := range logm {
		f.Voiced[i] = b[0] < pitches && voicedAt(b[1], i, f.Pitch)
	}
}
