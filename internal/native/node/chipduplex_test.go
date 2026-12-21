package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// On a duplex hat in Duplex, BrandMeister keeps a talkgroup on each slot
// (dv.Mode.PerSlot) and the browser talks on a slot's tile. Its audio codes
// on the chip under the pin of that slot, like the radio's calls on it: it
// is refused while the other slot holds the chip, and holds it for its own
// slot once free.

// chipDuplexRig is a duplex hat in Duplex with the chip, and BrandMeister on
// both slots: TG 3100 on TS1, TG 91 on TS2.
func chipDuplexRig(t *testing.T) (*Engine, *emu.Chip, *instance) {
	t.Helper()
	e, chip := chipEngineOn(t, false)
	if !e.duplexHat() || e.splitOn() {
		t.Fatal("not a duplex hat in Duplex")
	}
	// The leveler probed the vocoder before the chip was set: probe again.
	e.hatLvl.reprobe()
	waitFor(t, func() bool { return !e.hatLvl.vocMissing.Load() })
	ctx := context.Background()
	f := modetest.New(mode.BM)
	if err := f.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.Connect(ctx, mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	d := &webDV{frameFake: &frameFake{Fake: f, ch: make(chan mode.FrameEvent, 4)},
		slots: map[int]mode.Target{1: {ID: "3100"}, 2: {ID: "91"}}}
	d.per.Store(true)
	e.mu.Lock()
	in := &instance{name: mode.BM, m: d, env: e.envFor(e.cfg, mode.BM)}
	e.active = in
	e.mu.Unlock()
	t.Cleanup(func() { e.mu.Lock(); e.active = nil; e.mu.Unlock() })
	if _, ok := in.env.AMBE.(modeAMBE); !ok {
		t.Fatalf("the mode's vocoder is %T, want the chip under the pin", in.env.AMBE)
	}
	return e, chip, in
}

// While a call on TS1 holds the chip, the browser's push-to-talk on TS2 is
// refused (pinned) and does not move the pin; TS1's tile is not held back by
// its own pin, and TS2 talks once the pin is released.
func TestWebTxDuplexChipPinnedAway(t *testing.T) {
	e, _, _ := chipDuplexRig(t)
	if err := chipDecode(e, 1); err != nil {
		t.Fatal(err)
	}
	o := NewWebOwner()
	wantWeb(t, e.WebKey(o, 2), WebDenied, WebWhyPinned)
	if e.Status().Vocoder.PinnedSlot != 1 {
		t.Fatal("the refused push-to-talk moved the pin")
	}
	if st := e.WebKey(o, 1); st.PTT != WebTX {
		t.Fatalf("TS1 with the chip pinned to TS1: %+v", st)
	}
	e.WebUnkey(o)
	e.ReleaseVocoder()
	if st := e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("TS2 after Release: %+v", st)
	}
	e.WebUnkey(o)
}

// The mode's coding of a call on a slot (vocoder.WithSlot, as dv.Mode codes
// a per-slot call) takes that slot's pin: refused with silence while the
// other slot holds the chip, without reaching it; once free it pins the chip
// to its slot, and the other slot's radio calls wait. A frame coded for no
// slot codes as before, without the pin.
func TestAMBEChipDuplexCallTakesItsSlotsPin(t *testing.T) {
	e, chip, in := chipDuplexRig(t)
	ambe := in.env.AMBE
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pinned := func() int { e.ambeMu.Lock(); defer e.ambeMu.Unlock(); return e.pin.slot }
	var pcm [vocoder.PCMSamples]int16
	if err := chipDecode(e, 1); err != nil { // a radio call on TS1 holds the chip
		t.Fatal(err)
	}
	before := chip.Encodes.Load()
	if f, err := ambe.Encode(vocoder.WithSlot(ctx, 2), &pcm); !errors.Is(err, vocoder.ErrPinned) || f != vocoder.SilenceAMBE {
		t.Fatalf("TS2 call coded while the chip is pinned to TS1: %v", err)
	}
	if chip.Encodes.Load() != before {
		t.Fatal("a pinned-out frame reached the chip")
	}
	if pinned() != 1 {
		t.Fatal("the refused frame moved the pin")
	}
	if _, err := ambe.Encode(vocoder.WithSlot(ctx, 1), &pcm); err != nil {
		t.Fatalf("TS1 call: %v", err)
	}
	if _, err := ambe.Encode(ctx, &pcm); err != nil {
		t.Fatalf("a frame for no slot: %v", err)
	}
	if pinned() != 1 {
		t.Fatal("a frame for no slot moved the pin")
	}
	e.ReleaseVocoder()
	if _, err := ambe.Encode(vocoder.WithSlot(ctx, 2), &pcm); err != nil {
		t.Fatalf("TS2 call after Release: %v", err)
	}
	if pinned() != 2 {
		t.Fatal("the TS2 call did not take the pin")
	}
	if err := chipDecode(e, 1); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("TS1 radio call while the browser's TS2 call holds the chip: %v", err)
	}
}

// The pin's wrappers tell a frame the chip coded from silence in its place
// (vocoder.EncodeChecked): a frame pinned out is not coded and never reaches
// the chip, and nor is one the chip did not answer in time, which Encode
// returns as silence with no error.
func TestAMBEChipEncodeChecked(t *testing.T) {
	e, chip, in := chipDuplexRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var pcm [vocoder.PCMSamples]int16
	if err := chipDecode(e, 1); err != nil { // a radio call on TS1 holds the chip
		t.Fatal(err)
	}
	before := chip.Encodes.Load()
	for name, a := range map[string]vocoder.AMBE{"the mode's": in.env.AMBE, "TS2's": e.vocoderFor(2)} {
		if _, ok := a.(vocoder.CheckedAMBE); !ok {
			t.Fatalf("%s vocoder %T is not checked", name, a)
		}
		f, coded, err := vocoder.EncodeChecked(vocoder.WithSlot(ctx, 2), a, &pcm)
		if coded || !errors.Is(err, vocoder.ErrPinned) || f != vocoder.SilenceAMBE {
			t.Fatalf("%s TS2 frame while pinned to TS1: %v %v", name, coded, err)
		}
	}
	if chip.Encodes.Load() != before {
		t.Fatal("a pinned-out frame reached the chip")
	}
	ts1 := e.vocoderFor(1)
	if _, coded, err := vocoder.EncodeChecked(ctx, ts1, &pcm); !coded || err != nil {
		t.Fatalf("TS1 frame: %v %v", coded, err)
	}
	chip.Silent.Store(true)
	f, coded, err := vocoder.EncodeChecked(ctx, ts1, &pcm)
	if coded || !errors.Is(err, vocoder.ErrTimeout) || f != vocoder.SilenceAMBE {
		t.Fatalf("TS1 frame the chip did not answer: %v %v", coded, err)
	}
	if f, err := ts1.Encode(ctx, &pcm); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("Encode of a frame the chip did not answer: %x %v", f, err)
	}
}
