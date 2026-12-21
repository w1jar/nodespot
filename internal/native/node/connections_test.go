package node

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

const (
	connA = "dmr"
	connB = "dmr:k3x9a2"
)

func twoConnections(hostA, hostB string) func(*Config) {
	return func(c *Config) {
		c.Connections = []mode.Connection{{ID: connA, Name: "DMR+ IPSC2"}, {ID: connB, Name: "FreeSTAR"}}
		set := func(h string) mode.Settings {
			return mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x", dv.KeyAddress: h}}
		}
		c.Modes[connA] = set(hostA)
		c.Modes[connB] = set(hostB)
		c.syncConnectionCodes()
	}
}

// An old config (version 1) with DMR+ settings gets one connection "DMR+";
// a second pass changes nothing and a node with no connection stays so.
func TestMigrateConnections(t *testing.T) {
	c := &Config{Version: 1, Modes: map[string]mode.Settings{mode.DMR: {Values: map[string]string{dv.KeyAddress: "m.example.net"}}},
		DialPlan: mode.DialPlan{Announce: off()}}
	c.Normalize()
	if c.Version != ConfigVersion || len(c.Connections) != 1 || c.Connections[0] != (mode.Connection{ID: "dmr", Name: "DMR+"}) {
		t.Fatalf("migrated: %+v", c)
	}
	if c.DialPlan.Codes[mode.DMR] != mode.DefaultDMRCode {
		t.Errorf("codes %v", c.DialPlan.Codes)
	}
	before := c.Clone()
	c.Normalize()
	if len(c.Connections) != 1 || len(c.DialPlan.Codes) != len(before.DialPlan.Codes) {
		t.Errorf("second pass changed it: %+v", c)
	}
	// Deleting the only connection must not bring it back.
	c.Connections = nil
	c.Normalize()
	if len(c.Connections) != 0 {
		t.Errorf("came back: %+v", c.Connections)
	}
	// A fresh config has none.
	n := &Config{Version: 1, Modes: map[string]mode.Settings{}}
	n.Normalize()
	if len(n.Connections) != 0 {
		t.Errorf("fresh config: %+v", n.Connections)
	}
}

// Two DMR+ connections in Split on one master host are refused with the
// connection's names; on different hosts both run.
func TestSplitTwoConnections(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("m.example.net", "m.example.net"))
	ctx := context.Background()
	if err := e.SelectSlot(ctx, 1, connA, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	err := e.SelectSlot(ctx, 2, connB, &mode.Target{ID: "91"})
	if !errors.Is(err, ErrSameNetwork) || !strings.Contains(err.Error(), "DMR+ IPSC2 already uses this hotspot ID on TS1") || !strings.Contains(err.Error(), "FreeSTAR can't log in") {
		t.Fatalf("same host: %v", err)
	}

	e, _, _ = slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("m.example.net", "other.example.net"))
	if err := e.SelectSlot(ctx, 1, connA, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, connB, &mode.Target{ID: "91"}); err != nil {
		t.Fatalf("different hosts: %v", err)
	}
	if s := e.Status(); s.Slots[0].Active != connA || s.Slots[1].Active != connB {
		t.Errorf("slots %+v", s.Slots)
	}
	// Editing the host of the one on TS2 to the other's master is refused.
	s := e.Config().Modes[connB]
	s.Values = map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x", dv.KeyAddress: "m.example.net"}
	err = e.SaveMode(connB, s)
	if !errors.Is(err, ErrSameNetwork) {
		t.Fatalf("host edit: %v", err)
	}
	if got := e.Config().Modes[connB].Values[dv.KeyAddress]; got != "other.example.net" {
		t.Errorf("the refused edit was saved: %q", got)
	}
}

func TestAddRenameDeleteConnection(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("m.example.net", "other.example.net"))
	ctx := context.Background()
	c, err := e.AddConnection("custom", "")
	if err != nil || c.Name != "Custom" || !mode.IsDMRPlus(c.ID) || c.ID == connA || c.ID == connB {
		t.Fatalf("add: %+v %v", c, err)
	}
	if code := e.Config().DialPlan.Codes[c.ID]; code != mode.FirstConnectionCode+1 { // 9011 is the second connection's
		t.Errorf("dial code %d", code)
	}
	if _, err := e.AddConnection("custom", "freestar"); !errors.Is(err, ErrConnectionName) {
		t.Errorf("duplicate name: %v", err)
	}
	if _, err := e.AddConnection("nope", "x"); err == nil {
		t.Error("unknown preset accepted")
	}
	r, err := e.RenameConnection(c.ID, "My net")
	if err != nil || r.Name != "My net" || e.Config().ModeTitle(c.ID) != "My net" {
		t.Fatalf("rename: %+v %v", r, err)
	}

	// Delete cascade: stopped, off its slot, selection, tune, code and settings gone.
	if err := e.SelectSlot(ctx, 2, connB, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteConnection(ctx, connB); err != nil {
		t.Fatal(err)
	}
	cfg := e.Config()
	if _, ok := cfg.Connection(connB); ok || cfg.DialPlan.Codes[connB] != 0 {
		t.Errorf("still there: %+v %v", cfg.Connections, cfg.DialPlan.Codes)
	}
	if _, ok := cfg.Modes[connB]; ok {
		t.Error("settings kept")
	}
	if cfg.Station.Active != nil && cfg.Station.Active.Mode == connB {
		t.Errorf("still active: %+v", cfg.Station.Active)
	}
	if s := e.Status(); s.Slots[1].Active != "" {
		t.Errorf("slot 2 %+v", s.Slots[1])
	}
	if err := e.DeleteConnection(ctx, connB); !errors.Is(err, ErrNoConnection) {
		t.Errorf("second delete: %v", err)
	}
	// The first one ("dmr") may go too.
	if err := e.DeleteConnection(ctx, connA); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Config().Connection(connA); ok {
		t.Error("dmr still there")
	}
}

