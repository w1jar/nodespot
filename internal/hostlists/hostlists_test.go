package hostlists

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	d := ParseDMR(fixture(t, "DMR_Hosts.txt"))
	if len(d) != 2 || d[0].Value != "192.0.2.10" || d[0].Port != 62031 || d[0].Detail != "" || d[1].Detail != "ID 1234" {
		t.Fatalf("dmr: %+v", d)
	}
	y := ParseYSF(fixture(t, "YSF_Hosts.txt"))
	if len(y) != 2 || y[0].Value != "00001" || y[0].Name != "Test Room" || y[0].Port != 42000 {
		t.Fatalf("ysf: %+v", y)
	}
	if p := ParseTG(fixture(t, "P25_Hosts.txt"), "P25"); len(p) != 2 || p[1].Address != "node2001.example.net" {
		t.Fatalf("p25: %+v", p)
	}
	if n := ParseTG(fixture(t, "NXDN_Hosts.txt"), "NXDN"); len(n) != 1 || n[0].Name != "NXDN TG 65000" {
		t.Fatalf("nxdn: %+v", n)
	}
	if m := ParseM17(fixture(t, "M17_Hosts.txt")); len(m) != 2 || m[0].Value != "M17-XXX" || m[0].Address != "m17-xxx.example.net" || m[0].Port != 17000 || m[1].Value != "M17-A1B" || m[1].Port != 17001 {
		t.Fatalf("m17: %+v", m)
	}
	if x := parse(ModeDExtra, fixture(t, "DExtra_Hosts.txt")); len(x) != 2 || x[0].Value != "XRF000" || x[1].Address != "xrf757.example.net" || x[1].Port != 0 {
		t.Fatalf("dextra: %+v", x)
	}
	if d := parse(ModeDCS, fixture(t, "DCS_Hosts.txt")); len(d) != 3 || d[1].Address != "192.0.2.51" || d[2].Value != "XLX307" {
		t.Fatalf("dcs: %+v", d)
	}
	if r := parse(ModeDPlus, fixture(t, "DPlus_Hosts.txt")); len(r) != 2 || r[0].Value != "REF001" || r[1].Value != "REF050" || r[1].Address != "ref050.example.net" || r[1].Port != 0 {
		t.Fatalf("dplus: %+v", r)
	}
	if got := parse("dmr", []byte("\xef\xbb\xbf")); len(got) != 0 {
		t.Fatal(got)
	}
}

type srv struct {
	hits    int32
	cond    int32
	ua      atomic.Value
	failAll atomic.Bool
}

func (s *srv) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&s.hits, 1)
		s.ua.Store(r.Header.Get("User-Agent"))
		if s.failAll.Load() {
			w.Write([]byte("# nothing usable\n"))
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/dl/")
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			atomic.AddInt32(&s.cond, 1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write(b)
	})
}

type set map[string]string

func (s set) GetSetting(k string) (string, error) { return s[k], nil }

