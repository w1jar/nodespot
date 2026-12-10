package tlscert

import (
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type host struct {
	name string
	ips  []net.IP
}

func (h *host) ss(dir string, now func() time.Time) *SelfSigned {
	return &SelfSigned{Dir: dir, Now: now,
		Hostname: func() string { return h.name },
		Addrs:    func() []net.IP { return h.ips }}
}

func TestGenerateAndSANs(t *testing.T) {
	h := &host{"Mynode", []net.IP{net.ParseIP("192.0.2.10"), net.ParseIP("169.254.1.1")}}
	dir := filepath.Join(t.TempDir(), "tls")
	s := h.ss(dir, nil)
	c, info, err := s.Certificate()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"mynode", "mynode.local", "localhost"} {
		if !contains(info.Names, n) {
			t.Errorf("missing name %s in %v", n, info.Names)
		}
	}
	for _, ip := range []string{"192.0.2.10", "127.0.0.1", "::1"} {
		if !contains(info.IPs, ip) {
			t.Errorf("missing ip %s in %v", ip, info.IPs)
		}
	}
	if contains(info.IPs, "169.254.1.1") {
		t.Error("link-local address included")
	}
	if c.Leaf.PublicKeyAlgorithm.String() != "ECDSA" || len(info.SHA256) != 32*3-1 {
		t.Errorf("key %v fingerprint %q", c.Leaf.PublicKeyAlgorithm, info.SHA256)
	}
	if st, err := os.Stat(filepath.Join(dir, "key.pem")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", st, err)
	}
	// A second instance reuses the files.
	c2, _, err := h.ss(dir, nil).Certificate()
	if err != nil || string(c2.Certificate[0]) != string(c.Certificate[0]) {
		t.Fatalf("not reused: %v", err)
	}
}

func TestRegenerateOnNewAddressOrName(t *testing.T) {
	h := &host{"mynode", []net.IP{net.ParseIP("192.0.2.10")}}
	now := time.Now()
	clock := func() time.Time { return now }
	s := h.ss(t.TempDir(), clock)
	c1, _, _ := s.Certificate()

	// Within the recheck interval nothing is looked at.
	h.ips = append(h.ips, net.ParseIP("192.0.2.20"))
	if c, _, _ := s.Certificate(); c != c1 {
		t.Fatal("rechecked too early")
	}
	now = now.Add(2 * recheck)
	c2, info, err := s.Certificate()
	if err != nil || c2 == c1 || !contains(info.IPs, "192.0.2.20") {
		t.Fatalf("new address not picked up: %v %v", err, info.IPs)
	}
	// An address that went away does not force a new certificate.
	h.ips = h.ips[:1]
	now = now.Add(2 * recheck)
	if c, _, _ := s.Certificate(); c != c2 {
		t.Fatal("regenerated for a removed address")
	}
	// A new host name does.
	h.name = "other"
	now = now.Add(2 * recheck)
	if c, info, _ := s.Certificate(); c == c2 || !contains(info.Names, "other.local") {
		t.Fatalf("new name not picked up: %v", info.Names)
	}
}

func TestRegenerateNearExpiry(t *testing.T) {
	h := &host{"mynode", nil}
	now := time.Now()
	clock := func() time.Time { return now }
	s := h.ss(t.TempDir(), clock)
	c1, _, _ := s.Certificate()
	now = now.Add(Lifetime - RenewBefore + time.Hour)
	c2, info, err := s.Certificate()
	if err != nil || c2 == c1 || !info.NotAfter.After(now.Add(Lifetime-time.Hour)) {
		t.Fatalf("not renewed: %v %v", err, info.NotAfter)
	}
}

func TestGetCertificateReloads(t *testing.T) {
	h := &host{"mynode", nil}
	now := time.Now()
	s := h.ss(t.TempDir(), func() time.Time { return now })
	get := GetCertificate(s)
	c1, err := get(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatal(err)
	}
	h.name = "renamed"
	now = now.Add(2 * recheck)
	c2, err := get(&tls.ClientHelloInfo{})
	if err != nil || c1 == c2 {
		t.Fatalf("no reload: %v", err)
	}
}

func TestListenerServesHTTPS(t *testing.T) {
	h := &host{"mynode", nil}
	l := &Listener{Addr: "127.0.0.1:0", Source: h.ss(t.TempDir(), nil), Logger: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })}
	defer l.Close()
	if st := l.Apply(true); !st.Running || st.Cert == nil {
		t.Fatalf("not running: %+v", st)
	}
	// 127.0.0.1:0 picked a port we cannot read back from Status, so dial
	// the server through a second listener on a known port.
	l.Close()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	l.Addr = addr
	if st := l.Apply(true); !st.Running || st.Error != "" {
		t.Fatalf("restart: %+v", st)
	}
	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := cl.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "ok" || resp.TLS == nil {
		t.Fatalf("body %q tls %v", b, resp.TLS)
	}
	if st := l.Apply(false); st.Running || st.Cert != nil {
		t.Fatalf("not stopped: %+v", st)
	}
	if _, err := cl.Get("https://" + addr + "/"); err == nil {
		t.Fatal("still answering")
	}
}

func TestListenerPortInUse(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	h := &host{"mynode", nil}
	l := &Listener{Addr: ln.Addr().String(), Source: h.ss(t.TempDir(), nil), Handler: http.NotFoundHandler()}
	st := l.Apply(true)
	if st.Running || st.Error == "" || !st.Enabled {
		t.Fatalf("%+v", st)
	}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
