package api_test

import (
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
)

// The dial plan over the API: defaults, a saved change that comes back, field
// errors on a bad plan (400, nothing saved), and admin only.
func TestDialPlanAPI(t *testing.T) {
	cfg := testNodeConfig()
	cfg.Station.DMRID = 1234567
	cfg.Station.Radio = node.RadioConfig{Preset: "mmdvm", MMDVM: &node.MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}})

	var info node.DialPlanInfo
	if c := e.do("admin", "GET", "/api/dialplan", nil, &info); c != 200 {
		t.Fatalf("get: %d", c)
	}
	if !info.DMR || info.Analog || !info.ModeSwitch || info.Unlink != 4000 || info.StationID != 1234567 || len(info.Modes) != 10 {
		t.Fatalf("defaults %+v", info)
	}
	if r := info.Modes[3]; r.Mode != mode.YSF || r.Code != 9004 || r.Digits != 5 || r.Prefix != 7 {
		t.Errorf("ysf row %+v", r)
	}
	if r := info.Modes[0]; r.Mode != mode.BM || r.Digits != 0 || r.Prefix != 0 {
		t.Errorf("bm row %+v", r)
	}

	off := false
	good := mode.DialPlan{ModeSwitch: &off, SwitchIDs: []uint32{7654321}, UnlinkTG: 4100,
		Codes: map[string]uint32{mode.YSF: 9100}, Prefixes: map[string]uint32{mode.AllStar: 8}}
	if c := e.do("admin", "PUT", "/api/dialplan", good, &info); c != 200 {
		t.Fatalf("put: %d", c)
	}
	if info.ModeSwitch || info.Unlink != 4100 || info.Modes[3].Code != 9100 || info.Modes[7].Prefix != 8 {
		t.Errorf("saved %+v", info)
	}

	var bad struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	}
	c := e.do("admin", "PUT", "/api/dialplan", mode.DialPlan{UnlinkTG: 9990, Codes: map[string]uint32{mode.BM: 9002}}, &bad)
	if c != 400 || bad.Code != "invalid" || bad.Fields["unlinkTg"] == "" || bad.Fields["codes."+mode.BM] == "" {
		t.Fatalf("bad plan: %d %+v", c, bad)
	}
	if c := e.do("admin", "GET", "/api/dialplan", nil, &info); c != 200 || info.Unlink != 4100 {
		t.Errorf("a refused plan changed the saved one: %d %+v", c, info)
	}
	expectErr(t, e, "viewer", "GET", "/api/dialplan", nil, 403, "forbidden")
	expectErr(t, e, "viewer", "PUT", "/api/dialplan", good, 403, "forbidden")
}

// A sound-chip node (no MMDVM hat) has a dial plan too: it reads and saves
// without any DMR data, and a plan that is fine for DTMF validates.
func TestDialPlanAPISoundChip(t *testing.T) {
	e := newEnv(t, opts{nodeCfg: testNodeConfig()})
	var info node.DialPlanInfo
	if c := e.do("admin", "GET", "/api/dialplan", nil, &info); c != 200 {
		t.Fatalf("get: %d", c)
	}
	if info.DMR || !info.Analog || !info.ModeSwitch || !info.Announce || len(info.Modes) != 10 || info.Modes[3].Code != 9004 {
		t.Fatalf("sound-chip defaults %+v", info)
	}
	off := false
	plan := mode.DialPlan{ModeSwitch: &off, Announce: &off, Codes: map[string]uint32{mode.YSF: 9100}}
	if c := e.do("admin", "PUT", "/api/dialplan", plan, &info); c != 200 {
		t.Fatalf("put: %d", c)
	}
	if info.DMR || !info.Analog || info.ModeSwitch || info.Announce || info.Modes[3].Code != 9100 {
		t.Errorf("saved %+v", info)
	}
	expectErr(t, e, "viewer", "GET", "/api/dialplan", nil, 403, "forbidden")
}
