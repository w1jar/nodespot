package node

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// drainListen collects frames until n have come or the wait ends. Frames the
// listener has not read yet wait in its queue; a test that sends more than the
// queue holds before it reads uses collectListen.
func drainListen(l *Listener, n int) []ListenFrame {
	var got []ListenFrame
	for end := time.After(5 * time.Second); len(got) < n; {
		select {
		case f := <-l.C:
			got = append(got, f)
		case <-end:
			return got
		}
	}
	return got
}

// collectListen reads the listener in the background, as the audio socket
// does; the returned func waits for n frames.
func collectListen(l *Listener) func(n int) []ListenFrame {
	var mu sync.Mutex
	var got []ListenFrame
	go func() {
		for {
			select {
			case f := <-l.C:
				mu.Lock()
				got = append(got, f)
				mu.Unlock()
			case <-l.Done:
				return
			}
		}
	}()
	return func(n int) []ListenFrame {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			k := len(got)
			mu.Unlock()
			if k >= n {
				break
			}
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]ListenFrame(nil), got...)
	}
}

func frameDb(f *audio.Frame) float64 {
	var s float64
	for _, v := range f {
		s += float64(v) * float64(v)
	}
	return 20 * math.Log10(math.Sqrt(s/float64(len(f)))/32768+1e-12)
}

// A network call on a duplex hat is decoded by the meter's worker and given to
// the listeners tagged with its slot; the meter counts it as before.
func TestHatListenPublishesSlotTagged(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.slotRF.slots = []int{1, 2}
	e.listenSlots.Store(true) // a DMR network on both slots: a tile per slot
	l, ok := e.Listen().Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	wait := collectListen(l)
	r.netCall(1, 2345678, 999, 100, 5)
	got := wait(100)
	if len(got) != 100 {
		t.Fatalf("%d frames, want 100", len(got))
	}
	for _, f := range got {
		if f.Slot != 2 {
			t.Fatalf("slot %d, want 2", f.Slot)
		}
	}
	othersCallsN(t, e, 1)
}

// A single-slot hat tags 0.
func TestHatListenSingleSlotTagsZero(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 10, 5)
	got := drainListen(l, 10)
	if len(got) != 10 || got[0].Slot != 0 {
		t.Fatalf("%d frames, first %+v", len(got), got)
	}
}

// Calls the meter skips (echo, the radio's own ID) are decoded only while
// someone listens, and never counted.
func TestHatListenDecodesSkippedCallsOnlyWhileListening(t *testing.T) {
	v := &toneAMBE{}
	e, r := hatMeterEngine(t, v, nil)
	calls := func() int { v.mu.Lock(); defer v.mu.Unlock(); return v.calls }
	send := func(id uint64) {
		r.mu.Lock()
		f := r.ntap
		r.mu.Unlock()
		for i := range 30 {
			for len(r.meter.netJobs) > hatQueue/2 {
				time.Sleep(time.Millisecond)
			}
			f(rf.NetTapEvent{Slot: 2, Call: id, Mode: mode.YSF, Src: "N2CALL", Echo: true, Frame: [7]byte{20, 0, byte(i)}})
			r.sent(id, true, 1)
		}
		f(rf.NetTapEvent{Slot: 2, Call: id, Mode: mode.YSF, Src: "N2CALL", Echo: true, End: true})
		hatWait(t, "the queue", func() bool { return len(r.meter.netJobs) == 0 })
		time.Sleep(50 * time.Millisecond)
	}
	hatWait(t, "the probe", func() bool { return e.HatLevelNow().Vocoder == "ok" })
	base := calls()
	send(1)
	if n := calls() - base; n != 0 {
		t.Fatalf("%d decodes with nobody listening", n)
	}
	l, _ := e.Listen().Add()
	defer l.Close()
	wait := collectListen(l)
	send(2)
	if got := wait(30); len(got) != 30 {
		t.Fatalf("%d frames of the echo call, want 30", len(got))
	}
	if h := e.HatLevelNow(); h.OthersCalls != 0 || h.MemoryStations != 0 {
		t.Errorf("skipped call counted: %+v", h)
	}
}

