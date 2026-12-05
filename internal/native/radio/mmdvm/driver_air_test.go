package mmdvm_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

type airLog struct {
	mu  sync.Mutex
	evs []radio.AirEvent
}

func (a *airLog) add(e radio.AirEvent) {
	a.mu.Lock()
	a.evs = append(a.evs, e)
	a.mu.Unlock()
}

func (a *airLog) get() []radio.AirEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]radio.AirEvent(nil), a.evs...)
}

func (a *airLog) find(k radio.AirKind, call uint64) (radio.AirEvent, bool) {
	for _, e := range a.get() {
		if e.Kind == k && e.Call == call {
			return e, true
		}
	}
	return radio.AirEvent{}, false
}

func (a *airLog) wait(t *testing.T, k radio.AirKind, call uint64) radio.AirEvent {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if e, ok := a.find(k, call); ok {
			return e
		}
	}
	t.Fatalf("no air event %d for call %d: %+v", k, call, a.get())
	return radio.AirEvent{}
}

// A backlog handed over at once is paced into the hat at the real-time rate:
// the FIFO never runs more than MaxLead ahead of the air, so the whole call
// takes about its own length to write.
func TestMaxLeadPaces(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true, Space: 40}, nil)
	h.waitOpen()
	const frames = 60 // 20 bursts, 1.2 s
	if err := h.d.StartTX(network.CallHeader{Call: 3, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	for _, a := range testAMBE(frames) {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 3, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	maxBursts := func(el time.Duration) int {
		return int((el+mmdvm.DefaultMaxLead)/mmdvm.BurstDuration) + 2
	}
	for end := t0.Add(600 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		n := len(h.m.Sent(2))
		if el := time.Since(t0); n > maxBursts(el) {
			t.Fatalf("%d bursts written after %v, want at most %d", n, el, maxBursts(el))
		}
	}
	want := len(voiceCall(testAMBE(frames), false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= want })
	if el := time.Since(t0); el < time.Duration(want)*mmdvm.BurstDuration-mmdvm.DefaultMaxLead-100*time.Millisecond {
		t.Errorf("%d bursts written in %v: not paced", want, el)
	}
}

// The air events follow the hat: on when the first burst is written, off once
// the terminator has played out, with the drift from the frames' arrival.
func TestAirEvents(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, nil)
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	if !h.d.ReportsAir() {
		t.Fatal("a DMR driver should report air")
	}
	if err := h.d.StartTX(network.CallHeader{Call: 7, SrcID: testSrc, TG: testTG, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	arrived := time.Now().Add(-2 * time.Second) // the network was 2 s ahead
	for _, a := range testAMBE(9) {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 7, Data: a[:], At: arrived}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(1); err != nil {
		t.Fatal(err)
	}
	on := al.wait(t, radio.AirOn, 7)
	off := al.wait(t, radio.AirOff, 7)
	if on.Slot != 1 || off.Slot != 1 {
		t.Errorf("slots %d %d", on.Slot, off.Slot)
	}
	want := len(voiceCall(testAMBE(9), false))
	if el := off.At.Sub(on.At); el < time.Duration(want-1)*mmdvm.BurstDuration {
		t.Errorf("on air for %v, want about %v", el, time.Duration(want)*mmdvm.BurstDuration)
	}
	d := al.wait(t, radio.AirDrift, 7)
	if d.Drift < 2*time.Second || d.Drift > 4*time.Second {
		t.Errorf("drift %v, want about 2 s", d.Drift)
	}
	waitLog(t, lb, "mmdvm: tx done")
	if log := lb.String(); strings.Contains(log, "drift_ms_start=-1") || !strings.Contains(log, "drift_ms_max=") {
		t.Errorf("tx done has no drift:\n%s", log)
	}
}

// At the end of a followed call, the silent frames still queued are dropped,
// while the silence between words is kept.
func TestTrailingSilenceDropped(t *testing.T) {
	h := start(t, fake.Options{Space: 2}, nil) // nothing drains: all stays queued
	h.waitOpen()
	if err := h.d.StartTX(network.CallHeader{Call: 5, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	ambe := testAMBE(30)
	// 6 speech, 6 silent (a pause), 6 speech, then 12 silent.
	silent := func(i int) bool { return (i >= 6 && i < 12) || i >= 18 }
	for i, a := range ambe {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 5, Data: a[:], Silent: silent(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		h.m.Drain(2, 2)
		if _, _, ended := decodeBursts(h.m.Sent(2)); ended {
			break
		}
	}
	_, got, ended := decodeBursts(h.m.Sent(2))
	if !ended {
		t.Fatal("no terminator")
	}
	if len(got) < 18 {
		t.Fatalf("%d frames, want the 18 up to the last word", len(got))
	}
	for i := 0; i < 18; i++ {
		if got[i] != ambe[i] {
			t.Fatalf("frame %d changed", i)
		}
	}
	// Only the frames already in the FIFO (at most its 2 bursts plus the one
	// in hand) may be left of the trailing silence.
	if extra := len(got) - 18; extra > 9 {
		t.Errorf("%d trailing silent frames kept", extra)
	}
}

// Call B started right after A ended is queued behind A: A's terminator goes
// out before B's header and A is not cut.
func TestNextCallQueuedBehind(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, nil)
	al := &airLog{}
	h.d.SetAirFunc(al.add)
	a, b := testAMBE(15), testAMBE(6)
	if err := h.d.StartTX(network.CallHeader{Call: 1, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for _, f := range a {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: f[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	if err := h.d.StartTX(network.CallHeader{Call: 2, SrcID: testSrc + 1, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for _, f := range b {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 2, Data: f[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	offB := al.wait(t, radio.AirOff, 2)
	offA, _ := al.find(radio.AirOff, 1)
	onB, _ := al.find(radio.AirOn, 2)
	if offA.At.IsZero() || onB.At.Before(offA.At) || offB.At.Before(onB.At) {
		t.Errorf("A off %v, B on %v, B off %v", offA.At, onB.At, offB.At)
	}
	want := len(voiceCall(a, false)) + len(voiceCall(b, false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= want })
	sent := h.m.Sent(2)
	nA := len(voiceCall(a, false))
	lcA, gotA, endA := decodeBursts(sent[:nA])
	lcB, gotB, endB := decodeBursts(sent[nA:])
	if lcA.Src != testSrc || !endA || len(gotA) < len(a) {
		t.Errorf("A: %+v ended %v, %d frames", lcA, endA, len(gotA))
	}
	if lcB.Src != testSrc+1 || !endB || len(gotB) < len(b) {
		t.Errorf("B: %+v ended %v, %d frames", lcB, endB, len(gotB))
	}
	if log := lb.String(); strings.Contains(log, "replaced") || strings.Contains(log, "reason=cut") {
		t.Errorf("A was cut:\n%s", log)
	}
}
