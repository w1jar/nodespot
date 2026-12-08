package rf

import (
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
)

// anyHarness runs a duplex endpoint with one mode on TS2 that hears the radio
// on either slot (ShareAny).
func anyHarness(t *testing.T) (*harness, *fakeMode, func() int) {
	t.Helper()
	h := start(t, 2, Config{})
	for _, n := range []int{1, 2} {
		if err := h.e.Link(n, nil); err != nil {
			t.Fatal(err)
		}
	}
	m := newFakeMode("tgif")
	views, last := ShareAny(m, []int{1, 2}, 2)
	for i, n := range []int{1, 2} {
		if err := h.e.Link(n, views[i]); err != nil {
			t.Fatal(err)
		}
	}
	if on := recv(t, m.frames, "frames on"); !on {
		t.Fatal("frames off")
	}
	return h, m, last
}

// An RF call on either slot reaches the mode as a call on the mode's slot.
func TestShareAnyRFOnEitherSlot(t *testing.T) {
	h, m, _ := anyHarness(t)
	for i, slot := range []int{1, 2} {
		call := uint64(10 + i)
		h.rfHeader(call, slot, src)
		if hd := recv(t, m.hdrs, "SendHeader"); hd.Slot != 2 || hd.TG != 91 {
			t.Fatalf("RF on TS%d: header %+v, want slot 2", slot, hd)
		}
		h.rfVoice(call, 0)
		recv(t, m.voice, "voice")
		h.sink.End(call)
		recv(t, m.ends, "end")
		h.sync()
	}
}

// Calls from both slots at once: only the first reaches the mode.
func TestShareAnySimultaneousCalls(t *testing.T) {
	h, m, _ := anyHarness(t)
	h.rfHeader(10, 1, src)
	recv(t, m.hdrs, "first header")
	h.rfHeader(11, 2, src+1)
	h.rfVoice(11, 0)
	h.sync()
	none(t, m.hdrs, "second slot's header")
	h.rfVoice(10, 1)
	if f := recv(t, m.voice, "voice"); f.Call != 10 {
		t.Fatalf("frame %+v", f)
	}
	none(t, m.voice, "second slot's voice")
	h.sink.End(11)
	h.sync()
	none(t, m.ends, "second slot's end")
	h.sink.End(10)
	recv(t, m.ends, "first end")

	// The views themselves refuse it.
	v := ShareView(t)
	if err := v[0].SendHeader(network.CallHeader{}); err != nil {
		t.Fatal(err)
	}
	if err := v[1].SendHeader(network.CallHeader{}); !errors.Is(err, ErrSlotBusy) {
		t.Fatalf("other slot: %v", err)
	}
}

// ShareView is two ShareAny views of a fresh fake mode.
func ShareView(t *testing.T) []interface {
	SendHeader(network.CallHeader) error
} {
	t.Helper()
	vs, _ := ShareAny(newFakeMode("x"), []int{1, 2}, 2)
	return []interface {
		SendHeader(network.CallHeader) error
	}{vs[0], vs[1]}
}

// The mode's network calls go back on the slot the radio last used, TS2 until
// it has used another.
func TestShareAnyNetworkAnswersOnRadioSlot(t *testing.T) {
	h, m, last := anyHarness(t)
	if last() != 2 {
		t.Fatalf("default last slot %d", last())
	}
	// Before the radio speaks: slot 2.
	m.header(1, 2345678)
	for i := range DefaultPrebuffer {
		m.frame(1, i)
	}
	if st := recv(t, h.r.starts, "StartTX"); st.Slot != 2 {
		t.Fatalf("StartTX slot %d, want 2", st.Slot)
	}
	for range DefaultPrebuffer {
		recv(t, h.r.writes, "WriteVoice")
	}
	m.end(1)
	recv(t, h.r.ends, "EndTX")

	// The radio keys up on TS1; the next network call goes out on TS1.
	h.rfHeader(10, 1, src)
	recv(t, m.hdrs, "SendHeader")
	h.sink.End(10)
	recv(t, m.ends, "end")
	h.sync()
	if last() != 1 {
		t.Fatalf("last slot %d, want 1", last())
	}
	h.clk.add(DefaultHang + time.Second)
	h.tick()
	m.header(2, 2345678)
	for i := range DefaultPrebuffer {
		m.frame(2, i)
	}
	if st := recv(t, h.r.starts, "StartTX"); st.Slot != 1 {
		t.Fatalf("StartTX slot %d, want 1", st.Slot)
	}
}
