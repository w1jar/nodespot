package rf

import (
	"testing"
	"time"
)

// Activity: idle at first; an RF call is busy but is not the hat sending; a
// network call on the air is sending and busy, through its hang; LastTX
// remembers when the hat last started to transmit.
func TestActivity(t *testing.T) {
	h := start(t, 2, Config{})
	if a := h.e.Activity(); a.Busy || a.Sending || !a.LastTX.IsZero() {
		t.Fatalf("idle: %+v", a)
	}
	h.rfHeader(10, 2, src)
	h.sync()
	if a := h.e.Activity(); !a.Busy || a.Sending || !a.LastTX.IsZero() {
		t.Errorf("RF call: %+v", a)
	}
	h.sink.End(10)
	h.sync()
	if a := h.e.Activity(); !a.Busy || a.Sending {
		t.Errorf("RF hang: %+v", a)
	}
	h.clk.add(10 * time.Second)
	h.tick()
	if a := h.e.Activity(); a.Busy {
		t.Errorf("after the hang and the notice guard: %+v", a)
	}

	h.netOnAir(1, 20, src)
	if a := h.e.Activity(); !a.Busy || !a.Sending || !a.LastTX.Equal(h.clk.Now()) {
		t.Errorf("network call on the air: %+v", a)
	}
	h.m[0].end(20)
	h.sync()
	if a := h.e.Activity(); !a.Busy || !a.Sending {
		t.Errorf("network hang: %+v", a)
	}
	last := h.e.Activity().LastTX
	h.clk.add(10 * time.Second)
	h.tick()
	if a := h.e.Activity(); a.Busy || a.Sending || !a.LastTX.Equal(last) {
		t.Errorf("after the hang: %+v", a)
	}
}
