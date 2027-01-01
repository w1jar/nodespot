package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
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

// liveHamdb is a hamdb.org lookup that is on and asks a fake server (call to JSON of the callsign object; others are
// not found). hits counts the requests; delay holds each answer back.
type liveHamdb struct {
	*hamdb.Manager
	url   string
	hits  atomic.Int32
	delay time.Duration
}

func newLiveHamdb(t *testing.T, known map[string]string) *liveHamdb {
	t.Helper()
	l := &liveHamdb{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.hits.Add(1)
		if l.delay > 0 {
			select {
			case <-time.After(l.delay):
			case <-r.Context().Done():
				return
			}
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v1, CALL, json, nodespot
		if len(parts) == 4 {
			if c, ok := known[parts[1]]; ok {
				fmt.Fprintf(w, `{"hamdb":{"callsign":%s,"messages":{"status":"OK"}}}`, c)
				return
			}
		}
		fmt.Fprint(w, `{"hamdb":{"callsign":{},"messages":{"status":"NOT_FOUND"}}}`)
	}))
	t.Cleanup(srv.Close)
	l.url = srv.URL
	l.Manager = hamdb.New(hamdb.Options{Dir: t.TempDir(), BaseURL: srv.URL, Settings: hamdbSet{hamdb.SettingKey: "true"}})
	return l
}

const livePat = `{"fname":"PAT","name":"EXAMPLE","addr2":"SPRINGFIELD","state":"XX","country":"United States","grid":"bb11bb"}`

type lookupRes struct{ Name, Grid, Source string }

func lookupGet(t *testing.T, e *env, call string) lookupRes {
	t.Helper()
	var r lookupRes
	if c := e.do("admin", "GET", "/api/qso/lookup?call="+call, nil, &r); c != 200 {
		t.Fatalf("lookup %s: %d", call, c)
	}
	return r
}

// The lookup for the log dialogs: the radioid.net list first (the full name), then hamdb.org (name and grid; the
// cache, else a live request); never the station's own call.
func TestQSOLookup(t *testing.T) {
	t.Parallel()
	hd := hamdbWithCache(t, map[string]string{"N0CALL": "AA00AA", "K1ABC": "BB11bb", "N1CALL": "CC22cc"})
	e := newEnv(t, opts{radioid: fakeRadioID(t), hamdb: hd})
	expectErr(t, e, "", "GET", "/api/qso/lookup?call=K1ABC", nil, 401, "unauthorized")
	get := func(call string) lookupRes { return lookupGet(t, e, call) }
	if r := get("k1abc"); r.Name != "Pat Example" || r.Grid != "BB11bb" || r.Source != "hamdb.org" { // only in the hamdb.org cache
		t.Fatalf("hamdb: %+v", r)
	}
	if r := get("%20N1CALL-L"); r.Name != "Sam Example" || r.Grid != "CC22cc" || r.Source != "radioid.net" { // the user list names it, hamdb.org gives the grid
		t.Fatalf("radioid: %+v", r)
	}
	for _, c := range []string{"N0CALL", "n0call/p", "N0CALL-L"} { // the station itself
		if r := get(c); r.Name != "" || r.Grid != "" {
			t.Fatalf("own call %s: %+v", c, r)
		}
	}
	for _, c := range []string{"", "x", "12345"} { // not a call: empty, not an error
		if r := get(c); r.Name != "" || r.Grid != "" {
			t.Fatalf("not a call %q: %+v", c, r)
		}
	}
	// Without either list the answer is empty.
	e2 := newEnv(t, opts{})
	if r := lookupGet(t, e2, "K1ABC"); r.Name != "" {
		t.Fatalf("no lists: %+v", r)
	}
}

// A call hamdb.org knows but that was never looked up is fetched on the spot (lowercase and padded as typed), once.
func TestQSOLookupLive(t *testing.T) {
	t.Parallel()
	hd := newLiveHamdb(t, map[string]string{"K1ABC": livePat})
	e := newEnv(t, opts{radioid: fakeRadioID(t), hamdb: hd.Manager})
	if r := lookupGet(t, e, "%20k1abc%20"); r.Name != "Pat Example" || r.Grid != "BB11bb" || r.Source != "hamdb.org" {
		t.Fatalf("live: %+v", r)
	}
	if r := lookupGet(t, e, "K1ABC"); r.Name != "Pat Example" || hd.hits.Load() != 1 { // cached
		t.Fatalf("again: %+v hits=%d", r, hd.hits.Load())
	}
	// In the radioid.net list: its name, hamdb.org's grid (no grid in the list).
	hd2 := newLiveHamdb(t, map[string]string{"N1CALL": livePat})
	e2 := newEnv(t, opts{radioid: fakeRadioID(t), hamdb: hd2.Manager})
	if r := lookupGet(t, e2, "N1CALL"); r.Name != "Sam Example" || r.Grid != "BB11bb" || r.Source != "radioid.net" {
		t.Fatalf("radioid+live: %+v", r)
	}
	// Unknown to both: empty, remembered as not found.
	if r := lookupGet(t, e, "N9NONE"); r.Name != "" || r.Grid != "" {
		t.Fatalf("unknown: %+v", r)
	}
	lookupGet(t, e, "N9NONE")
	if hd.hits.Load() != 2 {
		t.Fatalf("hits %d", hd.hits.Load())
	}
	// The switch off: no request at all.
	if err := hd.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if r := lookupGet(t, e, "N8NEW"); r.Name != "" || hd.hits.Load() != 2 {
		t.Fatalf("off: %+v hits=%d", r, hd.hits.Load())
	}
}

