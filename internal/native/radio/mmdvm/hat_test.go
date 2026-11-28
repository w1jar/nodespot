package mmdvm_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"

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
// frequency. rxOnly keeps the transmit filter on, as the node wires it.
func hatStart(t *testing.T, hat byte, rxOnly bool) (*harness, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	h := start(t, fake.Options{AnyFrequency: true}, func(s *mmdvm.Settings) {
		s.Hat = hat
		s.Freq = rxFreq
		s.RXOnly = rxOnly
		s.AllowTX = !rxOnly
		s.Logger = slog.New(slog.NewTextHandler(io.Writer(lb), nil))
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

func TestHatFrames(t *testing.T) {
	for _, c := range []struct {
		name string
		b    []byte
		err  error
		cmd  byte
		n    int
	}{
		{"YSF", nil, nil, mmdvm.CmdYSFData, mmdvm.YSFFrameLen},
		{"NXDN", nil, nil, mmdvm.CmdNXDNData, mmdvm.NXDNFrameLen},
		{"P25 header", nil, nil, mmdvm.CmdP25Hdr, mmdvm.P25HdrLen},
		{"P25 LDU", nil, nil, mmdvm.CmdP25LDU, mmdvm.P25LDULen},
	} {
		pl := make([]byte, c.n)
		var b []byte
		var err error
		switch c.cmd {
		case mmdvm.CmdYSFData:
			b, err = mmdvm.YSFData(pl)
		case mmdvm.CmdNXDNData:
			b, err = mmdvm.NXDNData(pl)
		case mmdvm.CmdP25Hdr:
			b, err = mmdvm.P25Hdr(pl)
		default:
			b, err = mmdvm.P25LDU(pl)
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if b[0] != 0xE0 || int(b[1]) != c.n+3 && c.n+3 <= 255 || b[2] != c.cmd || len(b) != c.n+3 && c.n+3 <= 255 {
			t.Errorf("%s frame header % X", c.name, b[:3])
		}
	}
	if _, err := mmdvm.YSFData(make([]byte, 119)); err == nil {
		t.Error("a short YSF frame was accepted")
	}
	if _, err := mmdvm.NXDNData(make([]byte, 47)); err == nil {
		t.Error("a short NXDN frame was accepted")
	}
	if _, err := mmdvm.P25LDU(nil); err == nil {
		t.Error("an empty P25 frame was accepted")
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
	for _, mode := range []byte{mmdvm.ModeYSF, mmdvm.ModeNXDN, mmdvm.ModeP25} {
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
		bit := map[byte]byte{mmdvm.ModeYSF: 0x04, mmdvm.ModeP25: 0x08, mmdvm.ModeNXDN: 0x10}[mode]
		if got := cfg[i].Payload[1]; got != bit {
			t.Errorf("mode %d: enabled modes %#x, want %#x", mode, got, bit)
		}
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

func TestYSFRX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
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

func TestYSFRXVoiceFRDropped(t *testing.T) {
	h, lb := hatStart(t, mmdvm.ModeYSF, true)
	vw := func(fn uint8) []byte {
		f := ysf.FICH{FI: ysf.FICommunications, CS: 2, FN: fn, FT: 6, DT: ysf.DTVoiceFRMode}
		fr := make([]byte, ysf.FrameLen)
		copy(fr, ysf.Sync[:])
		f.Encode(fr)
		for _, j := range ysf.VWBlocks(f) {
			ysf.WriteVW(fr, j, [11]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11})
		}
		return fr
	}
	for _, fr := range [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), vw(1), vw(2), ysfDN(3, 20)} {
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

func TestNXDNRX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeNXDN, true)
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

func TestP25RX(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeP25, true)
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
