package allstar

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// newInbound builds a harness with incoming links on, listening on
// loopback. Caller node 2000 is registered at 127.0.0.1, node 2001 at
// another address. Our own node 1999 is registered at a third address, so a
// private source (loopback) from node 2001 is not the same network.
func newInbound(t *testing.T, vals map[string]string) *harness {
	t.Helper()
	v := map[string]string{KeyInbound: "true"}
	for k, x := range vals {
		v[k] = x
	}
	return newHarnessWith(t, v, func(o *Options) {
		o.ListenAddr = netip.MustParseAddrPort("127.0.0.1:0")
		outbound := o.Resolve
		o.Resolve = func(ctx context.Context, node string) (netip.AddrPort, error) {
			if node == "2000" {
				return netip.MustParseAddrPort("127.0.0.1:4569"), nil
			}
			if node == "1999" {
				return netip.MustParseAddrPort("203.0.113.9:4569"), nil
			}
			return outbound(ctx, node)
		}
	})
}

// listenAddr returns the listener's address once it is up.
func (h *harness) listenAddr(t *testing.T) netip.AddrPort {
	t.Helper()
	var a netip.AddrPort
	waitFor(t, "listener", func() bool {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		if h.m.srv != nil {
			a = h.m.srv.Addr()
		}
		return a.IsValid()
	})
	return a
}

// callIn places a real IAX2 call from node to the mode's node 1999.
func callIn(t *testing.T, to netip.AddrPort, node string) (*iax2.Call, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := iax2.Dial(ctx, iax2.Config{LocalNode: node, RemoteNode: "1999", Addr: to,
		Callsign: "N1CALL", DialTimeout: 5 * time.Second})
	if err == nil {
		t.Cleanup(func() { c.Hangup() })
	}
	return c, err
}

func waitCallEnd(t *testing.T, c *iax2.Call) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("call did not end")
	}
}

func TestInboundGating(t *testing.T) {
	// Off (the default): no listener and no status line.
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	if h.m.srv != nil || h.m.Status().Inbound != nil {
		t.Fatalf("listening with incoming links off: %+v", h.m.Status().Inbound)
	}
	_ = h.m.Stop()

	// On: not listening until the mode is started, and not after Stop.
	h = newInbound(t, nil)
	in := h.m.Status().Inbound
	if in == nil || in.Listening || in.Port != 4569 || in.Reason != reasonInactive {
		t.Fatalf("inactive: %+v", in)
	}
	if err := h.m.admit(iax2.Caller{Node: "2000"}); !errors.Is(err, iax2.ErrBusy) {
		t.Fatalf("admit while inactive: %v", err)
	}
	_ = h.m.Start(context.Background())
	addr := h.listenAddr(t)
	if in := h.m.Status().Inbound; !in.Listening || in.Port != int(addr.Port()) || in.Reason != "" {
		t.Fatalf("active: %+v", in)
	}
	if err := h.m.admit(iax2.Caller{Node: "2000"}); err != nil {
		t.Fatalf("admit while idle: %v", err)
	}
	_ = h.m.Stop()
	if in := h.m.Status().Inbound; in.Listening || in.Reason != reasonInactive || h.m.srv != nil {
		t.Fatalf("stopped: %+v", in)
	}
}

func TestInboundListenFailure(t *testing.T) {
	busy, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer busy.Close()
	h := newHarnessWith(t, map[string]string{KeyInbound: "true"}, func(o *Options) {
		o.ListenAddr = busy.LocalAddr().(*net.UDPAddr).AddrPort()
	})
	if err := h.m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	in := h.m.Status().Inbound
	if in == nil || in.Listening || !strings.Contains(in.Reason, "in use") {
		t.Fatalf("status %+v", in)
	}
	if h.m.State() != mode.StateReady {
		t.Fatalf("state %v, want ready for outgoing links", h.m.State())
	}
	_ = h.m.Stop()
}

