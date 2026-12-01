package iax2

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// testServer runs a Server on loopback for node 2000. Caller node 1999 is
// registered at 127.0.0.1 unless mod changes Resolve.
type testServer struct {
	*Server
	calls   chan *Call
	refused chan Refusal
}

func startServer(t *testing.T, mod func(*ServerConfig)) *testServer {
	t.Helper()
	ts := &testServer{calls: make(chan *Call, 4), refused: make(chan Refusal, 16)}
	cfg := ServerConfig{
		LocalNode:  "2000",
		ListenAddr: netip.MustParseAddrPort("127.0.0.1:0"),
		Resolve: func(ctx context.Context, node string) (netip.AddrPort, error) {
			if node == "1999" || node == "2001" {
				return netip.MustParseAddrPort("127.0.0.1:4569"), nil
			}
			return netip.AddrPort{}, ErrNodeNotFound
		},
		OnCall:   func(c *Call) { ts.calls <- c },
		OnRefuse: func(r Refusal) { ts.refused <- r },
		Call:     Config{Callsign: "N1CALL"},
	}
	if mod != nil {
		mod(&cfg)
	}
	s, err := Listen(cfg)
	if err != nil {
		t.Skipf("cannot bind loopback: %v", err)
	}
	ts.Server = s
	t.Cleanup(func() { s.Close() })
	return ts
}

// dialServer places a call from node to the server, as a stock node would.
func dialServer(t *testing.T, s *testServer, node string) (*Call, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitLong)
	defer cancel()
	c, err := Dial(ctx, Config{
		LocalNode: node, RemoteNode: "2000", Addr: s.Addr(), Callsign: "N0CALL",
		DialTimeout: 5 * time.Second,
	})
	if err == nil {
		t.Cleanup(func() { c.Hangup() })
	}
	return c, err
}

func (s *testServer) nextCall(t *testing.T) *Call {
	t.Helper()
	select {
	case c := <-s.calls:
		return c
	case <-time.After(waitLong):
		t.Fatal("no incoming call")
		return nil
	}
}

func (s *testServer) nextRefusal(t *testing.T) Refusal {
	t.Helper()
	select {
	case r := <-s.refused:
		return r
	case <-time.After(waitLong):
		t.Fatal("no refusal reported")
		return Refusal{}
	}
}

func waitEvent(t *testing.T, c *Call, kind EventKind) Event {
	t.Helper()
	deadline := time.After(waitLong)
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatalf("call ended waiting for event %d: %v", kind, c.Err())
			}
			if ev.Kind == kind {
				return ev
			}
		case <-deadline:
			t.Fatalf("no event %d", kind)
		}
	}
}

func waitClosed(t *testing.T, c *Call) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(waitLong):
		t.Fatal("call did not end")
	}
}

