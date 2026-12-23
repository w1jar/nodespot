package dv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync/atomic"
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
// frame's first byte. failEnc makes every D-Star encode fail (a timeout),
// and fail while it is true; down, while it is true, says the chip is down
// (Stats); pinned makes every D-Star frame fail as when the chip is pinned
// to the other timeslot, and pin, while it is true; unsupported makes every
// D-Star encode fail as on a chip that refused the D-Star rate; decodes, if
// set, counts the D-Star decodes.
type fakeChip struct {
	fakeAMBE
	failEnc     bool
	fail        *atomic.Bool
	down        *atomic.Bool
	pinned      bool
	pin         *atomic.Bool
	unsupported bool
	decodes     *atomic.Int32
}

func (c fakeChip) Stats() vocoder.Stats {
	return vocoder.Stats{Down: c.down != nil && c.down.Load()}
}

func (c fakeChip) EncodeDStar(_ context.Context, p *[vocoder.PCMSamples]int16) ([vocoder.DStarBytes]byte, error) {
	if c.pinned || c.pin != nil && c.pin.Load() {
		return [vocoder.DStarBytes]byte{}, vocoder.ErrPinned
	}
	if c.unsupported {
		return [vocoder.DStarBytes]byte{}, fmt.Errorf("%w (the D-Star rate)", vocoder.ErrUnsupported)
	}
	if c.failEnc || c.fail != nil && c.fail.Load() {
		return [vocoder.DStarBytes]byte{}, vocoder.ErrTimeout
	}
	var f [vocoder.DStarBytes]byte
	for i := range f {
		f[i] = byte(p[i])
	}
	return f, nil
}

func (c fakeChip) DecodeDStar(_ context.Context, f [vocoder.DStarBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if c.decodes != nil {
		c.decodes.Add(1)
	}
	var p [vocoder.PCMSamples]int16
	if c.pinned {
		return p, vocoder.ErrPinned
	}
	for i := range p {
		p[i] = 2000 + int16(f[0])
	}
	return p, nil
}

// pinnedAMBE is a DMR vocoder pinned to the other timeslot.
type pinnedAMBE struct{ fakeAMBE }

func (pinnedAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return vocoder.SilenceAMBE, vocoder.ErrPinned
}

func startDStar(t *testing.T, ambe vocoder.AMBE, set ...func(*Options)) (*Mode, *fakeNet) {
	t.Helper()
	d, _ := lookupDef(mode.DStar)
	s := mode.Settings{Values: map[string]string{"node_module": "c"}, Reflectors: reflectors}
	fn := &fakeNet{codec: network.CodecDStar, ran: make(chan struct{})}
	opt := Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return fn, nil },
		RxSilence:  80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
	}
	for _, f := range set {
		f(&opt)
	}
	m, err := New(d.name, mode.Env{Callsign: "n0call", AMBE: ambe}, s, opt)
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

