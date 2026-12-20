package mmdvm_test

import (
	"bytes"
	"testing"
	"time"

	air "github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// Late entry, the edges of a hold: silence, broken SACCH superframes, P25
// headers, and the time a held call was keyed up (docs/MMDVM-NXDN.md,
// docs/MMDVM-P25.md).

// silenceVia are the two ways a hold that went silent is found: the
// driver's timer, or the next frame (with the timer stopped).
var silenceVia = []string{"timer", "next frame"}

func silenceSettings(via string, timeout time.Duration) func(*mmdvm.Settings) {
	return func(s *mmdvm.Settings) {
		s.P25NAC = mmdvm.DefaultP25NAC
		s.RXTimeout = timeout
		if via == "next frame" {
			s.Playout = time.Hour // the receive timeout timer never runs
		}
	}
}

// voiceIs checks a call's voice is exactly want.
func (c lateCall) voiceIs(t *testing.T, want [][]byte) {
	t.Helper()
	if len(c.voice) != len(want) {
		t.Fatalf("call %d has %d voice frames, want %d", c.call, len(c.voice), len(want))
	}
	for i := range want {
		if !bytes.Equal(c.voice[i], want[i]) {
			t.Fatalf("call %d voice %d differs", c.call, i)
		}
	}
}

func frames(gen func(int) []byte, ranges ...[2]int) (out [][]byte) {
	for _, r := range ranges {
		for i := r[0]; i < r[1]; i++ {
			out = append(out, gen(i))
		}
	}
	return out
}

// Held voice that goes silent for longer than the receive timeout (500 ms,
// the default) is a transmission that ended, though the hold (560 ms) has
// not run out: it goes out as a call from unit 0 on its own, and the next
// caller's voice starts a call of its own.
func TestNXDNRXHeldSilence(t *testing.T) {
	b := air.NewVCall(3010, 3003, true)
	for _, via := range silenceVia {
		t.Run(via, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeNXDN, true, silenceSettings(via, 500*time.Millisecond))
			nxSend(t, h, nxNoID(0), nxNoID(1))
			time.Sleep(530 * time.Millisecond)
			nxSend(t, h, nxVoice(b, 2, 0), nxVoice(b, 3, 1), nxVoice(b, 4, 2), nxVoice(b, 5, 3),
				air.BuildHeader(b.TxRel(), 0))
			cs := lateCalls(t, h, 2)
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, ambeN, 0, 8)
			cs[1].is(t, 3010, 3003, false)
			cs[1].hasVoice(t, ambeN, 8, 24)
			lastIs(t, h, 3010, 3003, false)
		})
	}
}

// The same for P25, with a receive timeout (200 ms) well inside the hold
// (450 ms).
func TestP25RXHeldSilence(t *testing.T) {
	for _, via := range silenceVia {
		t.Run(via, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeP25, true, silenceSettings(via, 200*time.Millisecond))
			p25Send(t, h, p25LDU1(p25Grant(), 0))
			time.Sleep(230 * time.Millisecond)
			p25Send(t, h, p25LDU1(p25LC(3010, 3003, false), 9), p25LDU2(18), p25air.EncodeTDU(mmdvm.DefaultP25NAC))
			cs := lateCalls(t, h, 2)
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, imbeN, 0, 9)
			cs[1].is(t, 3010, 3003, false)
			cs[1].hasVoice(t, imbeN, 9, 27)
		})
	}
}

// nxNoSync is voice frame p on the air with its frame sync broken: the
// modem passed it on, but it does not decode at all.
func nxNoSync(p [air.PayloadLen]byte) []byte {
	rf := mmdvm.PayloadToRF(p)
	rf[0] ^= 0xFF
	return rf
}

