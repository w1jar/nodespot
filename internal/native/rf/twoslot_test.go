package rf

import "testing"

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
