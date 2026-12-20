// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// Reflector packets. A client callsign is "N0CALL B" (RepeaterCallsign): the
// callsign in the first 7 places and its module in the 8th. xlxd reads a
// callsign the same way, so it sees the base callsign in every packet.

// linkPacket is the DExtra link and unlink packet and the head of the DCS
// one: the callsign (7 places, a space), the client's module, the
// reflector's module (a space to unlink) and a zero.
func linkPacket(n int, client string, reflMod byte) []byte {
	b := make([]byte, n)
	copy(b[0:8], Pad(client[:CallsignLen-1], CallsignLen))
	b[8] = client[CallsignLen-1]
	b[9] = reflMod
	b[10] = 0
	return b
}

// DExtraLink asks for module t.Module of the reflector.
func DExtraLink(client string, t Target) []byte { return linkPacket(11, client, t.Module) }

// DExtraUnlink ends the link.
func DExtraUnlink(client string) []byte { return linkPacket(11, client, ' ') }

// DExtraPoll is the keepalive: the client callsign and a zero.
func DExtraPoll(client string) []byte {
	b := make([]byte, 9)
	copy(b, Pad(client, CallsignLen))
	return b
}

// dcsHTML identifies the client on the reflector's dashboard.
const dcsHTML = `<table border="0" width="95%"><tr><td width="4%"></td><td width="96%"><font size="2"><b>DCS</b> nodespot</font></td></tr></table>`

// DCSLink asks for module t.Module of a DCS reflector: the DExtra head,
// the reflector name and an HTML snippet, 519 bytes.
func DCSLink(client string, t Target) []byte {
	b := linkPacket(519, client, t.Module)
	copy(b[11:19], Pad(t.Reflector, CallsignLen))
	copy(b[19:], dcsHTML)
	return b
}

// DCSUnlink ends a DCS link: the DExtra head and the reflector name, 19
// bytes. (xlxd also takes the 11-byte DExtra form.)
func DCSUnlink(client string, t Target) []byte {
	b := linkPacket(19, client, ' ')
	copy(b[11:19], Pad(t.Reflector, CallsignLen))
	return b
}

// DCSPoll is the DCS keepalive: the client callsign, a zero and the
// reflector with its module, 17 bytes.
func DCSPoll(client string, t Target) []byte {
	b := make([]byte, 17)
	copy(b[0:8], Pad(client, CallsignLen))
	copy(b[9:17], t.Callsign())
	return b
}

// Reply is the answer to a link request.
type Reply int

const (
	NoReply Reply = iota
	ACK
	NAK
)

// LinkReply reads a 14-byte link answer (DExtra and DCS): the request's
// first 10 bytes and "ACK" or "NAK". Byte 9 is the reflector module the
// answer is for; a space answers an unlink (xlxd's DCS answers one with
// a NAK).
func LinkReply(p []byte) Reply {
	if len(p) != 14 {
		return NoReply
	}
	switch string(p[10:13]) {
	case "ACK":
		return ACK
	case "NAK":
		return NAK
	}
	return NoReply
}

// UnlinkFor is true when p is an 11-byte unlink (DExtra's, the reflector
// module a space; xlxd takes and sends it on DCS too) that drops client
// ("N0CALL B") from reflector t. It names the client with its module (the
// client's own unlink echoed), or the reflector with its module or a space,
// or no one: xlxd's ten spaces and a zero, which it sends only to the
// client it drops. One that names another client is not for this one.
func UnlinkFor(p []byte, client string, t Target) bool {
	if len(p) != 11 || p[9] != ' ' || len(client) != CallsignLen {
		return false
	}
	switch {
	case string(p[:10]) == "          ":
		return true
	case For(p, client):
		return true
	case Trim(string(p[:CallsignLen])) == t.Reflector:
		return p[CallsignLen] == t.Module || p[CallsignLen] == ' '
	}
	return false
}

