package mmdvm_test

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// play makes the fake hat play slot in real time, one burst per
// BurstDuration, after a late start, never playing its last keep bursts
// (keep 1: a hat that never reports the slot empty). It stops with the test.
func play(h *harness, slot int, late time.Duration, keep int) {
	go func() {
		select {
		case <-time.After(late):
		case <-h.ctx.Done():
			return
		}
		tk := time.NewTicker(mmdvm.BurstDuration)
		defer tk.Stop()
		for {
			select {
			case <-tk.C:
				if h.m.State().FIFO[slot-1] > keep {
					h.m.Drain(slot, 1)
				}
			case <-h.ctx.Done():
				return
			}
		}
	}()
}

// Writes are paced on the fill the hat reports: a hat that has not started
// playing gets about MaxLead of bursts, not MaxLead more for every
// MaxLead of time that passes by the writes alone.
func TestMaxLeadPacesOnHatFill(t *testing.T) {
	h := start(t, fake.Options{Space: 40}, nil)
	h.waitOpen()
	sendCall(t, h.d, 1, testSrc, 2, 60, time.Time{})
	time.Sleep(time.Second)
	max := int(mmdvm.DefaultMaxLead/mmdvm.BurstDuration) + 3
	if n := len(h.m.Sent(2)); n > max {
		t.Fatalf("%d bursts written to a hat that plays none, want at most %d", n, max)
	}
	play(h, 2, 0, 0)
	want := len(voiceCall(testAMBE(60), false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= want })
}

// A hat that starts playing late holds the call longer than the writes say;
// with no empty report, the AirOff falls back to the end its fill shows,
// not to the end by the writes alone.
func TestAirOffFallbackFollowsHatFill(t *testing.T) {
	const late = 600 * time.Millisecond
	h := start(t, fake.Options{Space: 40}, func(s *mmdvm.Settings) { s.DrainWait = 300 * time.Millisecond })
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	h.waitOpen()
	play(h, 1, late, 1)
	t0 := time.Now()
	sendCall(t, h.d, 8, testSrc, 1, 15, time.Time{})
	off := al.wait(t, radio.AirOff, 8)
	n := len(voiceCall(testAMBE(15), false))
	want := late + time.Duration(n-1)*mmdvm.BurstDuration // the last burst never drains
	if el := off.At.Sub(t0); el < want-150*time.Millisecond || el > want+400*time.Millisecond {
		t.Errorf("AirOff %v after the call was sent, want about %v (the hat's fill)", el, want)
	}
}

// A call started after the previous one's bursts were all written, while
// the hat still plays them, waits for the gap after the hat drains.
func TestCallGapWhenStartedWhilePlaying(t *testing.T) {
	const gap = 200 * time.Millisecond
	h := start(t, fake.Options{Space: 40}, func(s *mmdvm.Settings) {
		s.CallGap, s.DrainWait = gap, time.Minute
	})
	h.waitOpen()
	a := testAMBE(9)
	nA := len(voiceCall(a, false))
	sendCall(t, h.d, 1, testSrc, 2, len(a), time.Time{})
	for end := time.Now().Add(5 * time.Second); len(h.m.Sent(2)) < nA && time.Now().Before(end); {
		time.Sleep(mmdvm.BurstDuration)
		h.m.Drain(2, 1)
	}
	time.Sleep(time.Duration(nA)*mmdvm.BurstDuration + 200*time.Millisecond) // the model has played it out
	sendCall(t, h.d, 2, testSrc+1, 2, 6, time.Time{})
	time.Sleep(300 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != nA {
		t.Fatalf("%d bursts written while the hat still holds the first call, want %d", n, nA)
	}
	h.m.Drain(2, 100)
	drained := time.Now()
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) > nA })
	if el := time.Since(drained); el < gap {
		t.Errorf("the next call was written %v after the hat drained, want at least %v", el, gap)
	}
	h.m.Drain(2, 100)
	play(h, 2, 0, 0)
}

// A call that follows within the gap of the previous one's end (it found
// the slot just drained) still waits the rest of the gap.
func TestCallGapRightAfterDrain(t *testing.T) {
	const gap = 300 * time.Millisecond
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.CallGap = gap })
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	h.waitOpen()
	sendCall(t, h.d, 1, testSrc, 1, 6, time.Time{})
	offA := al.wait(t, radio.AirOff, 1)
	sendCall(t, h.d, 2, testSrc, 1, 6, time.Time{})
	if onB := al.wait(t, radio.AirOn, 2); onB.At.Sub(offA.At) < gap {
		t.Errorf("B on %v after A off, want the gap %v", onB.At.Sub(offA.At), gap)
	}
}
