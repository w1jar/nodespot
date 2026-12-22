package rf

import (
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// refuser refuses every call with err (nil: takes it).
type refuser struct {
	*fakeMode
	err error
}

func (m *refuser) SendHeader(h network.CallHeader) error {
	if m.err != nil {
		return m.err
	}
	return m.fakeMode.SendHeader(h)
}

func overStart(t *testing.T, err error) (*harness, *refuser) {
	t.Helper()
	h := start(t, 1, Config{})
	m := &refuser{newFakeMode("refuser"), err}
	if err := h.e.Link(2, m); err != nil {
		t.Fatal(err)
	}
	return h, m
}

// talk is a call of d: a header, voice every 100 ms (after gap at its start).
func (h *harness) talk(call uint64, d time.Duration) {
	h.sink.Header(network.CallHeader{Call: call, Src: "N0CALL"})
	h.sync()
	for t := time.Duration(0); t < d; t += 100 * time.Millisecond {
		h.clk.add(100 * time.Millisecond)
		h.sink.Voice(network.VoiceFrame{Call: call, Data: make([]byte, 9)})
		h.sync()
	}
}

// The status tells what became of the radio's transmission: only one refused
// because nothing is linked is Unlinked.
func TestOver(t *testing.T) {
	other := errors.New("other")
	for _, c := range []struct {
		name           string
		err            error
		sent, unlinked bool
		errs           uint64
	}{
		{"sent", nil, true, false, 0},
		{"nothing linked", mode.ErrUnlinkedCall, false, true, 0},
		{"nothing linked, loudly", mode.ErrNothingLinked, false, true, 1},
		{"consumed", mode.ErrCallConsumed, false, false, 0},
		{"link changed", mode.ErrLinkChanged, false, false, 0},
		{"failed", other, false, false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := overStart(t, c.err)
			if o := h.status(2).Over; o != (Over{}) {
				t.Fatalf("before any: %+v", o)
			}
			h.talk(10, 1500*time.Millisecond)
			if s := h.status(2); s.Over != (Over{N: 1, On: true, Sent: c.sent, Unlinked: c.unlinked}) || s.Errors != c.errs {
				t.Errorf("during %+v", s)
			}
			h.sink.End(10)
			h.sync()
			if o := h.status(2).Over; o != (Over{N: 1, Sent: c.sent, Unlinked: c.unlinked, Talk: 1500 * time.Millisecond}) {
				t.Errorf("after %+v", o)
			}
		})
	}
}

// Time with no voice, as after a lost end, does not count as talk.
func TestOverTalkIsVoice(t *testing.T) {
	h, _ := overStart(t, mode.ErrUnlinkedCall)
	h.talk(10, 200*time.Millisecond)
	h.clk.add(5 * time.Second)
	h.tick()
	if o := h.status(2).Over; o.On || o.Talk != 200*time.Millisecond {
		t.Errorf("%+v", o)
	}
}

// With no mode selected a call is not "not linked".
func TestOverNoMode(t *testing.T) {
	h := start(t, 1, Config{})
	if err := h.e.Link(2, nil); err != nil {
		t.Fatal(err)
	}
	h.talk(10, 1500*time.Millisecond)
	if o := h.status(2).Over; !o.On || o.Unlinked || o.Sent {
		t.Errorf("%+v", o)
	}
}

// A Wires-X command is never a transmission that went nowhere, also when it
// began like a voice call.
func TestOverWiresX(t *testing.T) {
	for _, data := range []bool{true, false} {
		h, _ := overStart(t, mode.ErrUnlinkedCall)
		asks := make(chan wxAsk, 1)
		h.e.SetWiresX(func(token uint64, r wiresx.Request) { asks <- wxAsk{token, r} })
		h.sink.Header(network.CallHeader{Call: 10, Src: "N0CALL", Data: data})
		h.sync()
		n := h.status(2).Over.N
		if u := h.status(2).Over.Unlinked; u == data {
			t.Fatalf("data %v: unlinked %v at the header", data, u)
		}
		h.sink.(radio.WiresXSink).WiresX(10, wiresx.Request{Kind: wiresx.Find, Source: "N0CALL"})
		recv(t, asks, "the command")
		h.sync()
		if o := h.status(2).Over; o.Unlinked || o.Sent || o.N == n || !o.On {
			t.Errorf("data %v: after the command %+v", data, o)
		}
		h.sink.End(10)
		h.sync()
		if o := h.status(2).Over; o.On || o.Unlinked {
			t.Errorf("data %v: after the end %+v", data, o)
		}
	}
}

// An announcement with a callsign goes out under it.
func TestAnnounceCallsign(t *testing.T) {
	h := start(t, 1, Config{})
	if err := h.e.Announce(h.ctx, Announcement{Slot: 2, Call: "NOT LINKED", Frames: annFrames(5), Interval: time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if st := recv(t, h.r.starts, "StartTX"); st.Src != "NOT LINKED" || st.SrcID != 0 {
		t.Errorf("header %+v", st)
	}
}
