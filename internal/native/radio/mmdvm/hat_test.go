package mmdvm_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	air "github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// hatStart runs a driver on the fake modem in a hat mode, with a placeholder
// frequency. rxOnly keeps the transmit filter on, as the node wires it. P25
// gets the default NAC, which the node fills in when none is set.
func hatStart(t *testing.T, hat byte, rxOnly bool) (*harness, *logBuf) {
	return hatStartWith(t, hat, rxOnly, func(s *mmdvm.Settings) { s.P25NAC = mmdvm.DefaultP25NAC })
}

func hatStartWith(t *testing.T, hat byte, rxOnly bool, more func(*mmdvm.Settings)) (*harness, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	h := start(t, fake.Options{AnyFrequency: true}, func(s *mmdvm.Settings) {
		s.Hat = hat
		s.Freq = rxFreq
		s.RXOnly = rxOnly
		s.AllowTX = !rxOnly
		s.Logger = slog.New(slog.NewTextHandler(io.Writer(lb), &slog.HandlerOptions{Level: slog.LevelDebug}))
		more(s)
	})
	h.waitOpen()
	h.waitModem(func(s fake.State) bool { return s.Mode == hat })
	return h, lb
}

func ambeN(i int) []byte {
	return []byte{byte(i + 1), byte(i * 7), 0x5A, byte(255 - i), 0x33, byte(i * 3), 0x80}
}

func imbeN(i int) []byte {
	b := make([]byte, p25.IMBELen)
	for j := range b {
		b[j] = byte(i*29 + j*3 + 1)
	}
	return b
}

// ---- command frames ----

// The transmitted YSF, NXDN and P25 frames carry a byte in front of the air
// frame, which MMDVM_HS skips (CYSFTX, CNXDNTX, CP25TX writeData) and checks
// the length with; MMDVMHost sends 0 there. The headers are literal.
func TestHatFrames(t *testing.T) {
	for _, c := range []struct {
		name string
		head []byte // frame start, length, command, leading byte
		n    int
		b    func([]byte) ([]byte, error)
	}{
		{"YSF", []byte{0xE0, 0x7C, 0x20, 0x00}, 120, mmdvm.YSFData},
		{"NXDN", []byte{0xE0, 0x34, 0x40, 0x00}, 48, mmdvm.NXDNData},
		{"P25 header", []byte{0xE0, 0x67, 0x30, 0x00}, 99, mmdvm.P25Hdr},
		{"P25 LDU", []byte{0xE0, 0xDC, 0x31, 0x00}, 216, mmdvm.P25LDU},
		{"P25 terminator", []byte{0xE0, 0x16, 0x31, 0x00}, 18, mmdvm.P25LDU},
	} {
		pl := make([]byte, c.n)
		for i := range pl {
			pl[i] = byte(i + 1)
		}
		b, err := c.b(pl)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(b) != len(c.head)+c.n || !bytes.Equal(b[:4], c.head) || !bytes.Equal(b[4:], pl) {
			t.Errorf("%s: frame % X ..., %d bytes; want % X and the frame", c.name, b[:4], len(b), c.head)
		}
	}
	for name, b := range map[string]func([]byte) ([]byte, error){
		"YSF 119": mmdvm.YSFData, "YSF 121": mmdvm.YSFData,
		"NXDN 47": mmdvm.NXDNData, "NXDN 49": mmdvm.NXDNData,
		"P25 17": mmdvm.P25LDU, "P25 217": mmdvm.P25LDU, "P25 0": mmdvm.P25LDU,
	} {
		var n int
		for _, f := range strings.Fields(name)[1:] {
			for _, r := range f {
				n = n*10 + int(r-'0')
			}
		}
		if _, err := b(make([]byte, n)); err == nil {
			t.Errorf("%s: a frame of the wrong size was accepted", name)
		}
	}
	if !mmdvm.IsHatMode(mmdvm.ModeYSF) || mmdvm.IsHatMode(mmdvm.ModeDMR) {
		t.Error("IsHatMode")
	}
	if mmdvm.CommandName(mmdvm.CmdYSFLost) == "" {
		t.Error("no name for YSF_LOST")
	}
}

// A hat mode enables only its own mode, in simplex, and sets it.
func TestHatSetup(t *testing.T) {
	for _, mode := range []byte{mmdvm.ModeDStar, mmdvm.ModeYSF, mmdvm.ModeNXDN, mmdvm.ModeP25} {
		h, _ := hatStart(t, mode, true)
		st := h.m.State()
		if st.Duplex {
			t.Errorf("mode %d: duplex", mode)
		}
		if h.m.Count(mmdvm.CmdSetMode) == 0 {
			t.Errorf("mode %d: no SET_MODE", mode)
		}
		cfg := h.m.Commands()
		i := cmdIndex(cfg, mmdvm.CmdSetConfig)
		if i < 0 {
			t.Fatalf("mode %d: no SET_CONFIG", mode)
		}
		bit := map[byte]byte{mmdvm.ModeDStar: 0x01, mmdvm.ModeYSF: 0x04, mmdvm.ModeP25: 0x08, mmdvm.ModeNXDN: 0x10}[mode]
		if got := cfg[i].Payload[1]; got != bit {
			t.Errorf("mode %d: enabled modes %#x, want %#x", mode, got, bit)
		}
	}
}

// Codex finding: the firmware's receive layouts (a sync byte in front of
// YSF, NXDN and P25 frames, RSSI bytes after with SEND_RSSI_DATA) were
// rejected.
func TestHatRXLayouts(t *testing.T) {
	seq := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i + 1)
		}
		return b
	}
	for _, c := range []struct {
		name  string
		cmd   byte
		n     int // payload length
		start int // where the frame starts in it
		frame int // frame length, 0: rejected
	}{
		{"D-Star header", mmdvm.CmdDStarHeader, 41, 0, 41},
		{"D-Star header, RSSI", mmdvm.CmdDStarHeader, 43, 0, 41},
		{"D-Star header, 42", mmdvm.CmdDStarHeader, 42, 0, 0},
		{"D-Star data", mmdvm.CmdDStarData, 12, 0, 12},
		{"D-Star data, RSSI", mmdvm.CmdDStarData, 14, 0, 12},
		{"D-Star data, 13", mmdvm.CmdDStarData, 13, 0, 0},
		{"YSF", mmdvm.CmdYSFData, 121, 1, 120},
		{"YSF, RSSI", mmdvm.CmdYSFData, 123, 1, 120},
		{"YSF, no sync byte", mmdvm.CmdYSFData, 120, 0, 0},
		{"YSF, 122", mmdvm.CmdYSFData, 122, 0, 0},
		{"YSF, empty", mmdvm.CmdYSFData, 0, 0, 0},
		{"NXDN", mmdvm.CmdNXDNData, 49, 1, 48},
		{"NXDN, RSSI", mmdvm.CmdNXDNData, 51, 1, 48},
		{"NXDN, no sync byte", mmdvm.CmdNXDNData, 48, 0, 0},
		{"P25 LDU", mmdvm.CmdP25LDU, 217, 1, 216},
		{"P25 LDU, RSSI", mmdvm.CmdP25LDU, 219, 1, 216},
		{"P25 terminator", mmdvm.CmdP25LDU, 19, 1, 18},
		{"P25, too long", mmdvm.CmdP25LDU, 220, 0, 0},
		{"P25, sync byte only", mmdvm.CmdP25LDU, 1, 0, 0},
	} {
		p := seq(c.n)
		f, ok := mmdvm.HatRXFrame(c.cmd, p)
		switch {
		case c.frame == 0 && ok:
			t.Errorf("%s: %d bytes taken as a frame", c.name, len(f))
		case c.frame != 0 && (!ok || !bytes.Equal(f, p[c.start:c.start+c.frame])):
			t.Errorf("%s: frame % X (%v)", c.name, f, ok)
		}
	}
}

// rxLayout is one of the firmware's receive layouts: RSSI bytes after the
// frame (a SEND_RSSI_DATA build) or not, and the leading byte of a YSF,
// NXDN or P25 frame 1 (sync found in this frame) or 0 (carrying on).
type rxLayout struct{ rssi, noSync bool }

func (l rxLayout) set(m *fake.Modem) {
	m.SetRSSI(l.rssi)
	m.SetNoSync(l.noSync)
}

// forRSSI runs a receive test with every layout of the firmware.
func forRSSI(t *testing.T, run func(t *testing.T, l rxLayout)) {
	for _, l := range []rxLayout{{}, {rssi: true}, {noSync: true}, {rssi: true, noSync: true}} {
		name := map[bool]string{false: "plain", true: "RSSI"}[l.rssi] +
			map[bool]string{false: ",sync1", true: ",sync0"}[l.noSync]
		t.Run(name, func(t *testing.T) { run(t, l) })
	}
}

