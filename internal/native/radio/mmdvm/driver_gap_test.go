package mmdvm_test

import (
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// sendCall sends a whole call of n frames on slot (StartTX, the frames,
// EndTX), with the frames arriving at at (zero: unknown).
func sendCall(t *testing.T, d *mmdvm.Driver, call uint64, src uint32, slot, n int, at time.Time) {
	t.Helper()
	if err := d.StartTX(network.CallHeader{Call: call, SrcID: src, TG: testTG, Slot: slot}); err != nil {
		t.Fatal(err)
	}
	for _, a := range testAMBE(n) {
		if err := d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:], At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.EndTX(slot); err != nil {
		t.Fatal(err)
	}
}

// A call queued directly behind another on its slot waits for the gap: its
// first burst goes on the air CallGap after the first call's terminator has
// played; with no gap set it follows at once.
func TestCallGapWhenQueued(t *testing.T) {
	for _, gap := range []time.Duration{0, 300 * time.Millisecond} {
		h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.CallGap = gap })
		al := &airLog{}
		h.d.SetAirFunc(al.add)
		h.waitOpen()
		sendCall(t, h.d, 1, testSrc, 2, 9, time.Time{})
		sendCall(t, h.d, 2, testSrc+1, 2, 6, time.Time{})
		al.wait(t, radio.AirOff, 2)
		offA, _ := al.find(radio.AirOff, 1)
		onB, _ := al.find(radio.AirOn, 2)
		idle := onB.At.Sub(offA.At)
		switch {
		case gap == 0 && (idle < 0 || idle > 100*time.Millisecond):
			t.Errorf("no gap: B on %v after A off, want at once", idle)
		case gap > 0 && (idle < gap || idle > gap+200*time.Millisecond):
			t.Errorf("gap %v: B on %v after A off", gap, idle)
		}
	}
}

// A call that finds its slot idle (the previous call played out more than
// the gap ago) is not held for the gap.
func TestCallGapNotWhenIdle(t *testing.T) {
	const gap = 300 * time.Millisecond
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.CallGap = gap })
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	h.waitOpen()
	sendCall(t, h.d, 1, testSrc, 1, 6, time.Time{})
	al.wait(t, radio.AirOff, 1)
	time.Sleep(gap + 100*time.Millisecond) // the hat has reported the slot empty by now
	t0 := time.Now()
	sendCall(t, h.d, 2, testSrc, 1, 6, time.Time{})
	if on := al.wait(t, radio.AirOn, 2); on.At.Sub(t0) > 150*time.Millisecond {
		t.Errorf("B went on the air %v after it was sent to an idle slot", on.At.Sub(t0))
	}
}

// The gap counts from the hat's report that the slot's buffer is empty, not
// from the model: while the hat still holds the first call, the next one is
// not written, and after the hat drains it waits CallGap more.
func TestCallGapWaitsForHatDrain(t *testing.T) {
	const gap = 200 * time.Millisecond
	h := start(t, fake.Options{Space: 40}, func(s *mmdvm.Settings) {
		s.CallGap, s.DrainWait = gap, time.Minute
	})
	h.waitOpen()
	a := testAMBE(9)
	nA := len(voiceCall(a, false))
	sendCall(t, h.d, 1, testSrc, 2, len(a), time.Time{})
	sendCall(t, h.d, 2, testSrc+1, 2, 6, time.Time{})
	// The hat plays the first call until all of it is written (writes are
	// paced on its fill), then stops reporting progress.
	for end := time.Now().Add(5 * time.Second); len(h.m.Sent(2)) < nA && time.Now().Before(end); {
		time.Sleep(mmdvm.BurstDuration)
		h.m.Drain(2, 1)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= nA })
	time.Sleep(time.Duration(nA)*mmdvm.BurstDuration + 200*time.Millisecond) // the model has played it out
	if n := len(h.m.Sent(2)); n != nA {
		t.Fatalf("%d bursts written while the hat still holds the first call, want %d", n, nA)
	}
	h.m.Drain(2, 100)
	drained := time.Now()
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) > nA })
	if el := time.Since(drained); el < gap {
		t.Errorf("the next call was written %v after the hat drained, want at least %v", el, gap)
	}
}

