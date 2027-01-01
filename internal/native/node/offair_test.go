package node

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// playOnlyFake is a mode the radio only plays, as D-Star is (mode.PlayOnly),
// that decodes under its level (mode.Headroomer) and, with a tap set, for the
// listeners only (mode.ListenTapper).
type playOnlyFake struct {
	*modetest.Fake
	tapped *atomic.Bool
}

func (playOnlyFake) PlayOnly() bool          { return true }
func (playOnlyFake) RecvHeadroomDb() float64 { return mode.ListenHeadroomDb }
func (f playOnlyFake) SetListenTap(tap func(uint64, *audio.Frame), _ func() bool) {
	f.tapped.Store(tap != nil)
}

// playOnlyRig is a rig whose D-Star mode is a playOnlyFake, and whether it
// got a listen tap. set changes the config and the options.
func playOnlyRig(t *testing.T, set ...func(*Config, *Options)) (*rig, *atomic.Bool) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	g := &rig{t: t, r: radio.NewFake(), now: t0, fakes: map[string]*modetest.Fake{}}
	tapped := new(atomic.Bool)
	o := Options{Radio: g.r, Now: g.clock,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			f := modetest.New(n)
			g.fakes[n] = f
			if n == mode.DStar {
				return playOnlyFake{f, tapped}, nil
			}
			return f, nil
		}}
	for _, f := range set {
		f(cfg, &o)
	}
	e, err := New(cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	g.e = e
	return g, tapped
}

// An analog radio plays D-Star like the other modes: a reflector call keys the
// transmitter and goes out, Listen hears it from there (no tap), and the test
// tone waits for it. The radio's receiver does not reach the reflector, nor
// does the node answer it.
func TestPlayOnlyModeOnAnalogRadio(t *testing.T) {
	g, tapped := playOnlyRig(t)
	if tapped.Load() {
		t.Fatal("a listen tap on a node with an analog radio: the radio gets nothing to play")
	}
	g.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
	ds := g.fake(mode.DStar)
	ds.Key("N1CALL", frame(1000), frame(1000), frame(1000), frame(1000))
	if err := g.e.TestTone(time.Second); !errors.Is(err, ErrToneTalking) {
		t.Fatalf("test tone during a D-Star call: %v", err)
	}
	g.step(25)
	if n := keyings(g.r.PTTLog()); n != 1 || !g.r.PTT() {
		t.Fatalf("a D-Star call keyed the analog transmitter %d times (keyed %v)", n, g.r.PTT())
	}
	loud := 0
	for _, f := range g.r.Played() {
		if f[80] != 0 {
			loud++
		}
	}
	// The call has no end mark yet, so three frames of fade follow its four.
	if loud != 4+3 {
		t.Fatalf("%d frames of a D-Star call of 4 played on the analog radio", loud)
	}
	ds.Unkey()
	g.step(200)
	if g.r.PTT() {
		t.Fatal("still keyed after the call")
	}
	keyed := keyings(g.r.PTTLog())
	g.r.SetCarrier(true)
	for range 100 {
		g.r.Inject(frame(5000))
		g.step(1)
		if st := g.e.Status().Radio; st.RxActive || st.RxNotLinked {
			t.Fatalf("the analog receiver shows on the tile with D-Star active")
		}
	}
	g.r.SetCarrier(false)
	g.step(100)
	if n := len(ds.Sent()); n != 0 {
		t.Fatalf("%d frames of the analog receiver went to the reflector", n)
	}
	if _, _, _, ends := ds.Counts(); ends != 0 {
		t.Fatalf("the analog receiver ended %d D-Star transmissions", ends)
	}
	if n := keyings(g.r.PTTLog()); n != keyed {
		t.Fatalf("the node transmitted %d times after a transmission into it", n-keyed)
	}
}

