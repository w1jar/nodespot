// SPDX-License-Identifier: GPL-3.0-or-later

// Package dstar holds the D-Star air and network formats nodespot needs to
// pass D-Star calls between an MMDVM modem and a reflector, without a
// vocoder: the 41-byte radio header with its CRC, the 12-byte voice frame
// (9 bytes of AMBE, 3 of slow data), and the DExtra (XRF) and DCS reflector
// packets.
//
// None of it has been tried against a radio or a reflector yet. The layouts
// follow MMDVMHost (DStarDefines.h, DStarHeader.cpp, Modem.cpp) for the air
// side and xlxd and ircDDBGateway for the reflector protocols.
package dstar

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Sizes.
const (
	HeaderLen   = 41 // flags (3), RPT2, RPT1, UR, MY (8 each), suffix (4), CRC (2)
	FrameLen    = 12 // one 20 ms voice frame: AMBE then slow data
	AMBELen     = 9
	SlowLen     = 3
	SuperFrame  = 21 // frames from one sync to the next
	CallsignLen = 8
	SuffixLen   = 4
)

// Header flag bits (byte 0 of the flags).
const (
	FlagData        = 0x80
	FlagRepeater    = 0x40
	FlagInterrupted = 0x20
	FlagControl     = 0x10
	FlagUrgent      = 0x08
)

var (
	// Sync is the slow data of frame 0 of every superframe.
	Sync = [SlowLen]byte{0x55, 0x2D, 0x16}
	// NullAMBE is a silent AMBE frame.
	NullAMBE = [AMBELen]byte{0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8}
	// NullSlow is filler slow data, already scrambled.
	NullSlow = [SlowLen]byte{0x16, 0x29, 0xF5}
	// EndAMBE and EndSlow make the last packet of a network stream.
	EndAMBE = [AMBELen]byte{0x55, 0xC8, 0x7A}
	EndSlow = [SlowLen]byte{0x25, 0x1A, 0xC6}
	// Scrambler is XORed over each 3 bytes of slow data.
	Scrambler = [SlowLen]byte{0x70, 0x4F, 0x93}
)

// CQ is the UR field of a call to everyone.
const CQ = "CQCQCQ  "

// CRC is the CCITT (X.25) CRC D-Star uses for the header: initial 0xFFFF,
// reflected polynomial 0x8408, inverted result. It is stored low byte first.
func CRC(b []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, c := range b {
		crc ^= uint16(c)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// Header is the D-Star radio header. The callsign fields hold 8 characters
// (the suffix 4) as on the air, space padded; Marshal pads or cuts others.
type Header struct {
	Flags  [3]byte
	RPT2   string
	RPT1   string
	UR     string
	MY     string
	Suffix string
}

// ErrHeaderCRC: the header's CRC does not match. The header is still decoded.
var ErrHeaderCRC = errors.New("dstar: header CRC mismatch")

// Pad upper-cases s and pads it with spaces to n characters, or cuts it.
func Pad(s string, n int) string {
	s = strings.ToUpper(s)
	if len(s) >= n {
		return s[:n]
	}
	return s + strings.Repeat(" ", n-len(s))
}

// Trim removes the padding of a callsign field.
func Trim(s string) string { return strings.TrimRight(s, " \x00") }

// Marshal encodes h with its CRC.
func (h Header) Marshal() [HeaderLen]byte {
	var b [HeaderLen]byte
	copy(b[0:3], h.Flags[:])
	copy(b[3:11], Pad(h.RPT2, CallsignLen))
	copy(b[11:19], Pad(h.RPT1, CallsignLen))
	copy(b[19:27], Pad(h.UR, CallsignLen))
	copy(b[27:35], Pad(h.MY, CallsignLen))
	copy(b[35:39], Pad(h.Suffix, SuffixLen))
	c := CRC(b[:39])
	b[39], b[40] = byte(c), byte(c>>8)
	return b
}

// UnmarshalHeader decodes a 41-byte header (a 39-byte one, as DCS carries
// it, has no CRC to check).
func UnmarshalHeader(b []byte) (Header, error) {
	var h Header
	if len(b) != HeaderLen && len(b) != HeaderLen-2 {
		return h, fmt.Errorf("dstar: header of %d bytes", len(b))
	}
	copy(h.Flags[:], b[0:3])
	h.RPT2 = string(b[3:11])
	h.RPT1 = string(b[11:19])
	h.UR = string(b[19:27])
	h.MY = string(b[27:35])
	h.Suffix = string(b[35:39])
	if len(b) == HeaderLen {
		if c := CRC(b[:39]); byte(c) != b[39] || byte(c>>8) != b[40] {
			return h, ErrHeaderCRC
		}
	}
	return h, nil
}

// Repeater is true when the header is for a repeater (or hotspot).
func (h Header) Repeater() bool { return h.Flags[0]&FlagRepeater != 0 }

// Data is true for a data (not voice) transmission.
func (h Header) Data() bool { return h.Flags[0]&FlagData != 0 }

// ValidModule is true for a module letter A to Z.
func ValidModule(m byte) bool { return m >= 'A' && m <= 'Z' }

// ErrCallsign: the node callsign cannot be used on D-Star.
var ErrCallsign = errors.New("dstar: callsign must be 1 to 7 letters and digits")

var reCall = regexp.MustCompile(`^[A-Z0-9]{1,7}$`)

// RepeaterCallsign is a callsign with a module in the last place, the form
// of RPT1 and RPT2 and of the reflector links: "N0CALL B".
func RepeaterCallsign(base string, module byte) (string, error) {
	base = strings.ToUpper(strings.TrimSpace(base))
	if !reCall.MatchString(base) {
		return "", fmt.Errorf("%w: %q", ErrCallsign, base)
	}
	if !ValidModule(module) {
		return "", fmt.Errorf("dstar: module %q is not A to Z", module)
	}
	return Pad(base, CallsignLen-1) + string(module), nil
}

// IsSync is true when a frame's slow data is the sync pattern.
func IsSync(frame []byte) bool {
	return len(frame) == FrameLen && frame[9] == Sync[0] && frame[10] == Sync[1] && frame[11] == Sync[2]
}

// NullFrame is a silent frame for position i of a superframe: sync slow data
// at i%21 == 0, filler otherwise.
func NullFrame(i int) [FrameLen]byte {
	var f [FrameLen]byte
	copy(f[:], NullAMBE[:])
	if i%SuperFrame == 0 {
		copy(f[AMBELen:], Sync[:])
	} else {
		copy(f[AMBELen:], NullSlow[:])
	}
	return f
}

// SetSync makes f's slow data the sync pattern when i is frame 0 of a
// superframe. Senders that lost track of the superframe (a dropped packet)
// keep a radio in step with it.
func SetSync(f []byte, i int) {
	if len(f) == FrameLen && i%SuperFrame == 0 {
		copy(f[AMBELen:], Sync[:])
	}
}
