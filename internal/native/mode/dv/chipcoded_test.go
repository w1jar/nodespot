package dv

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

// chipSlots is startSlotsAMBE on the AMBE-3000 chip's client, talking to the
// chip emulator over UDP as to an AMBEserver (no hardware, nothing leaves
// the machine). The chip is up when it returns.
func chipSlots(t *testing.T) (*Mode, *slotNet, *ambe3000.Client, *emu.Chip) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	voc := ambe3000.New(ambe3000.Config{Server: pc.LocalAddr().String(), Timeout: 50 * time.Millisecond})
	t.Cleanup(func() { voc.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := voc.WaitReady(ctx); err != nil {
		t.Fatal("chip not ready:", err)
	}
	m, n := startSlotsAMBE(t, voc)
	return m, n, voc, chip
}

// A chip that stops answering (its Encode: silence and no error on a
// timeout) starts no transmission: no header and no silent frames go to the
// network.
func TestChipTimeoutsStartNoTransmission(t *testing.T) {
	m, n, voc, chip := chipSlots(t)
	chip.Silent.Store(true)
	f := speechFrame()
	for range 10 {
		m.SendSlot(2, f)
		time.Sleep(10 * time.Millisecond)
	}
	waitFor(t, "the frames tried", func() bool { return voc.Stats().Timeouts >= 3 })
	m.EndSlotTx()
	nothingOn(t, n.starts, 200*time.Millisecond, "a header with a chip that did not answer")
	nothingOn(t, n.voice, 0, "a frame with a chip that did not answer")
	nothingOn(t, n.ends, 0, "the end of a call that never started")
}

// A chip that answers starts the transmission with the frame it coded.
func TestChipCodedStartsTransmission(t *testing.T) {
	m, n, _, _ := chipSlots(t)
	m.SendSlot(2, speechFrame())
	m.EndSlotTx()
	h := recvT(t, n.starts, "start")
	if v := recvT(t, n.voice, "voice"); v.Call != h.Call || [vocoder.AMBEBytes]byte(v.Data) == vocoder.SilenceAMBE {
		t.Fatalf("frame %+v", v)
	}
	recvT(t, n.ends, "end")
}

// probedAMBE is a vocoder that is down and counts the frames it is given.
type probedAMBE struct{ frames atomic.Int32 }

func (d *probedAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	d.frames.Add(1)
	return vocoder.SilenceAMBE, nil
}

func (d *probedAMBE) Decode(context.Context, [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	return [vocoder.PCMSamples]int16{}, vocoder.ErrTimeout
}

func (d *probedAMBE) Stats() vocoder.Stats { return vocoder.Stats{Down: true} }

// selfProbedAMBE is probedAMBE that finds out by itself when it is back, as the
// AMBE-3000 chip's client does (vocoder.SelfRecovering).
type selfProbedAMBE struct{ *probedAMBE }

func (selfProbedAMBE) RecoversItself() {}

// While nothing is transmitted the encoder tries a down software vocoder
// with a frame now and then, so it is found when it answers again; it
// leaves a vocoder that recovers by itself (the chip) alone: a frame would
// take the chip's timeslot pin in Split.
func TestVocoderProbeSkipsSelfRecovering(t *testing.T) {
	plain := &probedAMBE{}
	self := selfProbedAMBE{&probedAMBE{}}
	startSlotsAMBE(t, plain)
	startSlotsAMBE(t, self)
	time.Sleep(vocoderProbe + 500*time.Millisecond)
	if plain.frames.Load() == 0 {
		t.Fatal("a down software vocoder was not tried")
	}
	if n := self.frames.Load(); n != 0 {
		t.Fatalf("a vocoder that recovers by itself was given %d frames", n)
	}
}
