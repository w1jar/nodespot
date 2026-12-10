// Package tlscert provides the web server's HTTPS certificate and listener.
//
// The certificate is self-signed (SelfSigned) and is fetched on every
// handshake through tls.Config.GetCertificate, so a renewed one takes effect
// without a restart.
package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// Lifetime of a generated certificate. It is not publicly trusted, so a
	// long life costs nothing; the user clicks through the warning once.
	Lifetime = 10 * 365 * 24 * time.Hour
	// RenewBefore is how long before expiry a certificate is replaced.
	RenewBefore = 30 * 24 * time.Hour
	// recheck is how often the wanted names and addresses are compared with
	// the certificate in use.
	recheck = time.Minute
)

// Info describes a certificate for the settings page.
type Info struct {
	// Source says where the certificate comes from ("self-signed").
	Source    string    `json:"source"`
	Names     []string  `json:"names"` // DNS names
	IPs       []string  `json:"ips"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	// SHA256 is the fingerprint of the certificate (hex pairs separated by
	// colons, as browsers show it), for checking the click-through warning.
	SHA256 string `json:"sha256"`
}

// GetCertificate adapts the certificate to tls.Config.GetCertificate.
func GetCertificate(s *SelfSigned) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		c, _, err := s.Certificate()
		if err == nil && c == nil {
			err = errors.New("tlscert: no certificate")
		}
		return c, err
	}
}

// SelfSigned keeps one self-signed certificate under Dir (cert.pem, key.pem
// mode 0600), made on first need and replaced when the host's names or
// addresses are no longer covered or it nears expiry.
type SelfSigned struct {
	Dir string
	// Hostname and Addrs report the current host name and IPv4 addresses
	// (nil: os.Hostname and the interface addresses).
	Hostname func() string
	Addrs    func() []net.IP
	// Now is the clock (nil: time.Now).
	Now func() time.Time

	mu      sync.Mutex
	cert    *tls.Certificate
	leaf    *x509.Certificate
	checked time.Time
}

func (s *SelfSigned) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Wanted returns the names and addresses the certificate has to cover
// (section 4.1 of the design): the host name, hostname.local, localhost, the
// host's current non-loopback IPv4 addresses (link-local ones left out) and
// 127.0.0.1 and ::1.
func (s *SelfSigned) Wanted() (names []string, ips []net.IP) {
	host := ""
	if s.Hostname != nil {
		host = s.Hostname()
	} else {
		host, _ = os.Hostname()
	}
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if i := strings.IndexByte(host, '.'); i > 0 && !strings.HasSuffix(host, ".local") {
		// A fully qualified name: keep it and the short label too.
		names = append(names, host[:i])
	}
	if host != "" {
		names = append(names, host)
		if !strings.HasSuffix(host, ".local") {
			names = append(names, strings.SplitN(host, ".", 2)[0]+".local")
		}
	}
	names = append(names, "localhost")
	names = dedupe(names)
	var addrs []net.IP
	if s.Addrs != nil {
		addrs = s.Addrs()
	} else {
		addrs = hostIPv4s()
	}
	seen := map[string]bool{}
	for _, ip := range append(addrs, net.IPv4(127, 0, 0, 1), net.IPv6loopback) {
		if ip4 := ip.To4(); ip4 != nil {
			ip = ip4
		}
		if ip == nil || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		ips = append(ips, ip)
	}
	sort.Slice(ips, func(i, j int) bool { return ips[i].String() < ips[j].String() })
	return names, ips
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range in {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// hostIPv4s lists the IPv4 addresses of the host's interfaces.
func hostIPv4s() []net.IP {
	addrs, _ := net.InterfaceAddrs()
	var out []net.IP
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			out = append(out, n.IP)
		}
	}
	return out
}

// Covers reports whether the certificate has every wanted name and address.
func Covers(c *x509.Certificate, names []string, ips []net.IP) bool {
	have := map[string]bool{}
	for _, n := range c.DNSNames {
		have[strings.ToLower(n)] = true
	}
	for _, n := range names {
		if !have[n] {
			return false
		}
	}
	for _, want := range ips {
		ok := false
		for _, got := range c.IPAddresses {
			if got.Equal(want) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// Certificate returns the certificate. It reuses the certificate in memory, checks
// it against the host's names every minute and loads, or makes, a new one
// when needed.
func (s *SelfSigned) Certificate() (*tls.Certificate, Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.cert != nil && now.Sub(s.checked) < recheck && now.Before(s.leaf.NotAfter.Add(-RenewBefore)) {
		return s.cert, infoOf(s.leaf), nil
	}
	names, ips := s.Wanted()
	ok := func(c *x509.Certificate) bool {
		return Covers(c, names, ips) && now.Before(c.NotAfter.Add(-RenewBefore)) && !now.Before(c.NotBefore)
	}
	if s.cert != nil && ok(s.leaf) {
		s.checked = now
		return s.cert, infoOf(s.leaf), nil
	}
	if c, leaf, err := s.load(); err == nil && ok(leaf) {
		s.cert, s.leaf, s.checked = c, leaf, now
		return c, infoOf(leaf), nil
	}
	c, leaf, err := s.generate(names, ips, now)
	if err != nil {
		return nil, Info{}, err
	}
	s.cert, s.leaf, s.checked = c, leaf, now
	return c, infoOf(leaf), nil
}

func (s *SelfSigned) paths() (cert, key string) {
	return filepath.Join(s.Dir, "cert.pem"), filepath.Join(s.Dir, "key.pem")
}

func (s *SelfSigned) load() (*tls.Certificate, *x509.Certificate, error) {
	cp, kp := s.paths()
	c, err := tls.LoadX509KeyPair(cp, kp)
	if err != nil {
		return nil, nil, err
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	c.Leaf = leaf
	return &c, leaf, nil
}

func (s *SelfSigned) generate(names []string, ips []net.IP, now time.Time) (*tls.Certificate, *x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	if err != nil {
		return nil, nil, err
	}
	cn := "nodespot"
	if len(names) > 0 {
		cn = names[0]
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"nodespot (self-signed)"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(Lifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              names,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kder, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	cp, kp := s.paths()
	// The key first (0600), then the certificate; both by rename so a crash
	// never leaves half a file.
	if err := writeAtomic(kp, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		return nil, nil, err
	}
	if err := writeAtomic(cp, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return nil, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf, nil
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func infoOf(c *x509.Certificate) Info {
	sum := sha256.Sum256(c.Raw)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	parts := make([]string, 0, 32)
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	in := Info{Source: "self-signed", Names: append([]string{}, c.DNSNames...), IPs: []string{},
		NotBefore: c.NotBefore, NotAfter: c.NotAfter, SHA256: strings.Join(parts, ":")}
	for _, ip := range c.IPAddresses {
		in.IPs = append(in.IPs, ip.String())
	}
	return in
}