// ---- YSF ----

func ysfFrame(fi, fn, dt uint8) []byte {
	fr := make([]byte, ysf.FrameLen)
	copy(fr, ysf.Sync[:])
	ysf.FICH{FI: fi, CS: 2, FN: fn, FT: 6, DT: dt}.Encode(fr)
	return fr
}

func ysfHeader(fi uint8, src string) []byte {
	fr := ysfFrame(fi, 0, ysf.DTVDMode2)
	var c1, c2 [20]byte
	copy(c1[:], "ALL       "+src)
	ysf.WriteCSD(fr, c1, c2)
	return fr
}

func ysfDN(fn uint8, first int) []byte {
	fr := ysfFrame(ysf.FICommunications, fn, ysf.DTVDMode2)
	for j := 0; j < 5; j++ {
		var a [ysf.AMBELen]byte
		copy(a[:], ambeN(first+j))
		ysf.WriteVCH(fr, j, a)
	}
	return fr
}

// ysfVD1 is ysfDN in V/D mode 1.
func ysfVD1(fn uint8, first int) []byte {
	fr := ysfFrame(ysf.FICommunications, fn, ysf.DTVDMode1)
	var d [20]byte
	copy(d[:], "ALL       N0CALL    ")
	ysf.WriteVD1DCH(fr, d)
	for j := 0; j < 5; j++ {
		var a [ysf.AMBELen]byte
		copy(a[:], ambeN(first+j))
		ysf.WriteVD1VCH(fr, j, a)
	}
	return fr
}

func TestYSFRX(t *testing.T) { forRSSI(t, testYSFRX) }

func testYSFRX(t *testing.T, l rxLayout) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	l.set(h.m)
	inject := func(fr []byte) {
		t.Helper()
		if err := h.m.InjectYSF(fr); err != nil {
			t.Fatal(err)
		}
	}
	inject(ysfHeader(ysf.FIHeader, "N0CALL    "))
	inject(ysfDN(0, 0))
	inject(ysfDN(1, 5))
	inject(ysfHeader(ysf.FITerminator, "N0CALL    "))

	hd := h.s.expect(t, h.ctx, "header")
	if hd.h.Src != "N0CALL" {
		t.Errorf("source %q", hd.h.Src)
	}
	for i := 0; i < 10; i++ {
		e := h.s.expect(t, h.ctx, "voice")
		if e.f.Codec != network.CodecAMBE || !bytes.Equal(e.f.Data, ambeN(i)) || e.f.Call != hd.call {
			t.Fatalf("voice %d: %+v", i, e.f)
		}
	}
	h.s.expect(t, h.ctx, "end")
	if n := h.d.HatDropped(); n != 0 {
		t.Errorf("%d frames dropped in a DN call", n)
	}
}

// The DG-ID the radio transmits with is in the header, also of a call that is
// joined late.
func TestYSFRXDGID(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	head, voice := ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0)
	for _, fr := range [][]byte{head, voice} {
		f, _ := ysf.DecodeFICH(fr)
		f.DGID = 22
		f.Encode(fr)
	}
	for _, frames := range [][][]byte{{head, voice}, {voice}} {
		for _, fr := range append(frames, ysfHeader(ysf.FITerminator, "N0CALL    ")) {
			if err := h.m.InjectYSF(fr); err != nil {
				t.Fatal(err)
			}
		}
		if hd := h.s.expect(t, h.ctx, "header"); hd.h.DGID != 22 {
			t.Errorf("DG-ID %d", hd.h.DGID)
		}
		for range 5 {
			h.s.expect(t, h.ctx, "voice")
		}
		h.s.expect(t, h.ctx, "end")
	}
}

func TestYSFRXVoiceFRDropped(t *testing.T) {
	h, lb := hatStart(t, mmdvm.ModeYSF, true)
	for _, fr := range [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVW(1), ysfVW(2), ysfDN(3, 20)} {
		if err := h.m.InjectYSF(fr); err != nil {
			t.Fatal(err)
		}
	}
	h.s.expect(t, h.ctx, "header")
	// The VW frames carry no voice to the network: the next voice is the DN frame.
	for i := 0; i < 5; i++ {
		e := h.s.expect(t, h.ctx, "voice")
		if !bytes.Equal(e.f.Data, ambeN(20+i)) {
			t.Fatalf("voice %d after the VW frames: % X", i, e.f.Data)
		}
	}
	if h.d.HatDropped() == 0 {
		t.Error("no VW frame counted as dropped")
	}
	log := lb.String()
	if n := strings.Count(log, "Voice FR (VW) frame dropped"); n != 1 {
		t.Errorf("drop logged %d times, want once per call:\n%s", n, log)
	}
}

// TestYSFRXNoVoiceLogged: a transmission that gives no voice says in the log
// what it was made of, once; one that gives voice, a short key-up and a VW
// call do not.
func TestYSFRXNoVoiceLogged(t *testing.T) {
	const msg = "received without usable voice"
	head, term := ysfHeader(ysf.FIHeader, "N0CALL    "), ysfHeader(ysf.FITerminator, "N0CALL    ")
	comm := func(dt uint8) []byte { return ysfFrame(ysf.FICommunications, 1, dt) }
	bad := func() []byte { // no FICH, four sync bits wrong
		fr := comm(ysf.DTDataFRMode)
		for i := 5; i < 30; i++ {
			fr[i] ^= 0x5A
		}
		fr[0] ^= 0x0F
		return fr
	}
	for _, c := range []struct {
		name   string
		frames [][]byte
		want   []string // nil: nothing logged
	}{
		{"data call", [][]byte{head, comm(ysf.DTDataFRMode), comm(ysf.DTDataFRMode), term},
			[]string{"src=N0CALL", "frames=4", "headers=1", "terminators=1", "dataFR=2", "syncBER=0.0%", "raw=\"" + hex.EncodeToString(head) + " "}},
		{"unreadable", [][]byte{head, bad(), bad(), bad(), term}, []string{"unreadableFICH=3", "syncBER=6.0%", "worstSync=4/40"}},
		{"unreadable, no header", [][]byte{bad(), bad()}, []string{"src=\"\"", "unreadableFICH=2"}},
		{"headers only", [][]byte{head, head, head, head}, []string{"frames=4", "headers=4"}},
		{"DN", [][]byte{head, bad(), ysfDN(0, 0), term}, nil},
		{"V/D mode 1", [][]byte{head, bad(), ysfVD1(0, 0), term}, nil},
		{"key-up", [][]byte{head, term}, nil},
		{"VW", [][]byte{head, ysfVW(1), ysfVW(2), term}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, lb := hatStart(t, mmdvm.ModeYSF, true)
			for _, fr := range c.frames {
				if err := h.m.InjectYSF(fr); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.m.InjectHatLost(mmdvm.ModeYSF); err != nil {
				t.Fatal(err)
			}
			// A DN call after it: once its end is here, all before it is logged.
			for _, fr := range [][]byte{head, ysfDN(0, 40), term} {
				if err := h.m.InjectYSF(fr); err != nil {
					t.Fatal(err)
				}
			}
			for {
				e := h.s.next(t, h.ctx)
				if e.kind == "voice" && bytes.Equal(e.f.Data, ambeN(44)) {
					break
				}
			}
			h.s.expect(t, h.ctx, "end")
			log := lb.String()
			want := 0
			if c.want != nil {
				want = 1
			}
			if n := strings.Count(log, msg); n != want {
				t.Fatalf("logged %d times, want %d:\n%s", n, want, log)
			}
			for _, w := range c.want {
				if !strings.Contains(log, w) {
					t.Errorf("no %q in:\n%s", w, log)
				}
			}
		})
	}
}

func ysfVW(fn uint8) []byte {
	f := ysf.FICH{FI: ysf.FICommunications, CS: 2, FN: fn, FT: 6, DT: ysf.DTVoiceFRMode}
	fr := make([]byte, ysf.FrameLen)
	copy(fr, ysf.Sync[:])
	f.Encode(fr)
	for _, j := range ysf.VWBlocks(f) {
		var v [11]byte
		for i := range v {
			v[i] = byte(int(fn)*53 + j*29 + i*17 + 1)
		}
		ysf.WriteVW(fr, j, v)
	}
	return fr
}

// noFICH wipes a frame's FICH (the 25 bytes after the sync), so it no longer
// decodes and the hat has to go on without it.
func noFICH(t *testing.T, fr []byte) []byte {
	t.Helper()
	out := bytes.Clone(fr)
	for i := 5; i < 30; i++ {
		out[i] ^= 0xA5
	}
	if _, ok := ysf.DecodeFICH(out); ok {
		t.Fatal("the FICH still decodes")
	}
	return out
}

