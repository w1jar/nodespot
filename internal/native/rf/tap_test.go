package rf

import (
	"bytes"
	"testing"
)

// The tap sees a copy of every RF frame and the end; the frames still reach
// the mode unchanged, in order, even when the tap's listener is far behind
// (its handler only drops).
func TestTapCopiesAndPassesThrough(t *testing.T) {
	h := start(t, 2, Config{})
	var got []TapEvent
	h.e.SetTap(func(ev TapEvent) { got = append(got, ev) }) // runs in the loop
	m := h.m[1]
	h.rfHeader(10, 2, src)
	recv(t, m.hdrs, "SendHeader")
	for i := range 9 {
		h.rfVoice(10, i)
	}
	h.sink.End(10)
	for i := range 9 {
		f := recv(t, m.voice, "SendFrame")
		if !bytes.Equal(f.Data, ambe(i)) {
			t.Fatalf("frame %d changed: %x", i, f.Data)
		}
	}
	recv(t, m.ends, "EndFrames")
	h.sync()
	if len(got) != 10 {
		t.Fatalf("tap saw %d events, want 9 frames and the end", len(got))
	}
	for i, ev := range got[:9] {
		if ev.End || ev.Slot != 2 || ev.Call != 10 || ev.SrcID != src || !bytes.Equal(ev.Frame[:], ambe(i)) {
			t.Errorf("event %d: %+v", i, ev)
		}
	}
	if end := got[9]; !end.End || end.Call != 10 || end.Slot != 2 {
		t.Errorf("end %+v", end)
	}
}

// A tap that drops everything (a full queue) changes nothing for the mode.
func TestTapDroppingChangesNothing(t *testing.T) {
	h := start(t, 2, Config{})
	h.e.SetTap(func(TapEvent) {})
	m := h.m[1]
	h.rfHeader(11, 2, src)
	recv(t, m.hdrs, "SendHeader")
	for i := range 300 {
		h.rfVoice(11, i)
	}
	for i := range 300 {
		if f := recv(t, m.voice, "SendFrame"); !bytes.Equal(f.Data, ambe(i)) {
			t.Fatalf("frame %d changed", i)
		}
	}
}

// Frames of a call the endpoint does not pass on (a busy slot) are not tapped.
func TestTapSkipsCallsNotPassedOn(t *testing.T) {
	h := start(t, 2, Config{})
	var n int
	h.e.SetTap(func(TapEvent) { n++ })
	h.netOnAir(2, 20, src+1)
	h.rfHeader(12, 2, src) // the slot is the network's: busy
	h.rfVoice(12, 0)
	h.sync()
	if n != 0 {
		t.Errorf("tap saw %d events of a busy call", n)
	}
}
