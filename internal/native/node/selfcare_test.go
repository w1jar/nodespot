package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

type scRig struct {
	e    *Engine
	mu   sync.Mutex
	envs []mode.Env
}

func (r *scRig) last() mode.Env {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.envs[len(r.envs)-1]
}

func (r *scRig) builds() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.envs) }

func newSCNode(t *testing.T, pass string, pending bool) *scRig {
	t.Helper()
	cfg := quietConfig()
	cfg.Connections = []mode.Connection{{ID: mode.DMR, Name: "DMR+", SelfcarePending: pending}}
	v := map[string]string{"dmr_id": "1234567", "address": "master.example.net", dv.KeyOptionsFormat: dv.OptionsFreeDMR, dv.KeyStatics: "2:91"}
	if pass != "" {
		v[dv.KeySelfcarePass] = pass
	}
	cfg.Modes[mode.DMR] = mode.Settings{Values: v}
	r := &scRig{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), Now: time.Now,
		Build: func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			if n == mode.DMR {
				r.mu.Lock()
				r.envs = append(r.envs, env)
				r.mu.Unlock()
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
	r.e = e
	return r
}

func (r *scRig) pending() bool {
	for _, c := range r.e.Config().Connections {
		if c.ID == mode.DMR {
			return c.SelfcarePending
		}
	}
	return false
}

func (r *scRig) save(t *testing.T, kv map[string]string) {
	t.Helper()
	v := map[string]string{"dmr_id": "1234567", "address": "master.example.net", dv.KeyOptionsFormat: dv.OptionsFreeDMR, dv.KeyStatics: "2:91"}
	for k, x := range kv {
		v[k] = x
	}
	if err := r.e.SaveMode(mode.DMR, mode.Settings{Values: v}); err != nil {
		t.Fatal(err)
	}
}

func waitTrue(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 2000 && !f(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if !f() {
		t.Fatalf("timed out: %s", what)
	}
}

// A new or changed password sets the flag; an unchanged one, and other saves, do not; removing it clears it.
func TestSelfcareFlagFollowsSaves(t *testing.T) {
	r := newSCNode(t, "", false)
	if r.last().SelfcarePending() {
		t.Fatal("pending with no password")
	}
	r.save(t, map[string]string{dv.KeySelfcarePass: "example1"})
	if !r.pending() || !r.last().SelfcarePending() {
		t.Fatalf("a new password is not pending (flag %v)", r.pending())
	}
	// Done: the flag goes.
	r.last().SelfcareResult(true, "")
	waitTrue(t, "flag cleared", func() bool { return !r.pending() })
	// Saving the same password again, or something else, does not bring it back.
	r.save(t, map[string]string{dv.KeySelfcarePass: "example1"})
	r.save(t, map[string]string{"address": "other.example.net"})
	if r.pending() {
		t.Error("an unchanged password is pending again")
	}
	// A change does.
	r.save(t, map[string]string{dv.KeySelfcarePass: "example2"})
	if !r.pending() {
		t.Error("a changed password is not pending")
	}
	// Removing it clears the flag.
	if err := r.e.SaveMode(mode.DMR, mode.Settings{Values: map[string]string{"dmr_id": "1234567", "address": "master.example.net", dv.KeyOptionsFormat: dv.OptionsFreeDMR, dv.KeyStatics: "2:91"}, Clear: []string{dv.KeySelfcarePass}}); err != nil {
		t.Fatal(err)
	}
	if r.pending() {
		t.Error("a removed password is still pending")
	}
}

// A failure keeps the flag (tried again at the next start); a result from a replaced instance is ignored.
func TestSelfcareResults(t *testing.T) {
	r := newSCNode(t, "", false)
	r.save(t, map[string]string{dv.KeySelfcarePass: "example1"})
	old := r.last()
	r.last().SelfcareResult(false, "master refused the options")
	time.Sleep(50 * time.Millisecond)
	if !r.pending() {
		t.Fatal("a failed update cleared the flag")
	}
	// A re-save with a newer password rebuilds the mode; the old instance finishing late must not clear it.
	r.save(t, map[string]string{dv.KeySelfcarePass: "example2"})
	old.SelfcareResult(true, "")
	time.Sleep(100 * time.Millisecond)
	if !r.pending() {
		t.Fatal("a stale result cleared the flag of the newer password")
	}
	r.last().SelfcareResult(true, "")
	waitTrue(t, "flag cleared by the current instance", func() bool { return !r.pending() })
}

// The flag is state in the config: a restart with it set owes the update, a restart without it does not, and
// the password is not stored a second time.
func TestSelfcareSurvivesRestart(t *testing.T) {
	r := newSCNode(t, "example1", true)
	if !r.last().SelfcarePending() {
		t.Fatal("a pending update is not offered at start")
	}
	r2 := newSCNode(t, "example1", false)
	if r2.last().SelfcarePending() {
		t.Fatal("an applied password is offered again at start")
	}
	cfg := r.e.Config()
	for _, c := range cfg.Connections {
		if c.ID == mode.DMR && c.SelfcarePending != true {
			t.Error("flag lost")
		}
	}
}

// The login options of a normal login never have PASS, whatever the flag says.
func TestSelfcareNotInBuiltOptions(t *testing.T) {
	s := mode.Settings{Values: map[string]string{dv.KeyOptionsFormat: dv.OptionsFreeDMR, dv.KeyStatics: "2:91", dv.KeySelfcarePass: "example1"}}
	got, err := dv.MasterOptions(false, 0, s)
	if err != nil || got != "TS2=91;" {
		t.Errorf("%q, %v", got, err)
	}
}