// A frame whose FICH is lost goes on as DN only after a confirmed DN frame
// in the call. After a VW frame (or with no communications frame yet) it is
// dropped: decoding it as DN would send VW bits to the network as AMBE.
func TestYSFRXLostFICH(t *testing.T) {
	cases := []struct {
		name   string
		frames func(t *testing.T) [][]byte
		voice  []int // the ambeN of each voice frame expected
	}{
		{"DN call", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0), noFICH(t, ysfDN(1, 5)), ysfDN(2, 10)}
		}, seq(0, 15)},
		{"VW-only call", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVW(0), noFICH(t, ysfVW(1)), noFICH(t, ysfDN(2, 30)), ysfVW(3)}
		}, nil},
		{"lost FICH before any communications frame", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), noFICH(t, ysfDN(0, 30)), ysfDN(1, 0)}
		}, seq(0, 5)},
		{"VW then DN", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVW(0), noFICH(t, ysfDN(1, 30)), ysfDN(2, 0), noFICH(t, ysfDN(3, 5))}
		}, seq(0, 10)},
		{"DN then VW", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0), ysfVW(1), noFICH(t, ysfDN(2, 30)), ysfDN(3, 5)}
		}, seq(0, 10)},
		// The radio switches to VW and the first VW frame's FICH is lost:
		// the last good frame was DN, but the payload is not DN.
		{"DN then a VW frame with no FICH", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0), noFICH(t, ysfVW(1)), noFICH(t, ysfVW(2)), ysfVW(3), ysfDN(4, 5)}
		}, seq(0, 10)},
		// The same for V/D mode 1, which has another layout than DN: a frame
		// with no FICH is read as the mode of the last good one.
		{"V/D mode 1 call", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVD1(0, 0), noFICH(t, ysfVD1(1, 5)), ysfVD1(2, 10)}
		}, seq(0, 15)},
		{"V/D mode 1 then a VW and a DN frame with no FICH", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVD1(0, 0), noFICH(t, ysfVW(1)), noFICH(t, ysfDN(2, 30)), ysfVD1(3, 5)}
		}, seq(0, 10)},
		{"V/D mode 1 then DN", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVD1(0, 0), ysfDN(1, 5), noFICH(t, ysfDN(2, 10))}
		}, seq(0, 15)},
		{"V/D mode 1 with no FICH and payload bit errors", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfVD1(0, 0), noFICH(t, ysfFlip(ysfVD1(1, 5), 25))}
		}, append(seq(0, 5), -1, -1, -1, -1, -1)},
		// A DN frame with no FICH and 5% bit errors in its payload (its data
		// channel fails) still passes; its voice is what the bit errors
		// leave of it (-1: any frame).
		{"DN with no FICH and payload bit errors", func(t *testing.T) [][]byte {
			return [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0), noFICH(t, ysfFlip(ysfDN(1, 5), 20))}
		}, append(seq(0, 5), -1, -1, -1, -1, -1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeYSF, true)
			for _, fr := range append(c.frames(t), ysfHeader(ysf.FITerminator, "N0CALL    ")) {
				if err := h.m.InjectYSF(fr); err != nil {
					t.Fatal(err)
				}
			}
			h.s.expect(t, h.ctx, "header")
			for i, n := range c.voice {
				e := h.s.expect(t, h.ctx, "voice")
				if n >= 0 && !bytes.Equal(e.f.Data, ambeN(n)) {
					t.Fatalf("voice %d: % X, want ambeN(%d)", i, e.f.Data, n)
				}
			}
			if e := h.s.next(t, h.ctx); e.kind != "end" {
				t.Fatalf("got %s event % X, want end (no voice from a frame that is not DN)", e.kind, e.f.Data)
			}
		})
	}
}

// ysfFlip flips every step-th bit of a frame's payload.
func ysfFlip(fr []byte, step int) []byte {
	out := bytes.Clone(fr)
	for i := ysf.PayloadOff * 8; i < len(out)*8; i += step {
		out[i/8] ^= 0x80 >> (i % 8)
	}
	return out
}

func seq(from, to int) []int {
	var s []int
	for i := from; i < to; i++ {
		s = append(s, i)
	}
	return s
}

func TestYSFRXLost(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	_ = h.m.InjectYSF(ysfHeader(ysf.FIHeader, "N0CALL    "))
	_ = h.m.InjectYSF(ysfDN(0, 0))
	_ = h.m.InjectHatLost(mmdvm.ModeYSF)
	h.s.expect(t, h.ctx, "header")
	for i := 0; i < 5; i++ {
		h.s.expect(t, h.ctx, "voice")
	}
	h.s.expect(t, h.ctx, "end")
}

func TestYSFTX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, false)
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, Src: "n0call"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ { // 5 fill one frame; 2 are padded with silence
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecAMBE, Data: ambeN(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecIMBE, Data: imbeN(0)}); !errors.Is(err, mmdvm.ErrBadFrame) {
		t.Errorf("IMBE voice: %v", err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdYSFData)) == 4 })
	fs := h.m.HatSent(mmdvm.CmdYSFData)
	want := []uint8{ysf.FIHeader, ysf.FICommunications, ysf.FICommunications, ysf.FITerminator}
	for i, fr := range fs {
		f, ok := ysf.DecodeFICH(fr)
		if !ok || f.FI != want[i] {
			t.Fatalf("frame %d: FICH %+v ok=%v", i, f, ok)
		}
	}
	csd, ok, _, _ := ysf.ReadCSD(fs[0])
	if !ok || !strings.HasPrefix(string(csd[10:]), "N0CALL") {
		t.Errorf("header source %q ok=%v", csd[10:], ok)
	}
	for k, base := range []int{0, 5} {
		for j := 0; j < 5; j++ {
			a, _ := ysf.ReadVCH(fs[1+k], j)
			if base+j < 7 && !bytes.Equal(a[:], ambeN(base+j)) {
				t.Errorf("frame %d AMBE %d: % X", 1+k, j, a)
			}
		}
	}
}

func TestHatTXInhibited(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2}); !errors.Is(err, mmdvm.ErrTXInhibited) {
		t.Errorf("StartTX on a receive-only hat: %v", err)
	}
	if n := len(h.m.HatSent(mmdvm.CmdYSFData)); n != 0 {
		t.Errorf("%d frames reached a receive-only modem", n)
	}
}

// ---- NXDN ----

func TestNXDNFrameRoundTrip(t *testing.T) {
	l3 := air.NewVCall(1997, 2002, true)
	var f [4][7]byte
	for i := range f {
		copy(f[i][:], ambeN(i))
	}
	for name, p := range map[string][air.PayloadLen]byte{
		"header":  air.BuildHeader(l3, 5),
		"voice":   air.BuildVoice(l3, 5, 1, f),
		"release": air.BuildHeader(l3.TxRel(), 5),
	} {
		rf := mmdvm.PayloadToRF(p)
		if len(rf) != air.FrameBytes {
			t.Fatalf("%s: %d bytes", name, len(rf))
		}
		got, ok := mmdvm.RFToPayload(rf)
		if !ok {
			t.Fatalf("%s: not decoded", name)
		}
		a, err1 := air.ParsePayload(p[:])
		b, err2 := air.ParsePayload(got[:])
		if err1 != nil || err2 != nil || a.Kind != b.Kind || !reflect.DeepEqual(a.Frames, b.Frames) {
			t.Errorf("%s: sent %+v (%v), got %+v (%v)", name, a, err1, b, err2)
		}
	}
	bad := mmdvm.PayloadToRF(air.BuildHeader(l3, 5))
	bad[0] ^= 0xFF
	if _, ok := mmdvm.RFToPayload(bad); ok {
		t.Error("a frame with a broken sync word was accepted")
	}
}

// stolenVoice is a voice frame whose first or second half carries a FACCH1
// message (the CRC is good) in place of two AMBE frames.
func stolenVoice(l3 air.Layer3, half int, f [4][7]byte) [air.PayloadLen]byte {
	p := air.BuildVoice(l3, 0, 0, f)
	opt := []int{air.StealFACCH1First, air.StealFACCH1Second}[half]
	p[0] = byte(air.NewLICH(air.RFCTRDCH, air.USCSACCHSS, opt, air.DirInbound))
	raw := air.FACCH1Raw(l3)
	h := p[5+14*half : 5+14*half+14]
	clear(h)
	copy(h, raw[:])
	return p
}