func TestRefreshResolveAndKeep(t *testing.T) {
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := New(Options{Dir: dir, Version: "9.9", Settings: set{SettingBaseURL: ts.URL + "/dl"}, Now: func() time.Time { return now }})
	if _, err := m.Get("ysf"); !errors.Is(err, ErrNoList) {
		t.Fatal(err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ua := s.ua.Load().(string); ua != "nodespot/9.9 (+https://w1jar.github.io/nodespot)" {
		t.Fatal(ua)
	}
	l, err := m.Get("ysf")
	if err != nil || len(l.Items) != 2 || l.ETag == "" || l.Mode != "ysf" {
		t.Fatalf("%+v %v", l, err)
	}
	if tg, ok := m.Resolve("YSF", "00001"); !ok || tg.Host != "192.0.2.20" || tg.Port != 42000 || tg.Room != "00001" {
		t.Fatalf("%+v", tg)
	}
	if tg, ok := m.Resolve("ysf", "Test Room"); !ok || tg.Room != "00001" {
		t.Fatalf("%+v", tg)
	}
	if tg, ok := m.Resolve("ysf", "192.0.2.99:42000"); !ok || tg.Host != "192.0.2.99" || tg.Port != 42000 {
		t.Fatalf("%+v", tg)
	}
	for v, room := range map[string]string{"00001#22": "00001#22", "Test Room#7": "00001#7", "00001#0": "00001"} {
		if tg, ok := m.Resolve("ysf", v); !ok || tg.Room != room || tg.Host != "192.0.2.20" || tg.Port != 42000 {
			t.Errorf("%s: %+v %v", v, tg, ok)
		}
	}
	if tg, ok := m.Resolve("ysf", "192.0.2.99:42000#22"); !ok || tg.Host != "192.0.2.99" || tg.Port != 42000 || tg.Room != "" {
		t.Errorf("host and DG-ID: %+v %v", tg, ok)
	}
	for _, v := range []string{"99999#22", "00001#100"} {
		if _, ok := m.Resolve("ysf", v); ok {
			t.Errorf("%s resolved", v)
		}
	}
	if _, ok := m.Resolve("ysf", "192.0.2.99:042"); ok {
		t.Fatal("leading zero port accepted")
	}
	if _, ok := m.Resolve("p25", "99999"); ok {
		t.Fatal("unknown TG resolved")
	}
	if tg, ok := m.Resolve("nxdn", "65000"); !ok || tg.Port != 41400 {
		t.Fatalf("%+v", tg)
	}
	if tg, ok := m.Resolve("m17", "M17-A1B C"); !ok || tg.Room != "M17-A1B C" || tg.Host != "192.0.2.30" || tg.Port != 17001 {
		t.Fatalf("%+v", tg)
	}
	for _, v := range []string{"M17-A1B", "M17-QQQ C", "M17-A1B c", "M17-A1B CC"} {
		if _, ok := m.Resolve("M17", v); ok {
			t.Fatalf("m17 %q resolved", v)
		}
	}
	for v, want := range map[string]ctl.Target{
		"XRF757 C": {Room: "XRF757 C", Host: "xrf757.example.net", Port: 30001},
		"dcs001b":  {Room: "DCS001 B", Host: "192.0.2.50", Port: 30051},
		"XLX307 D": {Room: "XLX307 D", Host: "xlx307.example.net", Port: 30001},
		"REF050 C": {Room: "REF050 C", Host: "ref050.example.net", Port: 20001},
		"REF050C":  {Room: "REF050 C", Host: "ref050.example.net", Port: 20001},
		"ref050 c": {Room: "REF050 C", Host: "ref050.example.net", Port: 20001},
	} {
		if tg, ok := m.Resolve("DSTAR", v); !ok || tg != want {
			t.Fatalf("dstar %q: %+v %v", v, tg, ok)
		}
	}
	// XRF001 is only in the DPlus fixture, where it does not belong; the
	// DPlus list takes upper case names only, as the others do
	for _, v := range []string{"XRF757", "XRF999 A", "DCS001 1", "REF050", "REF999 C", "XRF001 A", "REF002 A"} {
		if _, ok := m.Resolve("dstar", v); ok {
			t.Fatalf("dstar %q resolved", v)
		}
	}
	if tg, ok := m.Resolve("dstar", "REF001 A"); !ok || tg.Host != "192.0.2.60" {
		t.Fatalf("REF001 from the DPlus list, not the DExtra one: %+v %v", tg, ok)
	}
	for v, want := range map[string]string{"REF050 C": ModeDPlus, "REF050": ModeDPlus, "XRF757 A": ModeDExtra, "XLX307 D": ModeDCS, "DCS001 C": ModeDCS} {
		if got := ListOf("dstar", v); got != want {
			t.Fatalf("ListOf(dstar, %q) = %q, want %q", v, got, want)
		}
	}
	if _, ok := m.Resolve("dmr", "192.0.2.10"); ok {
		t.Fatal("dmr is not resolved here")
	}
	// too soon, then allowed after ManualEvery
	if err := m.Refresh(context.Background()); !errors.Is(err, ErrTooSoon) {
		t.Fatal(err)
	}
	if st := m.Status(); st.NextManual == "" || st.Lists["dmr"].Entries != 2 {
		t.Fatalf("%+v", st)
	}
	now = now.Add(ManualEvery + time.Second)
	// a bad download keeps the last good copy
	s.failAll.Store(true)
	if err := m.Refresh(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if l, err := m.Get("ysf"); err != nil || len(l.Items) != 2 {
		t.Fatal("last good copy lost")
	}
	if st := m.Status(); st.Lists["ysf"].Error == "" {
		t.Fatal("error not reported")
	}
	if m2 := entries(t, dir); m2 != 2 {
		t.Fatalf("saved file: %d", m2)
	}
	if ms, _ := filepath.Glob(filepath.Join(dir, ".dl-*")); len(ms) != 0 {
		t.Fatalf("temp files left: %v", ms)
	}
}

func entries(t *testing.T, dir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "YSF_Hosts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return len(ParseYSF(b))
}

func TestLoadAndConditional(t *testing.T) {
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	dir := t.TempDir()
	o := Options{Dir: dir, Settings: set{SettingBaseURL: ts.URL + "/dl/"}}
	m := New(o)
	if err := m.refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	// a new manager loads from disk and sends the conditional header
	m2 := New(o)
	m2.Load()
	if _, err := m2.Get("p25"); err != nil {
		t.Fatal(err)
	}
	if err := m2.refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&s.cond) != int32(len(Modes)) {
		t.Fatalf("conditional hits: %d", s.cond)
	}
	if _, err := m2.Get("bogus"); err == nil {
		t.Fatal("bad mode accepted")
	}
}

func TestDisabledAndRun(t *testing.T) {
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	var on atomic.Bool
	m := New(Options{Dir: t.TempDir(), Settings: set{SettingBaseURL: ts.URL + "/dl/"}, Enabled: on.Load, FirstDelay: 10 * time.Millisecond})
	if err := m.Refresh(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	time.Sleep(100 * time.Millisecond)
	if atomic.LoadInt32(&s.hits) != 0 {
		t.Fatal("downloaded while disabled")
	}
	cancel()
	<-done
	on.Store(true)
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() { m.Run(ctx2); close(done2) }()
	// Stop Run and wait for it before t.TempDir is removed: it may still be
	// writing the other lists.
	defer func() { cancel2(); <-done2 }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := m.Get("dmr"); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("never downloaded")
}

func TestBaseURLInvalidFallsBack(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), Settings: set{SettingBaseURL: "file:///etc"}})
	if m.baseURL() != DefaultBaseURL {
		t.Fatal(m.baseURL())
	}
}

