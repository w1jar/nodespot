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
	// BadParity, when set, damages the parity of the answers to frames (a
	// noisy line); BadParityNext damages that many and then stops.
	BadParity     atomic.Bool
	BadParityNext atomic.Int64
	// Delay, when set, holds the answers to frames this long (ServeUDP
	// only): a slow chip.
	Delay atomic.Int64
	// RefuseRate, when set, makes the chip refuse the DMR rate (a chip
	// whose firmware has no such rate).
	RefuseRate atomic.Bool
	// Drop, when set, is how many answers to frames are lost (ServeUDP
	// only): a lost datagram each.
	Drop atomic.Int64

	// DelayNext, when set, holds the answer to the next frame only this
	// long (ServeUDP only), then clears: one late answer.
	DelayNext atomic.Int64

	// RefuseDStar, when set, makes the chip refuse the D-Star rate.
	RefuseDStar atomic.Bool
	// RateDelay, when set, holds the answers to rate changes (RATEP) this
	// long (ServeUDP only): the chip takes the new rate at once, its answer
	// comes late.
	RateDelay atomic.Int64
	// RateLost, when set, is how many rate changes (RATEP) are lost on the
	// way to the chip (ServeUDP only): the chip keeps its rate and answers
	// nothing.
	RateLost atomic.Int64

	// Line, when set, is how long an answer to a frame is on its way
	// (ServeUDP only). Unlike with Delay the answers stay in order, each
	// waiting for the one before it, as a chip's do.
	Line atomic.Int64

	mu    sync.Mutex
	stall time.Time // answers wait until then (Stall)
	rate  string    // "", "dmr" or "dstar"
	mode  [2]byte   // ECMODE
	// Resets, Encodes and Decodes count what the chip was asked; RateDMR
	// and RateDStar the rates it was set to; Refused the rate changes it
	// refused.
	Resets, Encodes, Decodes, RateDMR, RateDStar, Refused atomic.Int64
	// ECModes counts the ECMODE fields it was sent.
	ECModes atomic.Int64
}

const (
	rateDMR   = "\x04\x31\x07\x54\x24\x00\x00\x00\x00\x00\x6f\x48"
	rateDStar = "\x01\x30\x07\x63\x40\x00\x00\x00\x00\x00\x00\x48"
)

// Stall holds every answer to a frame for d from now, then lets them go in
// order (ServeUDP with Line only): Wi-Fi that stops for a while.
func (c *Chip) Stall(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stall = time.Now().Add(d)
}

func (c *Chip) stalled() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stall
}

// Rate is the rate the chip is set to: "dmr", "dstar", or "" before one.
func (c *Chip) Rate() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rate
}

// ECMode is the chip's encoder modes (ECMODE): 1000 after a reset here, as
// with a board whose pins turn the noise suppressor off.
func (c *Chip) ECMode() [2]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mode
}

// DStarFrameFor is the 9-byte frame the emulator's encode gives for pcm at
// the D-Star rate: its first samples' low bytes.
func DStarFrameFor(pcm []int16) [9]byte {
	var f [9]byte
	for i := range f {
		f[i] = byte(pcm[i])
	}
	return f
}

