// SPDX-License-Identifier: GPL-3.0-or-later

package ysf

import "github.com/w1jar/nodespot/internal/dv/dmr"

// ---- V/D mode 1 ----
//
// Each 18-byte payload block of a V/D mode 1 communications frame is a
// 9-byte data channel (DCH) slice followed by a 9-byte voice channel (VCH).
// The five DCH slices are one 20-byte word coded like CSD1; a VCH is an
// AMBE+2 frame with the FEC and interleave of a DMR voice frame (MMDVMHost
// CYSFPayload::processVDMode1Data and processVDMode1Audio,
// CAMBEFEC::regenerateYSFDN). The vocoder bits are those of V/D mode 2, so
// the voice goes from one mode to the other without transcoding.

const vd1Half = 9 // bytes of DCH, and of VCH, in a payload block

// ReadVD1VCH extracts the AMBE frame (vocoder layout) from VCH j (0..4) of a
// V/D mode 1 frame. errs counts the bit errors the FEC corrected; a frame
// with too many comes back as silence (dmr.DecodeAMBE).
func ReadVD1VCH(frame []byte, j int) (a [AMBELen]byte, errs int) {
	var c dmr.AMBE72
	copy(c[:], frame[PayloadOff+j*2*vd1Half+vd1Half:])
	v, errs := dmr.DecodeAMBE(c)
	return [AMBELen]byte(v), errs
}

// WriteVD1VCH writes AMBE frame a (vocoder layout) into VCH j (0..4) of a
// V/D mode 1 frame.
func WriteVD1VCH(frame []byte, j int, a [AMBELen]byte) {
	c := dmr.EncodeAMBE(dmr.AMBE(a))
	copy(frame[PayloadOff+j*2*vd1Half+vd1Half:], c[:])
}

// ReadVD1DCH decodes the V/D mode 1 data channel word. Which word is in
// which frame depends on FN: 0 destination + source, 1 downlink + uplink,
// 2 Rem1..Rem4, then data.
func ReadVD1DCH(frame []byte) (dt [20]byte, ok bool) {
	var c [5 * vd1Half]byte
	for i := 0; i < 5; i++ {
		copy(c[i*vd1Half:(i+1)*vd1Half], frame[PayloadOff+i*2*vd1Half:])
	}
	return decodeCSD(c[:])
}

// WriteVD1DCH writes the V/D mode 1 data channel word.
func WriteVD1DCH(frame []byte, dt [20]byte) {
	var c [5 * vd1Half]byte
	encodeCSD(&dt, c[:])
	for i := 0; i < 5; i++ {
		copy(frame[PayloadOff+i*2*vd1Half:], c[i*vd1Half:(i+1)*vd1Half])
	}
}