// QSO lookups are a person's action and pass the daily cap of the automatic lookups, which keep it.
func TestQSOLookupIgnoresDailyCap(t *testing.T) {
	t.Parallel()
	hd := newLiveHamdb(t, map[string]string{"K1ABC": livePat})
	// Fill the day: a cache file with hamdb.DailyMax requests in the last hour.
	dir := t.TempDir()
	var reqs []string
	for i := 0; i < hamdb.DailyMax; i++ {
		reqs = append(reqs, fmt.Sprint(time.Now().Add(-time.Hour).Unix()))
	}
	if err := os.WriteFile(filepath.Join(dir, hamdb.FileName), []byte(`{"entries":{},"reqs":[`+strings.Join(reqs, ",")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := hamdb.New(hamdb.Options{Dir: dir, BaseURL: hd.url, Settings: hamdbSet{hamdb.SettingKey: "true"}})
	if st := m.Status(); st.Today != hamdb.DailyMax {
		t.Fatalf("setup: %+v", st)
	}
	m.Lookup("N5ZZZ") // automatic: over the cap, not queued, so no request ever
	e := newEnv(t, opts{hamdb: m})
	if r := lookupGet(t, e, "K1ABC"); r.Name != "Pat Example" || r.Grid != "BB11bb" {
		t.Fatalf("at the cap: %+v", r)
	}
	if hd.hits.Load() != 1 {
		t.Fatalf("hits %d", hd.hits.Load())
	}
	if st := m.Status(); st.Today != hamdb.DailyMax+1 {
		t.Fatalf("status: %+v", st)
	}
}

// A slow hamdb.org does not hold the dialog: after a few seconds the answer is what is known (radioid.net's name).
func TestQSOLookupTimeout(t *testing.T) {
	t.Parallel()
	hd := newLiveHamdb(t, map[string]string{"N1CALL": livePat})
	hd.delay = time.Minute
	e := newEnv(t, opts{radioid: fakeRadioID(t), hamdb: hd.Manager})
	start := time.Now()
	r := lookupGet(t, e, "N1CALL")
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("waited %v", d)
	}
	if r.Name != "Sam Example" || r.Grid != "" || r.Source != "radioid.net" {
		t.Fatalf("timeout: %+v", r)
	}
	if r := lookupGet(t, e, "K1ABC"); r.Name != "" || r.Grid != "" { // nothing known: empty, still a 200
		t.Fatalf("timeout, unknown: %+v", r)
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

func (e *env) importADIF(role string, adif string) (int, map[string]any) {
	e.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	fw, _ := w.CreateFormFile("file", "log.adi")
	fw.Write([]byte(adif))
	w.Close()
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/qso/import", &b)
	req.Header.Set("X-nodespot", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	if c := e.ck[role]; c != "" {
		req.Header.Set("Cookie", auth.CookieNameHTTP+"="+c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestQSOImport(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	if c, _ := e.importADIF("", "<CALL:3>N0X <eor>"); c != 401 {
		t.Fatalf("anonymous: %d", c)
	}
	qs := []qsolog.QSO{{Call: "K1ABC", TimeOn: time.Date(2026, 12, 9, 14, 3, 21, 0, time.UTC), Mode: "bm", TG: "91", FreqMHz: 438.8, Notes: "hi"},
		{Call: "N0DEMO", TimeOn: time.Date(2026, 12, 9, 15, 3, 21, 0, time.UTC), Mode: "ysf", Link: "YSF-TEST"}}
	var b strings.Builder
	if err := qsolog.WriteADIF(&b, qs, qsolog.ADIFOptions{Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	file := b.String() + "<CALL:3>N0X <QSO_DATE:8>20261209 <eor>\n"
	c, out := e.importADIF("admin", file)
	if c != 200 || out["imported"] != 2.0 || out["duplicates"] != 0.0 || out["skipped"] != 1.0 || len(out["errors"].([]any)) != 1 {
		t.Fatalf("import: %d %v", c, out)
	}
	c, out = e.importADIF("admin", file)
	if c != 200 || out["imported"] != 0.0 || out["duplicates"] != 2.0 {
		t.Fatalf("again: %d %v", c, out)
	}
	var list struct {
		Items []struct{ Mode, ExportedAt string }
	}
	e.do("admin", "GET", "/api/qso?since=last", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("imported QSOs are not exported yet: %+v", list)
	}
	e.do("admin", "GET", "/api/qso", nil, &list)
	if len(list.Items) != 2 || list.Items[0].Mode != "ysf" || list.Items[1].Mode != "bm" {
		t.Fatalf("%+v", list)
	}
	if c, _ := e.importADIF("admin", "not adif"); c != 400 {
		t.Fatalf("not adif: %d", c)
	}
	if c, _, _ := e.raw("POST", "/api/qso/import", map[string]any{}, e.ck["admin"], nil); c != 400 {
		t.Fatalf("json body: %d", c)
	}
	aud, _ := e.st.ListAudit(20)
	n := 0
	for _, a := range aud {
		if a.Action == "qso.import" && strings.Contains(a.Detail, `"imported":2`) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("audit: %v", aud)
	}
}
