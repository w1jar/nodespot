package hamdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type memSettings map[string]string

func (s memSettings) GetSetting(k string) (string, error) { return s[k], nil }
func (s memSettings) SetSetting(k, v string) error        { s[k] = v; return nil }

// fake is a HamDB stand-in with placeholder data.
type fake struct {
	mu     sync.Mutex
	hits   []string
	agents []string
	status int               // 0: 200
	header map[string]string // extra headers of a non-200 answer
	known  map[string]string // call -> JSON body of the callsign object
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits = append(f.hits, r.URL.Path)
	f.agents = append(f.agents, r.UserAgent())
	if f.status != 0 {
		for k, v := range f.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(f.status)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v1, CALL, json, nodespot
	if len(parts) != 4 || parts[0] != "v1" || parts[2] != "json" || parts[3] != "nodespot" {
		http.NotFound(w, r)
		return
	}
	if c, ok := f.known[parts[1]]; ok {
		fmt.Fprintf(w, `{"hamdb":{"version":"1","callsign":%s,"messages":{"status":"OK"}}}`, c)
		return
	}
	fmt.Fprint(w, `{"hamdb":{"version":"1","callsign":{"call":"NOT_FOUND","name":"NOT_FOUND"},"messages":{"status":"NOT_FOUND"}}}`)
}

func (f *fake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.hits) }

const pat = `{"call":"N0CALL","fname":"PAT","mi":"Q","name":"EXAMPLE","addr2":"SPRINGFIELD","state":"XX","country":"United States"}`

type rig struct {
	m   *Manager
	f   *fake
	clk *clock
	set memSettings
	dir string
	ch  int
}

