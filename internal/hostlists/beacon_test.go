package hostlists

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseBeaconRooms(t *testing.T) {
	got := ParseBeaconRooms(fixture(t, "Beacon_Rooms.html"))
	if len(got) != 14 {
		t.Fatalf("%d rooms: %v", len(got), names(got))
	}
	// Ordered by number; the first of a repeated number wins; the Mode table,
	// "0" and "abc" make no entries.
	if got[0].Value != "38001" || got[0].Name != "Echo" || got[0].Detail != "" {
		t.Errorf("first %+v", got[0])
	}
	for i := 1; i < len(got); i++ {
		if a, b := got[i-1].Value, got[i].Value; a >= b {
			t.Errorf("not ordered: %s before %s", a, b)
		}
	}
	by := map[string]Item{}
	for _, it := range got {
		by[it.Value] = it
	}
	if it := by["38310"]; it.Name != "WC8MI-Detroit" || it.Detail != "United States > Michigan > Macomb County" {
		t.Errorf("38310 %+v", it)
	}
	if it := by["38005"]; !strings.HasPrefix(it.Name, "Antigua & Barbuda") {
		t.Errorf("unescape: %+v", it)
	}
	for _, it := range got {
		if strings.Contains(it.Name, "DMR on") || it.Name == "Zero" || it.Name == "Text" {
			t.Errorf("unexpected entry %+v", it)
		}
	}
	if n := len(ParseBeaconRooms([]byte("not html"))); n != 0 {
		t.Errorf("junk gave %d", n)
	}
	long := `<th scope="row">` + strings.Repeat("é", 200) + `</th><td>5</td>`
	if g := ParseBeaconRooms([]byte(long)); len(g) != 1 || len([]rune(g[0].Name)) != 64 {
		t.Errorf("long name %+v", g)
	}
}

func TestBeaconTooFewRooms(t *testing.T) {
	if _, err := load(ModeBeaconTG, []byte(`<th scope="row">A</th><td>1</td>`)); err == nil {
		t.Fatal("a page with one room was accepted")
	}
	if _, err := load(ModeBeaconTG, fixture(t, "Beacon_Rooms.html")); err != nil {
		t.Fatal(err)
	}
}

func TestBeaconTGName(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	l, err := load(ModeBeaconTG, fixture(t, "Beacon_Rooms.html"))
	if err != nil {
		t.Fatal(err)
	}
	m.lists[ModeBeaconTG] = l
	if got := m.TGName("beacon", "38305"); got != "Ragchew" {
		t.Errorf("TGName = %q", got)
	}
	if TGNetwork("Beacon") != ModeBeaconTG || m.TGName("bm", "38305") != "" {
		t.Error("network mapping")
	}
}

// clock is a settable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

func TestSlotAfter(t *testing.T) {
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	slot := 3600 * 5 // 05:00:00 UTC
	if got := slotAfter(day.Add(2*time.Hour), slot); !got.Equal(day.Add(5 * time.Hour)) {
		t.Errorf("later today: %v", got)
	}
	if got := slotAfter(day.Add(6*time.Hour), slot); !got.Equal(day.Add(29 * time.Hour)) {
		t.Errorf("earlier today: %v", got)
	}
	if got := slotAfter(day.Add(5*time.Hour), slot); !got.Equal(day.Add(29 * time.Hour)) {
		t.Errorf("exactly at the slot: %v", got)
	}
}

type beaconEnv struct {
	m    *Manager
	clk  *clock
	hits *int32
	body *atomic.Value
	dir  string
}