// With an AMBE-3000 chip, D-Star plays the reflector's calls in the browser's
// Listen (the listen tap, never Recv) and sends the browser's audio (SendSlot)
// as D-Star frames.
func TestDStarChipListenAndPTT(t *testing.T) {
	m, fn := startDStar(t, fakeChip{})
	got := make(chan audio.Frame, 8)
	m.SetListenTap(func(_ uint64, f *audio.Frame) { got <- *f }, func() bool { return true })

	// Listen: the voice part of each frame is decoded, the slow data left out.
	// The chip's 2007 comes at a quarter (mode.ListenHeadroomDb).
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	fr := make([]byte, network.DStarFrameLen)
	fr[0] = 7
	copy(fr[9:], dstar.Sync[:])
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: fr})
	select {
	case a := <-got:
		if a[0] != 502 || a[159] != 502 {
			t.Fatalf("audio %d..%d", a[0], a[159])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a D-Star call was not decoded")
	}
	if len(m.Recv()) != 0 {
		t.Fatal("D-Star audio went to Recv: an analog radio would transmit it")
	}
	waitFor(t, "rx silence", func() bool { return !m.Talking() })

	// PTT: each 20 ms of audio becomes a 12-byte frame with filler slow data.
	for k := 0; k < 3; k++ {
		var f audio.Frame
		for i := range f {
			f[i] = int16(10*k + i)
		}
		m.SendSlot(0, f)
	}
	m.EndSlotTx()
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

// The analog radio only plays D-Star (mode.PlayOnly): its audio (Send) opens
// no reflector transmission, even with a chip. With no listen tap (a node with
// an analog radio) a reflector call is decoded to Recv, on the chip or in
// software, mode.ListenHeadroomDb under its level. The DMR modes take the
// radio's audio.
func TestDStarPlayOnly(t *testing.T) {
	m, fn := startDStar(t, fakeChip{})
	if !m.PlayOnly() || m.RecvHeadroomDb() != mode.ListenHeadroomDb {
		t.Fatalf("D-Star: play only %v, headroom %v", m.PlayOnly(), m.RecvHeadroomDb())
	}
	var f audio.Frame
	f[0] = 5
	m.Send(f)
	m.Send(f)
	m.EndTx()
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	time.Sleep(50 * time.Millisecond)
	if _, starts, voice, ends := fn.snapshot(); len(starts)+len(voice)+len(ends) != 0 {
		t.Fatalf("the radio's audio reached the reflector: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
	}
	recv := func(m *Mode, want int16) {
		t.Helper()
		select {
		case f := <-m.Recv():
			if f[0] != want || f[159] != want {
				t.Fatalf("the radio got %d..%d, want %d", f[0], f[159], want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a reflector call did not reach the radio")
		}
		if len(m.Recv()) != 0 {
			t.Fatal("a frame reached the radio twice")
		}
	}
	recv(m, 500) // the chip's 2000 at a quarter
	m.SetMuted(true)
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	time.Sleep(50 * time.Millisecond)
	if len(m.Recv()) != 0 {
		t.Fatal("a call in the background reached the radio")
	}

	s, sn := startDStar(t, nil, func(o *Options) { o.NewDStar = func() vocoder.DStarCodec { return &fakeSoft{} } })
	sn.sink.Header(network.CallHeader{Call: 51, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", s.Talking)
	sn.sink.Voice(network.VoiceFrame{Call: 51, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	recv(s, 3001)

	d, _ := startSlotsAMBE(t, fakeAMBE{})
	if d.PlayOnly() || d.RecvHeadroomDb() != 0 {
		t.Fatal("a DMR mode is play only, or has headroom")
	}
}

// With nobody listening a reflector call is not decoded: the chip is left
// alone (a decode would pin it to this mode's timeslot in Split).
func TestDStarNoListenersNoDecode(t *testing.T) {
	var decodes atomic.Int32
	m, fn := startDStar(t, fakeChip{decodes: &decodes})
	got := make(chan struct{}, 8)
	var listening atomic.Bool
	m.SetListenTap(func(uint64, *audio.Frame) { got <- struct{}{} }, listening.Load)
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	for i := 0; i < 5; i++ {
		fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	}
	time.Sleep(50 * time.Millisecond)
	if n := decodes.Load(); n != 0 || len(got) != 0 || len(m.Recv()) != 0 {
		t.Fatalf("%d decodes, %d to Listen, %d to Recv with nobody listening", n, len(got), len(m.Recv()))
	}
	listening.Store(true)
	fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("no audio once somebody listens")
	}
}

// A chip pinned to the other timeslot (vocoder.ErrPinned) before the
// transmission's first frame is coded (the other timeslot took it after the
// key-up was let through): nothing reaches the network, no header and end
// with no voice between them, the rest of the browser's frames are dropped,
// and TxRefused tells the browser's push-to-talk to end. The next
// transmission tries again. D-Star and DMR.
func TestChipPinnedEndsTransmission(t *testing.T) {
	var pin atomic.Bool
	pin.Store(true)
	m, fn := startDStar(t, fakeChip{pin: &pin})
	var f audio.Frame
	f[0] = 5
	for i := 0; i < 4; i++ {
		m.SendSlot(0, f)
	}
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), vocoder.ErrPinned) })
	m.SendSlot(0, f)
	m.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	if _, starts, voice, ends := fn.snapshot(); len(starts)+len(voice)+len(ends) != 0 {
		t.Fatalf("pinned D-Star: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
	}
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused after the end: %v", err)
	}
	pin.Store(false)
	m.SendSlot(0, f)
	m.SendSlot(0, f)
	m.EndSlotTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	if _, starts, voice, _ := fn.snapshot(); len(starts) != 1 || len(voice) != 2 {
		t.Fatalf("D-Star after the pin went: %d starts, %d frames", len(starts), len(voice))
	}
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused: %v", err)
	}

	d, n := startSlotsAMBE(t, pinnedAMBE{})
	for i := 0; i < 4; i++ {
		d.SendSlot(2, f)
	}
	waitFor(t, "refused", func() bool { return errors.Is(d.TxRefused(), vocoder.ErrPinned) })
	d.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	select {
	case h := <-n.starts:
		t.Fatalf("pinned DMR started: %+v", h)
	case v := <-n.voice:
		t.Fatalf("pinned DMR sent a frame: %+v", v)
	case c := <-n.ends:
		t.Fatalf("pinned DMR ended %d", c)
	default:
	}
}

// The chip taken by the other timeslot in the middle of a transmission: it
// ends on the network once, with no silence after its voice, and TxRefused
// tells the browser.
func TestChipPinnedMidTransmission(t *testing.T) {
	var pin atomic.Bool
	m, fn := startDStar(t, fakeChip{pin: &pin})
	var f audio.Frame
	f[0] = 5
	m.SendSlot(0, f)
	m.SendSlot(0, f)
	waitFor(t, "voice", func() bool { _, _, v, _ := fn.snapshot(); return len(v) == 2 })
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused while coding: %v", err)
	}
	pin.Store(true)
	for i := 0; i < 3; i++ {
		m.SendSlot(0, f)
	}
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), vocoder.ErrPinned) })
	m.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	if _, starts, voice, ends := fn.snapshot(); len(starts) != 1 || len(voice) != 2 || len(ends) != 1 {
		t.Fatalf("D-Star pinned away mid-call: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
	}
}

