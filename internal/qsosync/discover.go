package qsosync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Discovery (docs/QSO_SYNC.md section 2): a node that shows a pairing code answers a broadcast on UDP DiscoveryPort with its
// name and web ports, so the other node can offer its address. Nothing is answered while no code is shown, and the answer
// never holds the code: the code is still read off the screen. The request is padded to more than any answer, so the answer
// cannot be used to amplify traffic.

// DiscoveryPort is the UDP port a node answers on while it shows a pairing code (the same number as the HTTPS port).
const DiscoveryPort = 8443

const (
	findMagic  = "nodespot-qsosync-find/1\n"
	hereMagic  = "nodespot-qsosync-here/1\n"
	findSize   = 512 // the request's size; an answer is smaller
	answerMax  = 400
	findWait   = 1500 * time.Millisecond
	maxAnswers = 64
)

// hereMsg is the answer.
type hereMsg struct {
	Name  string `json:"name"`
	HTTP  int    `json:"http,omitempty"`
	HTTPS int    `json:"https,omitempty"`
}

// Found is a node that answered: it shows a pairing code now.
type Found struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Encrypted bool   `json:"encrypted"`
}

func (s *Service) discoveryPort() int {
	if s.DiscoveryPort != 0 {
		return s.DiscoveryPort
	}
	return DiscoveryPort
}

func (s *Service) ports() (http, https int) {
	if s.Ports == nil {
		return 0, 0
	}
	return s.Ports()
}

// codeActiveLocked says whether a pairing code is shown; s.mu is held.
func (s *Service) codeActiveLocked() bool {
	return s.code != nil && s.now().Before(s.code.expires)
}

// startAnswerLocked starts the discovery answerer unless it runs; s.mu is held. It stops once no code is shown.
func (s *Service) startAnswerLocked() {
	if s.answering || s.Ports == nil {
		return
	}
	pc, err := net.ListenPacket("udp4", ":"+strconv.Itoa(s.discoveryPort()))
	if err != nil {
		s.logf("discovery: %v (the other node can still use the address shown)", err)
		return
	}
	s.answering = true
	go s.answer(pc)
}

func (s *Service) answer(pc net.PacketConn) {
	defer pc.Close()
	buf := make([]byte, 2048)
	for {
		s.mu.Lock()
		if !s.codeActiveLocked() {
			s.answering = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		_ = pc.SetReadDeadline(time.Now().Add(time.Second))
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			s.mu.Lock()
			s.answering = false
			s.mu.Unlock()
			return
		}
		if n < findSize || !bytes.HasPrefix(buf[:n], []byte(findMagic)) {
			continue
		}
		h, hs := s.ports()
		b, err := json.Marshal(hereMsg{Name: s.name(), HTTP: h, HTTPS: hs})
		if err != nil || len(hereMagic)+len(b) > answerMax {
			continue
		}
		_, _ = pc.WriteTo(append([]byte(hereMagic), b...), from)
	}
}

// broadcastTargets are the addresses Find sends to: the limited broadcast and each interface's own broadcast address.
func broadcastTargets() []string {
	out := []string{"255.255.255.255"}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := n.IP.To4()
			if ip4 == nil || len(n.Mask) != net.IPv4len {
				continue
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip4[i] | ^n.Mask[i]
			}
			out = append(out, b.String())
		}
	}
	return out
}

// ownIPs are this node's addresses: its own answer is left out.
func ownIPs() map[string]bool {
	m := map[string]bool{}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			m[n.IP.String()] = true
		}
	}
	return m
}

// Find asks the network for nodes that show a pairing code now and returns them, https ones first.
func (s *Service) Find(ctx context.Context) ([]Found, error) {
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer pc.Close()
	targets := s.FindTargets
	if targets == nil {
		targets = broadcastTargets
	}
	req := make([]byte, findSize)
	copy(req, findMagic)
	sent := 0
	for _, t := range targets() {
		ua, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(t, strconv.Itoa(s.discoveryPort())))
		if err != nil {
			continue
		}
		if _, err := pc.WriteTo(req, ua); err == nil {
			sent++
		}
	}
	if sent == 0 {
		return nil, errors.New("cannot send on the network")
	}
	deadline := time.Now().Add(findWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = pc.SetReadDeadline(deadline)
	own := ownIPs()
	if s.FindTargets != nil {
		own = map[string]bool{} // tests answer from this host
	}
	byIP := map[string]Found{}
	buf := make([]byte, 2048)
	for len(byIP) < maxAnswers {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			break // the deadline
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok || own[ua.IP.String()] || !bytes.HasPrefix(buf[:n], []byte(hereMagic)) {
			continue
		}
		var m hereMsg
		if json.Unmarshal(buf[len(hereMagic):n], &m) != nil {
			continue
		}
		f := Found{Name: cleanName(m.Name)}
		host := ua.IP.String()
		switch {
		case validPort(m.HTTPS):
			f.URL, f.Encrypted = "https://"+net.JoinHostPort(host, strconv.Itoa(m.HTTPS)), true
		case validPort(m.HTTP):
			f.URL = "http://" + net.JoinHostPort(host, strconv.Itoa(m.HTTP))
		default:
			continue
		}
		if f.Name == "" {
			f.Name = host
		}
		byIP[host] = f
	}
	out := make([]Found, 0, len(byIP))
	for _, f := range byIP {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Encrypted != out[j].Encrypted {
			return out[i].Encrypted
		}
		return out[i].URL < out[j].URL
	})
	return out, nil
}

func validPort(p int) bool { return p > 0 && p < 65536 }

// ownAddresses are the addresses the other node can use for this one, as shown with a pairing code: each IPv4 address of a
// network interface (not loopback or link-local) with the HTTPS port, or the HTTP port when HTTPS is off.
func (s *Service) ownAddresses() []string {
	h, hs := s.ports()
	scheme, port := "https://", hs
	if !validPort(hs) {
		scheme, port = "http://", h
	}
	if !validPort(port) {
		return nil
	}
	addrs := s.Addrs
	if addrs == nil {
		addrs = net.InterfaceAddrs
	}
	as, _ := addrs()
	var out []string
	for _, a := range as {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		out = append(out, scheme+net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	}
	sort.Strings(out)
	return out
}

// PortOf is the port of a listen address (":8080", "0.0.0.0:8443"); 0 when there is none.
func PortOf(addr string) int {
	_, p, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(p)
	if err != nil || !validPort(n) {
		return 0
	}
	return n
}
