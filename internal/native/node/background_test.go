package node

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// A call on a background mode shows in Last heard under the mode's name and
// in the mode list, and never reaches the radio. Back in front, the mode
// plays at once.
func TestBackgroundCallShowsNotOnAir(t *testing.T) {
	g := newRig(t, quietConfig())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	as := g.fake(mode.AllStar)
	if got := g.e.Background(); !slices.Equal(got, []string{mode.AllStar}) {
		t.Fatalf("background %v", got)
	}
	as.Key("N1CALL", frame(1000), frame(1000))
	g.step(10)
	if g.r.PTT() || len(g.r.Played()) != 0 {
		t.Fatal("a background mode reached the radio")
	}
	waitFor(t, func() bool {
		h := g.e.Heard(5)
		return len(h) == 1 && h[0].Mode == mode.AllStar && h[0].Callsign == "N1CALL"
	})
	for _, mi := range g.e.Modes() {
		switch mi.Name {
		case mode.AllStar:
			if !mi.Background || mi.Active || mi.Status == nil || mi.Status.Talker == nil {
				t.Errorf("allstar %+v", mi)
			}
		case mode.BM:
			if mi.Background || !mi.Active {
				t.Errorf("bm background=%v active=%v", mi.Background, mi.Active)
			}
		}
	}
	as.Unkey()
	g.sel(mode.AllStar, nil)
	if as.Muted() || len(g.e.Background()) != 1 || g.e.Background()[0] != mode.BM {
		t.Fatalf("after the switch back: muted=%v background=%v", as.Muted(), g.e.Background())
	}
	as.Key("N1CALL", frame(1000), frame(1000))
	g.step(20)
	if len(g.r.Played()) == 0 {
		t.Fatal("the active mode does not play")
	}
}

// Powering the active mode off stops it; the background modes keep running.
// Parrot always stops when left.
func TestBackgroundPowerAndParrot(t *testing.T) {
	g := newRig(t, quietConfig())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	g.sel("", nil)
	if bm := g.fake(mode.BM); bm.Running() {
		t.Error("bm runs after power off")
	}
	if as := g.fake(mode.AllStar); !as.Running() || !as.Muted() {
		t.Error("allstar stopped with bm's power off")
	}
	g.sel(mode.EchoTest, nil)
	g.sel(mode.BM, nil)
	if g.fake(mode.EchoTest).Running() {
		t.Error("parrot runs in the background")
	}
	if got := g.e.Background(); !slices.Equal(got, []string{mode.AllStar}) {
		t.Fatalf("background %v", got)
	}
}

// StopBackground stops a background mode and forgets it for the next boot;
// the active mode is never stopped by it.
func TestStopBackground(t *testing.T) {
	g := newRig(t, quietConfig())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	g.e.StopBackground(mode.BM)
	g.e.StopBackground("nosuchmode")
	if bm := g.fake(mode.BM); !bm.Running() || bm.Muted() {
		t.Fatal("StopBackground stopped the active mode")
	}
	g.e.StopBackground(mode.AllStar)
	if g.fake(mode.AllStar).Running() || len(g.e.Background()) != 0 {
		t.Fatalf("allstar still in the background: %v", g.e.Background())
	}
	if st := g.e.Status(); st.Active != mode.BM {
		t.Fatalf("active %q", st.Active)
	}
}

// After a restart the active mode is active again and every background mode
// runs again on its target, muted.
func TestBackgroundRestoredAtBoot(t *testing.T) {
	tp := filepath.Join(t.TempDir(), TuneFile)
	g := newRigAt(t, quietConfig(), tp)
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	cfg := g.e.Config()
	g.e.Close()
	g2 := newRigAt(t, cfg, tp)
	if st := g2.e.Status(); st.Active != mode.BM {
		t.Fatalf("active %q", st.Active)
	}
	as := g2.fake(mode.AllStar)
	if !as.Running() || !as.Muted() {
		t.Fatalf("allstar running=%v muted=%v", as.Running(), as.Muted())
	}
	if c := as.Connects(); len(c) != 1 || c[0].ID != "2000" {
		t.Fatalf("allstar connects %+v", c)
	}
	if g2.fake(mode.BM).Muted() {
		t.Fatal("the active mode is muted")
	}
}

// Back in front with the target it is linked to (its chip, a favorite) a
// background mode is not dialed again: that would drop the link. Another
// target is.
func TestBackgroundSelectSameTargetNoRedial(t *testing.T) {
	g := newRig(t, quietConfig())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	if bg := g.e.Status().Background; len(bg) != 1 || bg[0].Mode != mode.AllStar || bg[0].Target == nil || bg[0].Target.ID != "2000" {
		t.Fatalf("background status %+v: want AllStar tuned to 2000", bg)
	}
	as := g.fake(mode.AllStar)
	n := len(as.Connects())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	if c := as.Connects(); len(c) != n {
		t.Fatalf("redialed: connects %+v", c)
	}
	if as.Muted() {
		t.Fatal("still muted")
	}
	// The active mode, tapped again on the target it is linked to: no redial.
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	if c := as.Connects(); len(c) != n {
		t.Fatalf("active mode redialed its own target: connects %+v", c)
	}
	g.sel(mode.BM, nil)
	g.sel(mode.AllStar, &mode.Target{ID: "2001"})
	if c := as.Connects(); len(c) != n+1 || c[n].ID != "2001" {
		t.Fatalf("another target: connects %+v", c)
	}
}

