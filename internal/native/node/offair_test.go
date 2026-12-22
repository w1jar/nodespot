package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// offAirFake is a mode off the analog radio's path, as D-Star is
// (mode.OffAir), that can code the browser's audio only when canCode is set
// (D-Star with an AMBE-3000 chip).
type offAirFake struct {
	*modetest.Fake
	canCode bool
}

func (offAirFake) OffAir() bool    { return true }
func (f offAirFake) CanCode() bool { return f.canCode }

// offAirRig is an analog rig whose D-Star mode is an offAirFake.
func offAirRig(t *testing.T, canCode bool) *rig {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	g := &rig{t: t, r: radio.NewFake(), now: t0, fakes: map[string]*modetest.Fake{}}
	e, err := New(cfg, Options{Radio: g.r, Now: g.clock,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			f := modetest.New(n)
			g.fakes[n] = f
			if n == mode.DStar {
				return offAirFake{Fake: f, canCode: canCode}, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	g.e = e
	return g
}

// D-Star is never on the analog radio: a reflector call neither keys the
// transmitter nor plays, and the radio's receiver does not reach the
// reflector, with a chip or without one. The test tone is not held back by
// a D-Star call, which the radio does not carry.
func TestOffAirModeNotOnAnalogRadio(t *testing.T) {
	for _, chip := range []bool{true, false} {
		g := offAirRig(t, chip)
		g.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
		ds := g.fake(mode.DStar)
		ds.Key("N1CALL", frame(1000), frame(1000), frame(1000), frame(1000))
		g.step(25)
		if n := keyings(g.r.PTTLog()); n != 0 || g.r.PTT() {
			t.Fatalf("chip %v: a D-Star call keyed the analog transmitter %d times", chip, n)
		}
		if n := len(g.r.Played()); n != 0 {
			t.Fatalf("chip %v: %d frames of a D-Star call played on the analog radio", chip, n)
		}
		if err := g.e.TestTone(time.Second); err != nil {
			t.Fatalf("chip %v: test tone during a D-Star call: %v", chip, err)
		}
		g.e.StopTestTone()
		ds.Unkey()
		g.step(5)
		g.r.SetCarrier(true)
		for range 10 {
			g.r.Inject(frame(500))
			g.step(1)
			if st := g.e.Status().Radio; st.RxActive || st.RxNotLinked {
				t.Fatalf("chip %v: the analog receiver shows on the tile with D-Star active", chip)
			}
		}
		g.r.SetCarrier(false)
		g.step(2)
		if n := len(ds.Sent()); n != 0 {
			t.Fatalf("chip %v: %d frames of the analog receiver went to the reflector", chip, n)
		}
		if _, _, _, ends := ds.Counts(); ends != 0 {
			t.Fatalf("chip %v: the analog receiver ended %d D-Star transmissions", chip, ends)
		}
		if g.e.Status().Radio.RxActive {
			t.Fatalf("chip %v: the analog receiver shows as D-Star's", chip)
		}
	}
}

// Without a chip D-Star cannot code the browser's audio: push-to-talk is
// refused (vocoder) rather than showing a transmission that sends nothing.
func TestWebTxDStarNoChip(t *testing.T) {
	g := offAirRig(t, false)
	g.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
	wantWeb(t, g.e.WebKey(NewWebOwner(), 0), WebDenied, WebWhyVocoder)
	g2 := offAirRig(t, true)
	g2.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
	o := NewWebOwner()
	if st := g2.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("D-Star with a chip: %+v", st)
	}
	g2.e.WebUnkey(o)
}

// In Split, while the chip is pinned to the other timeslot, the browser's
// push-to-talk on a mode coding on the chip is refused (pinned), not sent as
// silence; it is not refused once the pin is released. Looking does not take
// the pin.
// chipPTTRig is a Split DMR hat with the chip, TGIF on TS1 and D-Star on
// TS2, the leveler seeing the chip.
func chipPTTRig(t *testing.T) (*Engine, *emu.Chip) {
	t.Helper()
	e, chip := chipEngine(t)
	ctx := context.Background()
	// The leveler probed the vocoder before the chip was set: probe again.
	e.hatLvl.reprobe()
	waitFor(t, func() bool { return !e.hatLvl.vocMissing.Load() })
	e.mu.Lock()
	c := e.cfg
	e.mu.Unlock()
	mk := func(n string) *instance {
		f := modetest.New(n)
		if err := f.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := f.Connect(ctx, mode.Target{ID: "REF001 A"}); err != nil {
			t.Fatal(err)
		}
		return &instance{name: n, m: f, env: e.envFor(c, n)}
	}
	ts1, ts2 := mk(mode.TGIF), mk(mode.DStar)
	e.mu.Lock()
	e.active1, e.active = ts1, ts2
	e.mu.Unlock()
	t.Cleanup(func() { e.mu.Lock(); e.active, e.active1 = nil, nil; e.mu.Unlock() })
	return e, chip
}

func TestWebTxChipPinnedAway(t *testing.T) {
	e, _ := chipPTTRig(t)
	if err := chipDecode(e, 1); err != nil {
		t.Fatal(err)
	}
	o := NewWebOwner()
	wantWeb(t, e.WebKey(o, 2), WebDenied, WebWhyPinned)
	if e.Status().Vocoder.PinnedSlot != 1 {
		t.Fatal("the refused push-to-talk moved the pin")
	}
	// TS1's own mode is not held back by its own pin.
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

// chipCoder is a fake mode that codes the browser's audio on the chip the
// way dv.Mode does: off the engine's lock (the encoder goroutine), through
// the mode's own vocoder (modeAMBE, under the pin), and a refused frame
// (pinned, a rate the chip does not code) is reported by TxRefused.
type chipCoder struct {
	*modetest.Fake
	q chan audio.Frame
}

func newChipCoder(t *testing.T, f *modetest.Fake, ambe vocoder.AMBE) chipCoder {
	c := chipCoder{Fake: f, q: make(chan audio.Frame, 64)}
	ds := ambe.(vocoder.DStar)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for fr := range c.q {
			pcm := [vocoder.PCMSamples]int16(fr)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			if _, err := ds.EncodeDStar(ctx, &pcm); errors.Is(err, vocoder.ErrPinned) || errors.Is(err, vocoder.ErrUnsupported) {
				f.RefuseTx(err)
			}
			cancel()
		}
	}()
	t.Cleanup(func() { close(c.q); <-done })
	return c
}

func (c chipCoder) Send(fr audio.Frame) {
	c.Fake.Send(fr)
	c.q <- fr
}

// TS2's push-to-talk is let through while the chip is free, then TS1 takes
// the chip before TS2's first frame is coded: the browser is told (pinned)
// and its transmission ends, rather than showing a transmission that sends
// nothing. No frame of TS2 reached the chip, and TS1 keeps it.
func TestWebTxChipTakenAfterKeyUp(t *testing.T) {
	e, chip := chipPTTRig(t)
	e.mu.Lock()
	in := e.active
	f := in.m.(*modetest.Fake)
	in.m = newChipCoder(t, f, in.env.AMBE)
	e.mu.Unlock()
	o := NewWebOwner()
	if st := e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("TS2 with the chip free: %+v", st)
	}
	if err := chipDecode(e, 1); err != nil { // TS1 takes the chip
		t.Fatal(err)
	}
	encodes := chip.Encodes.Load()
	now := time.Now()
	var st WebState
	for i := 0; i < 100 && st.PTT != WebEnded; i++ {
		e.WebFrame(o, 2, frame(1234))
		now = now.Add(audio.FrameDuration)
		e.Step(now)
		if s := lastWeb(o); s.PTT != "" {
			st = s
		}
		time.Sleep(2 * time.Millisecond) // the encoder's turn
	}
	wantWeb(t, st, WebEnded, WebWhyPinned)
	e.mu.Lock()
	owner := e.web.owner
	e.mu.Unlock()
	if owner != nil {
		t.Fatal("the browser transmission is still on")
	}
	if _, _, _, ends := f.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
	if n := chip.Encodes.Load() - encodes; n != 0 {
		t.Fatalf("%d frames of TS2 reached the chip", n)
	}
	if p := e.Status().Vocoder.PinnedSlot; p != 1 {
		t.Fatalf("pinned to TS%d", p)
	}
	// The next key-up is refused before it starts.
	wantWeb(t, e.WebKey(o, 2), WebDenied, WebWhyPinned)
}

// TestWebTxChipBack: a chip that went down and came back is found again
// when push-to-talk is the only use of it (no call codes a frame), and the
// push-to-talk refused meanwhile ("vocoder") is allowed again.
func TestWebTxChipBack(t *testing.T) {
	e, chip := chipPTTRig(t)
	hw := e.hwOf()
	chip.Silent.Store(true)
	waitFor(t, func() bool {
		_ = chipDecode(e, 1)
		return hw.Stats().Down
	})
	e.hatLvl.reprobe()
	waitFor(t, e.hatLvl.vocMissing.Load)
	o := NewWebOwner()
	wantWeb(t, e.WebKey(o, 1), WebDenied, WebWhyVocoder)
	resets := chip.Resets.Load()
	chip.Silent.Store(false)
	// Push-to-talk tries, 1.2 s apart, as a person would.
	var st WebState
	for i := 0; i < 6; i++ {
		time.Sleep(1200 * time.Millisecond)
		if st = e.WebKey(o, 1); st.PTT == WebTX {
			break
		}
	}
	if st.PTT != WebTX {
		t.Fatalf("push-to-talk after the chip came back: %+v (resets %d -> %d, %+v)", st, resets, chip.Resets.Load(), hw.Stats())
	}
	e.WebUnkey(o)
	if chip.Resets.Load() <= resets {
		t.Fatal("the chip was not reset again")
	}
}
