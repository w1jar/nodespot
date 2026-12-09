package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/qsolog"
)

type qsoOut struct {
	ID         int64  `json:"id"`
	Call       string `json:"call"`
	TimeOn     string `json:"timeOn"`
	TimeOff    string `json:"timeOff"`
	ExportedAt string `json:"exportedAt"`
	ExistingID int64  `json:"existingId"`
}

func TestQSOFlow(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	expectErr(t, e, "", "GET", "/api/qso", nil, 401, "unauthorized")

	// Start an open QSO (no call yet), then name it and end it.
	var a qsoOut
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "link": "1999"}, &a); c != 201 || a.TimeOff != "" {
		t.Fatalf("start: %d %+v", c, a)
	}
	expectErr(t, e, "admin", "POST", "/api/qso/"+itoa(a.ID)+"/end", nil, 400, "bad_request") // no call
	if c := e.do("admin", "PUT", "/api/qso/"+itoa(a.ID), map[string]any{"timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "link": "1999", "call": "n0call"}, &a); c != 200 || a.Call != "N0CALL" {
		t.Fatalf("put: %d %+v", c, a)
	}
	var open struct {
		Items []qsoOut
		Total int
	}
	e.do("admin", "GET", "/api/qso?open=1", nil, &open)
	if open.Total != 1 {
		t.Fatalf("open: %+v", open)
	}
	expectErr(t, e, "admin", "POST", "/api/qso/"+itoa(a.ID)+"/end", nil, 400, "band_required") // no band
	expectErr(t, e, "admin", "PUT", "/api/qso/"+itoa(a.ID), map[string]any{"timeOn": "2026-12-09T14:03:21Z", "timeOff": "2026-12-09T14:05:00Z", "mode": "allstar", "call": "N0CALL"}, 400, "band_required")
	if c := e.do("admin", "PUT", "/api/qso/"+itoa(a.ID), map[string]any{"timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "link": "1999", "call": "n0call", "freqMHz": 438.8}, &a); c != 200 {
		t.Fatalf("put band: %d", c) // an open QSO may be saved with a frequency; the band follows
	}
	if c := e.do("admin", "POST", "/api/qso/"+itoa(a.ID)+"/end", nil, &a); c != 200 || a.TimeOff == "" {
		t.Fatalf("end: %d %+v", c, a)
	}
	e.do("admin", "GET", "/api/qso?open=1", nil, &open)
	if open.Total != 0 {
		t.Fatal("still open")
	}

	// Duplicate: 409 with the existing id, unless forced.
	var dup qsoOut
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T14:03:21Z", "mode": "allstar"}, &dup); c != 409 || dup.ExistingID != a.ID {
		t.Fatalf("dup: %d %+v", c, dup)
	}
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "force": true}, nil); c != 201 { // open, no band: allowed
		t.Fatalf("force: %d", c)
	}
	expectErr(t, e, "admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T15:00:00Z", "mode": "morse"}, 400, "bad_request")

	// Export marks only with the header; mark=0 never.
	code, body, h := e.raw("GET", "/api/qso/export?format=adif&mark=0", nil, e.ck["admin"], nil)
	if code != 200 || !strings.Contains(string(body), "<CALL:6>N0CALL") || !strings.Contains(h.Get("Content-Disposition"), ".adi") || h.Get("X-QSO-Count") != "1" {
		t.Fatalf("export: %d %s %v", code, body, h)
	}
	if code, _, _ = e.raw("GET", "/api/qso/export?since=last", nil, e.ck["admin"], nil); code != 403 {
		t.Fatalf("marking without header: %d", code)
	}
	code, _, _ = e.raw("GET", "/api/qso/export?since=last&format=csv", nil, e.ck["admin"], map[string]string{"X-nodespot": "1"})
	if code != 200 {
		t.Fatal(code)
	}
	var left struct{ Total int }
	e.do("admin", "GET", "/api/qso?since=last&ended=1", nil, &left)
	if left.Total != 0 {
		t.Fatalf("pending after export: %d", left.Total)
	}

	var def map[string]any
	if c := e.do("admin", "GET", "/api/qso/defaults", nil, &def); c != 200 {
		t.Fatal(c)
	}
	if c := e.do("admin", "DELETE", "/api/qso/"+itoa(a.ID), nil, nil); c != 204 {
		t.Fatal(c)
	}
	expectErr(t, e, "admin", "GET", "/api/qso/"+itoa(a.ID), nil, 404, "not_found")
}

