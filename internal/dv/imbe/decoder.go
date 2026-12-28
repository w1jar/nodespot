// SPDX-License-Identifier: GPL-3.0-or-later
//
// Ported to Go from imbe_vocoder by Pavel Yazev for nodespot.
// Original notice:
//
//   Project 25 IMBE Encoder/Decoder Fixed-Point implementation
//   Developed by Pavel Yazev E-mail: pyazev@gmail.com
//   Version 1.0 (c) Copyright 2009
//
//   This is free software; you can redistribute it and/or modify it
//   under the terms of the GNU General Public License as published by
//   the Free Software Foundation; either version 3, or (at your option)
//   any later version.
//
//   The software is distributed in the hope that it will be useful, but
//   WITHOUT ANY WARRANTY; without even the implied warranty of
//   MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.
//   See the GNU General Public License for more details.
//
//   You should have received a copy of the GNU General Public License
//   along with this; see the file COPYING.  If not, write to the Free
//   Software Foundation, Inc., 51 Franklin Street, Boston, MA
//   02110-1301, USA.

package imbe

// Decoder side, ported from ch_decode.cc and sa_decode.cc. The rest of the
// reference decoder is in reference_test.go.

// decodeFrameVector unpacks u0..u7 into the parameter block
// (decode_frame_vector). An invalid pitch index leaves the previous
// frame's parameters in place (frame repeat).
func decodeFrameVector(p *imbeParam, fv *[8]int16) {
	var bitStream [bitStreamLen]int16

	p.bVec[0] = (shr(fv[0], 4) & 0xFC) | (shr(fv[7], 1) & 0x3)

	if p.bVec[0] < 0 || p.bVec[0] > 207 {
		return // frame repeating
	}

	tmp := ((p.bVec[0] & 0xFF) << 1) + 0x4F // unsigned Q15.1, add 39.5

	// Calculate fundamental frequency with higher precision
	shift := normS(tmp)
	tmp1 := tmp << uint(shift)
	tmp2 := divS(0x4000, tmp1)
	p.fundFreq = lShr(lDepositH(tmp2), 11-shift)
	lTmp := lSub(0x40000000, lMult(tmp1, tmp2))
	tmp2 = divS(extractL(lShr(lTmp, 2)), tmp1)
	lTmp = lShr(lDepositL(tmp2), 11-shift-2)
	p.fundFreq = lAdd(p.fundFreq, lTmp)

	tmp = (tmp + 0x2) >> 3 // (b0 + 39.5 + 1)/4
	p.numHarms = int16((uint32(cnst0_9254Q0_16) * uint32(int32(tmp))) >> 16)

	if p.numHarms <= 36 {
		p.numBands = extractH(int32(uint32(int32(p.numHarms)+2) * cnst0_33Q0_16)) // fix((L+2)/3)
	} else {
		p.numBands = numBandsMax
	}

	bit := func(c bool) int16 {
		if c {
			return 1
		}
		return 0
	}

	// Convert input vector (from b_3 to b_L+1) to bit stream
	bitStream[0] = bit(fv[0]&0x4 != 0)
	bitStream[1] = bit(fv[0]&0x2 != 0)
	bitStream[2] = bit(fv[0]&0x1 != 0)

	bitStream[bitStreamLen-3] = bit(fv[7]&0x40 != 0)
	bitStream[bitStreamLen-2] = bit(fv[7]&0x20 != 0)
	bitStream[bitStreamLen-1] = bit(fv[7]&0x10 != 0)

	index0 := 3 + 3*12 - 1
	for vecNum := 3; vecNum >= 1; vecNum-- {
		t := fv[vecNum]
		for i := 0; i < 12; i++ {
			bitStream[index0] = bit(t&0x1 != 0)
			t >>= 1
			index0--
		}
	}

	index0 = 3 + 3*12 + 3*11 - 1
	for vecNum := 6; vecNum >= 4; vecNum-- {
		t := fv[vecNum]
		for i := 0; i < 11; i++ {
			bitStream[index0] = bit(t&0x1 != 0)
			t >>= 1
			index0--
		}
	}

	// Rebuild b1
	index0 = 3 + 3*12
	tmp = 0
	for i := int16(0); i < p.numBands; i++ {
		tmp = (tmp << 1) | bitStream[index0]
		index0++
	}
	p.bVec[1] = tmp

	// Rebuild b2
	tmp = 0
	tmp |= bitStream[index0] << 1
	index0++
	tmp |= bitStream[index0]
	index0++
	p.bVec[2] = (fv[0] & 0x38) | (tmp << 1) | (shr(fv[7], 3) & 0x01)

	// Shift the rest of sequence
	sh := int(p.numBands) + 2
	for ; index0 < bitStreamLen; index0++ {
		bitStream[index0-sh] = bitStream[index0]
	}

	// Priority ReScanning
	b := p.bVec[3:]
	ba := p.bitAlloc[:]
	for i := 0; i < bNum; i++ {
		ba[i], b[i] = 0, 0
	}

	// Unpack bit allocation table's item
	getBitAllocation(p.numHarms, p.bitAlloc[:])

	index0 = 0
	var bitThr int16
	if p.numHarms == 0xb {
		bitThr = 9
	} else {
		bitThr = ba[0]
	}

	for index0 < bitStreamLen-int(p.numBands)-2 {
		for i := int16(0); i < p.numHarms-1; i++ {
			if bitThr != 0 && bitThr <= ba[i] {
				b[i] = (b[i] << 1) | bitStream[index0]
				index0++
			}
		}
		bitThr--
	}

	// Synchronization Bit Decoding
	p.bVec[p.numHarms+2] = fv[7] & 1
}

