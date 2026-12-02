package node

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	_ "github.com/w1jar/nodespot/internal/native/mode/all"
)

func modeInfo(t *testing.T, g *rig, name string) ModeInfo {
	t.Helper()
	for _, mi := range g.e.Modes() {
		if mi.Name == name {
			return mi
		}
	}
	t.Fatalf("no %s in the mode list", name)
	return ModeInfo{}
}

// A mode is ready when its required values come from its own settings or
// from the station; the echo test needs nothing.
func TestModesReadiness(t *testing.T) {
	bare := func() *Config { c := quietConfig(); c.Modes = map[string]mode.Settings{}; return c }

	g := newRig(t, bare())
	if mi := modeInfo(t, g, mode.EchoTest); !mi.Configured || len(mi.Missing) != 0 || mi.Saved {
		t.Fatalf("echotest %+v", mi)
	}
	// Station callsign only: EchoLink lacks its password, BM its DMR ID
	// and password, YSF is ready.
	for name, want := range map[string][]string{
		mode.EchoLink: {"password"},
		mode.BM:       {"dmr_id", "password", "address"},
		mode.TGIF:     {"dmr_id", "password"},
		mode.NXDN:     {"nxdn_id"},
		mode.AllStar:  {"node"},
		mode.YSF:      nil,
		mode.M17:      nil,
		mode.P25:      nil,
	} {
		mi := modeInfo(t, g, name)
		if !reflect.DeepEqual(mi.Missing, want) || mi.Configured != (len(want) == 0) {
			t.Errorf("%s: configured=%v missing=%v, want missing %v", name, mi.Configured, mi.Missing, want)
		}
	}

	// With the station IDs, the ID-only modes are ready.
	c := bare()
	c.Station.DMRID, c.Station.NXDNID = 1234567, 12345
	g = newRig(t, c)
	for _, name := range []string{mode.NXDN, mode.P25, mode.YSF, mode.M17, mode.EchoTest} {
		if mi := modeInfo(t, g, name); !mi.Configured {
			t.Errorf("%s not ready with the station IDs: %v", name, mi.Missing)
		}
	}
	// TGIF with the station DMR ID still lacks its hotspot password, until one is stored.
	if mi := modeInfo(t, g, mode.TGIF); mi.Configured || !reflect.DeepEqual(mi.Missing, []string{"password"}) {
		t.Errorf("tgif without a password %+v", mi)
	}
	if mi := modeInfo(t, g, mode.BM); mi.Configured || !reflect.DeepEqual(mi.Missing, []string{"password", "address"}) {
		t.Errorf("bm %+v", mi)
	}

	// With no station callsign, the callsign is missing where it is needed.
	c = bare()
	c.Station.Callsign = ""
	g = newRig(t, c)
	for _, name := range []string{mode.YSF, mode.M17, mode.P25, mode.NXDN, mode.EchoLink} {
		mi := modeInfo(t, g, name)
		if mi.Configured || len(mi.Missing) == 0 || mi.Missing[0] != "callsign" {
			t.Errorf("%s with no callsign anywhere: %+v", name, mi)
		}
	}
	if mi := modeInfo(t, g, mode.EchoTest); !mi.Configured {
		t.Error("echotest needs the station callsign")
	}

	// A mode's own value counts, and saved says settings exist.
	c = bare()
	c.Station.Callsign = ""
	c.Modes[mode.YSF] = mode.Settings{Values: map[string]string{"callsign": "N1CALL"}}
	g = newRig(t, c)
	if mi := modeInfo(t, g, mode.YSF); !mi.Configured || !mi.Saved {
		t.Errorf("ysf with its own callsign: %+v", mi)
	}
}

