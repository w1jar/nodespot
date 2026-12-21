package mmdvm_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// Late entry: a transmission whose first frames do not name the caller is
// held until a frame does, then goes out as one call with the right units
// (docs/MMDVM-NXDN.md, docs/MMDVM-P25.md).

// lateCall is a received call: its header, its voice frames, and whether
// it ended.
type lateCall struct {
	h     network.CallHeader
	call  uint64
	voice [][]byte
	ended bool
	at    time.Time // when the header came
}

// lateCalls reads events until n calls have ended. Every event must belong
// to the newest call, every call must have its own number, and a call ends
// before the next starts.
func lateCalls(t *testing.T, h *harness, n int) []lateCall {
	t.Helper()
	var cs []lateCall
	ended := 0
	for ended < n {
		e := h.s.next(t, h.ctx)
		switch e.kind {
		case "header":
			if len(cs) > 0 && !cs[len(cs)-1].ended {
				t.Fatalf("call %d started before call %d ended", e.call, cs[len(cs)-1].call)
			}
			for _, c := range cs {
				if c.call == e.call {
					t.Fatalf("call number %d used again", e.call)
				}
			}
			cs = append(cs, lateCall{h: e.h, call: e.call, at: time.Now()})
		case "voice", "end":
			if len(cs) == 0 || cs[len(cs)-1].call != e.call || cs[len(cs)-1].ended {
				t.Fatalf("%s event of call %d outside an open call", e.kind, e.call)
			}
			c := &cs[len(cs)-1]
			if e.kind == "voice" {
				c.voice = append(c.voice, e.f.Data)
			} else {
				c.ended = true
				ended++
			}
		}
	}
	return cs
}

func (c lateCall) is(t *testing.T, src, dst uint32, private bool) {
	t.Helper()
	if c.h.SrcID != src || c.h.TG != dst || c.h.Private != private {
		t.Errorf("call %d header %d to %d private=%v, want %d to %d private=%v",
			c.call, c.h.SrcID, c.h.TG, c.h.Private, src, dst, private)
	}
}

// hasVoice checks a call's voice is frames gen(from) to gen(to-1).
func (c lateCall) hasVoice(t *testing.T, gen func(int) []byte, from, to int) {
	t.Helper()
	if len(c.voice) != to-from {
		t.Fatalf("call %d has %d voice frames, want %d", c.call, len(c.voice), to-from)
	}
	for i, v := range c.voice {
		if !bytes.Equal(v, gen(from+i)) {
			t.Fatalf("call %d voice %d is not frame %d", c.call, i, from+i)
		}
	}
}

func lastIs(t *testing.T, h *harness, src, dst uint32, private bool) {
	t.Helper()
	l := h.d.Status().LastRXCall
	if l == nil || l.Src != src || l.Dst != dst || l.Private != private {
		t.Errorf("last call %+v, want %d to %d private=%v", l, src, dst, private)
	}
}

// ---- NXDN ----

// nxFrames are the four AMBE frames of voice frame k: ambeN(4k) to ambeN(4k+3).
func nxFrames(k int) (f [4][7]byte) {
	for i := range f {
		copy(f[i][:], ambeN(4*k+i))
	}
	return f
}

// nxVoice is voice frame k of call l3 at superframe place pos, whose SACCH
// is part pos of the VCALL.
func nxVoice(l3 air.Layer3, k, pos int) [air.PayloadLen]byte {
	return air.BuildVoice(l3, 0, pos&3, nxFrames(k))
}

// nxNoID is voice frame k whose SACCH never completes a VCALL (a lone part
// 4/4 with idle data): the caller cannot be read from it.
func nxNoID(k int) [air.PayloadLen]byte {
	p := air.BuildVoice(air.Layer3{}, 0, 0, nxFrames(k))
	s := air.NewSACCH(air.SR44, 0, air.SACCHIdle).Raw()
	copy(p[1:5], s[:])
	return p
}

func nxSend(t *testing.T, h *harness, ps ...[air.PayloadLen]byte) {
	t.Helper()
	for _, p := range ps {
		if err := h.m.InjectNXDN(mmdvm.PayloadToRF(p)); err != nil {
			t.Fatal(err)
		}
	}
}

// nxBadSACCH is a voice frame on the air with its SACCH bits inverted, so
// its CRC-6 fails.
func nxBadSACCH(p [air.PayloadLen]byte) []byte {
	rf := mmdvm.PayloadToRF(p)
	for i := air.FSWBits + air.LICHBits; i < air.FSWBits+air.LICHBits+air.SACCHBits; i++ {
		rf[i>>3] ^= 0x80 >> uint(i&7)
	}
	return rf
}

