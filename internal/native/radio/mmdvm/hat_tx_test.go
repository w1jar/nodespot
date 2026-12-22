package mmdvm_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// The hat modes' transmit cutoffs. In YSF a header or terminator is one modem
// frame and five voice frames make another; the fake holds 10 until drained.

func hatVoice(t *testing.T, h *harness, call uint64, n int) {
	t.Helper()
	for i := range n {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: call, Codec: network.CodecAMBE, Data: ambeN(i)}); err != nil {
			t.Fatal(err)
		}
	}
}

func (h *harness) ysfSent() int { return len(h.m.HatSent(mmdvm.CmdYSFData)) }

// A call the network never ends is ended by the driver after TXTimeout; the
// rest of it is dropped, its end adds nothing, and the next call transmits.
func TestHatTXTimeout(t *testing.T) {
	h, lb := hatStartWith(t, mmdvm.ModeYSF, false, func(s *mmdvm.Settings) { s.TXTimeout = 60 * time.Millisecond })
	if err := h.d.StartTX(network.CallHeader{Call: 1, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	hatVoice(t, h, 1, 10)
	h.waitModem(func(fake.State) bool { return h.ysfSent() == 4 }) // header, 2 voice, terminator
	if st := h.d.Status(); st.TXTimeouts != 1 {
		t.Errorf("timeouts %d", st.TXTimeouts)
	}
	waitLog(t, lb, "transmission cut by the TX timeout")
	hatVoice(t, h, 1, 10)
	if err := h.d.EndTX(2); err != nil {
		t.Errorf("EndTX of the cut call: %v", err)
	}
	if err := h.d.StartTX(network.CallHeader{Call: 2, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return h.ysfSent() >= 6 })
	if n := h.ysfSent(); n != 6 {
		t.Errorf("%d frames, want 6: only the next call's header and terminator after the cut", n)
	}
	if st := h.d.Status(); st.TXTimeouts != 1 || st.NAKs != 0 {
		t.Errorf("status %+v", st)
	}
}

// A modem that takes no more frames gets the call dropped and is set idle and
// back to its mode, so the node does not key it with stale audio later.
func TestHatStallDropsTransmission(t *testing.T) {
	h, lb := hatStartWith(t, mmdvm.ModeYSF, false, func(s *mmdvm.Settings) { s.StallTimeout = 100 * time.Millisecond })
	if err := h.d.StartTX(network.CallHeader{Call: 1, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	hatVoice(t, h, 1, 100) // 21 frames; the fake is never drained
	waitLog(t, lb, "modem accepted no frames, dropping the transmission")
	h.waitModem(func(s fake.State) bool { return s.Mode == mmdvm.ModeYSF && len(setModes(h)) == 3 })
	if m := setModes(h); m[1] != mmdvm.ModeIdle || m[2] != mmdvm.ModeYSF {
		t.Errorf("SET_MODE sequence %v", m)
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: ambeN(0)}); !errors.Is(err, mmdvm.ErrNoCall) {
		t.Errorf("write after the stall: %v", err)
	}
	if n := strings.Count(lb.String(), "modem accepted no frames"); n != 1 {
		t.Errorf("%d stall lines", n)
	}
}

// AbortSlot drops what is queued and ends the call at once.
func TestHatAbortSlot(t *testing.T) {
	h, _ := hatStartWith(t, mmdvm.ModeYSF, false, func(*mmdvm.Settings) {})
	if err := h.d.StartTX(network.CallHeader{Call: 1, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	hatVoice(t, h, 1, 100) // 21 frames
	h.waitModem(func(fake.State) bool { return h.ysfSent() >= 9 })
	if err := h.d.AbortSlot(2); err != nil {
		t.Fatal(err)
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: ambeN(0)}); !errors.Is(err, mmdvm.ErrNoCall) {
		t.Errorf("write to the aborted call: %v", err)
	}
	before := h.ysfSent()
	h.m.DrainHat()
	h.waitModem(func(fake.State) bool { return h.ysfSent() > before })
	time.Sleep(50 * time.Millisecond)
	if n := h.ysfSent(); n != before+1 {
		t.Errorf("%d frames after the abort, want the terminator only", n-before)
	}
	// With nothing on the air there is nothing to end.
	h.m.DrainHat()
	if err := h.d.AbortSlot(2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := h.ysfSent(); n != before+1 {
		t.Errorf("an idle abort sent %d frames", n-before-1)
	}
}

// A call that starts while the CW ID plays waits for it, without counting as
// stuck, and then goes on the air whole.
func TestHatCallDuringCWIDWaits(t *testing.T) {
	h, _ := hatStartWith(t, mmdvm.ModeYSF, false, func(s *mmdvm.Settings) {
		s.TXHang = 20 * time.Millisecond
		s.StallTimeout = 50 * time.Millisecond
	})
	waitFor(t, h.ctx, "idle", h.d.CWIDIdle)
	if err := h.d.SendCWID("N0CALL"); err != nil {
		t.Fatal(err)
	}
	h.waitCWID(1)
	waitFor(t, h.ctx, "cw state", func() bool { return h.d.Status().State == "cw" })
	if err := h.d.StartTX(network.CallHeader{Call: 6, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	hatVoice(t, h, 6, 5)
	time.Sleep(150 * time.Millisecond)
	if n := h.ysfSent(); n != 0 {
		t.Errorf("%d frames written during the CW ID", n)
	}
	h.m.FinishCW()
	h.waitModem(func(fake.State) bool { return h.ysfSent() == 2 })
	hatVoice(t, h, 6, 5)
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(s fake.State) bool { return h.ysfSent() == 4 && s.Mode == mmdvm.ModeYSF })
	if n := h.d.Status().NAKs; n != 0 {
		t.Errorf("%d NAKs", n)
	}
}

func setModes(h *harness) []byte {
	var out []byte
	for _, c := range h.m.Commands() {
		if c.Cmd == mmdvm.CmdSetMode {
			out = append(out, c.Payload[0])
		}
	}
	return out
}

// A P25 group is 16 bits: a larger talkgroup leaves the link control's
// reserved octet at 0, while a unit is 24 bits.
func TestP25TXLinkControlDest(t *testing.T) {
	for _, tc := range []struct {
		private bool
		want    []byte
	}{{false, []byte{0, 0x34, 0x56}}, {true, []byte{0x12, 0x34, 0x56}}} {
		h, _ := hatStart(t, mmdvm.ModeP25, false)
		if err := h.d.StartTX(network.CallHeader{Call: 1, SrcID: 1234567, TG: 0x123456, Private: tc.private}); err != nil {
			t.Fatal(err)
		}
		for i := range 9 {
			if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecIMBE, Data: imbeN(i)}); err != nil {
				t.Fatal(err)
			}
		}
		h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdP25LDU)) > 0 })
		l, ok := p25air.DecodeLDU(h.m.HatSent(mmdvm.CmdP25LDU)[0])
		if !ok || !l.InfoOK || !bytes.Equal(l.Info[3:6], tc.want) {
			t.Errorf("private %v: link control % X, want destination % X", tc.private, l.Info, tc.want)
		}
	}
}
