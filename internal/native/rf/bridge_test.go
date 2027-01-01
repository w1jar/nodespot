package rf

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// fakeAMBE is a vocoder whose frames carry one number: Decode fills the audio
// with f[0], Encode returns a frame of the first sample.
type fakeAMBE struct {
	mu  sync.Mutex
	err error
	enc int
	dec int
}

func (f *fakeAMBE) Encode(_ context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enc++
	if f.err != nil {
		return [vocoder.AMBEBytes]byte{}, f.err
	}
	return [vocoder.AMBEBytes]byte{byte(pcm[0])}, nil
}

func (f *fakeAMBE) Decode(_ context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dec++
	var pcm [vocoder.PCMSamples]int16
	if f.err != nil {
		return pcm, f.err
	}
	for i := range pcm {
		pcm[i] = int16(b[0])
	}
	return pcm, nil
}

type bridgeRig struct {
	b       *Bridge
	m       *modetest.Fake
	voc     *fakeAMBE
	unlinks int
}

func newBridgeRig(t *testing.T, name string) *bridgeRig {
	t.Helper()
	r := &bridgeRig{m: modetest.New(name), voc: &fakeAMBE{}}
	r.b = NewBridge(BridgeConfig{
		Mode: r.m, AMBE: r.voc, Slot: 2, Pace: time.Millisecond,
		Target:    func(n uint32) (mode.Target, error) { return mode.DialTarget(name, n) },
		Link:      func(tg mode.Target) error { return r.m.Connect(context.Background(), tg) },
		Unlink:    func() error { r.unlinks++; return r.m.Disconnect(context.Background()) },
		StationID: 1234567,
	})
	r.b.SetFrames(true)
	t.Cleanup(func() { r.b.SetFrames(false) })
	return r
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestBridgeIsAMBEFrameMode(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	c, ok := r.b.FrameCodec()
	if !ok || c != network.CodecAMBE {
		t.Fatalf("codec %v %v", c, ok)
	}
	var _ mode.FrameMode = r.b
}

// A group call to the target's number links the target, then its frames reach the mode
// as audio, paced, and the end of the call ends the transmission.
func TestBridgeDialAndAudioToMode(t *testing.T) {
	for _, name := range []string{mode.AllStar, mode.EchoLink} {
		r := newBridgeRig(t, name)
		h := network.CallHeader{Call: 1, SrcID: 1234567, TG: 1999, Slot: 2}
		if err := r.b.SendHeader(h); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := r.m.Connects(); len(got) != 1 || got[0].ID != "1999" {
			t.Fatalf("%s: connects %v", name, got)
		}
		for i := 0; i < 3; i++ {
			if err := r.b.SendFrame(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: []byte{5, 0, 0, 0, 0, 0, 0}}); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.b.EndFrames(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, name+" audio", func() bool { _, _, _, ends := r.m.Counts(); return len(r.m.Sent()) == 3 && ends == 1 })
		for _, f := range r.m.Sent() {
			if f[0] != 5 || f[159] != 5 {
				t.Fatalf("%s: audio %d..%d", name, f[0], f[159])
			}
		}
	}
}

// A second call to the same number does not link again; another number does.
func TestBridgeDialOnce(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	for i := 0; i < 2; i++ {
		if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.m.Connects(); len(got) != 1 {
		t.Fatalf("connects %v", got)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 2000}); err != nil {
		t.Fatal(err)
	}
	if got := r.m.Connects(); len(got) != 2 || got[1].ID != "2000" {
		t.Fatalf("connects %v", got)
	}
}

// A target linked elsewhere (the web app) since the last dial does not keep
// the radio's next dial of the same number from linking it again.
func TestBridgeRedialAfterWebLink(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	dial := func() {
		t.Helper()
		if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
			t.Fatal(err)
		}
	}
	dial()
	if err := r.m.Connect(context.Background(), mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	dial()
	if got := r.m.Connects(); len(got) != 3 || got[2].ID != "1999" {
		t.Fatalf("connects %v", got)
	}
	if r.b.Linked() != "1999" {
		t.Errorf("linked %q", r.b.Linked())
	}
}

// With nothing linked a group call links its number, whatever it is; there is
// no talk-through talkgroup. A number that is already linked just talks. The
// unlink talkgroup dialed as a group call links that number.
func TestBridgeGroupCallLinksItsNumber(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	if got := r.m.Connects(); len(got) != 1 || got[0].ID != "91" {
		t.Fatalf("connects %v", got)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG}); err != nil {
		t.Fatal(err)
	}
	if got := r.m.Connects(); len(got) != 2 || got[1].ID != "4000" || r.unlinks != 0 {
		t.Fatalf("connects %v unlinks %d", got, r.unlinks)
	}
}

