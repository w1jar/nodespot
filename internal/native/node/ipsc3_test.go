package node

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// A talkgroup with no slot gets the slot the IPSC3 server gives it, not the
// engine's default TS2.
func TestIPSC3TargetSlot(t *testing.T) {
	env := mode.Env{Callsign: "N0CALL", RFBothSlots: true, IPSC3: func(host string) (mode.IPSC3Server, bool) {
		return mode.IPSC3Server{ID: "ipsc3-vkdmr", Hosts: []string{"ipsc3.vkdmr.com"}, Talkgroups: []mode.IPSC3Talkgroup{{TG: 1, Slot: 1}}}, true
	}}
	s := mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyAddress: "ipsc3.vkdmr.com:55555"}}
	m, err := dv.New(mode.DMR, env, s, dv.Options{})
	if err != nil || !m.IsIPSC3() {
		t.Fatalf("mode setup: %v", err)
	}
	e := &Engine{cfg: &Config{Modes: map[string]mode.Settings{mode.DMR: s}}}
	in := &instance{name: mode.DMR, m: m, settings: s, env: env}
	target := e.withSlot(in, &mode.Target{ID: "1"})
	if target.Slot == 2 {
		t.Error("engine forced TS2 on unslotted TG 1 (TS1)")
	}
}

// Picking the tuned IPSC3 talkgroup again dials it when its link is down:
// the status still says connected, so linkedTo alone would skip it.
func TestIPSC3RetuneLapsed(t *testing.T) {
	tg := &mode.Target{ID: "3120"}
	st := mode.Status{Target: tg, State: mode.StateConnected, Note: dv.LinkLapsedNote(3120)}
	m := downMode{down: map[string]bool{"3120": true}}
	if !linkedTo(st, tg) || !linkDown(m, tg) {
		t.Error("a tuned target whose link is down is not dialed again")
	}
	if linkDown(m, &mode.Target{ID: "91"}) || linkDown(m, nil) {
		t.Error("linkDown of another target")
	}
}

type downMode struct {
	mode.Mode
	down map[string]bool
}

func (m downMode) LinkDown(t mode.Target) bool { return m.down[t.ID] }

// A config with the dashboard token in Extra network options, as saved
// before the token had its own setting, still loads: the token moves to its
// setting (second review of try/ipsc3, at 14744fb).
func TestIPSC3TokenMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "node.json")
	const conf = `{"version":2,"connections":[{"id":"dmr","name":"VKDMR"}],"station":{"callsign":"N0CALL"},"modes":{"dmr":{"values":{"dmr_id":"1234567","address":"ipsc3.vkdmr.com:55555","options":"options=ForceDMO=1;DashboardToken=example-token"}}}}`
	if err := os.WriteFile(p, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	v := c.Modes[mode.DMR].Values
	if v[dv.KeyOptions] != "options=ForceDMO=1" || v[dv.KeyDashboardToken] != "example-token" {
		t.Fatalf("migrated to options %q, token %q", v[dv.KeyOptions], v[dv.KeyDashboardToken])
	}
}