func newBeaconEnv(t *testing.T, dir string, wanted func() bool) *beaconEnv {
	t.Helper()
	e := &beaconEnv{clk: &clock{t: time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)}, hits: new(int32), body: new(atomic.Value), dir: dir}
	e.body.Store(string(fixture(t, "Beacon_Rooms.html")))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(e.hits, 1)
		s, _ := e.body.Load().(string)
		if s == "FAIL" {
			http.Error(w, "down", 500)
			return
		}
		w.Write([]byte(s))
	}))
	t.Cleanup(ts.Close)
	e.m = New(Options{Dir: dir, Now: e.clk.now, BeaconWanted: wanted, Logger: log.New(io.Discard, "", 0),
		TGURLs: map[string]string{ModeBeaconTG: ts.URL}})
	e.m.Load()
	return e
}

func setSlot(m *Manager, slot int) {
	m.mu.Lock()
	mt := m.meta[ModeBeaconTG]
	mt.Slot = &slot
	m.meta[ModeBeaconTG] = mt
	m.mu.Unlock()
}

func TestBeaconSchedule(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hostlists")
	e := newBeaconEnv(t, dir, nil)
	m, t0 := e.m, e.clk.now()
	setSlot(m, 14*3600) // 14:00 UTC; it is 12:00

	// Missing: due at once.
	if !m.beaconNext().Equal(t0) || !m.beaconDue() {
		t.Fatalf("missing: next %v", m.beaconNext())
	}
	if err := m.refreshModes(context.Background(), false, []string{ModeBeaconTG}); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(e.hits) != 1 || m.TGName("beacon", "38305") != "Ragchew" {
		t.Fatalf("hits %d", *e.hits)
	}
	// The slot (14:00 today) is within 24 h of the request: the 24 h rule wins.
	if want := t0.Add(BeaconMinGap); !m.beaconNext().Equal(want) || m.beaconDue() {
		t.Fatalf("next %v", m.beaconNext())
	}
	// A restart (new manager, same dir) neither refetches nor forgets the slot.
	e2 := newBeaconEnv(t, dir, nil)
	e2.clk.set(t0.Add(time.Minute))
	if e2.m.beaconDue() || atomic.LoadInt32(e2.hits) != 0 {
		t.Fatal("restart wants a fetch")
	}
	if got := e2.m.beaconSlot(); got != 14*3600 {
		t.Fatalf("slot after restart %d", got)
	}
	// Days later (the node was off) the slot has come round: due at once.
	e2.clk.set(t0.Add(72 * time.Hour))
	if !e2.m.beaconDue() {
		t.Fatal("not due after days")
	}
	if err := e2.m.refreshModes(context.Background(), false, []string{ModeBeaconTG}); err != nil {
		t.Fatal(err)
	}
	if want := e2.clk.now().Add(BeaconMinGap); !e2.m.beaconNext().Equal(want) {
		t.Fatalf("after: %v", e2.m.beaconNext())
	}
	// The slot after the last check, when the 24 h are long over: a slot that
	// already passed today (checked 12:00 two days ago, slot 10:00) is due.
	m3 := newBeaconEnv(t, dir, nil)
	m3.clk.set(t0.Add(200 * time.Hour))
	setSlot(m3.m, 10*3600)
	m3.m.mu.Lock()
	m3.m.meta[ModeBeaconTG] = fileMeta{Slot: m3.m.meta[ModeBeaconTG].Slot, Checked: t0}
	m3.m.mu.Unlock()
	if m3.m.beaconNext().After(m3.clk.now()) || !m3.m.beaconDue() {
		t.Fatalf("slot logic: next %v", m3.m.beaconNext())
	}
}

