package iax2

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testToken stands for the token an app sends as its calling name.
const testToken = "tok3n-1997.N0CALL"

// appCheck is a fake AllStarLink app check server.
type appCheck struct {
	*httptest.Server
	mu      sync.Mutex
	answer  string
	status  int
	delay   time.Duration
	queries []string
}

func newAppCheck(t *testing.T, answer string) *appCheck {
	t.Helper()
	a := &appCheck{answer: answer, status: http.StatusOK}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.queries = append(a.queries, r.URL.RawQuery)
		answer, status, delay := a.answer, a.status, a.delay
		a.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *appCheck) asked() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.queries...)
}

// startAppServer runs a test server that accepts apps, checked by a.
func startAppServer(t *testing.T, a *appCheck, mod func(*ServerConfig)) *testServer {
	t.Helper()
	return startServer(t, func(c *ServerConfig) {
		c.Apps = true
		c.AppCheckURL = a.URL + "/v1/appauth/validate"
		c.HTTPClient = a.Client()
		if mod != nil {
			mod(c)
		}
	})
}

// dialApp calls the server as a phone app does: user allstar-public, the
// joined node as the calling number and the token as the calling name.
func dialApp(t *testing.T, s *testServer, node, token, secret string) (*Call, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitLong)
	defer cancel()
	c, err := Dial(ctx, Config{
		LocalNode: node, RemoteNode: "2000", Addr: s.Addr(), Callsign: token,
		Username: AppUsername, Secret: secret, DialTimeout: 5 * time.Second,
	})
	if err == nil {
		t.Cleanup(func() { c.Hangup() })
	}
	return c, err
}

func TestServerAppAccepted(t *testing.T) {
	for _, answer := range []string{"OHYES N0CALL", "OHYESN0CALL", " OHYES n0call\r\n"} {
		t.Run(answer, func(t *testing.T) {
			a := newAppCheck(t, answer)
			s := startAppServer(t, a, nil)
			out, err := dialApp(t, s, "2000", testToken, AppSecret)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			in := s.nextCall(t)
			c := in.Caller()
			if !c.App || c.Callsign != "N0CALL" || c.Node != "" || in.RemoteNode() != "N0CALL" || in.RemoteName() != "N0CALL" {
				t.Fatalf("caller %+v node %q name %q", c, in.RemoteNode(), in.RemoteName())
			}
			if q := a.asked(); len(q) != 1 || q[0] != "t="+testToken+"&u=" {
				t.Fatalf("app check queries %q", q)
			}
			// The call works like a node link.
			if err := out.Key(true); err != nil {
				t.Fatal(err)
			}
			if ev := waitEvent(t, in, EventRxKey); !ev.Keyed {
				t.Fatal("no keyup")
			}
			if st := s.Stats(); st.AuthReqs != 1 || st.Accepted != 1 {
				t.Fatalf("stats %+v", st)
			}
			_ = out.Hangup()
			waitClosed(t, in)
		})
	}
}

// refusedApp dials as an app and expects a plain REJECT whose reported
// reason contains want.
func refusedApp(t *testing.T, s *testServer, node, token, secret, want string) Refusal {
	t.Helper()
	_, err := dialApp(t, s, node, token, secret)
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "no cause given") {
		t.Fatalf("dial: %v, want a plain reject", err)
	}
	r := s.nextRefusal(t)
	if r.Busy || !r.App || !strings.Contains(r.Reason, want) {
		t.Fatalf("refusal %+v, want reason with %q", r, want)
	}
	if token != "" && strings.Contains(r.Reason, token) || r.Name != "" {
		t.Fatalf("refusal %+v carries the token", r)
	}
	if s.Stats().Accepted != 0 {
		t.Fatal("call accepted")
	}
	return r
}

