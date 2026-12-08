package mmdvm_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// SEND_CWID is 0xE0, length, 0x0A, then the callsign in ASCII, uppercased.
func TestCWIDEncoding(t *testing.T) {
	b := mmdvm.CWID("k1abc/p")
	want := append([]byte{0xE0, byte(3 + 7), 0x0A}, []byte("K1ABC/P")...)
	if string(b) != string(want) {
		t.Errorf("% X, want % X", b, want)
	}
	f := oneFrame(t, b)
	if f.Cmd != mmdvm.CmdSendCWID || string(f.Payload) != "K1ABC/P" || mmdvm.CommandName(f.Cmd) != "SEND_CWID" {
		t.Errorf("frame %s", f)
	}
	long := mmdvm.CWID(strings.Repeat("a", 300))
	if len(long) != 3+mmdvm.MaxCWIDLen || long[1] != byte(len(long)) {
		t.Errorf("long frame is %d bytes (length byte %d)", len(long), long[1])
	}
	if mmdvm.ModeName(mmdvm.ModeCW) != "cw" {
		t.Error("state 98 is not named cw")
	}
}

func cwSettings(simplex bool) func(*mmdvm.Settings) {
	return func(s *mmdvm.Settings) {
		s.TXHang = 20 * time.Millisecond
		if simplex {
			s.Modem.Duplex = false
		}
	}
}

func (h *harness) waitCWID(n int) {
	h.t.Helper()
	h.waitModem(func(fake.State) bool { return len(h.m.CWIDs()) >= n })
}

// An idle modem takes the CW ID; the modem reports the CW state, which is no
// error; a duplex modem stays idle afterwards.
func TestSendCWIDIdle(t *testing.T) {
	h := start(t, fake.Options{}, cwSettings(false))
	h.waitOpen()
	waitFor(t, h.ctx, "idle", h.d.CWIDIdle)
	if err := h.d.SendCWID("k1abc"); err != nil {
		t.Fatal(err)
	}
	h.waitCWID(1)
	if got := h.m.CWIDs(); got[0] != "K1ABC" {
		t.Errorf("CW ID %q", got[0])
	}
	waitFor(t, h.ctx, "cw state", func() bool { return h.d.Status().State == "cw" })
	if err := h.d.SendCWID("K1ABC"); !errors.Is(err, mmdvm.ErrBusy) {
		t.Errorf("a second CW ID while one plays: %v", err)
	}
	h.m.FinishCW()
	waitFor(t, h.ctx, "idle again", func() bool { return h.d.Status().State == "idle" && h.d.CWIDIdle() })
	if s := h.d.Status(); s.NAKs != 0 || s.Error != "" {
		t.Errorf("status %+v", s)
	}
	if err := h.d.SendCWID("K1ABC"); err != nil {
		t.Errorf("after the first: %v", err)
	}
}

// A simplex modem listens in its mode: it is set idle for the CW ID and set
// back afterwards.
func TestSendCWIDSimplexRestoresMode(t *testing.T) {
	h := start(t, fake.Options{}, cwSettings(true))
	h.waitOpen()
	waitFor(t, h.ctx, "idle", h.d.CWIDIdle)
	if err := h.d.SendCWID("K1ABC"); err != nil {
		t.Fatal(err)
	}
	h.waitCWID(1)
	waitFor(t, h.ctx, "cw state", func() bool { return h.d.Status().State == "cw" })
	h.m.FinishCW()
	h.waitModem(func(s fake.State) bool { return s.Mode == mmdvm.ModeDMR })
	var modes []byte
	for _, c := range h.m.Commands() {
		if c.Cmd == mmdvm.CmdSetMode {
			modes = append(modes, c.Payload[0])
		}
	}
	want := []byte{mmdvm.ModeDMR, mmdvm.ModeIdle, mmdvm.ModeDMR}
	if string(modes) != string(want) {
		t.Errorf("SET_MODE sequence %v, want %v", modes, want)
	}
}

// Not while a call is queued or on the air, nor while the duplex downlink is
// still on for it; and only once the call is over.
func TestSendCWIDNotWhileTransmitting(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, cwSettings(false))
	h.waitOpen()
	if err := h.d.StartTX(network.CallHeader{Call: 5, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 5, Data: make([]byte, 7)}); err != nil {
		t.Fatal(err)
	}
	if err := h.d.SendCWID("K1ABC"); !errors.Is(err, mmdvm.ErrBusy) || h.d.CWIDIdle() {
		t.Errorf("during a call: %v", err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h.ctx, "idle after the call", h.d.CWIDIdle)
	if len(h.m.CWIDs()) != 0 {
		t.Error("a CW ID was sent during the call")
	}
	if err := h.d.SendCWID("K1ABC"); err != nil {
		t.Errorf("after the call: %v", err)
	}
}

// A call that starts while the CW ID plays waits, and goes on the air after the
// modem reports the CW done; it is not cut as stuck.
func TestCallDuringCWIDWaits(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, cwSettings(false))
	h.waitOpen()
	waitFor(t, h.ctx, "idle", h.d.CWIDIdle)
	if err := h.d.SendCWID("K1ABC"); err != nil {
		t.Fatal(err)
	}
	h.waitCWID(1)
	waitFor(t, h.ctx, "cw state", func() bool { return h.d.Status().State == "cw" })
	if err := h.d.StartTX(network.CallHeader{Call: 6, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 6, Data: make([]byte, 7)}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != 0 {
		t.Errorf("%d bursts written during the CW ID", n)
	}
	if h.d.Status().NAKs != 0 {
		t.Error("a NAK during the CW ID")
	}
	h.m.FinishCW()
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) > 0 })
	if h.d.Status().NAKs != 0 {
		t.Errorf("status %+v", h.d.Status())
	}
}

// A NAK of SEND_CWID is logged and counted, and the modem is free again.
func TestSendCWIDNAK(t *testing.T) {
	h, lb := startLogged(t, fake.Options{}, cwSettings(true))
	waitFor(t, h.ctx, "idle", h.d.CWIDIdle)
	h.m.SetNoCW(true)
	if err := h.d.SendCWID("K1ABC"); err != nil {
		t.Fatal(err)
	}
	waitLog(t, lb, "the modem refused the CW ID")
	waitFor(t, h.ctx, "free again", func() bool { return h.d.CWIDIdle() && h.d.Status().NAKs == 1 })
	h.waitModem(func(s fake.State) bool { return s.Mode == mmdvm.ModeDMR })
}

// Receive-only or detect-only drivers never send one.
func TestSendCWIDInhibited(t *testing.T) {
	h := start(t, fake.Options{}, func(s *mmdvm.Settings) { s.AllowTX = false })
	h.waitOpen()
	if err := h.d.SendCWID("K1ABC"); !errors.Is(err, mmdvm.ErrTXInhibited) {
		t.Errorf("got %v", err)
	}
	h2 := start(t, fake.Options{}, nil)
	h2.waitOpen()
	if err := h2.d.SendCWID(""); !errors.Is(err, mmdvm.ErrBadCWID) {
		t.Errorf("empty: %v", err)
	}
}
