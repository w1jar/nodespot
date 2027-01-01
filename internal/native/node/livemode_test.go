package node

import (
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/allstar"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// liveFake is a fake mode that takes the opus setting while it runs.
type liveFake struct {
	*modetest.Fake
	mu  sync.Mutex
	got []string
}

func (f *liveFake) LiveKeys() []string { return []string{allstar.KeyOpus} }
func (f *liveFake) SetLive(s mode.Settings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, s.Get(allstar.KeyOpus, "true"))
	return nil
}

func (f *liveFake) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.got) == 0 {
		return ""
	}
	return f.got[len(f.got)-1]
}

// Saving only a setting the mode takes live keeps the mode, and an incoming
// link with it; any other change builds it again.
func TestSaveLiveSettingKeepsTheMode(t *testing.T) {
	var built []*liveFake
	g := newRig(t, quietConfig(), func(o *Options) {
		build := o.Build
		o.Build = func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			m, err := build(n, env, s)
			if n != mode.AllStar || err != nil {
				return m, err
			}
			f := &liveFake{Fake: m.(*modetest.Fake)}
			built = append(built, f)
			return f, nil
		}
	})
	g.sel(mode.AllStar, nil)
	f := built[0]
	f.SetTarget(&mode.Target{ID: "2000", Incoming: true})
	save := func(opus, node string) {
		t.Helper()
		if err := g.e.SaveMode(mode.AllStar, mode.Settings{Values: map[string]string{"node": node, allstar.KeyOpus: opus}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{"false", "true", "false"} {
		save(v, "1999")
		if f.last() != v {
			t.Fatalf("the mode was told %q, want %q", f.last(), v)
		}
	}
	if len(built) != 1 || !f.Running() || f.Status().Target == nil {
		t.Fatalf("built %d times, running %v, target %+v", len(built), f.Running(), f.Status().Target)
	}
	if v := g.e.Config().Modes[mode.AllStar].Values[allstar.KeyOpus]; v != "false" {
		t.Fatalf("saved as %q", v)
	}
	save("true", "1998")
	if len(built) != 2 || f.Running() || !built[1].Running() {
		t.Fatalf("another node number: built %d times, the old one runs: %v", len(built), f.Running())
	}
}