// The listen AGC works on a copy: the meter reads the same level with and
// without a listener, and the browser hears the quiet call levelled up.
func TestHatListenAGCLeavesMeterAlone(t *testing.T) {
	e0, r0 := hatMeterEngine(t, &toneAMBE{}, nil)
	r0.call(1, 150, 2, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e0) == 1 })
	quiet := e0.HatLevelNow().History[0].P56Db
	// The brighter-Listen filter is off: this test is about the AGC's level.
	e, r := hatMeterEngine(t, &toneAMBE{}, func(c *Config) { c.Station.Advanced.ListenEmphasis = bp(false) })
	l, _ := e.Listen().Add()
	defer l.Close()
	wait := collectListen(l)
	r.call(1, 150, 2, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	p := e.HatLevelNow().History[0].P56Db
	if math.Abs(p-quiet) > 0.05 {
		t.Errorf("meter %.2f dBov with a listener, %.2f without", p, quiet)
	}
	r.netCall(2, 2345678, 999, 150, 2) // the radio's own call is not played; a network call is
	got := wait(150)
	if len(got) < 100 {
		t.Fatalf("%d frames", len(got))
	}
	if heard, raw := frameDb(&got[len(got)-1].PCM), toneDb(200); heard < raw+6 {
		t.Errorf("heard %.1f dBov, the raw call is %.1f: not levelled", heard, raw)
	}
}

// Leveling off does not stop Listen, and the status flags a missing vocoder.
func TestHatListenWithLevelerOffAndNoVocoder(t *testing.T) {
	v := &flipAMBE{}
	v.down.Store(true)
	e, _ := hatMeterEngine(t, v, nil)
	hatWait(t, "the vocoder missing", func() bool { return e.Status().Radio.VocoderMissing })
	v.down.Store(false)
	e.hatLvl.reprobe()
	hatWait(t, "the vocoder back", func() bool { return !e.Status().Radio.VocoderMissing })
}

// The browser's stream is real time: a tick with outgoing audio (a test
// tone) gives exactly one frame. What the radio receives is never played, with
// or without outgoing audio.
func TestListenOneFramePerTick(t *testing.T) {
	g := newRig(t, quietConfig())
	l, _ := g.e.Listen().Add()
	defer l.Close()
	if err := g.e.TestTone(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	g.step(40)
	for len(l.C) > 0 {
		<-l.C
	}
	for i := 0; i < 50; i++ {
		g.step(1)
		if n := len(l.C); n != 1 {
			t.Fatalf("tick %d: %d frames, want 1", i, n)
		}
		<-l.C
	}
}

// The radio's own received audio (a handheld keying the node) is not played
// in Listen: only what goes to the radio is.
func TestListenDoesNotPlayTheRadiosReceivedAudio(t *testing.T) {
	g := newRig(t, quietConfig())
	l, _ := g.e.Listen().Add()
	defer l.Close()
	g.r.SetCarrier(true)
	g.step(40)
	for i := 0; i < 100; i++ {
		g.r.Inject(frame(1000))
		g.step(1)
	}
	if n := len(l.C); n != 0 {
		t.Fatalf("%d frames of the radio's own audio published", n)
	}
}

// Radio RX without a carrier is not published, however much noise the sound
// card hears.
func TestListenNoRadioFramesWithoutCarrier(t *testing.T) {
	g := newRig(t, quietConfig())
	l, _ := g.e.Listen().Add()
	defer l.Close()
	for i := 0; i < 100; i++ {
		g.r.Inject(frame(300))
		g.step(1)
	}
	if n := len(l.C); n != 0 {
		t.Fatalf("%d frames without a carrier", n)
	}
}

func noiseFrame(amp float64) audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = int16(amp * math.Sin(float64(i)*2.1))
	}
	return f
}

