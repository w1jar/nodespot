package node

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// D-Star on a node whose radio is not a D-Star one is for the browser only.
// These tests hold it off the hat's radio and check that its calls still
// show, on the network's timing.

// dstarFrames is a D-Star mode that carries frames, as the real one does. Its
// codec is unknown until its network runs (ok false), as the real one's.
type dstarFrames struct {
	frameFake
	known bool
}

func (*dstarFrames) PlayOnly() bool { return true }
func (f *dstarFrames) FrameCodec() (network.Codec, bool) {
	return network.CodecDStar, f.known
}

// airRF is an endpoint that reports its air, like *rf.Endpoint, and refuses
// frames its hat does not take.
type airRF struct {
	slotRF
	codec network.Codec
	dstar func(from string, c dstar.Command)
	text  func(src string, set func(string) bool)
}

func (r *airRF) SetCallText(f func(string, func(string) bool)) { r.text = f }

func (r *airRF) SetDStarCommand(f func(string, dstar.Command)) { r.dstar = f }

func (r *airRF) SetAirHandler(func(rf.AirEvent)) {}
func (r *airRF) ReportsAir() bool                { return true }
func (r *airRF) Link(slot int, m mode.FrameMode) error {
	if m != nil {
		if c, ok := m.FrameCodec(); ok && c != r.codec {
			return rf.ErrNoFrames
		}
	}
	return r.slotRF.Link(slot, m)
}

func dstarHatEngine(t *testing.T, hat string, slots []int, split, known bool) (*Engine, *airRF, *modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000, HatMode: hat, Split: split, ExperimentalModes: hat == HatDStar}
	if len(slots) == 2 {
		mc.TXFreqHz = 446000000
	}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	res := mc.ResolvedFor(cfg.Station)
	rfl := &airRF{slotRF: slotRF{slots: slots}, codec: network.CodecAMBE}
	if hat == HatP25 {
		rfl.codec = network.CodecIMBE
	}
	if hat == HatDStar {
		rfl.codec = network.CodecDStar
	}
	ds := modetest.New(mode.DStar)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, ModemConfig: res, RF: rfl, Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n == mode.DStar {
				return &dstarFrames{frameFake: frameFake{Fake: ds, ch: make(chan mode.FrameEvent, 4)}, known: known}, nil
			}
			return &frameFake{Fake: modetest.New(n), ch: make(chan mode.FrameEvent, 4)}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl, ds
}

func linkedModes(r *airRF) (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.on {
		if m != nil {
			out = append(out, m.Name())
		}
	}
	return out
}

// On every kind of hat but a D-Star one, D-Star is never linked to the radio
// (not even before its codec is known), and its call shows while the network
// sends it, since no report of the hat's air will ever come for it.
func TestDStarOffHatRadioStillShows(t *testing.T) {
	for _, hat := range []string{"", HatYSF, HatNXDN, HatP25} {
		for _, slots := range [][]int{{2}, {1, 2}} {
			if hat != "" && len(slots) == 2 {
				continue // duplex is DMR
			}
			for _, known := range []bool{true, false} {
				e, rfl, ds := dstarHatEngine(t, hat, slots, false, known)
				if err := e.Select(context.Background(), mode.DStar, &mode.Target{ID: "XRF757 A"}); err != nil {
					t.Fatal(err)
				}
				if l := linkedModes(rfl); len(l) != 0 {
					t.Fatalf("hat %q, slots %v, codec known %v: %v linked to the radio", hat, slots, known, l)
				}
				if n := e.rfNoteText(); !strings.Contains(n, "browser only") {
					t.Errorf("hat %q: note %q", hat, n)
				}
				ds.KeyTalker(mode.Talker{Callsign: "N0CALL"})
				waitFor(t, func() bool { h := e.Heard(0); return len(h) == 1 && h[0].End.IsZero() })
				if st := e.Status(); st.Mode == nil || st.Mode.Talker == nil || st.Mode.Talker.Callsign != "N0CALL" {
					t.Fatalf("hat %q: the call does not show: %+v", hat, st.Mode)
				}
				if c := e.NowCalling(); c == nil || c.Talker.Callsign != "N0CALL" {
					t.Fatalf("hat %q: now calling %+v", hat, c)
				}
				ds.Unkey()
				waitFor(t, func() bool { h := e.Heard(0); return len(h) == 1 && !h[0].End.IsZero() })
				if c := e.NowCalling(); c != nil {
					t.Fatalf("hat %q: still calling %+v", hat, c)
				}
			}
		}
	}
}