func TestBridgeUnlinkEchoPrivate(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
		t.Fatal(err)
	}
	// Only a private call unlinks.
	if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if r.unlinks != 1 || r.b.Linked() != "" {
		t.Fatalf("unlinks %d linked %q", r.unlinks, r.b.Linked())
	}
	// Unlinking again is harmless.
	if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG, Private: true}); !errors.Is(err, mode.ErrCallConsumed) || r.unlinks != 1 {
		t.Fatalf("second unlink: %v %d", err, r.unlinks)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: EchoTG}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("echo: %v", err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 1999, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("private: %v", err)
	}
	if got := r.m.Connects(); len(got) != 1 {
		t.Fatalf("connects %v", got)
	}
}

func TestBridgeBadDial(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	// 12 is not an ASL node number (4 or more digits).
	if err := r.b.SendHeader(network.CallHeader{TG: 12}); err == nil || errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("err %v", err)
	}
	if len(r.m.Connects()) != 0 {
		t.Fatal("linked")
	}
}

// The mode's audio becomes a DMR call: a header with the talker, AMBE voice
// frames from the vocoder, and an end when the mode goes quiet.
func TestBridgeAudioToRadio(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	var fr audio.Frame
	for i := range fr {
		fr[i] = 9
	}
	if err := r.m.Connect(context.Background(), mode.Target{ID: "1999"}); err != nil { // linked from the web app
		t.Fatal(err)
	}
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	r.m.Deliver(fr)
	r.m.Deliver(fr)
	var got []mode.FrameEvent
	waitFor(t, "voice", func() bool {
		for len(got) < 3 {
			select {
			case ev := <-r.b.RecvFrames():
				got = append(got, ev)
			default:
				return false
			}
		}
		return true
	})
	r.m.Unkey()
	waitFor(t, "end", func() bool {
		for {
			select {
			case ev := <-r.b.RecvFrames():
				got = append(got, ev)
			default:
				return len(got) > 0 && got[len(got)-1].Kind == mode.FrameEnd
			}
		}
	})
	if len(got) != 4 || got[0].Kind != mode.FrameHeader || got[1].Kind != mode.FrameVoice || got[2].Kind != mode.FrameVoice {
		t.Fatalf("events %+v", got)
	}
	h := got[0].Header
	if h.Src != "N0CALL" || h.SrcID != 7654321 || h.Slot != 2 || h.TG != 1999 {
		t.Errorf("header %+v", h)
	}
	if v := got[1].Frame; v.Codec != network.CodecAMBE || len(v.Data) != vocoder.AMBEBytes || v.Data[0] != 9 {
		t.Errorf("voice %+v", v)
	}
	if got[1].Call != got[0].Call || got[3].Call != got[0].Call {
		t.Errorf("call ids %d %d %d", got[0].Call, got[1].Call, got[3].Call)
	}
}

// The reply goes to the linked target's number, as the radio dialed it.
func TestBridgeReplyTalkgroup(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	if err := r.b.SendHeader(network.CallHeader{TG: 123456}); err != nil {
		t.Fatal(err)
	}
	r.m.Key("N0CALL", audio.Frame{})
	r.m.Unkey()
	select {
	case ev := <-r.b.RecvFrames():
		if ev.Kind != mode.FrameHeader || ev.Header.TG != 123456 || ev.Header.SrcID != 1234567 {
			t.Fatalf("header %+v", ev.Header)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no call")
	}
}

// A failing vocoder gives silence, not a stuck call.
func TestBridgeVocoderFailure(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	r.voc.err = errors.New("vocoder down")
	if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
		t.Fatal(err)
	}
	_ = r.b.SendFrame(network.VoiceFrame{Data: []byte{5, 0, 0, 0, 0, 0, 0}})
	_ = r.b.EndFrames()
	waitFor(t, "silence", func() bool { _, _, _, ends := r.m.Counts(); return len(r.m.Sent()) == 1 && ends == 1 })
	if f := r.m.Sent()[0]; f[0] != 0 {
		t.Errorf("sample %d", f[0])
	}
}

// A frame the pinned chip will not decode (it codes the other timeslot's
// call) is not sent: the mode is not keyed with dead air.
func TestBridgePinnedNotSent(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	r.voc.mu.Lock()
	r.voc.err = fmt.Errorf("decode: %w", vocoder.ErrPinned)
	r.voc.mu.Unlock()
	if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_ = r.b.SendFrame(network.VoiceFrame{Data: []byte{5, 0, 0, 0, 0, 0, 0}})
	}
	_ = r.b.EndFrames()
	waitFor(t, "end", func() bool { _, _, _, ends := r.m.Counts(); return ends >= 1 })
	r.voc.mu.Lock()
	dec := r.voc.dec
	r.voc.mu.Unlock()
	if dec != 3 {
		t.Errorf("decodes %d, want 3", dec)
	}
	if n := len(r.m.Sent()); n != 0 {
		t.Errorf("%d frames sent to the mode, want none", n)
	}
}