// Joining a transmission at any place in its SACCH superframe: the call
// starts once a whole superframe is read, with the caller from it, and
// every frame heard before that plays in the same call.
func TestNXDNRXLateEntrySACCH(t *testing.T) {
	l3 := air.NewVCall(1997, 2002, false)
	for join := 0; join < 4; join++ {
		t.Run([]string{"at 1/4", "at 2/4", "at 3/4", "at 4/4"}[join], func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			for k := 0; k < 8; k++ {
				nxSend(t, h, nxVoice(l3, k, join+k))
			}
			nxSend(t, h, air.BuildHeader(l3.TxRel(), 0))
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 1997, 2002, true)
			cs[0].hasVoice(t, ambeN, 0, 32)
			lastIs(t, h, 1997, 2002, true)
		})
	}
}

// The worst place to join (part 2/4) at the real pace, one frame per 80 ms:
// the caller is read 480 ms after the first frame, inside the hold.
func TestNXDNRXLateEntrySACCHPaced(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, true)
	l3 := air.NewVCall(1997, 2002, true)
	t0 := time.Now()
	for k := 0; k < 8; k++ {
		time.Sleep(time.Until(t0.Add(time.Duration(k) * 80 * time.Millisecond)))
		nxSend(t, h, nxVoice(l3, k, 1+k))
	}
	nxSend(t, h, air.BuildHeader(l3.TxRel(), 0))
	cs := lateCalls(t, h, 1)
	cs[0].is(t, 1997, 2002, false)
	cs[0].hasVoice(t, ambeN, 0, 32)
}

// A SACCH superframe counts only read in order with good CRCs and one RAN.
// Otherwise the transmission goes out from unit 0 when it ends.
func TestNXDNRXLateEntrySACCHStrict(t *testing.T) {
	l3 := air.NewVCall(1997, 2002, true)
	rel := l3.TxRel()
	for _, c := range []struct {
		name string
		rf   [][]byte
	}{
		{"part 3/4 from another RAN", [][]byte{
			mmdvm.PayloadToRF(nxVoice(l3, 0, 0)), mmdvm.PayloadToRF(nxVoice(l3, 1, 1)),
			mmdvm.PayloadToRF(air.BuildVoice(l3, 1, 2, nxFrames(2))), mmdvm.PayloadToRF(nxVoice(l3, 3, 3))}},
		{"parts out of order", [][]byte{
			mmdvm.PayloadToRF(nxVoice(l3, 0, 0)), mmdvm.PayloadToRF(nxVoice(l3, 1, 2)),
			mmdvm.PayloadToRF(nxVoice(l3, 2, 1)), mmdvm.PayloadToRF(nxVoice(l3, 3, 3))}},
		{"bad CRC in part 2/4", [][]byte{
			mmdvm.PayloadToRF(nxVoice(l3, 0, 0)), nxBadSACCH(nxVoice(l3, 1, 1)),
			mmdvm.PayloadToRF(nxVoice(l3, 2, 2)), mmdvm.PayloadToRF(nxVoice(l3, 3, 3))}},
		{"not a VCALL", [][]byte{
			mmdvm.PayloadToRF(nxVoice(rel, 0, 0)), mmdvm.PayloadToRF(nxVoice(rel, 1, 1)),
			mmdvm.PayloadToRF(nxVoice(rel, 2, 2)), mmdvm.PayloadToRF(nxVoice(rel, 3, 3))}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			for _, rf := range c.rf {
				if err := h.m.InjectNXDN(rf); err != nil {
					t.Fatal(err)
				}
			}
			nxSend(t, h, air.BuildHeader(l3.TxRel(), 0))
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, ambeN, 0, 16)
		})
	}
}

// A FACCH1 VCALL ends the hold at once: the held voice and the voice half
// of the stealing frame go out in the identified call.
func TestNXDNRXLateEntryFACCH1AfterHold(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, true)
	l3 := air.NewVCall(1997, 2002, true)
	nxSend(t, h, nxNoID(0), stolenVoice(l3, 0, nxFrames(1)), air.BuildHeader(l3.TxRel(), 0))
	cs := lateCalls(t, h, 1)
	cs[0].is(t, 1997, 2002, false)
	want := append(append([][]byte{}, ambeN(0), ambeN(1), ambeN(2), ambeN(3)), ambeN(6), ambeN(7))
	if len(cs[0].voice) != len(want) {
		t.Fatalf("%d voice frames, want %d", len(cs[0].voice), len(want))
	}
	for i := range want {
		if !bytes.Equal(cs[0].voice[i], want[i]) {
			t.Fatalf("voice %d differs", i)
		}
	}
}