// SACCH parts on either side of frames that do not decode, or of a gap
// longer than a frame, are never joined: they may be two callers'. Caller
// A's parts 1/4 and 2/4 and caller B's parts 3/4 and 4/4 would make a
// caller that never transmitted (source from A, destination from B).
func TestNXDNRXSACCHBroken(t *testing.T) {
	a := air.NewVCall(1997, 2002, true)
	b := air.NewVCall(3010, 3003, true)
	for _, c := range []struct {
		name  string
		send  func(t *testing.T, h *harness)
		voice [][]byte
	}{
		{"frames that do not decode", func(t *testing.T, h *harness) {
			nxSend(t, h, nxVoice(a, 0, 0), nxVoice(a, 1, 1))
			for k := 2; k < 6; k++ {
				if err := h.m.InjectNXDN(nxNoSync(nxVoice(a, k, k))); err != nil {
					t.Fatal(err)
				}
			}
			nxSend(t, h, nxVoice(b, 6, 2), nxVoice(b, 7, 3))
		}, frames(ambeN, [2]int{0, 8}, [2]int{24, 32})},
		{"a gap of two frames", func(t *testing.T, h *harness) {
			nxSend(t, h, nxVoice(a, 0, 0), nxVoice(a, 1, 1))
			time.Sleep(200 * time.Millisecond)
			nxSend(t, h, nxVoice(b, 2, 2), nxVoice(b, 3, 3))
		}, frames(ambeN, [2]int{0, 16})},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			c.send(t, h)
			nxSend(t, h, air.BuildHeader(b.TxRel(), 0))
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 0, 0, false)
			cs[0].voiceIs(t, c.voice)
			lastIs(t, h, 0, 0, false)
		})
	}
}

// p25NIDFrame is an n-byte frame with the sync and the NID of nac and
// duid, as a header data unit or a terminator starts.
func p25NIDFrame(t *testing.T, nac uint16, duid byte, n int) []byte {
	t.Helper()
	f := make([]byte, n)
	copy(f, p25air.EncodeTDU(nac))
	nid := p25air.EncodeNID(nac, duid)
	for i := 0; i < 64; i++ {
		j := 48 + i
		if j >= 70 {
			j += 2 // the status symbol after the first 70 bits
		}
		if nid>>uint(63-i)&1 != 0 {
			f[j>>3] |= 0x80 >> uint(j&7)
		} else {
			f[j>>3] &^= 0x80 >> uint(j&7)
		}
	}
	if gotNAC, gotDUID, ok := p25air.ParseHeader(f); !ok || gotNAC != nac || gotDUID != duid {
		t.Fatalf("NID frame reads as %#x %#x %v", gotNAC, gotDUID, ok)
	}
	return f
}

// A P25_HDR from the modem, a header data unit or a terminator, ends the
// transmission before it: voice held then goes out as a call from unit 0
// of its own, and the voice after it is a new call, even from the same
// caller. One with another NAC is ignored.
func TestP25RXHeaderSplits(t *testing.T) {
	const hduLen = 99 // P25_HDR_FRAME_LENGTH_BYTES
	for _, c := range []struct {
		name   string
		first  []byte // the LDU1 before the P25_HDR
		hdr    []byte
		split  bool
		srcA   uint32 // caller of the first call
		dstA   uint32
		joined bool
	}{
		{name: "HDU while held", first: p25LDU1(p25Grant(), 0),
			hdr: p25NIDFrame(t, mmdvm.DefaultP25NAC, p25air.DUIDHDU, hduLen), split: true},
		{name: "TDU while held", first: p25LDU1(p25Grant(), 0),
			hdr: p25NIDFrame(t, mmdvm.DefaultP25NAC, p25air.DUIDTDU, 18), split: true},
		{name: "TDULC while held", first: p25LDU1(p25Grant(), 0),
			hdr: p25NIDFrame(t, mmdvm.DefaultP25NAC, p25air.DUIDTDULC, 18), split: true},
		{name: "HDU in a call", first: p25LDU1(p25LC(3010, 3003, false), 0),
			hdr: p25NIDFrame(t, mmdvm.DefaultP25NAC, p25air.DUIDHDU, hduLen), split: true, srcA: 3010, dstA: 3003},
		{name: "HDU of another NAC", first: p25LDU1(p25Grant(), 0),
			hdr: p25NIDFrame(t, 0x123, p25air.DUIDHDU, hduLen)},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeP25, true, func(s *mmdvm.Settings) { s.P25NAC = mmdvm.DefaultP25NAC })
			p25Send(t, h, c.first)
			if err := h.m.InjectP25Hdr(c.hdr); err != nil {
				t.Fatal(err)
			}
			p25Send(t, h, p25LDU1(p25LC(3010, 3003, false), 9), p25LDU2(18), p25air.EncodeTDU(mmdvm.DefaultP25NAC))
			if !c.split {
				cs := lateCalls(t, h, 1)
				cs[0].is(t, 3010, 3003, false)
				cs[0].hasVoice(t, imbeN, 0, 27)
				return
			}
			cs := lateCalls(t, h, 2)
			cs[0].is(t, c.srcA, c.dstA, false)
			cs[0].hasVoice(t, imbeN, 0, 9)
			cs[1].is(t, 3010, 3003, false)
			cs[1].hasVoice(t, imbeN, 9, 27)
		})
	}
}