// Late entry: with no header heard, a voice frame whose stolen FACCH1 half
// is a VCALL starts the call with its units, and the other half's voice is
// kept. With no VCALL the call starts as unit 0 to 0.
func TestNXDNRXLateEntry(t *testing.T) {
	var f [4][7]byte
	for i := range f {
		copy(f[i][:], ambeN(i))
	}
	l3 := air.NewVCall(1997, 2002, true)
	for _, c := range []struct {
		name     string
		p        [air.PayloadLen]byte
		src, dst uint32
		voice    []int
	}{
		{"VCALL in the first half", stolenVoice(l3, 0, f), 1997, 2002, []int{2, 3}},
		{"VCALL in the second half", stolenVoice(l3, 1, f), 1997, 2002, []int{0, 1}},
		{"no VCALL", air.BuildVoice(l3, 0, 0, f), 0, 0, []int{0, 1, 2, 3}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			for _, p := range [][air.PayloadLen]byte{c.p, air.BuildHeader(l3.TxRel(), 0)} {
				if err := h.m.InjectNXDN(mmdvm.PayloadToRF(p)); err != nil {
					t.Fatal(err)
				}
			}
			hd := h.s.expect(t, h.ctx, "header")
			if hd.h.SrcID != c.src || hd.h.TG != c.dst || hd.h.Private {
				t.Errorf("header %+v, want %d to %d", hd.h, c.src, c.dst)
			}
			for _, i := range c.voice {
				if e := h.s.expect(t, h.ctx, "voice"); !bytes.Equal(e.f.Data, f[i][:]) {
					t.Fatalf("voice % X, want frame %d", e.f.Data, i)
				}
			}
			if e := h.s.next(t, h.ctx); e.kind != "end" || e.call != hd.call {
				t.Fatalf("got %s event (call %d), want the end of call %d", e.kind, e.call, hd.call)
			}
		})
	}
}

// A private call stays private in the last call once it has ended.
func TestNXDNRXPrivateLastCall(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, true)
	l3 := air.NewVCall(1997, 2002, false)
	var f [4][7]byte
	for _, p := range [][air.PayloadLen]byte{air.BuildHeader(l3, 0), air.BuildVoice(l3, 0, 0, f), air.BuildHeader(l3.TxRel(), 0)} {
		if err := h.m.InjectNXDN(mmdvm.PayloadToRF(p)); err != nil {
			t.Fatal(err)
		}
	}
	if hd := h.s.expect(t, h.ctx, "header"); !hd.h.Private {
		t.Errorf("header %+v", hd.h)
	}
	for h.s.next(t, h.ctx).kind != "end" {
	}
	if l := h.d.Status().LastRXCall; l == nil || l.Src != 1997 || l.Dst != 2002 || !l.Private {
		t.Errorf("last call %+v", l)
	}
}

func TestNXDNRX(t *testing.T) { forRSSI(t, testNXDNRX) }

func testNXDNRX(t *testing.T, l rxLayout) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, true)
	l.set(h.m)
	l3 := air.NewVCall(1997, 2002, true)
	var f [4][7]byte
	for i := range f {
		copy(f[i][:], ambeN(i))
	}
	for _, p := range [][air.PayloadLen]byte{air.BuildHeader(l3, 0), air.BuildVoice(l3, 0, 0, f), air.BuildHeader(l3.TxRel(), 0)} {
		if err := h.m.InjectNXDN(mmdvm.PayloadToRF(p)); err != nil {
			t.Fatal(err)
		}
	}
	hd := h.s.expect(t, h.ctx, "header")
	if hd.h.SrcID != 1997 || hd.h.TG != 2002 || hd.h.Private {
		t.Errorf("header %+v", hd.h)
	}
	for i := 0; i < 4; i++ {
		e := h.s.expect(t, h.ctx, "voice")
		if e.f.Codec != network.CodecAMBE || !bytes.Equal(e.f.Data, f[i][:]) {
			t.Fatalf("voice %d: % X, want % X", i, e.f.Data, f[i])
		}
	}
	h.s.expect(t, h.ctx, "end")
}

func TestNXDNTX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, false)
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, SrcID: 1997, TG: 2002}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecAMBE, Data: ambeN(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdNXDNData)) == 4 })
	fs := h.m.HatSent(mmdvm.CmdNXDNData)
	var kinds []air.Kind
	var got [][]byte
	for _, fr := range fs {
		p, ok := mmdvm.RFToPayload(fr)
		if !ok {
			t.Fatal("a transmitted frame does not decode")
		}
		pr, err := air.ParsePayload(p[:])
		if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, pr.Kind)
		if pr.Kind == air.KindVoice {
			for _, a := range pr.Frames {
				got = append(got, append([]byte(nil), a[:]...))
			}
		}
		if pr.Kind == air.KindVCall && (pr.L3.Src() != 1997 || pr.L3.Dst() != 2002 || !pr.L3.IsGroup()) {
			t.Errorf("header call %d to %d", pr.L3.Src(), pr.L3.Dst())
		}
	}
	if kinds[0] != air.KindVCall || kinds[3] != air.KindTxRel {
		t.Errorf("frame kinds %v", kinds)
	}
	for i := 0; i < 8; i++ {
		if i >= len(got) || !bytes.Equal(got[i], ambeN(i)) {
			t.Errorf("AMBE %d differs", i)
		}
	}
}

// ---- P25 ----

func p25LC(src, dst uint32, unit bool) []byte {
	lc := make([]byte, p25air.LCLen)
	if unit {
		lc[0] = p25.LCFUnit
	}
	lc[3], lc[4], lc[5] = byte(dst>>16), byte(dst>>8), byte(dst)
	lc[6], lc[7], lc[8] = byte(src>>16), byte(src>>8), byte(src)
	return lc
}

func p25Voice(base int) (v [9][11]byte) {
	for i := range v {
		copy(v[i][:], imbeN(base+i))
	}
	return
}

func TestP25RX(t *testing.T) { forRSSI(t, testP25RX) }

func testP25RX(t *testing.T, l rxLayout) {
	h, _ := hatStart(t, mmdvm.ModeP25, true)
	l.set(h.m)
	nac := uint16(mmdvm.DefaultP25NAC)
	other := p25air.EncodeLDU(0x123, p25air.DUIDLDU1, p25Voice(100), p25LC(7, 8, false), [2]byte{})
	l1 := p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(0), p25LC(1234567, 2002, false), [2]byte{})
	l2 := p25air.EncodeLDU(nac, p25air.DUIDLDU2, p25Voice(9), make([]byte, p25air.ESLen), [2]byte{})
	for _, fr := range [][]byte{other, l1, l2, p25air.EncodeTDU(nac)} {
		if err := h.m.InjectP25(fr); err != nil {
			t.Fatal(err)
		}
	}
	hd := h.s.expect(t, h.ctx, "header")
	if hd.h.SrcID != 1234567 || hd.h.TG != 2002 || hd.h.Private {
		t.Errorf("header %+v (the other NAC's call must not show)", hd.h)
	}
	for i := 0; i < 18; i++ {
		e := h.s.expect(t, h.ctx, "voice")
		if e.f.Codec != network.CodecIMBE || !bytes.Equal(e.f.Data, imbeN(i)) {
			t.Fatalf("voice %d: % X", i, e.f.Data)
		}
	}
	h.s.expect(t, h.ctx, "end")
}

// A P25 radio slightly off frequency: the sync comes with bit errors (the
// modem allows some and passes them on) and so do the NID and the rest. The
// call comes through.
func TestP25RXWithBitErrors(t *testing.T) {
	h, lb := hatStart(t, mmdvm.ModeP25, true)
	nac := uint16(mmdvm.DefaultP25NAC)
	for _, fr := range [][]byte{
		p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(0), p25LC(1234567, 2002, false), [2]byte{}),
		p25air.EncodeLDU(nac, p25air.DUIDLDU2, p25Voice(9), make([]byte, p25air.ESLen), [2]byte{}),
		p25air.EncodeTDU(nac),
	} {
		for i := 7; i < len(fr)*8; i += 40 { // 2.5 % of the bits
			fr[i/8] ^= 0x80 >> (i % 8)
		}
		if err := h.m.InjectP25(fr); err != nil {
			t.Fatal(err)
		}
	}
	if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 1234567 || hd.h.TG != 2002 {
		t.Errorf("header %+v", hd.h)
	}
	for i := 0; i < 18; i++ {
		h.s.expect(t, h.ctx, "voice")
	}
	h.s.expect(t, h.ctx, "end")
	if !strings.Contains(lb.String(), "P25 transmission received") {
		t.Errorf("no summary in the log:\n%s", lb)
	}
}