func TestServerInboundCall(t *testing.T) {
	s := startServer(t, nil)
	out, err := dialServer(t, s, "1999")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	in := s.nextCall(t)
	if !in.Incoming() || in.RemoteNode() != "1999" || in.RemoteName() != "N0CALL" {
		t.Fatalf("incoming call: incoming=%v node=%q name=%q", in.Incoming(), in.RemoteNode(), in.RemoteName())
	}
	if in.RemoteAddr() != out.LocalAddr() && in.RemoteAddr().Port() != out.LocalAddr().Port() {
		t.Fatalf("remote %v, caller bound %v", in.RemoteAddr(), out.LocalAddr())
	}
	if in.LocalAddr() != s.Addr() {
		t.Fatalf("local %v, server %v", in.LocalAddr(), s.Addr())
	}

	// Keying both ways, and the link list.
	if err := out.Key(true); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, in, EventRxKey); !ev.Keyed {
		t.Fatal("incoming call did not see the caller key up")
	}
	if err := out.Key(false); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, in, EventRxKey); ev.Keyed {
		t.Fatal("incoming call did not see the caller unkey")
	}
	if err := in.Key(true); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, out, EventRxKey); !ev.Keyed {
		t.Fatal("caller did not see us key up")
	}
	if err := in.Key(false); err != nil {
		t.Fatal(err)
	}
	if err := in.SetLinkList([]LinkEntry{{Node: "2002", Mode: 'T'}}); err != nil {
		t.Fatal(err)
	}

	// While the link is up, another caller is busy.
	if _, err := dialServer(t, s, "2001"); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "17") {
		t.Fatalf("second caller: %v, want busy reject", err)
	}
	if r := s.nextRefusal(t); !r.Busy || r.Node != "2001" {
		t.Fatalf("refusal %+v", r)
	}

	// The caller hangs up: the incoming call ends and frees the server.
	if err := out.Hangup(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, in)
	if !errors.Is(in.Err(), ErrHungUp) && !errors.Is(in.Err(), ErrDisconnected) {
		t.Fatalf("incoming call ended with %v", in.Err())
	}
	st := s.Stats()
	if st.Accepted != 1 || st.TokensSent < 2 || st.Busy != 1 {
		t.Fatalf("stats %+v", st)
	}

	// A new call is accepted, and we hang it up from our side.
	out2, err := dialServer(t, s, "1999")
	if err != nil {
		t.Fatalf("redial: %v", err)
	}
	in2 := s.nextCall(t)
	if err := in2.Hangup(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, out2)
}

func TestServerCloseHangsUp(t *testing.T) {
	s := startServer(t, nil)
	out, err := dialServer(t, s, "1999")
	if err != nil {
		t.Fatal(err)
	}
	in := s.nextCall(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, in)
	waitClosed(t, out)
}

func TestServerCallerCheck(t *testing.T) {
	for _, tc := range []struct {
		name, node, want string
		resolve          func(context.Context, string) (netip.AddrPort, error)
	}{
		{name: "ip mismatch", node: "1999", want: "registered at 192.0.2.10",
			resolve: func(_ context.Context, node string) (netip.AddrPort, error) {
				if node == "2000" { // our own node, registered elsewhere
					return netip.MustParseAddrPort("192.0.2.20:4569"), nil
				}
				return netip.MustParseAddrPort("192.0.2.10:4569"), nil
			}},
		{name: "unknown node", node: "1998", want: "not found"},
		{name: "lookup error", node: "1999", want: "lookup failed",
			resolve: func(context.Context, string) (netip.AddrPort, error) {
				return netip.AddrPort{}, errors.New("server failure")
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, func(c *ServerConfig) {
				if tc.resolve != nil {
					c.Resolve = tc.resolve
				}
			})
			_, err := dialServer(t, s, tc.node)
			if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "no cause given") {
				t.Fatalf("dial: %v, want a plain reject", err)
			}
			r := s.nextRefusal(t)
			if r.Busy || r.Node != tc.node || !strings.Contains(r.Reason, tc.want) {
				t.Fatalf("refusal %+v, want reason with %q", r, tc.want)
			}
			if s.Stats().Accepted != 0 {
				t.Fatal("call accepted")
			}
		})
	}
}

func TestServerPolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy Policy
		ok     bool
		rule   string
	}{
		{name: "anyone", policy: Policy{}, ok: true},
		{name: "block list miss", policy: Policy{Mode: PolicyBlockList, Block: []string{"1997"}}, ok: true},
		{name: "block list hit", policy: Policy{Mode: PolicyBlockList, Block: []string{"1997", "1999"}}, rule: "node 1999 is on the block list"},
		{name: "allow list hit", policy: Policy{Mode: PolicyAllowList, Allow: []string{"1999"}}, ok: true},
		{name: "allow list miss", policy: Policy{Mode: PolicyAllowList, Allow: []string{"1997"}}, rule: "node 1999 is not on the allow list"},
		{name: "allow list empty", policy: Policy{Mode: PolicyAllowList}, rule: "node 1999 is not on the allow list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, func(c *ServerConfig) { c.Policy = tc.policy })
			_, err := dialServer(t, s, "1999")
			if tc.ok {
				if err != nil {
					t.Fatalf("dial: %v", err)
				}
				s.nextCall(t)
				return
			}
			if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "no cause given") {
				t.Fatalf("dial: %v, want a plain reject", err)
			}
			if r := s.nextRefusal(t); r.Reason != tc.rule || r.Busy {
				t.Fatalf("refusal %+v, want %q", r, tc.rule)
			}
		})
	}
}

