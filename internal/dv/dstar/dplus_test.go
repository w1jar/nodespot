// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"testing"
)

// The fixtures are written out byte by byte from the DPlus layouts
// (ircDDBGateway's ConnectData, PollData, HeaderData and AMBEData), not
// made with the encoders, so a mistake shared by encoder and decoder
// cannot hide. The header's CRC was worked out apart from CRC.

var (
	fxDPlusConnect = []byte{0x05, 0x00, 0x18, 0x00, 0x01}
	fxDPlusUnlink  = []byte{0x05, 0x00, 0x18, 0x00, 0x00}
	fxDPlusPoll    = []byte{0x03, 0x60, 0x00}
	// login for N0CALL: 1C C0 04 00, "N0CALL", ten zeros, "DV019999"
	fxDPlusLogin = []byte{
		0x1C, 0xC0, 0x04, 0x00, 'N', '0', 'C', 'A', 'L', 'L', 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 'D', 'V', '0', '1', '9', '9', '9', '9',
	}
	// header, stream 0x1234: RPT2 "REF050 C", RPT1 "N0CALL B", UR CQCQCQ,
	// MY N0CALL, suffix blank
	fxDPlusHeader = []byte{
		0x3A, 0x80, 0x44, 0x53, 0x56, 0x54, 0x10, 0x00, 0x00, 0x00, 0x20, 0x00, 0x01, 0x02, 0x34, 0x12,
		0x80, 0x00, 0x00, 0x00, 0x52, 0x45, 0x46, 0x30, 0x35, 0x30, 0x20, 0x43, 0x4E, 0x30, 0x43, 0x41,
		0x4C, 0x4C, 0x20, 0x42, 0x43, 0x51, 0x43, 0x51, 0x43, 0x51, 0x20, 0x20, 0x4E, 0x30, 0x43, 0x41,
		0x4C, 0x4C, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0xF1, 0xEC,
	}
	// frame 5 of stream 0x1234: AMBE 01..09, slow data 0A 0B 0C
	fxDPlusData = []byte{
		0x1D, 0x80, 0x44, 0x53, 0x56, 0x54, 0x20, 0x00, 0x00, 0x00, 0x20, 0x00, 0x01, 0x02, 0x34, 0x12,
		0x05, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C,
	}
	// end of stream 0x1234 at place 7: the last flag, a silent AMBE frame
	// and the end pattern 55 55 55 55 C8 7A
	fxDPlusEnd = []byte{
		0x20, 0x80, 0x44, 0x53, 0x56, 0x54, 0x20, 0x00, 0x00, 0x00, 0x20, 0x00, 0x01, 0x02, 0x34, 0x12,
		0x47, 0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8, 0x55, 0x55, 0x55, 0x55, 0xC8, 0x7A,
	}
	// xlxd's 29-byte end: 20 80 head, the last flag, its end frame
	fxDPlusEndXLX = []byte{
		0x20, 0x80, 0x44, 0x53, 0x56, 0x54, 0x20, 0x00, 0x00, 0x00, 0x20, 0x00, 0x01, 0x02, 0x34, 0x12,
		0x42, 0x55, 0xC8, 0x7A, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x25, 0x1A, 0xC6,
	}
)

func TestDPlusLinkPackets(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want []byte
	}{
		{"connect", DPlusConnect(), fxDPlusConnect},
		{"unlink", DPlusUnlink(), fxDPlusUnlink},
		{"poll", DPlusPoll(), fxDPlusPoll},
		{"login", DPlusLogin("n0call"), fxDPlusLogin},
		{"login with module", DPlusLogin("N0CALL B"), fxDPlusLogin},
	} {
		if !bytes.Equal(c.got, c.want) {
			t.Errorf("%s:\n got % X\nwant % X", c.name, c.got, c.want)
		}
	}
	if !IsDPlusConnect(fxDPlusConnect) || IsDPlusConnect(fxDPlusUnlink) || IsDPlusConnect(fxDPlusPoll) {
		t.Error("IsDPlusConnect")
	}
	if !IsDPlusUnlink(fxDPlusUnlink) || IsDPlusUnlink(fxDPlusConnect) {
		t.Error("IsDPlusUnlink")
	}
	if !IsDPlusPoll(fxDPlusPoll) || IsDPlusPoll([]byte{0x03, 0x60}) || IsDPlusPoll(fxDPlusConnect) {
		t.Error("IsDPlusPoll")
	}
}

