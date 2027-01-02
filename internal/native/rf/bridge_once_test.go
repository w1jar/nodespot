package rf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// A radio's call to a bridged mode is decoded by the Bridge alone. Its frames
// must not also go to the tap, which decodes them on the same vocoder: the two
// copies would spoil each other's audio.
func TestBridgedCallIsDecodedOnce(t *testing.T) {
	r := newBridgeRig(t, mode.AllStar)
	got := make(chan TapEvent, 64)
	r.b.c.Decoded = func(ev TapEvent) { got <- ev }
	sent := make(chan audio.Frame, 64)
	r.b.c.Sent = func(f *audio.Frame) { sent <- *f }
	r.b.SetLevels(Levels{FromRadioGainDb: 6}) // Decoded comes before it, Sent after

	e := &Endpoint{}
	e.tap = func(ev TapEvent) { t.Errorf("the tap got %+v", ev) }
	h := network.CallHeader{Call: 7, SrcID: 1234567, TG: 1999, Slot: 1}
	if err := r.b.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	const n = 9
	for i := range n {
		e.tapRF(r.b, TapEvent{Slot: 1, Call: 7})
		if err := r.b.SendFrame(network.VoiceFrame{Call: 7, Codec: network.CodecAMBE, Data: []byte{100, byte(i), 0, 0, 0, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.b.EndFrames()
	e.tapRF(r.b, TapEvent{Slot: 1, Call: 7, End: true})
	for i := range n {
		ev := recv(t, got, "frame")
		if !ev.Decoded || ev.End || ev.Slot != 1 || ev.Call != 7 || ev.SrcID != 1234567 || ev.Frame[1] != byte(i) || ev.PCM == nil || ev.PCM[0] != 100 {
			t.Fatalf("frame %d: %+v", i, ev)
		}
		if f := recv(t, sent, "audio"); f[0] < 190 || f[0] > 210 {
			t.Fatalf("frame %d sent at %d", i, f[0])
		}
	}
	if ev := recv(t, got, "end"); !ev.End || ev.Slot != 1 || ev.Call != 7 {
		t.Fatalf("end: %+v", ev)
	}
	r.voc.mu.Lock()
	defer r.voc.mu.Unlock()
	if r.voc.dec != n {
		t.Errorf("%d decodes of %d frames", r.voc.dec, n)
	}

	// Without the hook, and for other modes, the tap gets the frames as before.
	taps := 0
	e.tap = func(TapEvent) { taps++ }
	e.tapRF(NewBridge(BridgeConfig{Mode: r.m}), TapEvent{})
	e.tapRF(newFakeMode(mode.BM), TapEvent{})
	e.tapRF(nil, TapEvent{})
	if taps != 3 {
		t.Errorf("%d of 3 taps", taps)
	}
}
