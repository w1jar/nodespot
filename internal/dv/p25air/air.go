// SPDX-License-Identifier: GPL-3.0-or-later

// Package p25air builds and parses the P25 Phase 1 common air interface
// frames that an MMDVM modem carries in P25_LDU frames: the frame sync, the
// network identifier (NID: NAC and DUID, BCH(63,16) plus a final bit), the
// status symbols, nine IMBE voice codewords, the link control (LDU1) or
// encryption sync (LDU2) word with its Reed-Solomon and Hamming coding, and
// the low speed data.
//
// It was written from the P25 standard's public description of the frame
// (TIA-102.BAAA). Its NID, link control, voice and low speed data coding
// are now checked bit for bit against whole frames made with MMDVMHost's
// code (testdata/README.md), and one radio has been heard both ways through
// an MMDVM_HS hat. The status symbol values
// are not checked (MMDVMHost leaves them to the modem). Open points are in
// docs/MMDVM-P25.md.
//
// # Frame layout (LDU1, LDU2)
//
// 1728 bits, a status symbol (2 bits) after every 70 bits:
//
//	sync 48 | NID 64 | v1 v2 LC0 v3 LC1 v4 LC2 v5 LC3 v6 LC4 v7 LC5 v8 LSD1 LSD2 v9
//
// v1..v9 are the 144-bit IMBE codewords (voice coding and interleave of
// package ysf, shared with the Voice FR mode), LC0..LC5 are 40-bit pieces
// of the 240-bit link control word and LSD1, LSD2 are 16 bits each.
package p25air

import "math/bits"

// Frame sizes in bytes.
const (
	LDULen = 216 // 1728 bits
	TDULen = 18  // sync, NID and padding
)

// Data unit IDs.
const (
	DUIDHDU   = 0x0
	DUIDTDU   = 0x3
	DUIDLDU1  = 0x5
	DUIDTSDU  = 0x7
	DUIDLDU2  = 0xA
	DUIDPDU   = 0xC
	DUIDTDULC = 0xF
)

// Sync is the 48-bit P25 frame sync.
var Sync = [6]byte{0x55, 0x75, 0xF5, 0xFF, 0x77, 0xFF}

// Info sizes in bytes of the words LDU1 and LDU2 carry.
const (
	LCLen = 9  // LDU1: LCF, MFId, service options, destination (3), source (3)
	ESLen = 12 // LDU2: message indicator (9), algorithm id, key id (2)
)

// StatusBits are the two bits written into every status symbol position.
// Their value is unverified (see the doc); receivers should ignore them.
const StatusBits = 0x2

func getBit(p []byte, i int) bool { return p[i>>3]&(0x80>>uint(i&7)) != 0 }

func setBit(p []byte, i int, b bool) {
	if b {
		p[i>>3] |= 0x80 >> uint(i&7)
	} else {
		p[i>>3] &^= 0x80 >> uint(i&7)
	}
}

// bitString is a growing bit string.
type bitString struct{ b []bool }

func (s *bitString) put(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		s.b = append(s.b, v>>uint(i)&1 != 0)
	}
}

func (s *bitString) putBytes(p []byte, n int) {
	for i := 0; i < n; i++ {
		s.b = append(s.b, getBit(p, i))
	}
}

func (s *bitString) get(off, n int) (v uint64) {
	for i := 0; i < n; i++ {
		v <<= 1
		if s.b[off+i] {
			v |= 1
		}
	}
	return v
}

// withStatus lays the data bits out in a frame of n bits with a status
// symbol after every 70 bits; bits past the data are zero.
func withStatus(data []bool, nbits int) []byte {
	out := make([]byte, (nbits+7)/8)
	k := 0
	for j := 0; j < nbits; j++ {
		if j%72 >= 70 {
			setBit(out, j, StatusBits>>uint(1-j%72+70)&1 != 0)
			continue
		}
		if k < len(data) {
			setBit(out, j, data[k])
			k++
		}
	}
	return out
}