// DCSDisconnectFor is true when p is a 19-byte DCS disconnect that drops
// client ("N0CALL B") from reflector t. Both its ends are checked: the
// client the packet is for and the reflector it comes from. Three layouts
// are known:
//
//	xlxd           the client and its module, a zero, the reflector
//	               (7 places), a space and a zero
//	DCS unlink     the client head of DCSUnlink, the reflector at 11 (an
//	               unlink echoed back)
//	reflector head the reflector with its module ("DCS001 C"), a space, a
//	               zero, the client's callsign at 11 (7 places, no module)
func DCSDisconnectFor(p []byte, client string, t Target) bool {
	if len(p) != 19 || len(client) != CallsignLen {
		return false
	}
	switch {
	case For(p, client):
		return Trim(string(p[10:17])) == t.Reflector || Trim(string(p[11:18])) == t.Reflector
	case For(p, t.Callsign()):
		return Trim(string(p[11:18])) == Trim(client[:CallsignLen-1])
	}
	return false
}

// For is true when p starts with the link head of call ("N0CALL B" or a
// reflector's "DCS001 C"): the callsign, padded with spaces or zeros, then
// the module. A reflector's answer to a link or an unlink starts with the
// client's.
func For(p []byte, call string) bool {
	if len(p) <= CallsignLen || len(call) != CallsignLen {
		return false
	}
	return Trim(string(p[:CallsignLen])) == Trim(call[:CallsignLen-1]) && p[CallsignLen] == call[CallsignLen-1]
}

// ---- DSVT (DExtra voice) ----

var dsvt = []byte("DSVT")

// LastFlag marks the last packet of a stream in its sequence byte.
const LastFlag = 0x40

// DSVTHeader is the 56-byte packet that opens a DExtra stream.
func DSVTHeader(stream uint16, h Header) []byte {
	b := make([]byte, 56)
	copy(b, dsvt)
	b[4] = 0x10
	b[8], b[9], b[10], b[11] = 0x20, 0x00, 0x01, 0x02
	binary.LittleEndian.PutUint16(b[12:14], stream)
	b[14] = 0x80
	hb := h.Marshal()
	copy(b[15:], hb[:])
	return b
}

// DSVTData is a 27-byte voice packet; seq is the frame's place in its
// superframe (0 to 20), LastFlag added on the last packet.
func DSVTData(stream uint16, seq byte, frame []byte) []byte {
	b := make([]byte, 27)
	copy(b, dsvt)
	b[4] = 0x20
	b[8], b[9], b[10], b[11] = 0x20, 0x00, 0x01, 0x02
	binary.LittleEndian.PutUint16(b[12:14], stream)
	b[14] = seq
	copy(b[15:27], frame)
	return b
}

// DSVTLast is the packet that ends a stream.
func DSVTLast(stream uint16, seq byte) []byte {
	var f [FrameLen]byte
	copy(f[:], EndAMBE[:])
	copy(f[AMBELen:], EndSlow[:])
	return DSVTData(stream, seq|LastFlag, f[:])
}

// Voice is a decoded voice packet.
type Voice struct {
	Stream uint16
	Seq    byte // 0 to 20
	Last   bool
	Frame  [FrameLen]byte
	// HasHeader is true for a header packet (DSVT) or any DCS packet.
	HasHeader bool
	Header    Header
}

// ParseDSVT decodes a DExtra header or voice packet. ok is false for
// anything else (a header with a bad CRC included).
func ParseDSVT(p []byte) (v Voice, ok bool) {
	if !bytes.HasPrefix(p, dsvt) || len(p) < 15 || p[8] != 0x20 {
		return v, false
	}
	v.Stream = binary.LittleEndian.Uint16(p[12:14])
	switch {
	case len(p) == 56 && p[4] == 0x10:
		h, err := UnmarshalHeader(p[15:56])
		if err != nil {
			return v, false
		}
		v.HasHeader, v.Header = true, h
		return v, true
	case len(p) == 27 && p[4] == 0x20:
		v.Seq, v.Last = p[14]&0x1F, p[14]&LastFlag != 0
		copy(v.Frame[:], p[15:27])
		return v, true
	}
	return v, false
}

