package qsosync

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/store"
)

func newService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	return &Service{Store: st, Name: func() string { return "host" }, Now: func() time.Time { return now }}, &now
}

func TestCode(t *testing.T) {
	s, _ := newService(t)
	c, err := s.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Code) != 20 || NormalizeCode(c.Code) != c.Code {
		t.Fatalf("code %q", c.Code)
	}
	if NormalizeCode("o0-Il1 ab\tc") != "00111ABC" {
		t.Fatal(NormalizeCode("o0-Il1 ab\tc"))
	}
}

func TestPairSingleUse(t *testing.T) {
	s, _ := newService(t)
	c, _ := s.NewCode()
	tok, host, err := s.Pair(c.Code, " node-b\n")
	if err != nil || len(tok) != 64 || host != "host" {
		t.Fatalf("pair: %q %q %v", tok, host, err)
	}
	if _, _, err := s.Pair(c.Code, "again"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("second use: %v", err)
	}
	id, ok := s.Authenticate(tok)
	if !ok || id == "" {
		t.Fatal("token refused")
	}
	if _, ok := s.Authenticate(tok[:63] + "x"); ok {
		t.Fatal("wrong token accepted")
	}
	if _, ok := s.Authenticate(""); ok {
		t.Fatal("empty token accepted")
	}
	st, err := s.Status()
	if err != nil || len(st.Host.Clients) != 1 || st.Host.Clients[0].Name != "node-b" || st.Host.Code != nil {
		t.Fatalf("status %+v %v", st.Host, err)
	}
	if err := s.RevokeClients(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(tok); ok {
		t.Fatal("revoked token accepted")
	}
}

func TestPairWrongCodesVoid(t *testing.T) {
	s, _ := newService(t)
	c, _ := s.NewCode()
	for i := 0; i < codeMaxWrong; i++ {
		if _, _, err := s.Pair("AAAAAAAAAAAAAAAAAAAA", "x"); !errors.Is(err, ErrBadCode) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Pair(c.Code, "x"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("code still works after %d wrong tries: %v", codeMaxWrong, err)
	}
}

func TestPairExpires(t *testing.T) {
	s, now := newService(t)
	c, _ := s.NewCode()
	*now = now.Add(codeTTL)
	if _, _, err := s.Pair(c.Code, "x"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("expired code: %v", err)
	}
}

func TestSyncNotPaired(t *testing.T) {
	s, _ := newService(t)
	if err := s.SyncNow(t.Context()); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("SyncNow unpaired: %v", err)
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

func TestDiscovery(t *testing.T) {
	port := freeUDPPort(t)
	host, _ := newService(t)
	host.Now = nil // the answerer runs on the real clock
	host.DiscoveryPort = port
	var httpsOff atomic.Bool
	host.Ports = func() (int, int) {
		if httpsOff.Load() {
			return 8080, 0
		}
		return 8080, 8443
	}
	host.Addrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("169.254.1.2"), Mask: net.CIDRMask(16, 32)},
			&net.IPNet{IP: net.ParseIP("2001:db8::1"), Mask: net.CIDRMask(64, 128)}}, nil
	}
	cl, _ := newService(t)
	cl.DiscoveryPort = port
	cl.FindTargets = func() []string { return []string{"127.0.0.1"} }

	// No code: nobody answers.
	if f, err := cl.Find(t.Context()); err != nil || len(f) != 0 {
		t.Fatalf("found without a code: %+v %v", f, err)
	}
	c, err := host.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	f, err := cl.Find(t.Context())
	if err != nil || len(f) != 1 || f[0].Name != "host" || f[0].URL != "https://127.0.0.1:8443" || !f[0].Encrypted {
		t.Fatalf("find: %+v %v", f, err)
	}
	st, _ := host.Status()
	if strings.Join(st.Host.Addresses, ",") != "https://192.0.2.10:8443" {
		t.Fatalf("addresses %v", st.Host.Addresses)
	}
	// HTTPS off: the HTTP port.
	httpsOff.Store(true)
	if f, _ := cl.Find(t.Context()); len(f) != 1 || f[0].URL != "http://127.0.0.1:8080" || f[0].Encrypted {
		t.Fatalf("find without https: %+v", f)
	}
	// A short request (amplification) gets no answer.
	pc, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	defer pc.Close()
	to := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	pc.WriteTo([]byte(findMagic), to)
	pc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := pc.ReadFrom(make([]byte, 1024)); err == nil {
		t.Fatal("a short request was answered")
	}
	// Once the code is used the answerer stops.
	if _, _, err := host.Pair(c.Code, "cl"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if f, _ := cl.Find(t.Context()); len(f) != 0 {
		t.Fatalf("found after the code was used: %+v", f)
	}
	host.mu.Lock()
	running := host.answering
	host.mu.Unlock()
	if running {
		t.Fatal("answerer still running")
	}
}

func TestForgetPairings(t *testing.T) {
	s, _ := newService(t)
	c, _ := s.NewCode()
	tok, _, err := s.Pair(c.Code, "b")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.saveClient(&clientState{URL: "https://192.0.2.10:8443", Token: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := ForgetPairings(s.Store.(*store.Store)); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(tok); ok {
		t.Fatal("token works after a restore")
	}
	if st, _ := s.Status(); st.Client != nil || len(st.Host.Clients) != 0 {
		t.Fatalf("still paired: %+v", st)
	}
}

func TestClockWarning(t *testing.T) {
	for skew, warn := range map[int64]bool{0: false, 9: false, -9: false, 10: true, -75: true} {
		if got := clockWarning(skew); (got != "") != warn {
			t.Errorf("%d: %q", skew, got)
		}
	}
	if w := clockWarning(-75); !strings.Contains(w, "1m15s behind") {
		t.Error(w)
	}
	if PortOf(":8080") != 8080 || PortOf("0.0.0.0:8443") != 8443 || PortOf("bad") != 0 {
		t.Error("PortOf")
	}
}
