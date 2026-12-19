// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"encoding/binary"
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