func TestBMMasters(t *testing.T) {
	data := []byte("# comment\n" +
		"BM_3104_United_States\t\t0000\t\t3104.master.example.net\t\tpassw0rd\t\t62031\n" +
		"BM_2001_Netherlands\t\t0000\t\t2001.master.example.net\t\tpassw0rd\t\t62031\n" +
		"BM_Bad_Name\t\t0000\t\tbad.master.example.net\t\tpassw0rd\t\t62031\n" +
		"BM_3104_Again\t\t0000\t\t3104.master.example.net\t\tpassw0rd\t\t62031\n" +
		"FreeDMR_Example\t\t0000\t\tfree.example.net\t\tpassw0rd\t\t62031\n")
	got := BMMasters(ParseDMR(data))
	if len(got) != 2 {
		t.Fatalf("got %d masters: %+v", len(got), got)
	}
	if got[0].Value != "2001.master.example.net" || got[0].Name != "2001 – Netherlands" {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Value != "3104.master.example.net" || got[1].Name != "3104 – United States" || got[1].Port != 0 {
		t.Errorf("second: %+v", got[1])
	}
	if len(BMMasters(nil)) != 0 {
		t.Error("nil list must give no masters")
	}
}

func TestOtherDMRMasters(t *testing.T) {
	data := []byte("# comment\n" +
		"BM_3104_United_States\t\t0000\t\t3104.master.example.net\t\tpassw0rd\t\t62031\n" +
		"TGIF_Network\t\t0000\t\ttgif.example.net\t\tpassw0rd\t\t62031\n" +
		"tgif_lower\t\t0000\t\ttgif2.example.net\t\tpassw0rd\t\t62031\n" +
		"XLX_Example\t\t0000\t\t192.0.2.30\t\texample-pass\t\t62030\n" +
		"FreeDMR_Example\t\t0000\t\tfree.example.net\t\tpassw0rd\t\t62031\n" +
		"FreeDMR_Again\t\t0000\t\tfree.example.net\t\tpassw0rd\t\t62031\n")
	got := OtherDMRMasters(ParseDMR(data))
	if len(got) != 2 {
		t.Fatalf("got %d: %+v", len(got), got)
	}
	if got[0].Name != "XLX_Example" || got[0].Value != "192.0.2.30" || got[0].Port != 62030 || got[0].Password != "example-pass" {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Name != "FreeDMR_Example" || got[1].Port != 62031 || got[1].Password != "passw0rd" {
		t.Errorf("second: %+v", got[1])
	}
	if len(OtherDMRMasters(nil)) != 0 {
		t.Error("nil list must give no masters")
	}
}

// A failed check is tried again after Retry, not a day later, and a failed
// manual refresh does not block the next one.
func TestRetryAfterFailure(t *testing.T) {
	s := &srv{}
	s.failAll.Store(true)
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: set{SettingBaseURL: ts.URL + "/dl/"},
		FirstDelay: 10 * time.Millisecond, Retry: 50 * time.Millisecond, Logger: log.New(io.Discard, "", 0)})
	if err := m.Refresh(context.Background()); err == nil {
		t.Fatal("a refresh of unusable files succeeded")
	}
	if err := m.Refresh(context.Background()); errors.Is(err, ErrTooSoon) {
		t.Fatal("a failed manual refresh blocked the next one")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(100 * time.Millisecond)
	s.failAll.Store(false)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := m.Get("dmr"); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("never retried after the failure")
}

func TestRetryWaitBackoff(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i, w := range want {
		if got := m.retryWait(i + 1); got != w {
			t.Errorf("failure %d: %s, want %s", i+1, got, w)
		}
	}
}

// A missing list is fetched at once, not after FirstDelay, and a failure is
// retried on the short backoff.
func TestRunFetchesMissingAtOnce(t *testing.T) {
	s := &srv{}
	s.failAll.Store(true)
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: set{SettingBaseURL: ts.URL + "/dl/"},
		FirstDelay: time.Hour, Retry: time.Hour, RetryMin: 20 * time.Millisecond, Logger: log.New(io.Discard, "", 0)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for atomic.LoadInt32(&s.hits) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if atomic.LoadInt32(&s.hits) == 0 {
		t.Fatal("no download although the lists are missing")
	}
	// the failed check is retried long before Retry (1 h)
	s.failAll.Store(false)
	for time.Now().Before(deadline) {
		if _, err := m.Get("dmr"); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never retried")
}

// With every list on disk the first check waits for FirstDelay.
func TestRunWaitsWhenAllOnDisk(t *testing.T) {
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	dir := t.TempDir()
	m := New(Options{Dir: dir, Settings: set{SettingBaseURL: ts.URL + "/dl/"}})
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	hits := atomic.LoadInt32(&s.hits)
	m2 := New(Options{Dir: dir, Settings: set{SettingBaseURL: ts.URL + "/dl/"}, FirstDelay: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m2.Run(ctx); close(done) }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	<-done
	if m2.missing() || atomic.LoadInt32(&s.hits) != hits {
		t.Fatalf("checked before FirstDelay: %d vs %d", s.hits, hits)
	}
}

func TestRefreshIfMissing(t *testing.T) {
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: set{SettingBaseURL: ts.URL + "/dl/"}})
	if !m.RefreshIfMissing("ysf") {
		t.Fatal("list reported present")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := m.Get("ysf"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := m.Get("ysf"); err != nil {
		t.Fatal("not downloaded")
	}
	// let the background refresh finish the other lists before counting hits
	for time.Now().Before(deadline) {
		m.mu.Lock()
		busy := m.busy
		m.mu.Unlock()
		if !busy && !m.missing() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// not a manual refresh: the admin's button is not blocked
	if st := m.Status(); st.NextManual != "" {
		t.Fatalf("counted as manual: %+v", st)
	}
	if m.RefreshIfMissing("ysf") || m.RefreshIfMissing("bogus") {
		t.Fatal("present or invalid list reported missing")
	}
	// busy: no second download
	m.mu.Lock()
	m.busy = true
	m.mu.Unlock()
	hits := atomic.LoadInt32(&s.hits)
	m.RefreshIfMissing("p25")
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(&s.hits) != hits {
		t.Fatal("started a download while busy")
	}
}

func TestLookupFile(t *testing.T) {
	dir := t.TempDir()
	if _, ok := LookupFile(dir, "ysf", "12345"); ok {
		t.Fatal("found in a missing file")
	}
	if err := os.WriteFile(filepath.Join(dir, files["ysf"]), []byte("12345;Test Room;A test;ysf.example.net;42000;0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, files["nxdn"]), []byte("10\tnxdn.example.net\t41400\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if it, ok := LookupFile(dir, "ysf", "12345"); !ok || it.Address != "ysf.example.net" || it.Port != 42000 {
		t.Fatalf("ysf %+v %v", it, ok)
	}
	if it, ok := LookupFile(dir, "nxdn", "00010"); !ok || it.Address != "nxdn.example.net" || it.Value != "10" {
		t.Fatalf("nxdn %+v %v", it, ok)
	}
	if err := os.WriteFile(filepath.Join(dir, files["p25"]), []byte("10100\tp25.example.net\t42010\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, files["m17"]), []byte("M17-123\tm17.example.net\t17000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if it, ok := LookupFile(dir, "p25", "10100"); !ok || it.Address != "p25.example.net" || it.Port != 42010 {
		t.Fatalf("p25 %+v %v", it, ok)
	}
	for _, v := range []string{"M17-123", "M17-123 B"} {
		if it, ok := LookupFile(dir, "m17", v); !ok || it.Address != "m17.example.net" || it.Port != 17000 || it.Value != "M17-123" {
			t.Fatalf("m17 %q %+v %v", v, it, ok)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, files[ModeDExtra]), []byte("XRF757\txrf757.example.net\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, files[ModeDCS]), []byte("DCS001\t192.0.2.50\tL\nXLX307\t192.0.2.51\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for v, addr := range map[string]string{"XRF757 B": "xrf757.example.net", "xrf757": "xrf757.example.net", "DCS001C": "192.0.2.50", "XLX307 A": "192.0.2.51"} {
		if it, ok := LookupFile(dir, ModeDStar, v); !ok || it.Address != addr {
			t.Fatalf("dstar %q %+v %v", v, it, ok)
		}
	}
	if n := NamesFile(dir, ModeDStar); !reflect.DeepEqual(n, []string{"XRF757", "DCS001", "XLX307"}) {
		t.Fatalf("dstar names %v", n)
	}
	for _, c := range [][2]string{{"ysf", "54321"}, {"nxdn", "0"}, {"p25", "10"}, {"m17", "M17-124 A"}, {"m17", ""}, {"dstar", "XRF001 A"}, {"dstar", "DCS002"}} {
		if _, ok := LookupFile(dir, c[0], c[1]); ok {
			t.Errorf("%v found", c)
		}
	}
}

func TestItemsFile(t *testing.T) {
	dir := t.TempDir()
	if l := ItemsFile(dir, "ysf"); l != nil {
		t.Fatalf("a missing file gave %v", l)
	}
	for mode, data := range map[string]string{
		"ysf": "\xef\xbb\xbf12345;Test Room;A test;ysf.example.net;42000;0\n",
		"m17": "M17-123\tm17.example.net\t17000\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, files[mode]), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if l := ItemsFile(dir, "ysf"); len(l) != 1 || l[0].Value != "12345" || l[0].Name != "Test Room" {
		t.Fatalf("ysf %+v", l)
	}
	if l := ItemsFile(dir, "m17"); len(l) != 1 || l[0].Value != "M17-123" {
		t.Fatalf("m17 %+v", l)
	}
	if l := ItemsFile(dir, "allstar"); l != nil {
		t.Fatalf("a mode with no list gave %v", l)
	}
}

// The node daemon runs as another user: under the service's umask (0027) the
// folder must still be 0755 and the lists 0644, also for a folder that an
// earlier version created 0750. Not parallel: it changes the process umask.
func TestPermissionsUnderRestrictiveUmask(t *testing.T) {
	old := syscall.Umask(0o027)
	defer syscall.Umask(old)
	s := &srv{}
	ts := httptest.NewServer(s.handler(t))
	defer ts.Close()
	dir := filepath.Join(t.TempDir(), "hostlists")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: dir, Version: "9.9", Settings: set{SettingBaseURL: ts.URL + "/dl"}})
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("folder: %v %v", fi, err)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range ents {
		if e.Name() == metaName {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.Mode().Perm() != 0o644 {
			t.Fatalf("%s: %v %v", e.Name(), fi, err)
		}
		n++
	}
	if n == 0 {
		t.Fatal("no list files written")
	}
}
