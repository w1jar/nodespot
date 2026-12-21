package api_test

import (
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/schedules"
)

// DMR+ connections over the API: presets, add, rename, the checks, statics of
// a connection, and the delete cascade (favorites removed, schedules switched
// off, hidden entry dropped).
func TestConnectionsCRUD(t *testing.T) {
	t.Parallel()
	cfg := testNodeConfig()
	cfg.Station.DMRID = 1234567
	e := newEnv(t, opts{nodeCfg: cfg, schedules: true})

	var presets []map[string]any
	if c := e.do("admin", "GET", "/api/connections/presets", nil, &presets); c != 200 || len(presets) != 8 || presets[0]["id"] != "freestar" || presets[len(presets)-1]["id"] != "custom" {
		t.Fatalf("presets: %d %v", c, presets)
	}
	ids := map[string]bool{}
	for _, p := range presets {
		ids[p["id"].(string)] = true
	}
	for _, id := range []string{"ipsc2", "ipsc3-vkdmr", "ipsc3-zl", "ipsc3-uk", "ipsc3-us", "ipsc3-freedmr-uk"} {
		if !ids[id] {
			t.Fatalf("presets: no %s in %v", id, presets)
		}
	}
	var modes []node.ModeInfo
	e.do("admin", "GET", "/api/modes", nil, &modes)
	for _, m := range modes {
		if mode.IsDMRPlus(m.Name) {
			t.Fatalf("a fresh node has a connection: %v", m.Name)
		}
	}

	var a, b mode.Connection
	if c := e.do("admin", "POST", "/api/connections", map[string]string{"preset": "ipsc2", "name": "DMR+ IPSC2"}, &a); c != 201 || a.Name != "DMR+ IPSC2" || !mode.IsDMRPlus(a.ID) {
		t.Fatalf("add: %d %+v", c, a)
	}
	if c := e.do("admin", "POST", "/api/connections", map[string]string{"preset": "freestar"}, &b); c != 201 || b.Name != "FreeSTAR" || b.ID == a.ID {
		t.Fatalf("add 2: %d %+v", c, b)
	}
	expectErr(t, e, "admin", "POST", "/api/connections", map[string]string{"preset": "custom", "name": "freestar"}, 409, "node_refused")
	expectErr(t, e, "admin", "PATCH", "/api/connections/bm", map[string]string{"name": "x"}, 400, "bad_mode")

	modes = nil
	e.do("admin", "GET", "/api/modes", nil, &modes)
	seen := map[string]node.ModeInfo{}
	for _, m := range modes {
		seen[m.Name] = m
	}
	if m := seen[b.ID]; m.Base != "dmr" || m.Title != "FreeSTAR" || m.Conn == nil {
		t.Errorf("modes entry %+v", m)
	}
	var cn mode.Connection
	if c := e.do("admin", "PATCH", "/api/connections/"+a.ID, map[string]string{"name": "IPSC2 East"}, &cn); c != 200 || cn.Name != "IPSC2 East" {
		t.Fatalf("rename: %d %+v", c, cn)
	}

	// Statics of one connection, by its ID with a colon in the path.
	var st node.DMRStatics
	if c := e.do("admin", "POST", "/api/modes/"+b.ID+"/statics", map[string]int{"slot": 2, "group": 91}, &st); c != 200 || len(st.Statics) != 1 {
		t.Fatalf("statics: %d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/modes/bm/statics", map[string]int{"slot": 2, "group": 91}, 400, "bad_mode")

	// Things that hang on the connection outside the node.
	var fav api.FavoriteJSON
	if c := e.do("admin", "POST", "/api/favorites", map[string]string{"mode": b.ID, "target": "91"}, &fav); c != 201 {
		t.Fatalf("favorite: %d", c)
	}
	var sc schedules.Schedule
	if c := e.do("admin", "POST", "/api/schedules", schedBody(map[string]any{"mode": b.ID, "target": "91"}), &sc); c != 201 {
		t.Fatalf("schedule: %d", c)
	}
	e.do("admin", "PUT", "/api/settings/hidden-modes", map[string]any{"hiddenModes": []string{b.ID, "ysf"}}, nil)
	e.do("admin", "PUT", "/api/settings/mode-order", map[string]any{"modeOrder": []string{"ysf", b.ID, "p25"}}, nil)

	if c := e.do("admin", "DELETE", "/api/connections/"+b.ID, nil, nil); c != 204 {
		t.Fatalf("delete: %d", c)
	}
	var favs []api.FavoriteJSON
	e.do("admin", "GET", "/api/favorites", nil, &favs)
	for _, f := range favs {
		if f.Mode == b.ID {
			t.Errorf("favorite kept: %+v", f)
		}
	}
	var got schedules.Snapshot
	e.do("admin", "GET", "/api/schedules", nil, &got)
	if len(got.Schedules) != 1 || got.Schedules[0].Enabled || got.Schedules[0].Mode != b.ID {
		t.Errorf("schedule: %+v", got.Schedules)
	}
	var set api.SettingsJSON
	e.do("admin", "GET", "/api/settings", nil, &set)
	if len(set.HiddenModes) != 1 || set.HiddenModes[0] != "ysf" {
		t.Errorf("hidden: %v", set.HiddenModes)
	}
	if len(set.ModeOrder) != 2 || set.ModeOrder[0] != "ysf" || set.ModeOrder[1] != "p25" {
		t.Errorf("order: %v", set.ModeOrder)
	}
	modes = nil
	e.do("admin", "GET", "/api/modes", nil, &modes)
	for _, m := range modes {
		if m.Name == b.ID {
			t.Error("the connection is still listed")
		}
	}
	if c := e.do("admin", "DELETE", "/api/connections/"+b.ID, nil, nil); c != 409 {
		t.Errorf("delete again: %d", c)
	}
}