// The default reflector setting of an old config seeds the tune when the
// reflector list names its address, and is dropped from the config.
func TestMigrateDefaultReflector(t *testing.T) {
	reflectors := []mode.Target{{ID: "10200", Host: "192.0.2.9", Port: 41000}, {ID: "10300", Host: "192.0.2.12"}}
	cfg := func() *Config {
		c := quietConfig()
		c.Station.DMRID = 1234567
		c.Modes[mode.P25] = mode.Settings{Values: map[string]string{"address": "192.0.2.9:41000"}, Reflectors: reflectors}
		c.Modes[mode.NXDN] = mode.Settings{Values: map[string]string{"nxdn_id": "12345", "address": "198.51.100.1"}}
		c.Modes[mode.M17] = mode.Settings{Values: map[string]string{"address": "192.0.2.12"}, Reflectors: reflectors}
		c.Station.Active = &Selection{Mode: mode.P25}
		return c
	}
	g := newRig(t, cfg())
	if c := g.fake(mode.P25).Connects(); len(c) != 1 || c[0].ID != "10200" || c[0].Host != "192.0.2.9" {
		t.Fatalf("p25 connects %+v", c)
	}
	for _, n := range []string{mode.P25, mode.NXDN, mode.M17} {
		if _, ok := g.e.Config().Modes[n].Values["address"]; ok {
			t.Errorf("%s still has the old default reflector", n)
		}
	}
	// An address no reflector entry names has no talkgroup to remember;
	// an M17 target needs a module.
	for _, n := range []string{mode.NXDN, mode.M17} {
		if tn, ok := g.e.tuneOf(n); ok {
			t.Errorf("%s tune %+v from an address alone", n, tn)
		}
	}
	if v := g.e.Config().Modes[mode.NXDN].Values["nxdn_id"]; v != "12345" {
		t.Errorf("nxdn_id lost: %q", v)
	}

	// A remembered tune (here, an explicit unlink) wins over the old value.
	tp := filepath.Join(t.TempDir(), "tune.json")
	if err := os.WriteFile(tp, []byte(`{"version":1,"modes":{"p25":{"unlinked":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	g = newRigAt(t, cfg(), tp)
	if c := g.fake(mode.P25).Connects(); len(c) != 0 {
		t.Fatalf("the old default overrode the remembered unlink: %+v", c)
	}
	if _, ok := g.e.Config().Modes[mode.P25].Values["address"]; ok {
		t.Error("the old key was kept")
	}
}

// A mode that retunes itself from RF (or unlinks) is remembered like a tune
// from the UI.
func TestRFRetuneIsRemembered(t *testing.T) {
	g := newRigAt(t, quietConfig(), filepath.Join(t.TempDir(), "tune.json"))
	g.sel(mode.BM, &mode.Target{ID: "91"})
	f := g.fake(mode.BM)
	f.Retune(&mode.Target{ID: "3100"})
	waitTune := func(what string, ok func(Tune) bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			if tn, _ := g.e.tuneOf(mode.BM); ok(tn) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	waitTune("the retune", func(tn Tune) bool { return tn.Target != nil && tn.Target.ID == "3100" })
	f.Retune(nil)
	waitTune("the unlink", func(tn Tune) bool { return tn.Unlinked && tn.Target != nil && tn.Target.ID == "3100" })
	// An unlink keeps the last target for "Last" but never reconnects to it.
	if l := g.e.lastTarget(mode.BM); l != nil {
		t.Fatalf("lastTarget after an RF unlink = %+v, want nil", l)
	}
}

// Connect A, connect B, Disconnect: Last is B, the tune is unlinked, and
// activating the mode again does not connect. A restart keeps it all.
func TestDisconnectKeepsLastTarget(t *testing.T) {
	tp := filepath.Join(t.TempDir(), "tune.json")
	g := newRigAt(t, quietConfig(), tp)
	ctx := context.Background()
	g.sel(mode.YSF, &mode.Target{ID: "A"})
	if err := g.e.Connect(ctx, mode.Target{ID: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := g.e.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	last := func(e *Engine) *mode.Target {
		for _, mi := range e.Modes() {
			if mi.Name == mode.YSF {
				return mi.Last
			}
		}
		return nil
	}
	if l := last(g.e); l == nil || l.ID != "B" {
		t.Fatalf("last = %+v, want B", l)
	}
	if tn, _ := g.e.tuneOf(mode.YSF); !tn.Unlinked || tn.Target == nil || tn.Target.ID != "B" {
		t.Fatalf("tune = %+v", tn)
	}
	n := len(g.fake(mode.YSF).Connects())
	g.sel(mode.BM, nil)
	g.sel(mode.YSF, nil)
	if c := g.fake(mode.YSF).Connects(); len(c) != n {
		t.Fatalf("connected after an explicit disconnect: %+v", c)
	}
	if err := g.e.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	// Restart: still Last B, no auto-connect.
	g2 := newRigAt(t, g.e.Config(), tp)
	if l := last(g2.e); l == nil || l.ID != "B" {
		t.Fatalf("last after restart = %+v", l)
	}
	if c := g2.fake(mode.YSF).Connects(); len(c) != 0 {
		t.Fatalf("auto-connected after restart: %+v", c)
	}
	// Reconnect to the same target, and a connect to another one, clear Unlinked.
	for _, id := range []string{"B", "C"} {
		if err := g2.e.Connect(ctx, mode.Target{ID: id}); err != nil {
			t.Fatal(err)
		}
		if tn, _ := g2.e.tuneOf(mode.YSF); tn.Unlinked || tn.Target == nil || tn.Target.ID != id {
			t.Fatalf("after connect %s: %+v", id, tn)
		}
		if err := g2.e.Disconnect(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTuneFileShapes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tune.json")
	in := map[string]Tune{"ysf": {Target: &mode.Target{ID: "B"}, Unlinked: true}}
	if err := saveTunes(p, in); err != nil {
		t.Fatal(err)
	}
	got, err := loadTunes(p)
	if err != nil || got["ysf"].Target == nil || got["ysf"].Target.ID != "B" || !got["ysf"].Unlinked {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	old := `{"version":1,"modes":{"ysf":{"unlinked":true},"dmr":{"target":{"id":"91"}}}}`
	if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = loadTunes(p)
	if err != nil || !got["ysf"].Unlinked || got["ysf"].Target != nil || got["dmr"].Unlinked || got["dmr"].Target == nil {
		t.Fatalf("old shapes: %+v %v", got, err)
	}
}
