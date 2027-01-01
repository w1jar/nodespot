package echolink

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	el "github.com/w1jar/nodespot/internal/native/echolink"
	"github.com/w1jar/nodespot/internal/native/mode"
)

type fakeConn struct {
	st     el.Station
	recv   chan el.Frame
	events chan el.Event
	done   chan struct{}
	once   sync.Once

	mu      sync.Mutex
	err     error
	sent    int
	flushes int
	closed  bool
}

func (c *fakeConn) Recv() <-chan el.Frame   { return c.recv }
func (c *fakeConn) Events() <-chan el.Event { return c.events }
func (c *fakeConn) Done() <-chan struct{}   { return c.done }
func (c *fakeConn) Err() error              { c.mu.Lock(); defer c.mu.Unlock(); return c.err }
func (c *fakeConn) Send(el.Frame) error     { c.mu.Lock(); c.sent++; c.mu.Unlock(); return nil }
func (c *fakeConn) Flush() error            { c.mu.Lock(); c.flushes++; c.mu.Unlock(); return nil }
func (c *fakeConn) Station() el.Station     { return c.st }
func (c *fakeConn) Status() el.ConnStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	// The counters follow what the mode did: a packet per two frames sent.
	return el.ConnStatus{Station: c.st, TxPackets: uint64(c.sent / 2), RxPackets: 5,
		RxLate: 1, RxBad: 2, RxDropped: 3, TxErrors: 4}
}
func (c *fakeConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.end(nil)
	return nil
}
func (c *fakeConn) end(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
	})
}

type fakeDir struct {
	mu       sync.Mutex
	conns    []*fakeConn
	closed   bool
	stations []el.Station
	listErr  error
	fetches  int
}

func (d *fakeDir) Connect(_ context.Context, target string) (Conn, error) {
	if target == "N9NONE" {
		return nil, el.ErrNotFound
	}
	c := &fakeConn{st: el.Station{Callsign: target, Location: "Example Town", ID: 1234567},
		recv: make(chan el.Frame, 10), events: make(chan el.Event, 10), done: make(chan struct{})}
	d.mu.Lock()
	d.conns = append(d.conns, c)
	d.mu.Unlock()
	return c, nil
}
func (d *fakeDir) Close() error      { d.mu.Lock(); d.closed = true; d.mu.Unlock(); return nil }
func (d *fakeDir) Status() el.Status { return el.Status{LoggedIn: true, Server: "dir.example.net"} }
func (d *fakeDir) Stations(context.Context) ([]el.Station, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fetches++
	return d.stations, d.listErr
}
func (d *fakeDir) conn(t *testing.T, n int) *fakeConn {
	t.Helper()
	waitFor(t, "conn", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.conns) >= n })
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.conns[n-1]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second) // generous for a loaded CI runner
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type loginGate struct {
	mu    sync.Mutex
	calls int
	cfgs  []el.Config
	errs  []error // returned in order, then success
	open  chan struct{}
	dir   *fakeDir
}