func TestServerAppNotConfirmed(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		status       int
		delay        time.Duration
		want         string
	}{
		{name: "question mark", answer: "?", want: "AllStarLink did not confirm the app caller"},
		{name: "empty", answer: "", want: "AllStarLink did not confirm the app caller"},
		{name: "garbage", answer: "<html>no</html>", want: "AllStarLink did not confirm the app caller"},
		{name: "no callsign", answer: "OHYES", want: "AllStarLink did not confirm the app caller"},
		{name: "bad callsign", answer: "OHYES N0 CALL<script>", want: "AllStarLink did not confirm the app caller"},
		{name: "server error", answer: "OHYES N0CALL", status: 500, want: "app check failed: HTTP status 500"},
		{name: "timeout", answer: "OHYES N0CALL", delay: 5 * time.Second, want: "app check failed: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAppCheck(t, tc.answer)
			if tc.status != 0 {
				a.status = tc.status
			}
			a.delay = tc.delay
			s := startAppServer(t, a, func(c *ServerConfig) { c.VerifyTimeout = 300 * time.Millisecond })
			r := refusedApp(t, s, "2000", testToken, AppSecret, tc.want)
			if strings.Contains(r.Reason, a.URL) {
				t.Fatalf("reason %q carries the URL", r.Reason)
			}
		})
	}
	t.Run("network error", func(t *testing.T) {
		a := newAppCheck(t, "OHYES N0CALL")
		s := startAppServer(t, a, nil)
		a.Close()
		refusedApp(t, s, "2000", testToken, AppSecret, "app check failed: ")
	})
}

func TestServerAppRefusedBeforeCheck(t *testing.T) {
	a := newAppCheck(t, "OHYES N0CALL")
	t.Run("bad password", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		refusedApp(t, s, "2000", testToken, "guess", "bad app password")
	})
	t.Run("another node", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		refusedApp(t, s, "2001", testToken, AppSecret, `app call for node "2001", not this node`)
	})
	t.Run("apps not allowed", func(t *testing.T) {
		s := startServer(t, nil)
		r := refusedApp(t, s, "2000", testToken, AppSecret, "phone apps are not allowed")
		if s.Stats().AuthReqs != 0 {
			t.Fatalf("challenged with apps off: %+v", r)
		}
	})
	t.Run("token with a space", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		refusedApp(t, s, "2000", "tok en", AppSecret, "app token has characters that are not allowed")
	})
	t.Run("token too long", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		refusedApp(t, s, "2000", strings.Repeat("t", maxAppToken+1), AppSecret, "app token too long")
	})
	t.Run("no token", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		refusedApp(t, s, "2000", "", AppSecret, "app sent no token")
	})
	if n := len(a.asked()); n != 0 {
		t.Fatalf("%d app checks for refused callers", n)
	}
}

func TestServerAppPolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy Policy
		rule   string
	}{
		{name: "anyone", policy: Policy{}},
		{name: "block list miss", policy: Policy{Mode: PolicyBlockList, Block: []string{"N1CALL", "2000"}}},
		{name: "block list hit", policy: Policy{Mode: PolicyBlockList, Block: []string{"n0call"}}, rule: "callsign N0CALL is on the block list"},
		{name: "allow list hit", policy: Policy{Mode: PolicyAllowList, Allow: []string{"1999", "N0call"}}},
		{name: "allow list of nodes only", policy: Policy{Mode: PolicyAllowList, Allow: []string{"1999", "2000"}}, rule: "callsign N0CALL is not on the allow list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAppCheck(t, "OHYES N0CALL")
			s := startAppServer(t, a, func(c *ServerConfig) { c.Policy = tc.policy })
			if tc.rule == "" {
				if _, err := dialApp(t, s, "2000", testToken, AppSecret); err != nil {
					t.Fatalf("dial: %v", err)
				}
				s.nextCall(t)
				return
			}
			r := refusedApp(t, s, "2000", testToken, AppSecret, tc.rule)
			if r.Callsign != "N0CALL" || r.Reason != tc.rule {
				t.Fatalf("refusal %+v", r)
			}
		})
	}
}

