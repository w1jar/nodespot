// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

import "math"

// gainUnitsPerDb is one decibel in units of gainQntTbl: log2 of the
// amplitude in Q5.11.
const gainUnitsPerDb = 2048 / 6.020599913

// GainLevel is the loudness of one IMBE frame read from its gain index,
// without decoding: the mean log amplitude of its harmonics plus half the log
// of their number, in dB. That is what the gain field of an AMBE+2 frame
// carries, so the levels are on the scale of dmr.GainMeter (its
// SpeechFloorDb and the leveler's gap apply). ok is false for a frame with an
// invalid pitch, which has no level of its own.
func GainLevel(frame [11]byte) (db float64, ok bool) {
	v := UnpackVectors(&frame)
	if b0 := v[0]>>4&0xFC | v[7]>>1&3; b0 > 207 {
		return 0, false
	}
	var p imbeParam
	fv := v.Int16()
	decodeFrameVector(&p, &fv)
	return float64(gainQntTbl[p.bVec[2]])/gainUnitsPerDb + 10*math.Log10(float64(p.numHarms)), true
}

// ShiftGain changes the level of one IMBE frame by db decibels (negative is
// quieter) and leaves the rest of it alone, without decoding the audio. Only
// the 6-bit gain index b2 is rewritten. The decoder takes a frame's mean log
// amplitude from that index alone (saDecode subtracts the mean of its
// prediction from the frame before), so each frame can be shifted on its
// own. The table's steps are about 1 dB (up to 3.4 dB at the loud end), and
// its ends limit the shift. A shift of 0 or NaN and a frame with an invalid
// pitch (the decoder repeats the frame before) come back unchanged.
func ShiftGain(frame [11]byte, db float64) [11]byte {
	if db == 0 || math.IsNaN(db) {
		return frame
	}
	v := UnpackVectors(&frame)
	b0 := v[0]>>4&0xFC | v[7]>>1&3
	if b0 > 207 {
		return frame
	}
	// where decodeFrameVector reads b2: three bits in u0, two after the
	// voicing decisions at the start of u4..u6, one in u7
	var p imbeParam
	fv := v.Int16()
	decodeFrameVector(&p, &fv)
	want := float64(gainQntTbl[p.bVec[2]]) + db*gainUnitsPerDb
	best := 0
	for i, g := range gainQntTbl {
		if math.Abs(float64(g)-want) < math.Abs(float64(gainQntTbl[best])-want) {
			best = i
		}
	}
	b2 := uint16(best)
	v[0] = v[0]&^0x38 | b2&0x38
	v[7] = v[7]&^0x08 | b2&1<<3
	for i := 0; i < 2; i++ {
		n := int(p.numBands) + i // of the 33 bits of u4..u6, first bit highest
		mask := uint16(1) << (10 - n%11)
		v[4+n/11] &^= mask
		if b2>>(2-i)&1 != 0 {
			v[4+n/11] |= mask
		}
	}
	return PackVectors(v)
}
