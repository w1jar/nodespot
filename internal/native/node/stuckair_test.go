package node

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// slowStart is a mode whose Start runs hook first, as one that takes its time
// to start: no mode is active meanwhile.
type slowStart struct {
	*modetest.Fake
	hook func()
}

func (m slowStart) Start(ctx context.Context) error {
	m.hook()
	return m.Fake.Start(ctx)
}

// mutable is a mode that stays in the background (mode.Muter).
type mutable struct{ *modetest.Fake }

func (mutable) SetMuted(bool) {}

// handled waits until the engine has handled every event of f.
func handled(t *testing.T, f *modetest.Fake) {
	t.Helper()
	waitFor(t, func() bool { return len(f.Events()) == 0 })
	time.Sleep(5 * time.Millisecond) // the last one is off the channel, and handled now
}

// The transmitter unkeys while the node switches modes and none is active. A
// network call that was on the air is over: back on its mode, the tile must
// not show it as transmitting.
func TestSwitchDuringCallEndsItOnTheAir(t *testing.T) {
	for _, c := range []struct {
		name string
		drop bool // disconnect (the tile's X) before the switch
		bg   bool // the mode stays in the background
	}{
		{"switch", false, false},
		{"disconnect and switch", true, false},
		{"to the background", false, true},
		{"disconnect and to the background", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var g *rig
			unkeyed := false
			g = newRig(t, quietConfig(), func(o *Options) {
				build := o.Build
				o.Build = func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
					m, err := build(n, env, s)
					f := m.(*modetest.Fake)
					if n == mode.EchoLink {
						return slowStart{f, func() {
							handled(t, g.fakes[mode.BM])
							g.run(10 * time.Second)
							unkeyed = !g.r.PTT()
						}}, err
					}
					if c.bg {
						return mutable{f}, err
					}
					return m, err
				}
			})
			g.e.running.Store(true) // as in Run: the radio's PTT decides what is on the air
			tg := &mode.Target{ID: "91"}
			g.sel(mode.BM, tg)
			g.fake(mode.BM).Key("N1CALL", frame(1000), frame(1000), frame(1000), frame(1000))
			handled(t, g.fake(mode.BM)) // before its few frames have played
			waitFor(t, func() bool {
				g.step(1)
				st := g.e.Status().Mode
				return g.r.PTT() && st != nil && st.Talker != nil
			})
			if c.drop {
				if err := g.e.Disconnect(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			g.sel(mode.EchoLink, &mode.Target{ID: "1"})
			if !unkeyed {
				t.Fatal("still keyed during the switch")
			}
			if on := g.e.air.onAirTalkers(mode.BM); len(on) != 0 {
				t.Errorf("unkeyed, and still on the air: %+v", on)
			}
			g.fake(mode.BM).Unkey()
			handled(t, g.fake(mode.BM))
			g.sel(mode.BM, nil)
			g.step(50)
			if st := g.e.Status(); st.Radio.PTT || st.Mode == nil || st.Mode.Talker != nil {
				t.Errorf("back on the mode: PTT %v, talker %+v", st.Radio.PTT, st.Mode.Talker)
			}
			n := 0
			for _, h := range g.e.Heard(0) {
				if h.Callsign == "N1CALL" {
					n++
					if h.End.IsZero() {
						t.Error("the call is still open in Last heard")
					}
				}
			}
			if n != 1 {
				t.Errorf("the call is listed %d times", n)
			}
		})
	}
}

// A mode that stops takes its calls with it: the network's end of them never
// comes. One on the air ends, one that waits for it is only listed, and the
// other modes' calls stay.
func TestAirModeStopped(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 1, Since: r.at(0)}
	b := mode.Talker{Callsign: "N1CALL", ID: 1234568, Slot: 2, Since: r.at(0)}
	o := mode.Talker{Callsign: "N2CALL", ID: 1234569, Slot: 2, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 1, a, 0)
	r.talk(mode.EventTalkStart, mode.BM, 2, b, 0)
	r.talk(mode.EventTalkStart, mode.TGIF, 2, o, 0)
	r.e.air.onAir(airEvent(mode.BM, hdr(7, a.ID, 1), 1, r.at(100)))
	r.e.air.onAir(airEvent(mode.TGIF, hdr(8, o.ID, 2), 2, r.at(100)))
	r.e.air.stopped(mode.BM, r.at(2000))
	if s := r.shown(mode.BM); s != "" || r.e.air.holds(mode.BM) {
		t.Errorf("shown %q after the mode stopped", s)
	}
	if s := r.shown(mode.TGIF); s != "N2CALL" {
		t.Errorf("the other mode shows %q", s)
	}
	r.listed("N0CALL")
	r.listed("N1CALL")
	// Back on the mode, the same caller again is a new call.
	r.talk(mode.EventTalkStart, mode.BM, 1, a, 5000)
	r.e.air.onAir(airEvent(mode.BM, hdr(9, a.ID, 1), 1, r.at(5100)))
	if s := r.shown(mode.BM); s != "N0CALL" {
		t.Errorf("a new call shows %q", s)
	}
}

func airEvent(m string, h network.CallHeader, slot int, at time.Time) rf.AirEvent {
	return rf.AirEvent{Kind: rf.AirOn, Slot: slot, Mode: m, Hdr: h, At: at}
}