func newRig(t *testing.T, on bool) *rig {
	t.Helper()
	f := &fake{known: map[string]string{"N0CALL": pat}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	r := &rig{f: f, clk: &clock{t: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}, set: memSettings{}, dir: t.TempDir()}
	if on {
		r.set[SettingKey] = "true"
	} else {
		r.set[SettingKey] = "false"
	}
	r.m = r.make(srv.URL)
	return r
}

func (r *rig) make(base string) *Manager {
	return New(Options{Dir: r.dir, BaseURL: base, Version: "9.9.9", Settings: r.set, Now: r.clk.Now, Rand: func() float64 { return 0.5 }, OnChange: func() { r.ch++ }})
}

// step pumps once and returns the result.
func (r *rig) step() time.Duration { return r.m.pump(context.Background()) }

func TestLookupFetchesAndCaches(t *testing.T) {
	r := newRig(t, true)
	if _, ok := r.m.Lookup("n0call"); ok {
		t.Fatal("first lookup must miss (never blocks)")
	}
	if r.f.count() != 0 {
		t.Fatal("Lookup made a request itself")
	}
	if w := r.step(); w != 0 {
		t.Fatalf("pump = %v", w)
	}
	in, ok := r.m.Lookup("N0CALL")
	if !ok || in.Name != "Pat Example" || in.First != "Pat" || in.Place() != "Springfield, XX" {
		t.Fatalf("got %+v %v", in, ok)
	}
	if r.ch != 1 {
		t.Fatalf("OnChange %d", r.ch)
	}
	// cache hit: no second request, nothing queued
	r.m.Lookup("N0CALL")
	if w := r.step(); w >= 0 || r.f.count() != 1 {
		t.Fatalf("w=%v hits=%d", w, r.f.count())
	}
	if r.f.hits[0] != "/v1/N0CALL/json/nodespot" || r.f.agents[0] != "nodespot/9.9.9 (+https://w1jar.github.io/nodespot)" {
		t.Fatalf("%v %v", r.f.hits, r.f.agents)
	}
}

func TestNotFoundCachedForSevenDays(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N1CALL")
	r.step()
	if _, ok := r.m.Lookup("N1CALL"); ok {
		t.Fatal("not found must stay a miss")
	}
	if r.step() >= 0 || r.f.count() != 1 {
		t.Fatalf("asked again: %d", r.f.count())
	}
	r.clk.Add(6*24*time.Hour + time.Hour)
	r.m.Lookup("N1CALL")
	if r.step() >= 0 || r.f.count() != 1 {
		t.Fatal("asked again before 7 days")
	}
	r.clk.Add(24 * time.Hour)
	r.m.Lookup("N1CALL")
	if r.step() != 0 || r.f.count() != 2 {
		t.Fatalf("not asked after 7 days: %d", r.f.count())
	}
}

func TestFoundCachedForThirtyDays(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N0CALL")
	r.step()
	r.clk.Add(29 * 24 * time.Hour)
	if _, ok := r.m.Lookup("N0CALL"); !ok {
		t.Fatal("expired too early")
	}
	r.clk.Add(2 * 24 * time.Hour)
	if _, ok := r.m.Lookup("N0CALL"); ok {
		t.Fatal("served after 30 days")
	}
	if r.step() != 0 || r.f.count() != 2 {
		t.Fatal("not refreshed")
	}
}

func TestCacheSurvivesRestart(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N0CALL")
	r.step()
	m2 := r.make("http://192.0.2.1:1") // would fail if it asked
	if in, ok := m2.Lookup("N0CALL"); !ok || in.Name != "Pat Example" {
		t.Fatalf("after restart: %+v %v", in, ok)
	}
	if len(m2.reqs) != 1 {
		t.Fatalf("the daily count was not kept: %d", len(m2.reqs))
	}
}

// failingSettings answers every read with an error.
type failingSettings struct{}

func (failingSettings) GetSetting(string) (string, error) { return "", errors.New("read failed") }
func (failingSettings) SetSetting(string, string) error   { return nil }

func TestEnabledDefault(t *testing.T) {
	cases := []struct {
		name     string
		settings Settings
		want     bool
	}{
		{"no stored key", memSettings{}, true},
		{"stored false", memSettings{SettingKey: "false"}, false},
		{"stored true", memSettings{SettingKey: "true"}, true},
		{"read error", failingSettings{}, true},
		{"no settings store", nil, true},
	}
	for _, c := range cases {
		m := New(Options{Dir: t.TempDir(), Settings: c.settings})
		if got := m.Enabled(); got != c.want {
			t.Errorf("%s: Enabled() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSettingOffNeverCalls(t *testing.T) {
	r := newRig(t, false)
	if r.m.Enabled() {
		t.Fatal("stored false must be off")
	}
	r.m.Lookup("N0CALL")
	if r.step() >= 0 || r.f.count() != 0 {
		t.Fatal("asked while off")
	}
	// on, queue one, off again: dropped
	if err := r.m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if r.set[SettingKey] != "true" {
		t.Fatal("not saved")
	}
	r.m.Lookup("N0CALL")
	_ = r.m.SetEnabled(false)
	if r.step() >= 0 || r.f.count() != 0 || r.set[SettingKey] != "false" {
		t.Fatal("asked after being turned off")
	}
}

func TestInvalidCallsSkipped(t *testing.T) {
	r := newRig(t, true)
	for _, c := range []string{"Echo test", "Private call", "1234567", "ABCDEF", "N0", "N0CALLXXXXXX", "N0/CALL", "", "N0 CALL"} {
		r.m.Lookup(c)
	}
	if r.step() >= 0 || r.f.count() != 0 {
		t.Fatal("an invalid callsign was looked up")
	}
	for _, c := range []string{"N0CALL", "n1call", "9A1AB", "KA1ABC"} {
		if !ValidCall(c) {
			t.Errorf("%s should be valid", c)
		}
	}
}

func TestDedupe(t *testing.T) {
	r := newRig(t, true)
	for i := 0; i < 5; i++ {
		r.m.Lookup("N0CALL")
		r.m.Lookup("n0call")
	}
	if len(r.m.queue) != 1 {
		t.Fatalf("queue %v", r.m.queue)
	}
	r.step()
	if r.step() >= 0 || r.f.count() != 1 {
		t.Fatalf("hits %d", r.f.count())
	}
}

func TestMinimumInterval(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N0CALL")
	r.m.Lookup("N1CALL")
	if r.step() != 0 {
		t.Fatal("first")
	}
	if w := r.step(); w != MinInterval {
		t.Fatalf("wait %v", w)
	}
	r.clk.Add(MinInterval * 4 / 10)
	if w := r.step(); w != MinInterval*6/10 || r.f.count() != 1 {
		t.Fatalf("wait %v hits %d", w, r.f.count())
	}
	r.clk.Add(MinInterval * 6 / 10)
	if r.step() != 0 || r.f.count() != 2 {
		t.Fatal("second not made after the interval")
	}
}

func TestDailyCap(t *testing.T) {
	r := newRig(t, true)
	for range DailyMax - 1 { // all but one of the day's requests are made
		r.m.reqs = append(r.m.reqs, r.clk.Now())
	}
	r.clk.Add(MinInterval)
	r.m.Lookup("N4ZZZ")
	if r.step() != 0 || r.f.count() != 1 {
		t.Fatal("the last request of the day was not made")
	}
	r.clk.Add(MinInterval)
	r.m.Lookup("N5ZZZ")
	if r.step() >= 0 || r.f.count() != 1 || len(r.m.queue) != 0 {
		t.Fatal("the cap was passed")
	}
	if s := r.m.Status(); s.Today != DailyMax || s.DailyMax != DailyMax {
		t.Fatalf("%+v", s)
	}
	// the window slides: the first request is a day old
	r.clk.Add(24 * time.Hour)
	r.m.Lookup("N5ZZZ")
	if r.step() != 0 {
		t.Fatal("not allowed again after a day")
	}
}

func TestQueueDropsExtras(t *testing.T) {
	r := newRig(t, true)
	for i := 0; i < QueueMax+10; i++ {
		r.m.Lookup(fmt.Sprintf("N%dX%c%c", i%10, 'A'+i/26, 'A'+i%26))
	}
	if len(r.m.queue) != QueueMax {
		t.Fatalf("queue %d", len(r.m.queue))
	}
	// a dropped one is not remembered: it is queued again when there is room
	r.step()
	r.m.Lookup("N9ZZZ")
	if len(r.m.queue) != QueueMax {
		t.Fatalf("queue after a slot freed: %d", len(r.m.queue))
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	r := newRig(t, true)
	r.f.status, r.f.header = 429, map[string]string{"Retry-After": "120"}
	r.m.Lookup("N0CALL")
	r.step()
	if r.f.count() != 1 {
		t.Fatal("no request")
	}
	if len(r.m.queue) != 1 {
		t.Fatal("the call must be asked again after the wait")
	}
	w := r.step()
	if w < 120*time.Second || w > 132*time.Second {
		t.Fatalf("wait %v, want 120 s plus at most 10%%", w)
	}
	r.f.status = 0
	r.clk.Add(w)
	if r.step() != 0 {
		t.Fatal("not retried after the wait")
	}
	if _, ok := r.m.Lookup("N0CALL"); !ok {
		t.Fatal("no answer after the retry")
	}
	if s := r.m.Status(); s.PausedUntil != "" {
		t.Fatalf("still paused: %+v", s)
	}
}

func TestBackoffWithoutRetryAfterGrowsAndIsCapped(t *testing.T) {
	r := newRig(t, true)
	r.f.status = 503
	r.m.Lookup("N0CALL")
	var last time.Duration
	for i := 1; i <= 4; i++ {
		r.step()
		w := r.step()
		// Rand is 0.5, so the factor is 1.0: 30 s, 60 s, 120 s, 240 s
		want := 30 * time.Second << uint(i-1)
		if w != want || w <= last {
			t.Fatalf("failure %d: wait %v want %v", i, w, want)
		}
		last = w
		r.clk.Add(w)
	}
	if got := r.m.jitter(10*time.Hour, 0.5, 1.5); got != MaxPause {
		t.Fatalf("jitter not capped: %v", got)
	}
}

func TestCircuitBreaker(t *testing.T) {
	r := newRig(t, true)
	r.f.status = 500
	for i := 0; i < BreakerAfter; i++ {
		r.m.Lookup(fmt.Sprintf("N%dAB", i))
	}
	for i := 0; i < BreakerAfter; i++ {
		if r.step() != 0 {
			t.Fatalf("request %d", i)
		}
		if i < BreakerAfter-1 {
			r.clk.Add(time.Hour) // longer than any back-off
		}
	}
	r.m.Lookup("N9ZZZ")
	w := r.step()
	if w < 50*time.Minute || w > time.Hour {
		t.Fatalf("breaker wait %v", w)
	}
	if r.f.count() != BreakerAfter {
		t.Fatalf("hits %d", r.f.count())
	}
	if s := r.m.Status(); s.PausedUntil == "" {
		t.Fatal("status does not show the pause")
	}
	r.f.status = 0
	r.clk.Add(w)
	if r.step() != 0 || r.f.count() != BreakerAfter+1 {
		t.Fatal("not resumed after the pause")
	}
}

func TestSuccessResetsFailures(t *testing.T) {
	r := newRig(t, true)
	r.f.status = 500
	r.m.Lookup("N1CALL")
	r.step()
	r.f.status = 0
	r.clk.Add(time.Hour)
	r.m.Lookup("N0CALL")
	r.step()
	if r.m.failures != 0 {
		t.Fatalf("failures %d", r.m.failures)
	}
}

func TestRetryAfterDate(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	if d := parseRetryAfter(now.Add(90*time.Second).UTC().Format(http.TimeFormat), now); d != 90*time.Second {
		t.Fatalf("%v", d)
	}
	if parseRetryAfter("soon", now) != 0 || parseRetryAfter("-5", now) != 0 {
		t.Fatal("bad values must be 0")
	}
}

func TestCacheBoundEvictsOldest(t *testing.T) {
	r := newRig(t, true)
	for i := 0; i < MaxEntries; i++ {
		r.m.cache[fmt.Sprintf("N%dA%d", i%10, i)] = entry{At: r.clk.Now().Unix() - int64(i)}
	}
	oldest := fmt.Sprintf("N%dA%d", (MaxEntries-1)%10, MaxEntries-1)
	r.m.Lookup("N0CALL")
	r.step()
	if len(r.m.cache) != MaxEntries {
		t.Fatalf("cache %d", len(r.m.cache))
	}
	if _, ok := r.m.cache[oldest]; ok {
		t.Fatal("the oldest entry was kept")
	}
	if _, ok := r.m.cache["N0CALL"]; !ok {
		t.Fatal("the new entry is missing")
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	r := newRig(t, true)
	r.f.status, r.f.header = 302, map[string]string{"Location": "http://203.0.113.9/x"}
	r.m.Lookup("N0CALL")
	r.step()
	if r.f.count() != 1 || r.m.failures != 1 {
		t.Fatalf("hits %d failures %d", r.f.count(), r.m.failures)
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{"SPRINGFIELD": "Springfield", "NEW  YORK": "New York", "McDonald": "McDonald", "": "", " Pat ": "Pat"} {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q) = %q, want %q", in, got, want)
		}
	}
	if p := (Info{City: "Exampleton", State: "XX", Country: "Exampleland"}).Place(); p != "Exampleton, XX, Exampleland" {
		t.Fatal(p)
	}
}

func TestGrid(t *testing.T) {
	r := newRig(t, true)
	r.f.known["N1GRID"] = `{"call":"N1GRID","fname":"AL","name":"EXAMPLE","addr2":"TOWN","state":"XX","country":"United States","grid":"aa00aa"}`
	r.f.known["N2NOGR"] = `{"call":"N2NOGR","fname":"BO","name":"EXAMPLE","addr2":"TOWN","state":"XX","country":"United States","grid":""}`
	for _, c := range []string{"N1GRID", "N2NOGR"} {
		r.m.Lookup(c)
		r.step()
		r.clk.Add(MinInterval)
	}
	if in, ok := r.m.Lookup("N1GRID"); !ok || in.Grid != "AA00AA" {
		t.Fatalf("grid: %+v %v", in, ok)
	}
	if in, ok := r.m.Lookup("N2NOGR"); !ok || in.Grid != "" || in.Name == "" {
		t.Fatalf("empty grid: %+v %v", in, ok)
	}
	if in, ok, cached := r.m.Peek("n1grid"); !ok || !cached || in.Grid != "AA00AA" {
		t.Fatalf("peek: %+v %v %v", in, ok, cached)
	}
	if _, _, cached := r.m.Peek("N3NONE"); cached || r.f.count() != 2 {
		t.Fatalf("peek must not queue or fetch: %v %d", cached, r.f.count())
	}
	// survives a restart
	m2 := r.make("http://192.0.2.1:1")
	if in, ok := m2.Lookup("N1GRID"); !ok || in.Grid != "AA00AA" {
		t.Fatalf("after restart: %+v", in)
	}
}

func TestOldCacheEntryWithoutGrid(t *testing.T) {
	r := newRig(t, true)
	old := fmt.Sprintf(`{"entries":{"N0CALL":{"f":true,"fn":"Pat","n":"Pat Example","c":"Springfield","s":"XX","co":"United States","at":%d}}}`, r.clk.Now().Unix())
	if err := os.WriteFile(filepath.Join(r.dir, FileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m := r.make("http://192.0.2.1:1")
	in, ok := m.Lookup("N0CALL")
	if !ok || in.Name != "Pat Example" || in.Grid != "" {
		t.Fatalf("%+v %v", in, ok)
	}
}

func TestLookupLiveFetchesNowAndCaches(t *testing.T) {
	r := newRig(t, true)
	in, ok := r.m.LookupLive(context.Background(), " n0call ")
	if !ok || in.Name != "Pat Example" || r.f.count() != 1 || r.ch != 1 {
		t.Fatalf("live: %+v %v hits=%d ch=%d", in, ok, r.f.count(), r.ch)
	}
	// Cached now: no second request; Status counts the one.
	if _, ok := r.m.LookupLive(context.Background(), "N0CALL"); !ok || r.f.count() != 1 {
		t.Fatal("not served from the cache")
	}
	if s := r.m.Status(); s.Today != 1 {
		t.Fatalf("%+v", s)
	}
	// A call hamdb.org does not know: nothing, and cached as not found.
	if _, ok := r.m.LookupLive(context.Background(), "N9NONE"); ok {
		t.Fatal("unknown call found")
	}
	if _, _, cached := r.m.Peek("N9NONE"); !cached {
		t.Fatal("not found was not cached")
	}
	// A call that is queued is taken off the queue: it is not asked twice.
	r.m.Lookup("N1GRID")
	r.f.known["N1GRID"] = pat
	if _, ok := r.m.LookupLive(context.Background(), "N1GRID"); !ok || len(r.m.queue) != 0 || r.m.pending["N1GRID"] {
		t.Fatalf("queue %v pending %v", r.m.queue, r.m.pending)
	}
}

func TestLookupLiveIgnoresTheDailyCapButLookupKeepsIt(t *testing.T) {
	r := newRig(t, true)
	now := r.clk.Now()
	for i := 0; i < DailyMax; i++ {
		r.m.reqs = append(r.m.reqs, now)
	}
	r.m.Lookup("N5ZZZ") // automatic: over the cap, dropped
	if len(r.m.queue) != 0 {
		t.Fatal("the cap did not hold for Lookup")
	}
	if _, ok := r.m.LookupLive(context.Background(), "N0CALL"); !ok || r.f.count() != 1 {
		t.Fatalf("live lookup refused at the cap: hits=%d", r.f.count())
	}
	if s := r.m.Status(); s.Today != DailyMax+1 {
		t.Fatalf("%+v", s)
	}
}

func TestLookupLiveOffAndPaused(t *testing.T) {
	r := newRig(t, false)
	if _, ok := r.m.LookupLive(context.Background(), "N0CALL"); ok || r.f.count() != 0 {
		t.Fatal("asked while the switch is off")
	}
	_ = r.m.SetEnabled(true)
	r.m.pausedUntil = r.clk.Now().Add(time.Minute)
	if _, ok := r.m.LookupLive(context.Background(), "N0CALL"); ok || r.f.count() != 0 {
		t.Fatal("asked during a back-off")
	}
}

func TestLookupLiveTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-block:
		case <-req.Context().Done():
		}
	}))
	t.Cleanup(func() { close(block); srv.Close() })
	r := newRig(t, true)
	m := r.make(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, ok := m.LookupLive(ctx, "N0CALL"); ok {
		t.Fatal("answer from a server that never answers")
	}
	// Our own timeout is not hamdb.org failing: no back-off, nothing cached.
	if !m.pausedUntil.IsZero() || m.failures != 0 {
		t.Fatalf("back-off after our own timeout: %v %d", m.pausedUntil, m.failures)
	}
	if _, _, cached := m.Peek("N0CALL"); cached {
		t.Fatal("cached a timeout")
	}
}

// While lookups wait, the file is written every SaveEvery and not after each
// answer; the last one writes it at once.
func TestSavesInBatches(t *testing.T) {
	r := newRig(t, true)
	const calls = 25
	for i := range calls {
		r.m.Lookup(fmt.Sprintf("N%dA%c", i%10, 'A'+i))
	}
	stored := func() int {
		b, err := os.ReadFile(filepath.Join(r.dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		var f fileData
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		return len(f.Entries)
	}
	writes, last := 0, 0
	for i := range calls {
		if r.step() != 0 {
			t.Fatalf("request %d not made", i)
		}
		if n := stored(); n != last {
			writes, last = writes+1, n
		}
		r.clk.Add(MinInterval)
	}
	if writes != 4 || last != calls {
		t.Fatalf("%d writes, %d answers stored, want 4 and %d", writes, last, calls)
	}
}