// withoutStatus is the inverse: it reads data bits from the first nbits of
// frame, skipping the status symbols.
func withoutStatus(frame []byte, nbits int) []bool {
	var data []bool
	for j := 0; j < nbits; j++ {
		if j%72 >= 70 {
			continue
		}
		data = append(data, getBit(frame, j))
	}
	return data
}

// ---- NID: BCH(63,16,23) plus a final bit ----

// bchGen is the generator polynomial of the (63,16) code (degree 47).
const bchGen uint64 = 0o6331141367235453

func bchEncode(data uint16) uint64 {
	x := uint64(data) << 47
	for i := 62; i >= 47; i-- {
		if x>>uint(i)&1 != 0 {
			x ^= bchGen << uint(i-47)
		}
	}
	return uint64(data)<<47 | x&(1<<47-1)
}

// nidLastBit is the 64th bit of a NID. It is not a parity bit over the
// code word: MMDVMHost (P25NID.cpp) sets it for LDU1 and LDU2 and clears it
// for every other data unit, and so does this package.
func nidLastBit(duid byte) uint64 {
	if duid == DUIDLDU1 || duid == DUIDLDU2 {
		return 1
	}
	return 0
}

// EncodeNID returns the 64-bit NID of nac (12 bits) and duid (4 bits).
func EncodeNID(nac uint16, duid byte) uint64 {
	return bchEncode(nac&0xFFF<<4|uint16(duid&0xF))<<1 | nidLastBit(duid)
}

// maxNIDErrs is how many bit errors DecodeNID corrects. The code corrects
// 11; stopping at 8 leaves a chance of about 1 in 70000 that random bits
// read as a NID. (MMDVMHost accepts fewer than 5.)
const maxNIDErrs = 8

// nidDUIDs are the data units a damaged NID is corrected to.
var nidDUIDs = [...]byte{DUIDLDU1, DUIDLDU2, DUIDHDU, DUIDTDU, DUIDTDULC, DUIDTSDU, DUIDPDU}

// DecodeNID reads a 64-bit NID and corrects up to maxNIDErrs bit errors in
// its first 63 bits, a BCH code word. ok is false when there are more. The
// last bit is not used: transmitters differ on it.
func DecodeNID(nid uint64) (nac uint16, duid byte, ok bool) {
	cw := nid >> 1
	data := uint16(cw >> 47)
	if bchEncode(data) == cw {
		return data >> 4, byte(data & 0xF), true
	}
	// The code is linear, so stepping through the NACs in Gray code order
	// changes the code word by one row at a time. Code words are at least 23
	// bits apart: at most one is this close.
	for _, d := range nidDUIDs {
		x, n := cw^bchEncode(uint16(d)), uint16(0)
		for i := uint(1); ; i++ {
			if bits.OnesCount64(x) <= maxNIDErrs {
				return n, d, true
			}
			if i == 1<<12 {
				break
			}
			k := bits.TrailingZeros(i)
			n ^= 1 << k
			x ^= nacRows[k]
		}
	}
	return 0, 0, false
}

// nacRows are the code words of the twelve NAC bits, lowest first.
var nacRows = func() (r [12]uint64) {
	for i := range r {
		r[i] = bchEncode(1 << (4 + i))
	}
	return
}()

// ParseHeader returns the NAC and DUID of a P25 frame the modem delivered,
// and ok false when its NID cannot be read. The sync is not compared: the
// modem has already found it, with bit errors allowed, and passes its bits on
// as received (up to two bits out of place when its bit clock slipped), or
// carries on without it for a few frames. The NID's own code says whether
// this is a P25 frame.
func ParseHeader(frame []byte) (nac uint16, duid byte, ok bool) {
	if len(frame) < 15 {
		return 0, 0, false
	}
	s := bitString{b: withoutStatus(frame, 114)}
	return DecodeNID(s.get(48, 64))
}

// ---- link control coding ----