func TestServerAppBusy(t *testing.T) {
	t.Run("before the challenge", func(t *testing.T) {
		a := newAppCheck(t, "OHYES N0CALL")
		s := startAppServer(t, a, func(c *ServerConfig) {
			c.Admit = func(Caller) error { return ErrBusy }
		})
		if _, err := dialApp(t, s, "2000", testToken, AppSecret); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "17") {
			t.Fatalf("dial: %v, want busy", err)
		}
		if r := s.nextRefusal(t); !r.Busy || !r.App {
			t.Fatalf("refusal %+v", r)
		}
		if s.Stats().AuthReqs != 0 || len(a.asked()) != 0 {
			t.Fatal("a busy caller was challenged or checked")
		}
	})
	t.Run("after the check", func(t *testing.T) {
		a := newAppCheck(t, "OHYES N0CALL")
		var n atomic.Int32
		s := startAppServer(t, a, func(c *ServerConfig) {
			c.Admit = func(Caller) error {
				if n.Add(1) > 1 {
					return ErrBusy
				}
				return nil
			}
		})
		if _, err := dialApp(t, s, "2000", testToken, AppSecret); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "17") {
			t.Fatalf("dial: %v, want busy", err)
		}
		if r := s.nextRefusal(t); !r.Busy || r.Callsign != "N0CALL" {
			t.Fatalf("refusal %+v", r)
		}
		if len(a.asked()) != 1 {
			t.Fatal("not checked")
		}
	})
	t.Run("while a link is up", func(t *testing.T) {
		a := newAppCheck(t, "OHYES N0CALL")
		s := startAppServer(t, a, nil)
		if _, err := dialServer(t, s, "1999"); err != nil {
			t.Fatal(err)
		}
		s.nextCall(t)
		if _, err := dialApp(t, s, "2000", testToken, AppSecret); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "17") {
			t.Fatalf("dial: %v, want busy", err)
		}
	})
}

func TestServerAppTokenEscaped(t *testing.T) {
	a := newAppCheck(t, "OHYES N0CALL")
	s := startAppServer(t, a, nil)
	if _, err := dialApp(t, s, "2000", "ab%41#x+=&", AppSecret); err != nil {
		t.Fatalf("dial: %v", err)
	}
	s.nextCall(t)
	if q := a.asked(); len(q) != 1 || q[0] != "t=ab%2541%23x%2B%3D%26&u=" {
		t.Fatalf("queries %q", q)
	}
}

func appIEs(token []byte, name string) IEs {
	var ies IEs
	ies.AddU16(IEVersion, ProtocolVersion)
	ies.AddString(IECallingNumber, "2000")
	ies.AddString(IECallingName, name)
	ies.AddString(IEUsername, AppUsername)
	ies.AddU32(IEFormat, FormatULaw)
	ies.AddU32(IECapability, FormatULaw)
	ies.AddBytes(IECallToken, token)
	return ies
}

// rawAppSetup sends an app's NEW with a valid call token and returns the
// NEW's size and the AUTHREQ.
func rawAppSetup(t *testing.T, r *rawCaller, src uint16) (int, *FullFrame) {
	t.Helper()
	r.sendNew(src, appIEs(nil, testToken))
	ch := r.recv(waitLong)
	if ch == nil || ch.Subclass != CmdCallToken {
		t.Fatalf("challenge %+v", ch)
	}
	cies, _ := ParseIEs(ch.Data)
	tok, _ := cies.Get(IECallToken)
	ies := appIEs(tok, testToken)
	data, _ := ies.Encode()
	r.sendNew(src, ies)
	rq := r.recv(waitLong)
	if rq == nil || rq.Type != TypeIAX || rq.Subclass != CmdAuthReq || rq.DstCall != src || rq.SrcCall < 2 || rq.OSeq != 0 || rq.ISeq != 1 {
		t.Fatalf("AUTHREQ %+v", rq)
	}
	return len(data), rq
}

func authRep(src uint16, rq *FullFrame, ies IEs) FullFrame {
	data, _ := ies.Encode()
	return FullFrame{SrcCall: src, DstCall: rq.SrcCall, TS: 40, OSeq: 1, ISeq: 1, Type: TypeIAX, Subclass: CmdAuthRep, Data: data}
}