type hamdbSet map[string]string

func (s hamdbSet) GetSetting(k string) (string, error) { return s[k], nil }
func (s hamdbSet) SetSetting(k, v string) error        { s[k] = v; return nil }

// hamdbWithCache is a hamdb.org lookup that is on and holds the given answers (call to grid) in its cache.
func hamdbWithCache(t *testing.T, grids map[string]string) *hamdb.Manager {
	t.Helper()
	dir := t.TempDir()
	var es []string
	for c, g := range grids {
		es = append(es, fmt.Sprintf(`%q:{"f":true,"fn":"Pat","n":"Pat Example","g":%q,"at":%d}`, c, g, time.Now().Unix()))
	}
	if err := os.WriteFile(filepath.Join(dir, hamdb.FileName), []byte(`{"entries":{`+strings.Join(es, ",")+`}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return hamdb.New(hamdb.Options{Dir: dir, Settings: hamdbSet{hamdb.SettingKey: "true"}})
}

func TestQSOGridFromHamDB(t *testing.T) {
	t.Parallel()
	// N0CALL is the station; its own grid comes from HamDB, not from the last QSO.
	e := newEnv(t, opts{hamdb: hamdbWithCache(t, map[string]string{"N0CALL": "AA00AA", "K1ABC": "BB11bb"})})
	e.do("admin", "POST", "/api/qso", map[string]any{"call": "N2CALL", "timeOn": "2026-12-09T13:00:00Z", "mode": "bm", "myGrid": "CC22cc"}, nil)
	var def struct {
		GridSquare string `json:"gridSquare"`
	}
	if c := e.do("admin", "GET", "/api/qso/defaults", nil, &def); c != 200 || def.GridSquare != "AA00aa" {
		t.Fatalf("defaults: %d %+v", c, def)
	}
	// A new QSO gets the grid of its call from the cache; a typed grid is kept.
	var a struct {
		ID   int64  `json:"id"`
		Grid string `json:"grid"`
	}
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "k1abc", "timeOn": "2026-12-09T14:00:00Z", "mode": "bm"}, &a); c != 201 || a.Grid != "BB11bb" {
		t.Fatalf("create: %d %+v", c, a)
	}
	var b struct{ Grid string }
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "K1ABC", "timeOn": "2026-12-09T15:00:00Z", "mode": "bm", "grid": "dd33"}, &b); c != 201 || b.Grid != "DD33" {
		t.Fatalf("typed: %d %+v", c, b)
	}
	// A QSO started without a call gets it when the call is set.
	var o struct {
		ID   int64  `json:"id"`
		Grid string `json:"grid"`
	}
	e.do("admin", "POST", "/api/qso", map[string]any{"timeOn": "2026-12-09T16:00:00Z", "mode": "bm"}, &o)
	if c := e.do("admin", "PUT", "/api/qso/"+itoa(o.ID), map[string]any{"timeOn": "2026-12-09T16:00:00Z", "mode": "bm", "call": "K1ABC"}, &o); c != 200 || o.Grid != "BB11bb" {
		t.Fatalf("put: %d %+v", c, o)
	}
	expectErr(t, e, "admin", "POST", "/api/qso", map[string]any{"call": "N3CALL", "timeOn": "2026-12-09T17:00:00Z", "mode": "bm", "grid": "ZZ99"}, 400, "bad_request")

	// Without HamDB the last QSO's grid is the default.
	e2 := newEnv(t, opts{})
	e2.do("admin", "POST", "/api/qso", map[string]any{"call": "N2CALL", "timeOn": "2026-12-09T13:00:00Z", "mode": "bm", "myGrid": "CC22cc"}, nil)
	if e2.do("admin", "GET", "/api/qso/defaults", nil, &def); def.GridSquare != "CC22cc" {
		t.Fatalf("fallback: %+v", def)
	}
}

// A call that HamDB does not know yet is looked up in the background; the grid is stored when the answer arrives.
func TestQSOGridArrivesLater(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"hamdb":{"callsign":{"fname":"PAT","name":"EXAMPLE","addr2":"TOWN","state":"XX","country":"United States","grid":"aa00aa"},"messages":{"status":"OK"}}}`)
	}))
	defer srv.Close()
	hd := hamdb.New(hamdb.Options{Dir: t.TempDir(), BaseURL: srv.URL, Settings: hamdbSet{hamdb.SettingKey: "true"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := newEnv(t, opts{hamdb: hd})
	var a struct {
		ID   int64  `json:"id"`
		Grid string `json:"grid"`
	}
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N4NEW", "timeOn": "2026-12-09T14:00:00Z", "mode": "bm"}, &a); c != 201 || a.Grid != "" {
		t.Fatalf("create: %d %+v", c, a)
	}
	go hd.Run(ctx)
	for i := 0; i < 100; i++ {
		e.do("admin", "GET", "/api/qso/"+itoa(a.ID), nil, &a)
		if a.Grid != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.Grid != "AA00aa" {
		t.Fatalf("grid never arrived: %+v", a)
	}
}

// The station's own call (also with a suffix) never gets a grid from HamDB, and such a QSO is not refused.
func TestQSONoGridForOwnCall(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{hamdb: hamdbWithCache(t, map[string]string{"N0CALL": "AA00AA", "K1ABC": "BB11bb"})})
	for i, call := range []string{"N0CALL", "n0call/p", "N0CALL-L", "VE3/N0CALL"} {
		var q struct{ Grid string }
		body := map[string]any{"call": call, "timeOn": fmt.Sprintf("2026-12-09T14:0%d:00Z", i), "mode": "bm"}
		if c := e.do("admin", "POST", "/api/qso", body, &q); c != 201 || q.Grid != "" {
			t.Fatalf("%s: %d %+v", call, c, q)
		}
	}
	var q struct{ Grid string }
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "K1ABC", "timeOn": "2026-12-09T15:00:00Z", "mode": "bm"}, &q); c != 201 || q.Grid != "BB11bb" {
		t.Fatalf("other call: %d %+v", c, q)
	}
	// A typed grid on an own call is kept.
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T16:00:00Z", "mode": "bm", "grid": "dd33"}, &q); c != 201 || q.Grid != "DD33" {
		t.Fatalf("typed: %d %+v", c, q)
	}
	var def struct {
		OwnCalls, OwnIds []string
	}
	if c := e.do("admin", "GET", "/api/qso/defaults", nil, &def); c != 200 || !slices.Contains(def.OwnCalls, "N0CALL") || !slices.Contains(def.OwnIds, "1234567") {
		t.Fatalf("defaults: %d %+v", c, def)
	}
}

