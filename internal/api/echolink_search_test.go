package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestEchoLinkSearch(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	if c := e.do("", "GET", "/api/echolink/search?q=n0", nil, nil); c != 401 {
		t.Fatalf("anonymous: %d", c)
	}
	var r mode.DirResult
	for _, role := range []string{"admin"} {
		if c := e.do(role, "GET", "/api/echolink/search?q=n0", nil, &r); c != 200 || r.Loaded || r.Results == nil || len(r.Results) != 0 {
			t.Fatalf("%s before login: %d %+v", role, c, r)
		}
	}
	expectErr(t, e, "admin", "GET", "/api/echolink/search?q=x&limit=0", nil, 400, "bad_request")
	expectErr(t, e, "admin", "GET", "/api/echolink/search?q=x&limit=ten", nil, 400, "bad_request")

	put := mode.Settings{Values: map[string]string{"callsign": "N0CALL-L", "password": "echo-pass"}}
	if c := e.do("admin", "PUT", "/api/modes/echolink", put, nil); c != 200 {
		t.Fatal(c)
	}
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "echolink"}, nil); c != 200 {
		t.Fatalf("select: %d", c)
	}
	e.fake(mode.EchoLink).SetDirectory([]mode.DirEntry{
		{Node: 1997, Callsign: "N0CALL-L", Location: "Springfield, ST", Status: "online", Kind: "link"},
		{Node: 9999, Callsign: "*ECHOTEST*", Location: "Test server", Status: "online", Kind: "conference"},
		{Node: 2001, Callsign: "N1CALL-R", Location: "Shelbyville, XX", Status: "busy", Kind: "repeater"},
		{Node: 2002, Callsign: "*TEST*", Location: "Test conference", Status: "online", Kind: "conference"},
	})
	if c := e.do("admin", "GET", "/api/echolink/search?q=n1", nil, &r); c != 200 || !r.Loaded || len(r.Results) != 1 || r.Results[0].Node != 2001 || r.Results[0].Kind != "repeater" || r.Results[0].Status != "busy" {
		t.Fatalf("search: %d %+v", c, r)
	}
	e.do("admin", "GET", "/api/echolink/search?q=test&limit=1", nil, &r)
	if len(r.Results) != 1 || r.Results[0].Callsign != "*TEST*" {
		t.Fatalf("limit: %+v", r)
	}
	e.do("admin", "GET", "/api/echolink/search?q=20", nil, &r)
	if len(r.Results) != 2 {
		t.Fatalf("node prefix: %+v", r)
	}
	e.stopNode()
	expectErr(t, e, "admin", "GET", "/api/echolink/search?q=n0", nil, 503, "node_unavailable")
}