// hamming1063 returns the 4 parity bits of 6 data bits.
func hamming1063(d uint8) uint8 {
	b := func(i uint) uint8 { return d >> (5 - i) & 1 }
	p0 := b(0) ^ b(1) ^ b(2) ^ b(5)
	p1 := b(0) ^ b(1) ^ b(3) ^ b(5)
	p2 := b(0) ^ b(2) ^ b(3) ^ b(4)
	p3 := b(1) ^ b(2) ^ b(3) ^ b(4)
	return p0<<3 | p1<<2 | p2<<1 | p3
}

// hammingDecode corrects one bit error of a 10-bit word.
func hammingDecode(w uint16) (d uint8, ok bool) {
	d = uint8(w >> 4)
	if hamming1063(d) == uint8(w&0xF) {
		return d, true
	}
	for i := uint(0); i < 10; i++ {
		c := w ^ 1<<i
		if hamming1063(uint8(c>>4)) == uint8(c&0xF) {
			return uint8(c >> 4), true
		}
	}
	return d, false
}

// GF(64) with x^6 + x + 1.
var gfExp [126]uint8
var gfLog [64]int

func init() {
	x := 1
	for i := 0; i < 63; i++ {
		gfExp[i], gfExp[i+63] = uint8(x), uint8(x)
		gfLog[x] = i
		x <<= 1
		if x&0x40 != 0 {
			x ^= 0x43
		}
	}
}