func TestInboundRegistrationPort(t *testing.T) {
	for _, tc := range []struct {
		vals map[string]string
		want int
	}{
		{map[string]string{}, 0},
		{map[string]string{KeyIAXPort: "4570"}, 4570},
		{map[string]string{KeyInbound: "true"}, 4569},
		{map[string]string{KeyInbound: "true", KeyIAXPort: "4570"}, 4570},
	} {
		h := newHarness(t, tc.vals)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { h.m.RunBackground(ctx); close(done) }()
		_ = h.m.Start(context.Background())
		waitFor(t, "registrar", func() bool { return h.m.Status().Registration != nil })
		_ = h.m.Stop()
		cancel()
		<-done
		if h.reg.cfg.Port != tc.want {
			t.Errorf("%v: registration port %d, want %d", tc.vals, h.reg.cfg.Port, tc.want)
		}
	}
}

func TestInboundLink(t *testing.T) {
	h := newInbound(t, map[string]string{KeyIAXPort: "4570"})
	m := h.m
	_ = m.Start(context.Background())
	addr := h.listenAddr(t)

	c, err := callIn(t, addr, "2000")
	if err != nil {
		t.Fatalf("call in: %v", err)
	}
	waitFor(t, "incoming link", func() bool { return m.State() == mode.StateConnected })
	st := m.Status()
	if st.Target == nil || !st.Target.Incoming || st.Target.ID != "2000" || st.Target.Name != "N1CALL" {
		t.Fatalf("target %+v", st.Target)
	}
	if st.Detail != "incoming link from 2000" {
		t.Fatalf("detail %q", st.Detail)
	}

	// The caller keys up: a talker, as on an outgoing link.
	if err := c.Key(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "talker", func() bool { t := m.Status().Talker; return t != nil && t.Callsign == "2000" })
	_ = c.Key(false)
	waitFor(t, "talker end", func() bool { return m.Status().Talker == nil })

	// We key up: the caller hears us.
	var f iax2.Frame
	m.Send(f)
	waitFor(t, "caller rx key", c.RxKeyed)
	m.EndTx()

	// A second caller is busy while the link is up.
	if _, err := callIn(t, addr, "2000"); !errors.Is(err, iax2.ErrRejected) || !strings.Contains(err.Error(), "17") {
		t.Fatalf("second call: %v, want busy", err)
	}
	waitFor(t, "busy recorded", func() bool {
		r := m.Status().Inbound.LastRefused
		return r != nil && r.Busy && r.Node == "2000"
	})

	// The caller hangs up: ready again, no redial, no target.
	_ = c.Hangup()
	waitFor(t, "ready", func() bool { return m.State() == mode.StateReady && m.Status().Target == nil })
	h.mu.Lock()
	n := len(h.dials)
	h.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d outgoing dials after an incoming link", n)
	}

	// A UI connect replaces an incoming link; the outgoing call leaves
	// from a free port, since the listener holds 4570.
	c2, err := callIn(t, addr, "2000")
	if err != nil {
		t.Fatalf("call in again: %v", err)
	}
	waitFor(t, "incoming link", func() bool { return m.State() == mode.StateConnected })
	if err := m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
		t.Fatal(err)
	}
	waitCallEnd(t, c2)
	h.link(t, 1)
	h.mu.Lock()
	cfg := h.dials[0]
	h.mu.Unlock()
	if cfg.ListenAddr.IsValid() {
		t.Fatalf("outgoing call bound %v while listening", cfg.ListenAddr)
	}
	waitFor(t, "outgoing link", func() bool {
		st := m.Status()
		return st.State == mode.StateConnected && st.Target != nil && st.Target.ID == "2001" && !st.Target.Incoming
	})

	// Linked out: incoming callers are busy.
	if _, err := callIn(t, addr, "2000"); !errors.Is(err, iax2.ErrRejected) {
		t.Fatalf("call while linked out: %v, want busy", err)
	}
	_ = m.Stop()
}

func TestInboundDisconnect(t *testing.T) {
	h := newInbound(t, nil)
	m := h.m
	_ = m.Start(context.Background())
	c, err := callIn(t, h.listenAddr(t), "2000")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "incoming link", func() bool { return m.State() == mode.StateConnected })
	if err := m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitCallEnd(t, c)
	if st := m.Status(); st.State != mode.StateReady || st.Target != nil {
		t.Fatalf("after disconnect: %v %+v", st.State, st.Target)
	}
	_ = m.Stop()
}

func TestInboundRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		vals map[string]string
		node string
		want string
	}{
		{"block list", map[string]string{KeyInboundWho: WhoBlock, KeyInboundBlock: "1997, 2000"}, "2000", "node 2000 is on the block list"},
		{"allow list", map[string]string{KeyInboundWho: WhoAllow, KeyInboundAllow: "1997\n1998"}, "2000", "node 2000 is not on the allow list"},
		{"wrong address", nil, "2001", "registered at 192.0.2.10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newInbound(t, tc.vals)
			_ = h.m.Start(context.Background())
			_, err := callIn(t, h.listenAddr(t), tc.node)
			if !errors.Is(err, iax2.ErrRejected) || !strings.Contains(err.Error(), "no cause given") {
				t.Fatalf("call: %v, want a plain reject", err)
			}
			waitFor(t, "refusal", func() bool { return h.m.Status().Inbound.LastRefused != nil })
			r := h.m.Status().Inbound.LastRefused
			if r.Node != tc.node || r.Busy || !strings.Contains(r.Reason, tc.want) || r.At.IsZero() || r.Addr != "127.0.0.1" {
				t.Fatalf("refusal %+v, want %q", r, tc.want)
			}
			if h.m.State() != mode.StateReady {
				t.Fatalf("state %v", h.m.State())
			}
			_ = h.m.Stop()
		})
	}
	t.Run("allow list hit", func(t *testing.T) {
		h := newInbound(t, map[string]string{KeyInboundWho: WhoAllow, KeyInboundAllow: "2000"})
		_ = h.m.Start(context.Background())
		if _, err := callIn(t, h.listenAddr(t), "2000"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "incoming link", func() bool { return h.m.State() == mode.StateConnected })
		_ = h.m.Stop()
	})
}

func TestInboundValidate(t *testing.T) {
	for _, tc := range []struct {
		vals map[string]string
		want string
	}{
		{map[string]string{KeyInbound: "true"}, ""},
		{map[string]string{KeyInbound: "true", KeyInboundWho: WhoAllow, KeyInboundAllow: "2000,2001\n2002"}, ""},
		{map[string]string{KeyInbound: "true", KeyInboundWho: WhoAllow}, "allow list is empty"},
		{map[string]string{KeyInbound: "false", KeyInboundWho: WhoAllow}, ""},
		{map[string]string{KeyInboundAllow: "2000, ab"}, `allow list: "AB" is not a node number (4 to 7 digits) or a callsign`},
		{map[string]string{KeyInboundBlock: "12"}, `block list: "12" is not a node number`},
		{map[string]string{KeyInboundBlock: "n0call-1"}, `block list: "N0CALL-1" is not a node number`},
		{map[string]string{KeyInbound: "true", KeyInboundWho: WhoAllow, KeyInboundAllow: "n0call, N1CALL/P"}, ""},
		{map[string]string{KeyInbound: "true", KeyInboundApps: "true"}, ""},
		{map[string]string{KeyInboundApps: "maybe"}, "must be true or false"},
		{map[string]string{KeyInboundWho: "Everyone"}, "must be one of"},
		{map[string]string{KeyInboundWho: "only the allow list", KeyInboundAllow: "2000"}, ""},
	} {
		vals := map[string]string{KeyNode: "1999"}
		for k, v := range tc.vals {
			vals[k] = v
		}
		err := Spec().Check(mode.Settings{Values: vals})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%v: %v, want %q", tc.vals, err, tc.want)
		}
	}
}

func TestParseList(t *testing.T) {
	got, err := ParseList(" 2000,2001;\r\n2000\tn0call 1997 N0CALL n1call/p ")
	if err != nil || strings.Join(got, " ") != "2000 2001 N0CALL 1997 N1CALL/P" {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"12", "12345678", "ab", "N0CALL-1", "1234/5", "N0CALLN0CALLX", "N0 CALL\x00"} {
		if _, err := ParseList(bad); err == nil {
			t.Errorf("ParseList(%q) accepted", bad)
		}
	}
	if got, err := ParseList(""); err != nil || got != nil {
		t.Fatalf("empty: %v %v", got, err)
	}
	p := policy(mode.Settings{Values: map[string]string{KeyInboundWho: WhoBlock, KeyInboundBlock: "1998"}})
	if p.Mode != iax2.PolicyBlockList || len(p.Block) != 1 {
		t.Fatalf("policy %+v", p)
	}
}

