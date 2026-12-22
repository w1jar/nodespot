package rf

import (
	"bytes"
	"errors"
	"log/slog"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	imbecodec "github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

const parrotStation = 7654321

func newTestParrot(t *testing.T, max int, delay time.Duration) *Parrot {
	t.Helper()
	p := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), MaxFrames: max, Delay: delay,
		StationID: parrotStation, Callsign: "PARROT", Tick: -1})
	p.SetFrames(true)
	t.Cleanup(func() { p.SetFrames(false) })
	return p
}

func ambeFrame(n int) network.VoiceFrame {
	d := make([]byte, dmr.AMBELen)
	for i := range d {
		d[i] = byte(n + i)
	}
	return network.VoiceFrame{Codec: network.CodecAMBE, Data: d}
}

func recordCall(t *testing.T, p *Parrot, h network.CallHeader, n int) {
	t.Helper()
	if err := p.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := p.SendFrame(ambeFrame(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.EndFrames(); err != nil {
		t.Fatal(err)
	}
}

func drainEvents(p *Parrot) []mode.FrameEvent {
	var evs []mode.FrameEvent
	for {
		select {
		case ev := <-p.RecvFrames():
			evs = append(evs, ev)
		default:
			return evs
		}
	}
}

// playAll steps the Parrot at frame rate from t0 until it is idle and returns
// every event and the time of each voice frame.
func playAll(p *Parrot, t0 time.Time, limit int) (evs []mode.FrameEvent, at []time.Time) {
	for i := 0; i < limit; i++ {
		now := t0.Add(time.Duration(i) * audio.FrameDuration)
		p.Step(now)
		for _, ev := range drainEvents(p) {
			evs = append(evs, ev)
			if ev.Kind == mode.FrameVoice {
				at = append(at, now)
			}
		}
	}
	return
}

func TestParrotRecordsThenReplaysTheSameFrames(t *testing.T) {
	p := newTestParrot(t, 3000, time.Second)
	if c, ok := p.FrameCodec(); !ok || c != network.CodecAMBE {
		t.Fatalf("codec %v %v", c, ok)
	}
	recordCall(t, p, network.CallHeader{Call: 9, Src: "N0CALL", SrcID: 1234567, TG: 91, Slot: 1}, 10)
	start := p.endAt
	// Nothing plays before the delay.
	p.Step(start.Add(time.Second - time.Millisecond))
	if evs := drainEvents(p); len(evs) != 0 {
		t.Fatalf("played before the delay: %v", evs)
	}
	evs, at := playAll(p, start.Add(time.Second), 30)
	if len(evs) != 12 {
		t.Fatalf("%d events, want header + 10 frames + end", len(evs))
	}
	h := evs[0]
	if h.Kind != mode.FrameHeader || h.Header.TG != 91 || h.Header.Slot != 1 || h.Header.SrcID != parrotStation || h.Header.Src != "PARROT" || h.Header.Call != h.Call {
		t.Errorf("header %+v", h)
	}
	for i := 0; i < 10; i++ {
		ev := evs[1+i]
		want := ambeFrame(i)
		if ev.Kind != mode.FrameVoice || ev.Call != h.Call || string(ev.Frame.Data) != string(want.Data) || ev.Frame.Codec != network.CodecAMBE {
			t.Fatalf("frame %d: %+v", i, ev)
		}
		if i > 0 && at[i].Sub(at[i-1]) != audio.FrameDuration {
			t.Errorf("frame %d at %v after the last, want %v", i, at[i].Sub(at[i-1]), audio.FrameDuration)
		}
	}
	if e := evs[11]; e.Kind != mode.FrameEnd || e.Call != h.Call {
		t.Errorf("end %+v", e)
	}
	// Idle again: a later step plays nothing.
	p.Step(start.Add(time.Minute))
	if evs := drainEvents(p); len(evs) != 0 {
		t.Errorf("played again: %v", evs)
	}
}

func TestParrotKeepsPrivateAndSlot(t *testing.T) {
	p := newTestParrot(t, 3000, 0)
	recordCall(t, p, network.CallHeader{SrcID: 1234567, TG: 2000, Slot: 2, Private: true}, 2)
	evs, _ := playAll(p, p.endAt, 5)
	if len(evs) != 4 || !evs[0].Header.Private || evs[0].Header.Slot != 2 || evs[0].Header.TG != 2000 {
		t.Fatalf("%+v", evs)
	}
}

func TestParrotLengthCap(t *testing.T) {
	p := newTestParrot(t, 5, 0)
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 9)
	evs, _ := playAll(p, p.endAt, 20)
	if len(evs) != 7 {
		t.Fatalf("%d events, want header + 5 frames + end", len(evs))
	}
	for i := 0; i < 5; i++ {
		if string(evs[1+i].Frame.Data) != string(ambeFrame(i).Data) {
			t.Errorf("frame %d is not the %dth recorded", i, i)
		}
	}
}

func TestParrotKeyUpDuringPlaybackIsIgnored(t *testing.T) {
	p := newTestParrot(t, 3000, 0)
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 6)
	t0 := p.endAt
	p.Step(t0)
	p.Step(t0.Add(audio.FrameDuration))
	if p.ph != parrotPlaying {
		t.Fatal("not playing")
	}
	if err := p.SendHeader(network.CallHeader{TG: 92, Slot: 2}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("SendHeader: %v", err)
	}
	_ = p.SendFrame(ambeFrame(99))
	_ = p.EndFrames()
	evs, _ := playAll(p, t0.Add(2*audio.FrameDuration), 20)
	evs = append(drainEvents(p), evs...)
	n := 0
	for _, ev := range evs {
		if ev.Kind == mode.FrameHeader && ev.Header.TG != 91 {
			t.Errorf("the second call was played: %+v", ev)
		}
		if ev.Kind == mode.FrameVoice {
			n++
		}
	}
	if p.ph != parrotIdle {
		t.Errorf("phase %v after the playback", p.ph)
	}
	// The queue drained above held some events already; the call finished.
	if n > 6 {
		t.Errorf("%d frames, want at most 6", n)
	}
}

