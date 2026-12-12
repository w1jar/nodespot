package statpost

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []chan time.Time
	fired   int
	armed   chan struct{}
	r       *Reporter
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Unix(1000, 0), armed: make(chan struct{}, 100)}
}
func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}
func (c *fakeClock) After(time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waiters = append(c.waiters, ch)
	c.armed <- struct{}{}
	return ch
}

// tick waits for the loop to arm its timer, advances d and releases it.
func (c *fakeClock) tick(t *testing.T, d time.Duration) {
	t.Helper()
	idle(t, c.r)
	select {
	case <-c.armed:
	case <-time.After(10 * time.Second):
		t.Fatal("loop never armed a timer")
	}
	c.mu.Lock()
	c.now = c.now.Add(d)
	ch := c.waiters[c.fired]
	c.fired++
	c.mu.Unlock()
	ch <- time.Now()
}

type server struct {
	*httptest.Server
	reqs   chan *http.Request
	mu     sync.Mutex
	status int
	block  chan struct{}
}

func newServer(t *testing.T) *server {
	t.Helper()
	s := &server{reqs: make(chan *http.Request, 100), status: 200}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		st, blk := s.status, s.block
		s.mu.Unlock()
		s.reqs <- r
		if blk != nil {
			<-blk
		}
		w.WriteHeader(st)
	}))
	t.Cleanup(s.Close)
	return s
}

// idle waits until r has no request in flight.
func idle(t *testing.T, r *Reporter) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r.mu.Lock()
		f := r.inflight
		r.mu.Unlock()
		if !f {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("request never finished")
		}
		time.Sleep(time.Millisecond)
	}
}

func (s *server) setStatus(c int) { s.mu.Lock(); s.status = c; s.mu.Unlock() }

func (s *server) next(t *testing.T) *http.Request {
	t.Helper()
	select {
	case r := <-s.reqs:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("no request")
	}
	return nil
}

func (s *server) none(t *testing.T) {
	t.Helper()
	select {
	case r := <-s.reqs:
		t.Fatalf("unexpected request %s", r.URL)
	case <-time.After(100 * time.Millisecond):
	}
}

func start(t *testing.T, cfg Config) (*Reporter, *fakeClock) {
	t.Helper()
	clk := newClock()
	cfg.Clock = clk
	if cfg.Node == "" {
		cfg.Node = "1997"
	}
	r, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	clk.r = r
	t.Cleanup(r.Stop)
	return r, clk
}

