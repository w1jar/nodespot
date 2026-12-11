package node

import (
	"context"
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// paceCount is what tag's queue holds: frames, frames cleared for release,
// decisions waiting for a frame, and the frames released and dropped so far.
func paceCount(m *hatMeter, tag int) (frames, ready, owed, released, dropped int) {
	m.pace.mu.Lock()
	defer m.pace.mu.Unlock()
	if q := m.pace.q[tag]; q != nil {
		return len(q.f), q.ready, q.owed, q.st.released, q.st.dropped
	}
	return
}

// quiet fails when the listener gets a frame within d.
func quiet(t *testing.T, l *Listener, d time.Duration, why string) {
	t.Helper()
	select {
	case <-l.C:
		t.Fatalf("a frame was published: %s", why)
	case <-time.After(d):
	}
}

// While the leveler holds a call, its decoded frames wait; each frame handed to
// the radio releases one, at the 20 ms rate.
func TestHatListenFramesWaitForTheRadio(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.manual, r.noEnd = true, true
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 30, 5)
	hatWait(t, "30 decoded frames", func() bool { f, _, _, _, _ := paceCount(e.hatLvl, 0); return f == 30 })
	quiet(t, l, 200*time.Millisecond, "the leveler still holds the call")
	r.sent(1, true, 10)
	if got := drainListen(l, 10); len(got) != 10 {
		t.Fatalf("%d frames for 10 sent, want 10", len(got))
	}
	quiet(t, l, 150*time.Millisecond, "only 10 frames were sent")
	r.sent(1, true, 20)
	if got := drainListen(l, 20); len(got) != 20 {
		t.Fatalf("%d frames for 20 more sent, want 20", len(got))
	}
	if f, _, _, rel, _ := paceCount(e.hatLvl, 0); f != 0 || rel != 30 {
		t.Errorf("%d frames left, %d released", f, rel)
	}
	r.endCall(1, 2345678, 999)
}

// Frames the radio side discards (the speech gate, the prebuffer) are
// discarded for the listeners too, whether the decoder is ahead or behind.
func TestHatListenDiscardsWhatTheRadioDiscards(t *testing.T) {
	for _, ahead := range []bool{true, false} {
		e, r := hatMeterEngine(t, &toneAMBE{}, nil)
		r.manual, r.noEnd = true, true
		l, _ := e.Listen().Add()
		if !ahead { // the word comes before the frames are decoded
			r.sent(1, false, 12)
			r.sent(1, true, 18)
		}
		r.netCall(1, 2345678, 999, 30, 5)
		if ahead {
			hatWait(t, "30 decoded frames", func() bool { f, _, _, _, _ := paceCount(e.hatLvl, 0); return f == 30 })
			r.sent(1, false, 12)
			r.sent(1, true, 18)
		}
		if got := drainListen(l, 18); len(got) != 18 {
			t.Fatalf("ahead=%v: %d frames, want 18", ahead, len(got))
		}
		quiet(t, l, 150*time.Millisecond, "12 frames were discarded")
		if f, _, owed, rel, dr := paceCount(e.hatLvl, 0); f != 0 || owed != 0 || rel != 18 || dr != 12 {
			t.Errorf("ahead=%v: frames %d owed %d released %d dropped %d", ahead, f, owed, rel, dr)
		}
		r.endCall(1, 2345678, 999)
		l.Close()
	}
}

// With leveling off every frame goes straight to the radio and Listen plays.
func TestHatListenLevelingOffStillReleases(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil) // the leveler is off
	e.hatLvl.mu.Lock()
	on := e.hatLvl.lvlOn
	e.hatLvl.mu.Unlock()
	if on {
		t.Fatal("the leveler is on")
	}
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 25, 5)
	if got := drainListen(l, 25); len(got) != 25 {
		t.Fatalf("%d frames, want 25", len(got))
	}
}

// An RF call (the radio's own transmission) is never played in Listen.
func TestHatListenRFCallIsNotPlayed(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.manual = true
	l, _ := e.Listen().Add()
	defer l.Close()
	r.call(1, 30, 2, true)
	hatWait(t, "the call", func() bool { return len(r.meter.jobs) == 0 })
	quiet(t, l, 300*time.Millisecond, "an RF call is not played")
	if f, _, _, _, _ := paceCount(e.hatLvl, 0); f != 0 {
		t.Errorf("%d RF frames queued for the listeners", f)
	}
}

