// Package ambe3000 is a client of a DVSI AMBE-3000 vocoder chip: a USB stick
// (ThumbDV, DV3000U, a DV3000 board on a serial port) or an AMBEserver, which
// carries the same packets over UDP. It implements vocoder.AMBE, so it can
// stand in for the software vocoder.
//
// The chip runs the DMR rate (RATEP 0x0431 0x0754 0x2400 0x0000 0x0000
// 0x6F48, AMBE+2 3600x2450 with FEC) and exchanges 72-bit frames in the DMR
// air-interface form; the client converts them to and from the 49-bit frames
// the node uses (dmr.EncodeAMBE, dmr.DecodeAMBE). For D-Star it switches to
// the D-Star rate (RATEP 0x0130 0x0763 0x4000 0x0000 0x0000 0x0048, AMBE
// 3600x2400 with FEC), whose 72-bit frames are the 9 bytes of a D-Star frame's
// voice as they are, and back to the DMR rate for the next DMR frame.
//
// One chip channel has one encoder and one decoder, each keeping state from
// frame to frame: it can encode one stream and decode one stream at a time.
// The client lets one encode and one decode be in flight at once.
package ambe3000

import (
	"errors"
	"fmt"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// Packet framing (AMBE-3000R manual, packet format): a start byte, the
// length of what follows the 4-byte header (big endian), the packet type,
// then fields. The client ends every packet with a parity field, which the
// chip accepts whether or not its parity mode is on.
const (
	startByte = 0x61
	hdrLen    = 4

	typeControl = 0x00
	typeChannel = 0x01 // channel (AMBE) data: to decode, or an encode's answer
	typeSpeech  = 0x02 // speech samples: to encode, or a decode's answer

	fieldChanD   = 0x01 // CHAND: bit count, then the bits MSB first
	fieldSpchD   = 0x00 // SPCHD: sample count, then 16-bit big-endian samples
	fieldRateP   = 0x0A
	fieldProdID  = 0x30
	fieldVersion = 0x31
	fieldReset   = 0x33
	fieldReady   = 0x39
	fieldParity  = 0x2F

	// maxPayload bounds a packet's length field: a speech packet, the
	// longest one the chip sends, is 324 bytes with its parity field. A
	// header with a longer length or an unknown type is noise on the line.
	maxPayload = 400

	bits72 = 72
)

// rateDMR is RATEP's payload for DMR: AMBE+2, 2450 bps voice, 1150 bps FEC.
var rateDMR = []byte{0x04, 0x31, 0x07, 0x54, 0x24, 0x00, 0x00, 0x00, 0x00, 0x00, 0x6F, 0x48}

// rateDStar is RATEP's payload for D-Star: AMBE, 2400 bps voice, 1200 bps
// FEC, as DV3000 programs use it (not yet tried on a real chip here).
var rateDStar = []byte{0x01, 0x30, 0x07, 0x63, 0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x48}

// rate is the chip's rate: what its 72-bit frames are.
type rate int32

const (
	rateIsDMR rate = iota // set up at every open
	rateIsDStar
)

func (r rate) payload() []byte {
	if r == rateIsDStar {
		return rateDStar
	}
	return rateDMR
}

func (r rate) String() string {
	if r == rateIsDStar {
		return "D-Star"
	}
	return "DMR"
}

var errBadPacket = errors.New("ambe3000: bad packet")

// packet builds a packet of type typ with the fields in body and a parity
// field: the XOR of every byte after the start byte up to the parity field's
// ID.
func packet(typ byte, body ...byte) []byte {
	n := len(body) + 2
	p := make([]byte, 0, hdrLen+n)
	p = append(p, startByte, byte(n>>8), byte(n), typ)
	p = append(p, body...)
	p = append(p, fieldParity)
	var x byte
	for _, b := range p[1:] {
		x ^= b
	}
	return append(p, x)
}

func controlPacket(body ...byte) []byte { return packet(typeControl, body...) }

// speechPacket is an encode request: 160 samples, big endian.
func speechPacket(pcm *[vocoder.PCMSamples]int16) []byte {
	body := make([]byte, 2+2*vocoder.PCMSamples)
	body[0], body[1] = fieldSpchD, vocoder.PCMSamples
	for i, s := range pcm {
		body[2+2*i] = byte(uint16(s) >> 8)
		body[3+2*i] = byte(s)
	}
	return packet(typeSpeech, body...)
}

// channelPacket is a decode request: one 72-bit frame (DMR or D-Star).
func channelPacket(f *[9]byte) []byte {
	body := append([]byte{fieldChanD, bits72}, f[:]...)
	return packet(typeChannel, body...)
}

// payload is a packet's fields without a trailing parity field. A packet
// with a parity field whose parity is wrong is refused.
func payload(p []byte) ([]byte, error) {
	if len(p) < hdrLen {
		return nil, errBadPacket
	}
	body := p[hdrLen:]
	if n := len(body); n >= 2 && body[n-2] == fieldParity {
		var x byte
		for _, b := range p[1 : len(p)-1] {
			x ^= b
		}
		if x == body[n-1] {
			return body[:n-2], nil
		}
	}
	// No parity field (parity mode off), or the last two bytes only look
	// like one: the field parsers check the lengths they need.
	return body, nil
}

// parseSpeech is the 160 samples of a decode's answer.
func parseSpeech(p []byte) ([vocoder.PCMSamples]int16, error) {
	var pcm [vocoder.PCMSamples]int16
	b, err := payload(p)
	if err != nil {
		return pcm, err
	}
	if len(b) < 2+2*vocoder.PCMSamples || b[0] != fieldSpchD || b[1] != vocoder.PCMSamples {
		return pcm, fmt.Errorf("%w: speech field %x", errBadPacket, head(b))
	}
	for i := range pcm {
		pcm[i] = int16(uint16(b[2+2*i])<<8 | uint16(b[3+2*i]))
	}
	return pcm, nil
}

// parseChannel is the 72-bit frame of an encode's answer.
func parseChannel(p []byte) ([9]byte, error) {
	var f [9]byte
	b, err := payload(p)
	if err != nil {
		return f, err
	}
	if len(b) < 2+9 || b[0] != fieldChanD || b[1] != bits72 {
		return f, fmt.Errorf("%w: channel field %x", errBadPacket, head(b))
	}
	copy(f[:], b[2:11])
	return f, nil
}

func head(b []byte) []byte {
	if len(b) > 4 {
		return b[:4]
	}
	return b
}

// splitter cuts a byte stream (a serial port) into packets, skipping bytes
// until a start byte.
type splitter struct{ buf []byte }

// feed adds b and returns the whole packets now in the buffer.
func (s *splitter) feed(b []byte) [][]byte {
	s.buf = append(s.buf, b...)
	var out [][]byte
	for {
		i := 0
		for i < len(s.buf) && s.buf[i] != startByte {
			i++
		}
		s.buf = s.buf[i:]
		if len(s.buf) < hdrLen {
			return out
		}
		n := int(s.buf[1])<<8 | int(s.buf[2])
		if n == 0 || n > maxPayload || s.buf[3] > typeSpeech {
			s.buf = s.buf[1:] // not a packet start: look further
			continue
		}
		if len(s.buf) < hdrLen+n {
			return out
		}
		out = append(out, append([]byte(nil), s.buf[:hdrLen+n]...))
		s.buf = s.buf[hdrLen+n:]
	}
}
