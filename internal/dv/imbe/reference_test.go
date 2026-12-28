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

// The sound of the reference decoder, ported from sa_enh.cc, v_synt.cc,
// uv_synt.cc and rand_gen.cc. The Decoder has another one; this one checks,
// against the goldens, that both decode the frames right.

const (
	cnst0_9898Q1_15 = 0x7EB3
	cnst0_5Q2_14    = 0x2000
	cnst1_2Q2_14    = 0x4CCC
	cnst0_1Q1_15    = 0x0CCD
)

// reference is the decoder half of imbe_vocoder.
type reference struct {
	Decoder

	seed uint32 // rand_gen() state (a file-static global in the reference)

	uvMem         [105]int16
	phMem         [numHarmsMax]uint32
	numHarmsPrev3 int16
	fundFreqPrev  int32
	vuDsnPrev     [numHarmsMax]int16
	saPrev3       [numHarmsMax]int16

	uw [2 * fftLength]int16 // uv_synt scratch (a local in the reference)
}

// newReference is a decoder in the reference's initial state
// (imbe_vocoder::imbe_vocoder, decode_init).
func newReference() *reference {
	d := &reference{Decoder: *NewDecoder(), seed: 1}
	// decode_init: v_synt_init draws 56 values from rand_gen().
	d.vSyntInit()
	d.uvSyntInit()
	return d
}

// Decode is imbe_vocoder::decode.
func (d *reference) Decode(frame *[11]byte) [160]int16 {
	var snd, sndTmp [frameLen]int16
	p := &d.param
	fv := UnpackVectors(frame).Int16()

	d.decode(&fv)
	for i := range p.numHarms {
		p.sa[i] = pow2(d.saPrev1[i+1])
	}
	saEnh(p)
	d.vSynt(p, &snd)
	d.uvSynt(p, &sndTmp)

	for j := range snd {
		snd[j] = add(snd[j], sndTmp[j])
	}
	return snd
}

// randGen is rand_gen(), a Park-Miller style generator. The reference keeps
// its seed in a file-static variable shared by every imbe_vocoder instance
// in the process; here each decoder has its own.
func (d *reference) randGen() int16 {
	lo := 16807 * (d.seed & 0xFFFF)
	hi := 16807 * (d.seed >> 16)
	lo += (hi & 0x7FFF) << 16
	lo += hi >> 15
	if lo > 0x7FFFFFFF {
		lo -= 0x7FFFFFFF
	}
	d.seed = lo
	return int16(lo)
}

