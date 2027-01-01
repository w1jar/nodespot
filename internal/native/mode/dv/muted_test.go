package dv

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// A mode in the background never uses the vocoder: received voice is dropped
// before the decoder, and nothing reaches Recv. Its talk events still come.
func TestMutedDropsVoiceUndecoded(t *testing.T) {
	n := newChanNet(network.CodecAMBE)
	m, err := New(mode.BM, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: base[mode.BM]}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, RxSilence: time.Hour, TxTimeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	m.SetMuted(true)
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	sink := recvT(t, n.ran, "run")
	sink.Header(network.CallHeader{Call: 5, Src: "N1CALL", SrcID: 1234567, TG: 91})
	for i := range 5 {
		sink.Voice(network.VoiceFrame{Call: 5, Seq: uint32(i), Data: ambeFrame(i)})
	}
	for ev := range m.Events() {
		if ev.Kind == mode.EventTalkStart {
			break
		}
	}
	time.Sleep(50 * time.Millisecond) // the frames were handled
	select {
	case s := <-m.Recv():
		f := s.PCM
		t.Errorf("audio %v from a muted mode", f[:4])
	default:
	}
	if !m.Muted() {
		t.Error("not muted")
	}
}

// Out of the background on the frames path, a call already in progress goes
// to the radio from its next frame, behind its header sent again.
func TestUnmuteReplaysHeaderMidCall(t *testing.T) {
	m, _, sink := startFrames(t, mode.BM, mode.Target{ID: "91"}, network.CodecAMBE)
	m.SetMuted(true)
	sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", SrcID: 1234567, TG: 91, Slot: 2})
	sink.Voice(network.VoiceFrame{Call: 50, Seq: 0, Data: ambeFrame(0)})
	m.SetFrames(true) // the radio links the mode, then it leaves the background
	time.Sleep(50 * time.Millisecond)
	select {
	case ev := <-m.RecvFrames():
		t.Fatalf("frame event %+v while muted", ev)
	default:
	}
	m.SetMuted(false)
	ev := recvT(t, m.RecvFrames(), "replayed header")
	if ev.Kind != mode.FrameHeader || ev.Header.SrcID != 1234567 || ev.Header.Call != ev.Call || ev.Call == 50 {
		t.Fatalf("header %+v", ev)
	}
	sink.Voice(network.VoiceFrame{Call: 50, Seq: 1, Data: ambeFrame(1)})
	v := recvT(t, m.RecvFrames(), "voice")
	if v.Kind != mode.FrameVoice || v.Call != ev.Call || !bytes.Equal(v.Frame.Data, ambeFrame(1)) {
		t.Fatalf("voice %+v", v)
	}
}