func TestServerAppAuthExchange(t *testing.T) {
	a := newAppCheck(t, "OHYES N0CALL")
	a.delay = 300 * time.Millisecond // room for a retransmitted AUTHREP
	s := startAppServer(t, a, nil)
	r := newRawCaller(t, s.Addr())
	size, rq := rawAppSetup(t, r, 300)

	// The AUTHREQ is no larger than the NEW and asks for MD5 only.
	if len(rq.Data) > size {
		t.Fatalf("AUTHREQ (%d bytes) larger than the NEW (%d)", len(rq.Data), size)
	}
	ies, err := ParseIEs(rq.Data)
	if err != nil {
		t.Fatal(err)
	}
	methods, _ := ies.U16(IEAuthMethods)
	challenge := ies.String(IEChallenge)
	if methods != AuthMD5 || ies.String(IEUsername) != AppUsername || len(challenge) < 9 || len(challenge) > 10 || !allDigits(challenge) {
		t.Fatalf("AUTHREQ elements: methods %d challenge %q user %q", methods, challenge, ies.String(IEUsername))
	}

	// A retransmitted NEW gets the same AUTHREQ again, and nothing new.
	b, _ := (&FullFrame{SrcCall: 300, Retrans: true, Type: TypeIAX, Subclass: CmdNew, Data: make([]byte, size)}).Append(nil)
	if _, err := r.conn.WriteToUDPAddrPort(b, s.Addr()); err != nil {
		t.Fatal(err)
	}
	if again := r.recv(waitLong); again == nil || again.Subclass != CmdAuthReq || again.SrcCall != rq.SrcCall || string(again.Data) != string(rq.Data) {
		t.Fatalf("resent AUTHREQ %+v", again)
	}
	if st := s.Stats(); st.AuthReqs != 1 {
		t.Fatalf("stats %+v", st)
	}

	// The AUTHREP, in upper case hex, is acknowledged at once; a
	// retransmission is acknowledged again and checked only once.
	var rep IEs
	rep.AddString(IEUsername, AppUsername)
	rep.AddString(IEMD5Result, strings.ToUpper(MD5Response(challenge, AppSecret)))
	ar := authRep(300, rq, rep)
	r.write(ar)
	ar.Retrans = true
	r.write(ar)
	var acks int
	var accept *FullFrame
	for accept == nil {
		f := r.recv(waitLong)
		if f == nil {
			t.Fatal("no ACCEPT")
		}
		switch {
		case f.Subclass == CmdAck && f.Type == TypeIAX:
			if f.SrcCall != rq.SrcCall || f.OSeq != 1 || f.ISeq != 2 || f.TS != 40 {
				t.Fatalf("ACK %+v", f)
			}
			acks++
		case f.Subclass == CmdAccept && f.Type == TypeIAX:
			accept = f
		default:
			t.Fatalf("unexpected %+v", f)
		}
	}
	if acks != 2 || accept.SrcCall != rq.SrcCall || accept.OSeq != 1 || accept.ISeq != 2 {
		t.Fatalf("acks %d, ACCEPT %+v", acks, accept)
	}
	in := s.nextCall(t)
	if len(a.asked()) != 1 || s.Stats().Accepted != 1 {
		t.Fatalf("checks %d, stats %+v", len(a.asked()), s.Stats())
	}
	in.Hangup()
}

