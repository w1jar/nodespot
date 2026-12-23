package rf

import (
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/radio"
)

type wxAsk struct {
	token uint64
	r     wiresx.Request
}

// wxStart is a one-slot endpoint whose commands go to the channel.
func wxStart(t *testing.T) (*harness, chan wxAsk) {
	t.Helper()
	h := start(t, 1, Config{Hang: time.Second})
	asks := make(chan wxAsk, 8)
	h.e.SetWiresX(func(token uint64, r wiresx.Request) { asks <- wxAsk{token, r} })
	return h, asks
}

func (h *harness) command(call uint64) {
	h.sink.Header(network.CallHeader{Call: call, Src: "N0CALL", Data: true})
	h.sink.(radio.WiresXSink).WiresX(call, wiresx.Request{Kind: wiresx.Find, Source: "N0CALL"})
	h.sink.End(call)
}

var wxFrames = [][]byte{{1}, {2}, {3}, {4}}

// A command goes to the handler and nowhere else; the answer goes out during
// the hang, and the slot is free a moment later.
func TestWiresXAnswer(t *testing.T) {
	h, asks := wxStart(t)
	var tl talkLog
	h.e.SetTalkHandler(tl.add)
	h.command(10)
	a := recv(t, asks, "the command")
	h.sync()
	if a.token == 0 || a.r.Kind != wiresx.Find {
		t.Errorf("command %+v", a)
	}
	none(t, h.m[0].hdrs, "SendHeader")
	none(t, h.m[0].ends, "EndFrames")
	if k := tl.kinds(); len(k) != 0 {
		t.Errorf("talk events %v", k)
	}
	if err := h.e.PrivateNotice(h.ctx, 2, 1, src); !errors.Is(err, ErrNoticeBusy) {
		t.Errorf("notice while the radio waits: %v", err)
	}
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); err != nil {
		t.Fatal(err)
	}
	if f := recv(t, h.r.ysf, "SendYSF"); len(f) != 4 {
		t.Errorf("%d frames", len(f))
	}
	if s := h.status(2); s.State != StateHang || s.HangRF {
		t.Errorf("status during the answer %+v", s)
	}
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); !errors.Is(err, ErrWiresXGone) {
		t.Errorf("second answer: %v", err)
	}
	h.clk.add(4*wxFrame + wxModem)
	h.tick()
	if s := h.status(2); s.State != StateHang || !s.HangRF {
		t.Errorf("status after the answer %+v", s)
	}
	h.clk.add(wxAfter)
	h.tick()
	if s := h.status(2); s.State != StateIdle {
		t.Errorf("status later %+v", s)
	}
}

// With no mode selected a command is no "no mode" call.
func TestWiresXWithoutMode(t *testing.T) {
	h, asks := wxStart(t)
	if err := h.e.Link(2, nil); err != nil {
		t.Fatal(err)
	}
	var tl talkLog
	h.e.SetTalkHandler(tl.add)
	h.e.SetUnlinked("", "select a mode")
	h.command(10)
	a := recv(t, asks, "the command")
	h.sync()
	if k := tl.kinds(); len(k) != 0 {
		t.Errorf("talk events %v", k)
	}
	// The answer may link a mode: the token stays good.
	if err := h.e.Link(2, h.m[0]); err != nil {
		t.Fatal(err)
	}
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); err != nil {
		t.Error(err)
	}
	recv(t, h.r.ysf, "SendYSF")
}

// The slot is not kept forever, and not after the command is given up.
func TestWiresXNoAnswer(t *testing.T) {
	h, asks := wxStart(t)
	h.command(10)
	a := recv(t, asks, "the command")
	h.clk.add(5 * time.Second)
	h.tick()
	if s := h.status(2); s.State != StateHang {
		t.Errorf("status while waiting %+v", s)
	}
	h.clk.add(wxWait)
	h.tick()
	if s := h.status(2); s.State != StateIdle {
		t.Errorf("status after the wait %+v", s)
	}
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); !errors.Is(err, ErrWiresXGone) {
		t.Errorf("late answer: %v", err)
	}
	h.command(11)
	a = recv(t, asks, "the second command")
	if err := h.e.WiresXReply(h.ctx, a.token, nil); err != nil {
		t.Error(err)
	}
	h.clk.add(time.Second)
	h.tick()
	if s := h.status(2); s.State != StateIdle {
		t.Errorf("status after giving up %+v", s)
	}
	none(t, h.r.ysf, "SendYSF")
}