// saEnh is the spectral amplitude enhancement (sa_enh).
func saEnh(p *imbeParam) {
	var saTmp, cosW [numHarmsMax]int16

	numHarm := p.numHarms
	sa := p.sa[:numHarm]
	st := saTmp[:numHarm]

	copy(st, sa) // v_equ

	rm0 := lVMagsq(sa)
	if rm0 == 0 {
		return
	}

	nm := normL(rm0)
	if rm0 == max32 {
		nm = 1
		vEquShr(st, sa, nm)
		rm0 = lVMagsq(st)
	} else if nm > 2 {
		nm = -(nm >> 1)
		vEquShr(st, sa, nm)
		rm0 = lVMagsq(st)
	}

	w0 := p.fundFreq
	var cosAcc, rm1 int32
	for i := range st {
		cosAcc = lAdd(cosAcc, w0)
		cosW[i] = cosFxp(extractH(cosAcc))
		rm1 = lAdd(rm1, lMpyLs(lMult(st[i], st[i]), cosW[i]))
	}

	rm0s := extractH(rm0)
	rm1s := extractH(rm1)

	lRm0_2 := lMult(rm0s, rm0s)
	lRm1_2 := lMult(rm1s, rm1s)
	lDen := lSub(lRm0_2, lRm1_2)
	lDen = lMult(extractH(lDen), rm0s)
	nm1 := normL(lDen)
	lDen = lShl(lDen, nm1)
	nm2 := normL(w0)
	lDen = lMpyLs(lDen, extractH(lShl(w0, nm2))) // w0 * Rm0 * (Rm0^2 - Rm1^2)
	nm1 += nm2                                   // total denominator shift

	if lDen < 1 {
		return // reference: "fix bug infinite loop due to invalid input"
	}

	lSumRm02Rm12 := lAdd(lShr(lRm0_2, 2), lShr(lRm1_2, 2))
	rm0Rm1 := shr(multR(rm0s, rm1s), 1)

	for i := int16(0); i < numHarm; i++ {
		if ((i+1)<<3) > numHarm && st[i] != 0 {
			lNum := lSub(lSumRm02Rm12, lMult(rm0Rm1, cosW[i]))
			totNm := normL(lNum)
			lNum = lShl(lNum, totNm)
			for lNum >= lDen {
				lNum = lShr(lNum, 1)
				totNm--
			}

			tmp := divS(extractH(lNum), extractH(lDen))
			totNm -= nm1

			lTmp := lMult(st[i], st[i])
			nm2 = normL(lTmp)
			lTmp = lShl(lTmp, nm2)
			lTmp = lMult(extractH(lTmp), tmp)
			totNm += nm2
			totNm -= 2

			if totNm <= 0 {
				lTmp = lShr(lTmp, add(8, totNm))
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm)
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm)
				lTmp = lMult(extractH(lTmp), cnst0_9898Q1_15)
				tmp = extractH(lShl(lTmp, 1))
			} else if totNm <= 8 {
				lTmp = lShr(lTmp, totNm)
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm)
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm+1)
				tmp = mult(extractH(lTmp), cnst0_9898Q1_15)
			} else {
				// Note: nm1 (the denominator shift) is overwritten here and
				// stays modified for the following harmonics, as in the
				// reference.
				nm1 = int16(int32(totNm) & 0xFFFE)
				lTmp = lShr(lTmp, totNm-nm1)
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm)
				totNm = nm1 >> 1
				nm1 = int16(int32(totNm) & 0xFFFE)
				lTmp = lShr(lTmp, totNm-nm1)
				lTmp, totNm = sqrtLExp(lTmp)
				lTmp = lShr(lTmp, totNm)
				lTmp = lMult(extractH(lTmp), cnst0_9898Q1_15)
				totNm = nm1 >> 1
				tmp = extractH(lShr(lTmp, totNm+1))
			}

			switch {
			case tmp > cnst1_2Q2_14:
				sa[i] = extractH(lShl(lMult(sa[i], cnst1_2Q2_14), 1))
			case tmp < cnst0_5Q2_14:
				sa[i] = shr(sa[i], 1)
			default:
				sa[i] = extractH(lShl(lMult(sa[i], tmp), 1))
			}
		}
	}

	// Compute the correct scale factor
	vEquShr(st, sa, nm)
	lSumMod := lVMagsq(st)
	if lSumMod > rm0 {
		tmp := divS(extractH(rm0), extractH(lSumMod))
		lTmp, totNm := sqrtLExp(lDepositH(tmp))
		tmp = shr(extractH(lTmp), totNm)
		for i := range sa {
			sa[i] = multR(sa[i], tmp)
		}
	}
}

// vSyntInit is imbe_vocoder::v_synt_init.
func (d *reference) vSyntInit() {
	for i := 0; i < numHarmsMax; i++ {
		d.phMem[i] = uint32(lDepositH(d.randGen()))
		d.vuDsnPrev[i] = 0
	}
	d.numHarmsPrev3 = 0
	d.fundFreqPrev = 0
}