// A call from the mode with no ID of its own carries the node's and is marked
// exempt from the loop guard; one with a real ID is not.
func TestBridgeLoopExemptOnlyForStationFallback(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	if err := r.m.Connect(context.Background(), mode.Target{ID: "123456"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		t      mode.Talker
		exempt bool
		id     uint32
	}{{mode.Talker{Callsign: "N0CALL"}, true, 1234567}, {mode.Talker{Callsign: "N0CALL", ID: 7654321}, false, 7654321}} {
		r.m.KeyTalker(c.t)
		r.m.Deliver(audio.Frame{})
		select {
		case ev := <-r.b.RecvFrames():
			if ev.Kind != mode.FrameHeader || ev.Header.LoopExempt != c.exempt || ev.Header.SrcID != c.id {
				t.Fatalf("%+v: header %+v", c.t, ev.Header)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no call")
		}
		r.m.Unkey()
		waitFor(t, "end", func() bool {
			for {
				select {
				case ev := <-r.b.RecvFrames():
					if ev.Kind == mode.FrameEnd {
						return true
					}
				default:
					return false
				}
			}
		})
	}
}

// With ZeroFallback a caller with no ID carries source ID 0, still LoopExempt;
// a caller with an ID of their own is unchanged.
func TestBridgeZeroFallback(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	r.b.c.ZeroFallback = true
	if err := r.m.Connect(context.Background(), mode.Target{ID: "123456"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		t      mode.Talker
		exempt bool
		id     uint32
	}{{mode.Talker{Callsign: "N0CALL"}, true, 0}, {mode.Talker{Callsign: "N0CALL", ID: 7654321}, false, 7654321}} {
		r.m.KeyTalker(c.t)
		r.m.Deliver(audio.Frame{})
		select {
		case ev := <-r.b.RecvFrames():
			if ev.Kind != mode.FrameHeader || ev.Header.LoopExempt != c.exempt || ev.Header.SrcID != c.id {
				t.Fatalf("%+v: header %+v", c.t, ev.Header)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no call")
		}
		r.m.Unkey()
		waitFor(t, "end", func() bool {
			for {
				select {
				case ev := <-r.b.RecvFrames():
					if ev.Kind == mode.FrameEnd {
						return true
					}
				default:
					return false
				}
			}
		})
	}
}

// With the vocoder down from the start of a call from the mode, no DMR call
// is keyed. A failure in the middle of a call is filled with silence.
func TestBridgeNoCallWithoutVocoder(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	r.voc.err = errors.New("vocoder down")
	var fr audio.Frame
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	for range 2 * StartFailLimit {
		r.m.Deliver(fr)
		time.Sleep(2 * time.Millisecond)
	}
	waitFor(t, "the start attempts", func() bool { r.voc.mu.Lock(); defer r.voc.mu.Unlock(); return r.voc.enc >= StartFailLimit })
	r.m.Unkey()
	time.Sleep(50 * time.Millisecond)
	select {
	case ev := <-r.b.RecvFrames():
		t.Fatalf("an event with the vocoder down: %+v", ev)
	default:
	}
	// A vocoder that answers keys the call.
	waitFor(t, "quiet", func() bool { return r.m.Status().Talker == nil })
	time.Sleep(MaxGap + 50*time.Millisecond)
	r.voc.mu.Lock()
	r.voc.err = nil
	r.voc.mu.Unlock()
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	r.m.Deliver(fr)
	select {
	case ev := <-r.b.RecvFrames():
		if ev.Kind != mode.FrameHeader {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no call with a working vocoder")
	}
}

// The end of a call goes behind the queued frames, even when the queue is
// full: nothing follows it.
func TestBridgeEndFramesAfterQueue(t *testing.T) {
	m := modetest.New(mode.AllStar)
	b := NewBridge(BridgeConfig{Mode: m, AMBE: &fakeAMBE{}, Slot: 2, StationID: 1234567})
	for range cap(b.jobs) {
		_ = b.SendFrame(network.VoiceFrame{Data: []byte{1, 0, 0, 0, 0, 0, 0}})
	}
	if err := b.EndFrames(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ends := m.Counts(); ends != 0 {
		t.Fatalf("the end went ahead of the queued frames (%d)", ends)
	}
	var last bridgeJob
	n := 0
	for len(b.jobs) > 0 {
		last = <-b.jobs
		n++
	}
	if n != cap(b.jobs) || last.data != nil {
		t.Errorf("%d jobs, last %+v: want the end marker last", n, last)
	}
}

// The receive talkgroup follows what is linked, whoever linked it, and a
// target with no number of its own gets the fallback.
func TestBridgeReceiveTalkgroup(t *testing.T) {
	for _, c := range []struct {
		name, id string
		tg       uint32
	}{
		{mode.AllStar, "1999", 1999},
		{mode.EchoLink, "123456", 123456},
		{mode.P25, "10100", 10100},
		{mode.M17, "M17-XOR C", 96703},
		{mode.AllStar, "n/a", mode.FallbackTG},
	} {
		r := newBridgeRig(t, c.name)
		if err := r.m.Connect(context.Background(), mode.Target{ID: c.id}); err != nil {
			t.Fatal(err)
		}
		r.m.KeyTalker(mode.Talker{Callsign: "N0CALL"})
		r.m.Deliver(audio.Frame{})
		select {
		case ev := <-r.b.RecvFrames():
			if ev.Kind != mode.FrameHeader || ev.Header.TG != c.tg || ev.Header.Private {
				t.Errorf("%s %q: header %+v, want TG %d", c.name, c.id, ev.Header, c.tg)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s %q: no call", c.name, c.id)
		}
	}
}

// A target linked by name is heard on the number the mode learned for it, and a
// call to that number, or to TG 99 while a target with no number is heard on
// it, talks on the link and does not replace it.
func TestBridgeAnswersOnTheReceiveTalkgroup(t *testing.T) {
	for _, c := range []struct {
		name  string
		link  mode.Target
		maxTG uint32
		tg    uint32
	}{
		{mode.EchoLink, mode.Target{ID: "*EXAMPLE*", Number: 9999}, 0, 9999},
		{mode.EchoLink, mode.Target{ID: "N0CALL-R", Number: 1234567}, 0, 1234567}, // more digits than a radio dials
		{mode.EchoLink, mode.Target{ID: "N0CALL-R"}, 0, mode.FallbackTG},
		{mode.EchoLink, mode.Target{ID: "N0CALL-R", Number: 123456}, 65535, mode.FallbackTG}, // too large for the radio, talk-through off
		{mode.AllStar, mode.Target{ID: "N0CALL", Incoming: true, App: true}, 0, mode.FallbackTG},
	} {
		r := newBridgeRig(t, c.name)
		r.b.c.Air.MaxTG = c.maxTG
		if err := r.m.Connect(context.Background(), c.link); err != nil {
			t.Fatal(err)
		}
		r.m.KeyTalker(mode.Talker{Callsign: "N0CALL"})
		r.m.Deliver(audio.Frame{})
		select {
		case ev := <-r.b.RecvFrames():
			if ev.Kind != mode.FrameHeader || ev.Header.TG != c.tg {
				t.Errorf("%s %+v: header %+v, want TG %d", c.name, c.link, ev.Header, c.tg)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s %+v: no call", c.name, c.link)
		}
		if err := r.b.SendHeader(network.CallHeader{TG: c.tg}); err != nil {
			t.Errorf("%s %+v: a call to TG %d: %v", c.name, c.link, c.tg, err)
		}
		if got := r.m.Connects(); len(got) != 1 || r.b.Linked() != c.link.ID {
			t.Errorf("%s %+v: a call to TG %d relinked: %v", c.name, c.link, c.tg, got)
		}
	}
}

// TG 99 is a number like any other when nothing is heard on it, and another
// number still replaces a target linked by name.
func TestBridgeStillDialsOtherNumbers(t *testing.T) {
	for _, c := range []struct {
		link *mode.Target
		tg   uint32
		id   string
	}{
		{nil, mode.FallbackTG, "99"},
		{&mode.Target{ID: "*EXAMPLE*", Number: 9999}, mode.FallbackTG, "99"},
		{&mode.Target{ID: "*EXAMPLE*", Number: 9999}, 9998, "9998"},
		{&mode.Target{ID: "N0CALL-R"}, 9998, "9998"},
	} {
		r := newBridgeRig(t, mode.EchoLink)
		if c.link != nil {
			if err := r.m.Connect(context.Background(), *c.link); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.b.SendHeader(network.CallHeader{TG: c.tg}); err != nil || r.b.Linked() != c.id {
			t.Errorf("%+v, TG %d: %v, linked %q, want %q", c.link, c.tg, err, r.b.Linked(), c.id)
		}
	}
}

// rms is the RMS level of f in dBFS.
func rms(f audio.Frame) float64 {
	var sum float64
	for _, s := range f {
		v := float64(s) / 32768
		sum += v * v
	}
	return 20 * math.Log10(math.Sqrt(sum/float64(len(f)))+1e-12)
}

// loudFrame is a 440 Hz tone of the given amplitude.
func loudFrame(amp float64) audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = int16(amp * math.Sin(2*math.Pi*440*float64(i)/audio.SampleRate))
	}
	return f
}

// recordAMBE keeps the audio the bridge encodes.
type recordAMBE struct {
	fakeAMBE
	mu2 sync.Mutex
	pcm []audio.Frame
}

func (r *recordAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	r.mu2.Lock()
	r.pcm = append(r.pcm, audio.Frame(*pcm))
	r.mu2.Unlock()
	return r.fakeAMBE.Encode(ctx, pcm)
}

func (r *recordAMBE) frames() []audio.Frame {
	r.mu2.Lock()
	defer r.mu2.Unlock()
	return append([]audio.Frame(nil), r.pcm...)
}

func levelRig(t *testing.T, c BridgeConfig) (*Bridge, *modetest.Fake, *recordAMBE) {
	t.Helper()
	m, voc := modetest.New(mode.AllStar), &recordAMBE{}
	c.Mode, c.AMBE, c.Slot, c.Pace = m, voc, 2, time.Millisecond
	b := NewBridge(c)
	b.SetFrames(true)
	t.Cleanup(func() { b.SetFrames(false) })
	return b, m, voc
}

// A loud frame from the mode is brought down toward the AGC target before
// it is encoded.
func TestBridgeAGCToRadio(t *testing.T) {
	for _, target := range []float64{0, -30} { // 0 is the default, -22
		_, m, voc := levelRig(t, BridgeConfig{Levels: Levels{ToRadioAGC: true, ToRadioParams: audio.AGCParams{TargetDb: target}}})
		want := target
		if want == 0 {
			want = -22
		}
		in := loudFrame(14000) // about -9 dBFS RMS
		for i := 0; i < 40; i++ {
			m.Deliver(in)
		}
		waitFor(t, "frames", func() bool { return len(voc.frames()) == 40 })
		fr := voc.frames()
		last := rms(fr[len(fr)-1])
		if math.Abs(last-want) > 3 || last >= rms(in)-10 {
			t.Errorf("target %v: level %.1f dBFS (in %.1f), want about %v", target, last, rms(in), want)
		}
	}
}

// The static gain applies before the AGC; the radio's audio takes its own.
func TestBridgeGains(t *testing.T) {
	base := func(gain float64) float64 {
		_, m, voc := levelRig(t, BridgeConfig{Levels: Levels{ToRadioGainDb: gain}})
		for i := 0; i < 40; i++ {
			m.Deliver(loudFrame(30000))
		}
		waitFor(t, "frames", func() bool { return len(voc.frames()) == 40 })
		fr := voc.frames()
		return rms(fr[len(fr)-1])
	}
	if d := base(-10) - base(0); math.Abs(d+10) > 0.5 {
		t.Errorf("to-radio gain -10 dB changed the level by %.2f dB", d)
	}

	for _, gain := range []float64{0, -6} {
		r := &bridgeRig{m: modetest.New(mode.AllStar), voc: &fakeAMBE{}}
		b := NewBridge(BridgeConfig{Mode: r.m, AMBE: r.voc, Slot: 2, Pace: time.Millisecond, TalkTG: 91,
			Target: func(n uint32) (mode.Target, error) { return mode.DialTarget(mode.AllStar, n) },
			Link:   func(tg mode.Target) error { return r.m.Connect(context.Background(), tg) },
			Unlink: func() error { return r.m.Disconnect(context.Background()) },
			Levels: Levels{FromRadioGainDb: gain}})
		b.SetFrames(true)
		if err := b.SendHeader(network.CallHeader{TG: 91}); err == nil {
			t.Fatal("expected an error: 91 is no ASL node")
		}
		if err := b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
			t.Fatal(err)
		}
		_ = b.SendFrame(network.VoiceFrame{Data: []byte{100, 0, 0, 0, 0, 0, 0}})
		_ = b.EndFrames()
		waitFor(t, "audio", func() bool { return len(r.m.Sent()) == 1 })
		b.SetFrames(false)
		want := 100.0 * math.Pow(10, gain/20)
		if got := float64(r.m.Sent()[0][10]); math.Abs(got-want) > 2 {
			t.Errorf("from-radio gain %v: sample %v, want about %v", gain, got, want)
		}
	}
}

// A large static gain clips safely instead of wrapping.
func TestBridgeGainClips(t *testing.T) {
	_, m, voc := levelRig(t, BridgeConfig{Levels: Levels{ToRadioGainDb: 20}})
	for i := 0; i < 20; i++ {
		m.Deliver(loudFrame(32000))
	}
	waitFor(t, "frames", func() bool { return len(voc.frames()) == 20 })
	for _, f := range voc.frames() {
		for i := 1; i < len(f); i++ {
			if f[i] < -32768 || f[i] > 32767 {
				t.Fatal("sample out of range")
			}
		}
		if f[2] == 0 && f[0] == 0 && f[1] == 0 && f[3] == 0 {
			t.Fatal("silent")
		}
	}
}

func TestBridgeSetLevels(t *testing.T) {
	b, _, _ := levelRig(t, BridgeConfig{})
	if lv := b.levels(); lv.ToRadioAGC || lv.ToRadioParams.TargetDb != -22 || lv.ToRadioParams.MaxGainDb != 18 || lv.FromRadioGainDb != 0 {
		t.Fatalf("defaults %+v", lv)
	}
	b.SetLevels(Levels{FromRadioAGC: true, FromRadioParams: audio.AGCParams{TargetDb: -30, MaxGainDb: 6}, FromRadioGainDb: -3})
	if lv := b.levels(); !lv.FromRadioAGC || lv.FromRadioParams.TargetDb != -30 || lv.FromRadioParams.MaxGainDb != 6 || lv.FromRadioGainDb != -3 {
		t.Fatalf("set %+v", lv)
	}
}

// The radio's audio goes through the radio-to-network AGC: a loud decoded
// frame is brought down toward the target.
func TestBridgeAGCFromRadio(t *testing.T) {
	r := &bridgeRig{m: modetest.New(mode.AllStar), voc: &fakeAMBE{}}
	b := NewBridge(BridgeConfig{Mode: r.m, AMBE: &loudDecode{}, Slot: 2, Pace: time.Millisecond,
		Target: func(n uint32) (mode.Target, error) { return mode.DialTarget(mode.AllStar, n) },
		Link:   func(tg mode.Target) error { return r.m.Connect(context.Background(), tg) },
		Levels: Levels{FromRadioAGC: true, FromRadioParams: audio.AGCParams{TargetDb: -30}}})
	b.SetFrames(true)
	defer b.SetFrames(false)
	if err := b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		_ = b.SendFrame(network.VoiceFrame{Data: make([]byte, 7)})
	}
	_ = b.EndFrames()
	waitFor(t, "audio", func() bool { return len(r.m.Sent()) == 40 })
	sent := r.m.Sent()
	if got := rms(sent[len(sent)-1]); math.Abs(got+30) > 3 {
		t.Errorf("level %.1f dBFS, want about -30", got)
	}
}

// loudDecode decodes every frame to a loud tone.
type loudDecode struct{ fakeAMBE }

func (*loudDecode) Decode(context.Context, [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	return [vocoder.PCMSamples]int16(loudFrame(14000)), nil
}

// An RF call passed to the mode is reported as a talker of the mode (Via "rf",
// the radio's ID, the talkgroup and slot) at its start, and ended with the call.
func TestBridgeReportsRFTalker(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	var mu sync.Mutex
	var got []mode.Event
	r.b.c.OnTalk = func(ev mode.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() }
	h := network.CallHeader{Call: 1, Src: "N0CALL", SrcID: 1234567, TG: 2000, Slot: 2}
	if err := r.b.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(got) != 1 || got[0].Kind != mode.EventTalkStart || got[0].Mode != mode.AllStar {
		t.Fatalf("start: %+v", got)
	}
	tk := got[0].Talker
	if tk == nil || tk.Callsign != "N0CALL" || tk.ID != 1234567 || tk.Target != "2000" || tk.Via != "rf" || tk.Slot != 2 || tk.Since.IsZero() {
		t.Fatalf("talker %+v", tk)
	}
	mu.Unlock()
	r.b.EndFrames()
	r.b.EndFrames() // a second end reports nothing more
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[1].Kind != mode.EventTalkEnd || got[1].Mode != mode.AllStar || got[1].Talker == nil || got[1].Talker.Slot != 2 {
		t.Fatalf("end: %+v", got)
	}
}

// A DMR radio sends only its ID: the talker's callsign is looked up with
// CallOf, and stays empty (the ID kept) when unknown or no lookup is set.
func TestBridgeTalkerCallsignFromID(t *testing.T) {
	for _, tc := range []struct {
		name   string
		callOf func(uint32) string
		want   string
	}{
		{"mapped", func(id uint32) string {
			if id == 1234567 {
				return "N0CALL"
			}
			return ""
		}, "N0CALL"},
		{"unknown", func(uint32) string { return "" }, ""},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBridgeRig(t, mode.AllStar)
			var got []mode.Event
			r.b.c.OnTalk = func(ev mode.Event) { got = append(got, ev) }
			r.b.c.CallOf = tc.callOf
			if err := r.b.SendHeader(network.CallHeader{Call: 1, SrcID: 1234567, TG: 2000, Slot: 2}); err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Talker == nil || got[0].Talker.Callsign != tc.want || got[0].Talker.ID != 1234567 {
				t.Fatalf("talker %+v", got)
			}
		})
	}
}

// A call refused or consumed (the private unlink, a number that is no target)
// reports no talker, and unlinking the Bridge mid-call ends the one shown.
func TestBridgeNoTalkerWhenNotPassedOn(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	var mu sync.Mutex
	var got []mode.Event
	r.b.c.OnTalk = func(ev mode.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() }
	_ = r.b.SendHeader(network.CallHeader{Call: 1, SrcID: 1234567, TG: 91, Slot: 2}) // not an ASL node
	_ = r.b.SendHeader(network.CallHeader{Call: 2, SrcID: 1234567, TG: DefaultUnlinkTG, Slot: 2, Private: true})
	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("events %+v", got)
	}
	mu.Unlock()
	if err := r.b.SendHeader(network.CallHeader{Call: 3, SrcID: 1234567, TG: 2000, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	r.b.SetFrames(false)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[1].Kind != mode.EventTalkEnd {
		t.Fatalf("events %+v", got)
	}
}

// Linked from the radio, the first network call comes back on the dialed
// number as the talkgroup, in each audio mode.
func TestBridgeReceiveTalkgroupRadioLinked(t *testing.T) {
	for _, c := range []struct {
		name string
		dial uint32
		tg   uint32
	}{
		{mode.AllStar, 1999, 1999},
		{mode.EchoLink, 123456, 123456},
		{mode.P25, 10100, 10100},
		{mode.M17, 12302, 12302},
	} {
		r := newBridgeRig(t, c.name)
		if err := r.b.SendHeader(network.CallHeader{SrcID: 1234567, TG: c.dial, Slot: 2}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		_ = r.b.EndFrames()
		r.m.KeyTalker(mode.Talker{Callsign: "N0CALL"})
		r.m.Deliver(audio.Frame{})
		for {
			select {
			case ev := <-r.b.RecvFrames():
				if ev.Kind != mode.FrameHeader {
					continue
				}
				if ev.Header.TG != c.tg {
					t.Errorf("%s: TG %d, want %d", c.name, ev.Header.TG, c.tg)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s: no call", c.name)
			}
			break
		}
	}
}

// The hat makeup gain is clamped to 0..MaxHatOffsetDb.
func TestBridgeHatOffsetClamp(t *testing.T) {
	b, _, _ := levelRig(t, BridgeConfig{})
	for _, c := range []struct{ in, want float64 }{{15, 15}, {0, 0}, {-5, 0}, {40, MaxHatOffsetDb}, {math.NaN(), 0}} {
		b.SetLevels(Levels{HatOffsetDb: c.in})
		if got := b.levels().HatOffsetDb; got != c.want {
			t.Errorf("HatOffsetDb %v became %v, want %v", c.in, got, c.want)
		}
	}
}

// A group call to the talk-through talkgroup talks on whatever is linked now,
// whether the radio or the web app linked it, and never relinks. With nothing
// linked it is not passed on. Any other number still dials.
func TestBridgeTalkThrough(t *testing.T) {
	for _, name := range []string{mode.AllStar, mode.EchoLink} {
		r := newBridgeRig(t, name)
		r.b.c.TalkTG = 7
		// Nothing linked: consumed, nothing linked, nothing talks.
		if err := r.b.SendHeader(network.CallHeader{TG: 7}); !errors.Is(err, mode.ErrCallConsumed) || !errors.Is(err, mode.ErrNothingLinked) {
			t.Fatalf("%s: unlinked talk-through: %v", name, err)
		}
		if got := r.m.Connects(); len(got) != 0 {
			t.Fatalf("%s: talk-through linked %v", name, got)
		}
		// Linked from the web app.
		if err := r.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
			t.Fatal(err)
		}
		if err := r.b.SendHeader(network.CallHeader{TG: 7}); err != nil {
			t.Fatalf("%s: web-linked talk-through: %v", name, err)
		}
		if err := r.b.SendFrame(network.VoiceFrame{Codec: network.CodecAMBE, Data: []byte{5, 0, 0, 0, 0, 0, 0}}); err != nil {
			t.Fatal(err)
		}
		if err := r.b.EndFrames(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, name+" audio", func() bool { return len(r.m.Sent()) == 1 })
		if got := r.m.Connects(); len(got) != 1 || r.b.Linked() != "2001" {
			t.Fatalf("%s: connects %v linked %q", name, got, r.b.Linked())
		}
		// Linked from the radio by dialing, then talk-through keeps it.
		if err := r.b.SendHeader(network.CallHeader{TG: 1999}); err != nil {
			t.Fatal(err)
		}
		if err := r.b.SendHeader(network.CallHeader{TG: 7}); err != nil {
			t.Fatal(err)
		}
		if got := r.m.Connects(); len(got) != 2 || r.b.Linked() != "1999" {
			t.Fatalf("%s: connects %v linked %q", name, got, r.b.Linked())
		}
		// A private call to the unlink talkgroup still unlinks.
		if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG, Private: true}); !errors.Is(err, mode.ErrCallConsumed) || r.b.Linked() != "" {
			t.Fatalf("%s: unlink %v linked %q", name, err, r.b.Linked())
		}
	}
}

// A custom talk-through talkgroup is the one that talks; 7 then dials node 7
// (refused by ASL: under four digits), and with 0 the feature is off.
func TestBridgeTalkThroughCustomAndOff(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	r.b.c.TalkTG = 8
	if err := r.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 8}); err != nil || r.b.Linked() != "2001" {
		t.Fatalf("custom: %v linked %q", err, r.b.Linked())
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 7}); err != nil || r.b.Linked() != "7" {
		t.Fatalf("7 is a normal number: %v linked %q", err, r.b.Linked())
	}
	r.b.c.TalkTG = 0
	if err := r.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 8}); err != nil || r.b.Linked() != "8" {
		t.Fatalf("off: %v linked %q", err, r.b.Linked())
	}
}

