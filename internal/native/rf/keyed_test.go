package rf

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
)

// A call the radio keyed up before the slot's mode took the slot (a header
// an MMDVM hat held for late entry: network.CallHeader.Keyed) is not passed
// to that mode at all; one keyed up after it is.
func TestRFCallKeyedBeforeModeLinked(t *testing.T) {
	h := start(t, 2, Config{})
	keyed := h.clk.Now()
	h.clk.add(time.Second)
	other := newFakeMode("C")
	if err := h.e.Link(2, other); err != nil {
		t.Fatal(err)
	}
	recv(t, h.m[1].frames, "SetFrames")
	recv(t, other.frames, "SetFrames")

	h.sink.Header(network.CallHeader{Call: 10, SrcID: src, TG: 91, Slot: 2, Keyed: keyed})
	for i := range 3 {
		h.rfVoice(10, i)
	}
	h.sync()
	if s := h.status(2); s.State != StateRF {
		t.Errorf("status %+v, want the radio's call shown", s)
	}
	h.sink.End(10)
	h.sync()
	none(t, other.hdrs, "SendHeader")
	none(t, other.voice, "SendFrame")
	none(t, other.ends, "EndFrames")
	none(t, h.m[1].hdrs, "SendHeader to the old mode")

	h.clk.add(3 * time.Second) // past the hang
	h.tick()
	h.sink.Header(network.CallHeader{Call: 11, SrcID: src, TG: 91, Slot: 2, Keyed: h.clk.Now()})
	if hd := recv(t, other.hdrs, "SendHeader"); hd.SrcID != src {
		t.Errorf("SendHeader %+v", hd)
	}
}
