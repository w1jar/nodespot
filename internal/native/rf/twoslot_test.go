package rf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Network calls on both slots go on the air at once; ending one leaves the
// other on the air.
func TestNetworkBothSlots(t *testing.T) {
	h := start(t, 2, Config{})
	a := h.netOnAir(1, 5, src)
	b := h.netOnAir(2, 6, src)
	if a.Slot != 1 || b.Slot != 2 || a.Call == b.Call {
		t.Fatalf("headers %+v %+v", a, b)
	}
	for _, s := range []int{1, 2} {
		if st := h.status(s); st.State != StateNet {
			t.Errorf("slot %d: %+v", s, st)
		}
	}
	// Frames interleave and both reach the radio.
	h.m[0].frame(5, DefaultPrebuffer)
	h.m[1].frame(6, DefaultPrebuffer)
	got := map[uint64]bool{}
	for range 2 {
		got[recv(t, h.r.writes, "WriteVoice").Call] = true
	}
	if !got[a.Call] || !got[b.Call] {
		t.Fatalf("writes %v", got)
	}
	// Ending slot 1 ends only slot 1.
	h.m[0].end(5)
	if s := recv(t, h.r.ends, "EndTX"); s != 1 {
		t.Fatalf("EndTX slot %d", s)
	}
	h.m[1].frame(6, DefaultPrebuffer+1)
	if f := recv(t, h.r.writes, "WriteVoice"); f.Call != b.Call {
		t.Fatalf("write for call %d", f.Call)
	}
	none(t, h.r.ends, "EndTX for slot 2")
	none(t, h.r.cuts, "cut")
	if st := h.status(2); st.State != StateNet {
		t.Errorf("slot 2: %+v", st)
	}
}

// Split: a different network on each slot, both carrying calls at once. A
// network that sends on its own TS2 goes on the air on the radio slot it is
// linked to.
func TestTwoSlotsTwoModes(t *testing.T) {
	h := start(t, 2, Config{})
	ts1, ts2 := h.m[0], h.m[1]

	// An RF call on TS1 reaches the TS1 network only, marked TS1.
	h.rfHeader(10, 1, src)
	if hd := recv(t, ts1.hdrs, "TS1 SendHeader"); hd.Slot != 1 {
		t.Errorf("TS1 SendHeader %+v", hd)
	}
	none(t, ts2.hdrs, "TS2 SendHeader")

	// Meanwhile the TS2 network's call goes out on TS2.
	if st := h.netOnAir(2, 20, src+1); st.Slot != 2 {
		t.Errorf("TS2 StartTX %+v", st)
	}
	if s := h.status(1); s.State != StateRF {
		t.Errorf("TS1 status %+v", s)
	}
	h.sink.End(10)
	recv(t, ts1.ends, "TS1 EndFrames")
	ts2.end(20)
	if slot := recv(t, h.r.ends, "EndTX"); slot != 2 {
		t.Errorf("EndTX(%d)", slot)
	}
	h.sync()

	// A call the TS1 network carries on its own TS2 goes out on TS1.
	h.clk.add(DefaultHang * 2)
	h.tick()
	ts1.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 30,
		Header: network.CallHeader{Call: 30, Src: "N1CALL", SrcID: src + 2, TG: 91, Slot: 2}}
	for i := range DefaultPrebuffer {
		ts1.frame(30, i)
	}
	if st := recv(t, h.r.starts, "StartTX"); st.Slot != 1 {
		t.Errorf("TS1 network call on slot %d, want 1", st.Slot)
	}
}