// A P25 transmission that shows no call says why in the log, once.
func TestP25RXIgnoredIsLogged(t *testing.T) {
	noise := bytes.Repeat([]byte{0x5A, 0xC3, 0x0F}, p25air.LDULen/3)
	for _, c := range []struct {
		name  string
		frame []byte
		want  string
	}{
		{"another NAC", p25air.EncodeLDU(0x123, p25air.DUIDLDU1, p25Voice(0), p25LC(7, 8, false), [2]byte{}), "NAC 123, this hat is set to 293"},
		{"unreadable", noise, "too many bit errors"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, lb := hatStart(t, mmdvm.ModeP25, true)
			for i := 0; i < 4; i++ {
				if err := h.m.InjectP25(c.frame); err != nil {
					t.Fatal(err)
				}
			}
			// a call after them: they have been handled when it shows
			if err := h.m.InjectP25(p25air.EncodeLDU(mmdvm.DefaultP25NAC, p25air.DUIDLDU1, p25Voice(0), p25LC(1234567, 2002, false), [2]byte{})); err != nil {
				t.Fatal(err)
			}
			if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 1234567 {
				t.Errorf("header %+v", hd.h)
			}
			if n := strings.Count(lb.String(), c.want); n != 1 {
				t.Errorf("logged %d times, want once:\n%s", n, lb)
			}
		})
	}
}

// An explicit NAC 0 is a real NAC: the driver keeps it (it used to turn it
// into 0x293), so the default NAC's calls are filtered out and NAC 0 calls
// come through, and transmitted frames carry NAC 0.
func TestP25NACZeroIsKept(t *testing.T) {
	h, _ := hatStartWith(t, mmdvm.ModeP25, false, func(s *mmdvm.Settings) { s.P25NAC = 0 })
	def := p25air.EncodeLDU(mmdvm.DefaultP25NAC, p25air.DUIDLDU1, p25Voice(100), p25LC(7, 8, false), [2]byte{})
	l1 := p25air.EncodeLDU(0, p25air.DUIDLDU1, p25Voice(0), p25LC(1234567, 2002, false), [2]byte{})
	for _, fr := range [][]byte{def, l1, p25air.EncodeTDU(0)} {
		if err := h.m.InjectP25(fr); err != nil {
			t.Fatal(err)
		}
	}
	if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 1234567 || hd.h.TG != 2002 {
		t.Errorf("header %+v (the NAC 0x293 call must not show)", hd.h)
	}
	for i := 0; i < 9; i++ {
		h.s.expect(t, h.ctx, "voice")
	}
	h.s.expect(t, h.ctx, "end")

	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, SrcID: 1234567, TG: 2002}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 9; i++ {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecIMBE, Data: imbeN(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdP25LDU)) >= 1 })
	if n, _, ok := p25air.ParseHeader(h.m.HatSent(mmdvm.CmdP25LDU)[0]); !ok || n != 0 {
		t.Errorf("sent NAC %#x ok=%v, want 0", n, ok)
	}
}

// Only a voice call link control (group LCF 0x00, unit to unit LCF 0x03)
// names the caller. Another format in an LDU1 (here a channel grant, 0x02, a
// protected group LC, 0x80, and a manufacturer's 0x4F) neither replaces the
// caller of a running call nor starts a call with its bytes; its voice still
// plays.
func TestP25RXOtherLinkControl(t *testing.T) {
	nac := uint16(mmdvm.DefaultP25NAC)
	other := func(lcf byte) []byte {
		lc := p25LC(0x030405, 0x000102, false)
		lc[0] = lcf
		return lc
	}
	ldu1 := func(lc []byte, base int) []byte {
		return p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(base), lc, [2]byte{})
	}
	ldu2 := func(base int) []byte {
		return p25air.EncodeLDU(nac, p25air.DUIDLDU2, p25Voice(base), make([]byte, p25air.ESLen), [2]byte{})
	}
	t.Run("mid call", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeP25, true)
		frames := [][]byte{ldu1(p25LC(1234567, 2002, false), 0), ldu2(9)}
		for i, lcf := range []byte{0x02, 0x80, 0x4F} {
			frames = append(frames, ldu1(other(lcf), 18+18*i), ldu2(27+18*i))
		}
		for _, fr := range append(frames, p25air.EncodeTDU(nac)) {
			if err := h.m.InjectP25(fr); err != nil {
				t.Fatal(err)
			}
		}
		hd := h.s.expect(t, h.ctx, "header")
		if hd.h.SrcID != 1234567 || hd.h.TG != 2002 {
			t.Errorf("header %+v", hd.h)
		}
		for i := 0; i < 72; i++ {
			if e := h.s.next(t, h.ctx); e.kind != "voice" || e.call != hd.call || !bytes.Equal(e.f.Data, imbeN(i)) {
				t.Fatalf("event %d: %s call %d (a link control that is not a voice call must not start a call)", i, e.kind, e.call)
			}
		}
		h.s.expect(t, h.ctx, "end")
		if l := h.d.Status().LastRXCall; l == nil || l.Src != 1234567 || l.Dst != 2002 {
			t.Errorf("last call %+v", l)
		}
	})
	t.Run("at the start", func(t *testing.T) {
		h, _ := hatStart(t, mmdvm.ModeP25, true)
		for _, fr := range [][]byte{ldu1(other(0x02), 0), ldu2(9), p25air.EncodeTDU(nac)} {
			if err := h.m.InjectP25(fr); err != nil {
				t.Fatal(err)
			}
		}
		if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 0 || hd.h.TG != 0 {
			t.Errorf("header %+v, want unit 0 to 0 (the grant's bytes are not a caller)", hd.h)
		}
	})
}

// A group link control's talkgroup is 16 bits (octets 4 and 5, as
// MMDVMHost reads it); octet 3 is not part of it. A unit to unit call's
// destination is 24 bits.
func TestP25RXLinkControlFields(t *testing.T) {
	nac := uint16(mmdvm.DefaultP25NAC)
	for _, c := range []struct {
		name    string
		lc      []byte
		dst     uint32
		private bool
	}{
		{"group", func() []byte { l := p25LC(1234567, 2002, false); l[3] = 0x55; return l }(), 2002, false},
		{"unit to unit", p25LC(1234567, 0x123456, true), 0x123456, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeP25, true)
			for _, fr := range [][]byte{p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(0), c.lc, [2]byte{}), p25air.EncodeTDU(nac)} {
				if err := h.m.InjectP25(fr); err != nil {
					t.Fatal(err)
				}
			}
			if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 1234567 || hd.h.TG != c.dst || hd.h.Private != c.private {
				t.Errorf("header %+v", hd.h)
			}
			for h.s.next(t, h.ctx).kind != "end" {
			}
			if l := h.d.Status().LastRXCall; l == nil || l.Dst != c.dst || l.Private != c.private {
				t.Errorf("last call %+v, want private=%v", l, c.private)
			}
		})
	}
}

func TestP25TX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeP25, false)
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, SrcID: 1234567, TG: 2002}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 18; i++ {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecIMBE, Data: imbeN(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: ambeN(0)}); !errors.Is(err, mmdvm.ErrBadFrame) {
		t.Errorf("AMBE voice: %v", err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdP25LDU)) == 3 })
	fs := h.m.HatSent(mmdvm.CmdP25LDU)
	nac := uint16(mmdvm.DefaultP25NAC)
	for i, want := range []uint8{p25air.DUIDLDU1, p25air.DUIDLDU2, p25air.DUIDTDU} {
		n, duid, ok := p25air.ParseHeader(fs[i])
		if !ok || n != nac || duid != want {
			t.Fatalf("frame %d: nac %#x duid %#x ok=%v", i, n, duid, ok)
		}
	}
	for i := 0; i < 2; i++ {
		l, ok := p25air.DecodeLDU(fs[i])
		if !ok {
			t.Fatalf("LDU %d does not decode", i)
		}
		for j, v := range l.Voice {
			if !bytes.Equal(v[:], imbeN(9*i+j)) {
				t.Errorf("LDU %d voice %d differs", i, j)
			}
		}
		if i == 0 {
			if !l.InfoOK || !bytes.Equal(l.Info, p25LC(1234567, 2002, false)) {
				t.Errorf("LDU1 link control % X ok=%v", l.Info, l.InfoOK)
			}
		}
	}
	if len(fs[2]) != p25air.TDULen {
		t.Errorf("TDU is %d bytes", len(fs[2]))
	}
}

// ---- level (network.VoiceFrame.GainDb) ----

// levelFrame is a voice frame with pitch index 40 and a mid-scale gain index (a steady
// loud frame), the other bits 0.
func levelFrame() dmr.AMBE {
	var f dmr.AMBE
	for _, p := range []int{8, 11} { // a mid-scale gain index, with room to boost
		f[p>>3] |= 0x80 >> (p & 7)
	}
	for _, p := range []int{2, 4} { // pitch 40 (0101000, MSB first)
		f[p>>3] |= 0x80 >> (p & 7)
	}
	return f
}

// callDb is the level of a call, dB on the gain scale (dmr.GainMeter median).
func callDb(frames []dmr.AMBE) float64 {
	var m dmr.GainMeter
	for _, f := range frames {
		m.Add(f)
	}
	return m.Result().MedianDb
}

