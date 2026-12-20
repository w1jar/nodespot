package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

func TestAMBEChipDStarRefusalLeavesPin(t *testing.T) {
	for _, encode := range []bool{false, true} {
		name := "DecodeDStar"
		if encode {
			name = "EncodeDStar"
		}
		t.Run(name, func(t *testing.T) {
			e, chip := chipEngine(t)
			e.mu.Lock()
			c := e.cfg
			e.active1, e.active = &instance{name: "dmrmode"}, &instance{name: "dstarmode"}
			e.mu.Unlock()
			t.Cleanup(func() { e.mu.Lock(); e.active1, e.active = nil, nil; e.mu.Unlock() })
			ds := e.envFor(c, "dstarmode").AMBE.(vocoder.DStar)
			dm := e.envFor(c, "dmrmode").AMBE
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			pin := func() (int, time.Time) { e.ambeMu.Lock(); defer e.ambeMu.Unlock(); return e.pin.slot, e.pin.last }
			chip.RefuseDStar.Store(true)
			slot, prev := pin()
			t.Logf("before slot=%d resets=%d", slot, chip.Resets.Load())
			if slot != 0 {
				t.Fatal("fixture already pinned")
			}
			for i := 1; i <= 2; i++ {
				var err error
				if encode {
					_, err = ds.EncodeDStar(ctx, &[vocoder.PCMSamples]int16{})
				} else {
					_, err = ds.DecodeDStar(ctx, [vocoder.DStarBytes]byte{1})
				}
				slot, stamp := pin()
				t.Logf("try=%d err=%v slot=%d refreshed=%v refusals=%d resets=%d", i, err, slot, stamp.After(prev), chip.Refused.Load(), chip.Resets.Load())
				if !errors.Is(err, vocoder.ErrUnsupported) || chip.Refused.Load() != 1 {
					t.Fatal("unexpected chip response")
				}
				if slot != 0 || stamp.After(prev) {
					t.Error("refusal acquired or refreshed the pin")
				}
				prev = stamp
				time.Sleep(2 * time.Millisecond)
			}
			before := chip.Decodes.Load()
			_, err := dm.Decode(ctx, [vocoder.AMBEBytes]byte{1})
			slot, _ = pin()
			t.Logf("TS1 decode=%v slot=%d chip decodes delta=%d resets=%d", err, slot, chip.Decodes.Load()-before, chip.Resets.Load())
			if chip.Resets.Load() != 1 {
				t.Error("unexpected extra reset")
			}
			if err != nil || slot != 1 || chip.Decodes.Load() == before {
				t.Error("TS1 could not immediately decode")
			}
		})
	}
}

// Giving the pin back after a refused D-Star frame leaves a reservation that
// was there before as it was (its expiry too), and leaves alone a pin that
// changed meanwhile: a release, then the other timeslot's claim.
func TestPinGiveBack(t *testing.T) {
	e, _ := chipEngine(t)
	pin := func() vocPin { e.ambeMu.Lock(); defer e.ambeMu.Unlock(); return e.pin }

	e.pinTake(2, true)
	held := pin()
	time.Sleep(2 * time.Millisecond)
	prev, at, ok := e.pinTakeFrom(2, true)
	if !ok {
		t.Fatal("slot 2 could not take its own pin")
	}
	e.pinGiveBack(2, prev, at)
	if p := pin(); p.slot != 2 || !p.last.Equal(held.last) {
		t.Fatalf("reservation after give-back: slot %d at %v, was slot 2 at %v", p.slot, p.last, held.last)
	}

	e.ReleaseVocoder()
	prev, at, _ = e.pinTakeFrom(2, true)
	e.ReleaseVocoder()
	if !e.pinTake(1, true) {
		t.Fatal("slot 1 could not take the released pin")
	}
	e.pinGiveBack(2, prev, at)
	if p := pin(); p.slot != 1 {
		t.Fatalf("give-back erased slot 1's claim: pin on slot %d", p.slot)
	}
}