// A call at a hat without the endpoint's word plays on the clock.
func TestHatListenNetCallWithoutWordPlaysOnTheClock(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	e.hatLvl.synced.Store(false)
	r.manual = true
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 20, 5)
	if got := drainListen(l, 20); len(got) != 20 {
		t.Fatalf("%d frames, want 20", len(got))
	}
}

// A slow decoder does not lose the count: the word comes first, the frames
// follow, and each plays once.
func TestHatListenSlowDecoderKeepsSync(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{delay: 8 * time.Millisecond}, nil)
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 40, 5)
	if got := drainListen(l, 40); len(got) != 40 {
		t.Fatalf("%d frames, want 40", len(got))
	}
	quiet(t, l, 100*time.Millisecond, "40 frames were sent")
}

// What a dead decoder owes is bounded, and the end of a call settles what has
// no partner.
func TestListenPacerOwedIsBoundedAndEndSettles(t *testing.T) {
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	p := newListenPacer(&h, nil)
	p.decide(1, 7, true, 10*listenOwedMax)
	if q := p.q[1]; q.owed != listenOwedMax {
		t.Fatalf("owed %d, want the bound %d", q.owed, listenOwedMax)
	}
	p.end(1, 7)
	if q := p.q[1]; q.owed != 0 || len(q.dec) != 0 {
		t.Fatalf("owed %d after the end", q.owed)
	}
	// A frame nobody decided about is dropped at the end; one that was cleared plays on.
	var f audio.Frame
	p.push(1, 8, &f, true, time.Now())
	p.push(1, 8, &f, true, time.Now())
	p.decide(1, 8, true, 1)
	p.end(1, 8)
	if q := p.q[1]; len(q.f) != 1 || q.ready != 1 {
		t.Fatalf("frames %d ready %d, want 1 and 1", len(q.f), q.ready)
	}
	p.tick(time.Now())
	if len(l.C) != 1 {
		t.Fatalf("%d published", len(l.C))
	}
}

// A frame the leveler marks silent (network.VoiceFrame.Silent: no speech by
// its gain index) still goes to the radio as it is, and the radio plays it
// (only the trailing ones still queued at the end may be dropped). Listen
// plays it as decoded too: a frame of zeros in its place cut quiet speech
// out mid-call, a step to digital silence and back that clicks.
func TestListenPacerSilentFramePlaysAsDecoded(t *testing.T) {
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	p := newListenPacer(&h, nil)
	for i := 0; i < 3; i++ {
		f := audio.Frame{int16(i + 1)}
		p.push(0, 1, &f, true, time.Now())
	}
	p.decide(0, 1, true, 1)
	p.decide(0, 1, true, 1) // marked silent (rf.NetSentEvent.Silent): the radio still plays it
	p.decide(0, 1, true, 1)
	var got []int16
	for i := 0; i < 3; i++ {
		p.tick(time.Now())
		got = append(got, (<-l.C).PCM[0])
	}
	if got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("released %v, want [1 2 3]", got)
	}
	// The word first, then the frames (a slow decoder): the same.
	p.decide(0, 2, true, 1)
	f := audio.Frame{9}
	p.push(0, 2, &f, true, time.Now())
	p.tick(time.Now())
	if g := <-l.C; g.PCM[0] != 9 {
		t.Fatalf("a late frame marked silent played %v, want 9", g.PCM[0])
	}
}

// A backlog cut while frames wait keeps the decisions aligned: the cut frames'
// decisions are skipped.
func TestListenPacerCutKeepsAlignment(t *testing.T) {
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	p := newListenPacer(&h, nil)
	n := listenPaceMax + 1
	for i := 0; i < n; i++ {
		f := audio.Frame{int16(i + 1)}
		p.push(0, 1, &f, true, time.Now())
	}
	kept := listenPaceKeep
	p.decide(0, 1, true, n) // n frames were sent; n-kept of them were cut
	if q := p.q[0]; q.ready != kept || q.skip != 0 {
		t.Fatalf("ready %d skip %d, want %d and 0", q.ready, q.skip, kept)
	}
	p.tick(time.Now())
	if f := <-l.C; f.PCM[0] != int16(n-kept+1) {
		t.Fatalf("first frame %d, want %d", f.PCM[0], n-kept+1)
	}
}