func TestHiddenModes(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var s api.SettingsJSON
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || s.HiddenModes == nil || len(s.HiddenModes) != 0 {
		t.Fatalf("fresh install hides nothing: %d %+v", c, s)
	}
	body := map[string]any{"hiddenModes": []string{"NXDN", "m17", "nxdn"}}
	if c := e.do("admin", "PUT", "/api/settings/hidden-modes", body, &s); c != 200 || len(s.HiddenModes) != 2 || s.HiddenModes[0] != "m17" || s.HiddenModes[1] != "nxdn" {
		t.Fatalf("put: %d %+v", c, s)
	}
	s = api.SettingsJSON{}
	if e.do("admin", "GET", "/api/settings", nil, &s); len(s.HiddenModes) != 2 {
		t.Fatalf("persisted: %+v", s)
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/hidden-modes", map[string]any{}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/hidden-modes", map[string]any{"hiddenModes": []string{"Bad Name!"}}, 400, "bad_request")
	many := make([]string, 33)
	for i := range many {
		many[i] = "m" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/hidden-modes", map[string]any{"hiddenModes": many}, 400, "bad_request")
	// Hiding keeps the mode: its settings and status are unchanged.
	var mods []map[string]any
	if c := e.do("admin", "GET", "/api/modes", nil, &mods); c != 200 || len(mods) == 0 {
		t.Fatalf("modes: %d", c)
	}
	if c := e.do("admin", "PUT", "/api/settings/hidden-modes", map[string]any{"hiddenModes": []string{}}, &s); c != 200 || len(s.HiddenModes) != 0 {
		t.Fatalf("show all: %d %+v", c, s)
	}
}

func TestAddedModes(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var s api.SettingsJSON
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || s.AddedModes == nil || len(*s.AddedModes) != 0 {
		t.Fatalf("a new node starts with an empty row: %d %+v", c, s)
	}
	body := map[string]any{"addedModes": []string{"NXDN", "m17", "nxdn", "bm"}}
	if c := e.do("admin", "PUT", "/api/settings/added-modes", body, &s); c != 200 || s.AddedModes == nil || strings.Join(*s.AddedModes, ",") != "nxdn,m17,bm" {
		t.Fatalf("put: %d %+v", c, s)
	}
	s = api.SettingsJSON{}
	if e.do("admin", "GET", "/api/settings", nil, &s); s.AddedModes == nil || len(*s.AddedModes) != 3 {
		t.Fatalf("persisted: %+v", s)
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/added-modes", map[string]any{}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/added-modes", map[string]any{"addedModes": []string{"Bad Name!"}}, 400, "bad_request")
	if c := e.do("", "PUT", "/api/settings/added-modes", body, nil); c != 401 {
		t.Fatalf("anonymous: %d", c)
	}
	if c := e.do("admin", "PUT", "/api/settings/added-modes", map[string]any{"addedModes": []string{}}, &s); c != 200 || s.AddedModes == nil || len(*s.AddedModes) != 0 {
		t.Fatalf("empty: %d %+v", c, s)
	}
}

func TestModeOrder(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var s api.SettingsJSON
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || s.ModeOrder == nil || len(s.ModeOrder) != 0 {
		t.Fatalf("fresh install has no order: %d %+v", c, s)
	}
	// The order is kept as given; names are lower-cased and the first mention wins.
	body := map[string]any{"modeOrder": []string{"NXDN", "m17", "nxdn", "bm"}}
	if c := e.do("admin", "PUT", "/api/settings/mode-order", body, &s); c != 200 || strings.Join(s.ModeOrder, ",") != "nxdn,m17,bm" {
		t.Fatalf("put: %d %+v", c, s)
	}
	s = api.SettingsJSON{}
	if e.do("admin", "GET", "/api/settings", nil, &s); strings.Join(s.ModeOrder, ",") != "nxdn,m17,bm" {
		t.Fatalf("persisted: %+v", s)
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/mode-order", map[string]any{}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/mode-order", map[string]any{"modeOrder": []string{"Bad Name!"}}, 400, "bad_request")
	many := make([]string, 65)
	for i := range many {
		many[i] = "m" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/mode-order", map[string]any{"modeOrder": many}, 400, "bad_request")
	if c := e.do("admin", "PUT", "/api/settings/mode-order", map[string]any{"modeOrder": []string{}}, &s); c != 200 || len(s.ModeOrder) != 0 {
		t.Fatalf("reset: %d %+v", c, s)
	}
}

func TestTalkKeys(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	get := func() (s api.SettingsJSON) { e.do("admin", "GET", "/api/settings", nil, &s); return }
	if s := get(); s.HoldToTalk || !s.SpaceHolds {
		t.Fatalf("fresh install: hold %v space %v, want false true", s.HoldToTalk, s.SpaceHolds)
	}
	var s api.SettingsJSON
	if c := e.do("admin", "PUT", "/api/settings/talk-keys", map[string]any{"holdToTalk": true}, &s); c != 200 || !s.HoldToTalk || !s.SpaceHolds {
		t.Fatalf("hold on: %d %+v", c, s)
	}
	// One at a time: the other keeps its value.
	if c := e.do("admin", "PUT", "/api/settings/talk-keys", map[string]any{"spaceHolds": false}, &s); c != 200 || !s.HoldToTalk || s.SpaceHolds {
		t.Fatalf("space off: %d %+v", c, s)
	}
	if s := get(); !s.HoldToTalk || s.SpaceHolds {
		t.Fatalf("persisted: %+v", s)
	}
	e.do("admin", "PUT", "/api/settings/talk-keys", map[string]any{"holdToTalk": false, "spaceHolds": true}, &s)
	if s := get(); s.HoldToTalk || !s.SpaceHolds {
		t.Fatalf("back: %+v", s)
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/talk-keys", map[string]any{}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/talk-keys", map[string]any{"holdToTalk": "yes"}, 400, "bad_request")
}

func TestStaticOrder(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var s api.SettingsJSON
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || s.StaticOrder == nil || len(s.StaticOrder) != 0 {
		t.Fatalf("fresh install has no order: %d %+v", c, s)
	}
	// One mode at a time, kept as given; the first mention wins.
	body := map[string]any{"mode": "BM", "order": []uint32{3125, 91, 3125, 3100}}
	if c := e.do("admin", "PUT", "/api/settings/static-order", body, &s); c != 200 || fmt.Sprint(s.StaticOrder["bm"]) != "[3125 91 3100]" {
		t.Fatalf("put: %d %+v", c, s)
	}
	e.do("admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "tgif", "order": []uint32{31665}}, &s)
	s = api.SettingsJSON{}
	if e.do("admin", "GET", "/api/settings", nil, &s); fmt.Sprint(s.StaticOrder) != "map[bm:[3125 91 3100] tgif:[31665]]" {
		t.Fatalf("persisted: %+v", s)
	}
	expectErr(t, e, "admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "bm"}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "Bad Name!", "order": []uint32{91}}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "bm", "order": []uint32{0}}, 400, "bad_request")
	expectErr(t, e, "admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "bm", "order": []uint32{16777216}}, 400, "bad_request")
	// An empty order goes back to the order by number.
	s = api.SettingsJSON{}
	if c := e.do("admin", "PUT", "/api/settings/static-order", map[string]any{"mode": "bm", "order": []uint32{}}, &s); c != 200 || fmt.Sprint(s.StaticOrder) != "map[tgif:[31665]]" {
		t.Fatalf("reset: %d %+v", c, s)
	}
}