func TestServerAdmitBusy(t *testing.T) {
	var mu sync.Mutex
	busy := true
	s := startServer(t, func(c *ServerConfig) {
		c.Admit = func(Caller) error {
			mu.Lock()
			defer mu.Unlock()
			if busy {
				return ErrBusy
			}
			return nil
		}
	})
	_, err := dialServer(t, s, "1999")
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "Busy (cause code 17)") {
		t.Fatalf("dial: %v, want busy", err)
	}
	if r := s.nextRefusal(t); !r.Busy {
		t.Fatalf("refusal %+v", r)
	}
	mu.Lock()
	busy = false
	mu.Unlock()
	if _, err := dialServer(t, s, "1999"); err != nil {
		t.Fatalf("dial when idle: %v", err)
	}
	s.nextCall(t)
}

// rawCaller sends hand-made frames to the server.
type rawCaller struct {
	t    *testing.T
	conn *net.UDPConn
	to   netip.AddrPort
}

func newRawCaller(t *testing.T, to netip.AddrPort) *rawCaller {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skipf("cannot bind loopback: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return &rawCaller{t: t, conn: c, to: to}
}

func newIEs(node string, token []byte, withToken bool) IEs {
	var ies IEs
	ies.AddU16(IEVersion, ProtocolVersion)
	ies.AddString(IECalledNumber, "2000")
	ies.AddString(IECallingNumber, node)
	ies.AddString(IEUsername, "radio")
	ies.AddU32(IEFormat, FormatULaw)
	ies.AddU32(IECapability, FormatULaw)
	if withToken {
		ies.AddBytes(IECallToken, token)
	}
	return ies
}

func (r *rawCaller) sendNew(src uint16, ies IEs) {
	r.t.Helper()
	data, err := ies.Encode()
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(FullFrame{SrcCall: src, Type: TypeIAX, Subclass: CmdNew, Data: data})
}

func (r *rawCaller) write(f FullFrame) {
	r.t.Helper()
	b, err := f.Append(nil)
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.conn.WriteToUDPAddrPort(b, r.to); err != nil {
		r.t.Fatal(err)
	}
}

// recv returns the next frame, or nil after wait.
func (r *rawCaller) recv(wait time.Duration) *FullFrame {
	r.t.Helper()
	buf := make([]byte, 2048)
	r.conn.SetReadDeadline(time.Now().Add(wait))
	n, err := r.conn.Read(buf)
	if err != nil {
		return nil
	}
	f, _, err := Decode(buf[:n])
	if err != nil || f == nil {
		r.t.Fatalf("server sent an undecodable frame: %v", err)
	}
	return f
}

const quiet = 300 * time.Millisecond

func TestServerCallToken(t *testing.T) {
	s := startServer(t, nil)
	r := newRawCaller(t, s.Addr())

	// A NEW smaller than a challenge would be: no answer.
	var tiny IEs
	tiny.AddBytes(IECallToken, nil)
	r.sendNew(99, tiny)
	if f := r.recv(quiet); f != nil {
		t.Fatalf("answered a tiny NEW: %+v", f)
	}

	// No call token element: no answer at all.
	r.sendNew(100, newIEs("1999", nil, false))
	if f := r.recv(quiet); f != nil {
		t.Fatalf("answered a NEW without a call token element: %+v", f)
	}

	// An empty one gets a challenge from call number 1, no larger than
	// the NEW.
	ies := newIEs("1999", nil, true)
	data, _ := ies.Encode()
	r.sendNew(101, ies)
	ch := r.recv(waitLong)
	if ch == nil || ch.Type != TypeIAX || ch.Subclass != CmdCallToken || ch.SrcCall != 1 || ch.DstCall != 101 {
		t.Fatalf("challenge %+v", ch)
	}
	if len(ch.Data) > len(data) {
		t.Fatalf("challenge (%d bytes) larger than the NEW (%d)", len(ch.Data), len(data))
	}
	cies, err := ParseIEs(ch.Data)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := cies.Get(IECallToken)

	// A forged token, or the real one from another port: no answer.
	r.sendNew(102, newIEs("1999", []byte("1700000000?00ff"), true))
	if f := r.recv(quiet); f != nil {
		t.Fatalf("answered a forged token: %+v", f)
	}
	other := newRawCaller(t, s.Addr())
	other.sendNew(103, newIEs("1999", token, true))
	if f := other.recv(quiet); f != nil {
		t.Fatalf("answered a token from another port: %+v", f)
	}
	if st := s.Stats(); st.BadTokens != 3 || st.Accepted != 0 {
		t.Fatalf("stats %+v", st)
	}

	// The real token: accepted, ACCEPT then ANSWER.
	r.sendNew(104, newIEs("1999", token, true))
	acc := r.recv(waitLong)
	if acc == nil || acc.Subclass != CmdAccept || acc.DstCall != 104 || acc.SrcCall < 2 {
		t.Fatalf("accept %+v", acc)
	}
	ans := r.recv(waitLong)
	if ans == nil || ans.Type != TypeControl || ans.Subclass != CtlAnswer {
		t.Fatalf("answer %+v", ans)
	}
	in := s.nextCall(t)
	in.Hangup()
}

func TestServerExpiredToken(t *testing.T) {
	clk := newFakeClock()
	s := startServer(t, func(c *ServerConfig) { c.Clock = clk })
	r := newRawCaller(t, s.Addr())
	r.sendNew(100, newIEs("1999", nil, true))
	ch := r.recv(waitLong)
	if ch == nil {
		t.Fatal("no challenge")
	}
	cies, _ := ParseIEs(ch.Data)
	token, _ := cies.Get(IECallToken)
	clk.Advance(DefaultTokenTTL + time.Second)
	r.sendNew(101, newIEs("1999", token, true))
	ch2 := r.recv(waitLong)
	if ch2 == nil || ch2.Subclass != CmdCallToken {
		t.Fatalf("expired token got %+v, want a new challenge", ch2)
	}
}

func TestServerRefusesBadNew(t *testing.T) {
	s := startServer(t, func(c *ServerConfig) { c.Limits.PerIPBurst = 100 })
	r := newRawCaller(t, s.Addr())
	token := func() []byte {
		r.sendNew(99, newIEs("1999", nil, true))
		ch := r.recv(waitLong)
		if ch == nil {
			t.Fatal("no challenge")
		}
		ies, _ := ParseIEs(ch.Data)
		tok, _ := ies.Get(IECallToken)
		return tok
	}
	for i, mod := range []func(*IEs){
		func(ies *IEs) { (*ies)[1] = IE{IECalledNumber, []byte("2001")} },
		func(ies *IEs) { (*ies)[3] = IE{IEUsername, []byte("guest")} },
		func(ies *IEs) { (*ies)[2] = IE{IECallingNumber, []byte("12")} },
		func(ies *IEs) {
			(*ies)[4] = IE{IEFormat, []byte{0, 0, 0, 2}}
			(*ies)[5] = IE{IECapability, []byte{0, 0, 0, 2}}
		},
	} {
		ies := newIEs("1999", token(), true)
		mod(&ies)
		r.sendNew(uint16(200+i), ies)
		f := r.recv(waitLong)
		if f == nil || f.Subclass != CmdReject || f.DstCall != uint16(200+i) {
			t.Fatalf("case %d: got %+v, want REJECT", i, f)
		}
		if rj, _ := ParseIEs(f.Data); len(rj) != 0 {
			t.Fatalf("case %d: REJECT carries %v, want no reason", i, rj)
		}
	}
	if s.Stats().Accepted != 0 {
		t.Fatal("accepted a bad NEW")
	}
}

func TestServerIgnoresMalformed(t *testing.T) {
	s := startServer(t, nil)
	r := newRawCaller(t, s.Addr())
	for _, b := range [][]byte{
		{0x80},                         // short
		{0x80, 0x01, 0x00, 0x00, 0x00}, // short full frame
		make([]byte, 1600),             // oversized
		{0x80, 0x05, 0, 0, 0, 0, 0, 0, 0, 0, 6, 1, 0xff}, // NEW with a truncated element
		{0x00, 0x05, 0, 1, 1, 2, 3, 4},                   // mini frame for no call
	} {
		if _, err := r.conn.WriteToUDPAddrPort(b, s.Addr()); err != nil {
			t.Fatal(err)
		}
	}
	if f := r.recv(quiet); f != nil {
		t.Fatalf("answered garbage: %+v", f)
	}
	st := s.Stats()
	if st.Malformed < 3 || st.Unknown < 1 {
		t.Fatalf("stats %+v", st)
	}
}

func TestServerRateLimit(t *testing.T) {
	t.Run("per ip", func(t *testing.T) {
		s := startServer(t, func(c *ServerConfig) {
			c.Limits = Limits{PerIPBurst: 3, PerIPEvery: time.Hour}
		})
		a := newRawCaller(t, s.Addr())
		for i := range 6 {
			a.sendNew(uint16(100+i), newIEs("1999", nil, true))
		}
		got := 0
		for a.recv(quiet) != nil {
			got++
		}
		if got != 3 {
			t.Fatalf("%d challenges, want 3", got)
		}
		// Another IP is not affected; on loopback a second socket shares
		// the IP, so this checks the counter instead.
		if st := s.Stats(); st.RateLimited != 3 || st.TokensSent != 3 {
			t.Fatalf("stats %+v", st)
		}
	})
	t.Run("global", func(t *testing.T) {
		s := startServer(t, func(c *ServerConfig) {
			c.Limits = Limits{PerIPBurst: 100, GlobalBurst: 2, GlobalEvery: time.Hour}
		})
		a := newRawCaller(t, s.Addr())
		for i := range 5 {
			a.sendNew(uint16(100+i), newIEs("1999", nil, true))
		}
		got := 0
		for a.recv(quiet) != nil {
			got++
		}
		if got != 2 {
			t.Fatalf("%d challenges, want 2", got)
		}
	})
	t.Run("per ip table", func(t *testing.T) {
		clk := newFakeClock()
		s := newServer(ServerConfig{LocalNode: "2000", Clock: clk,
			Limits: Limits{PerIPBurst: 1, PerIPEvery: time.Second, GlobalBurst: 1 << 30}}, discard{})
		now := clk.Now()
		for i := range maxBuckets + 10 {
			ip := netip.AddrFrom4([4]byte{198, 51, byte(i >> 8), byte(i)})
			s.allow(ip, now)
		}
		if len(s.buckets) > maxBuckets {
			t.Fatalf("%d buckets", len(s.buckets))
		}
		// Old entries are evicted once their bucket is full again.
		s.allow(netip.MustParseAddr("203.0.113.1"), now.Add(time.Minute))
		if len(s.buckets) > 2 {
			t.Fatalf("%d buckets after expiry", len(s.buckets))
		}
	})
}

func TestPolicyCheck(t *testing.T) {
	p := Policy{Mode: PolicyBlockList, Block: []string{"1998"}}
	if ok, _ := p.Check(Caller{Node: "1999"}); !ok {
		t.Fatal("block list refused an unlisted node")
	}
	if ok, rule := p.Check(Caller{Node: "1998"}); ok || rule == "" {
		t.Fatal("block list let a listed node in")
	}
}

func TestCleanName(t *testing.T) {
	if got := cleanName(" N0CALL\x00\x1b[31m" + strings.Repeat("x", 60)); got != "N0CALL[31m"+strings.Repeat("x", 21) {
		t.Fatalf("cleanName = %q", got)
	}
}

type discard struct{}

func (discard) WriteToUDPAddrPort(b []byte, _ netip.AddrPort) (int, error) { return len(b), nil }

// TestServerSameNetwork covers the NAT-loopback exception: the call arrives
// from loopback (a private source), so it passes only when the caller's node
// and ours are registered at the same address.
func TestServerSameNetwork(t *testing.T) {
	regs := func(caller, local string) func(context.Context, string) (netip.AddrPort, error) {
		return func(_ context.Context, node string) (netip.AddrPort, error) {
			switch node {
			case "1999":
				return netip.MustParseAddrPort(caller + ":4569"), nil
			case "2000":
				if local == "" {
					return netip.AddrPort{}, ErrNodeNotFound
				}
				return netip.MustParseAddrPort(local + ":4569"), nil
			}
			return netip.AddrPort{}, ErrNodeNotFound
		}
	}
	t.Run("same public ip accepted", func(t *testing.T) {
		s := startServer(t, func(c *ServerConfig) { c.Resolve = regs("203.0.113.5", "203.0.113.5") })
		if _, err := dialServer(t, s, "1999"); err != nil {
			t.Fatalf("dial: %v", err)
		}
		s.nextCall(t)
	})
	for _, tc := range []struct{ name, local, want string }{
		{"different ip refused", "203.0.113.9", "call from private address 127.0.0.1, but node 1999 is registered at 203.0.113.5 and this node at 203.0.113.9"},
		{"our node not found refused", "", "this node was not found in DNS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, func(c *ServerConfig) { c.Resolve = regs("203.0.113.5", tc.local) })
			if _, err := dialServer(t, s, "1999"); !errors.Is(err, ErrRejected) {
				t.Fatalf("dial: %v, want reject", err)
			}
			if r := s.nextRefusal(t); !strings.Contains(r.Reason, tc.want) {
				t.Fatalf("reason %q, want %q", r.Reason, tc.want)
			}
		})
	}
}