// A held call's header carries when the radio keyed up (its first frame),
// so that the node can refuse it if its link changed since; a call that
// starts at once carries none.
func TestHatRXKeyed(t *testing.T) {
	t.Run("NXDN held", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeNXDN, true)
		t0 := time.Now()
		nxSend(t, h, nxNoID(0))
		keyedNear(t, h.s.expect(t, h.ctx, "header").h.Keyed, t0)
	})
	t.Run("NXDN header", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeNXDN, true)
		nxSend(t, h, air.BuildHeader(air.NewVCall(1997, 2002, true), 0))
		if k := h.s.expect(t, h.ctx, "header").h.Keyed; !k.IsZero() {
			t.Errorf("Keyed %v on a call that started at once", k)
		}
	})
	t.Run("P25 held", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeP25, true)
		t0 := time.Now()
		p25Send(t, h, p25LDU1(p25Grant(), 0), p25LDU2(9))
		time.Sleep(200 * time.Millisecond)
		p25Send(t, h, p25LDU1(p25LC(3010, 3003, false), 18))
		keyedNear(t, h.s.expect(t, h.ctx, "header").h.Keyed, t0)
	})
	t.Run("P25 named", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeP25, true)
		p25Send(t, h, p25LDU1(p25LC(3010, 3003, false), 0))
		if k := h.s.expect(t, h.ctx, "header").h.Keyed; !k.IsZero() {
			t.Errorf("Keyed %v on a call that started at once", k)
		}
	})
}

func keyedNear(t *testing.T, keyed, t0 time.Time) {
	t.Helper()
	if keyed.IsZero() || keyed.Before(t0) || keyed.Sub(t0) > 100*time.Millisecond {
		t.Errorf("Keyed %v, want the first frame's time (about %v)", keyed, t0)
	}
}

// A frame of another NAC (P25_HDR or an LDU) is no activity of the
// transmission being received: two transmissions 600 ms apart, with the
// 500 ms receive timeout, stay two calls when one comes between them, as
// with silence. From the 53825e8 review.
func TestP25RXForeignNACSilence(t *testing.T) {
	for _, middle := range []string{"silence", "foreign-HDU", "foreign-LDU"} {
		t.Run(middle, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeP25, true, func(s *mmdvm.Settings) {
				s.P25NAC = mmdvm.DefaultP25NAC
				s.RXTimeout = mmdvm.DefaultRXTimeout
			})
			p25Send(t, h, p25LDU1(p25Grant(), 0))
			time.Sleep(300 * time.Millisecond)
			switch middle {
			case "foreign-HDU":
				if err := h.m.InjectP25Hdr(p25NIDFrame(t, 0x123, p25air.DUIDHDU, 99)); err != nil {
					t.Fatal(err)
				}
			case "foreign-LDU":
				p25Send(t, h, p25air.EncodeLDU(0x123, p25air.DUIDLDU1, p25Voice(70), p25LC(333, 777, false), [2]byte{}))
			}
			time.Sleep(300 * time.Millisecond)
			p25Send(t, h, p25LDU1(p25LC(1234567, 2002, false), 9), p25air.EncodeTDU(mmdvm.DefaultP25NAC))
			a := lateCalls(t, h, 1)[0]
			a.is(t, 0, 0, false)
			a.hasVoice(t, imbeN, 0, 9)
			b := lateCalls(t, h, 1)[0]
			b.is(t, 1234567, 2002, false)
			b.hasVoice(t, imbeN, 9, 18)
			if a.call == b.call {
				t.Error("reused call number")
			}
		})
	}
}