// newAppInbound builds a harness that accepts apps, confirmed by a fake
// AllStarLink server answering answer.
func newAppInbound(t *testing.T, vals map[string]string, answer string) *harness {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(ts.Close)
	v := map[string]string{KeyInbound: "true", KeyInboundApps: "true"}
	for k, x := range vals {
		v[k] = x
	}
	h := newInbound(t, v)
	h.m.opt.Server.AppCheckURL = ts.URL
	h.m.opt.Server.HTTPClient = ts.Client()
	return h
}

// appCallIn calls the mode's node 1999 as a phone app does.
func appCallIn(t *testing.T, to netip.AddrPort) (*iax2.Call, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := iax2.Dial(ctx, iax2.Config{LocalNode: "1999", RemoteNode: "1999", Addr: to,
		Username: iax2.AppUsername, Secret: iax2.AppSecret, Callsign: "tok3n", DialTimeout: 5 * time.Second})
	if err == nil {
		t.Cleanup(func() { c.Hangup() })
	}
	return c, err
}

func TestInboundApp(t *testing.T) {
	h := newAppInbound(t, nil, "OHYES N0CALL")
	m := h.m
	_ = m.Start(context.Background())
	c, err := appCallIn(t, h.listenAddr(t))
	if err != nil {
		t.Fatalf("app call: %v", err)
	}
	waitFor(t, "app link", func() bool { return m.State() == mode.StateConnected })
	st := m.Status()
	if st.Target == nil || !st.Target.Incoming || !st.Target.App || st.Target.ID != "N0CALL" || st.Target.Name != "N0CALL" {
		t.Fatalf("target %+v", st.Target)
	}
	if st.Detail != "incoming from app N0CALL" {
		t.Fatalf("detail %q", st.Detail)
	}
	if err := c.Key(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "talker", func() bool { t := m.Status().Talker; return t != nil && t.Callsign == "N0CALL" })
	_ = c.Key(false)
	_ = c.Hangup()
	waitFor(t, "ready", func() bool { return m.State() == mode.StateReady && m.Status().Target == nil })
	_ = m.Stop()
}

func TestInboundAppRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		vals     map[string]string
		answer   string
		want     string
		callsign string
	}{
		{"apps off", map[string]string{KeyInboundApps: "false"}, "OHYES N0CALL", "phone apps are not allowed", ""},
		{"not confirmed", nil, "?", "AllStarLink did not confirm the app caller", ""},
		{"block list", map[string]string{KeyInboundWho: WhoBlock, KeyInboundBlock: "n0call"}, "OHYES N0CALL", "callsign N0CALL is on the block list", "N0CALL"},
		{"allow list", map[string]string{KeyInboundWho: WhoAllow, KeyInboundAllow: "N1CALL, 2000"}, "OHYES N0CALL", "callsign N0CALL is not on the allow list", "N0CALL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAppInbound(t, tc.vals, tc.answer)
			_ = h.m.Start(context.Background())
			if _, err := appCallIn(t, h.listenAddr(t)); !errors.Is(err, iax2.ErrRejected) {
				t.Fatalf("app call: %v, want reject", err)
			}
			waitFor(t, "refusal", func() bool { return h.m.Status().Inbound.LastRefused != nil })
			r := h.m.Status().Inbound.LastRefused
			if !r.App || r.Callsign != tc.callsign || r.Node != "" || r.Reason != tc.want || r.Busy {
				t.Fatalf("refusal %+v, want %q", r, tc.want)
			}
			_ = h.m.Stop()
		})
	}
	t.Run("allow list hit", func(t *testing.T) {
		h := newAppInbound(t, map[string]string{KeyInboundWho: WhoAllow, KeyInboundAllow: "n0call"}, "OHYES N0CALL")
		_ = h.m.Start(context.Background())
		if _, err := appCallIn(t, h.listenAddr(t)); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "app link", func() bool { return h.m.State() == mode.StateConnected })
		_ = h.m.Stop()
	})
}

func TestInboundAppsField(t *testing.T) {
	f, ok := Spec().Field(KeyInboundApps)
	if !ok || f.Kind != mode.FieldBool || f.Default != "false" || f.ShowIf != KeyInbound || !strings.Contains(f.Help, "AllStarLink's server") {
		t.Fatalf("field %+v", f)
	}
	if on, _ := Spec().Field(f.ShowIf); on.Kind != mode.FieldBool {
		t.Fatalf("ShowIf names %+v, not a bool field", on)
	}
}