func TestParrotKeyUpDuringDelayReplacesTheRecording(t *testing.T) {
	p := newTestParrot(t, 3000, time.Second)
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 4)
	recordCall(t, p, network.CallHeader{TG: 93, Slot: 2}, 2)
	evs, _ := playAll(p, p.endAt.Add(time.Second), 10)
	if len(evs) != 4 || evs[0].Header.TG != 93 {
		t.Fatalf("%+v", evs)
	}
}

func TestParrotEmptyCallAndStop(t *testing.T) {
	p := newTestParrot(t, 3000, 0)
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 0)
	p.Step(p.c.Now().Add(time.Second))
	if evs := drainEvents(p); len(evs) != 0 {
		t.Fatalf("an empty call played: %v", evs)
	}
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 3)
	p.SetFrames(false)
	p.Step(p.c.Now().Add(time.Second))
	if evs := drainEvents(p); len(evs) != 0 {
		t.Fatalf("played after SetFrames(false): %v", evs)
	}
	if err := p.SendHeader(network.CallHeader{}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Errorf("SendHeader while off: %v", err)
	}
}

func TestParrotRunsOnItsOwnTicker(t *testing.T) {
	p := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Delay: 0, StationID: parrotStation, Tick: 2 * time.Millisecond})
	p.SetFrames(true)
	defer p.SetFrames(false)
	recordCall(t, p, network.CallHeader{TG: 91, Slot: 2}, 3)
	var got []mode.FrameEvent
	deadline := time.After(2 * time.Second)
	for len(got) < 5 {
		select {
		case ev := <-p.RecvFrames():
			got = append(got, ev)
		case <-deadline:
			t.Fatalf("got %d events", len(got))
		}
	}
	if got[4].Kind != mode.FrameEnd {
		t.Errorf("%+v", got)
	}
}