// The listen AGC does not boost noise below its gate, fades it out, and its
// gain does not move while it is gated.
func TestListenAGCGateAndCap(t *testing.T) {
	a := newListenAGC()
	speech := noiseFrame(6000)
	for i := 0; i < 100; i++ {
		f := speech
		a.Process(&f)
	}
	g := a.GainDb()
	if g > listenMaxGainDb+0.001 {
		t.Errorf("gain %.1f dB over the cap", g)
	}
	for i := 0; i < 500; i++ {
		f := noiseFrame(20) // -64 dBFS
		in := f
		a.Process(&f)
		if frameDb(&f) > frameDb(&in)+0.01 {
			t.Fatalf("noise boosted at frame %d", i)
		}
		if i > 10 && frameDb(&f) > -80 {
			t.Fatalf("noise not faded out at frame %d: %.1f dBFS", i, frameDb(&f))
		}
	}
	if a.GainDb() != g {
		t.Errorf("gain moved while gated: %.2f to %.2f", g, a.GainDb())
	}
	// Quiet speech on a fresh AGC is capped at +12 dB.
	b := newListenAGC()
	for i := 0; i < 400; i++ {
		f := noiseFrame(400) // -41 dBFS: above the gate, far under the target
		b.Process(&f)
	}
	if b.GainDb() > listenMaxGainDb+0.001 || b.GainDb() < 6 {
		t.Errorf("gain %.1f dB, want near the +12 cap", b.GainDb())
	}
}