func TestQSONoBandFilterAndExport(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	add := func(call, on, band string) {
		b := map[string]any{"call": call, "timeOn": on, "mode": "bm", "tg": "91"}
		if band != "" {
			b["band"] = band
			b["timeOff"] = on[:15] + "9:00Z"
		}
		if c := e.do("admin", "POST", "/api/qso", b, nil); c != 201 {
			t.Fatalf("add %s: %d", call, c)
		}
	}
	add("K1ABC", "2026-12-09T14:00:00Z", "70cm")
	// an ended QSO with no band cannot be created through the API; make one the way an old version did
	off := time.Date(2026, 12, 9, 15, 1, 0, 0, time.UTC)
	if _, err := e.st.AddQSO(qsolog.QSO{Call: "N2CALL", TimeOn: off.Add(-time.Minute), TimeOff: &off, Mode: "bm"}, true); err != nil {
		t.Fatal(err)
	}
	var l struct{ Total int }
	e.do("admin", "GET", "/api/qso?noband=1", nil, &l)
	if l.Total != 1 {
		t.Fatalf("noband: %d", l.Total)
	}
	hdr := map[string]string{"X-nodespot": "1"}
	code, body, h := e.raw("GET", "/api/qso/export?ended=1&skipNoBand=1", nil, e.ck["admin"], hdr)
	if code != 200 || h.Get("X-QSO-Count") != "1" || strings.Contains(string(body), "N2CALL") {
		t.Fatalf("skip: %d %s %v", code, body, h)
	}
	var left struct{ Total int }
	e.do("admin", "GET", "/api/qso?since=last&ended=1", nil, &left)
	if left.Total != 1 {
		t.Fatalf("the skipped QSO must stay unexported: %d", left.Total)
	}
}