// ---- DCS voice ----

var dcsVoice = []byte("0001")

// DCSVoice is a 100-byte DCS voice packet. Each one carries the header
// (without its CRC), the frame and a running count of the stream's frames.
func DCSVoice(h Header, stream uint16, seq byte, frame []byte, count uint32) []byte {
	b := make([]byte, 100)
	copy(b, dcsVoice)
	hb := h.Marshal()
	copy(b[4:43], hb[:39])
	binary.LittleEndian.PutUint16(b[43:45], stream)
	b[45] = seq
	copy(b[46:58], frame)
	b[58], b[59], b[60] = byte(count), byte(count>>8), byte(count>>16)
	b[61] = 0x01
	return b
}

// DCSLast ends a DCS stream.
func DCSLast(h Header, stream uint16, seq byte, count uint32) []byte {
	var f [FrameLen]byte
	copy(f[:], EndAMBE[:])
	copy(f[AMBELen:], EndSlow[:])
	return DCSVoice(h, stream, seq|LastFlag, f[:], count)
}

// ParseDCS decodes a DCS voice packet.
func ParseDCS(p []byte) (v Voice, ok bool) {
	if len(p) != 100 || !bytes.HasPrefix(p, dcsVoice) {
		return v, false
	}
	h, err := UnmarshalHeader(p[4:43])
	if err != nil {
		return v, false
	}
	v.HasHeader, v.Header = true, h
	v.Stream = binary.LittleEndian.Uint16(p[43:45])
	v.Seq, v.Last = p[45]&0x1F, p[45]&LastFlag != 0
	copy(v.Frame[:], p[46:58])
	return v, true
}

// ---- DPlus (REF reflectors) ----
//
// DPlus wraps the DSVT packets in a two-byte head: the packet's length and
// 0x80 (0x3A 0x80 for the 58-byte header, 0x1D 0x80 for a 29-byte frame,
// 0x20 0x80 for the 32-byte end). Linking takes two steps over UDP: the
// client sends the 5-byte connect, the reflector echoes it, the client
// sends its 28-byte login (callsign and a serial) and the reflector answers
// with 8 bytes: "OKRW" (read and write), "OKRO" (receive only), "BUSY" or
// "FAIL". The keepalive is 3 bytes, both ways. The layouts follow
// ircDDBGateway (ConnectData, PollData, HeaderData, AMBEData) and DroidStar.

var (
	dplusConnect = []byte{0x05, 0x00, 0x18, 0x00, 0x01}
	dplusUnlink  = []byte{0x05, 0x00, 0x18, 0x00, 0x00}
	dplusPoll    = []byte{0x03, 0x60, 0x00}
	dplusLogin   = []byte{0x1C, 0xC0, 0x04, 0x00}
	dplusReply   = []byte{0x08, 0xC0, 0x04, 0x00}
)

// DPlusSerial is the serial a login carries (ircDDBGateway's).
const DPlusSerial = "DV019999"

// DPlus login answers.
const (
	DPlusOKRW = "OKRW" // linked, may transmit
	DPlusOKRO = "OKRO" // linked, receive only
	DPlusBusy = "BUSY"
	DPlusFail = "FAIL"
)

// DPlusConnect is the first step of a link: 05 00 18 00 01.
func DPlusConnect() []byte { return append([]byte(nil), dplusConnect...) }

// DPlusUnlink ends a link: 05 00 18 00 00. A reflector answers it with the
// same packet.
func DPlusUnlink() []byte { return append([]byte(nil), dplusUnlink...) }

// DPlusPoll is the keepalive: 03 60 00.
func DPlusPoll() []byte { return append([]byte(nil), dplusPoll...) }