// hatLevelCall transmits 20 loud frames with GainDb gain on a hat, and returns
// the frames that reached the modem, in order.
func hatLevelCall(t *testing.T, hat byte, gain float64) (sent []dmr.AMBE, lb *logBuf) {
	t.Helper()
	h, lb := hatStart(t, hat, false)
	hdr := network.CallHeader{Call: 1, Slot: 2, Src: "N0CALL", SrcID: 1234, TG: 2002}
	if err := h.d.StartTX(hdr); err != nil {
		t.Fatal(err)
	}
	f := levelFrame()
	const n = 20
	for i := 0; i < n; i++ {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecAMBE, Data: f[:], GainDb: gain}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	switch hat {
	case mmdvm.ModeYSF:
		h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdYSFData)) == n/5+2 })
		for _, fr := range h.m.HatSent(mmdvm.CmdYSFData) {
			if f, ok := ysf.DecodeFICH(fr); !ok || f.FI != ysf.FICommunications {
				continue
			}
			for j := 0; j < 5; j++ {
				a, _ := ysf.ReadVCH(fr, j)
				sent = append(sent, dmr.AMBE(a))
			}
		}
	case mmdvm.ModeNXDN:
		h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdNXDNData)) == n/4+2 })
		for _, fr := range h.m.HatSent(mmdvm.CmdNXDNData) {
			p, ok := mmdvm.RFToPayload(fr)
			if !ok {
				t.Fatal("a transmitted frame does not decode")
			}
			pr, err := air.ParsePayload(p[:])
			if err != nil {
				t.Fatal(err)
			}
			if pr.Kind == air.KindVoice {
				for _, a := range pr.Frames {
					sent = append(sent, dmr.AMBE(a))
				}
			}
		}
	}
	if len(sent) != n {
		t.Fatalf("%d voice frames reached the modem, want %d", len(sent), n)
	}
	return sent, lb
}

// A YSF or NXDN hat applies network.VoiceFrame.GainDb to the AMBE+2 frames it
// transmits, as DMR does: GainDb 0 leaves the frames as they are, and a cut
// or a boost moves the call's level by about that much.
func TestHatAppliesGainDb(t *testing.T) {
	for _, hat := range []struct {
		name string
		mode byte
	}{{"YSF", mmdvm.ModeYSF}, {"NXDN", mmdvm.ModeNXDN}} {
		plain, _ := hatLevelCall(t, hat.mode, 0)
		f := levelFrame()
		for i, a := range plain {
			if a != f && !(hat.mode == mmdvm.ModeNXDN && a[6] != f[6]) {
				t.Fatalf("%s: GainDb 0 changed frame %d", hat.name, i)
			}
		}
		base := callDb(plain)
		for _, gain := range []float64{-12, -6, 3} {
			got, _ := hatLevelCall(t, hat.mode, gain)
			if d := callDb(got) - base; math.Abs(d-gain) > 2 {
				t.Errorf("%s: GainDb %v moved the level by %.1f dB", hat.name, gain, d)
			}
		}
	}
}

// The total cut is limited to -24 dB on a YSF or NXDN hat, logged once (at debug level).
func TestHatGainDbCutIsCapped(t *testing.T) {
	for _, hat := range []byte{mmdvm.ModeYSF, mmdvm.ModeNXDN} {
		plain, _ := hatLevelCall(t, hat, 0)
		got, lb := hatLevelCall(t, hat, -40)
		if d := callDb(got) - callDb(plain); d < -26 || d > -21 {
			t.Errorf("hat %d: a -40 dB request moved the level by %.1f dB, want about -24", hat, d)
		}
		if n := strings.Count(lb.String(), "level cut limited"); n != 1 {
			t.Errorf("hat %d: the cap was logged %d times, want once", hat, n)
		}
	}
}

// p25LevelCall transmits nine IMBE frames with GainDb gain on a P25 hat whose
// radio volume is level, set to mid before the last three, and returns them
// as they went out.
func p25LevelCall(t *testing.T, level, mid int, gain float64) [9][11]byte {
	t.Helper()
	h, _ := hatStartWith(t, mmdvm.ModeP25, false, func(s *mmdvm.Settings) {
		s.P25NAC, s.VoiceLevelDb = mmdvm.DefaultP25NAC, level
	})
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, SrcID: 1234567, TG: 2002}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 9; i++ {
		if i == 6 {
			h.d.SetVoiceLevelDb(mid)
		}
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: network.CodecIMBE, Data: imbeN(i), GainDb: gain}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdP25LDU)) >= 1 })
	l, ok := p25air.DecodeLDU(h.m.HatSent(mmdvm.CmdP25LDU)[0])
	if !ok {
		t.Fatal("LDU does not decode")
	}
	return l.Voice
}

// A P25 hat applies the radio volume and GainDb to the IMBE frames it
// transmits, limited to -24 dB in all; at 0 dB they go out as they came. A
// change of the volume applies from the next frame.
func TestP25VoiceLevel(t *testing.T) {
	for _, c := range []struct {
		level, mid int
		gain       float64
		want, wmid float64
	}{
		{0, 0, 0, 0, 0},
		{-12, -12, 0, -12, -12},
		{0, -12, 0, 0, -12},
		{-6, -6, -6, -12, -12},
		{-20, -20, -20, -24, -24},
	} {
		for i, v := range p25LevelCall(t, c.level, c.mid, c.gain) {
			want := c.want
			if i >= 6 {
				want = c.wmid
			}
			if v != imbe.ShiftGain([11]byte(imbeN(i)), want) {
				t.Errorf("volume %d then %d, GainDb %v: frame %d is not shifted by %v dB", c.level, c.mid, c.gain, i, want)
			}
		}
	}
}

// ---- D-Star ----