// When the hold runs out, the call starts from unit 0 with the held voice.
// A caller named later in the same transmission (a FACCH1 or a whole SACCH
// superframe) is given to that call: no new header, the same call number,
// and the last call has the caller.
func TestNXDNRXLateIdentity(t *testing.T) {
	l3 := air.NewVCall(1997, 2002, false)
	for _, c := range []struct {
		name   string
		naming [][air.PayloadLen]byte
		voices int // frames of voice the naming frames carry
	}{
		{"FACCH1", [][air.PayloadLen]byte{stolenVoice(l3, 0, nxFrames(2))}, 2},
		{"SACCH", [][air.PayloadLen]byte{nxVoice(l3, 2, 0), nxVoice(l3, 3, 1), nxVoice(l3, 4, 2), nxVoice(l3, 5, 3)}, 16},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			t0 := time.Now()
			nxSend(t, h, nxNoID(0), nxNoID(1))
			hd := h.s.expect(t, h.ctx, "header")
			if d := time.Since(t0); d < 560*time.Millisecond {
				t.Errorf("the call started %v after its first frame, before the hold ran out", d)
			}
			if hd.h.SrcID != 0 || hd.h.TG != 0 {
				t.Errorf("header %+v, want unit 0 to 0", hd.h)
			}
			for i := 0; i < 8; i++ {
				if e := h.s.expect(t, h.ctx, "voice"); !bytes.Equal(e.f.Data, ambeN(i)) {
					t.Fatalf("held voice %d differs", i)
				}
			}
			nxSend(t, h, c.naming...)
			nxSend(t, h, air.BuildHeader(l3.TxRel(), 0))
			for i := 0; i < c.voices; i++ {
				if e := h.s.next(t, h.ctx); e.kind != "voice" || e.call != hd.call {
					t.Fatalf("event %d: %s of call %d, want voice of call %d (no new call)", i, e.kind, e.call, hd.call)
				}
			}
			if e := h.s.next(t, h.ctx); e.kind != "end" || e.call != hd.call {
				t.Fatalf("got %s of call %d, want the end of call %d", e.kind, e.call, hd.call)
			}
			lastIs(t, h, 1997, 2002, true)
		})
	}
}

// A call header while voice is held, or while a call from unit 0 runs,
// begins a new transmission: the earlier voice goes out as its own call
// from unit 0, which ends before the new call starts, and none of it is
// given to the new caller.
func TestNXDNRXHeaderEndsUnnamed(t *testing.T) {
	b := air.NewVCall(1998, 3003, false)
	for _, held := range []bool{true, false} {
		name := map[bool]string{true: "voice held", false: "call from unit 0 running"}[held]
		t.Run(name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			nxSend(t, h, nxNoID(0))
			var cs []lateCall
			if !held {
				// The hold runs out first: call A is on the network.
				hd := h.s.expect(t, h.ctx, "header")
				a := lateCall{h: hd.h, call: hd.call}
				for i := 0; i < 4; i++ {
					a.voice = append(a.voice, h.s.expect(t, h.ctx, "voice").f.Data)
				}
				cs = append(cs, a)
			}
			nxSend(t, h, air.BuildHeader(b, 0), nxVoice(b, 1, 0), air.BuildHeader(b.TxRel(), 0))
			if held {
				cs = lateCalls(t, h, 2)
			} else {
				if e := h.s.next(t, h.ctx); e.kind != "end" || e.call != cs[0].call {
					t.Fatalf("got %s of call %d, want the end of call %d", e.kind, e.call, cs[0].call)
				}
				cs = append(cs, lateCalls(t, h, 1)...)
				if cs[1].call == cs[0].call {
					t.Fatal("the new call has the old call's number")
				}
			}
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, ambeN, 0, 4)
			cs[1].is(t, 1998, 3003, true)
			cs[1].hasVoice(t, ambeN, 4, 8)
			lastIs(t, h, 1998, 3003, true)
		})
	}
}

// A transmission that ends while held (lost signal, TX release, or frames
// that just stop) goes out as a call from unit 0 with all its voice.
func TestNXDNRXHeldThenEnds(t *testing.T) {
	for _, how := range []string{"lost", "TX release", "silence"} {
		t.Run(how, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeNXDN, true, func(s *mmdvm.Settings) { s.RXTimeout = 200 * time.Millisecond })
			nxSend(t, h, nxNoID(0), nxNoID(1))
			switch how {
			case "lost":
				if err := h.m.InjectHatLost(mmdvm.ModeNXDN); err != nil {
					t.Fatal(err)
				}
			case "TX release":
				nxSend(t, h, air.BuildHeader(air.NewVCall(1997, 2002, true).TxRel(), 0))
			}
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, ambeN, 0, 8)
		})
	}
}