// The mode's audio loses HatOffsetDb just before it is encoded (after the
// AGC), and a call keeps the offset it started with: a new one applies from
// the next call.
func TestBridgeHatOffsetToRadio(t *testing.T) {
	b, m, voc := levelRig(t, BridgeConfig{Levels: Levels{HatOffsetDb: 12}})
	in := loudFrame(3000)
	for range 5 {
		m.Deliver(in)
	}
	waitFor(t, "frames", func() bool { return len(voc.frames()) == 5 })
	b.SetLevels(Levels{HatOffsetDb: 6}) // mid-call: not applied yet
	for range 5 {
		m.Deliver(in)
	}
	waitFor(t, "frames", func() bool { return len(voc.frames()) == 10 })
	time.Sleep(3 * QuietGap) // the call ends
	for range 5 {
		m.Deliver(in)
	}
	waitFor(t, "frames", func() bool { return len(voc.frames()) == 15 })
	fr := voc.frames()
	for i, want := range []float64{-12, -12, -6} {
		got := rms(fr[i*5+4]) - rms(in)
		if math.Abs(got-want) > 0.5 {
			t.Errorf("frame %d: %.2f dB, want %v", i*5+4, got, want)
		}
	}
}

// The AGC cannot undo the offset: it is applied after it.
func TestBridgeHatOffsetAfterAGC(t *testing.T) {
	_, m, voc := levelRig(t, BridgeConfig{Levels: Levels{ToRadioAGC: true, ToRadioParams: audio.AGCParams{TargetDb: -25}, HatOffsetDb: 15}})
	for range 40 {
		m.Deliver(loudFrame(6000))
	}
	waitFor(t, "frames", func() bool { return len(voc.frames()) == 40 })
	fr := voc.frames()
	if got := rms(fr[len(fr)-1]); math.Abs(got-(-40)) > 3 {
		t.Errorf("level %.1f dBFS, want about -40 (the -25 target less 15)", got)
	}
}