// PCMForDStar is the samples the emulator's decode gives at the D-Star
// rate for the frame f: sample i is f[i%9] plus 1000, so it never matches
// what the DMR rate would give.
func PCMForDStar(f [9]byte) [160]int16 {
	var pcm [160]int16
	for i := range pcm {
		pcm[i] = 1000 + int16(f[i%9])
	}
	return pcm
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
			c.rate, c.mode = "", [2]byte{0x10, 0}
			c.mu.Unlock()
			return c.packet(0x00, 0x39)
		case 0x05:
			if len(body) < 3 {
				return nil
			}
			c.ECModes.Add(1)
			c.mu.Lock()
			c.mode = [2]byte(body[1:3])
			c.mu.Unlock()
			return c.packet(0x00, 0x05, 0)
		case 0x30:
			return c.packet(0x00, append([]byte{0x30}, "AMBE3000R\x00"...)...)
		case 0x31:
			return c.packet(0x00, append([]byte{0x31}, "V120.E100.XXXX.C106.G514.R009.B0010411.C0020208\x00"...)...)
		case 0x0A:
			var r string
			switch {
			case len(body) < 13:
			case string(body[1:13]) == rateDMR && !c.RefuseRate.Load():
				r = "dmr"
				c.RateDMR.Add(1)
			case string(body[1:13]) == rateDStar && !c.RefuseDStar.Load():
				r = "dstar"
				c.RateDStar.Add(1)
			}
			ok := r != ""
			c.mu.Lock()
			c.rate = r
			c.mu.Unlock()
			st := byte(0)
			if !ok {
				st = 1
				c.Refused.Add(1)
			}
			return c.packet(0x00, 0x0A, st)
		}
	case 0x02: // speech to encode
		r := c.Rate()
		if r == "" || len(body) < 322 || body[0] != 0x00 || body[1] != 160 {
			return nil
		}
		c.Encodes.Add(1)
		var pcm [160]int16
		for i := range pcm {
			pcm[i] = int16(uint16(body[2+2*i])<<8 | uint16(body[3+2*i]))
		}
		if r == "dstar" {
			f := DStarFrameFor(pcm[:])
			return c.packet(0x01, append([]byte{0x01, 72}, f[:]...)...)
		}
		f72 := dmr.EncodeAMBE(FrameFor(pcm[:]))
		return c.packet(0x01, append([]byte{0x01, 72}, f72[:]...)...)
	case 0x01: // channel bits to decode
		r := c.Rate()
		if r == "" || len(body) < 11 || body[0] != 0x01 || body[1] != 72 {
			return nil
		}
		c.Decodes.Add(1)
		var pcm [160]int16
		if r == "dstar" {
			pcm = PCMForDStar([9]byte(body[2:11]))
		} else {
			var f72 dmr.AMBE72
			copy(f72[:], body[2:11])
			f, _ := dmr.DecodeAMBE(f72)
			pcm = PCMFor(f)
		}
		out := []byte{0x00, 160}
		for _, s := range pcm {
			out = append(out, byte(uint16(s)>>8), byte(s))
		}
		return c.packet(0x02, out...)
	}
	return nil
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
		if (typ == 0x01 || typ == 0x02) && (c.BadParity.Load() || c.BadParityNext.Load() > 0 && c.BadParityNext.Add(-1) >= 0) {
			x ^= 0x5A
		}
		p = append(p, x)
	}
	return p
}

// ServeUDP answers datagrams on pc as an AMBEserver until pc is closed.
func (c *Chip) ServeUDP(pc net.PacketConn) {
	type answer struct {
		at time.Time
		p  []byte
		to net.Addr
	}
	line := make(chan answer, 1024)
	defer close(line)
	go func() {
		for a := range line {
			time.Sleep(time.Until(a.at))
			time.Sleep(time.Until(c.stalled()))
			_, _ = pc.WriteTo(a.p, a.to)
		}
	}()
	buf := make([]byte, 2048)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		rateP := n > 4 && buf[3] == 0x00 && buf[4] == 0x0A
		if rateP && c.RateLost.Load() > 0 && c.RateLost.Add(-1) >= 0 {
			continue
		}
		r := c.Handle(buf[:n])
		if r == nil {
			continue
		}
		if r[3] != 0x00 && c.Drop.Load() > 0 && c.Drop.Add(-1) >= 0 {
			continue
		}
		if n := time.Duration(c.Line.Load()); n > 0 && r[3] != 0x00 {
			line <- answer{time.Now().Add(n), r, from}
			continue
		}
		d := time.Duration(c.Delay.Load())
		if r[3] != 0x00 {
			if n := c.DelayNext.Swap(0); n > 0 {
				d = time.Duration(n)
			}
		}
		if rateP {
			d = time.Duration(c.RateDelay.Load())
		} else if r[3] == 0x00 {
			d = 0
		}
		if d > 0 {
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