func TestDialPlanDynamicConnections(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("a.example.net", "b.example.net"))
	info := e.DialPlanInfo()
	rows := map[string]uint32{}
	for _, r := range info.Modes {
		rows[r.Mode] = r.Code
	}
	if rows[connA] != mode.DefaultDMRCode || rows[connB] != mode.FirstConnectionCode {
		t.Errorf("rows %v", rows)
	}
	plan := e.Config().DialPlan
	plan.Codes = map[string]uint32{connA: 9003, connB: 9003}
	if err := e.SaveDialPlan(plan); err == nil {
		t.Error("a duplicate code was saved")
	}
	plan.Codes = map[string]uint32{connA: 9003, connB: 9020}
	if err := e.SaveDialPlan(plan); err != nil {
		t.Fatal(err)
	}
	if n, ok := e.Config().DialPlan.ModeOfCode(9020); !ok || n != connB {
		t.Errorf("9020 -> %q %v", n, ok)
	}
}

// One connection per IPSC3 server: a second one is refused when added and
// when a connection's address is changed to another's server, by any of
// the server's addresses.
func TestOneConnectionPerIPSC3Master(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("m.example.net", "uk.ipsc3.net:55555"))
	if _, err := e.AddConnection(dv.PresetIPSC3UK, ""); !errors.Is(err, ErrIPSC3Master) || !strings.Contains(err.Error(), `IPSC3 UK already has the connection "FreeSTAR"`) {
		t.Fatalf("second UK: %v", err)
	}
	zl, err := e.AddConnection(dv.PresetIPSC3ZL, "")
	if err != nil {
		t.Fatalf("ZL: %v", err)
	}
	if _, err := e.AddConnection(dv.PresetIPSC3ZL, "ZL again"); !errors.Is(err, ErrIPSC3Master) {
		t.Errorf("second ZL: %v", err)
	}
	if ci := connInfo(e.Config(), connB); ci == nil || ci.Master != dv.PresetIPSC3UK {
		t.Errorf("conn info %+v", ci)
	}
	if ci := connInfo(e.Config(), connA); ci == nil || ci.Master != "" {
		t.Errorf("conn info %+v", ci)
	}
	// connA moving to the UK server (another of its addresses) is refused;
	// connB keeps its own server on another port, and connA may use VKDMR.
	save := func(id, addr string) error {
		s := e.Config().Modes[id]
		s.Values = map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x", dv.KeyAddress: addr}
		return e.SaveMode(id, s)
	}
	if err := save(connA, "172.237.116.153:55555"); !errors.Is(err, ErrIPSC3Master) {
		t.Errorf("connA to UK: %v", err)
	}
	if err := save(connA, "zl.ipsc3.net"); !errors.Is(err, ErrIPSC3Master) || !strings.Contains(err.Error(), zl.Name) {
		t.Errorf("connA to ZL: %v", err)
	}
	if err := save(connB, "uk.ipsc3.net"); err != nil {
		t.Errorf("connB on its own server: %v", err)
	}
	if err := save(connA, "ipsc3.vkdmr.com:55555"); err != nil {
		t.Errorf("connA to VKDMR: %v", err)
	}
}

// An IPSC3 connection's master is picked from the IPSC3 servers, a DMR+
// connection's from the DMR+ masters.
func TestIPSC3ConnectionMasterList(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("m.example.net", "us.ipsc3.net"))
	lists := map[string]string{}
	for _, mi := range e.Modes() {
		for _, f := range mi.Fields {
			if f.Key == dv.KeyAddress {
				lists[mi.Name] = f.HostList
			}
		}
	}
	if lists[connA] != mode.HostListDMROther || lists[connB] != mode.HostListIPSC3 {
		t.Errorf("master lists %v", lists)
	}
}

// A config that already has two connections to one IPSC3 server loads, and
// either can still be edited on that server; only new duplicates are refused.
func TestIPSC3DuplicateConfigLoads(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, twoConnections("uk.ipsc3.net", "uk.ipsc3.net:55555"))
	if len(e.Config().Connections) != 2 {
		t.Fatalf("connections %+v", e.Config().Connections)
	}
	s := e.Config().Modes[connB]
	s.Values = map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "y", dv.KeyAddress: "172.237.116.153:55555"}
	if err := e.SaveMode(connB, s); err != nil {
		t.Errorf("edit on its own server: %v", err)
	}
	if _, err := e.AddConnection(dv.PresetIPSC3UK, "third"); !errors.Is(err, ErrIPSC3Master) {
		t.Errorf("third UK: %v", err)
	}
}