// A mode that decodes under its level goes out at the level of the others,
// a loud call and a quiet one, with the AGC; without it, at the level it has.
func TestPlayOnlyModeLevels(t *testing.T) {
	for _, agc := range []bool{true, false} {
		for _, flat := range []bool{false, true} {
			for _, in := range []float64{-10, -20, -35} {
				g, _ := playOnlyRig(t, func(c *Config, _ *Options) {
					c.Station.Advanced.ModeAGC, c.Station.Advanced.FlatAudio = &agc, &flat
				})
				g.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
				ds := g.fake(mode.DStar)
				amp := 32768 * math.Sqrt2 * math.Pow(10, (in-mode.ListenHeadroomDb)/20)
				tone := func(k int) (f audio.Frame) {
					for i := range f {
						f[i] = int16(amp * math.Sin(2*math.Pi*1000/8000*float64(k*len(f)+i)))
					}
					return f
				}
				ds.Key("N1CALL", tone(0), tone(1), tone(2))
				g.step(1)
				for k := 3; k < 150; k++ {
					ds.Deliver(tone(k))
					g.step(1)
				}
				var sum float64
				played := g.r.Played()
				for _, f := range played[len(played)-25:] {
					for _, v := range f {
						sum += float64(v) * float64(v) / 32768 / 32768
					}
				}
				got := 10 * math.Log10(sum/(25*audio.FrameSamples)+1e-12)
				want := in
				if agc {
					want = TargetToRadioDb
				} else if flat {
					continue // the pre-emphasis changes the level
				}
				if math.Abs(got-want) > 1 {
					t.Errorf("AGC %v, flat audio %v: a call at %v plays at %.1f, want %v", agc, flat, in, got, want)
				}
			}
		}
	}
}

// With no analog radio (none at all, or an MMDVM hat of another mode, even if
// its frames got to Recv) a D-Star call is for Listen alone: a tap is set, and
// nothing keys or plays.
func TestPlayOnlyModeWithoutAnalogRadio(t *testing.T) {
	hat := func(c *Config, o *Options) {
		mc := &MMDVMConfig{RXFreqHz: 441000000, TXFreqHz: 446000000}
		c.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
		iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
		o.RadioInfo = radio.Info{Interface: iface, Present: true}
		o.Modem, o.ModemConfig, o.RF = &testModem{st: radio.ModemStatus{Open: true}}, mc.ResolvedFor(c.Station), &slotRF{slots: []int{1, 2}}
	}
	for name, set := range map[string]func(*Config, *Options){
		"DMR hat":  hat,
		"no radio": func(_ *Config, o *Options) { o.RadioAbsent = true },
	} {
		t.Run(name, func(t *testing.T) {
			g, tapped := playOnlyRig(t, set)
			if !tapped.Load() {
				t.Fatal("no listen tap")
			}
			g.sel(mode.DStar, &mode.Target{ID: "REF001 A"})
			g.fake(mode.DStar).Key("N1CALL", frame(1000), frame(1000), frame(1000), frame(1000))
			g.step(25)
			if n := keyings(g.r.PTTLog()); n != 0 || g.r.PTT() || len(g.r.Played()) != 0 {
				t.Fatalf("a D-Star call keyed %d times and played %d frames", n, len(g.r.Played()))
			}
		})
	}
}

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

// In Split, while the chip is pinned to the other timeslot, the browser's
// push-to-talk on a mode coding on the chip is refused (pinned), not sent as
// silence; it is not refused once the pin is released. Looking does not take
// the pin.
func TestWebTxChipPinnedAway(t *testing.T) {
	e, _ := chipPTTRig(t)
	if err := chipDecode(e, 1); err != nil {
		t.Fatal(err)
	}
	o := NewWebOwner()
	// D-Star is not refused: the software vocoder codes it then.
	if st := e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("D-Star with the chip pinned to TS1: %+v", st)
	}
	e.WebUnkey(o)
	e.mu.Lock()
	e.active.name = mode.BM
	e.mu.Unlock()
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

// Push-to-talk on the timeslot that has no vocoder is refused at once, and
// allowed on the other one.
func TestWebTxSlotWithoutVocoder(t *testing.T) {
	e, _ := chipPTTRig(t)
	e.mu.Lock()
	e.active.name = mode.BM
	e.mu.Unlock()
	setAdv(e, func(a *Advanced) { a.Vocoder2 = VocoderNone })
	o := NewWebOwner()
	wantWeb(t, e.WebKey(o, 2), WebDenied, WebWhyVocoder)
	// TS1's client is a new one, and the leveler may have been looking for the
	// vocoder that TS2 had.
	for end := time.Now().Add(5 * time.Second); (chipDecode(e, 1) != nil || e.hatLvl.vocMissing.Load()) && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if st := e.WebKey(o, 1); st.PTT != WebTX {
		t.Fatalf("TS1: %+v", st)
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
	done := make(chan struct{})
	go func() {
		defer close(done)
		for fr := range c.q {
			pcm := [vocoder.PCMSamples]int16(fr)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			if _, err := ambe.Encode(ctx, &pcm); errors.Is(err, vocoder.ErrPinned) || errors.Is(err, vocoder.ErrUnsupported) {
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
	in.name, in.env.AMBE = mode.BM, modeAMBE{e, mode.BM} // D-Star would go on in software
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