// One mode at a time (Station.SingleMode): a mode switched away from stops,
// as before background modes. Turning it on stops the background modes and
// clears the saved set, so a restart starts none.
func TestSingleMode(t *testing.T) {
	tp := filepath.Join(t.TempDir(), TuneFile)
	cfg := quietConfig() // SaveStation checks every mode's settings
	cfg.Modes[mode.BM] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew"}}
	g := newRigAt(t, cfg, tp)
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	if got := g.e.Background(); !slices.Equal(got, []string{mode.AllStar}) {
		t.Fatalf("background %v", got)
	}
	st := g.e.Config().Station
	on := true
	st.SingleMode = &on
	if err := g.e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if got := g.e.Background(); len(got) != 0 {
		t.Fatalf("background after single mode on: %v", got)
	}
	if g.fake(mode.AllStar).Running() {
		t.Fatal("allstar still runs")
	}
	if !g.fake(mode.BM).Running() {
		t.Fatal("the active mode stopped")
	}
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	if g.fake(mode.BM).Running() || len(g.e.Background()) != 0 {
		t.Fatal("bm kept running after the switch")
	}
	cfg = g.e.Config()
	g.e.Close()
	g2 := newRigAt(t, cfg, tp)
	if got := g2.e.Background(); len(got) != 0 {
		t.Fatalf("background after restart: %v", got)
	}
}

// A saved background set is not started at boot on a node set to one mode
// at a time.
func TestSingleModeBootStartsNoBackground(t *testing.T) {
	tp := filepath.Join(t.TempDir(), TuneFile)
	g := newRigAt(t, quietConfig(), tp)
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	cfg := g.e.Config()
	g.e.Close()
	on := true
	cfg.Station.SingleMode = &on
	g2 := newRigAt(t, cfg, tp)
	if g2.fake(mode.AllStar).Running() || len(g2.e.Background()) != 0 {
		t.Fatal("a background mode started at boot")
	}
	if st := g2.e.Status(); st.Active != mode.BM {
		t.Fatalf("active %q", st.Active)
	}
}

// On a 32-bit board background modes are off unless SingleMode is set to
// false; elsewhere they are on unless it is set to true.
func TestOneModeBoardDefault(t *testing.T) {
	was := Is32Bit
	t.Cleanup(func() { Is32Bit = was })
	f, tr := false, true
	for _, c := range []struct {
		bit32 bool
		set   *bool
		want  bool
	}{{false, nil, false}, {true, nil, true}, {true, &f, false}, {false, &tr, true}} {
		Is32Bit = c.bit32
		if got := (Station{SingleMode: c.set}).OneMode(); got != c.want {
			t.Errorf("32-bit %v, set %v: one mode %v, want %v", c.bit32, c.set, got, c.want)
		}
	}
	Is32Bit = true
	cfg := quietConfig() // SaveStation checks every mode's settings
	cfg.Modes[mode.BM] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew"}}
	g := newRig(t, cfg)
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	if got := g.e.Background(); len(got) != 0 || g.fake(mode.AllStar).Running() {
		t.Fatalf("32-bit board, unset: background %v", got)
	}
	st := g.e.Config().Station
	st.SingleMode = &f
	if err := g.e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	if got := g.e.Background(); !slices.Equal(got, []string{mode.BM}) {
		t.Fatalf("32-bit board, turned on: background %v", got)
	}
}

// A call already in progress on a background mode shows as talking once
// that mode is selected and the call goes on the radio, and is listed once
// in Last heard (owner, 2026-12-18: YSF on a Shari played the call but its
// tile stayed dark).
func TestBackgroundCallInProgressShowsAfterSwitch(t *testing.T) {
	g := newRig(t, quietConfig())
	g.e.running.Store(true) // as Run: the sound-chip radio's PTT decides the air
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.sel(mode.BM, &mode.Target{ID: "91"})
	as := g.fake(mode.AllStar)
	as.Key("N1CALL")
	waitFor(t, func() bool { h := g.e.Heard(5); return len(h) == 1 && h[0].Callsign == "N1CALL" })
	g.sel(mode.AllStar, nil)
	talker := func() *mode.Talker {
		for _, mi := range g.e.Modes() {
			if mi.Name == mode.AllStar && mi.Status != nil {
				return mi.Status.Talker
			}
		}
		return nil
	}
	for i := 0; i < 50 && !g.r.PTT(); i++ {
		as.Deliver(frame(1000))
		g.step(1)
	}
	if !g.r.PTT() {
		t.Fatal("the call does not reach the radio")
	}
	waitFor(t, func() bool { tk := talker(); return tk != nil && tk.Callsign == "N1CALL" })
	as.Unkey()
	for i := 0; i < 200 && g.r.PTT(); i++ {
		g.step(1)
	}
	waitFor(t, func() bool { return talker() == nil })
	waitFor(t, func() bool { h := g.e.Heard(5); return len(h) == 1 && !h[0].End.IsZero() })
	if h := g.e.Heard(5); h[0].Callsign != "N1CALL" {
		t.Fatalf("heard %+v", h)
	}
}