// The debug capture writes what the hub publishes to a WAV file per slot tag,
// closes it with its sizes when the call ends, never blocks the publisher and
// is capped.
func TestListenCaptureWritesWav(t *testing.T) {
	dir := t.TempDir()
	buf := &lockedBuf{}
	c := newListenCapture(dir, slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	tap := c.offer
	h.tap.Store(&tap)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.run(ctx); close(done) }()
	for i := 0; i < 50; i++ {
		f := audio.Frame{int16(i + 1), -2}
		h.Publish(2, &f)
		<-l.C
		for len(c.ch) > listenCapQueue/2 {
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	<-done
	b, err := os.ReadFile(filepath.Join(dir, "listen-slot2.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if want := 44 + 50*audio.FrameSamples*2; len(b) != want {
		t.Fatalf("%d bytes, want %d", len(b), want)
	}
	if string(b[:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || binary.LittleEndian.Uint32(b[24:]) != 8000 ||
		binary.LittleEndian.Uint16(b[22:]) != 1 || binary.LittleEndian.Uint16(b[34:]) != 16 {
		t.Fatalf("header %v", b[:44])
	}
	if n := binary.LittleEndian.Uint32(b[40:]); int(n) != 50*audio.FrameSamples*2 {
		t.Errorf("data size %d", n)
	}
	if n := binary.LittleEndian.Uint32(b[4:]); int(n) != len(b)-8 {
		t.Errorf("riff size %d", n)
	}
	if got := int16(binary.LittleEndian.Uint16(b[44+49*audio.FrameSamples*2:])); got != 50 {
		t.Errorf("first sample of the last frame %d, want 50", got)
	}
	if out := buf.String(); !strings.Contains(out, "listen: capture closed") || !strings.Contains(out, "listen-slot2.wav") || !strings.Contains(out, "frames=50") {
		t.Errorf("log:\n%s", out)
	}
}

// The publisher never waits for the capture: a full channel drops and counts.
func TestListenCaptureDropsWhenFull(t *testing.T) {
	c := newListenCapture(t.TempDir(), nil)
	var f audio.Frame
	for i := 0; i < listenCapQueue+10; i++ {
		c.offer(0, &f)
	}
	if c.lost.Load() != 10 {
		t.Fatalf("lost %d, want 10", c.lost.Load())
	}
}

// A call longer than the cap stops growing the file, and the next call after a
// pause starts a new one.
func TestListenCaptureCapAndNewCall(t *testing.T) {
	dir := t.TempDir()
	c := newListenCapture(dir, nil)
	now := time.Unix(1000, 0)
	var f audio.Frame
	limit := int(listenCapMax / audio.FrameDuration)
	for i := 0; i < limit+50; i++ {
		c.write(capFrame{tag: 0, pcm: f}, now)
		now = now.Add(audio.FrameDuration)
	}
	c.closeFile(0)
	st, err := os.Stat(filepath.Join(dir, "listen-slot0.wav"))
	if err != nil || st.Size() != int64(44+limit*audio.FrameSamples*2) {
		t.Fatalf("%v size %d", err, st.Size())
	}
	now = now.Add(listenCapGap)
	c.write(capFrame{tag: 0, pcm: f}, now)
	c.closeFile(0)
	if st, _ := os.Stat(filepath.Join(dir, "listen-slot0.wav")); st.Size() != 44+int64(audio.FrameSamples*2) {
		t.Fatalf("the next call's file is %d bytes", st.Size())
	}
}

// The radio plays the frames the leveler marks silent mid-call
// (rf.NetSentEvent.Silent: under the speech floor by the gain index); only
// trailing ones may be dropped, and those come as discards. Listen plays them
// as decoded too: zeros in their place made a quiet station choppy, with
// pauses the radio does not have.
func TestHatListenPlaysFramesMarkedSilent(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.manual, r.noEnd = true, true
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 30, 5)
	hatWait(t, "30 decoded frames", func() bool { f, _, _, _, _ := paceCount(e.hatLvl, 0); return f == 30 })
	r.mu.Lock()
	f := r.nsent
	r.mu.Unlock()
	f(rf.NetSentEvent{Slot: 2, Call: 1, Sent: true, N: 10})
	f(rf.NetSentEvent{Slot: 2, Call: 1, Sent: true, N: 10, Silent: true})
	f(rf.NetSentEvent{Slot: 2, Call: 1, Sent: true, N: 10})
	got := drainListen(l, 30)
	if len(got) != 30 {
		t.Fatalf("%d frames, want 30", len(got))
	}
	zeros := 0
	for i := range got {
		if got[i].PCM == (audio.Frame{}) {
			zeros++
		}
	}
	if zeros != 0 {
		t.Fatalf("%d of 30 frames played as zeros; the radio played all of them", zeros)
	}
	r.endCall(1, 2345678, 999)
}

// Every frame handed to the pacer is accounted for in the call line's counts,
// those a call's end throws away before the radio side said what became of
// them (discarded) too, and so are the radio side's words no frame came for
// (forgot).
func TestHatListenCountsEveryDiscard(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.manual, r.noEnd = true, true
	l, _ := e.Listen().Add()
	defer l.Close()
	r.netCall(1, 2345678, 999, 10, 5)
	hatWait(t, "10 frames queued", func() bool { f, _, _, _, _ := paceCount(e.hatLvl, 0); return f == 10 })
	r.sent(1, true, 4)
	drainListen(l, 4)
	e.hatLvl.pace.end(0, 1) // the call ends with 6 frames still waiting for a word
	st := e.hatLvl.pace.take(0)
	if st.pushed != 10 || st.released != 4 || st.discarded != 6 {
		t.Fatalf("pushed %d released %d discarded %d, want 10 4 6", st.pushed, st.released, st.discarded)
	}
	p := newListenPacer(e.Listen(), nil)
	p.decide(3, 9, true, listenOwedMax+7)
	if st := p.take(3); st.forgot != 7 {
		t.Fatalf("forgot %d, want 7", st.forgot)
	}
}

// A switch flushes the pacer: queued frames go, and the decisions still to
// come for the undecided ones are skipped, so they never release a frame of
// the next call.
func TestListenPacerFlushSkipsUndecided(t *testing.T) {
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	p := newListenPacer(&h, nil)
	for i := 0; i < 5; i++ {
		f := audio.Frame{1}
		p.push(0, 1, &f, true, time.Now())
	}
	p.decide(0, 1, true, 2) // two are cleared, three wait
	p.flush()
	q := p.q[0]
	if len(q.f) != 0 || q.ready != 0 || q.skip != 3 || q.st.discarded != 5 {
		t.Fatalf("frames %d ready %d skip %d discarded %d", len(q.f), q.ready, q.skip, q.st.discarded)
	}
	f := audio.Frame{7}
	p.push(0, 2, &f, true, time.Now())
	p.decide(0, 1, true, 3) // the old call's words are used up by the skip
	if q.ready != 0 {
		t.Fatalf("ready %d after the old words, want 0", q.ready)
	}
	p.decide(0, 2, true, 1)
	p.tick(time.Now())
	if got := <-l.C; got.PCM[0] != 7 {
		t.Fatalf("frame %d, want 7", got.PCM[0])
	}
}

// A frame thrown away before it decoded uses up a decision already waiting
// for it, or skips the one still to come.
func TestListenPacerDropFrame(t *testing.T) {
	var h ListenHub
	l, _ := h.Add()
	defer l.Close()
	p := newListenPacer(&h, nil)
	f := audio.Frame{1}
	p.push(0, 1, &f, true, time.Now())
	p.flush()
	p.q[0].skip = 0
	p.decide(0, 1, true, 2) // words ahead of their frames
	if q := p.q[0]; q.owed != 2 {
		t.Fatalf("owed %d, want 2", q.owed)
	}
	p.dropFrame(0)
	if q := p.q[0]; q.owed != 1 || len(q.dec) != 1 || q.dec[0].n != 1 {
		t.Fatalf("owed %d dec %v", q.owed, q.dec)
	}
	p.dropFrame(0)
	p.dropFrame(0)
	if q := p.q[0]; q.owed != 0 || len(q.dec) != 0 || q.skip != 1 {
		t.Fatalf("owed %d dec %d skip %d", q.owed, len(q.dec), q.skip)
	}
}
