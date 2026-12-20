package rf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
)

// A radio's TG 4000 while a network call is on the air is refused as busy,
// like any key-up: it never reaches the mode, on IPSC3 too (third review of
// try/ipsc3, at b9b3f66). Only a network call not on the air yet gives way.
func TestUnlinkOnBusySlot(t *testing.T) {
	h := start(t, 2, Config{})
	h.netOnAir(2, 5, src)
	h.sink.Header(network.CallHeader{Call: 10, SrcID: 2345678, TG: 4000, Slot: 2})
	h.sync()
	none(t, h.m[1].hdrs, "SendHeader")
	if s := h.status(2); s.Busy != 1 || s.State != StateNet {
		t.Fatalf("slot status %+v", s)
	}
}