func gfMul(a, b uint8) uint8 {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

// rsParity returns the nparity parity words of the information words (the
// shortened Reed-Solomon code over GF(64) with roots alpha^1..alpha^nparity).
func rsParity(info []uint8, nparity int) []uint8 {
	g := []uint8{1} // highest power first
	for i := 1; i <= nparity; i++ {
		ng := make([]uint8, len(g)+1)
		for j, c := range g {
			ng[j] ^= c
			ng[j+1] ^= gfMul(c, gfExp[i])
		}
		g = ng
	}
	rem := make([]uint8, nparity)
	for _, m := range info {
		f := m ^ rem[0]
		copy(rem, rem[1:])
		rem[nparity-1] = 0
		for j := 0; j < nparity; j++ {
			rem[j] ^= gfMul(f, g[j+1])
		}
	}
	return rem
}

// rsOK reports whether the 24 words are a code word.
func rsOK(cw []uint8, nparity int) bool {
	for i := 1; i <= nparity; i++ {
		var s uint8
		for _, c := range cw {
			s = gfMul(s, gfExp[i]) ^ c
		}
		if s != 0 {
			return false
		}
	}
	return true
}

// encodeWord turns the info bytes (9 or 12) into the 240 coded bits.
func encodeWord(info []byte) []bool {
	n := len(info) * 8 / 6
	words := make([]uint8, n)
	var in bitString
	in.putBytes(info, len(info)*8)
	for i := range words {
		words[i] = uint8(in.get(6*i, 6))
	}
	cw := append(words, rsParity(words, 24-n)...)
	var out bitString
	for _, w := range cw {
		out.put(uint64(w)<<4|uint64(hamming1063(w)), 10)
	}
	return out.b
}

// decodeWord is the inverse of encodeWord for an info size of n bytes; ok
// is false when a Hamming word is uncorrectable or the RS check fails.
func decodeWord(coded []bool, n int) (info []byte, ok bool) {
	s := bitString{b: coded}
	cw := make([]uint8, 24)
	ok = true
	for i := range cw {
		d, good := hammingDecode(uint16(s.get(10*i, 10)))
		cw[i] = d
		ok = ok && good
	}
	ok = ok && rsOK(cw, 24-n*8/6)
	var out bitString
	for _, w := range cw[:n*8/6] {
		out.put(uint64(w), 6)
	}
	info = make([]byte, n)
	for i := 0; i < n*8; i++ {
		setBit(info, i, out.b[i])
	}
	return info, ok
}

// lsdGen is x^8+x^5+x^4+x^3+1, the generator of the (17,9,5) cyclic code
// used here shortened to (16,8,5). Unverified against the standard.
const lsdGen = 0x139

func lsdEncode(b byte) uint16 {
	x := uint16(b) << 8
	for i := 15; i >= 8; i-- {
		if x>>uint(i)&1 != 0 {
			x ^= lsdGen << uint(i-8)
		}
	}
	return uint16(b)<<8 | x&0xFF
}

// ---- frames ----

// LDU is a decoded LDU1 or LDU2.
type LDU struct {
	NAC   uint16
	DUID  byte
	Voice [9][11]byte // IMBE frames (package imbe layout)
	// Info is the link control (LDU1, LCLen bytes) or encryption sync
	// (LDU2, ESLen bytes) word; InfoOK is false when its coding failed.
	Info   []byte
	InfoOK bool
	LSD    [2]byte
	// VoiceErrs counts the bit errors the voice FEC corrected.
	VoiceErrs int
}

// EncodeLDU builds an LDU1 (duid DUIDLDU1, info LCLen bytes) or LDU2
// (DUIDLDU2, info ESLen bytes). It panics on any other duid or size.
func EncodeLDU(nac uint16, duid byte, voice [9][11]byte, info []byte, lsd [2]byte) []byte {
	if (duid == DUIDLDU1 && len(info) != LCLen) || (duid == DUIDLDU2 && len(info) != ESLen) ||
		(duid != DUIDLDU1 && duid != DUIDLDU2) {
		panic("p25air: bad LDU parameters")
	}
	var s bitString
	s.putBytes(Sync[:], 48)
	s.put(EncodeNID(nac, duid), 64)
	lc := encodeWord(info)
	v := func(i int) {
		blk := ysfBlock(voice[i])
		s.putBytes(blk[:], 144)
	}
	piece := func(k int) { s.b = append(s.b, lc[40*k:40*k+40]...) }
	v(0)
	v(1)
	piece(0)
	for i := 2; i < 7; i++ {
		v(i)
		piece(i - 1)
	}
	v(7)
	s.put(uint64(lsdEncode(lsd[0])), 16)
	s.put(uint64(lsdEncode(lsd[1])), 16)
	v(8)
	return withStatus(s.b, 1728)
}

// DecodeLDU parses a 216-byte LDU1 or LDU2. ok is false for any other
// frame and when the NID cannot be read.
func DecodeLDU(frame []byte) (l LDU, ok bool) {
	if len(frame) != LDULen {
		return l, false
	}
	nac, duid, good := ParseHeader(frame)
	if !good || (duid != DUIDLDU1 && duid != DUIDLDU2) {
		return l, false
	}
	l.NAC, l.DUID = nac, duid
	s := bitString{b: withoutStatus(frame, 1728)}
	off := 112
	var lc []bool
	voice := func(i int) {
		var blk [18]byte
		for k := 0; k < 144; k++ {
			setBit(blk[:], k, s.b[off+k])
		}
		off += 144
		var e int
		l.Voice[i], e = ysfUnblock(blk)
		l.VoiceErrs += e
	}
	piece := func() {
		lc = append(lc, s.b[off:off+40]...)
		off += 40
	}
	voice(0)
	voice(1)
	piece()
	for i := 2; i < 7; i++ {
		voice(i)
		piece()
	}
	voice(7)
	l.LSD[0] = byte(s.get(off, 16) >> 8)
	l.LSD[1] = byte(s.get(off+16, 16) >> 8)
	off += 32
	voice(8)
	n := LCLen
	if duid == DUIDLDU2 {
		n = ESLen
	}
	l.Info, l.InfoOK = decodeWord(lc, n)
	return l, true
}

// EncodeTDU builds a simple terminator data unit for nac: sync and NID.
func EncodeTDU(nac uint16) []byte {
	var s bitString
	s.putBytes(Sync[:], 48)
	s.put(EncodeNID(nac, DUIDTDU), 64)
	return withStatus(s.b, TDULen*8)
}
