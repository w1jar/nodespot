package api_test

import (
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
)

// DMR+ static talkgroups over the API: add, list in the modes, remove, and
// the checks before the node is asked.
func TestDMRStatic(t *testing.T) {
	t.Parallel()
	cfg := testNodeConfig()
	cfg.Station.Radio = node.RadioConfig{Preset: "mmdvm", MMDVM: &node.MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	cfg.Connections = []mode.Connection{{ID: mode.DMR, Name: "DMR+"}}
	cfg.Modes[mode.DMR] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "address": "master.example.net"}}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}})

	var st node.DMRStatics
	if c := e.do("admin", "POST", "/api/dmr/static", map[string]int{"slot": 1, "group": 91}, &st); c != 200 || len(st.Statics) != 1 {
		t.Fatalf("add: %d %+v", c, st)
	}
	// This node has no duplex hat in the test: every static is on TS2.
	if c := e.do("admin", "POST", "/api/dmr/static", map[string]int{"slot": 2, "group": 12}, &st); c != 200 || len(st.Statics) != 2 || st.Duplex {
		t.Fatalf("add a second: %d %+v", c, st)
	}
	var modes []node.ModeInfo
	if c := e.do("admin", "GET", "/api/modes", nil, &modes); c != 200 {
		t.Fatalf("modes: %d", c)
	}
	for _, m := range modes {
		if m.Name == mode.DMR && len(m.Statics) != 2 {
			t.Errorf("modes: statics %+v", m.Statics)
		}
	}
	if c := e.do("admin", "DELETE", "/api/dmr/static/1/91", nil, &st); c != 200 || len(st.Statics) != 1 || st.Statics[0].Slot != 2 || st.Statics[0].TG != 12 {
		t.Fatalf("remove: %d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/dmr/static", map[string]int{"slot": 3, "group": 91}, 400, "bad_slot")
	expectErr(t, e, "admin", "POST", "/api/dmr/static", map[string]int{"slot": 2, "group": 0}, 400, "bad_group")
	expectErr(t, e, "admin", "DELETE", "/api/dmr/static/2/x", nil, 400, "bad_group")
}