// In Split, D-Star on one timeslot shows on the network's timing while the
// other timeslot's mode keeps the hat's radio and its air reports.
func TestDStarSplitStillShows(t *testing.T) {
	e, rfl, ds := dstarHatEngine(t, "", []int{1, 2}, true, false)
	ctx := context.Background()
	if err := e.SelectSlot(ctx, 1, mode.DStar, &mode.Target{ID: "XRF757 A"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range linkedModes(rfl) {
		if m == mode.DStar {
			t.Fatal("D-Star linked to a timeslot of the radio")
		}
	}
	if !e.airLinked.Load() {
		t.Fatal("TS2 does not follow the hat's air")
	}
	ds.KeyTalker(mode.Talker{Callsign: "N0CALL"})
	waitFor(t, func() bool { return e.NowCalling() != nil })
	st := e.Status()
	if len(st.Slots) != 2 || st.Slots[0].Mode == nil || st.Slots[0].Mode.Talker == nil {
		t.Fatalf("TS1's call does not show: %+v", st.Slots)
	}
	e.mu.Lock()
	g1, g2 := e.airGovOfLocked(e.active1), e.airGovOfLocked(e.active)
	e.mu.Unlock()
	if g1 != airNone || g2 != airHat {
		t.Fatalf("air of TS1 %v, of TS2 %v", g1, g2)
	}
}

// On a sound-chip radio a D-Star call shows as it keys the radio.
func TestDStarShowsOnAnalogNode(t *testing.T) {
	g, _ := playOnlyRig(t)
	g.sel(mode.DStar, &mode.Target{ID: "XRF757 A"})
	g.fake(mode.DStar).Key("N0CALL", frame(1000), frame(1000))
	g.step(10)
	waitFor(t, func() bool { return g.e.NowCalling() != nil })
	if st := g.e.Status(); st.Mode == nil || st.Mode.Talker == nil {
		t.Fatalf("the call does not show: %+v", st.Mode)
	}
	g.e.running.Store(true) // the rig steps the engine itself, without Run
	g.e.mu.Lock()
	gov := g.e.airGovOfLocked(g.e.active)
	g.e.mu.Unlock()
	g.e.running.Store(false)
	if !g.r.PTT() || gov != airPTT {
		t.Fatalf("keyed %v, air %v", g.r.PTT(), gov)
	}
}

// On a D-Star hat D-Star is linked to the radio, with no "browser only" note,
// and no other mode is.
func TestDStarHatLinksDStar(t *testing.T) {
	e, rfl, _ := dstarHatEngine(t, HatDStar, []int{2}, false, true)
	if err := e.Select(context.Background(), mode.DStar, &mode.Target{ID: "XRF757 A"}); err != nil {
		t.Fatal(err)
	}
	if l := linkedModes(rfl); len(l) != 1 || l[0] != mode.DStar {
		t.Fatalf("linked to the radio: %v", l)
	}
	if n := e.rfNoteText(); n != "" {
		t.Errorf("note %q", n)
	}
	if text, warn := e.radioText(mode.DStar); text != "" || warn != "" {
		t.Errorf("radio text %q, warning %q", text, warn)
	}
	for _, name := range []string{mode.BM, mode.YSF, mode.NXDN, mode.P25, mode.M17, mode.AllStar, mode.EchoLink} {
		if e.bridgedRadio(name) || e.ownMode(name) || e.reflectorRadio(name) || e.readdressRadio(name) {
			t.Errorf("%s reaches a D-Star radio", name)
		}
	}
	if why := e.rxTuneUnavailable(e.cfg.Station); why != RXTuneNoDStar {
		t.Errorf("receive tuner: %q", why)
	}
}