// ---- P25 ----

func p25LDU1(lc []byte, base int) []byte {
	return p25air.EncodeLDU(mmdvm.DefaultP25NAC, p25air.DUIDLDU1, p25Voice(base), lc, [2]byte{})
}

func p25LDU2(base int) []byte {
	return p25air.EncodeLDU(mmdvm.DefaultP25NAC, p25air.DUIDLDU2, p25Voice(base), make([]byte, p25air.ESLen), [2]byte{})
}

// p25Grant is a link control that is not a voice call (a channel grant).
func p25Grant() []byte {
	lc := p25LC(0x030405, 0x000102, false)
	lc[0] = 0x02
	return lc
}

func p25Send(t *testing.T, h *harness, frs ...[]byte) {
	t.Helper()
	for _, fr := range frs {
		if err := h.m.InjectP25(fr); err != nil {
			t.Fatal(err)
		}
	}
}

// An LDU1 with no voice call link control is held with the LDU2 after it
// until the next LDU1 names the caller: one call, all 36 frames.
func TestP25RXLateEntry(t *testing.T) {
	for _, paced := range []bool{false, true} {
		t.Run(map[bool]string{false: "at once", true: "at the real pace"}[paced], func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeP25, true)
			frs := [][]byte{p25LDU1(p25Grant(), 0), p25LDU2(9), p25LDU1(p25LC(1234567, 2002, false), 18), p25LDU2(27)}
			t0 := time.Now()
			for i, fr := range frs {
				if paced {
					time.Sleep(time.Until(t0.Add(time.Duration(i) * 180 * time.Millisecond)))
				}
				p25Send(t, h, fr)
			}
			p25Send(t, h, p25air.EncodeTDU(mmdvm.DefaultP25NAC))
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 1234567, 2002, false)
			cs[0].hasVoice(t, imbeN, 0, 36)
		})
	}
}

// When the hold runs out the call starts from unit 0; the LDU1 that names
// the caller later names that call in place.
func TestP25RXLateIdentity(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeP25, true)
	t0 := time.Now()
	p25Send(t, h, p25LDU1(p25Grant(), 0))
	hd := h.s.expect(t, h.ctx, "header")
	if d := time.Since(t0); d < 450*time.Millisecond {
		t.Errorf("the call started %v after its first frame, before the hold ran out", d)
	}
	if hd.h.SrcID != 0 || hd.h.TG != 0 {
		t.Errorf("header %+v, want unit 0 to 0", hd.h)
	}
	p25Send(t, h, p25LDU2(9), p25LDU1(p25LC(1234567, 0x123456, true), 18), p25air.EncodeTDU(mmdvm.DefaultP25NAC))
	for i := 0; i < 27; i++ {
		if e := h.s.next(t, h.ctx); e.kind != "voice" || e.call != hd.call || !bytes.Equal(e.f.Data, imbeN(i)) {
			t.Fatalf("event %d: %s of call %d, want voice %d of call %d", i, e.kind, e.call, i, hd.call)
		}
	}
	if e := h.s.next(t, h.ctx); e.kind != "end" || e.call != hd.call {
		t.Fatalf("got %s of call %d, want the end of call %d", e.kind, e.call, hd.call)
	}
	lastIs(t, h, 1234567, 0x123456, true)
}

// A held transmission that ends (lost signal, terminator, or silence) goes
// out as a call from unit 0 with all its voice.
func TestP25RXHeldThenEnds(t *testing.T) {
	for _, how := range []string{"lost", "terminator", "silence"} {
		t.Run(how, func(t *testing.T) {
			h, _ := hatStartWith(t, mmdvm.ModeP25, true, func(s *mmdvm.Settings) {
				s.P25NAC = mmdvm.DefaultP25NAC
				s.RXTimeout = 200 * time.Millisecond
			})
			p25Send(t, h, p25LDU1(p25Grant(), 0), p25LDU2(9))
			switch how {
			case "lost":
				if err := h.m.InjectHatLost(mmdvm.ModeP25); err != nil {
					t.Fatal(err)
				}
			case "terminator":
				p25Send(t, h, p25air.EncodeTDU(mmdvm.DefaultP25NAC))
			}
			cs := lateCalls(t, h, 1)
			cs[0].is(t, 0, 0, false)
			cs[0].hasVoice(t, imbeN, 0, 18)
		})
	}
}
