// Package emu is a stand-in for an AMBE-3000 chip, for tests and for trying
// the node without one: it speaks the chip's packet protocol over UDP (as an
// AMBEserver) or over a byte stream (as a USB stick on a serial port). It
// does no real voice coding: an encode answers a frame made from the
// samples, a decode answers samples made from the frame's bits, so a test
// can check what went through.
package emu

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
)

// Chip is the emulated chip's state.
type Chip struct {
	// Silent, when set, makes the chip answer nothing (a hung chip).
	Silent atomic.Bool
	// NoParity, when set, makes the chip's answers carry no parity field
	// (parity mode off).
	NoParity atomic.Bool
	// Delay, when set, holds the answers to frames this long (ServeUDP
	// only): a slow chip.
	Delay atomic.Int64
	// RefuseRate, when set, makes the chip refuse the DMR rate (a chip
	// whose firmware has no such rate).
	RefuseRate atomic.Bool
	// Drop, when set, is how many answers to frames are lost (ServeUDP
	// only): a lost datagram each.
	Drop atomic.Int64

	mu    sync.Mutex
	rated bool
	// Resets, Encodes and Decodes count what the chip was asked.
	Resets, Encodes, Decodes atomic.Int64
}

// FrameFor is the 49-bit frame the emulator's encode gives for pcm: its
// first samples' low bytes.
func FrameFor(pcm []int16) dmr.AMBE {
	var f dmr.AMBE
	for i := range f {
		f[i] = byte(pcm[i])
	}
	f[6] &= 0x80
	return f
}

// PCMFor is the samples the emulator's decode gives for the 49-bit frame f:
// sample i is f[i%7].
func PCMFor(f dmr.AMBE) [160]int16 {
	var pcm [160]int16
	for i := range pcm {
		pcm[i] = int16(f[i%7])
	}
	return pcm
}

// Handle answers one packet.
func (c *Chip) Handle(p []byte) []byte {
	if c.Silent.Load() || len(p) < 5 || p[0] != 0x61 {
		return nil
	}
	body := p[4:]
	switch p[3] {
	case 0x00:
		switch body[0] {
		case 0x33:
			c.Resets.Add(1)
			c.mu.Lock()
			c.rated = false
			c.mu.Unlock()
			return c.packet(0x00, 0x39)
		case 0x30:
			return c.packet(0x00, append([]byte{0x30}, "AMBE3000R\x00"...)...)
		case 0x31:
			return c.packet(0x00, append([]byte{0x31}, "V120.E100.XXXX.C106.G514.R009.B0010411.C0020208\x00"...)...)
		case 0x0A:
			ok := !c.RefuseRate.Load() && len(body) >= 13 && string(body[1:13]) == "\x04\x31\x07\x54\x24\x00\x00\x00\x00\x00\x6f\x48"
			c.mu.Lock()
			c.rated = ok
			c.mu.Unlock()
			st := byte(0)
			if !ok {
				st = 1
			}
			return c.packet(0x00, 0x0A, st)
		}
	case 0x02: // speech to encode
		if !c.isRated() || len(body) < 322 || body[0] != 0x00 || body[1] != 160 {
			return nil
		}
		c.Encodes.Add(1)
		var pcm [160]int16
		for i := range pcm {
			pcm[i] = int16(uint16(body[2+2*i])<<8 | uint16(body[3+2*i]))
		}
		f72 := dmr.EncodeAMBE(FrameFor(pcm[:]))
		return c.packet(0x01, append([]byte{0x01, 72}, f72[:]...)...)
	case 0x01: // channel bits to decode
		if !c.isRated() || len(body) < 11 || body[0] != 0x01 || body[1] != 72 {
			return nil
		}
		c.Decodes.Add(1)
		var f72 dmr.AMBE72
		copy(f72[:], body[2:11])
		f, _ := dmr.DecodeAMBE(f72)
		pcm := PCMFor(f)
		out := []byte{0x00, 160}
		for _, s := range pcm {
			out = append(out, byte(uint16(s)>>8), byte(s))
		}
		return c.packet(0x02, out...)
	}
	return nil
}

func (c *Chip) isRated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rated
}

func (c *Chip) packet(typ byte, body ...byte) []byte {
	n := len(body)
	if !c.NoParity.Load() {
		n += 2
	}
	p := append([]byte{0x61, byte(n >> 8), byte(n), typ}, body...)
	if !c.NoParity.Load() {
		p = append(p, 0x2F)
		var x byte
		for _, b := range p[1:] {
			x ^= b
		}
		p = append(p, x)
	}
	return p
}

// ServeUDP answers datagrams on pc as an AMBEserver until pc is closed.
func (c *Chip) ServeUDP(pc net.PacketConn) {
	buf := make([]byte, 2048)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		r := c.Handle(buf[:n])
		if r == nil {
			continue
		}
		if r[3] != 0x00 && c.Drop.Load() > 0 && c.Drop.Add(-1) >= 0 {
			continue
		}
		if d := time.Duration(c.Delay.Load()); d > 0 && r[3] != 0x00 {
			go func() { time.Sleep(d); _, _ = pc.WriteTo(r, from) }()
			continue
		}
		_, _ = pc.WriteTo(r, from)
	}
}

// ServeStream answers packets read from rw (a serial port's other end)
// until reading fails.
func (c *Chip) ServeStream(rw io.ReadWriter) {
	var buf []byte
	tmp := make([]byte, 2048)
	for {
		n, err := rw.Read(tmp)
		if err != nil {
			return
		}
		buf = append(buf, tmp[:n]...)
		for {
			for len(buf) > 0 && buf[0] != 0x61 {
				buf = buf[1:]
			}
			if len(buf) < 4 {
				break
			}
			l := int(buf[1])<<8 | int(buf[2])
			if len(buf) < 4+l {
				break
			}
			p := buf[:4+l]
			buf = buf[4+l:]
			if r := c.Handle(p); r != nil {
				if _, err := rw.Write(r); err != nil {
					return
				}
			}
		}
	}
}