// vUvDecode expands the band voicing decisions to harmonics (v_uv_decode).
func vUvDecode(p *imbeParam) {
	numHarms := p.numHarms
	numBands := p.numBands
	vuVec := p.bVec[1]
	mask := int16(1) << uint(numBands-1)

	vZap(p.vUvDsn[:])
	var i, uvCnt int16
	for k := int16(0); k < numHarms; k++ {
		if vuVec&mask != 0 {
			p.vUvDsn[k] = 1
		} else {
			p.vUvDsn[k] = 0
			uvCnt++
		}
		i++
		if i == 3 {
			if numBands > 1 {
				numBands--
				mask >>= 1
			}
			i = 0
		}
	}
	p.lUv = uvCnt
}

// saDecodeInit is imbe_vocoder::sa_decode_init.
func (d *Decoder) saDecodeInit() {
	d.numHarmsPrev1 = 30
	for i := range d.saPrev1 {
		d.saPrev1[i] = 0
	}
}

// saDecode reconstructs the spectral amplitudes (imbe_vocoder::sa_decode), as
// logarithms (Q10.22, base 2) in saPrev1, from 1.
func (d *Decoder) saDecode(p *imbeParam) {
	var gainVec, gainR [6]int16
	var tVec [numHarmsMax]int16
	var cVec [maxBlockLen]int16
	var saTmp [numHarmsMax]int32

	numHarms := p.numHarms
	index := numHarms - numHarmsMin
	ba := 0
	bv := 2

	// Decoding the Gain Vector. gain_vec has signed Q5.11 format
	gss := int(index) * 5
	gainVec[0] = gainQntTbl[p.bVec[bv]]
	bv++
	for i := 1; i < 6; i++ {
		gainVec[i] = extractL(lShr(deqntByStep(p.bVec[bv], gainStepSizeTbl[gss+i-1], p.bitAlloc[ba]), 5))
		bv++
		ba++
	}

	idct(gainVec[:], numPredResBlks, numPredResBlks, gainR[:])

	lmprblItem := lmprblTbl[index]

	// Decoding the Higher Order DCT Coefficients
	tv := 0
	for i := 0; i < numPredResBlks; i++ {
		blLen := int16((lmprblItem >> 28) & 0xF)
		lmprblItem <<= 4
		vZap(cVec[:])
		cVec[0] = gainR[i]
		for j := int16(1); j < blLen; j++ {
			numBits := p.bitAlloc[ba]
			ba++
			if numBits != 0 {
				cVec[j] = extractL(lShr(deqntByStep(p.bVec[bv], stepSizeHiOrd(j, numBits), numBits), 5))
			} else {
				cVec[j] = 0
			}
			bv++
		}
		idct(cVec[:], blLen, blLen, tVec[tv:])
		tv += int(blLen)
	}

	kCoef := kCoefFor(numHarms, d.numHarmsPrev1)
	roCoef := roCoefFor(numHarms)

	kAcc := kCoef
	var sum int32

	for i := int(d.numHarmsPrev1) + 1; i < numHarmsMax+2; i++ {
		d.saPrev1[i] = d.saPrev1[d.numHarmsPrev1]
	}

	for i := int16(0); i < numHarms; i++ {
		idx := uint16(kAcc >> 24)                      // Get integer part
		siCoef := int16((kAcc - uint32(idx)<<24) >> 9) // Get fractional part
		if siCoef == 0 {
			t := lMpyLs(d.saPrev1[idx], roCoef)             // sa_prev1 here is in Q10.22 format
			saTmp[i] = lAdd(lShr(lDepositH(tVec[i]), 5), t) // Convert t_vec to Q10.22 and add ...
			sum = lAdd(sum, d.saPrev1[idx])                 // sum in Q10.22 format
		} else {
			t := lMpyLs(d.saPrev1[idx], sub(0x7FFF, siCoef))
			sum = lAdd(sum, t)
			saTmp[i] = lAdd(lShr(lDepositH(tVec[i]), 5), lMpyLs(t, roCoef))
			t = lMpyLs(d.saPrev1[idx+1], siCoef)
			sum = lAdd(sum, t)
			saTmp[i] = lAdd(saTmp[i], lMpyLs(t, roCoef))
		}
		kAcc += kCoef
	}

	tmp := normS(numHarms)
	p.divOneByNumHarmSh = tmp
	tmp1 := divS(0x4000, numHarms<<uint(tmp)) // 1/num_harms with scaling
	p.divOneByNumHarm = tmp1

	sum = lShr(lMpyLs(lMpyLs(sum, roCoef), tmp1), 14-tmp)

	for i := int16(1); i <= numHarms; i++ {
		d.saPrev1[i] = lSub(saTmp[i-1], sum)
	}

	d.numHarmsPrev1 = numHarms
}