// The radio's audio gets +HatOffsetDb before the static gain, and the offset
// of a call is the one it started with.
func TestBridgeHatOffsetFromRadio(t *testing.T) {
	r := &bridgeRig{m: modetest.New(mode.AllStar), voc: &fakeAMBE{}}
	b := NewBridge(BridgeConfig{Mode: r.m, AMBE: r.voc, Slot: 2, Pace: time.Millisecond, TalkTG: 91,
		Levels: Levels{HatOffsetDb: 12, FromRadioGainDb: -6}})
	b.SetFrames(true)
	defer b.SetFrames(false)
	if err := r.m.Connect(context.Background(), mode.Target{ID: "1999"}); err != nil {
		t.Fatal(err)
	}
	call := func(n int) {
		if err := b.SendHeader(network.CallHeader{TG: 91}); err != nil {
			t.Fatal(err)
		}
		_ = b.SendFrame(network.VoiceFrame{Data: []byte{50, 0, 0, 0, 0, 0, 0}})
		waitFor(t, "first audio", func() bool { return len(r.m.Sent()) == 1 })
		b.SetLevels(Levels{HatOffsetDb: 0, FromRadioGainDb: -6}) // mid-call: the call keeps 12
		_ = b.SendFrame(network.VoiceFrame{Data: []byte{50, 0, 0, 0, 0, 0, 0}})
		_ = b.EndFrames()
		waitFor(t, "audio", func() bool { return len(r.m.Sent()) == n })
	}
	call(2)
	want := 50.0 * math.Pow(10, 6.0/20) // +12 -6
	for i, s := range r.m.Sent() {
		if got := float64(s[10]); math.Abs(got-want) > 2 {
			t.Errorf("frame %d: sample %v, want about %v", i, got, want)
		}
	}
	// The next call uses the new offset (0): -6 dB only.
	b.SetLevels(Levels{HatOffsetDb: 0, FromRadioGainDb: -6})
	_ = b.SendHeader(network.CallHeader{TG: 91})
	_ = b.SendFrame(network.VoiceFrame{Data: []byte{50, 0, 0, 0, 0, 0, 0}})
	_ = b.EndFrames()
	waitFor(t, "audio", func() bool { return len(r.m.Sent()) == 3 })
	if got, want := float64(r.m.Sent()[2][10]), 50*math.Pow(10, -6.0/20); math.Abs(got-want) > 2 {
		t.Errorf("next call: sample %v, want about %v", got, want)
	}
}
