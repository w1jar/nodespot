// SPDX-License-Identifier: GPL-3.0-or-later
//
// The order of the bits on the air was checked against the interleaver of DSD
// (include/dstar_const.h, 59423fa46be8b41ef0bd2f3d2b45590600be29f0), by way of the
// DM-32 firmware (github.com/donttellmeimcute/dm32-nxdn-p25,
// src/dstar/ambe_wire.c, GPL-3.0-or-later, Copyright (c) 2026 lyra XE1POC).
// DSD's notice:
//
//   Copyright (C) 2010 DSD Author
//
//   Permission to use, copy, modify, and/or distribute this software for any
//   purpose with or without fee is hereby granted, provided that the above
//   copyright notice and this permission notice appear in all copies.
//
//   THE SOFTWARE IS PROVIDED "AS IS" AND ISC DISCLAIMS ALL WARRANTIES WITH
//   REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY
//   AND FITNESS. IN NO EVENT SHALL ISC BE LIABLE FOR ANY SPECIAL, DIRECT,
//   INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM
//   LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE
//   OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR
//   PERFORMANCE OF THIS SOFTWARE.

package ambe2400

import (
	"math/bits"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/imbe"
)

// The 48 voice bits go as four words. The first two, of 12 bits, are
// protected: c0 is a Golay(24,12) code word, and c1 one with a mask made from
// c0's data on it. The other two are sent as they are. The words' bits take
// turns in the 72 bits of the frame, numbered from the top bit of the first
// byte: bit k of c0 (from its top) is at 6k, or 6(k-12)+1 for its second half,
// c1's are two after c0's, and those of the two bare words are at 6k+4 and
// 6k+5.

// Silence is the frame for silence, D-Star's own.
var Silence = [FrameBytes]byte(dstar.NullAMBE)

// silence is what is in it.
var silence = func() indexes {
	b, _ := unpack(&Silence)
	return b
}()

// maxErrors is how many wrong bits c0 may have for the frame to be played, as
// a chip plays it: with more its data, and with it c1's mask, are not known.
const maxErrors = 3

// fields are the voice bits of b0 to b8, from the top one: numbers in the
// four words together.
var fields = [9][]int{
	{0, 1, 2, 3, 4, 5, 47},
	{37, 38, 39, 40},
	{6, 7, 8, 9, 41, 42},
	{10, 11, 12, 13, 14, 15, 16, 43, 44},
	{17, 18, 19, 20, 21, 45, 46},
	{22, 23, 24, 25},
	{26, 27, 28, 29},
	{30, 31, 32, 33},
	{34, 35, 36}, // and a 0
}

// mask is what is on c1 when c0's data is u.
func mask(u uint32) (m uint32) {
	x := u << 4
	for range 24 {
		x = (173*x + 13849) & 0xFFFF
		m = m<<1 | x>>15
	}
	return m
}

// golay24 is the Golay(24,12) code word of the 12 bits u.
func golay24(u uint32) uint32 {
	c := imbe.GolayEncode(u) << 1
	return c | uint32(bits.OnesCount32(c)&1)
}

// pack makes the frame of b.
func pack(b *indexes) (f [FrameBytes]byte) {
	var v uint64 // the voice bits, the first one at bit 47
	for i, ps := range fields {
		x := b[i]
		if i == 8 {
			x >>= 1
		}
		for j, p := range ps {
			v |= uint64(x>>(len(ps)-1-j)&1) << (47 - p)
		}
	}
	u := uint32(v >> 36)
	c0 := golay24(u)
	c1 := golay24(uint32(v>>24)&0xFFF) ^ mask(u)
	at := 0
	put := func(bit uint32) {
		f[at/8] |= byte(bit&1) << (7 - at%8)
		at++
	}
	for g := range 12 {
		put(c0 >> (23 - g))
		put(c0 >> (11 - g))
		put(c1 >> (23 - g))
		put(c1 >> (11 - g))
		put(uint32(v >> (23 - g)))
		put(uint32(v >> (11 - g)))
	}
	return f
}

// unpack corrects frame f and reads b. ok is false when it has too many
// errors.
func unpack(f *[FrameBytes]byte) (b indexes, ok bool) {
	var w [6]uint32 // the halves of c0 and of c1, and the bare words
	for at := range 72 {
		w[at%6] = w[at%6]<<1 | uint32(f[at/8]>>(7-at%8)&1)
	}
	c0, c1 := w[0]<<12|w[1], w[2]<<12|w[3]
	u0, errs := imbe.GolayDecode(c0 >> 1)
	if golay24(u0)&1 != c0&1 {
		errs++
	}
	if errs > maxErrors {
		return b, false // four errors in c0: the mask is not known
	}
	// The last bit of c1 is left out: not every sender fills it.
	u1, _ := imbe.GolayDecode((c1 ^ mask(u0)) >> 1)
	v := uint64(u0)<<36 | uint64(u1)<<24 | uint64(w[4])<<12 | uint64(w[5])
	for i, ps := range fields {
		for _, p := range ps {
			b[i] = b[i]<<1 | int(v>>(47-p)&1)
		}
	}
	b[8] <<= 1
	return b, true
}

// BitErrors is how many bit errors the error correction finds in frame f. The
// bits it does not cover (half of the frame) are not counted.
func BitErrors(f [FrameBytes]byte) int {
	var w [4]uint32
	for at := range 72 {
		if k := at % 6; k < 4 {
			w[k] = w[k]<<1 | uint32(f[at/8]>>(7-at%8)&1)
		}
	}
	c0, c1 := w[0]<<12|w[1], w[2]<<12|w[3]
	u0, e0 := imbe.GolayDecode(c0 >> 1)
	if golay24(u0)&1 != c0&1 {
		e0++
	}
	if e0 > maxErrors {
		return e0 // the mask of c1 is not known
	}
	_, e1 := imbe.GolayDecode((c1 ^ mask(u0)) >> 1)
	return e0 + e1
}