// vSynt synthesises the voiced component (imbe_vocoder::v_synt). Phase
// accumulators use wrapping 32-bit arithmetic, as in the reference.
func (d *reference) vSynt(p *imbeParam, snd *[frameLen]int16) {
	var lSnd [frameLen]int32
	var phMemPrev, dph [numHarmsMax]uint32

	fundFreq := p.fundFreq
	numHarms := p.numHarms
	vuDsn := &p.vUvDsn
	sa := &p.sa
	numHarmsInv := p.divOneByNumHarm
	numHarmsSh := p.divOneByNumHarmSh
	numUv := p.lUv
	ffPrev := d.fundFreqPrev

	// Update phases (calculated phase value correspond to bound of frame)
	lTmp := (((ffPrev + fundFreq) >> 7) * frameLen / 2) << 7 // integer multiplication by mod 1
	var lPhAcc int32
	for i := 0; i < numHarmsMax; i++ {
		phMemPrev[i] = d.phMem[i]
		lPhAcc += lTmp
		d.phMem[i] += uint32(lPhAcc)
		dph[i] = 0
	}

	numHarmsMax := numHarms
	if d.numHarmsPrev3 > numHarms {
		numHarmsMax = d.numHarmsPrev3
	}
	numHarmsMax4 := numHarmsMax >> 2

	freqFlag := lAbs(lSub(fundFreq, ffPrev)) >= lMpyLs(fundFreq, cnst0_1Q1_15)

	var lPhStep, lPhStepPrev int32
	for i := int16(0); i < numHarmsMax; i++ {
		lPhStep += fundFreq
		lPhStepPrev += ffPrev

		if i > numHarmsMax4 {
			if numUv == numHarms {
				dph[i] = uint32(lDepositH(d.randGen()))
			} else {
				t := lMult(d.randGen(), numHarmsInv)
				dph[i] = uint32(lShr(t, 15-numHarmsSh) * int32(numUv))
			}
			d.phMem[i] += dph[i]
		}

		cur, prev := vuDsn[i], d.vuDsnPrev[i]
		if cur == 0 && prev == 0 {
			continue
		}

		if cur == 1 && prev == 0 { // unvoiced => voiced
			s := 0
			acc := int32(d.phMem[i]) - (((lPhStep >> 7) * 104) << 7)
			for j := 56; j <= 104; j++ {
				t := lMult(ws[s], sa[i])
				s++
				t = lMpyLs(t, cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				acc += lPhStep
			}
			for j := 105; j <= 159; j++ {
				t := lMult(sa[i], cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				acc += lPhStep
			}
			continue
		}

		if cur == 0 && prev == 1 { // voiced => unvoiced
			s := 48
			acc := int32(phMemPrev[i])
			for j := 0; j <= 55; j++ {
				t := lMult(d.saPrev3[i], cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				acc += lPhStepPrev
			}
			for j := 56; j <= 104; j++ {
				t := lMult(ws[s], d.saPrev3[i])
				s--
				t = lMpyLs(t, cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				acc += lPhStepPrev
			}
			continue
		}

		if i >= 7 || freqFlag {
			sAux := 48
			accAux := int32(phMemPrev[i])
			s := 0
			acc := int32(d.phMem[i]) - (((lPhStep >> 7) * 104) << 7)
			for j := 0; j <= 55; j++ {
				t := lMult(d.saPrev3[i], cosFxp(extractH(accAux)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				accAux += lPhStepPrev
			}
			for j := 56; j <= 104; j++ {
				t := lMult(ws[sAux], d.saPrev3[i])
				sAux--
				t = lMpyLs(t, cosFxp(extractH(accAux)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)

				t = lMult(ws[s], sa[i])
				s++
				t = lMpyLs(t, cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)

				accAux += lPhStepPrev
				acc += lPhStep
			}
			for j := 105; j <= 159; j++ {
				t := lMult(sa[i], cosFxp(extractH(acc)))
				t = lShr(t, 1)
				lSnd[j] = lAdd(lSnd[j], t)
				acc += lPhStep
			}
			continue
		}

		lAmpStep := lMpyLs(lShr(lDepositH(sub(sa[i], d.saPrev3[i])), 4+1), cnst0_1Q1_15) // (sa[i] - sa_prev3[i]) / 160
		lAmpAcc := lShr(lDepositH(d.saPrev3[i]), 1)
		lPhStepAux := lMpyLs(lShr(fundFreq-ffPrev, 4+1), cnst0_1Q1_15) // (fund_freq - fund_freq_prev)/(2*160)
		lPhStepAux = ((lPhStepAux >> 7) * int32(i+1)) << 7
		acc := int32(phMemPrev[i])
		lTmp1 := lMpyLs(lShr(int32(dph[i]), 4), cnst0_1Q1_15) // dph[i] / 160
		for j := int32(0); j < 160; j++ {
			accAux := ((lPhStepAux >> 9) * j) << 9
			accAux = ((accAux >> 9) * j) << 9
			t := lMpyLs(lAmpAcc, cosFxp(extractH(acc+accAux)))
			lSnd[j] = lAdd(lSnd[j], t)
			lAmpAcc = lAdd(lAmpAcc, lAmpStep)
			acc += lPhStepPrev
			acc += lTmp1
		}
	}

	for i := range snd {
		snd[i] = extractH(lSnd[i])
	}

	vZap(d.vuDsnPrev[:])
	copy(d.vuDsnPrev[:numHarms], p.vUvDsn[:numHarms])
	copy(d.saPrev3[:numHarms], p.sa[:numHarms])
	d.numHarmsPrev3 = numHarms
	d.fundFreqPrev = fundFreq
}

// uvSyntInit is imbe_vocoder::uv_synt_init (fft_init is a package table).
func (d *reference) uvSyntInit() {
	vZap(d.uvMem[:])
}

// uvSynt synthesises the unvoiced component (imbe_vocoder::uv_synt).
func (d *reference) uvSynt(p *imbeParam, snd *[frameLen]int16) {
	uw := &d.uw // Cmplx16 Uw[FFTLENGTH], interleaved
	*uw = [2 * fftLength]int16{}

	fundFreq := p.fundFreq
	fundFreq2 := lShr(fundFreq, 1)
	accA := lSub(fundFreq, fundFreq2)
	accB := lAdd(fundFreq, fundFreq2)

	for i := int16(0); i < p.numHarms; i++ {
		indexA := bandIndex(extractH(accA))
		indexB := bandIndex(extractH(accB))
		indexAux := 256 - indexA
		sa := shl(p.sa[i], 3)

		if p.vUvDsn[i] != 0 {
			for ; indexA < indexB; indexA, indexAux = indexA+1, indexAux-1 {
				uw[2*int(indexA)], uw[2*int(indexA)+1] = 0, 0
				uw[2*int(indexAux)], uw[2*int(indexAux)+1] = 0, 0
			}
		} else {
			for ; indexA < indexB; indexA, indexAux = indexA+1, indexAux-1 {
				re := mult(sa, d.randGen())
				im := mult(sa, d.randGen())
				uw[2*int(indexA)], uw[2*int(indexA)+1] = re, im
				uw[2*int(indexAux)], uw[2*int(indexAux)+1] = re, negate(im)
			}
		}

		accA = lAdd(accA, fundFreq)
		accB = lAdd(accB, fundFreq)
	}

	fft(uw[:], fftLength, -1)

	copy(snd[:105], d.uvMem[:])

	indexAux := 73
	for i := 105; i < frameLen; i++ {
		snd[i] = shl(uw[2*indexAux], 3)
		indexAux++
	}

	// Weighted Overlap Add Algorithm
	indexAux = 24
	ia, ib := 0, 48
	for i := 56; i < 105; i++ {
		snd[i] = extractH(lAdd(lMult(snd[i], ws[ib]), lMult(shl(uw[2*indexAux], 3), ws[ia])))
		indexAux++
		ia++
		ib--
	}

	indexAux = 128
	for i := 0; i < 105; i++ {
		d.uvMem[i] = shl(uw[2*indexAux], 3)
		indexAux++
	}
}
