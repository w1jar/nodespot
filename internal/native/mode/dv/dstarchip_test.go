package dv

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// fakeChip is an AMBE-3000 stand-in that codes D-Star too: an encode's frame
// is the first samples' low bytes, a decode's samples are 2000 plus the
// frame's first byte. failEnc makes every D-Star encode fail.
type fakeChip struct {
	fakeAMBE
	failEnc bool
}

func (c fakeChip) EncodeDStar(_ context.Context, p *[vocoder.PCMSamples]int16) ([vocoder.DStarBytes]byte, error) {
	if c.failEnc {
		return [vocoder.DStarBytes]byte{}, vocoder.ErrTimeout
	}
	var f [vocoder.DStarBytes]byte
	for i := range f {
		f[i] = byte(p[i])
	}
	return f, nil
}

func (fakeChip) DecodeDStar(_ context.Context, f [vocoder.DStarBytes]byte) ([vocoder.PCMSamples]int16, error) {
	var p [vocoder.PCMSamples]int16
	for i := range p {
		p[i] = 2000 + int16(f[0])
	}
	return p, nil
}

func startDStar(t *testing.T, ambe vocoder.AMBE) (*Mode, *fakeNet) {
	t.Helper()
	d, _ := lookupDef(mode.DStar)
	s := mode.Settings{Values: map[string]string{"node_module": "c"}, Reflectors: reflectors}
	fn := &fakeNet{codec: network.CodecDStar, ran: make(chan struct{})}
	m, err := New(d.name, mode.Env{Callsign: "n0call", AMBE: ambe}, s, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return fn, nil },
		RxSilence:  80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop() })
	<-fn.ran
	if err := m.Connect(context.Background(), mode.Target{ID: "xrf757 a"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "tune", func() bool { tunes, _, _, _ := fn.snapshot(); return len(tunes) == 1 })
	fn.sink.Login(ctl.LoginOK, "linked")
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	return m, fn
}

// With an AMBE-3000 chip, D-Star plays the reflector's calls (Listen) and
// sends the node's own audio (the browser's PTT) as D-Star frames.
func TestDStarChipListenAndPTT(t *testing.T) {
	m, fn := startDStar(t, fakeChip{})

	// Listen: the voice part of each frame is decoded, the slow data left out.
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	fr := make([]byte, network.DStarFrameLen)
	fr[0] = 7
	copy(fr[9:], dstar.Sync[:])
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: fr})
	select {
	case a := <-m.Recv():
		if a[0] != 2007 || a[159] != 2007 {
			t.Fatalf("audio %d..%d", a[0], a[159])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a D-Star call was not decoded")
	}
	waitFor(t, "rx silence", func() bool { return !m.Talking() })

	// PTT: each 20 ms of audio becomes a 12-byte frame with filler slow data.
	for k := 0; k < 3; k++ {
		var f audio.Frame
		for i := range f {
			f[i] = int16(10*k + i)
		}
		m.Send(f)
	}
	m.EndTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, starts, voice, _ := fn.snapshot()
	if len(starts) != 1 || starts[0].Src != "N0CALL" || starts[0].Room != "XRF757 A" {
		t.Fatalf("starts %+v", starts)
	}
	if len(voice) != 3 {
		t.Fatalf("%d frames", len(voice))
	}
	for k, v := range voice {
		want := []byte{byte(10 * k), byte(10*k + 1), byte(10*k + 2), byte(10*k + 3), byte(10*k + 4), byte(10*k + 5), byte(10*k + 6), byte(10*k + 7), byte(10*k + 8)}
		want = append(want, dstar.NullSlow[:]...)
		if v.Codec != network.CodecDStar || !bytes.Equal(v.Data, want) {
			t.Fatalf("frame %d: %x, want %x", k, v.Data, want)
		}
	}
}

// A D-Star encode that fails sends D-Star's silent frame, keeping the
// stream's timing.
func TestDStarChipEncodeFails(t *testing.T) {
	m, fn := startDStar(t, fakeChip{failEnc: true})
	var f audio.Frame
	f[0] = 5
	m.Send(f)
	m.EndTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, _, voice, _ := fn.snapshot()
	want := append(append([]byte(nil), dstar.NullAMBE[:]...), dstar.NullSlow[:]...)
	if len(voice) != 1 || !bytes.Equal(voice[0].Data, want) {
		t.Fatalf("voice %+v", voice)
	}
}

// The software vocoder codes no D-Star: with it the mode stays frames only.
func TestDStarSoftwareVocoderNotUsed(t *testing.T) {
	m, fn := startDStar(t, fakeAMBE{})
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	time.Sleep(50 * time.Millisecond)
	if len(m.Recv()) != 0 {
		t.Fatal("D-Star frames were decoded without a chip")
	}
	if m.VocoderDown() {
		t.Fatal("vocoder down without a D-Star vocoder")
	}
}