func dstarStart(t *testing.T, rxOnly bool) (*harness, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	h := start(t, fake.Options{AnyFrequency: true, AutoDrain: true}, func(s *mmdvm.Settings) {
		s.Hat = mmdvm.ModeDStar
		s.Callsign = "n0call"
		s.Freq = rxFreq
		s.RXOnly = rxOnly
		s.AllowTX = !rxOnly
		s.Logger = slog.New(slog.NewTextHandler(io.Writer(lb), &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	h.waitOpen()
	h.waitModem(func(s fake.State) bool { return s.Mode == mmdvm.ModeDStar })
	return h, lb
}

func dstarHdr(rpt1, rpt2, ur, my, sfx string, flag byte) []byte {
	b := dstar.Header{Flags: [3]byte{flag}, RPT1: rpt1, RPT2: rpt2, UR: ur, MY: my, Suffix: sfx}.Marshal()
	return b[:]
}

func dstarFrame(i int) []byte {
	f := make([]byte, dstar.FrameLen)
	for j := range f {
		f[j] = byte(i*7 + j + 1)
	}
	dstar.SetSync(f, i)
	return f
}

func TestDStarFrames(t *testing.T) {
	if _, err := mmdvm.DStarHeader(make([]byte, 39)); err == nil {
		t.Error("a short D-Star header was accepted")
	}
	b, err := mmdvm.DStarData(make([]byte, 12))
	if err != nil || b[2] != 0x11 || len(b) != 15 {
		t.Errorf("DSTAR_DATA % X %v", b, err)
	}
	if b := mmdvm.DStarEOT(); len(b) != 3 || b[2] != 0x13 {
		t.Errorf("DSTAR_EOT % X", b)
	}
	if !mmdvm.IsHatMode(mmdvm.ModeDStar) || mmdvm.CommandName(mmdvm.CmdDStarHeader) != "DSTAR_HEADER" {
		t.Error("D-Star hat mode")
	}
	// MMDVMHost's command bytes for the other hat modes.
	for c, want := range map[byte]byte{mmdvm.CmdYSFData: 0x20, mmdvm.CmdYSFLost: 0x21,
		mmdvm.CmdNXDNData: 0x40, mmdvm.CmdNXDNLost: 0x41, mmdvm.CmdDStarLost: 0x12} {
		if c != want {
			t.Errorf("command %#x, want %#x", c, want)
		}
	}
}

func TestDStarRX(t *testing.T) { forRSSI(t, testDStarRX) }

func testDStarRX(t *testing.T, l rxLayout) {
	h, lb := dstarStart(t, true)
	l.set(h.m)
	inject := func(b []byte, hdr bool) {
		t.Helper()
		var err error
		if hdr {
			err = h.m.InjectDStarHeader(b)
		} else {
			err = h.m.InjectDStar(b)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	// Calls that are not passed on: through another repeater, with an
	// echo command, and a data call.
	inject(dstarHdr("W1AW   B", "W1AW   G", dstar.CQ, "N0CALL", "", dstar.FlagRepeater), true)
	inject(dstarFrame(0), false)
	_ = h.m.InjectDStarEOT()
	inject(dstarHdr("N0CALL B", "N0CALL G", "       E", "N0CALL", "", dstar.FlagRepeater), true)
	inject(dstarFrame(0), false)
	_ = h.m.InjectHatLost(mmdvm.ModeDStar)
	inject(dstarHdr("N0CALL C", "N0CALL G", dstar.CQ, "N0CALL", "", dstar.FlagRepeater|dstar.FlagData), true)
	_ = h.m.InjectDStarEOT()

	inject(dstarHdr("N0CALL C", "N0CALL G", dstar.CQ, "N0CALL", "ID51", dstar.FlagRepeater), true)
	for i := 0; i < 25; i++ {
		inject(dstarFrame(i), false)
	}
	_ = h.m.InjectDStarEOT()

	hd := h.s.expect(t, h.ctx, "header")
	if hd.h.Src != "N0CALL" || hd.h.Suffix != "ID51" {
		t.Errorf("header %+v", hd.h)
	}
	for i := 0; i < 25; i++ {
		e := h.s.expect(t, h.ctx, "voice")
		if e.f.Codec != network.CodecDStar || !bytes.Equal(e.f.Data, dstarFrame(i)) || e.f.Call != hd.call {
			t.Fatalf("voice %d: %+v", i, e.f)
		}
	}
	h.s.expect(t, h.ctx, "end")
	log := lb.String()
	for _, w := range []string{"another repeater", "UR other than CQCQCQ", "data call"} {
		if !strings.Contains(log, w) {
			t.Errorf("no %q in the log:\n%s", w, log)
		}
	}
}

func TestDStarRXLost(t *testing.T) {
	h, _ := dstarStart(t, true)
	_ = h.m.InjectDStarHeader(dstarHdr("N0CALL B", "N0CALL G", dstar.CQ, "N0CALL", "", dstar.FlagRepeater))
	_ = h.m.InjectDStar(dstarFrame(0))
	_ = h.m.InjectHatLost(mmdvm.ModeDStar)
	h.s.expect(t, h.ctx, "header")
	h.s.expect(t, h.ctx, "voice")
	h.s.expect(t, h.ctx, "end")
}

// A link or unlink command in UR is reported when the radio unkeys, not
// before, and its voice goes nowhere.
func TestDStarCommand(t *testing.T) {
	h, _ := dstarStart(t, true)
	key := func(rpt1, ur, my string, bad bool) {
		t.Helper()
		b := dstarHdr(rpt1, "N0CALL G", ur, my, "", dstar.FlagRepeater)
		if bad {
			b[39] ^= 0xFF
		}
		if err := h.m.InjectDStarHeader(b); err != nil {
			t.Fatal(err)
		}
		_ = h.m.InjectDStar(dstarFrame(0))
	}
	want := func(from, cmd string) {
		t.Helper()
		if e := h.s.expect(t, h.ctx, "dstar"); e.h.Src != from || e.ds.String() != cmd {
			t.Fatalf("%s from %q, want %s from %q", e.ds, e.h.Src, cmd, from)
		}
	}
	key("N0CALL B", "REF001CL", "N1CALL", false)
	time.Sleep(50 * time.Millisecond)
	if n := len(h.s.ch); n != 0 {
		t.Fatalf("%d events while the radio is keyed", n)
	}
	_ = h.m.InjectDStarEOT()
	want("N1CALL", "link to REF001 C")
	key("N0CALL B", "       U", "N0CALL", false)
	_ = h.m.InjectHatLost(mmdvm.ModeDStar)
	want("N0CALL", "unlink")
	// The end was missed: the next call ends it.
	key("N0CALL B", "XRF757AL", "N0CALL", false)
	key("N0CALL B", "DCS001BL", "N0CALL", false)
	want("N0CALL", "link to XRF757 A")
	_ = h.m.InjectDStarEOT()
	want("N0CALL", "link to DCS001 B")
	// Another node's command, and one heard with errors, do nothing.
	key("W1AW   B", "REF001CL", "N0CALL", false)
	_ = h.m.InjectDStarEOT()
	key("N0CALL B", "REF001CL", "N0CALL", true)
	_ = h.m.InjectDStarEOT()
	key("N0CALL B", dstar.CQ, "N0CALL", false)
	_ = h.m.InjectDStarEOT()
	h.s.expect(t, h.ctx, "header")
	h.s.expect(t, h.ctx, "voice")
	h.s.expect(t, h.ctx, "end")
}

// Silence ends a command whose end was missed.
func TestDStarCommandTimeout(t *testing.T) {
	h := start(t, fake.Options{AnyFrequency: true, AutoDrain: true}, func(s *mmdvm.Settings) {
		s.Hat, s.Callsign, s.Freq = mmdvm.ModeDStar, "N0CALL", rxFreq
		s.RXOnly, s.AllowTX = true, false
		s.RXTimeout = 100 * time.Millisecond
	})
	h.waitOpen()
	h.waitModem(func(s fake.State) bool { return s.Mode == mmdvm.ModeDStar })
	_ = h.m.InjectDStarHeader(dstarHdr("N0CALL B", "N0CALL G", "REF001CL", "N0CALL", "", dstar.FlagRepeater))
	if e := h.s.expect(t, h.ctx, "dstar"); e.ds.String() != "link to REF001 C" {
		t.Errorf("%+v", e.ds)
	}
}

func TestDStarTX(t *testing.T) {
	h, _ := dstarStart(t, false)
	// The module comes from the last call heard for this node.
	_ = h.m.InjectDStarHeader(dstarHdr("N0CALL C", "N0CALL G", dstar.CQ, "N0CALL", "", dstar.FlagRepeater))
	_ = h.m.InjectDStarEOT()
	h.s.expect(t, h.ctx, "header")
	h.s.expect(t, h.ctx, "end")

	if err := h.d.StartTX(network.CallHeader{Call: 1, Src: "w1aw", Suffix: "ID51"}); err != nil {
		t.Fatal(err)
	}
	// The network's frames start mid-superframe: the hat counts from the
	// first sync frame it sees.
	for i := 3; i < 30; i++ {
		f := make([]byte, dstar.FrameLen)
		copy(f, dstarFrame(i))
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecDStar, Data: f}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: ambeN(0)}); !errors.Is(err, mmdvm.ErrBadFrame) {
		t.Errorf("AMBE voice: %v", err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdDStarEOT)) == 1 })
	hs := h.m.HatSent(mmdvm.CmdDStarHeader)
	if len(hs) != 1 {
		t.Fatalf("%d headers", len(hs))
	}
	hdr, err := dstar.UnmarshalHeader(hs[0])
	if err != nil || hdr.RPT1 != "N0CALL C" || hdr.RPT2 != "N0CALL C" || hdr.UR != dstar.CQ ||
		dstar.Trim(hdr.MY) != "W1AW" || hdr.Suffix != "ID51" || !hdr.Repeater() {
		t.Errorf("header %+v %v", hdr, err)
	}
	ds := h.m.HatSent(mmdvm.CmdDStarData)
	if len(ds) != 27 {
		t.Fatalf("%d frames", len(ds))
	}
	for k, f := range ds {
		i := k + 3
		if !bytes.Equal(f[:dstar.AMBELen], dstarFrame(i)[:dstar.AMBELen]) {
			t.Errorf("frame %d AMBE % X", k, f)
		}
		// The first frame after the header carries sync; then the count
		// follows the network's sync (frame 21).
		if want := k == 0 || k == 18; dstar.IsSync(f) != want {
			t.Errorf("frame %d sync %v", k, !want)
		}
	}
}

// A text goes out in the slow data of the call it is for, and of no other.
func TestDStarTXText(t *testing.T) {
	h, _ := dstarStart(t, false)
	send := func(call uint64, text string) (types int) {
		t.Helper()
		if err := h.d.StartTX(network.CallHeader{Call: call, Src: "W1AW"}); err != nil {
			t.Fatal(err)
		}
		if h.d.SetTXText(call+1, "wrong") || !h.d.SetTXText(call, text) {
			t.Fatal("SetTXText")
		}
		n := len(h.m.HatSent(mmdvm.CmdDStarData))
		for i := range 42 {
			f := dstar.NullFrame(i)
			if err := h.d.WriteVoice(network.VoiceFrame{Call: call, Codec: network.CodecDStar, Data: f[:]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.d.EndTX(2); err != nil {
			t.Fatal(err)
		}
		h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdDStarData)) == n+42 })
		for i, f := range h.m.HatSent(mmdvm.CmdDStarData)[n:] {
			if i%2 == 0 && i > 21 && f[9]^dstar.Scrambler[0] == 0x40|byte(types) {
				types++
			}
		}
		return types
	}
	if n := send(1, "Sam, Ohio"); n != 4 {
		t.Errorf("%d of 4 parts sent", n)
	}
	if h.d.SetTXText(1, "Sam, Ohio") {
		t.Error("text taken for a call that is over")
	}
	if n := send(5, ""); n != 0 {
		t.Errorf("the next call carries %d parts", n)
	}
}

func TestDStarTXInhibited(t *testing.T) {
	h, _ := dstarStart(t, true)
	if err := h.d.StartTX(network.CallHeader{Call: 1}); !errors.Is(err, mmdvm.ErrTXInhibited) {
		t.Errorf("StartTX on a receive-only hat: %v", err)
	}
}

// ---- missed terminators ----

// rxCall is one received call as the sink saw it.
type rxCall struct {
	src, dst uint32
	priv     bool
	voices   int
}

// rxCalls reads n whole calls (header, voice, end) from the sink. Each call
// must have its own call number.
func rxCalls(t *testing.T, h *harness, n int) []rxCall {
	t.Helper()
	var got []rxCall
	seen := map[uint64]bool{}
	for len(got) < n {
		hd := h.s.expect(t, h.ctx, "header")
		if seen[hd.call] {
			t.Fatalf("call number %d used again", hd.call)
		}
		seen[hd.call] = true
		c := rxCall{src: hd.h.SrcID, dst: hd.h.TG, priv: hd.h.Private}
		for {
			e := h.s.next(t, h.ctx)
			if e.call != hd.call {
				t.Fatalf("%s event of call %d inside call %d", e.kind, e.call, hd.call)
			}
			if e.kind == "end" {
				break
			}
			c.voices++
		}
		got = append(got, c)
	}
	return got
}

// When a call's TX release is lost and the same radio starts another call
// before the receive timeout, a VCALL naming another destination or call
// type ends the old call and starts the new one. The same VCALL again
// (a repeated header, or a FACCH1 in a voice frame) keeps the call.
func TestNXDNRXMissedRelease(t *testing.T) {
	var f [4][7]byte
	a := air.NewVCall(1997, 2002, true)
	for _, c := range []struct {
		name string
		next air.Layer3
		want []rxCall
	}{
		{"same call", a, []rxCall{{1997, 2002, false, 8}}},
		{"another talkgroup", air.NewVCall(1997, 3003, true), []rxCall{{1997, 2002, false, 4}, {1997, 3003, false, 4}}},
		{"group to private", air.NewVCall(1997, 2002, false), []rxCall{{1997, 2002, false, 4}, {1997, 2002, true, 4}}},
		{"another talkgroup, private", air.NewVCall(1997, 3003, false), []rxCall{{1997, 2002, false, 4}, {1997, 3003, true, 4}}},
		{"another caller", air.NewVCall(1998, 2002, true), []rxCall{{1997, 2002, false, 4}, {1998, 2002, false, 4}}},
	} {
		for _, how := range []string{"header", "FACCH1"} {
			t.Run(c.name+" by "+how, func(t *testing.T) {
				h, _ := hatStart(t, mmdvm.ModeNXDN, true)
				ps := [][air.PayloadLen]byte{air.BuildHeader(a, 0), air.BuildVoice(a, 0, 0, f)}
				if how == "header" {
					ps = append(ps, air.BuildHeader(c.next, 0), air.BuildVoice(c.next, 0, 0, f))
				} else {
					// The stolen half carries the VCALL; the other two
					// voice frames are kept, so a full frame follows to
					// make four.
					ps = append(ps, stolenVoice(c.next, 0, f), stolenVoice(c.next, 1, f))
				}
				ps = append(ps, air.BuildHeader(c.next.TxRel(), 0))
				for _, p := range ps {
					if err := h.m.InjectNXDN(mmdvm.PayloadToRF(p)); err != nil {
						t.Fatal(err)
					}
				}
				got := rxCalls(t, h, len(c.want))
				if !slices.Equal(got, c.want) {
					t.Errorf("calls %+v, want %+v", got, c.want)
				}
				l := h.d.Status().LastRXCall
				w := c.want[len(c.want)-1]
				if l == nil || l.Src != w.src || l.Dst != w.dst || l.Private != w.priv {
					t.Errorf("last call %+v, want %+v", l, w)
				}
			})
		}
	}
}

// The same for P25: an LDU1 whose voice link control names another
// destination or call type ends the call whose terminator was lost.
func TestP25RXMissedTerminator(t *testing.T) {
	nac := uint16(mmdvm.DefaultP25NAC)
	ldu1 := func(lc []byte, base int) []byte {
		return p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(base), lc, [2]byte{})
	}
	ldu2 := func(base int) []byte {
		return p25air.EncodeLDU(nac, p25air.DUIDLDU2, p25Voice(base), make([]byte, p25air.ESLen), [2]byte{})
	}
	grp, unit := p25LC(1234567, 2002, false), p25LC(1234567, 2002, true)
	for _, c := range []struct {
		name        string
		first, next []byte
		want        []rxCall
	}{
		{"same call", grp, grp, []rxCall{{1234567, 2002, false, 36}}},
		{"another talkgroup", grp, p25LC(1234567, 3003, false), []rxCall{{1234567, 2002, false, 18}, {1234567, 3003, false, 18}}},
		{"group to private", grp, unit, []rxCall{{1234567, 2002, false, 18}, {1234567, 2002, true, 18}}},
		{"private to group", unit, grp, []rxCall{{1234567, 2002, true, 18}, {1234567, 2002, false, 18}}},
		{"another unit, private", grp, p25LC(1234567, 3003, true), []rxCall{{1234567, 2002, false, 18}, {1234567, 3003, true, 18}}},
		{"another caller", grp, p25LC(7654321, 2002, false), []rxCall{{1234567, 2002, false, 18}, {7654321, 2002, false, 18}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeP25, true)
			for _, fr := range [][]byte{ldu1(c.first, 0), ldu2(9), ldu1(c.next, 18), ldu2(27), p25air.EncodeTDU(nac)} {
				if err := h.m.InjectP25(fr); err != nil {
					t.Fatal(err)
				}
			}
			got := rxCalls(t, h, len(c.want))
			if !slices.Equal(got, c.want) {
				t.Errorf("calls %+v, want %+v", got, c.want)
			}
			l := h.d.Status().LastRXCall
			w := c.want[len(c.want)-1]
			if l == nil || l.Src != w.src || l.Dst != w.dst || l.Private != w.priv {
				t.Errorf("last call %+v, want %+v", l, w)
			}
		})
	}
}

