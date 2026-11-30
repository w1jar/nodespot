package rf

import (
	"errors"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestShare(t *testing.T) {
	m := newFakeMode("tgif")
	views := Share(m, []int{1, 2})
	v1, v2 := views[0], views[1]
	v1.SetFrames(true)
	v2.SetFrames(true)
	if on := recv(t, m.frames, "frames on"); !on {
		t.Fatal("frames off")
	}
	none(t, m.frames, "second SetFrames")

	// Network calls go to their slot; one with no slot to the last.
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 1, Header: network.CallHeader{Call: 1, SrcID: 2345678, TG: 1997, Slot: 1}}
	m.frame(1, 0)
	m.end(1)
	if ev := recv(t, v1.RecvFrames(), "slot 1 header"); ev.Header.Slot != 1 {
		t.Fatalf("%+v", ev)
	}
	recv(t, v1.RecvFrames(), "slot 1 voice")
	recv(t, v1.RecvFrames(), "slot 1 end")
	m.header(2, 2345678)
	recv(t, v2.RecvFrames(), "slot 2 header")
	none(t, v1.RecvFrames(), "slot 1 event")

	// An RF call goes out on its slot; the other slot waits for it.
	if err := v1.SendHeader(network.CallHeader{TG: 1997}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Slot != 1 {
		t.Fatalf("slot %d", h.Slot)
	}
	if err := v2.SendHeader(network.CallHeader{TG: 1998}); !errors.Is(err, ErrSlotBusy) {
		t.Fatalf("other slot: %v", err)
	}
	_ = v1.EndFrames()
	recv(t, m.ends, "end")
	if err := v2.SendHeader(network.CallHeader{TG: 1998}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Slot != 2 {
		t.Fatalf("slot %d", h.Slot)
	}
	v1.SetFrames(false)
	none(t, m.frames, "frames off while slot 2 is linked")
	v2.SetFrames(false)
	if on := recv(t, m.frames, "frames off"); on {
		t.Fatal("frames on")
	}
}