func TestDPlusLoginReply(t *testing.T) {
	for _, w := range []string{"OKRW", "OKRO", "BUSY", "FAIL", "WHAT"} {
		p := append([]byte{0x08, 0xC0, 0x04, 0x00}, w...)
		if r, ok := DPlusLoginReply(p); !ok || r != w {
			t.Errorf("%s: %q %v", w, r, ok)
		}
	}
	for _, p := range [][]byte{
		fxDPlusPoll, fxDPlusConnect,
		{0x08, 0xC0, 0x04, 0x00, 'O', 'K', 'R'},
		{0x08, 0xC0, 0x05, 0x00, 'O', 'K', 'R', 'W'},
		{0x09, 0xC0, 0x04, 0x00, 'O', 'K', 'R', 'W', 0},
	} {
		if _, ok := DPlusLoginReply(p); ok {
			t.Errorf("% X read as a reply", p)
		}
	}
}

func TestDPlusVoicePackets(t *testing.T) {
	h := Header{RPT2: "REF050 C", RPT1: "N0CALL B", UR: CQ, MY: "N0CALL"}
	if got := DPlusHeader(0x1234, h); !bytes.Equal(got, fxDPlusHeader) {
		t.Errorf("header:\n got % X\nwant % X", got, fxDPlusHeader)
	}
	f := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	if got := DPlusData(0x1234, 5, f); !bytes.Equal(got, fxDPlusData) {
		t.Errorf("data:\n got % X\nwant % X", got, fxDPlusData)
	}
	if got := DPlusLast(0x1234, 7); !bytes.Equal(got, fxDPlusEnd) {
		t.Errorf("end:\n got % X\nwant % X", got, fxDPlusEnd)
	}
}

func TestParseDPlus(t *testing.T) {
	v, ok := ParseDPlus(fxDPlusHeader)
	if !ok || !v.HasHeader || v.Stream != 0x1234 || v.Header.RPT2 != "REF050 C" || v.Header.RPT1 != "N0CALL B" || Trim(v.Header.MY) != "N0CALL" {
		t.Fatalf("header: %+v %v", v, ok)
	}
	// a header with a wrong CRC (or none, FF FF) still reads: DPlus
	// senders do not always fill it in
	bad := append([]byte(nil), fxDPlusHeader...)
	bad[56], bad[57] = 0xFF, 0xFF
	if v, ok := ParseDPlus(bad); !ok || !v.HasHeader || v.Header.RPT2 != "REF050 C" {
		t.Fatalf("header without CRC: %+v %v", v, ok)
	}
	v, ok = ParseDPlus(fxDPlusData)
	if !ok || v.HasHeader || v.Last || v.Stream != 0x1234 || v.Seq != 5 || v.Frame != [FrameLen]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		t.Fatalf("data: %+v %v", v, ok)
	}
	for name, p := range map[string][]byte{"end": fxDPlusEnd, "xlxd end": fxDPlusEndXLX} {
		v, ok = ParseDPlus(p)
		if !ok || !v.Last || v.HasHeader || v.Stream != 0x1234 {
			t.Fatalf("%s: %+v %v", name, v, ok)
		}
	}
	last := append([]byte(nil), fxDPlusData...)
	last[16] |= 0x40
	if v, ok := ParseDPlus(last); !ok || !v.Last || v.Seq != 5 {
		t.Fatalf("frame with the last flag: %+v %v", v, ok)
	}

	// what is not a DPlus voice packet
	notDPlus := [][]byte{
		fxDPlusConnect, fxDPlusPoll, fxDPlusLogin,
		fxDPlusHeader[2:],  // a DExtra header
		fxDPlusData[2:],    // a DExtra frame
		fxDPlusHeader[:57], // short
	}
	wrongTag := append([]byte(nil), fxDPlusData...)
	wrongTag[10] = 0x21
	wrongHead := append([]byte(nil), fxDPlusHeader...)
	wrongHead[0] = 0x1D
	notDPlus = append(notDPlus, wrongTag, wrongHead)
	for _, p := range notDPlus {
		if v, ok := ParseDPlus(p); ok {
			t.Errorf("% X read as %+v", p, v)
		}
	}
}

// A DExtra parser never takes a DPlus packet, so DPlus framing does not
// weaken DExtra's checks.
func TestDExtraRejectsDPlus(t *testing.T) {
	for _, p := range [][]byte{fxDPlusHeader, fxDPlusData, fxDPlusEnd} {
		if _, ok := ParseDSVT(p); ok {
			t.Errorf("ParseDSVT took % X", p)
		}
	}
	bad := append([]byte(nil), fxDPlusHeader[2:]...)
	bad[54], bad[55] = 0xFF, 0xFF
	if _, ok := ParseDSVT(bad); ok {
		t.Error("ParseDSVT took a header with a bad CRC")
	}
}