// IsDPlusConnect is true for the connect packet (a reflector's echo of it).
func IsDPlusConnect(p []byte) bool { return bytes.Equal(p, dplusConnect) }

// IsDPlusUnlink is true for the unlink packet.
func IsDPlusUnlink(p []byte) bool { return bytes.Equal(p, dplusUnlink) }

// IsDPlusPoll is true for the keepalive.
func IsDPlusPoll(p []byte) bool { return bytes.Equal(p, dplusPoll) }

// DPlusLogin is the second step of a link, 28 bytes: 1C C0 04 00, the
// callsign (no module) padded with zeros to 16 bytes, and the serial.
func DPlusLogin(callsign string) []byte {
	b := make([]byte, 28)
	copy(b, dplusLogin)
	copy(b[4:20], Trim(Pad(callsign, CallsignLen-1)))
	copy(b[20:28], DPlusSerial)
	return b
}

// DPlusLoginReply reads the answer to a login: 08 C0 04 00 and four
// letters ("OKRW", "OKRO", "BUSY", "FAIL" or anything else the reflector
// says). ok is false when p is not one.
func DPlusLoginReply(p []byte) (reply string, ok bool) {
	if len(p) != 8 || !bytes.HasPrefix(p, dplusReply) {
		return "", false
	}
	return string(p[4:8]), true
}

// DPlusHeader is the 58-byte packet that opens a stream: 3A 80 and the
// DSVT header.
func DPlusHeader(stream uint16, h Header) []byte {
	return append([]byte{0x3A, 0x80}, DSVTHeader(stream, h)...)
}

// DPlusData is a 29-byte voice packet: 1D 80 and the DSVT frame.
func DPlusData(stream uint16, seq byte, frame []byte) []byte {
	return append([]byte{0x1D, 0x80}, DSVTData(stream, seq, frame)...)
}

// dplusEnd is ircDDBGateway's end pattern, after a silent frame.
var dplusEnd = []byte{0x55, 0x55, 0x55, 0x55, 0xC8, 0x7A}

// DPlusLast ends a stream, 32 bytes as ircDDBGateway sends it: 20 80, the
// DSVT head with the last flag, a silent AMBE frame and the end pattern.
func DPlusLast(stream uint16, seq byte) []byte {
	b := make([]byte, 32)
	copy(b, []byte{0x20, 0x80})
	copy(b[2:], DSVTData(stream, seq|LastFlag, nil)[:17-2])
	copy(b[17:26], NullAMBE[:])
	copy(b[26:32], dplusEnd)
	return b
}

// ParseDPlus decodes a DPlus header, voice or end packet. The header's CRC
// is not checked: DPlus senders do not always fill it in (ircDDBGateway
// does not check it either). An end packet is 32 bytes as ircDDBGateway
// and DroidStar send it or 29 bytes as xlxd does, and so is any frame with
// the last flag.
func ParseDPlus(p []byte) (v Voice, ok bool) {
	if len(p) < 17 || p[1] != 0x80 || !bytes.Equal(p[2:6], dsvt) || p[10] != 0x20 {
		return v, false
	}
	v.Stream = binary.LittleEndian.Uint16(p[14:16])
	switch {
	case len(p) == 58 && p[0] == 0x3A && p[6] == 0x10:
		h, err := UnmarshalHeader(p[17:58])
		if err != nil && !errors.Is(err, ErrHeaderCRC) {
			return v, false
		}
		v.HasHeader, v.Header = true, h
		return v, true
	case len(p) == 29 && p[0] == 0x1D && p[6] == 0x20:
		v.Seq, v.Last = p[16]&0x1F, p[16]&LastFlag != 0
		copy(v.Frame[:], p[17:29])
		return v, true
	case (len(p) == 32 || len(p) == 29) && p[0] == 0x20:
		v.Seq, v.Last = p[16]&0x1F, true
		return v, true
	}
	return v, false
}
