package dv

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// md380Slots is startSlotsAMBE on the real software vocoder client, talking
// to an in-process stand-in for md380-emu (nothing leaves the machine).
func md380Slots(t *testing.T) (*Mode, *slotNet, *vocoder.MD380, *fake.Server) {
	t.Helper()
	srv, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	// a timeout a prompt reply meets even on a loaded runner
	voc := vocoder.NewMD380(srv.Addr(), 50*time.Millisecond)
	t.Cleanup(func() { voc.Close() })
	m, n := startSlotsAMBE(t, voc)
	return m, n, voc, srv
}

func speechFrame() audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = 1000
	}
	return f
}

// nothingOn fails when ch has a value within d.
func nothingOn[T any](t *testing.T, ch <-chan T, d time.Duration, what string) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("%s: %+v", what, v)
	case <-time.After(d):
	}
}

// A vocoder that never answers (silence and no error from Encode on every
// timeout) starts no transmission: no header and no silent frames go to the
// network, and the browser is refused once it is down.
func TestNoTransmissionBeforeACodedFrame(t *testing.T) {
	m, n, voc, srv := md380Slots(t)
	srv.SetDrop(func(uint64) bool { return true })
	f := speechFrame()
	for range vocoder.DownAfter + 10 {
		m.SendSlot(2, f)
		time.Sleep(3 * time.Millisecond)
	}
	waitFor(t, "the vocoder down", func() bool { return voc.Stats().Down })
	if !m.VocoderDown() {
		t.Fatal("VocoderDown false with the vocoder down")
	}
	m.EndSlotTx()
	nothingOn(t, n.starts, 100*time.Millisecond, "a header with a vocoder that never answered")
	nothingOn(t, n.voice, 0, "a frame with a vocoder that never answered")
	nothingOn(t, n.ends, 0, "the end of a call that never started")
}

// A vocoder that answers late starts the call with its first coded frame:
// the frames it missed are not sent.
func TestTransmissionStartsWithCodedFrame(t *testing.T) {
	m, n, _, srv := md380Slots(t)
	srv.SetDrop(func(k uint64) bool { return k <= 3 })
	f := speechFrame()
	for range 5 {
		m.SendSlot(2, f)
	}
	m.EndSlotTx()
	h := recvT(t, n.starts, "start")
	if h.TG != 91 || h.Slot != 2 {
		t.Fatalf("header %+v", h)
	}
	for i := 0; i < 2; i++ {
		if v := recvT(t, n.voice, "voice"); v.Call != h.Call || v.Data[0] != 0xA5 {
			t.Fatalf("frame %d: %+v", i, v)
		}
	}
	if c := recvT(t, n.ends, "end"); c != h.Call {
		t.Fatalf("ended %d, want %d", c, h.Call)
	}
	nothingOn(t, n.voice, 50*time.Millisecond, "a missed frame sent")
}

// A vocoder that stops answering in a call: the frames it misses go as
// silence (it may come back), and once it is down the call ends at the
// network; the rest of the transmission goes nowhere.
func TestTransmissionEndsWhenVocoderDown(t *testing.T) {
	m, n, voc, srv := md380Slots(t)
	const good = 8
	srv.SetDrop(func(k uint64) bool { return k > good })
	f := speechFrame()
	go func() {
		for range 4 * vocoder.DownAfter {
			m.SendSlot(2, f)
			time.Sleep(3 * time.Millisecond)
		}
	}()
	h := recvT(t, n.starts, "start")
	coded, silent := 0, 0
	ended := false
	for !ended {
		select {
		case v := <-n.voice:
			if v.Call != h.Call {
				t.Fatalf("voice of call %d, want %d", v.Call, h.Call)
			}
			if [vocoder.AMBEBytes]byte(v.Data) == vocoder.SilenceAMBE {
				silent++
			} else {
				if silent > 0 {
					t.Fatal("a coded frame after the vocoder stopped answering")
				}
				coded++
			}
		case c := <-n.ends:
			if c != h.Call {
				t.Fatalf("ended %d, want %d", c, h.Call)
			}
			ended = true
		case <-time.After(10 * time.Second):
			t.Fatalf("the call did not end: %d coded, %d silent, vocoder %+v", coded, silent, voc.Stats())
		}
	}
	if coded != good || silent == 0 || silent >= vocoder.DownAfter {
		t.Fatalf("%d coded, %d silent: want %d, then fewer than %d", coded, silent, good, vocoder.DownAfter)
	}
	if !m.VocoderDown() {
		t.Fatal("ended with the vocoder up")
	}
	time.Sleep(100 * time.Millisecond)
	m.EndSlotTx()
	nothingOn(t, n.voice, 100*time.Millisecond, "a frame after the end")
	nothingOn(t, n.ends, 0, "a second end")
}

// A vocoder that answers again is found without a transmission (the
// encoder tries it now and then), so the browser may key up again; the next
// transmission is coded.
func TestVocoderDownRecovers(t *testing.T) {
	m, n, voc, srv := md380Slots(t)
	srv.SetDrop(func(uint64) bool { return true })
	ctx := context.Background()
	var pcm [vocoder.PCMSamples]int16
	for range vocoder.DownAfter {
		_, _ = voc.Encode(ctx, &pcm)
	}
	if !m.VocoderDown() {
		t.Fatal("not down")
	}
	srv.SetDrop(nil)
	waitFor(t, "the vocoder back", func() bool { return !m.VocoderDown() })
	m.SendSlot(2, speechFrame())
	m.EndSlotTx()
	h := recvT(t, n.starts, "start")
	if v := recvT(t, n.voice, "voice"); v.Call != h.Call || v.Data[0] != 0xA5 {
		t.Fatalf("frame %+v", v)
	}
	recvT(t, n.ends, "end")
}

// SendSlotTo sends only while the slot is on the target the transmission
// keyed up on: a retune, a private call in place of the group, or an unlink
// since drops the frame and reports false.
func TestSendSlotToFollowsItsTarget(t *testing.T) {
	m, n := startSlotsAMBE(t, fakeAMBE{})
	var f audio.Frame
	f[0] = 9
	dest := mode.Target{ID: "91", Slot: 2}
	if !m.SendSlotTo(2, dest, f) {
		t.Fatal("refused on its own target")
	}
	if h := recvT(t, n.starts, "start"); h.TG != 91 || h.Slot != 2 {
		t.Fatalf("header %+v", h)
	}
	recvT(t, n.voice, "voice")
	m.EndSlotTx()
	recvT(t, n.ends, "end")

	// The other slot's target does not count.
	if m.SendSlotTo(1, dest, f) {
		t.Fatal("sent on TS1 for a TS2 target")
	}
	// Retuned: TS2 on another talkgroup.
	if err := m.Connect(context.Background(), mode.Target{ID: "3101", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	if m.SendSlotTo(2, dest, f) {
		t.Fatal("sent to TG 3101 for a key-up on TG 91")
	}
	// The same number as a private call is not the talkgroup.
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 2, Private: true}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	if m.SendSlotTo(2, dest, f) {
		t.Fatal("sent a private call for a key-up on the group")
	}
	if !m.SendSlotTo(2, mode.Target{ID: "91", Slot: 2, Private: true}, f) {
		t.Fatal("refused the private call keyed up on")
	}
	recvT(t, n.starts, "start")
	m.EndSlotTx()
	recvT(t, n.ends, "end")
	nothingOn(t, n.starts, 50*time.Millisecond, "a header for a refused frame")
}
