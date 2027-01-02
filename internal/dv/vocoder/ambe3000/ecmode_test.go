package ambe3000

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// The chip's noise suppressor is turned on when the link opens and again with
// the rate after a pause (the server may have reset the chip meanwhile), and
// the answer is not taken for another one's.
func TestNoiseSuppressorOn(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkDMR(t, c, 1)
	if m := chip.ECMode(); m != [2]byte{0x10, 0x40} {
		t.Fatalf("ECMODE % x", m)
	}
	checkDStar(t, c, 2) // a rate change, with its own answer
	checkDMR(t, c, 3)
	if n := chip.ECModes.Load(); n != 1 {
		t.Errorf("ECMODE sent %d times in one call", n)
	}
	chip.Handle([]byte{startByte, 0, 3, typeControl, fieldECMode, 0x10, 0}) // as after a restart
	time.Sleep(rateAgain + 50*time.Millisecond)
	checkDMR(t, c, 4)
	if m := chip.ECMode(); m != [2]byte{0x10, 0x40} {
		t.Errorf("ECMODE % x after a pause", m)
	}
	if s := c.Stats(); s.Timeouts != 0 || chip.Resets.Load() != 1 {
		t.Errorf("%d timeouts, %d resets", s.Timeouts, chip.Resets.Load())
	}
	// The packet, as in the manual (with the parity field).
	if p := controlPacket(append([]byte{fieldECMode}, ecMode...)...); !bytes.Equal(p[:7], []byte{0x61, 0, 5, 0, 0x05, 0x10, 0x40}) {
		t.Errorf("packet % x", p)
	}
}