func TestQSODefaultsLastBand(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var d struct {
		LastBand    string  `json:"lastBand"`
		LastFreqMHz float64 `json:"lastFreqMHz"`
	}
	e.do("admin", "GET", "/api/qso/defaults", nil, &d)
	if d.LastBand != "" {
		t.Fatalf("empty log: %+v", d)
	}
	e.do("admin", "POST", "/api/qso", map[string]any{"call": "K1ABC", "timeOn": "2026-12-09T14:00:00Z", "mode": "bm", "freqMHz": 145.5}, nil)
	e.do("admin", "POST", "/api/qso", map[string]any{"call": "K2ABC", "timeOn": "2026-12-09T15:00:00Z", "mode": "bm"}, nil) // no band: skipped
	e.do("admin", "GET", "/api/qso/defaults", nil, &d)
	if d.LastBand != "2m" || d.LastFreqMHz != 145.5 {
		t.Fatalf("defaults: %+v", d)
	}
}

// The lookup for the log dialogs: the radioid.net list first (a first name), then the hamdb.org cache (name and grid);
// never the station's own call, never a request to hamdb.org.
func TestQSOLookup(t *testing.T) {
	t.Parallel()
	hd := hamdbWithCache(t, map[string]string{"N0CALL": "AA00AA", "K1ABC": "BB11bb", "N1CALL": "CC22cc"})
	e := newEnv(t, opts{radioid: fakeRadioID(t), hamdb: hd})
	expectErr(t, e, "", "GET", "/api/qso/lookup?call=K1ABC", nil, 401, "unauthorized")
	type res struct{ Name, Grid, Source string }
	get := func(call string) res {
		t.Helper()
		var r res
		if c := e.do("admin", "GET", "/api/qso/lookup?call="+call, nil, &r); c != 200 {
			t.Fatalf("lookup %s: %d", call, c)
		}
		return r
	}
	if r := get("k1abc"); r.Name != "Pat" || r.Grid != "BB11bb" || r.Source != "hamdb.org" { // only in the hamdb.org cache
		t.Fatalf("hamdb: %+v", r)
	}
	if r := get("N1CALL-L"); r.Name != "Sam" || r.Grid != "CC22cc" || r.Source != "radioid.net" { // the user list names it, hamdb.org gives the grid
		t.Fatalf("radioid: %+v", r)
	}
	for _, c := range []string{"N0CALL", "n0call/p", "N0CALL-L"} { // the station itself
		if r := get(c); r.Name != "" || r.Grid != "" {
			t.Fatalf("own call %s: %+v", c, r)
		}
	}
	for _, c := range []string{"N9NONE", "", "x", "12345"} { // unknown or not a call: empty, not an error
		if r := get(c); r.Name != "" || r.Grid != "" {
			t.Fatalf("unknown %q: %+v", c, r)
		}
	}
	if st := hd.Status(); st.Today != 0 {
		t.Fatalf("a lookup made hamdb.org requests: %+v", st)
	}
	// Without either list the answer is empty.
	e2 := newEnv(t, opts{})
	var r res
	if c := e2.do("admin", "GET", "/api/qso/lookup?call=K1ABC", nil, &r); c != 200 || r.Name != "" {
		t.Fatalf("no lists: %d %+v", c, r)
	}
}

// A QSO added by hand needs a mode: the server does not guess one, so ADIF always has a valid MODE. (The Add button
// of the log page once sent none and got "unknown mode".)
func TestQSOManualAddNeedsMode(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	body := map[string]any{"call": "K1ABC", "timeOn": "2026-12-09T14:00:00Z", "timeOff": "2026-12-09T14:02:00Z", "freqMHz": 145.5}
	expectErr(t, e, "admin", "POST", "/api/qso", body, 400, "bad_request")
	body["mode"] = "fm"
	var a qsoOut
	if c := e.do("admin", "POST", "/api/qso", body, &a); c != 201 || a.TimeOff == "" {
		t.Fatalf("add: %d %+v", c, a)
	}
	code, out, _ := e.raw("GET", "/api/qso/export?format=adif&mark=0", nil, e.ck["admin"], nil)
	if code != 200 || !strings.Contains(string(out), "<MODE:2>FM") || !strings.Contains(string(out), "<CALL:5>K1ABC") {
		t.Fatalf("export: %d %s", code, out)
	}
}