// TestCheckCallerPublicSource: a public source is compared as before and
// never triggers a lookup of our own node.
func TestCheckCallerPublicSource(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	s := startServer(t, func(c *ServerConfig) {
		c.Resolve = func(_ context.Context, node string) (netip.AddrPort, error) {
			mu.Lock()
			asked = append(asked, node)
			mu.Unlock()
			return netip.MustParseAddrPort("203.0.113.5:4569"), nil
		}
	})
	for _, tc := range []struct {
		src, want string
	}{
		{"203.0.113.5:4569", ""},
		{"192.0.2.7:4569", "node 1999 is registered at 203.0.113.5, not 192.0.2.7"},
		{"[2001:db8::1]:4569", "not 2001:db8::1"},
	} {
		mu.Lock()
		asked = nil
		mu.Unlock()
		reason, sameNet, _ := s.checkCaller(context.Background(), Caller{Node: "1999", Addr: netip.MustParseAddrPort(tc.src)})
		if sameNet || (tc.want == "") != (reason == "") || !strings.Contains(reason, tc.want) {
			t.Fatalf("%s: reason %q sameNet %v, want %q", tc.src, reason, sameNet, tc.want)
		}
		if len(asked) != 1 || asked[0] != "1999" {
			t.Fatalf("%s: resolver asked %v, want only the caller", tc.src, asked)
		}
	}
	// Private sources of every kind use the exception.
	for _, src := range []string{"10.0.0.7:4569", "192.168.0.7:4569", "[fd00::7]:4569", "[fe80::7]:4569", "127.0.0.1:4569"} {
		reason, sameNet, _ := s.checkCaller(context.Background(), Caller{Node: "1999", Addr: netip.MustParseAddrPort(src)})
		if reason != "" || !sameNet {
			t.Fatalf("%s: reason %q sameNet %v, want accepted as same network", src, reason, sameNet)
		}
	}
}