// A chip that does not code D-Star (vocoder.ErrUnsupported: it refused the
// D-Star rate): no silent frames go out as if they were speech, nothing
// reaches the reflector, and TxRefused tells the browser's push-to-talk to
// end.
func TestDStarChipUnsupported(t *testing.T) {
	m, fn := startDStar(t, fakeChip{unsupported: true})
	var f audio.Frame
	f[0] = 5
	for i := 0; i < 5; i++ {
		m.SendSlot(0, f)
	}
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), vocoder.ErrUnsupported) })
	m.SendSlot(0, f)
	m.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	if _, starts, voice, ends := fn.snapshot(); len(starts)+len(voice)+len(ends) != 0 {
		t.Fatalf("D-Star on a chip without it: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
	}
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused after the end: %v", err)
	}
}

// Codex finding (fd4a8924): a D-Star encode that failed went out as
// D-Star's silent frame, the first one too, so a chip that never coded a
// frame sent a header and silence, the browser still transmitting. Nothing
// reaches the network until the chip has coded a frame: one that fails
// before is dropped, and the header waits for the first coded one.
func TestDStarChipEncodeFails(t *testing.T) {
	m, fn := startDStar(t, fakeChip{failEnc: true})
	var f audio.Frame
	f[0] = 5
	for i := 0; i < 3; i++ {
		m.SendSlot(0, f)
	}
	m.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	if _, starts, voice, ends := fn.snapshot(); len(starts)+len(voice)+len(ends) != 0 {
		t.Fatalf("nothing coded: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
	}

	var fail atomic.Bool
	m, fn = startDStar(t, fakeChip{fail: &fail})
	fail.Store(true)
	m.SendSlot(0, f)
	m.SendSlot(0, f)
	waitFor(t, "failed frames", func() bool { return len(m.enc) == 0 })
	time.Sleep(20 * time.Millisecond)
	if _, starts, voice, _ := fn.snapshot(); len(starts)+len(voice) != 0 {
		t.Fatalf("started before a coded frame: %d starts, %d frames", len(starts), len(voice))
	}
	fail.Store(false)
	f[0] = 7
	m.SendSlot(0, f)
	m.EndSlotTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, starts, voice, _ := fn.snapshot()
	if len(starts) != 1 || len(voice) != 1 || voice[0].Data[0] != 7 {
		t.Fatalf("%d starts, frames %+v", len(starts), voice)
	}
}

// Once a D-Star call has started, a frame the chip fails to code (a
// timeout) goes out as D-Star's silent frame, keeping the stream's timing,
// and the call goes on.
func TestDStarChipTransientFailure(t *testing.T) {
	var fail atomic.Bool
	m, fn := startDStar(t, fakeChip{fail: &fail})
	var f audio.Frame
	f[0] = 5
	m.SendSlot(0, f)
	waitFor(t, "voice", func() bool { _, _, v, _ := fn.snapshot(); return len(v) == 1 })
	fail.Store(true)
	m.SendSlot(0, f)
	waitFor(t, "silence", func() bool { _, _, v, _ := fn.snapshot(); return len(v) == 2 })
	fail.Store(false)
	m.SendSlot(0, f)
	m.EndSlotTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, starts, voice, _ := fn.snapshot()
	silence := append(append([]byte(nil), dstar.NullAMBE[:]...), dstar.NullSlow[:]...)
	if len(starts) != 1 || len(voice) != 3 || voice[0].Data[0] != 5 || !bytes.Equal(voice[1].Data, silence) || voice[2].Data[0] != 5 {
		t.Fatalf("%d starts, frames %+v", len(starts), voice)
	}
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused: %v", err)
	}
}