// linkOut links the mode out to node and waits until the link is up.
func (h *harness) linkOut(t *testing.T, node string) *fakeLink {
	t.Helper()
	if err := h.m.Connect(context.Background(), mode.Target{ID: node}); err != nil {
		t.Fatal(err)
	}
	l := h.link(t, 1)
	waitFor(t, "outgoing link", func() bool { return h.m.State() == mode.StateConnected })
	return l
}

// testCallIn calls in from node 2000, again while the call before it is
// still being cleared (busy).
func testCallIn(t *testing.T, addr netip.AddrPort) *iax2.Call {
	t.Helper()
	var c *iax2.Call
	waitFor(t, "test call", func() bool {
		var err error
		if c, err = callIn(t, addr, "2000"); err != nil {
			time.Sleep(200 * time.Millisecond)
		}
		return err == nil
	})
	return c
}

// A parrot (55553) calls back while we are linked to it. The call is
// answered, also with an allow list without it, and the link stays.
func TestInboundTestCall(t *testing.T) {
	h := newInbound(t, map[string]string{KeyInboundWho: WhoAllow, KeyInboundAllow: "1997"})
	m := h.m
	_ = m.Start(context.Background())
	defer func() { _ = m.Stop() }()
	addr := h.listenAddr(t)
	l := h.linkOut(t, "2000")

	// Twice: the first test call leaves nothing behind.
	for i := range 2 {
		c := testCallIn(t, addr)
		if err := c.Key(true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		st := m.Status()
		if st.State != mode.StateConnected || st.Target == nil || st.Target.ID != "2000" || st.Target.Incoming ||
			st.Talker != nil || i == 0 && st.Inbound.LastRefused != nil {
			t.Fatalf("status during the test call: %+v", st)
		}
		_ = c.Hangup()
	}
	select {
	case <-l.Done():
		t.Fatal("the test call ended the link")
	default:
	}

	// The link ends: so does a test call, and then the allow list holds.
	c := testCallIn(t, addr)
	if err := m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitCallEnd(t, c)
	if _, err := callIn(t, addr, "2000"); !errors.Is(err, iax2.ErrRejected) {
		t.Fatalf("call after the link: %v, want refused", err)
	}
	if st := m.Status(); st.State != mode.StateReady || st.Target != nil {
		t.Fatalf("after the link: %+v", st)
	}
}

func TestInboundTestCallLimit(t *testing.T) {
	h := newInbound(t, nil)
	h.m.opt.TestCallMax = 50 * time.Millisecond
	_ = h.m.Start(context.Background())
	defer func() { _ = h.m.Stop() }()
	h.linkOut(t, "2000")
	c, err := callIn(t, h.listenAddr(t), "2000")
	if err != nil {
		t.Fatal(err)
	}
	waitCallEnd(t, c)
	if h.m.State() != mode.StateConnected {
		t.Fatalf("state %v after the test call", h.m.State())
	}
}

// Linked to another node, or to one on the block list: no test call.
func TestInboundTestCallRefused(t *testing.T) {
	for _, tc := range []struct {
		name, linked, want string
		vals               map[string]string
	}{
		{"another node", "2001", "already linked", nil},
		{"block list", "2000", "node 2000 is on the block list", map[string]string{KeyInboundWho: WhoBlock, KeyInboundBlock: "2000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newInbound(t, tc.vals)
			_ = h.m.Start(context.Background())
			defer func() { _ = h.m.Stop() }()
			h.linkOut(t, tc.linked)
			if _, err := callIn(t, h.listenAddr(t), "2000"); !errors.Is(err, iax2.ErrRejected) {
				t.Fatalf("call: %v, want refused", err)
			}
			waitFor(t, "refusal", func() bool {
				r := h.m.Status().Inbound.LastRefused
				return r != nil && strings.Contains(r.Reason, tc.want)
			})
		})
	}
}

// A test call whose link ended while it was checked never becomes a link.
func TestInboundTestCallLinkGone(t *testing.T) {
	h := newInbound(t, nil)
	_ = h.m.Start(context.Background())
	defer func() { _ = h.m.Stop() }()
	if err := h.m.admit(iax2.Caller{Node: "2000", Linked: true}); !errors.Is(err, iax2.ErrBusy) {
		t.Fatalf("admit without the link: %v, want busy", err)
	}
}
