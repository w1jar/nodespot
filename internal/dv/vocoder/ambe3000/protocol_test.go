package ambe3000

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// The emulator was written with the client, so these tests check the bytes
// on the wire against the chip's packet format as other software sends it,
// not against the emulator.

// RATEP for DMR: the same 12 payload bytes as the DMR rate 33 command, plus
// the parity field.
func TestGoldenRateP(t *testing.T) {
	got := controlPacket(append([]byte{fieldRateP}, rateDMR...)...)
	want := []byte{0x61, 0x00, 0x0F, 0x00, 0x0A, 0x04, 0x31, 0x07, 0x54, 0x24, 0x00, 0x00, 0x00, 0x00, 0x00, 0x6F, 0x48, 0x2F}
	if !bytes.Equal(got[:len(want)], want) || len(got) != len(want)+1 {
		t.Fatalf("ratep %x\nwant %x + parity", got, want)
	}
	var x byte
	for _, b := range got[1 : len(got)-1] {
		x ^= b
	}
	if got[len(got)-1] != x {
		t.Fatalf("parity %02x, want %02x", got[len(got)-1], x)
	}
}

// Decoding the software vocoder's silence sends the chip the DMR
// air-interface silence frame (B9E881526173002A6B, as hotspot software
// sends it), in a CHAND field of 72 bits.
func TestGoldenChannel(t *testing.T) {
	if [7]byte(dmr.SilenceAMBE) != vocoder.SilenceAMBE {
		t.Fatal("the two silence frames differ")
	}
	f72 := [9]byte(dmr.EncodeAMBE(dmr.SilenceAMBE))
	got := channelPacket(&f72)
	want := []byte{0x61, 0x00, 0x0D, 0x01, 0x01, 0x48, 0xB9, 0xE8, 0x81, 0x52, 0x61, 0x73, 0x00, 0x2A, 0x6B, 0x2F}
	if !bytes.Equal(got[:len(want)], want) || len(got) != len(want)+1 {
		t.Fatalf("chand %x\nwant %x + parity", got, want)
	}
	// And the chip's answer to an encode, the same frame, is silence.
	f, errs := dmr.DecodeAMBE(dmr.AMBE72(f72))
	if errs != 0 || f != dmr.SilenceAMBE {
		t.Fatalf("decode %x errs %d", f, errs)
	}
}

// SPCHD: 160 samples, big endian, 324 bytes with the parity field.
func TestGoldenSpeech(t *testing.T) {
	var pcm [vocoder.PCMSamples]int16
	pcm[0], pcm[1], pcm[159] = 0x1234, -2, -32768
	p := speechPacket(&pcm)
	if len(p) != 4+324 {
		t.Fatalf("len %d", len(p))
	}
	if !bytes.Equal(p[:8], []byte{0x61, 0x01, 0x44, 0x02, 0x00, 0xA0, 0x12, 0x34}) || p[8] != 0xFF || p[9] != 0xFE {
		t.Fatalf("head %x", p[:10])
	}
	if p[4+2+2*159] != 0x80 || p[4+3+2*159] != 0x00 || p[len(p)-2] != 0x2F {
		t.Fatalf("tail %x", p[len(p)-6:])
	}
	// The chip's answer to a decode has the same layout; read it back.
	got, err := parseSpeech(p)
	if err != nil || got != pcm {
		t.Fatalf("parse %v", err)
	}
}

// Every 49-bit frame survives the trip through the 72-bit form: the chip
// works on the 72-bit one, the node on the 49-bit one.
func TestAMBE72RoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var f dmr.AMBE
		for i := range f {
			f[i] = byte(r.IntN(256))
		}
		f[6] &= 0x80
		got, errs := dmr.DecodeAMBE(dmr.EncodeAMBE(f))
		if errs != 0 || got != f {
			t.Fatalf("%x became %x (%d errors)", f, got, errs)
		}
	}
}

// Noise before and between packets, false start bytes with a bad type or
// length, and packets cut into single bytes: the real packets come out.
func TestSplitterNoise(t *testing.T) {
	a := controlPacket(fieldReady)
	var pcm [vocoder.PCMSamples]int16
	for i := range pcm {
		pcm[i] = 0x6161 // start bytes inside a packet
	}
	b := speechPacket(&pcm)
	f := [9]byte{0x61, 0x61, 0x61}
	c := channelPacket(&f)
	var stream []byte
	stream = append(stream, 0x00, 0x00, 0x61, 0x00, 0x05, 0x07) // bad type
	stream = append(stream, a...)
	stream = append(stream, 0x61, 0x7F, 0xFF, 0x00) // too long
	stream = append(stream, 0x61, 0x00, 0x00, 0x00) // empty
	stream = append(stream, b...)
	stream = append(stream, c...)
	var s splitter
	var got [][]byte
	for _, x := range stream {
		got = append(got, s.feed([]byte{x})...)
	}
	if len(got) != 3 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], b) || !bytes.Equal(got[2], c) {
		t.Fatalf("got %d packets", len(got))
	}
}

func FuzzSplitter(f *testing.F) {
	f.Add(controlPacket(fieldReady))
	f.Add(append([]byte{0x61, 0x00, 0x02, 0x00}, channelPacket(&[9]byte{})...))
	f.Fuzz(func(t *testing.T, b []byte) {
		var s splitter
		for _, chunk := range [][]byte{b[:len(b)/2], b[len(b)/2:]} {
			for _, p := range s.feed(chunk) {
				n := int(p[1])<<8 | int(p[2])
				if p[0] != startByte || len(p) != hdrLen+n || n == 0 || n > maxPayload || p[3] > typeSpeech {
					t.Fatalf("bad packet %x", p)
				}
				// The parsers take any packet without panicking.
				_, _ = payload(p)
				_, _ = parseSpeech(p)
				_, _ = parseChannel(p)
			}
		}
		if len(s.buf) > hdrLen+maxPayload {
			t.Fatalf("buffer grew to %d", len(s.buf))
		}
	})
}

// A chip that refuses the DMR rate is down with that reason, and is not
// used.
func TestRateRefused(t *testing.T) {
	chip, addr := startUDP(t)
	chip.RefuseRate.Store(true)
	c := New(Config{Server: addr})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := c.WaitReady(ctx)
	if !errors.Is(err, ErrDown) || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err %v", err)
	}
	if chip.Encodes.Load() != 0 || chip.Decodes.Load() != 0 {
		t.Fatal("frames sent to a chip without the rate")
	}
	chip.RefuseRate.Store(false)
	time.Sleep(downBackoff)
	checkFrames(t, c, 1)
}