// Codex finding (fd4a8924): a chip that went down kept the browser
// transmitting silence, before its first coded frame and in the middle of
// a call. Once the chip is down the transmission ends: on the network when
// it started there, with no silence after its voice, and for the browser
// (TxRefused, which webtx reports as "vocoder").
func TestDStarChipDown(t *testing.T) {
	t.Run("before the first frame", func(t *testing.T) {
		var down atomic.Bool
		m, fn := startDStar(t, fakeChip{fail: &down, down: &down})
		down.Store(true)
		var f audio.Frame
		f[0] = 5
		for i := 0; i < 3; i++ {
			m.SendSlot(0, f)
		}
		waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), errVocoderDown) })
		m.SendSlot(0, f)
		m.EndSlotTx()
		time.Sleep(50 * time.Millisecond)
		if _, starts, voice, ends := fn.snapshot(); len(starts)+len(voice)+len(ends) != 0 {
			t.Fatalf("chip down: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
		}
	})
	t.Run("mid-call", func(t *testing.T) {
		var down atomic.Bool
		m, fn := startDStar(t, fakeChip{fail: &down, down: &down})
		var f audio.Frame
		f[0] = 5
		m.SendSlot(0, f)
		m.SendSlot(0, f)
		waitFor(t, "voice", func() bool { _, _, v, _ := fn.snapshot(); return len(v) == 2 })
		down.Store(true)
		for i := 0; i < 3; i++ {
			m.SendSlot(0, f)
		}
		waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
		waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), errVocoderDown) })
		m.SendSlot(0, f)
		m.EndSlotTx()
		time.Sleep(50 * time.Millisecond)
		if _, starts, voice, ends := fn.snapshot(); len(starts) != 1 || len(voice) != 2 || len(ends) != 1 {
			t.Fatalf("chip down mid-call: %d starts, %d frames, %d ends", len(starts), len(voice), len(ends))
		}
		// The chip back up: the next transmission goes out.
		down.Store(false)
		m.SendSlot(0, f)
		m.EndSlotTx()
		waitFor(t, "second end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 2 })
	})
}

