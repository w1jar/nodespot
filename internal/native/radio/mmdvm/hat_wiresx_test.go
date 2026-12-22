package mmdvm_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx/wxtest"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// WiresX makes the test sink a radio.WiresXSink.
func (s *sink) WiresX(call uint64, r wiresx.Request) {
	s.ch <- event{kind: "command", call: call, wx: r}
}

func injectYSF(t *testing.T, h *harness, frames ...[]byte) {
	t.Helper()
	for _, fr := range frames {
		if err := h.m.InjectYSF(fr); err != nil {
			t.Fatal(err)
		}
	}
}

// A Wires-X command is a data call with the command in it and no voice; it is
// logged as a command, not as a transmission without voice.
func TestYSFRXWiresX(t *testing.T) {
	h, lb := hatStart(t, mmdvm.ModeYSF, true)
	for i := range 3 { // the second and third without the header or the end
		frames := wxtest.Command("N0CALL", 0, byte(i), 0x23, " 00007")
		if i > 0 {
			frames = frames[1:]
		}
		injectYSF(t, h, frames...)
		hd := h.s.expect(t, h.ctx, "header")
		if !hd.h.Data || (i == 0 && hd.h.Src != "N0CALL") {
			t.Errorf("%d: header %+v", i, hd.h)
		}
		c := h.s.expect(t, h.ctx, "command")
		if c.call != hd.call || c.wx.Kind != wiresx.Connect || c.wx.Room != "00007" || c.wx.Source != "N0CALL" {
			t.Errorf("%d: command %+v (call %d, header %d)", i, c.wx, c.call, hd.call)
		}
		h.s.expect(t, h.ctx, "end")
	}
	log := lb.String()
	if n := strings.Count(log, "Wires-X command received"); n != 3 {
		t.Errorf("logged %d commands:\n%s", n, log)
	}
	if strings.Contains(log, "without usable voice") {
		t.Errorf("a command logged as a bad transmission:\n%s", log)
	}
}

// Voice after a data header is a voice call like any other, with its source.
func TestYSFRXVoiceAfterData(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	data := wxtest.Command("N0CALL", 0, 1, 0x71, "")
	injectYSF(t, h, data[0], ysfDN(0, 0), ysfDN(1, 5), ysfHeader(ysf.FITerminator, "N0CALL    "))
	if hd := h.s.expect(t, h.ctx, "header"); !hd.h.Data {
		t.Errorf("first header %+v", hd.h)
	}
	h.s.expect(t, h.ctx, "end")
	hd := h.s.expect(t, h.ctx, "header")
	if hd.h.Data || hd.h.Src != "N0CALL" {
		t.Errorf("second header %+v", hd.h)
	}
	for i := range 10 {
		if e := h.s.expect(t, h.ctx, "voice"); e.call != hd.call || !bytes.Equal(e.f.Data, ambeN(i)) {
			t.Fatalf("voice %d: %+v", i, e)
		}
	}
	h.s.expect(t, h.ctx, "end")
}

func wxReply() [][]byte {
	n := wiresx.Node{ID: "12345", Call: "N0CALL", Name: "NODESPOT", RXHz: 434000000, TXHz: 434000000}
	return wiresx.Frames(wiresx.FindReply(1, n, wiresx.NotLinked, nil), n, 0)
}

// SendYSF puts the frames on the air as they are, and not into a call.
func TestSendYSF(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, false)
	want := wxReply()
	if err := h.d.SendYSF(9, want); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdYSFData)) == len(want) })
	for i, fr := range h.m.HatSent(mmdvm.CmdYSFData) {
		if !bytes.Equal(fr, want[i]) {
			t.Errorf("frame %d differs", i)
		}
	}
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if err := h.d.SendYSF(10, want); !errors.Is(err, mmdvm.ErrBusy) {
		t.Errorf("during a call: %v", err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	if err := h.d.SendYSF(11, [][]byte{make([]byte, 5)}); err == nil {
		t.Error("a short frame was accepted")
	}
	if err := h.d.SendYSF(12, nil); err == nil {
		t.Error("nothing to send was accepted")
	}
}

func TestSendYSFRefused(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, true)
	if err := h.d.SendYSF(1, wxReply()); !errors.Is(err, mmdvm.ErrTXInhibited) {
		t.Errorf("receive-only hat: %v", err)
	}
	n, _ := hatStart(t, mmdvm.ModeNXDN, false)
	if err := n.d.SendYSF(1, wxReply()); err == nil {
		t.Error("an NXDN hat took YSF frames")
	}
	time.Sleep(50 * time.Millisecond)
	if len(h.m.HatSent(mmdvm.CmdYSFData))+len(n.m.HatSent(mmdvm.CmdYSFData)) != 0 {
		t.Error("frames reached the modem")
	}
}