func TestLinkPostFormat(t *testing.T) {
	srv := newServer(t)
	_, _ = start(t, Config{URL: srv.URL + "/uhandler", Version: "1.4.17",
		Links: func() []Link { return []Link{{Node: "1999", Mode: ModeTransceive}} }})
	req := srv.next(t)
	want := "/uhandler?node=1997&time=1000&seqno=1&nodes=T1999&apprptvers=1.4.17&apprptuptime=0" +
		"&totalkerchunks=0&totalkeyups=0&totaltxtime=0&timeouts=0&totalexecdcommands=0&keyed=0&keytime=0"
	if got := req.URL.RequestURI(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if ua := req.Header.Get("User-Agent"); ua != "nodespot/1.4.17 (+https://w1jar.github.io/nodespot)" {
		t.Fatalf("user agent %q", ua)
	}
	if req.Method != http.MethodGet {
		t.Fatalf("method %s", req.Method)
	}
}

func TestSeqnoAndKeyPosts(t *testing.T) {
	srv := newServer(t)
	r, clk := start(t, Config{URL: srv.URL, Version: "dev"})
	q := func(req *http.Request) url.Values { return req.URL.Query() }
	if v := q(srv.next(t)); v.Get("seqno") != "1" || v.Get("nodes") != "" || !v.Has("nodes") {
		t.Fatalf("first %v", v)
	}
	clk.advance(5 * time.Second)
	idle(t, r)
	r.Keyed(true)
	k := srv.next(t)
	if v := q(k); v.Get("seqno") != "2" || v.Get("keyed") != "1" || v.Get("keytime") != "0" || v.Has("nodes") {
		t.Fatalf("key-up %v", v)
	}
	clk.advance(7 * time.Second)
	idle(t, r)
	r.Keyed(false)
	if v := q(srv.next(t)); v.Get("seqno") != "3" || v.Get("keyed") != "0" || v.Get("keytime") != "0" {
		t.Fatalf("un-key %v", v)
	}
	r.Keyed(false) // no change: nothing sent
	srv.none(t)
	clk.tick(t, 3*time.Second) // 3 s after the un-key
	v := q(srv.next(t))
	if v.Get("seqno") != "4" || v.Get("totalkeyups") != "1" || v.Get("totaltxtime") != "7" ||
		v.Get("keyed") != "0" || v.Get("keytime") != "3" {
		t.Fatalf("second link post %v", v)
	}
}

func TestKeyedTimeWhileKeyed(t *testing.T) {
	srv := newServer(t)
	r, clk := start(t, Config{URL: srv.URL})
	srv.next(t)
	idle(t, r)
	r.Keyed(true)
	srv.next(t)
	clk.tick(t, 30*time.Second)
	v := srv.next(t).URL.Query()
	if v.Get("keyed") != "1" || v.Get("keytime") != "30" || v.Get("totaltxtime") != "30" || v.Get("totalkeyups") != "1" {
		t.Fatalf("%v", v)
	}
}

func TestNodesList(t *testing.T) {
	for _, tc := range []struct {
		name  string
		links []Link
		want  string
	}{
		{"idle", nil, ""},
		{"connecting", []Link{{"1999", ModeConnecting}}, "C1999"},
		{"up", []Link{{"1999", ModeTransceive}}, "T1999"},
		{"default mode", []Link{{"1999", 0}}, "T1999"},
		{"several", []Link{{"1999", ModeTransceive}, {"2000", ModeMonitor}, {"2001", ModeConnecting}}, "T1999,R2000,C2001"},
		{"app callsign", []Link{{"N0CALL/P", ModeTransceive}}, "TN0CALL%2FP"},
	} {
		if got := NodesList(tc.links); got != tc.want {
			t.Errorf("%s: %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestClampInterval(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{
		0: 60 * time.Second, -1: 60 * time.Second, time.Second: 30 * time.Second,
		29 * time.Second: 30 * time.Second, 30 * time.Second: 30 * time.Second,
		90 * time.Second: 90 * time.Second, 600 * time.Second: 600 * time.Second,
		601 * time.Second: 600 * time.Second, time.Hour: 600 * time.Second,
	} {
		if got := ClampInterval(in); got != want {
			t.Errorf("ClampInterval(%v) = %v want %v", in, got, want)
		}
	}
	r, err := New(Config{Node: "1997", Interval: time.Second})
	if err != nil || r.cfg.Interval != MinInterval {
		t.Fatalf("New interval %v %v", r.cfg.Interval, err)
	}
}

func TestNewNeedsNode(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestKeyedBeforeStartSendsNothing(t *testing.T) {
	srv := newServer(t)
	r, err := New(Config{Node: "1997", URL: srv.URL, Clock: newClock()})
	if err != nil {
		t.Fatal(err)
	}
	r.Keyed(true)
	srv.none(t)
}

func TestStopSendsNothingMore(t *testing.T) {
	srv := newServer(t)
	r, _ := start(t, Config{URL: srv.URL})
	srv.next(t)
	r.Stop()
	r.Keyed(true)
	srv.none(t)
}

func TestInFlightSkipsTick(t *testing.T) {
	srv := newServer(t)
	srv.block = make(chan struct{})
	r, _ := start(t, Config{URL: srv.URL})
	srv.next(t) // first post is held
	r.Keyed(true)
	srv.none(t) // skipped: one at a time
	close(srv.block)
}

func TestFailureLoggedOncePerStreak(t *testing.T) {
	srv := newServer(t)
	srv.setStatus(500)
	var buf bytes.Buffer
	var mu sync.Mutex
	lg := slog.New(slog.NewTextHandler(syncWriter{&buf, &mu}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	_, clk := start(t, Config{URL: srv.URL + "/uhandler", Logger: lg})
	logs := func() string { mu.Lock(); defer mu.Unlock(); return buf.String() }
	waitLog := func(sub string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !strings.Contains(logs(), sub) {
			if time.Now().After(deadline) {
				t.Fatalf("log lacks %q: %s", sub, logs())
			}
			time.Sleep(time.Millisecond)
		}
	}
	srv.next(t)
	waitLog("failed")
	for i := 0; i < 3; i++ {
		clk.tick(t, time.Minute)
		srv.next(t)
	}
	time.Sleep(50 * time.Millisecond)
	if n := strings.Count(logs(), "failed"); n != 1 {
		t.Fatalf("%d failure lines:\n%s", n, logs())
	}
	if strings.Contains(logs(), "seqno") || strings.Contains(logs(), "?") {
		t.Fatalf("log carries the query: %s", logs())
	}
	srv.setStatus(200)
	clk.tick(t, time.Minute)
	srv.next(t)
	waitLog("work again")
	srv.setStatus(500)
	clk.tick(t, time.Minute)
	srv.next(t)
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(logs(), "failed") < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("no second streak line: %s", logs())
		}
		time.Sleep(time.Millisecond)
	}
}

type syncWriter struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func TestRunningFalseSendsNoLinkPosts(t *testing.T) {
	srv := newServer(t)
	var mu sync.Mutex
	running := false
	r, clk := start(t, Config{URL: srv.URL, Interval: time.Hour,
		Running: func() bool { mu.Lock(); defer mu.Unlock(); return running }})
	srv.none(t) // the first post at Start is skipped
	clk.tick(t, time.Hour)
	srv.none(t) // so is the one after an interval

	mu.Lock()
	running = true
	mu.Unlock()
	r.LinksChanged()
	req := srv.next(t)
	if !strings.Contains(req.URL.RawQuery, "&nodes=") {
		t.Fatalf("not a link post: %s", req.URL)
	}
	srv.none(t)
}

func TestRunningNilAlwaysSends(t *testing.T) {
	srv := newServer(t)
	start(t, Config{URL: srv.URL})
	srv.next(t)
}

func TestLinksChangedPostsSoon(t *testing.T) {
	srv := newServer(t)
	var mu sync.Mutex
	links := []Link{{Node: "2000"}}
	r, _ := start(t, Config{URL: srv.URL, Interval: time.Hour,
		Links: func() []Link { mu.Lock(); defer mu.Unlock(); return append([]Link(nil), links...) }})
	if q := srv.next(t).URL.Query().Get("nodes"); q != "T2000" {
		t.Fatalf("first nodes=%q", q)
	}
	idle(t, r)
	mu.Lock()
	links = []Link{{Node: "2000"}, {Node: "2001", Mode: ModeMonitor}}
	mu.Unlock()
	t0 := time.Now()
	r.LinksChanged()
	req := srv.next(t)
	if d := time.Since(t0); d < LinkPostDelay/2 || d > 3*time.Second {
		t.Fatalf("post after %v, want about %v", d, LinkPostDelay)
	}
	if q := req.URL.Query().Get("nodes"); q != "T2000,R2001" {
		t.Fatalf("nodes=%q", q)
	}
}

func TestLinksChangedBurstOnePost(t *testing.T) {
	srv := newServer(t)
	r, _ := start(t, Config{URL: srv.URL, Interval: time.Hour})
	srv.next(t) // the post at Start
	idle(t, r)
	for i := 0; i < 5; i++ {
		r.LinksChanged()
		time.Sleep(10 * time.Millisecond)
	}
	srv.next(t)
	// Kicks that arrived during the wait were folded in: no second post.
	select {
	case req := <-srv.reqs:
		t.Fatalf("second post %s", req.URL)
	case <-time.After(2*LinkPostDelay + 100*time.Millisecond):
	}
}