// Whatever the pattern the worker decodes in (a burst after a stall, three
// frames per BrandMeister packet), the listeners get one frame per 20 ms per
// slot: a call of 100 frames fed all at once takes about two seconds to play,
// and none is dropped.
func TestHatListenIsPacedAtRealTime(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.slotRF.slots = []int{1, 2}
	l, _ := e.Listen().Add()
	defer l.Close()
	var at []time.Time
	done := make(chan struct{})
	go func() {
		defer close(done)
		for len(at) < 100 {
			select {
			case <-l.C:
				at = append(at, time.Now())
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()
	r.netCall(1, 2345678, 999, 100, 5)
	<-done
	if len(at) != 100 {
		t.Fatalf("%d frames, want 100", len(at))
	}
	if span := at[99].Sub(at[0]); span < 1800*time.Millisecond || span > 2400*time.Millisecond {
		t.Errorf("100 frames took %v, want about 1.98 s (real time)", span)
	}
	// No window of a quarter second holds more than its real-time share.
	for i := 0; i+13 < len(at); i++ {
		if at[i+13].Sub(at[i]) < 200*time.Millisecond {
			t.Fatalf("14 frames within %v at frame %d: faster than real time", at[i+13].Sub(at[i]), i)
		}
	}
}

// lateAMBE answers like the software vocoder that does not reply in time
// while slow is set.
type lateAMBE struct {
	toneAMBE
	slow atomic.Bool
}

func (v *lateAMBE) Decode(ctx context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if v.slow.Load() {
		return [vocoder.PCMSamples]int16{}, vocoder.ErrTimeout
	}
	return v.toneAMBE.Decode(ctx, b)
}

// A decode timeout is a failure: it counts toward the backoff, and no silent
// frame is heard as if it had decoded.
func TestHatDecodeTimeoutIsAFailure(t *testing.T) {
	v := &lateAMBE{}
	e, _ := hatMeterEngine(t, v, nil)
	hatWait(t, "the probe", func() bool { return e.HatLevelNow().Vocoder == "ok" })
	v.slow.Store(true)
	m := e.hatLvl
	frame := [vocoder.AMBEBytes]byte{1, 2, 3}
	for i := 0; i < hatFailLimit; i++ {
		if _, ok := m.decode(context.Background(), 2, frame, time.Now()); ok {
			t.Fatalf("decode %d: a timeout counted as a decoded frame", i)
		}
		if m.decWhy != "timeout" {
			t.Fatalf("decode %d: why %q", i, m.decWhy)
		}
	}
	if m.downUntil.Load() == 0 {
		t.Fatal("timeouts did not reach the backoff")
	}
}

// The log tells the causes apart: a listened call whose frames time out logs a
// rate-limited "decode trouble" line and one "call" line at its end, and the
// listener hears silence for the failed frames (they keep their place, so the
// call stays one to one with the radio's frames).
func TestHatListenLogsTimeouts(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	v := &lateAMBE{}
	e, r := hatMeterEngine(t, v, nil)
	hatWait(t, "the probe", func() bool { return e.HatLevelNow().Vocoder == "ok" })
	v.slow.Store(true)
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 20, 5)
	hatWait(t, "the call line", func() bool { return strings.Contains(buf.String(), "listen: call") })
	out := buf.String()
	if n := strings.Count(out, "listen: decode trouble"); n != 1 {
		t.Errorf("%d decode trouble lines, want 1 (rate limited):\n%s", n, out)
	}
	if !strings.Contains(out, "timeouts=") || !strings.Contains(out, "why=timeout") || !strings.Contains(out, "backlogMax=") {
		t.Errorf("fields missing:\n%s", out)
	}
	if !strings.Contains(out, "released=") || !strings.Contains(out, "dropped=0") {
		t.Errorf("released/dropped missing:\n%s", out)
	}
	got := drainListen(l, 20)
	if len(got) != 20 {
		t.Fatalf("%d frames for the 20 failed decodes, want 20 of silence", len(got))
	}
	for i := range got {
		if got[i].PCM != (audio.Frame{}) {
			t.Fatalf("frame %d of a failed decode is not silence", i)
		}
	}
}

// oftenLateAMBE does not answer one frame in ten in time.
type oftenLateAMBE struct {
	toneAMBE
	n atomic.Int32
}

func (v *oftenLateAMBE) Decode(ctx context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if v.n.Add(1)%10 == 0 {
		return [vocoder.PCMSamples]int16{}, vocoder.ErrTimeout
	}
	return v.toneAMBE.Decode(ctx, b)
}

// A frame that does not decode in the middle of a call is no hole in Listen.
func TestHatListenFillsLateFrames(t *testing.T) {
	e, r := hatMeterEngine(t, &oftenLateAMBE{}, nil)
	hatWait(t, "the probe", func() bool { return e.HatLevelNow().Vocoder == "ok" })
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 40, 5)
	got := drainListen(l, 40)
	if len(got) != 40 {
		t.Fatalf("%d frames, want 40", len(got))
	}
	for i := range got[1:] {
		if got[i+1].PCM == (audio.Frame{}) {
			t.Errorf("frame %d is silent", i+1)
		}
	}
}

// On a two-slot radio, a call of a mode with one timeslot (YSF over the
// hat's DMR repack) is published as 0, the one tile's slot; a DMR call of
// the per-slot tiles keeps its slot. The condition is the dashboard's: Split,
// or a DMR network on both slots of a duplex hat.
func TestHatListenTagFollowsTheTiles(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.slotRF.slots = []int{1, 2}
	l, _ := e.Listen().Add()
	defer l.Close()
	for _, c := range []struct {
		name string
		want int
	}{{mode.YSF, 0}, {mode.NXDN, 0}, {mode.P25, 0}, {mode.M17, 0}, {mode.AllStar, 0}, {mode.EchoTest, 0}, {mode.TGIF, 2}} {
		e2, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
		if err := e2.Select(context.Background(), c.name, &mode.Target{ID: "12345"}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := e2.listenTagOf(2); got != c.want {
			t.Errorf("%s: tag %d, want %d", c.name, got, c.want)
		}
	}
	// The published frames: a YSF call is tagged 0 on the two-slot radio.
	wait := collectListen(l)
	r.netCall(1, 2345678, 999, 20, 5)
	got := wait(20)
	if len(got) != 20 {
		t.Fatalf("%d frames, want 20", len(got))
	}
	for _, f := range got {
		if f.Slot != 0 {
			t.Fatalf("slot %d, want 0 (single-timeslot mode)", f.Slot)
		}
	}
	// A DMR call on the per-slot tiles keeps its slot.
	e.listenSlots.Store(true)
	r.netCall(2, 2345678, 999, 20, 5)
	got = wait(40)
	if len(got) != 40 || got[39].Slot != 2 {
		t.Fatalf("%d frames, last %+v, want slot 2", len(got), got[len(got)-1])
	}
}

// A network call on a hat reaches the radio as coded frames, so the active
// mode has a talker but no audio. Step must not publish a silent frame per
// tick for it: those frames share tag 0 with the hat's decoded audio (the one
// tile) and would interleave with it, doubling the stream and garbling it.
func TestHatNetCallPublishesNoStepSilence(t *testing.T) {
	e, _, fakes := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	l, ok := e.Listen().Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	fakes[mode.YSF].KeyTalker(mode.Talker{Callsign: "N0CALL"})
	now := time.Now()
	for i := 0; i < 50; i++ {
		e.Step(now.Add(time.Duration(i) * audio.FrameDuration))
	}
	if n := len(l.C); n != 0 {
		t.Fatalf("%d frames published by Step for a call carried as coded frames, want 0", n)
	}
}

// A mode or target change drops what a slow decoder still has queued for the
// listeners, so the old call is not played (or decoded) after the switch.
func TestHatListenSwitchDropsBacklog(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{delay: 5 * time.Millisecond}, nil)
	r.manual, r.noEnd = true, true // no word from the radio side: frames wait
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 60, 5)
	if len(e.hatLvl.netJobs) == 0 {
		t.Skip("the decoder kept up; nothing to flush")
	}
	e.flushListen()
	hatWait(t, "the backlog dropped", func() bool {
		f, _, _, _, _ := paceCount(e.hatLvl, 0)
		return len(e.hatLvl.netJobs) == 0 && f == 0
	})
	quiet(t, l, 150*time.Millisecond, "the old call was flushed")
}

