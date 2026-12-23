package node

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// tapFake is a mode that decodes for the listeners itself (D-Star on a chip).
type tapFake struct {
	*modetest.Fake
	mu   sync.Mutex
	tap  func(uint64, *audio.Frame)
	want func() bool
}

func (f *tapFake) SetListenTap(tap func(uint64, *audio.Frame), want func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tap, f.want = tap, want
}

// A mode's own decode reaches the browser's Listen, paced, and want follows
// whether anybody listens. There is no analog radio, which would play the mode.
func TestListenTapReachesListeners(t *testing.T) {
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	var fake *tapFake
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioAbsent: true, Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n == mode.DStar {
				fake = &tapFake{Fake: modetest.New(n)}
				return fake, nil
			}
			return modetest.New(n), nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if fake == nil {
		t.Fatal("the mode was not built")
	}
	fake.mu.Lock()
	tap, want := fake.tap, fake.want
	fake.mu.Unlock()
	if tap == nil || want == nil {
		t.Fatal("no listen tap set")
	}
	if want() {
		t.Fatal("want with nobody listening")
	}
	l, ok := e.listen.Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	if !want() {
		t.Fatal("no want with a listener")
	}
	for range 4 {
		var f audio.Frame // the leveler changes the samples
		for i := range f {
			f[i] = int16(1000 * (1 - i%2*2)) // loud enough for the gate
		}
		tap(7, &f)
	}
	for k := range 4 {
		select {
		case lf := <-l.C:
			if lf.Slot != 0 || lf.PCM[159] == 0 {
				t.Fatalf("frame %d: slot %d sample %d", k, lf.Slot, lf.PCM[159])
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("frame %d did not reach the listener", k)
		}
	}
}

// tapSplitEngine is a Split DMR hat engine whose D-Star mode decodes for the
// listeners itself.
func tapSplitEngine(t *testing.T) (*Engine, func() *tapFake) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	mc := &MMDVMConfig{Split: true, RXFreqHz: 441000000, TXFreqHz: 446000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	var mu sync.Mutex
	var fake *tapFake
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station),
		RF: &slotRF{slots: []int{1, 2}}, Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n == mode.DStar {
				mu.Lock()
				defer mu.Unlock()
				fake = &tapFake{Fake: modetest.New(n)}
				return fake, nil
			}
			return modetest.New(n), nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if !e.splitOn() {
		t.Fatal("Split is off")
	}
	return e, func() *tapFake { mu.Lock(); defer mu.Unlock(); return fake }
}

// In Split a D-Star call's Listen audio carries the timeslot D-Star is
// selected on, so it plays on that slot's tile.
func TestListenTapTaggedWithSlot(t *testing.T) {
	for _, slot := range []int{1, 2} {
		e, fakeOf := tapSplitEngine(t)
		l, ok := e.listen.Add()
		if !ok {
			t.Fatal("no listener")
		}
		defer l.Close()
		if err := e.SelectSlot(context.Background(), slot, mode.DStar, &mode.Target{ID: "REF001 A"}); err != nil {
			t.Fatal(err)
		}
		f := fakeOf()
		if f == nil {
			t.Fatal("D-Star was not built")
		}
		f.mu.Lock()
		tap, want := f.tap, f.want
		f.mu.Unlock()
		if tap == nil || !want() {
			t.Fatal("no listen tap, or no want with a listener")
		}
		for range 3 {
			var fr audio.Frame
			for i := range fr {
				fr[i] = int16(1000 * (1 - i%4/2*2))
			}
			tap(uint64(slot), &fr)
		}
		for k := range 3 {
			select {
			case lf := <-l.C:
				// (A hat's Listen is leveled and pre-emphasized: the samples change.)
				if int(lf.Slot) != slot || lf.PCM[159] == 0 {
					t.Fatalf("D-Star on TS%d, frame %d: tag %d sample %d", slot, k, lf.Slot, lf.PCM[159])
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("D-Star on TS%d: frame %d did not reach the listener", slot, k)
			}
		}
		if n := len(f.Recv()); n != 0 {
			t.Fatalf("%d frames in Recv", n)
		}
	}
}

// tapCall plays seconds of a 300 Hz tone at db (dBFS, before the headroom)
// through s as a new call and returns the level of the last second.
func tapCall(s *tapSound, call uint64, db float64, seconds int) float64 {
	var sum float64
	amp := 32768 * math.Sqrt2 * math.Pow(10, (db-mode.ListenHeadroomDb)/20)
	for k := range seconds * 50 {
		var f audio.Frame
		for i := range f {
			f[i] = int16(amp * math.Sin(2*math.Pi*300/8000*float64(k*len(f)+i)))
		}
		s.Process(call, &f, false)
		if k >= (seconds-1)*50 {
			for _, v := range f {
				sum += float64(v) * float64(v) / 32768 / 32768
			}
		}
	}
	return 10 * math.Log10(sum/8000+1e-12)
}

// Callers come out at one level, whoever spoke before, but a very quiet one
// is raised by listenMaxGainDb at most, and noise is silent.
func TestTapSoundLevels(t *testing.T) {
	s := newTapSound()
	for i, c := range []struct{ in, want, tol float64 }{
		{-6, audio.DefaultTargetDb, 1}, {-16, audio.DefaultTargetDb, 1}, {-28, audio.DefaultTargetDb, 1},
		{-40, -40 + listenMaxGainDb, 1}, {-6, audio.DefaultTargetDb, 1},
	} {
		if got := tapCall(s, uint64(i+1), c.in, 3); math.Abs(got-c.want) > c.tol {
			t.Errorf("a call at %v plays at %.1f, want %v", c.in, got, c.want)
		}
	}
	if got := tapCall(s, 99, -56, 2); got > -90 {
		t.Errorf("noise plays at %.1f", got)
	}
}
