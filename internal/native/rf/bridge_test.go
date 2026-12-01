package rf

import (
	"context"
	"errors"
	"strconv"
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
	digits := mode.DialDigits(name)
	r.b = NewBridge(BridgeConfig{
		Mode: r.m, AMBE: r.voc, Slot: 2, DialDigits: digits, Pace: time.Millisecond,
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

func (r *bridgeRig) dialTG(t *testing.T, n uint64) uint32 {
	t.Helper()
	tg, ok := mode.DialTG(DefaultDialPrefix, r.b.c.DialDigits, n)
	if !ok {
		t.Fatalf("%d cannot be dialed", n)
	}
	return tg
}

func TestBridgeIsAMBEFrameMode(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	c, ok := r.b.FrameCodec()
	if !ok || c != network.CodecAMBE {
		t.Fatalf("codec %v %v", c, ok)
	}
	var _ mode.FrameMode = r.b
}

// A call to the dial prefix links the target, then its frames reach the mode
// as audio, paced, and the end of the call ends the transmission.
func TestBridgeDialAndAudioToMode(t *testing.T) {
	for _, name := range []string{mode.AllStar, mode.EchoLink} {
		r := newBridgeRig(t, name)
		h := network.CallHeader{Call: 1, SrcID: 1234567, TG: r.dialTG(t, 1999), Slot: 2}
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
		if err := r.b.SendHeader(network.CallHeader{TG: r.dialTG(t, 1999)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.m.Connects(); len(got) != 1 {
		t.Fatalf("connects %v", got)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: r.dialTG(t, 2000)}); err != nil {
		t.Fatal(err)
	}
	if got := r.m.Connects(); len(got) != 2 || got[1].ID != "2000" {
		t.Fatalf("connects %v", got)
	}
}

// With a target already linked, a call to any other talkgroup goes to it.
func TestBridgeAnyTalkgroupGoesToLinked(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("nothing linked: %v", err)
	}
	if err := r.m.Connect(context.Background(), mode.Target{ID: "123456"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatalf("linked: %v", err)
	}
}

func TestBridgeUnlinkEchoPrivate(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	if err := r.b.SendHeader(network.CallHeader{TG: r.dialTG(t, 1999)}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if r.unlinks != 1 || r.b.Linked() != "" {
		t.Fatalf("unlinks %d linked %q", r.unlinks, r.b.Linked())
	}
	// Unlinking again is harmless.
	if err := r.b.SendHeader(network.CallHeader{TG: DefaultUnlinkTG}); !errors.Is(err, mode.ErrCallConsumed) || r.unlinks != 1 {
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
	if err := r.b.SendHeader(network.CallHeader{TG: r.dialTG(t, 12)}); err == nil || errors.Is(err, mode.ErrCallConsumed) {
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
	if h.Src != "N0CALL" || h.SrcID != 7654321 || h.Slot != 2 || h.TG != DefaultListenTG {
		t.Errorf("header %+v", h)
	}
	if v := got[1].Frame; v.Codec != network.CodecAMBE || len(v.Data) != vocoder.AMBEBytes || v.Data[0] != 9 {
		t.Errorf("voice %+v", v)
	}
	if got[1].Call != got[0].Call || got[3].Call != got[0].Call {
		t.Errorf("call ids %d %d %d", got[0].Call, got[1].Call, got[3].Call)
	}
}

// The reply goes to the talkgroup the radio keyed.
func TestBridgeReplyTalkgroup(t *testing.T) {
	r := newBridgeRig(t, mode.EchoLink)
	if err := r.m.Connect(context.Background(), mode.Target{ID: "123456"}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.SendHeader(network.CallHeader{TG: 91}); err != nil {
		t.Fatal(err)
	}
	r.m.Key("N0CALL", audio.Frame{})
	r.m.Unkey()
	select {
	case ev := <-r.b.RecvFrames():
		if ev.Kind != mode.FrameHeader || ev.Header.TG != 91 || ev.Header.SrcID != 1234567 {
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
	if err := r.b.SendHeader(network.CallHeader{TG: r.dialTG(t, 1999)}); err != nil {
		t.Fatal(err)
	}
	_ = r.b.SendFrame(network.VoiceFrame{Data: []byte{5, 0, 0, 0, 0, 0, 0}})
	_ = r.b.EndFrames()
	waitFor(t, "silence", func() bool { _, _, _, ends := r.m.Counts(); return len(r.m.Sent()) == 1 && ends == 1 })
	if f := r.m.Sent()[0]; f[0] != 0 {
		t.Errorf("sample %d", f[0])
	}
}

// The shared dial helpers agree with the reflector's own for five digits.
func TestDialAgreesWithReflector(t *testing.T) {
	for _, ref := range []string{"1", "10", "12345", "99999"} {
		want, wok := Dial(DefaultDialPrefix, ref)
		var n uint64
		for _, c := range ref {
			n = n*10 + uint64(c-'0')
		}
		got, ok := mode.DialTG(DefaultDialPrefix, 5, n)
		if got != want || ok != wok {
			t.Errorf("%s: %d,%v vs %d,%v", ref, got, ok, want, wok)
		}
		if d := mode.DialedNumber(DefaultDialPrefix, 5, got); Dialed(DefaultDialPrefix, got) != itoa(d) {
			t.Errorf("%s: dialed %d", ref, d)
		}
	}
	if DefaultDialPrefix != mode.DefaultDialPrefix || DefaultUnlinkTG != mode.DefaultUnlinkTG || EchoTG != mode.EchoTG {
		t.Error("constants differ")
	}
}

func itoa(n uint32) string { return strconv.Itoa(int(n)) }