// AirOff waits for the hat to report the slot's buffer empty, then adds the
// radio's delay; AirOn adds the radio's delay too.
func TestAirOffWaitsForHatDrain(t *testing.T) {
	const delay = 150 * time.Millisecond
	h := start(t, fake.Options{Space: 40}, func(s *mmdvm.Settings) {
		s.RadioDelay, s.DrainWait = delay, time.Minute
	})
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	h.waitOpen()
	t0 := time.Now()
	sendCall(t, h.d, 4, testSrc, 1, 6, time.Time{})
	on := al.wait(t, radio.AirOn, 4)
	if el := on.At.Sub(t0); el < delay {
		t.Errorf("AirOn %v after the call was sent, want the radio delay %v at least", el, delay)
	}
	n := len(voiceCall(testAMBE(6), false))
	time.Sleep(time.Duration(n)*mmdvm.BurstDuration + 300*time.Millisecond)
	if _, ok := al.find(radio.AirOff, 4); ok {
		t.Fatal("AirOff before the hat reported its buffer empty")
	}
	h.m.Drain(1, 100)
	drained := time.Now()
	off := al.wait(t, radio.AirOff, 4)
	if off.At.Before(drained.Add(delay)) || off.At.After(drained.Add(delay+200*time.Millisecond)) {
		t.Errorf("AirOff at %v after the drain, want about the radio delay %v", off.At.Sub(drained), delay)
	}
}

// When the hat never reports the slot's buffer empty, AirOff falls back to
// the model's end (plus the radio delay) once DrainWait has passed.
func TestAirOffFallsBackToModel(t *testing.T) {
	h := start(t, fake.Options{Space: 40}, func(s *mmdvm.Settings) {
		s.RadioDelay, s.DrainWait = 50*time.Millisecond, 200*time.Millisecond
	})
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	h.waitOpen()
	sendCall(t, h.d, 5, testSrc, 2, 6, time.Time{})
	on := al.wait(t, radio.AirOn, 5)
	off := al.wait(t, radio.AirOff, 5)
	n := len(voiceCall(testAMBE(6), false))
	want := time.Duration(n) * mmdvm.BurstDuration
	if el := off.At.Sub(on.At); el < want-mmdvm.BurstDuration || el > want+100*time.Millisecond {
		t.Errorf("on the air %v by the model, want about %v", el, want)
	}
}

// The slot lag readout: audio queued behind the network shows as the slot's
// lag and peak in the status, and "tx done" logs lag_ms.
func TestSlotLagReadout(t *testing.T) {
	h, lb := startLogged(t, fake.Options{Space: 4}, nil) // little drains: the call stays queued
	h.waitOpen()
	if lag := h.d.Status().Lag; len(lag) != 0 {
		t.Fatalf("lag %+v on an idle hat", lag)
	}
	sendCall(t, h.d, 6, testSrc, 1, 30, time.Now().Add(-3*time.Second))
	var got radio.SlotLag
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if lag := h.d.Status().Lag; len(lag) == 1 {
			got = lag[0]
			break
		}
	}
	if got.Slot != 1 || got.LagMs < 3000 || got.LagMs > 6000 || got.PeakMs < got.LagMs {
		t.Fatalf("lag %+v, want slot 1 about 3 s behind", got)
	}
	h.d.AbortSlot(1)
	waitLog(t, lb, "mmdvm: tx done")
	if !strings.Contains(lb.String(), "lag_ms=") {
		t.Errorf("tx done has no lag_ms:\n%s", lb.String())
	}
	// Idle again: no lag, the peak stays for the window.
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if lag := h.d.Status().Lag; len(lag) == 1 && lag[0].LagMs == 0 {
			if lag[0].PeakMs < 3000 {
				t.Errorf("peak %d ms, want the 3 s seen", lag[0].PeakMs)
			}
			return
		}
	}
	t.Errorf("lag %+v after the call was dropped, want 0 with the peak", h.d.Status().Lag)
}