// A new command replaces the one before; a radio that is keyed gets nothing.
func TestWiresXOvertaken(t *testing.T) {
	h, asks := wxStart(t)
	h.command(10)
	a := recv(t, asks, "the command")
	h.command(11)
	b := recv(t, asks, "the second command")
	h.sync()
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); !errors.Is(err, ErrWiresXGone) {
		t.Errorf("answer to the first: %v", err)
	}
	h.rfHeader(12, 2, src)
	recv(t, h.m[0].hdrs, "SendHeader")
	if err := h.e.WiresXReply(h.ctx, b.token, wxFrames); !errors.Is(err, ErrWiresXGone) {
		t.Errorf("answer while the radio is keyed: %v", err)
	}
	none(t, h.r.ysf, "SendYSF")
}

// A network call that begins while the radio waits goes on the air after the
// answer, and so does the rest of one that the command interrupted.
func TestWiresXNetworkCall(t *testing.T) {
	for _, before := range []bool{false, true} {
		h, asks := wxStart(t)
		m := h.m[0]
		if before {
			m.header(5, replySrc)
			for i := range DefaultPrebuffer {
				m.frame(5, i)
			}
			recv(t, h.r.starts, "StartTX")
			h.sync()
		}
		h.command(10)
		a := recv(t, asks, "the command")
		if before {
			recv(t, h.r.cuts, "AbortSlot")
		} else {
			m.header(5, replySrc)
		}
		m.frame(5, 20)
		h.sync()
		if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); err != nil {
			t.Fatalf("before=%v: %v", before, err)
		}
		recv(t, h.r.ysf, "SendYSF")
		m.frame(5, 21)
		h.sync()
		none(t, h.r.starts, "StartTX during the answer")
		h.clk.add(4*wxFrame + wxModem)
		h.tick()
		m.frame(5, 22)
		h.sync()
		none(t, h.r.starts, "StartTX right after the answer")
		h.clk.add(wxAfter)
		for i := range DefaultPrebuffer {
			m.frame(5, 23+i)
		}
		if st := recv(t, h.r.starts, "StartTX after the answer"); st.SrcID != replySrc {
			t.Errorf("before=%v: StartTX %+v", before, st)
		}
	}
}

// Data that is no command holds the slot for its time only, and the voice
// call after it is a call.
func TestDataCall(t *testing.T) {
	h, asks := wxStart(t)
	h.sink.Header(network.CallHeader{Call: 10, Src: "N0CALL", Data: true})
	h.sync()
	h.clk.add(2 * time.Second)
	h.tick()
	if s := h.status(2); s.State != StateRF {
		t.Errorf("status during the data %+v", s)
	}
	h.rfHeader(11, 2, src)
	recv(t, h.m[0].hdrs, "SendHeader")
	h.sink.End(11)
	recv(t, h.m[0].ends, "EndFrames")
	h.sink.Header(network.CallHeader{Call: 12, Data: true})
	h.sync()
	h.clk.add(wxDataHold + time.Second)
	h.tick()
	if s := h.status(2); s.State == StateRF {
		t.Errorf("data without an end keeps the slot: %+v", s)
	}
	none(t, asks, "a command")
	none(t, h.m[0].hdrs, "SendHeader")
}

// A mode switch right after an answer does not cut the answer, though a
// network call that has ended came before it.
func TestWiresXAnswerNotCutBySwitch(t *testing.T) {
	h, asks := wxStart(t)
	h.m[0].header(5, replySrc)
	for i := range DefaultPrebuffer {
		h.m[0].frame(5, i)
	}
	recv(t, h.r.starts, "StartTX")
	h.m[0].end(5)
	recv(t, h.r.ends, "EndTX")
	h.clk.add(time.Minute)
	h.tick()
	h.command(10)
	a := recv(t, asks, "the command")
	h.sync()
	if err := h.e.WiresXReply(h.ctx, a.token, wxFrames); err != nil {
		t.Fatal(err)
	}
	recv(t, h.r.ysf, "SendYSF")
	if err := h.e.Link(2, nil); err != nil {
		t.Fatal(err)
	}
	none(t, h.r.cuts, "AbortSlot of the answer")
}
