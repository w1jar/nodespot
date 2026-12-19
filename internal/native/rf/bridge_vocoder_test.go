package rf

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// md380Rig is a bridge rig on the real software vocoder client, talking to an
// in-process stand-in for md380-emu (no hardware, nothing on the air).
func md380Rig(t *testing.T) (*bridgeRig, *fake.Server) {
	t.Helper()
	srv, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	voc := vocoder.NewMD380(srv.Addr(), 20*time.Millisecond)
	t.Cleanup(func() { voc.Close() })
	name := mode.AllStar
	r := &bridgeRig{m: modetest.New(name)}
	r.b = NewBridge(BridgeConfig{
		Mode: r.m, AMBE: voc, Slot: 2, Pace: time.Millisecond,
		Target:    func(n uint32) (mode.Target, error) { return mode.DialTarget(name, n) },
		Link:      func(tg mode.Target) error { return r.m.Connect(context.Background(), tg) },
		Unlink:    func() error { return r.m.Disconnect(context.Background()) },
		StationID: 1234567,
	})
	r.b.SetFrames(true)
	t.Cleanup(func() { r.b.SetFrames(false) })
	return r, srv
}

// speech is a frame of audio the fake vocoder codes to a frame of its own
// (0xA5 first).
func speech() audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = 1000
	}
	return f
}

// A vocoder that times out every frame (silence and no error from Encode)
// keys no DMR call: no header and no silent frames reach the radio.
func TestBridgeNoCallOnVocoderTimeouts(t *testing.T) {
	r, srv := md380Rig(t)
	srv.SetDrop(func(uint64) bool { return true })
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	for range 3 * StartFailLimit {
		r.m.Deliver(speech())
		time.Sleep(5 * time.Millisecond)
	}
	waitFor(t, "the start attempts", func() bool { return srv.Requests() >= StartFailLimit })
	time.Sleep(100 * time.Millisecond)
	select {
	case ev := <-r.b.RecvFrames():
		t.Fatalf("an event with a vocoder that never answered: %+v", ev)
	default:
	}
	r.m.Unkey()
}

// A vocoder that answers keys the call with coded frames; a frame it misses
// in the call goes as silence and the call goes on (transient recovery).
func TestBridgeCallSurvivesMissedFrame(t *testing.T) {
	r, srv := md380Rig(t)
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	r.m.Deliver(speech())
	ev := next(t, r)
	if ev.Kind != mode.FrameHeader {
		t.Fatalf("first event %+v", ev)
	}
	if ev = next(t, r); ev.Kind != mode.FrameVoice || ev.Frame.Data[0] != 0xA5 {
		t.Fatalf("first frame %+v", ev)
	}
	call := ev.Call
	srv.SetDrop(func(uint64) bool { return true })
	r.m.Deliver(speech())
	if ev = next(t, r); ev.Kind != mode.FrameVoice || ev.Call != call || [vocoder.AMBEBytes]byte(ev.Frame.Data) != vocoder.SilenceAMBE {
		t.Fatalf("missed frame %+v", ev)
	}
	srv.SetDrop(nil)
	r.m.Deliver(speech())
	if ev = next(t, r); ev.Kind != mode.FrameVoice || ev.Call != call || ev.Frame.Data[0] != 0xA5 {
		t.Fatalf("frame after %+v", ev)
	}
	r.m.Unkey()
}

// A vocoder that answers a few frames late keys the call once it codes one,
// the frames it missed first as silence.
func TestBridgeCallAfterLateStart(t *testing.T) {
	r, srv := md380Rig(t)
	srv.SetDrop(func(n uint64) bool { return n <= 2 })
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	for range 3 {
		r.m.Deliver(speech())
	}
	if ev := next(t, r); ev.Kind != mode.FrameHeader {
		t.Fatalf("first event %+v", ev)
	}
	for i, want := range []byte{0, 0, 0xA5} {
		ev := next(t, r)
		if ev.Kind != mode.FrameVoice {
			t.Fatalf("frame %d: %+v", i, ev)
		}
		if got := [vocoder.AMBEBytes]byte(ev.Frame.Data); want == 0 && got != vocoder.SilenceAMBE || want != 0 && got[0] != want {
			t.Fatalf("frame %d: % x", i, got)
		}
	}
	r.m.Unkey()
}

// A vocoder that codes silence (a frame it answered) keys the call: silence
// from the mode is not a failure.
func TestBridgeCodedSilenceKeys(t *testing.T) {
	r, _ := md380Rig(t)
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	r.m.Deliver(audio.Frame{})
	if ev := next(t, r); ev.Kind != mode.FrameHeader {
		t.Fatalf("first event %+v", ev)
	}
	r.m.Unkey()
}

func next(t *testing.T, r *bridgeRig) mode.FrameEvent {
	t.Helper()
	select {
	case ev := <-r.b.RecvFrames():
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	return mode.FrameEvent{}
}
