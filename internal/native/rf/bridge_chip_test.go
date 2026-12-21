package rf

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// chipRig is md380Rig on the AMBE-3000 chip's client, talking to the chip
// emulator over UDP as to an AMBEserver (no hardware, nothing on the air).
// The chip is up and has coded a frame when it returns.
func chipRig(t *testing.T) (*bridgeRig, *emu.Chip) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	voc := ambe3000.New(ambe3000.Config{Server: pc.LocalAddr().String(), Timeout: 20 * time.Millisecond})
	t.Cleanup(func() { voc.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := voc.WaitReady(ctx); err != nil {
		t.Fatal("chip not ready:", err)
	}
	f := speech()
	pcm := [vocoder.PCMSamples]int16(f)
	if _, coded, err := voc.EncodeChecked(ctx, &pcm); !coded || err != nil {
		t.Fatalf("chip does not code: %v %v", coded, err)
	}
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
	return r, chip
}

// An AMBE-3000 chip that stops answering (its client's Encode: silence and
// no error on a timeout) keys no DMR call: no header and no silent frames
// reach the radio.
func TestBridgeNoCallOnChipTimeouts(t *testing.T) {
	r, chip := chipRig(t)
	chip.Silent.Store(true)
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	for range 3 * StartFailLimit {
		r.m.Deliver(speech())
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case ev := <-r.b.RecvFrames():
		t.Fatalf("an event with a chip that did not answer: %+v", ev)
	default:
	}
	r.m.Unkey()
}

// A chip that answers keys the call with the frames it coded.
func TestBridgeCallOnChip(t *testing.T) {
	r, _ := chipRig(t)
	r.m.KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 7654321})
	r.m.Deliver(speech())
	if ev := next(t, r); ev.Kind != mode.FrameHeader {
		t.Fatalf("first event %+v", ev)
	}
	if ev := next(t, r); ev.Kind != mode.FrameVoice || len(ev.Frame.Data) != vocoder.AMBEBytes ||
		[vocoder.AMBEBytes]byte(ev.Frame.Data) == vocoder.SilenceAMBE {
		t.Fatalf("first frame %+v", ev)
	}
	r.m.Unkey()
}
