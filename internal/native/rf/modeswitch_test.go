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

// A mode switch links a new mode while the radio is still keyed. The call
// is not ended by the link: the notice waits for the hang time and the
// guard after the radio really unkeys.
func TestLinkDuringSwallowedCall(t *testing.T) {
	h := start(t, 2, Config{})
	h.e.SetModeSwitch(func(c network.CallHeader) bool { return c.Private && c.TG == 9004 })
	h.sink.Header(codeHeader(10, 2, src, 9004))
	h.rfVoice(10, 0)
	h.sync()
	other := newFakeMode("C")
	if err := h.e.Link(2, other); err != nil {
		t.Fatal(err)
	}
	recv(t, h.m[1].frames, "SetFrames")
	recv(t, other.frames, "SetFrames")
	if s := h.status(2); s.State != StateRF {
		t.Fatalf("after the link %+v", s)
	}
	// Still keyed, well past the hang time: the notice is refused.
	h.clk.add(DefaultHang + NoticeGuard + time.Second)
	h.rfVoice(10, 1)
	h.sync()
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); !errors.Is(err, ErrNoticeBusy) {
		t.Errorf("while keyed: %v", err)
	}
	h.sink.End(10)
	h.sync()
	h.clk.add(DefaultHang + NoticeGuard - time.Millisecond)
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); !errors.Is(err, ErrNoticeBusy) {
		t.Errorf("inside the guard: %v", err)
	}
	none(t, h.r.starts, "StartTX")
	h.clk.add(time.Millisecond)
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); err != nil {
		t.Errorf("after the guard: %v", err)
	}
	recv(t, h.r.starts, "StartTX")
	none(t, other.hdrs, "SendHeader")
	none(t, other.voice, "SendFrame")
}

// An ordinary RF call relinked to another mode mid-call ends the old mode's
// frames and sends nothing to the new one.
func TestLinkMidCallSendsNothingToNewMode(t *testing.T) {
	h := start(t, 2, Config{})
	h.rfHeader(10, 2, src)
	recv(t, h.m[1].hdrs, "SendHeader")
	h.rfVoice(10, 0)
	recv(t, h.m[1].voice, "SendFrame")
	other := newFakeMode("C")
	if err := h.e.Link(2, other); err != nil {
		t.Fatal(err)
	}
	recv(t, h.m[1].ends, "EndFrames")
	recv(t, h.m[1].frames, "SetFrames")
	recv(t, other.frames, "SetFrames")
	h.rfVoice(10, 1)
	h.rfVoice(10, 2)
	h.sync()
	if s := h.status(2); s.State != StateRF {
		t.Errorf("mid-call %+v", s)
	}
	h.sink.End(10)
	h.sync()
	none(t, h.m[1].voice, "SendFrame to the old mode")
	none(t, h.m[1].ends, "second EndFrames")
	none(t, other.hdrs, "SendHeader")
	none(t, other.voice, "SendFrame")
	none(t, other.ends, "EndFrames")
	if s := h.status(2); s.State != StateHang || !s.HangRF {
		t.Errorf("after the end %+v", s)
	}
}

// A call that has ended on the network may still be playing: the radio holds
// its queue (a held call's whole queue is written at once). Linking another
// mode cuts it, in the slot's hang and after it, and only once.
func TestLinkCutsEndedCallStillQueued(t *testing.T) {
	for _, wait := range []time.Duration{0, DefaultHang + time.Second} {
		h := start(t, 2, Config{})
		h.m[1].header(5, src)
		for i := range 100 {
			h.m[1].frame(5, i)
		}
		recv(t, h.r.starts, "StartTX")
		h.m[1].end(5)
		recv(t, h.r.ends, "EndTX")
		h.clk.add(wait)
		h.tick()
		none(t, h.r.cuts, "AbortSlot before the switch")
		if err := h.e.Link(2, nil); err != nil {
			t.Fatal(err)
		}
		if slot := recv(t, h.r.cuts, "AbortSlot"); slot != 2 {
			t.Errorf("AbortSlot(%d)", slot)
		}
		if err := h.e.Link(2, newFakeMode("C")); err != nil {
			t.Fatal(err)
		}
		// Nothing of a network call is queued on either slot now.
		if err := h.e.Link(2, newFakeMode("D")); err != nil {
			t.Fatal(err)
		}
		if err := h.e.Link(1, nil); err != nil {
			t.Fatal(err)
		}
		none(t, h.r.cuts, "a second AbortSlot")
	}
}
