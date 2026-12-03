// Package xmode carries a call between DMR and YSF or NXDN with no vocoder:
// all three use the same AMBE+2 voice codec, and only the air framing of a
// frame and the call header differ.
//
// Inside nodespot every network and the MMDVM modem already exchange the
// 49-bit AMBE+2 frame in the vocoder layout (dmr.AMBE), so a call crosses
// modes by passing those frames through unchanged and mapping the header
// (Header). The air-format repacks below are the same step done on the
// frames a radio sends: DMR's 72-bit Golay-coded frame, YSF V/D mode 2's
// repeated, whitened VCH, and NXDN's two frames per 14-byte half. They reuse
// the dmr, ysf and nxdn packages' own coders, so the bit order is the one
// those packages are tested against; a frame DMR's FEC cannot correct
// becomes AMBE+2 silence, as the usual hotspot software does.
package xmode

import (
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/ysf"
)

// DMRToYSF writes the DMR air frame d into VCH j (0 to 4) of the YSF V/D
// mode 2 frame and returns the bit errors DMR's FEC corrected.
func DMRToYSF(frame []byte, j int, d dmr.AMBE72) (errs int) {
	a, errs := dmr.DecodeAMBE(d)
	ysf.WriteVCH(frame, j, a)
	return errs
}

// YSFToDMR reads VCH j of the YSF V/D mode 2 frame as a DMR air frame and
// returns the repetition errors YSF's FEC corrected.
func YSFToDMR(frame []byte, j int) (dmr.AMBE72, int) {
	a, errs := ysf.ReadVCH(frame, j)
	return dmr.EncodeAMBE(a), errs
}

// DMRToNXDN packs two DMR air frames into one 14-byte NXDN half and returns
// the bit errors DMR's FEC corrected.
func DMRToNXDN(a, b dmr.AMBE72) (half [14]byte, errs int) {
	fa, ea := dmr.DecodeAMBE(a)
	fb, eb := dmr.DecodeAMBE(b)
	return nxdn.PackFrames(fa, fb), ea + eb
}

// NXDNToDMR unpacks a 14-byte NXDN half into two DMR air frames.
func NXDNToDMR(half []byte) (a, b dmr.AMBE72) {
	fa, fb := nxdn.UnpackFrames(half)
	return dmr.EncodeAMBE(fa), dmr.EncodeAMBE(fb)
}

// ToReflector is the header of a DMR call from RF passed to a YSF or NXDN
// reflector. call is the caller's callsign (from the DMR ID list), or ""
// to send the node's own. The source ID is left for the network to fill in
// (YSF has none; an NXDN ID is 16 bits and the node's own NXDN ID is used),
// and the talkgroup is the reflector's: the reflector network sets it.
func ToReflector(h network.CallHeader, call string) network.CallHeader {
	return network.CallHeader{Call: h.Call, Src: call}
}

// FromReflector is the header of a YSF or NXDN reflector call passed to a
// DMR radio. id is the caller's DMR ID (looked up from the callsign) or the
// station's when the caller has none; tg is the talkgroup the radio linked
// the reflector with; slot is the radio slot. It is always a group call.
func FromReflector(h network.CallHeader, id, tg uint32, slot int) network.CallHeader {
	return network.CallHeader{Call: h.Call, Src: h.Src, SrcID: id, TG: tg, Slot: slot, OrigID: h.SrcID}
}