// With a D-Star radio on the hat (SetFrames(true)) and a chip, a reflector
// call reaches both: the radio gets the raw frames, and the chip decodes them
// for the browser's Listen through the listen tap, never through Recv (that
// is the audio an analog radio would transmit). Nobody listening: no decode,
// so the chip is not pinned for nothing.
func TestDStarChipFramesAndListen(t *testing.T) {
	m, fn := startDStar(t, fakeChip{})
	type heard struct {
		call uint64
		pcm  audio.Frame
	}
	got := make(chan heard, 8)
	var listening atomic.Bool
	m.SetListenTap(func(call uint64, f *audio.Frame) { got <- heard{call, *f} }, listening.Load)
	m.SetFrames(true)

	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	waitFor(t, "talking", m.Talking)
	var id uint64
	select {
	case ev := <-m.RecvFrames():
		if ev.Kind != mode.FrameHeader {
			t.Fatalf("first frame event %+v", ev)
		}
		id = ev.Call
	case <-time.After(2 * time.Second):
		t.Fatal("no call start for the radio")
	}
	voice := func(b byte) []byte {
		fr := make([]byte, network.DStarFrameLen)
		fr[0] = b
		copy(fr[9:], dstar.Sync[:])
		fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: fr})
		return fr
	}
	raw := func(want []byte) {
		t.Helper()
		select {
		case ev := <-m.RecvFrames():
			if ev.Kind != mode.FrameVoice || ev.Call != id || ev.Frame.Codec != network.CodecDStar || !bytes.Equal(ev.Frame.Data, want) {
				t.Fatalf("radio got %+v, want frame %x", ev, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("the radio got no frame")
		}
	}

	// Nobody listening: the radio still gets the frame, the chip is not used.
	raw(voice(3))
	time.Sleep(30 * time.Millisecond)
	if len(got) != 0 {
		t.Fatal("decoded with nobody listening")
	}

	listening.Store(true)
	raw(voice(7))
	select {
	case h := <-got:
		if h.call != id || h.pcm[0] != 502 || h.pcm[159] != 502 {
			t.Fatalf("listen got call %d audio %d..%d", h.call, h.pcm[0], h.pcm[159])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the browser's Listen got no audio while the radio got the frames")
	}
	if len(m.Recv()) != 0 {
		t.Fatal("decoded audio went to Recv: an analog radio would transmit it")
	}
}

// fakeSoft is a software D-Star vocoder that counts its frames: an encode's
// frame starts with the count, a decode's samples are 3000 plus it.
type fakeSoft struct{ n int }

func (c *fakeSoft) Encode(*[vocoder.PCMSamples]int16) (f [vocoder.DStarBytes]byte) {
	c.n++
	if c.n == 3 {
		panic("codec")
	}
	f[0] = byte(c.n)
	return f
}

func (c *fakeSoft) Decode(*[vocoder.DStarBytes]byte) (p [vocoder.PCMSamples]int16) {
	c.n++
	for i := range p {
		p[i] = 3000 + int16(c.n)
	}
	return p
}

// Without a chip the software vocoder codes D-Star, a new one for every call:
// the browser's Listen hears the reflector's calls (never Recv), nothing is
// decoded with nobody listening, a radio still gets the raw frames, and the
// browser's push-to-talk goes out with SoftDStarTx. A codec that panics costs
// one silent frame.
func TestDStarSoftwareVocoder(t *testing.T) {
	var made atomic.Int32
	m, fn := startDStar(t, fakeAMBE{}, func(o *Options) {
		o.NewDStar = func() vocoder.DStarCodec { made.Add(1); return &fakeSoft{} }
		o.SoftDStarTx = true
	})
	got := make(chan audio.Frame, 8)
	var listening atomic.Bool
	m.SetListenTap(func(_ uint64, f *audio.Frame) { got <- *f }, listening.Load)
	m.SetFrames(true)
	raw := make([]byte, network.DStarFrameLen)
	raw[0] = 9
	call := func(id uint64) {
		t.Helper()
		fn.sink.Header(network.CallHeader{Call: id, Src: "N1CALL", Room: "XRF757 A"})
		waitFor(t, "talking", m.Talking)
		<-m.RecvFrames()
		for range 2 {
			fn.sink.Voice(network.VoiceFrame{Call: id, Codec: network.CodecDStar, Data: raw})
			select {
			case ev := <-m.RecvFrames():
				if ev.Kind != mode.FrameVoice || !bytes.Equal(ev.Frame.Data, raw) {
					t.Fatalf("radio got %+v", ev)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the radio got no frame")
			}
		}
	}
	silent := func() {
		t.Helper()
		waitFor(t, "rx silence", func() bool { return !m.Talking() })
		<-m.RecvFrames()
	}
	call(50)
	silent()
	if len(got) != 0 || made.Load() != 0 {
		t.Fatal("decoded with nobody listening")
	}
	listening.Store(true)
	for id := uint64(51); id < 53; id++ {
		call(id)
		for k := range 2 {
			select {
			case a := <-got:
				if a[0] != int16(3001+k) {
					t.Fatalf("call %d frame %d: audio %d", id, k, a[0])
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the browser's Listen got no audio")
			}
		}
		silent()
	}
	if n := made.Load(); n != 2 {
		t.Fatalf("%d decoders for 2 calls", n)
	}
	if len(m.Recv()) != 0 {
		t.Fatal("D-Star audio went to Recv: an analog radio would transmit it")
	}
	if m.VocoderDown() {
		t.Fatal("the software D-Star vocoder is never down")
	}

	for tx := 1; tx <= 2; tx++ {
		for range 4 {
			m.SendSlot(0, audio.Frame{5})
		}
		m.EndSlotTx()
		waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == tx })
	}
	_, starts, voice, _ := fn.snapshot()
	if len(starts) != 2 || len(voice) != 8 {
		t.Fatalf("%d starts, %d frames", len(starts), len(voice))
	}
	for i, v := range voice {
		want := []byte{1, 2, dstar.NullAMBE[0], 1}[i%4]
		if v.Data[0] != want || !bytes.Equal(v.Data[vocoder.DStarBytes:], dstar.NullSlow[:]) {
			t.Fatalf("frame %d: %x, want it to start with %x", i, v.Data, want)
		}
	}
}

// Without a chip, and as a node runs it (no SoftDStarTx), nothing coded in
// software is transmitted: the key-up is refused, and audio sent all the same
// ends with nothing on the network. A D-Star radio's own frames still go out.
func TestDStarNoChipSendsNothing(t *testing.T) {
	m, fn := startDStar(t, fakeAMBE{}, func(o *Options) {
		o.NewDStar = func() vocoder.DStarCodec { t.Error("a software codec was made"); return &fakeSoft{} }
	})
	if err := m.TxReady(); !errors.Is(err, ErrNoDStarChip) {
		t.Fatalf("TxReady: %v", err)
	}
	for range 4 {
		m.SendSlot(0, audio.Frame{5})
	}
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), ErrNoDStarChip) })
	m.EndSlotTx()

	raw := make([]byte, network.DStarFrameLen)
	raw[0] = 9
	if err := m.SendHeader(network.CallHeader{Src: "N1CALL"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SendFrame(network.VoiceFrame{Codec: network.CodecDStar, Data: raw}); err != nil {
		t.Fatal(err)
	}
	if err := m.EndFrames(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, starts, voice, _ := fn.snapshot()
	if len(starts) != 1 || len(voice) != 1 || !bytes.Equal(voice[0].Data, raw) {
		t.Fatalf("%d starts, %d frames: only the radio's call may go out", len(starts), len(voice))
	}

	if m, _ := startDStar(t, fakeChip{}); m.TxReady() != nil {
		t.Fatalf("refused with a chip: %v", m.TxReady())
	}
}

// The real software vocoder, both ways: what the browser sends comes back
// through Listen as sound.
func TestDStarSoftwareVoice(t *testing.T) {
	m, fn := startDStar(t, nil, func(o *Options) { o.SoftDStarTx = true })
	got := make(chan audio.Frame, 64)
	m.SetListenTap(func(_ uint64, f *audio.Frame) { got <- *f }, func() bool { return true })
	for k := range 20 {
		var f audio.Frame
		for i := range f {
			f[i] = int16((k*len(f)+i)%50*200 - 5000) // a 160 Hz sawtooth
		}
		m.SendSlot(0, f)
	}
	m.EndSlotTx()
	waitFor(t, "end", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	_, _, voice, _ := fn.snapshot()
	if len(voice) != 20 {
		t.Fatalf("%d frames", len(voice))
	}
	fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", Room: "XRF757 A"})
	var peak int16
	for k, v := range voice {
		fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: v.Data})
		select {
		case f := <-got:
			if k == 15 {
				for _, x := range f {
					peak = max(peak, x)
				}
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no audio")
		}
	}
	if peak < 1500 {
		t.Fatalf("speech at 5000 came back at %d", peak)
	}
}