// Linked through Share, a call on slot 1 comes back on slot 1.
func TestParrotPlaysOnTheSlotOfTheCall(t *testing.T) {
	p := newTestParrot(t, 3000, 0)
	views := Share(p, []int{1, 2})
	for _, v := range views {
		v.SetFrames(true)
	}
	defer func() {
		for _, v := range views {
			v.SetFrames(false)
		}
	}()
	if err := views[0].SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	_ = views[0].SendFrame(ambeFrame(1))
	_ = views[0].EndFrames()
	go func() {
		for i := 0; i < 5; i++ {
			p.Step(p.endAt.Add(time.Duration(i) * audio.FrameDuration))
		}
	}()
	select {
	case ev := <-views[0].RecvFrames():
		if ev.Kind != mode.FrameHeader || ev.Header.Slot != 1 || ev.Header.TG != 91 {
			t.Fatalf("%+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing on slot 1")
	}
	select {
	case ev := <-views[1].RecvFrames():
		t.Fatalf("slot 2 got %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestParrotLoopGuardExemptAndIDFallback(t *testing.T) {
	p := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Tick: -1})
	p.SetFrames(true)
	defer p.SetFrames(false)
	if !loopExempt(p) || !loopExempt(Share(p, []int{1, 2})[0]) {
		t.Error("the Parrot, alone or shared, is not exempt")
	}
	if loopExempt(&Bridge{}) || loopExempt(newFakeMode("x")) {
		t.Error("another mode is exempt")
	}
	recordCall(t, p, network.CallHeader{SrcID: 1234567, TG: 91, Slot: 2}, 1)
	evs, _ := playAll(p, p.endAt, 3)
	if len(evs) == 0 || evs[0].Header.SrcID != 1234567 {
		t.Fatalf("with no station ID the radio's stays: %+v", evs)
	}
}

// codecParrot is a Parrot with a codec and the fake vocoder, on a fake mode.
func codecParrot(t *testing.T, codec string, voc *fakeAMBE) (*Parrot, *modetest.Fake, *bytes.Buffer) {
	t.Helper()
	m := modetest.New(mode.EchoTest)
	var logs bytes.Buffer
	var av vocoder.AMBE
	if voc != nil {
		av = voc
	}
	p := NewParrot(ParrotConfig{Mode: m, MaxFrames: 3000, Delay: 0, StationID: parrotStation, Callsign: "PARROT",
		Tick: -1, Codec: codec, AMBE: av, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	p.SetFrames(true)
	t.Cleanup(func() { p.SetFrames(false) })
	return p, m, &logs
}

// recordLoud records n frames of 100, 110, ... in the first byte.
func recordLoud(t *testing.T, p *Parrot, n int) {
	t.Helper()
	if err := p.SendHeader(network.CallHeader{Call: 1, Src: "N0CALL", SrcID: 1234567, TG: 91, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := p.SendFrame(ambeFrame(100 + 10*i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.EndFrames(); err != nil {
		t.Fatal(err)
	}
}

// waitReady waits for the coding of the recording to finish.
func waitReady(t *testing.T, p *Parrot) {
	t.Helper()
	for i := 0; i < 500; i++ {
		p.mu.Lock()
		r := p.ready
		p.mu.Unlock()
		if r {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the recording was never coded")
}

func voiceData(evs []mode.FrameEvent) [][]byte {
	var out [][]byte
	for _, ev := range evs {
		if ev.Kind == mode.FrameVoice {
			out = append(out, ev.Frame.Data)
		}
	}
	return out
}

// Plain is a passthrough: the frames are byte-identical and the vocoder is
// never used, even when there is one.
func TestParrotPlainIsPassthrough(t *testing.T) {
	voc := &fakeAMBE{}
	p, _, _ := codecParrot(t, echotest.CodecPlain, voc)
	recordLoud(t, p, 8)
	evs, _ := playAll(p, p.endAt, 20)
	got := voiceData(evs)
	if len(got) != 8 {
		t.Fatalf("%d frames", len(got))
	}
	for i, d := range got {
		if !bytes.Equal(d, ambeFrame(100+10*i).Data) {
			t.Errorf("frame %d changed: %x", i, d)
		}
	}
	if voc.dec != 0 || voc.enc != 0 {
		t.Errorf("vocoder used: %d decodes, %d encodes", voc.dec, voc.enc)
	}
}

// Another codec is a transcoding test: decode, codec, encode, with the same
// frame count and the frame timing of one per 20 ms.
func TestParrotTranscodes(t *testing.T) {
	voc := &fakeAMBE{}
	p, _, _ := codecParrot(t, echotest.CodecULaw, voc)
	recordLoud(t, p, 8)
	waitReady(t, p)
	evs, at := playAll(p, p.endAt, 20)
	got := voiceData(evs)
	if len(got) != 8 || len(at) != 8 {
		t.Fatalf("%d frames, want 8", len(got))
	}
	changed := 0
	for i, d := range got {
		want := byte(iax2.ULawDecode(iax2.ULawEncode(int16(100 + 10*i))))
		if len(d) != dmr.AMBELen || d[0] != want {
			t.Errorf("frame %d: %x, want first byte %d", i, d, want)
		}
		if !bytes.Equal(d, ambeFrame(100+10*i).Data) {
			changed++
		}
		if i > 0 && at[i].Sub(at[i-1]) != audio.FrameDuration {
			t.Errorf("frame %d came %v after the last", i, at[i].Sub(at[i-1]))
		}
	}
	if changed == 0 {
		t.Error("the codec changed no frame")
	}
	if voc.dec != 8 || voc.enc != 8 {
		t.Errorf("%d decodes, %d encodes, want 8 each", voc.dec, voc.enc)
	}
}

// With the ambe codec the decode and re-encode is the one generation.
func TestParrotAMBEIsOneGeneration(t *testing.T) {
	voc := &fakeAMBE{}
	p, _, _ := codecParrot(t, echotest.CodecAMBE, voc)
	recordLoud(t, p, 5)
	waitReady(t, p)
	evs, _ := playAll(p, p.endAt, 10)
	if got := voiceData(evs); len(got) != 5 {
		t.Fatalf("%d frames", len(got))
	}
	if voc.dec != 5 || voc.enc != 5 {
		t.Errorf("%d decodes, %d encodes, want 5 each", voc.dec, voc.enc)
	}
}

// A failing vocoder plays the original frames, and warns once.
func TestParrotVocoderFailureFallsBack(t *testing.T) {
	for _, name := range []string{"error", "none"} {
		var voc *fakeAMBE
		if name == "error" {
			voc = &fakeAMBE{err: errors.New("down")}
		}
		p, _, logs := codecParrot(t, echotest.CodecULaw, voc)
		for call := 0; call < 2; call++ {
			recordLoud(t, p, 6)
			waitReady(t, p)
			evs, _ := playAll(p, p.endAt, 15)
			got := voiceData(evs)
			if len(got) != 6 {
				t.Fatalf("%s: %d frames", name, len(got))
			}
			for i, d := range got {
				if !bytes.Equal(d, ambeFrame(100+10*i).Data) {
					t.Errorf("%s: frame %d is not the original: %x", name, i, d)
				}
			}
		}
		if n := strings.Count(logs.String(), "the AMBE vocoder failed"); n != 1 {
			t.Errorf("%s: %d warnings, want 1:\n%s", name, n, logs.String())
		}
	}
}

// The Parrot reports the codec it was built with.
func TestParrotCodec(t *testing.T) {
	if c := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Tick: -1}).Codec(); c != echotest.CodecPlain {
		t.Errorf("default codec %q", c)
	}
	if c := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Tick: -1, Codec: echotest.CodecGSM}).Codec(); c != echotest.CodecGSM {
		t.Errorf("codec %q", c)
	}
}

// The radio is the talker while it records; the playback is Parrot's; the
// status follows.
func TestParrotTalkerAndStatus(t *testing.T) {
	p, m, _ := codecParrot(t, echotest.CodecPlain, nil)
	if err := p.SendHeader(network.CallHeader{Call: 1, Src: "N0CALL", SrcID: 1234567, TG: 91, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	st := m.Status()
	if st.Detail != "recording…" {
		t.Errorf("status %q", st.Detail)
	}
	tk := st.Talker
	if tk == nil || tk.Via != "rf" || tk.Callsign != "N0CALL" || tk.ID != 1234567 || tk.Target != "91" || tk.Slot != 2 {
		t.Fatalf("recording talker %+v", tk)
	}
	for i := 0; i < 50; i++ {
		_ = p.SendFrame(ambeFrame(i))
	}
	_ = p.EndFrames()
	st = m.Status()
	if st.Talker != nil || st.Detail != "recorded 1.0 s" {
		t.Errorf("after the call: talker %+v status %q", st.Talker, st.Detail)
	}
	p.Step(p.endAt) // starts the playback
	st = m.Status()
	if st.Detail != "playing back" || st.Talker == nil || st.Talker.Callsign != "PARROT" || st.Talker.Via != "" || st.Talker.Target != "91" {
		t.Errorf("playback: talker %+v status %q", st.Talker, st.Detail)
	}
	playAll(p, p.endAt, 60)
	st = m.Status()
	if st.Talker != nil || st.Detail != "talk to hear yourself" {
		t.Errorf("after playback: talker %+v status %q", st.Talker, st.Detail)
	}
}

// A transcoding Parrot names the codec in the status, as the analog one does.
func TestParrotStatusNamesCodec(t *testing.T) {
	p, m, _ := codecParrot(t, echotest.CodecULaw, &fakeAMBE{})
	recordLoud(t, p, 25)
	if d := m.Status().Detail; d != "recorded 0.5 s (ulaw)" {
		t.Errorf("status %q", d)
	}
	waitReady(t, p)
	playAll(p, p.endAt, 40)
	if d := m.Status().Detail; d != "talk to hear yourself (ulaw)" {
		t.Errorf("status %q", d)
	}
}

// The node's own audio (the browser's push-to-talk) is recorded, encoded and
// played back as a DMR call to the echo talkgroup on its slot; a radio call
// takes over from it, and without a vocoder nothing plays.
func TestParrotSendAudio(t *testing.T) {
	p := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Delay: time.Second, AMBE: &fakeAMBE{},
		StationID: parrotStation, Callsign: "PARROT", Tick: -1})
	p.SetFrames(true)
	defer p.SetFrames(false)
	t0 := time.Now()
	p.c.Now = func() time.Time { return t0 }
	var f audio.Frame
	for i := 0; i < 40; i++ {
		f[0] = int16(i + 1)
		p.SendAudio(1, f)
	}
	p.EndAudio()
	p.wg.Wait() // the encoding
	evs, _ := playAll(p, t0, 200)
	if len(evs) != 42 || evs[0].Kind != mode.FrameHeader || evs[41].Kind != mode.FrameEnd {
		t.Fatalf("%d events", len(evs))
	}
	if h := evs[0].Header; h.TG != EchoTG || h.Slot != 1 || h.SrcID != parrotStation || h.Src != "PARROT" {
		t.Fatalf("header %+v", h)
	}
	if d := evs[1].Frame.Data; d[0] != 1 {
		t.Fatalf("first frame %v", d)
	}

	// A radio call while the browser's audio is recorded replaces it.
	p.SendAudio(2, f)
	recordCall(t, p, network.CallHeader{SrcID: 3100001, TG: 91, Slot: 2}, 5)
	p.SendAudio(2, f) // the radio's call is waiting: the audio starts afresh
	p.EndAudio()
	p.wg.Wait()
	if evs, _ := playAll(p, t0.Add(time.Minute), 200); len(evs) != 3 || evs[0].Header.TG != EchoTG {
		t.Fatalf("after the radio call: %d events", len(evs))
	}

	// No vocoder: nothing to play back.
	q := NewParrot(ParrotConfig{Mode: modetest.New(mode.EchoTest), Tick: -1})
	q.SetFrames(true)
	defer q.SetFrames(false)
	q.SendAudio(2, f)
	q.EndAudio()
	q.wg.Wait()
	if evs, _ := playAll(q, time.Now().Add(time.Minute), 100); len(evs) != 0 {
		t.Fatalf("without a vocoder: %d events", len(evs))
	}
}

// hatParrot is a Parrot for a radio that carries air, with a playback the
// network would send from the node's callsign.
func hatParrot(t *testing.T, air network.Codec, codec string, voc *fakeAMBE) (*Parrot, *modetest.Fake) {
	t.Helper()
	m := modetest.New(mode.EchoTest)
	c := ParrotConfig{Mode: m, MaxFrames: 3000, Callsign: "PARROT", Src: "N0CALL", Air: air, Codec: codec,
		WebTG: ParrotTG, FollowTG: true, Tick: -1}
	if voc != nil {
		c.AMBE = voc
	}
	p := NewParrot(c)
	p.SetFrames(true)
	t.Cleanup(func() { p.SetFrames(false) })
	return p, m
}

func recordFrames(t *testing.T, p *Parrot, h network.CallHeader, frames [][]byte) {
	t.Helper()
	if err := p.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	for _, d := range frames {
		if err := p.SendFrame(network.VoiceFrame{Codec: p.c.Air, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.EndFrames(); err != nil {
		t.Fatal(err)
	}
}

// Plain gives every hat its own frames back, and the playback comes from the
// node's callsign with the radio's ID and talkgroup when it has no other ID.
func TestParrotPassthroughPerHat(t *testing.T) {
	for _, c := range []struct {
		name  string
		air   network.Codec
		codec string // the setting; D-Star always plays back as received
		frame func(int) []byte
	}{
		{"YSF", network.CodecAMBE, echotest.CodecPlain, func(i int) []byte { return ambeFrame(i).Data }},
		{"P25", network.CodecIMBE, echotest.CodecPlain, imbe},
		{"D-Star", network.CodecDStar, echotest.CodecGSM, dstarVoice},
	} {
		t.Run(c.name, func(t *testing.T) {
			voc := &fakeAMBE{}
			p, _ := hatParrot(t, c.air, c.codec, voc)
			if got, ok := p.FrameCodec(); !ok || got != c.air {
				t.Fatalf("codec %v %v", got, ok)
			}
			var in [][]byte
			for i := range 6 {
				in = append(in, c.frame(i))
			}
			recordFrames(t, p, network.CallHeader{Call: 3, Src: "N1CALL", Suffix: "HT", SrcID: 77, TG: 2002, Slot: 2}, in)
			waitReady(t, p)
			evs, _ := playAll(p, p.endAt, 20)
			if len(evs) == 0 || evs[0].Kind != mode.FrameHeader || evs[len(evs)-1].Kind != mode.FrameEnd {
				t.Fatalf("events %+v", evs)
			}
			if h := evs[0].Header; h.Src != "N0CALL" || h.Suffix != "" || h.SrcID != 77 || h.TG != 2002 || h.Slot != 2 {
				t.Errorf("header %+v", h)
			}
			for _, ev := range evs {
				if ev.Kind == mode.FrameVoice && ev.Frame.Codec != c.air {
					t.Errorf("voice frame codec %v", ev.Frame.Codec)
				}
			}
			if out := voiceData(evs); !reflect.DeepEqual(out, in) {
				t.Errorf("played % X\nwant % X", out, in)
			}
			if voc.enc != 0 || voc.dec != 0 {
				t.Errorf("the vocoder was used: %d, %d", voc.enc, voc.dec)
			}
		})
	}
}

// On P25 the tests run on the built-in IMBE coder: only ambe takes the AMBE
// vocoder, and without one it plays back as recorded.
func TestParrotP25Codecs(t *testing.T) {
	tone := make([]audio.Frame, 12)
	for i := range tone {
		for j := range tone[i] {
			tone[i][j] = int16(6000 * math.Sin(2*math.Pi*440*float64(i*len(tone[i])+j)/audio.SampleRate))
		}
	}
	enc := imbecodec.NewEncoder()
	var in [][]byte
	for i := range tone {
		a := [vocoder.PCMSamples]int16(tone[i])
		b := enc.Encode(&a)
		in = append(in, b[:])
	}
	for _, c := range []struct {
		codec   string
		voc     bool
		changed bool
	}{
		{echotest.CodecIMBE, false, true},
		{echotest.CodecULaw, false, true},
		{echotest.CodecAMBE, true, true},
		{echotest.CodecAMBE, false, false},
	} {
		var voc *fakeAMBE
		if c.voc {
			voc = &fakeAMBE{}
		}
		p, _ := hatParrot(t, network.CodecIMBE, c.codec, voc)
		recordFrames(t, p, network.CallHeader{Call: 1, SrcID: 77, TG: 2002, Slot: 2}, in)
		waitReady(t, p)
		evs, _ := playAll(p, p.endAt, 30)
		out := voiceData(evs)
		if len(out) != len(in) || len(out[0]) != len(in[0]) {
			t.Fatalf("%s: %d frames", c.codec, len(out))
		}
		if changed := !reflect.DeepEqual(out, in); changed != c.changed {
			t.Errorf("%s (vocoder %v): changed %v", c.codec, c.voc, changed)
		}
		if c.voc && (voc.enc == 0 || voc.dec == 0) {
			t.Errorf("%s: the vocoder was not used", c.codec)
		}
	}
}

// The browser's audio on a hat that is not DMR plays back to the talkgroup
// the radio last used, and to ParrotTG before that. P25 needs no vocoder for
// it; a D-Star Parrot cannot code it.
func TestParrotWebAudioPerHat(t *testing.T) {
	play := func(p *Parrot) []mode.FrameEvent {
		p.SendAudio(2, audio.Frame{1, 2, 3})
		p.SendAudio(2, audio.Frame{4, 5, 6})
		p.EndAudio()
		if p.ph == parrotIdle {
			return nil
		}
		waitReady(t, p)
		evs, _ := playAll(p, p.endAt, 10)
		return evs
	}
	p, _ := hatParrot(t, network.CodecIMBE, echotest.CodecPlain, nil)
	evs := play(p)
	if len(evs) != 4 || evs[0].Header.TG != ParrotTG || evs[0].Header.Src != "N0CALL" || len(evs[1].Frame.Data) != len(imbe(0)) {
		t.Fatalf("P25: %+v", evs)
	}
	recordFrames(t, p, network.CallHeader{Call: 1, SrcID: 77, TG: 2002, Slot: 2}, [][]byte{imbe(1)})
	playAll(p, p.endAt, 10)
	recordFrames(t, p, network.CallHeader{Call: 2, SrcID: 77, TG: 99, Private: true, Slot: 2}, [][]byte{imbe(1)})
	playAll(p, p.endAt, 10)
	if evs := play(p); len(evs) != 4 || evs[0].Header.TG != 2002 {
		t.Errorf("after a call to 2002: %+v", evs)
	}
	d, _ := hatParrot(t, network.CodecDStar, echotest.CodecPlain, &fakeAMBE{})
	if evs := play(d); len(evs) != 0 {
		t.Errorf("D-Star: %+v", evs)
	}
}
