package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/prompts"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// overRF is a one-slot hat endpoint whose radio's transmissions the test sets.
type overRF struct {
	slotRF
	omu  sync.Mutex
	st   rf.SlotStatus
	busy bool
	anns []rf.Announcement
	asks int
}

func (r *overRF) Status() []rf.SlotStatus {
	r.omu.Lock()
	defer r.omu.Unlock()
	return []rf.SlotStatus{r.st}
}

func (r *overRF) Announce(_ context.Context, a rf.Announcement) error {
	r.omu.Lock()
	defer r.omu.Unlock()
	r.asks++
	if r.busy {
		return rf.ErrNoticeBusy
	}
	r.anns = append(r.anns, a)
	return nil
}

func (r *overRF) set(busy bool) { r.omu.Lock(); r.busy = busy; r.omu.Unlock() }

func (r *overRF) counts() (anns, asks int) {
	r.omu.Lock()
	defer r.omu.Unlock()
	return len(r.anns), r.asks
}

type overRig struct {
	*Engine
	t    *testing.T
	rf   *overRF
	log  *tokenLog
	fake *modetest.Fake
	now  time.Time
}

func newOverRig(t *testing.T, hat string, set func(*Config)) *overRig {
	t.Helper()
	cfg := quietConfig()
	cfg.Station.Callsign = "N0CALL"
	cfg.DialPlan = mode.DialPlan{}
	if set != nil {
		set(cfg)
	}
	mc := &MMDVMConfig{RXFreqHz: 441000000, HatMode: hat, ExperimentalModes: true}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	g := &overRig{t: t, rf: &overRF{slotRF: slotRF{slots: []int{2}}}, log: &tokenLog{}, now: time.Now()}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: g.rf, Now: time.Now, AMBE: numberAMBE{},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.AllStar {
				g.fake = f
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	g.Engine = e
	e.annTokens = func(w []string) {
		g.log.mu.Lock()
		g.log.got = append(g.log.got, w)
		g.log.mu.Unlock()
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if err := e.Select(context.Background(), mode.AllStar, nil); err != nil {
		t.Fatal(err)
	}
	return g
}

// step puts the radio's transmission o in the endpoint's status and steps.
func (g *overRig) step(o rf.Over) {
	g.rf.omu.Lock()
	g.rf.st = rf.SlotStatus{Slot: 2, State: rf.StateHang, Mode: mode.AllStar, Over: o}
	if o.On {
		g.rf.st.State = rf.StateRF
	}
	g.rf.omu.Unlock()
	g.stepHat(g.now)
}

// over is transmission n that goes nowhere, for talk.
func (g *overRig) over(n uint64, talk time.Duration) {
	g.step(rf.Over{N: n, On: true, Unlinked: true})
	g.now = g.now.Add(talk)
	g.step(rf.Over{N: n, Unlinked: true, Talk: talk})
}

func (g *overRig) waitAnns(n int) {
	g.t.Helper()
	for i := 0; i < 600; i++ {
		if got, _ := g.rf.counts(); got >= n {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if got, _ := g.rf.counts(); got != n {
		g.t.Fatalf("%d announcements, want %d", got, n)
	}
}

func TestNotLinkedHat(t *testing.T) {
	g := newOverRig(t, HatYSF, nil)
	ch, stop := g.Subscribe()
	defer stop()
	g.step(rf.Over{N: 1, On: true, Unlinked: true})
	wantEvents(t, "keyed", hatEvents(ch), "cos on", "notlinked on", "rx on")
	if st := g.Status().Radio; !st.RxActive || !st.RxNotLinked {
		t.Fatalf("keyed: %+v", st)
	}
	g.waitAnns(0)
	g.step(rf.Over{N: 1, Unlinked: true, Talk: 2 * time.Second})
	wantEvents(t, "unkeyed", hatEvents(ch), "cos off", "rx off", "notlinked off")
	if st := g.Status().Radio; st.RxActive || st.RxNotLinked {
		t.Fatalf("unkeyed: %+v", st)
	}
	for range 5 {
		g.stepHat(g.now)
	}
	g.waitAnns(1)
	if got := g.log.all(); len(got) != 1 || got[0][0] != prompts.WordNotLinked {
		t.Errorf("said %v", got)
	}
	a := g.rf.anns[0]
	if want := announceLeadIn + len(prompts.Compose(prompts.WordNotLinked)); a.Call != "NOT LINKED" || a.Slot != 2 || len(a.Frames) != want {
		t.Errorf("call %q slot %d, %d frames, want %d", a.Call, a.Slot, len(a.Frames), want)
	}
}

func TestNotLinkedHatStaysQuiet(t *testing.T) {
	const long = 2 * time.Second
	for _, c := range []struct {
		name string
		hat  string
		set  func(*Config)
		o    rf.Over
		tile bool
	}{
		{"short", HatYSF, nil, rf.Over{Unlinked: true, Talk: 900 * time.Millisecond}, true},
		{"sent", HatYSF, nil, rf.Over{Sent: true, Talk: long}, false},
		{"not for the network", HatYSF, nil, rf.Over{Talk: long}, false},
		{"announcements off", HatYSF, func(c *Config) { c.DialPlan.Announce = off() }, rf.Over{Unlinked: true, Talk: long}, true},
		{"NXDN hat", HatNXDN, nil, rf.Over{Unlinked: true, Talk: long}, false},
		{"P25 hat", HatP25, nil, rf.Over{Unlinked: true, Talk: long}, false},
		{"DMR hat", HatDMR, nil, rf.Over{Unlinked: true, Talk: long}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newOverRig(t, c.hat, c.set)
			time.Sleep(50 * time.Millisecond) // a DMR hat says the mode's name
			had, _ := g.rf.counts()
			c.o.N, c.o.On = 1, true
			g.step(c.o)
			if got := g.Status().Radio.RxNotLinked; got != c.tile {
				t.Errorf("tile %v, want %v", got, c.tile)
			}
			c.o.On = false
			g.step(c.o)
			g.waitAnns(had)
		})
	}
}

// Said three times in a row, again after a transmission that was sent or a
// quiet minute.
func TestNotLinkedHatLimit(t *testing.T) {
	g := newOverRig(t, HatYSF, nil)
	n := uint64(0)
	said := func(times, want int) {
		t.Helper()
		for range times {
			n++
			g.over(n, 2*time.Second)
			if got, _ := g.rf.counts(); got < want {
				g.waitAnns(got + 1)
			}
		}
		g.waitAnns(want)
	}
	said(5, 3)
	n++
	g.step(rf.Over{N: n, On: true, Sent: true})
	g.step(rf.Over{N: n, Sent: true, Talk: time.Second})
	said(4, 6)
	g.now = g.now.Add(notLinkedQuiet)
	said(1, 7)
}

// While it waits for the slot it is dropped when the radio transmits again
// (perhaps a Wires-X command that links something) or something is linked.
func TestNotLinkedHatDropped(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(*overRig)
		want int
	}{
		{"nothing", func(*overRig) {}, 1},
		{"transmits again", func(g *overRig) { g.step(rf.Over{N: 2, On: true}); g.step(rf.Over{N: 2}) }, 0},
		{"linked", func(g *overRig) {
			if err := g.fake.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
				g.t.Fatal(err)
			}
		}, 0},
		{"other mode", func(g *overRig) {
			if err := g.Select(context.Background(), mode.EchoLink, nil); err != nil {
				g.t.Fatal(err)
			}
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newOverRig(t, HatYSF, nil)
			g.rf.set(true)
			g.over(1, 2*time.Second)
			for i := 0; i < 600; i++ {
				if _, asks := g.rf.counts(); asks > 0 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			c.do(g)
			g.rf.set(false)
			g.waitAnns(c.want)
		})
	}
}