func (g *loginGate) login(ctx context.Context, cfg el.Config) (Directory, error) {
	g.mu.Lock()
	g.calls++
	g.cfgs = append(g.cfgs, cfg)
	var err error
	if len(g.errs) > 0 {
		err, g.errs = g.errs[0], g.errs[1:]
	}
	g.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if g.open != nil {
		select {
		case <-g.open:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return g.dir, nil
}

func newMode(t *testing.T, g *loginGate, vals map[string]string) *Mode {
	t.Helper()
	return newModeEnv(t, g, vals, mode.Env{Callsign: "n0call"})
}

func newModeEnv(t *testing.T, g *loginGate, vals map[string]string, env mode.Env) *Mode {
	t.Helper()
	s := mode.Settings{Values: map[string]string{KeyPassword: "pw-secret"}}
	for k, v := range vals {
		s.Values[k] = v
	}
	if err := Spec().CheckEnv(env, s); err != nil {
		t.Fatal(err)
	}
	m, err := New(env, s, Options{Login: g.login, Retry: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestConfig(t *testing.T) {
	g := &loginGate{dir: &fakeDir{}}
	m := newMode(t, g, map[string]string{KeyServers: "dir1.example.net, dir2.example.net:5200", KeyName: "Pat"})
	if m.cfg.Callsign != "N0CALL-L" || len(m.cfg.Servers) != 2 || m.cfg.Name != "Pat" {
		t.Fatalf("cfg %+v", m.cfg)
	}
	m = newMode(t, g, map[string]string{KeyCallsign: "n1call-r"})
	if m.cfg.Callsign != "N1CALL-R" {
		t.Fatalf("callsign %q", m.cfg.Callsign)
	}
	if err := Spec().Check(mode.Settings{}); err == nil || !strings.Contains(err.Error(), "password is required") {
		t.Fatalf("Check: %v", err)
	}
}

func TestNodeType(t *testing.T) {
	g := &loginGate{dir: &fakeDir{}}
	for _, c := range []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{KeyNodeType: NodeSimplex}, "N0CALL-L"},
		{map[string]string{KeyNodeType: NodeRepeater}, "N0CALL-R"},
		{map[string]string{KeyNodeType: NodeRepeater, KeyCallsign: "n1call-l"}, "N1CALL-L"},
		{map[string]string{KeyCallsign: "n1call"}, "N1CALL"},
	} {
		if m := newMode(t, g, c.set); m.cfg.Callsign != c.want {
			t.Errorf("%v: callsign %q, want %q", c.set, m.cfg.Callsign, c.want)
		}
	}
	if nodeSuffix("nonsense") != "-L" || nodeSuffix("") != "-L" {
		t.Fatal("unknown node type is not -L")
	}
	if err := Spec().Check(mode.Settings{Values: map[string]string{KeyPassword: "x", KeyNodeType: "Base"}}); err == nil {
		t.Fatal("bad node type accepted")
	}
	if err := Spec().CheckEnv(mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: map[string]string{KeyPassword: "x"}}); err != nil {
		t.Fatalf("no node type key: %v", err)
	}
}

func TestPendingTargetAndAudio(t *testing.T) {
	g := &loginGate{dir: &fakeDir{}, open: make(chan struct{})}
	m := newMode(t, g, nil)
	_ = m.Start(context.Background())
	if err := m.Connect(context.Background(), mode.Target{ID: "*example*"}); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.State != mode.StateConnecting || st.Target.ID != "*EXAMPLE*" {
		t.Fatalf("status before login %+v", st)
	}
	if m.TxLinked() {
		t.Fatal("TxLinked before the station is connected")
	}
	close(g.open)
	c := g.dir.conn(t, 1)
	if c.st.Callsign != "*EXAMPLE*" {
		t.Fatalf("called %q", c.st.Callsign)
	}
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	if !m.TxLinked() {
		t.Fatal("not TxLinked with a station connected")
	}
	c.events <- el.Event{Kind: el.EventPeer, Callsign: "*EXAMPLE*", Name: "Conference"}
	c.events <- el.Event{Kind: el.EventTalkStart, Callsign: "N1CALL"}
	var f el.Frame
	f[3] = 7
	c.recv <- f
	select {
	case snd := <-m.Recv():
		got := snd.PCM
		if got[3] != 7 {
			t.Fatal("frame")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no audio")
	}
	waitFor(t, "talker", func() bool { tk := m.Status().Talker; return tk != nil && tk.Callsign == "N1CALL" })
	c.events <- el.Event{Kind: el.EventTalkStop}
	waitFor(t, "quiet", func() bool { return !m.Talking() })
	m.Send(f)
	m.Send(f)
	m.EndTx()
	m.EndTx() // a second EndTx without audio does not flush again
	c.mu.Lock()
	sent, fl := c.sent, c.flushes
	c.mu.Unlock()
	if sent != 2 || fl != 1 {
		t.Fatalf("sent %d flushes %d", sent, fl)
	}
	// The end of the transmission updates the link counters at once.
	want := mode.LinkStats{Proto: "echolink", RxVoiceFull: 5, TxVoice: 1, Late: 1, ParseErrors: 2, Dropped: 3, TxErrors: 4}
	if l := m.Status().Link; l == nil || *l != want {
		t.Fatalf("link stats %+v, want %+v", l, want)
	}
	// Remote bye: back to ready, still logged in.
	c.end(el.ErrRemoteBye)
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	// New target, then Stop logs off.
	_ = m.Connect(context.Background(), mode.Target{ID: "N1CALL-L"})
	c2 := g.dir.conn(t, 2)
	waitFor(t, "connected 2", func() bool { return m.Status().State == mode.StateConnected })
	_ = m.Stop()
	if !c2.closed || !g.dir.closed || m.Status().State != mode.StateIdle {
		t.Fatalf("after Stop: conn closed %v dir closed %v state %s", c2.closed, g.dir.closed, m.Status().State)
	}
}

// The station's node number comes from the directory with the connection, not
// from an earlier link's target.
func TestTargetNumber(t *testing.T) {
	m := newMode(t, &loginGate{dir: &fakeDir{}}, nil)
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitFor(t, "login", func() bool { return m.State() == mode.StateReady })
	if err := m.Connect(context.Background(), mode.Target{ID: "n1call-r", Name: "Club", Number: 5}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "link", func() bool { return m.State() == mode.StateConnected })
	if to := m.Status().Target; to == nil || to.ID != "N1CALL-R" || to.Name != "Club" || to.Number != 1234567 {
		t.Fatalf("target %+v", to)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "N9NONE", Number: 5}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failure", func() bool { return m.State() == mode.StateError })
	if to := m.Status().Target; to != nil && to.Number != 0 {
		t.Fatalf("target %+v", to)
	}
}

func TestLoginRetryAndBadPassword(t *testing.T) {
	g := &loginGate{dir: &fakeDir{}, errs: []error{errors.New("dial tcp: timeout")}}
	m := newMode(t, g, nil)
	_ = m.Start(context.Background())
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	if g.calls != 2 {
		t.Fatalf("login calls %d", g.calls)
	}
	_ = m.Stop()

	g = &loginGate{dir: &fakeDir{}, errs: []error{errors.New("dial tcp: timeout"), el.ErrBadLogon}}
	m = newMode(t, g, nil)
	_ = m.Start(context.Background())
	// The timeout error is transient (it is replaced by the rejection after
	// one Retry), so wait for the final outcome: two logins, then the
	// rejection message, and no further login.
	calls := func() int { g.mu.Lock(); defer g.mu.Unlock(); return g.calls }
	waitFor(t, "rejected", func() bool {
		e := m.Status().Error
		return calls() == 2 && strings.Contains(e, "refused the login for N0CALL-L") && strings.Contains(e, "validated at echolink.org")
	})
	time.Sleep(20 * time.Millisecond) // several Retry periods
	if n := calls(); n != 2 {
		t.Fatalf("login calls %d after a refused logon, want 2", n)
	}
	_ = m.Stop()

	g = &loginGate{dir: &fakeDir{}, errs: []error{el.ErrBadLogon}}
	m = newMode(t, g, nil)
	_ = m.Start(context.Background())
	waitFor(t, "error", func() bool { return m.Status().State == mode.StateError })
	time.Sleep(20 * time.Millisecond)
	if g.calls != 1 {
		t.Fatalf("retried after a refused logon: %d", g.calls)
	}
	if e := m.Status().Error; !strings.Contains(e, "refused the login for N0CALL-L") || !strings.Contains(e, "validated at echolink.org") {
		t.Fatalf("rejection message: %q", e)
	}
	if strings.Contains(m.Status().Error, "pw-secret") {
		t.Fatal("password in status")
	}
	_ = m.Stop()
}

func TestNotFound(t *testing.T) {
	g := &loginGate{dir: &fakeDir{}}
	m := newMode(t, g, nil)
	_ = m.Start(context.Background())
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	_ = m.Connect(context.Background(), mode.Target{ID: "N9NONE"})
	waitFor(t, "error", func() bool { return m.Status().State == mode.StateError })
	if !strings.Contains(m.Status().Error, "not found") {
		t.Fatalf("error %q", m.Status().Error)
	}
	_ = m.Stop()
}

// syncBuf is a goroutine-safe log sink.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.b.Write(p) }
func (b *syncBuf) String() string              { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

// TestReceivedLogAndOverflow: frames the mode's receive queue drops count
// as dropped, in the link counters and in the info line logged at the end
// of each received transmission.
func TestReceivedLogAndOverflow(t *testing.T) {
	var buf syncBuf
	env := mode.Env{Callsign: "n0call", Log: slog.New(slog.NewTextHandler(&buf, nil))}
	g := &loginGate{dir: &fakeDir{}}
	m := newModeEnv(t, g, nil, env)
	if cap(m.Recv()) != recvBuffer {
		t.Fatalf("receive queue %d frames, want %d", cap(m.Recv()), recvBuffer)
	}
	_ = m.Start(context.Background())
	defer m.Stop()
	_ = m.Connect(context.Background(), mode.Target{ID: "*ECHOTEST*"})
	c := g.dir.conn(t, 1)
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	c.events <- el.Event{Kind: el.EventTalkStart, Callsign: "*ECHOTEST*"}
	waitFor(t, "talker", func() bool { return m.Talking() })
	var f el.Frame
	for i := 0; i < recvBuffer+7; i++ { // nobody plays the queue
		c.recv <- f
	}
	waitFor(t, "overflow", func() bool { return m.Overflow() == 7 })
	c.events <- el.Event{Kind: el.EventTalkStop, Packets: 377, Late: 2, Dropped: 1}
	waitFor(t, "log", func() bool {
		return strings.Contains(buf.String(), `msg="echolink: received 377 packets (late 2, dropped 8)" station=*ECHOTEST*`)
	})
	if l := m.Status().Link; l == nil || l.Dropped != 3+7 {
		t.Fatalf("link stats %+v, want dropped %d", l, 3+7)
	}
}

func TestSearchDirectory(t *testing.T) {
	dir := &fakeDir{stations: []el.Station{
		{Callsign: "N0CALL-L", ID: 1997, Location: "Springfield, ST", Status: "ON"},
		{Callsign: "*ECHOTEST*", ID: 9999, Location: "Test server", Status: "ON"},
		{Callsign: "N1CALL-R", ID: 2001, Location: "Shelbyville, XX", Status: "BUSY"},
		{Callsign: "*TEST*", ID: 2002, Location: "Test conference"},
		{Callsign: "N1CALL", ID: 1998, Location: "Metropolis, ST", Status: "ON"},
	}}
	g := &loginGate{dir: dir, open: make(chan struct{})}
	m := newMode(t, g, nil)
	ctx := context.Background()

	// Before the login there is nothing to search.
	r, err := m.SearchDirectory(ctx, "n0", 10)
	if err != nil || r.Loaded || len(r.Results) != 0 || r.Results == nil {
		t.Fatalf("before start: %+v %v", r, err)
	}
	_ = m.Start(ctx)
	r, _ = m.SearchDirectory(ctx, "n0", 10)
	if r.Loaded {
		t.Fatalf("before login: %+v", r)
	}
	close(g.open)
	waitFor(t, "login", func() bool { return m.Status().State == mode.StateReady })
	defer m.Stop()

	r, err = m.SearchDirectory(ctx, "n1call", 10)
	if err != nil || !r.Loaded || len(r.Results) != 2 || r.Results[0].Callsign != "N1CALL" || r.Results[1].Callsign != "N1CALL-R" {
		t.Fatalf("n1call: %+v %v", r, err)
	}
	if e := r.Results[1]; e.Kind != "repeater" || e.Status != "busy" || e.Node != 2001 || e.Location != "Shelbyville, XX" {
		t.Fatalf("entry %+v", e)
	}
	r, _ = m.SearchDirectory(ctx, "199", 10)
	if len(r.Results) != 2 || r.Results[0].Node != 1997 || r.Results[0].Kind != "link" || r.Results[0].Status != "online" {
		t.Fatalf("node prefix: %+v", r.Results)
	}
	r, _ = m.SearchDirectory(ctx, "*test*", 10)
	if len(r.Results) != 2 || r.Results[0].Callsign != "*TEST*" || r.Results[0].Kind != "conference" || r.Results[1].Callsign != "*ECHOTEST*" {
		t.Fatalf("conference: %+v", r.Results)
	}
	r, _ = m.SearchDirectory(ctx, "call", 2)
	if len(r.Results) != 2 {
		t.Fatalf("limit: %+v", r.Results)
	}

	dir.mu.Lock()
	dir.listErr = errors.New("echolink: directory: dial: refused")
	dir.mu.Unlock()
	r, err = m.SearchDirectory(ctx, "n0", 10)
	if err != nil || r.Loaded || r.Error == "" || len(r.Results) != 0 {
		t.Fatalf("download failure: %+v %v", r, err)
	}
}