func TestServerAppAuthFailures(t *testing.T) {
	a := newAppCheck(t, "OHYES N0CALL")
	for _, tc := range []struct {
		name string
		ies  func(challenge string) IEs
	}{
		{"wrong", func(c string) IEs {
			var l IEs
			l.AddString(IEMD5Result, MD5Response(c, "allstar2"))
			return l
		}},
		{"missing", func(string) IEs {
			var l IEs
			l.AddString(IEUsername, AppUsername)
			return l
		}},
		{"plaintext", func(string) IEs {
			var l IEs
			l.AddString(IEPassword, AppSecret)
			return l
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startAppServer(t, a, nil)
			r := newRawCaller(t, s.Addr())
			_, rq := rawAppSetup(t, r, 400)
			ies, _ := ParseIEs(rq.Data)
			r.write(authRep(400, rq, tc.ies(ies.String(IEChallenge))))
			if ack := r.recv(waitLong); ack == nil || ack.Subclass != CmdAck {
				t.Fatalf("ACK %+v", ack)
			}
			rj := r.recv(waitLong)
			if rj == nil || rj.Subclass != CmdReject || rj.SrcCall != rq.SrcCall || rj.DstCall != 400 || rj.OSeq != 1 || rj.ISeq != 2 {
				t.Fatalf("REJECT %+v", rj)
			}
			if rf := s.nextRefusal(t); rf.Reason != "bad app password" {
				t.Fatalf("refusal %+v", rf)
			}
		})
	}
	if len(a.asked()) != 0 {
		t.Fatal("checked a caller that failed the password")
	}
	t.Run("no answer", func(t *testing.T) {
		s := startAppServer(t, newAppCheck(t, "OHYES N0CALL"), func(c *ServerConfig) { c.AuthTimeout = 200 * time.Millisecond })
		r := newRawCaller(t, s.Addr())
		_, rq := rawAppSetup(t, r, 500)
		rj := r.recv(waitLong)
		if rj == nil || rj.Subclass != CmdReject || rj.SrcCall != rq.SrcCall || rj.OSeq != 1 || rj.ISeq != 1 {
			t.Fatalf("REJECT %+v", rj)
		}
		if rf := s.nextRefusal(t); rf.Reason != "no answer to the app password challenge" {
			t.Fatalf("refusal %+v", rf)
		}
		// The server is free again.
		if _, err := dialApp(t, s, "2000", testToken, AppSecret); err != nil {
			t.Fatalf("dial after timeout: %v", err)
		}
		s.nextCall(t)
	})
	t.Run("hangup frees the server", func(t *testing.T) {
		s := startAppServer(t, a, nil)
		r := newRawCaller(t, s.Addr())
		_, rq := rawAppSetup(t, r, 600)
		r.write(FullFrame{SrcCall: 600, DstCall: rq.SrcCall, TS: 50, OSeq: 1, ISeq: 1, Type: TypeIAX, Subclass: CmdHangup})
		deadline := time.Now().Add(waitLong)
		for {
			s.mu.Lock()
			n := len(s.pending) + len(s.auths)
			s.mu.Unlock()
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("set up not dropped after HANGUP")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	if len(a.asked()) != 0 {
		t.Fatal("checked a caller that failed the password")
	}
}

func TestCheckAppToken(t *testing.T) {
	for tok, want := range map[string]string{
		testToken:                          "",
		"a!~":                              "",
		"":                                 "app sent no token",
		"a b":                              "app token has characters that are not allowed",
		"a\tb":                             "app token has characters that are not allowed",
		"caf\xc3\xa9":                      "app token has characters that are not allowed",
		strings.Repeat("x", maxAppToken):   "",
		strings.Repeat("x", maxAppToken+1): "app token too long",
	} {
		if got := checkAppToken(tok); got != want {
			t.Errorf("checkAppToken(%q) = %q, want %q", tok, got, want)
		}
	}
}

func TestParseAppAnswer(t *testing.T) {
	for body, want := range map[string]string{
		"OHYES N0CALL":        "N0CALL",
		"OHYESN0CALL":         "N0CALL",
		"OHYES n1call/p\n":    "N1CALL/P",
		"\r\nOHYES N0CALL  ":  "N0CALL",
		"OHYES":               "",
		"OHYES AB":            "",
		"OHYES N0CALL-1":      "",
		"OHYES N0CALLN0CALLX": "",
		"ohyes N0CALL":        "",
		"?":                   "",
		"":                    "",
		"NO":                  "",
	} {
		got, err := parseAppAnswer(body)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("parseAppAnswer(%q) = %q, %v; want %q", body, got, err, want)
		}
	}
}

func TestNewChallenge(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c := newChallenge()
		if len(c) < 9 || len(c) > 10 || !allDigits(c) || c[0] == '0' {
			t.Fatalf("challenge %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 190 {
		t.Fatalf("only %d distinct challenges", len(seen))
	}
}

func TestPolicyCheckCallsigns(t *testing.T) {
	p := Policy{Mode: PolicyBlockList, Block: []string{"2000", "N0CALL"}}
	if ok, _ := p.Check(Caller{App: true, Callsign: "n0call"}); ok {
		t.Fatal("blocked callsign let in")
	}
	if ok, _ := p.Check(Caller{App: true, Callsign: "N1CALL"}); !ok {
		t.Fatal("unlisted callsign refused")
	}
	if ok, _ := p.Check(Caller{Node: "2000"}); ok {
		t.Fatal("blocked node let in")
	}
	// A node caller never matches a callsign, nor an app caller a node.
	a := Policy{Mode: PolicyAllowList, Allow: []string{"N0CALL", "2000"}}
	if ok, _ := a.Check(Caller{App: true}); ok {
		t.Fatal("app without a callsign allowed")
	}
	if ok, _ := a.Check(Caller{App: true, Callsign: "2000"}); !ok {
		t.Fatal("exact match refused")
	}
}

// newFormatToken is a 64-character SHA-256 hex digest as an updated app
// sends it.
var newFormatToken = strings.Repeat("0123456789abcdef", 4)

func TestServerAppNewFormat(t *testing.T) {
	for _, tc := range []struct {
		name, send, answer, wantQuery, wantCall string
	}{
		{"new format", newFormatToken + "/N0CALL", "OHYESN0CALL", "t=" + newFormatToken + "&u=N0CALL", "N0CALL"},
		{"lowercase callsign", newFormatToken + "/n0call", "OHYESN0CALL", "t=" + newFormatToken + "&u=N0CALL", "N0CALL"},
		{"legacy token", newFormatToken, "OHYESN1CALL", "t=" + newFormatToken + "&u=", "N1CALL"},
		{"empty callsign field", newFormatToken + "/", "OHYESN1CALL", "t=" + newFormatToken + "&u=", "N1CALL"},
		{"third field ignored", newFormatToken + "/N0CALL/X", "OHYESN0CALL", "t=" + newFormatToken + "&u=N0CALL", "N0CALL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAppCheck(t, tc.answer)
			s := startAppServer(t, a, nil)
			if _, err := dialApp(t, s, "2000", tc.send, AppSecret); err != nil {
				t.Fatalf("dial: %v", err)
			}
			in := s.nextCall(t)
			if c := in.Caller(); !c.App || c.Callsign != tc.wantCall {
				t.Fatalf("caller %+v", c)
			}
			if q := a.asked(); len(q) != 1 || q[0] != tc.wantQuery {
				t.Fatalf("queries %q, want %q", q, tc.wantQuery)
			}
		})
	}
}

func TestServerAppNewFormatRefused(t *testing.T) {
	const notConfirmed = "AllStarLink did not confirm the app caller"
	for _, tc := range []struct {
		name, send, answer string
		status             int
		want               string
	}{
		{"callsign mismatch", newFormatToken + "/N0CALL", "OHYESN1CALL", 0, notConfirmed},
		{"legacy question mark", newFormatToken, "?", 0, notConfirmed},
		{"new question mark", newFormatToken + "/N0CALL", "?", 0, notConfirmed},
		{"empty", newFormatToken + "/N0CALL", "", 0, notConfirmed},
		{"garbage", newFormatToken + "/N0CALL", "<html>busy</html>", 0, notConfirmed},
		{"too many requests", newFormatToken + "/N0CALL", "OHYESN0CALL", http.StatusTooManyRequests, "app check failed: HTTP status 429"},
		{"empty token", "/N0CALL", "OHYESN0CALL", 0, notConfirmed},
		{"over-long name", newFormatToken + "/" + strings.Repeat("N", maxAppToken), "OHYESN0CALL", 0, "app token too long"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAppCheck(t, tc.answer)
			if tc.status != 0 {
				a.status = tc.status
			}
			s := startAppServer(t, a, nil)
			r := refusedApp(t, s, "2000", tc.send, AppSecret, tc.want)
			if strings.Contains(r.Reason, newFormatToken) || strings.Contains(r.Reason, a.URL) {
				t.Fatalf("reason %q leaks the token or URL", r.Reason)
			}
		})
	}
}

func TestSplitAppName(t *testing.T) {
	for in, want := range map[string][2]string{
		"tok":        {"tok", ""},
		"tok/n0call": {"tok", "N0CALL"},
		"tok/":       {"tok", ""},
		"tok/a/b":    {"tok", "A"},
		"/a":         {"", "A"},
		"":           {"", ""},
	} {
		if tk, cs := splitAppName(in); tk != want[0] || cs != want[1] {
			t.Errorf("splitAppName(%q) = %q, %q, want %q", in, tk, cs, want)
		}
	}
}