// Switching to a mode that is slow to connect does not play the old call's
// backlog meanwhile: it is dropped before the new mode is dialed.
func TestSwitchDropsListenBacklogBeforeConnect(t *testing.T) {
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station),
		RF: &tapRF{slotRF: slotRF{slots: []int{2}}}, Now: time.Now, AMBE: &toneAMBE{},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			fakes[n] = modetest.New(n)
			return &frameFake{Fake: fakes[n], ch: make(chan mode.FrameEvent, 4)}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	for _, n := range []string{mode.YSF, mode.BM} {
		if err := e.Select(ctx, n, &mode.Target{ID: "12345"}); err != nil {
			t.Fatal(err)
		}
	}
	l, ok := e.Listen().Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	hatWait(t, "the flushes of the first switches", func() bool { return len(e.hatLvl.flush) == 0 })
	time.Sleep(50 * time.Millisecond)
	p := e.hatLvl.pace
	for range 200 { // four seconds, on the radio already
		p.push(0, 7, &audio.Frame{1000}, true, time.Now())
	}
	p.decide(0, 7, true, 200)
	if n, _, _, _, _ := paceCount(e.hatLvl, 0); n < 50 {
		t.Fatalf("only %d frames queued before the switch", n)
	}
	left := -1
	fakes[mode.YSF].ConnectFn = func(mode.Target) error {
		left, _, _, _, _ = paceCount(e.hatLvl, 0)
		return nil
	}
	if err := e.Select(ctx, mode.YSF, &mode.Target{ID: "54321"}); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d frames of the old call still queued while the new mode connects", left)
	}
}