// Never two requests within 24 h, by any route, success or failure; one at
// 24 h and a second does.
func TestBeaconHardBlock(t *testing.T) {
	for _, fail := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "hostlists")
		e := newBeaconEnv(t, dir, nil)
		base := httptest.NewServer(http.NotFoundHandler())
		defer base.Close()
		e.m.o.Settings = setting(base.URL)
		m, t0 := e.m, e.clk.now()
		if fail {
			e.body.Store("FAIL")
		}
		ctx := context.Background()
		_ = m.refreshModes(ctx, false, []string{ModeBeaconTG})
		if atomic.LoadInt32(e.hits) != 1 {
			t.Fatalf("fail=%v: first fetch: hits %d", fail, *e.hits)
		}
		try := func(at time.Duration) {
			e.clk.set(t0.Add(at))
			_ = m.fetch(ctx, ModeBeaconTG, true)
			_ = m.refreshModes(ctx, true, []string{ModeBeaconTG})
			_ = m.refresh(ctx, true)
			m.mu.Lock()
			m.lastManual = time.Time{}
			m.mu.Unlock()
			_ = m.Refresh(ctx)
			m.RefreshIfMissing(ModeBeaconTG)
			time.Sleep(30 * time.Millisecond)
		}
		for _, d := range []time.Duration{time.Minute, time.Hour, 23*time.Hour + 59*time.Minute} {
			try(d)
			if n := atomic.LoadInt32(e.hits); n != 1 {
				t.Fatalf("fail=%v: %v after: hits %d", fail, d, n)
			}
		}
		// The scheduler too.
		e.m.o.BeaconPoll = 5 * time.Millisecond
		cx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { m.runBeacon(cx); close(done) }()
		time.Sleep(60 * time.Millisecond)
		cancel()
		<-done
		if n := atomic.LoadInt32(e.hits); n != 1 {
			t.Fatalf("fail=%v: scheduler: hits %d", fail, n)
		}
		// A restart with a damaged meta.json, and with the attempt file gone
		// but the list file there (it dates from now, not from the test clock),
		// keeps the block.
		if !fail {
			_ = os.WriteFile(filepath.Join(dir, metaName), []byte("{garbage"), 0o644)
			_ = os.Remove(filepath.Join(dir, beaconAttemptFile))
		} else {
			_ = os.WriteFile(filepath.Join(dir, metaName), []byte("{garbage"), 0o644)
		}
		e2 := newBeaconEnv(t, dir, nil)
		e2.clk.set(t0.Add(time.Hour))
		_ = e2.m.fetch(ctx, ModeBeaconTG, true)
		if n := atomic.LoadInt32(e2.hits); n != 0 {
			t.Fatalf("fail=%v: restart: hits %d", fail, n)
		}
		// 24 h and a second after the first attempt: allowed (after a restart too).
		if fail {
			e.body.Store(string(fixture(t, "Beacon_Rooms.html")))
			e2.body.Store(string(fixture(t, "Beacon_Rooms.html")))
		}
		e.clk.set(t0.Add(BeaconMinGap + time.Second))
		_ = m.fetch(ctx, ModeBeaconTG, true)
		if n := atomic.LoadInt32(e.hits); n != 2 {
			t.Fatalf("fail=%v: at 24h+1s: hits %d", fail, n)
		}
		if fail {
			e2.clk.set(t0.Add(BeaconMinGap + time.Second))
			_ = e2.m.fetch(ctx, ModeBeaconTG, true)
			if n := atomic.LoadInt32(e2.hits); n != 1 {
				t.Fatalf("restart at 24h+1s: hits %d", n)
			}
		}
	}
}

// A fresh install (no list, no attempt record) may fetch once.
func TestBeaconFreshInstallFetchesOnce(t *testing.T) {
	e := newBeaconEnv(t, filepath.Join(t.TempDir(), "hostlists"), nil)
	e.body.Store("FAIL")
	_ = e.m.refreshModes(context.Background(), false, []string{ModeBeaconTG})
	_ = e.m.refreshModes(context.Background(), false, []string{ModeBeaconTG})
	if n := atomic.LoadInt32(e.hits); n != 1 {
		t.Fatalf("hits %d", n)
	}
	if want := e.clk.now().Add(BeaconMinGap); !e.m.beaconNext().Equal(want) {
		t.Fatalf("next after a failure %v", e.m.beaconNext())
	}
	if e.m.Status().Lists[ModeBeaconTG].Error == "" {
		t.Fatal("failure not in the status")
	}
}