// AbortSlot drops what is queued for a YSF, NXDN or P25 hat, mid-call and
// after the call's end: only what the modem holds and an ending follow.
func TestHatAbortSlotModes(t *testing.T) {
	for _, c := range []struct {
		name  string
		hat   byte
		cmd   byte
		codec network.Codec
		frame func(int) []byte
	}{
		{"YSF", mmdvm.ModeYSF, mmdvm.CmdYSFData, network.CodecAMBE, ambeN},
		{"NXDN", mmdvm.ModeNXDN, mmdvm.CmdNXDNData, network.CodecAMBE, ambeN},
		{"P25", mmdvm.ModeP25, mmdvm.CmdP25LDU, network.CodecIMBE, imbeN},
	} {
		for _, ended := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s ended=%v", c.name, ended), func(t *testing.T) {
				t.Parallel()
				h, _ := hatStart(t, c.hat, false)
				if err := h.d.StartTX(network.CallHeader{Call: 7, Src: "N0CALL", SrcID: 1234, TG: 100, Slot: 2}); err != nil {
					t.Fatal(err)
				}
				for i := range 450 { // nine seconds, far more than the modem takes
					if err := h.d.WriteVoice(network.VoiceFrame{Call: 7, Codec: c.codec, Data: c.frame(i)}); err != nil {
						t.Fatal(err)
					}
				}
				if ended {
					if err := h.d.EndTX(2); err != nil {
						t.Fatal(err)
					}
				}
				h.waitModem(func(fake.State) bool { return len(h.m.HatSent(c.cmd)) > 0 })
				if err := h.d.AbortSlot(2); err != nil {
					t.Fatal(err)
				}
				before := len(h.m.HatSent(c.cmd))
				for range 40 { // the modem plays on, faster than on the air
					time.Sleep(25 * time.Millisecond)
					h.m.DrainHat()
				}
				// Frames on their way at the abort, a pair of P25 units being
				// filled up, and the ending; not the 50 to 100 queued.
				got := h.m.HatSent(c.cmd)
				if n := len(got) - before; n > 12 {
					t.Errorf("%d frames after the abort", n)
				}
				if err := h.d.EndTX(2); err == nil {
					t.Error("the call is still open after the abort")
				}
			})
		}
	}
}
