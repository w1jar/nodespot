package rf

import (
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
)

func codeHeader(call uint64, slot int, from, code uint32) network.CallHeader {
	return network.CallHeader{Call: call, Src: "1234567", SrcID: from, TG: code, Slot: slot, Private: true}
}

// A private call the hook claims never reaches the mode, its voice is
// swallowed, and the slot shows an RF call that is passed to no network.
func TestModeSwitchCallSwallowed(t *testing.T) {
	h := start(t, 2, Config{})
	var seen []network.CallHeader
	h.e.SetModeSwitch(func(c network.CallHeader) bool {
		seen = append(seen, c)
		return c.Private && c.TG == 9004
	})
	h.sink.Header(codeHeader(10, 2, src, 9004))
	h.rfVoice(10, 0)
	h.rfVoice(10, 1)
	h.sync()
	none(t, h.m[1].hdrs, "SendHeader")
	none(t, h.m[1].voice, "SendFrame")
	if s := h.status(2); s.State != StateRF || s.SrcID != src {
		t.Errorf("status %+v", s)
	}
	h.sink.End(10)
	h.sync()
	none(t, h.m[1].ends, "EndFrames")
	if s := h.status(2); s.State != StateHang {
		t.Errorf("after the end %+v", s)
	}
	if len(seen) != 1 {
		t.Errorf("hook saw %d headers", len(seen))
	}
	// A call the hook declines goes on as before.
	h.clk.add(DefaultHang)
	h.tick()
	h.sink.Header(network.CallHeader{Call: 11, Src: "1234567", SrcID: src, TG: 9004, Slot: 2})
	recv(t, h.m[1].hdrs, "SendHeader of a group call")
}

// The notice is a short silent private call from the code to the caller on
// the slot, and the slot hangs after it. A slot with a call refuses it.
func TestPrivateNotice(t *testing.T) {
	h := start(t, 2, Config{})
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); err != nil {
		t.Fatal(err)
	}
	st := recv(t, h.r.starts, "StartTX")
	if !st.Private || st.SrcID != 9004 || st.TG != src || st.Slot != 2 {
		t.Errorf("header %+v", st)
	}
	for range noticeFrames {
		recv(t, h.r.writes, "WriteVoice")
	}
	h.sync()
	if s := h.status(2); s.State != StateHang {
		t.Errorf("status %+v", s)
	}
	// An RF call in progress: refused, nothing sent.
	h.clk.add(DefaultHang + time.Second)
	h.tick()
	h.rfHeader(10, 2, src)
	recv(t, h.m[1].hdrs, "SendHeader")
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); !errors.Is(err, ErrNoticeBusy) {
		t.Errorf("busy slot: %v", err)
	}
	none(t, h.r.starts, "StartTX")
}