func TestBeaconWantedAndRefreshSkip(t *testing.T) {
	wanted := false
	e := newBeaconEnv(t, filepath.Join(t.TempDir(), "hostlists"), func() bool { return wanted })
	m := e.m
	if m.beaconDue() || m.RefreshIfMissing(ModeBeaconTG) != true {
		t.Fatal("fetch although not wanted")
	}
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(e.hits) != 0 {
		t.Fatal("fetched although not wanted")
	}
	wanted = true
	// Missing: the normal refresh fetches it (the other lists have no URL here
	// and fail against the real base, so go through refreshModes' selection).
	if !m.beaconMissingDue() {
		t.Fatal("missing list not due")
	}
	if err := m.refreshModes(context.Background(), false, []string{ModeBeaconTG}); err != nil {
		t.Fatal(err)
	}
	// Present: neither the normal refresh nor the manual one fetches it.
	if m.beaconMissingDue() {
		t.Fatal("present list counted as missing")
	}
	base := httptest.NewServer(http.NotFoundHandler())
	defer base.Close()
	m.o.Settings = setting(base.URL)
	_ = m.refresh(context.Background(), true)
	_ = m.Refresh(context.Background())
	if n := atomic.LoadInt32(e.hits); n != 1 {
		t.Fatalf("beacon hits %d, want 1", n)
	}
}

func TestRunFetchesBeaconOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hostlists")
	e := newBeaconEnv(t, dir, nil)
	e.m.o.BeaconPoll = 10 * time.Millisecond
	e.m.o.FirstDelay = time.Hour
	base := httptest.NewServer(http.NotFoundHandler())
	defer base.Close()
	e.m.o.Settings = setting(base.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for e.m.TGName("beacon", "38305") == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if e.m.TGName("beacon", "38305") == "" {
		t.Fatal("missing list not fetched")
	}
	time.Sleep(100 * time.Millisecond)
	if n := atomic.LoadInt32(e.hits); n != 1 {
		t.Fatalf("hits %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "Beacon_Rooms.html")); err != nil {
		t.Fatal(err)
	}
}

// Not wanted: no request by any route. Wanted with no earlier fetch: one at once
// (on the poke, not at the next poll). Removed and added again within 24 h: none.
func TestBeaconWantedLifecycle(t *testing.T) {
	var wanted atomic.Bool
	e := newBeaconEnv(t, filepath.Join(t.TempDir(), "hostlists"), wanted.Load)
	m := e.m
	base := httptest.NewServer(http.NotFoundHandler())
	defer base.Close()
	m.o.Settings = setting(base.URL)
	m.o.BeaconPoll = time.Hour // only a poke makes it look again
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.runBeacon(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	_ = m.fetch(ctx, ModeBeaconTG, true)
	_ = m.refresh(ctx, true)
	_ = m.Refresh(ctx)
	m.RefreshIfMissing(ModeBeaconTG)
	m.PokeBeacon()
	time.Sleep(80 * time.Millisecond)
	if n := atomic.LoadInt32(e.hits); n != 0 {
		t.Fatalf("not wanted: hits %d", n)
	}
	if st := m.Status().Lists[ModeBeaconTG]; st.Error != "" {
		t.Fatalf("a refusal became an error: %+v", st)
	}

	wait := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for atomic.LoadInt32(e.hits) < want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(60 * time.Millisecond)
		if n := atomic.LoadInt32(e.hits); n != want {
			t.Fatalf("hits %d, want %d", n, want)
		}
	}
	wanted.Store(true)
	m.PokeBeacon()
	wait(1)

	// Removed, then added again an hour later: nothing.
	wanted.Store(false)
	m.PokeBeacon()
	e.clk.set(e.clk.now().Add(time.Hour))
	wanted.Store(true)
	m.PokeBeacon()
	_ = m.fetch(ctx, ModeBeaconTG, true)
	wait(1)
}
