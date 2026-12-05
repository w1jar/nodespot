package mmdvm

import (
	"testing"
	"time"
)

// The peak of the slot lag readout covers the last ten minutes (TEST READOUT).
func TestSlotLagPeakWindow(t *testing.T) {
	var l slotLag
	t0 := time.Unix(1_000_000, 0)
	l.note(t0, 2*time.Second)
	l.note(t0.Add(time.Minute), 5*time.Second)
	l.note(t0.Add(2*time.Minute), time.Second)
	if p := l.peakAt(t0.Add(3 * time.Minute)); p != 5*time.Second {
		t.Errorf("peak %v, want 5s", p)
	}
	if p := l.peakAt(t0.Add(time.Minute + 9*time.Minute)); p != 5*time.Second {
		t.Errorf("peak %v just inside the window, want 5s", p)
	}
	if p := l.peakAt(t0.Add(time.Minute + 10*time.Minute + 10*time.Second)); p != time.Second {
		t.Errorf("peak %v once the 5 s fell out, want 1s", p)
	}
	if p := l.peakAt(t0.Add(30 * time.Minute)); p != 0 {
		t.Errorf("peak %v after the window, want 0", p)
	}
	// A bucket reused after a full turn starts over.
	l.note(t0.Add(lagWindow), 100*time.Millisecond)
	if p := l.peakAt(t0.Add(lagWindow)); p != 5*time.Second {
		t.Errorf("peak %v, want 5s (still inside)", p)
	}
}

// The lag is the arrival of the frame on the air against now, else of the
// next to play; 0 once everything has played.
func TestSlotLagOnAir(t *testing.T) {
	d := New(Settings{AllowTX: true, Modem: Config{Duplex: true}})
	now := time.Unix(2_000_000, 0)
	d.lag[0].aired(now.Add(-30*time.Millisecond), now.Add(-2*time.Second))
	d.lag[0].aired(now.Add(30*time.Millisecond), now.Add(-1900*time.Millisecond))
	if v := d.lagLocked(0, now); v != 2*time.Second {
		t.Errorf("lag %v, want 2s", v)
	}
	if v := d.lagLocked(0, now.Add(40*time.Millisecond)); v != 1940*time.Millisecond {
		t.Errorf("lag %v, want 1.94s", v)
	}
	if v := d.lagLocked(0, now.Add(time.Second)); v != 0 {
		t.Errorf("lag %v after all played, want 0", v)
	}
	if p := d.lag[0].peakAt(now.Add(time.Second)); p != 2*time.Second {
		t.Errorf("peak %v, want 2s", p)
	}
}
