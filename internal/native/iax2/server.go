package iax2

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server defaults.
const (
	// DefaultTokenTTL is how long a call token stays valid (Asterisk's
	// MAX_CALLTOKEN_DELAY).
	DefaultTokenTTL = 10 * time.Second
	// DefaultVerifyTimeout bounds the DNS lookup of a caller's node.
	DefaultVerifyTimeout = 5 * time.Second

	// maxDatagram is the largest datagram the server reads. Anything
	// longer is dropped unanswered (a 20 ms ulaw full frame is 172 bytes).
	maxDatagram = 1500
	// maxTokenLen bounds a CALLTOKEN the server is asked to check.
	maxTokenLen = 64
	// maxBuckets bounds the per-IP rate limiter's table.
	maxBuckets = 4096
	// tokenMACLen is the HMAC bytes a call token keeps: 80 bits for a
	// token valid a few seconds, short enough that a challenge stays
	// smaller than any NEW worth answering.
	tokenMACLen = 10
	// maxNameLen bounds the calling name kept from a NEW.
	maxNameLen = 32
)

// ErrBusy is what ServerConfig.Admit returns to refuse a caller as busy.
var ErrBusy = errors.New("iax2: busy")

// PolicyMode says who may link in.
type PolicyMode int

// Policy modes.
const (
	PolicyAnyone    PolicyMode = iota // every verified node
	PolicyBlockList                   // every verified node not on Block
	PolicyAllowList                   // only the nodes on Allow
)

// Policy is the list check of incoming links.
type Policy struct {
	Mode  PolicyMode
	Allow []string
	Block []string
}

// Check reports whether node may link in and, if not, which rule refused
// it.
func (p Policy) Check(node string) (ok bool, rule string) {
	switch p.Mode {
	case PolicyBlockList:
		if slices.Contains(p.Block, node) {
			return false, "on the block list"
		}
	case PolicyAllowList:
		if !slices.Contains(p.Allow, node) {
			return false, "not on the allow list"
		}
	}
	return true, ""
}

// Limits are the server's rate limits. Zero values use the defaults.
type Limits struct {
	// PerIPBurst NEW frames from one IP, then one more every PerIPEvery
	// (6 and 1 s). A call setup takes two (the call token exchange).
	PerIPBurst int
	PerIPEvery time.Duration
	// GlobalBurst NEW frames from everyone, then one more every
	// GlobalEvery (40 and 100 ms).
	GlobalBurst int
	GlobalEvery time.Duration
	// MaxVerify caller lookups at a time (4).
	MaxVerify int
}

func (l *Limits) setDefaults() {
	if l.PerIPBurst <= 0 {
		l.PerIPBurst = 6
	}
	if l.PerIPEvery <= 0 {
		l.PerIPEvery = time.Second
	}
	if l.GlobalBurst <= 0 {
		l.GlobalBurst = 40
	}
	if l.GlobalEvery <= 0 {
		l.GlobalEvery = 100 * time.Millisecond
	}
	if l.MaxVerify <= 0 {
		l.MaxVerify = 4
	}
}

// Caller is who placed an incoming call.
type Caller struct {
	Node string         // the calling number (the caller's node)
	Name string         // the calling name, sanitized; often empty
	Addr netip.AddrPort // where the call came from
}

// Refusal is an incoming call the server turned down after the call
// token, for the status and the log.
type Refusal struct {
	Caller
	Reason string // which rule refused it
	Busy   bool   // answered busy rather than refused
	At     time.Time
}

// ServerConfig describes the listener for incoming links.
type ServerConfig struct {
	// LocalNode is our node number; a NEW must call it.
	LocalNode string
	// ListenAddr is the UDP address to bind; the zero value is
	// 0.0.0.0:4569.
	ListenAddr netip.AddrPort
	// Resolve maps the caller's node number to its registered address
	// (Resolver.Resolve). Required: the call must come from that IP.
	Resolve func(ctx context.Context, node string) (netip.AddrPort, error)
	// Policy is the allow or block list.
	Policy Policy
	// Admit is asked before and after the caller check; ErrBusy answers
	// busy, another error refuses. Nil admits everyone (still one call
	// at a time).
	Admit func(Caller) error
	// OnCall receives each accepted, answered call, in its own goroutine.
	// The receiver owns it and must Hangup it when done. Nil hangs up.
	OnCall func(*Call)
	// OnRefuse is told about every refusal after the call token (in the
	// server's goroutine; it must not block).
	OnRefuse func(Refusal)
	// Call is the template of accepted calls: timers, jitter buffer,
	// Callsign, Clock and Logger. Node numbers and addresses are set by
	// the server.
	Call Config
	// TokenTTL is the call token's validity (DefaultTokenTTL).
	TokenTTL time.Duration
	// VerifyTimeout bounds Resolve (DefaultVerifyTimeout).
	VerifyTimeout time.Duration
	Limits        Limits
	Clock         Clock // default the real clock
	Logger        *slog.Logger
}

// ServerStats are the listener's counters.
type ServerStats struct {
	Datagrams   uint64 // datagrams read
	Malformed   uint64 // not IAX2, oversized, or a NEW with bad elements (unanswered)
	Unknown     uint64 // frames for no call (unanswered)
	RateLimited uint64 // NEW frames over a rate limit (unanswered)
	TokensSent  uint64 // CALLTOKEN challenges sent
	BadTokens   uint64 // NEW frames without a call token element or with a forged one (unanswered)
	Refused     uint64 // plain REJECTs (rules, caller check)
	Busy        uint64 // busy REJECTs
	Accepted    uint64 // calls answered
}

// Server listens for incoming IAX2 links, one at a time, and hands each
// accepted call to OnCall. Every call it creates shares its socket and is
// told apart by source address and call numbers.
type Server struct {
	cfg  ServerConfig
	conn *net.UDPConn
	w    writer
	addr netip.AddrPort
	key  [32]byte
	log  *slog.Logger
	dbg  bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu        sync.Mutex
	closed    bool
	calls     map[uint16]*Call
	byPeer    map[peerKey]*Call
	pending   map[peerKey]bool
	buckets   map[netip.Addr]*bucket
	global    bucket
	stats     ServerStats
	verifying int
}

// writer is the part of the socket that sends (a discard writer in the
// fuzz test).
type writer interface {
	WriteToUDPAddrPort(b []byte, addr netip.AddrPort) (int, error)
}

type peerKey struct {
	addr netip.AddrPort
	call uint16
}

// Listen binds the server's socket and starts serving.
func Listen(cfg ServerConfig) (*Server, error) {
	if cfg.Resolve == nil {
		return nil, errors.New("iax2: server needs Resolve")
	}
	if !allDigits(cfg.LocalNode) {
		return nil, fmt.Errorf("iax2: bad local node %q", cfg.LocalNode)
	}
	laddr := cfg.ListenAddr
	if !laddr.IsValid() {
		laddr = netip.AddrPortFrom(netip.IPv4Unspecified(), DefaultPort)
	}
	network := "udp4"
	if laddr.Addr().Is6() && !laddr.Addr().Is4In6() {
		network = "udp6"
	}
	conn, err := net.ListenUDP(network, net.UDPAddrFromAddrPort(laddr))
	if err != nil {
		return nil, fmt.Errorf("iax2: listen on UDP %d: %w", laddr.Port(), err)
	}
	s := newServer(cfg, conn)
	s.conn = conn
	s.addr = conn.LocalAddr().(*net.UDPAddr).AddrPort()
	s.wg.Add(1)
	go s.readLoop()
	return s, nil
}

// newServer builds a server that writes to w and reads nothing.
func newServer(cfg ServerConfig, w writer) *Server {
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = DefaultTokenTTL
	}
	if cfg.VerifyTimeout <= 0 {
		cfg.VerifyTimeout = DefaultVerifyTimeout
	}
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.Call.Clock == nil {
		cfg.Call.Clock = cfg.Clock
	}
	cfg.Limits.setDefaults()
	lg := cfg.Logger
	if lg == nil {
		lg = slog.New(slog.DiscardHandler)
	}
	if cfg.Call.Logger == nil {
		cfg.Call.Logger = lg
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg: cfg, w: w, log: lg, dbg: lg.Enabled(context.Background(), slog.LevelDebug),
		ctx: ctx, cancel: cancel,
		calls: map[uint16]*Call{}, byPeer: map[peerKey]*Call{}, pending: map[peerKey]bool{},
		buckets: map[netip.Addr]*bucket{},
	}
	if _, err := rand.Read(s.key[:]); err != nil {
		panic(err) // crypto/rand never fails on supported systems
	}
	return s
}

// Addr returns the bound address.
func (s *Server) Addr() netip.AddrPort { return s.addr }

// Stats returns a snapshot of the counters.
func (s *Server) Stats() ServerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Close stops listening. Calls still up are hung up first (bounded), then
// the socket is closed.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	calls := make([]*Call, 0, len(s.calls))
	for _, c := range s.calls {
		calls = append(calls, c)
	}
	s.mu.Unlock()
	s.cancel()
	var hw sync.WaitGroup
	for _, c := range calls {
		hw.Add(1)
		go func() { defer hw.Done(); _ = c.Hangup() }()
	}
	waitTimeout(&hw, hangupLinger+time.Second)
	var err error
	if s.conn != nil {
		err = s.conn.Close()
	}
	waitTimeout(&s.wg, DefaultVerifyTimeout+time.Second)
	return err
}

func waitTimeout(wg *sync.WaitGroup, d time.Duration) {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

func (s *Server) readLoop() {
	defer s.wg.Done()
	buf := make([]byte, maxDatagram+1)
	for {
		n, from, err := s.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.ctx.Err() != nil {
				return
			}
			continue
		}
		b := make([]byte, n)
		copy(b, buf[:n])
		s.handle(b, from)
	}
}

func (s *Server) count(f func(*ServerStats)) {
	s.mu.Lock()
	f(&s.stats)
	s.mu.Unlock()
}

func (s *Server) debug(msg string, args ...any) {
	if s.dbg {
		s.log.Debug("iax2 server: "+msg, args...)
	}
}

// handle routes one datagram. It never answers a datagram it cannot parse.
func (s *Server) handle(b []byte, from netip.AddrPort) {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	s.count(func(st *ServerStats) { st.Datagrams++ })
	if len(b) > maxDatagram {
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	full, mini, err := Decode(b)
	if err != nil {
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	now := s.cfg.Clock.Now()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	var c *Call
	switch {
	case mini != nil:
		c = s.byPeer[peerKey{from, mini.SrcCall}]
	case full.DstCall != 0:
		if cc := s.calls[full.DstCall]; cc != nil && cc.peer == from {
			c = cc
		}
	case full.Type == TypeIAX && full.Subclass == CmdNew:
		k := peerKey{from, full.SrcCall}
		if s.byPeer[k] != nil || s.pending[k] {
			// A retransmitted NEW: the call exists or is being checked.
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		s.handleNew(full, from, now)
		return
	}
	if c == nil {
		s.stats.Unknown++
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	c.deliver(inbound{full: full, mini: mini, at: now})
}

// handleNew runs the checks of a NEW that belongs to no call: rate limits,
// call token, the call's elements and the policy, then starts the caller
// check. Until the call token is valid nothing but a CALLTOKEN challenge is
// ever sent, and that is smaller than the NEW.
func (s *Server) handleNew(f *FullFrame, from netip.AddrPort, now time.Time) {
	if f.SrcCall == 0 {
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	if !s.allow(from.Addr(), now) {
		s.count(func(st *ServerStats) { st.RateLimited++ })
		s.debug("rate limited", "from", from)
		return
	}
	ies, err := ParseIEs(f.Data)
	if err != nil {
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	tok, has := ies.Get(IECallToken)
	if !has {
		// A caller without call token support. Stock ASL3 always sends
		// the element; answering would serve spoofed sources.
		s.count(func(st *ServerStats) { st.BadTokens++ })
		s.debug("NEW without a call token element", "from", from)
		return
	}
	if len(tok) == 0 {
		s.sendToken(f, from, now)
		return
	}
	switch s.checkToken(tok, from, now) {
	case tokenBad:
		s.count(func(st *ServerStats) { st.BadTokens++ })
		s.debug("NEW with a forged call token", "from", from)
		return
	case tokenExpired:
		s.sendToken(f, from, now)
		return
	}

	// From here the source address is proven: it received our token.
	caller := Caller{Node: ies.String(IECallingNumber), Name: cleanName(ies.String(IECallingName)), Addr: from}
	if !validNode(caller.Node) {
		s.refuse(f, caller, "calling number is not a node number", false, false)
		return
	}
	if u := ies.String(IEUsername); u != DefaultUsername {
		s.refuse(f, caller, fmt.Sprintf("user %q is not %q", cleanName(u), DefaultUsername), false, true)
		return
	}
	if called := ies.String(IECalledNumber); called != s.cfg.LocalNode {
		s.refuse(f, caller, fmt.Sprintf("called number %q is not this node", cleanName(called)), false, true)
		return
	}
	if !offersULaw(ies) {
		s.refuse(f, caller, "caller does not offer ulaw", false, true)
		return
	}
	if ok, rule := s.cfg.Policy.Check(caller.Node); !ok {
		s.refuse(f, caller, rule, false, true)
		return
	}
	if err := s.admit(caller); err != nil {
		s.refuse(f, caller, err.Error(), errors.Is(err, ErrBusy), true)
		return
	}
	k := peerKey{from, f.SrcCall}
	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		return
	case len(s.calls) > 0 || len(s.pending) > 0:
		s.mu.Unlock()
		s.refuse(f, caller, "another incoming link is up or being set up", true, true)
		return
	case s.verifying >= s.cfg.Limits.MaxVerify:
		s.stats.RateLimited++
		s.mu.Unlock()
		return
	}
	s.pending[k] = true
	s.verifying++
	nf := *f
	nf.Data = nil
	s.wg.Add(1)
	s.mu.Unlock()
	go s.verify(&nf, caller, k)
}

// admit asks ServerConfig.Admit.
func (s *Server) admit(c Caller) error {
	if s.cfg.Admit == nil {
		return nil
	}
	return s.cfg.Admit(c)
}

// privateSource reports whether a call's source address cannot have come
// straight from the internet: private (including IPv6 ULA), loopback or
// link-local.
func privateSource(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

// checkCaller is app_rpt's caller check: the caller's node, looked up in DNS,
// must be registered at the IP the call came from (the port may differ).
// One exception: a call from a private, loopback or link-local address is
// what a node on our own LAN looks like after the router's NAT loopback
// rewrote its source. It passes when the caller's node and our own node are
// registered at the same address (the same public IP, so the same router).
// It returns the refusal reason, or "" to accept; sameNet is true when the
// exception was used. A canceled server returns canceled = true.
func (s *Server) checkCaller(ctx context.Context, caller Caller) (reason string, sameNet, canceled bool) {
	addr, err := s.cfg.Resolve(ctx, caller.Node)
	if s.ctx.Err() != nil {
		return "", false, true
	}
	switch {
	case errors.Is(err, ErrNodeNotFound):
		return "caller check: node not found in DNS", false, false
	case err != nil:
		return "caller check: lookup failed: " + err.Error(), false, false
	}
	reg, src := addr.Addr().Unmap(), caller.Addr.Addr().Unmap()
	if reg == src {
		return "", false, false
	}
	if !privateSource(src) {
		return fmt.Sprintf("caller check: node %s is registered at %s, not %s", caller.Node, reg, src), false, false
	}
	prefix := fmt.Sprintf("caller check: call from private address %s, but node %s is registered at %s and this node ", src, caller.Node, reg)
	local, err := s.cfg.Resolve(ctx, s.cfg.LocalNode)
	if s.ctx.Err() != nil {
		return "", false, true
	}
	switch {
	case errors.Is(err, ErrNodeNotFound):
		return prefix + "was not found in DNS", false, false
	case err != nil:
		return prefix + "lookup failed: " + err.Error(), false, false
	case local.Addr().Unmap() != reg:
		return fmt.Sprintf("%sat %s", prefix, local.Addr().Unmap()), false, false
	}
	return "", true, false
}

// verify runs the caller check, then admits the call.
func (s *Server) verify(f *FullFrame, caller Caller, k peerKey) {
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(s.ctx, s.cfg.VerifyTimeout)
	reason, sameNet, canceled := s.checkCaller(ctx, caller)
	cancel()
	if canceled {
		s.unpend(k)
		return
	}
	if reason == "" {
		if aerr := s.admit(caller); aerr != nil {
			s.unpend(k)
			s.refuse(f, caller, aerr.Error(), errors.Is(aerr, ErrBusy), true)
			return
		}
	} else {
		s.unpend(k)
		s.refuse(f, caller, reason, false, true)
		return
	}
	c := s.accept(f, caller, k)
	if c == nil {
		return
	}
	if sameNet {
		s.log.Info("iax2: accepted incoming link from the same network", "node", caller.Node, "from", caller.Addr)
	} else {
		s.log.Info("iax2: accepted incoming link", "node", caller.Node, "from", caller.Addr)
	}
	if s.cfg.OnCall == nil {
		go func() { _ = c.Hangup() }()
		return
	}
	go s.cfg.OnCall(c)
}

func (s *Server) unpend(k peerKey) {
	s.mu.Lock()
	delete(s.pending, k)
	s.verifying--
	s.mu.Unlock()
}

// accept creates the call and starts it: its loop sends ACCEPT, ANSWER and
// !NEWKEY1!.
func (s *Server) accept(f *FullFrame, caller Caller, k peerKey) *Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, k)
	s.verifying--
	if s.closed {
		return nil
	}
	var local uint16
	for {
		local = uint16(1 + mrand.IntN(callNoMask))
		if s.calls[local] == nil && local != 1 {
			break
		}
	}
	cfg := s.cfg.Call
	cfg.LocalNode = s.cfg.LocalNode
	cfg.RemoteNode = caller.Node
	cfg.Addr = caller.Addr
	cfg.setDefaults()
	c := &Call{
		log:        cfg.Logger.With("iax2", caller.Node),
		dbg:        cfg.Logger.Enabled(context.Background(), slog.LevelDebug),
		cfg:        cfg,
		clock:      cfg.Clock,
		out:        &serverConn{s: s, local: local, peer: k},
		local:      s.addr,
		peer:       caller.Addr,
		localCall:  local,
		incoming:   true,
		newFrame:   f,
		remoteName: caller.Name,
		inbound:    make(chan inbound, 256),
		cmds:       make(chan command, 16),
		recv:       make(chan Frame, recvQueue),
		events:     make(chan Event, eventQueue),
		answered:   make(chan struct{}),
		done:       make(chan struct{}),
	}
	c.s.init(c)
	s.calls[local] = c
	s.byPeer[k] = c
	s.stats.Accepted++
	go c.loop(c.clock.NewTicker(tickInterval))
	return c
}

// refuse answers a NEW with REJECT: plain (no reason) for a refusal, with
// a busy cause for busy. report passes it to OnRefuse.
func (s *Server) refuse(f *FullFrame, caller Caller, reason string, busy, report bool) {
	var ies IEs
	if busy {
		ies.AddString(IECause, "Busy")
		ies.AddU8(IECauseCode, 17) // user busy
		s.count(func(st *ServerStats) { st.Busy++ })
	} else {
		s.count(func(st *ServerStats) { st.Refused++ })
	}
	data, _ := ies.Encode()
	s.apathetic(f, caller.Addr, CmdReject, data)
	verb := "refused"
	if busy {
		verb = "answered busy to"
	}
	s.log.Info("iax2: "+verb+" incoming link", "node", caller.Node, "from", caller.Addr, "rule", reason)
	if report && s.cfg.OnRefuse != nil {
		s.cfg.OnRefuse(Refusal{Caller: caller, Reason: reason, Busy: busy, At: s.cfg.Clock.Now()})
	}
}

// apathetic sends a reply that belongs to no call, as Asterisk's
// send_apathetic_reply does: source call 1, the caller's call number and
// timestamp.
func (s *Server) apathetic(f *FullFrame, to netip.AddrPort, sc uint32, data []byte) {
	r := FullFrame{
		SrcCall: 1, DstCall: f.SrcCall, TS: f.TS, OSeq: 0, ISeq: f.OSeq + 1,
		Type: TypeIAX, Subclass: sc, Data: data,
	}
	if b, err := r.Append(nil); err == nil {
		_, _ = s.w.WriteToUDPAddrPort(b, to)
	}
}

func (s *Server) sendToken(f *FullFrame, from netip.AddrPort, now time.Time) {
	var ies IEs
	ies.AddBytes(IECallToken, s.makeToken(from, now))
	data, _ := ies.Encode()
	if len(data) > len(f.Data) {
		// Never send more than was received: a NEW too small to carry
		// the call's elements is not worth a challenge.
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	s.count(func(st *ServerStats) { st.TokensSent++ })
	s.apathetic(f, from, CmdCallToken, data)
}

type tokenResult int

const (
	tokenOK tokenResult = iota
	tokenBad
	tokenExpired
)

// makeToken returns "<unix seconds>?<hex HMAC-SHA256 of address and time>",
// the layout of Asterisk's tokens (which use SHA-1 over a random secret).
// The server keeps no state for it.
func (s *Server) makeToken(from netip.AddrPort, now time.Time) []byte {
	ts := strconv.FormatInt(now.Unix(), 10)
	return []byte(ts + "?" + s.tokenMAC(from, ts))
}

func (s *Server) tokenMAC(from netip.AddrPort, ts string) string {
	h := hmac.New(sha256.New, s.key[:])
	b, _ := from.MarshalBinary()
	h.Write(b)
	var n [2]byte
	binary.BigEndian.PutUint16(n[:], uint16(len(ts)))
	h.Write(n[:])
	h.Write([]byte(ts))
	return hex.EncodeToString(h.Sum(nil)[:tokenMACLen])
}

func (s *Server) checkToken(tok []byte, from netip.AddrPort, now time.Time) tokenResult {
	if len(tok) > maxTokenLen {
		return tokenBad
	}
	ts, mac, ok := strings.Cut(string(tok), "?")
	if !ok || len(ts) == 0 || len(ts) > 12 || !allDigits(ts) {
		return tokenBad
	}
	if !hmac.Equal([]byte(mac), []byte(s.tokenMAC(from, ts))) {
		return tokenBad
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return tokenBad
	}
	age := now.Sub(time.Unix(sec, 0))
	if age < -2*time.Second {
		return tokenBad
	}
	if age > s.cfg.TokenTTL {
		return tokenExpired
	}
	return tokenOK
}

// bucket is a token bucket for the rate limits.
type bucket struct {
	tokens float64
	last   time.Time
}

func (b *bucket) take(now time.Time, burst int, every time.Duration) bool {
	if b.last.IsZero() {
		b.tokens = float64(burst)
	} else if d := now.Sub(b.last); d > 0 {
		b.tokens += float64(d) / float64(every)
		if b.tokens > float64(burst) {
			b.tokens = float64(burst)
		}
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// allow applies the per-IP and global limits to one NEW.
func (s *Server) allow(ip netip.Addr, now time.Time) bool {
	l := &s.cfg.Limits
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[ip]
	if b == nil {
		if len(s.buckets) >= maxBuckets {
			full := time.Duration(l.PerIPBurst) * l.PerIPEvery
			for k, v := range s.buckets {
				if now.Sub(v.last) >= full {
					delete(s.buckets, k)
				}
			}
		}
		if len(s.buckets) < maxBuckets {
			b = &bucket{}
			s.buckets[ip] = b
		}
	}
	if b != nil && !b.take(now, l.PerIPBurst, l.PerIPEvery) {
		return false
	}
	return s.global.take(now, l.GlobalBurst, l.GlobalEvery)
}

// serverConn is an incoming call's view of the server's socket.
type serverConn struct {
	s     *Server
	local uint16
	peer  peerKey
	once  sync.Once
}

func (c *serverConn) WriteToUDPAddrPort(b []byte, addr netip.AddrPort) (int, error) {
	return c.s.w.WriteToUDPAddrPort(b, addr)
}

// Close detaches the call from the server; the socket stays open.
func (c *serverConn) Close() error {
	c.once.Do(func() {
		c.s.mu.Lock()
		if c.s.calls[c.local] != nil && c.s.calls[c.local].out == c {
			delete(c.s.calls, c.local)
		}
		if cc := c.s.byPeer[c.peer]; cc != nil && cc.out == c {
			delete(c.s.byPeer, c.peer)
		}
		c.s.mu.Unlock()
	})
	return nil
}

// deliver hands a frame from the server to the call without blocking the
// server's reader.
func (c *Call) deliver(in inbound) {
	select {
	case c.inbound <- in:
	default:
		c.count(func(s *Stats) { s.Dropped++ })
	}
}

// answerIncoming starts an accepted incoming call: ACCEPT with ulaw, then
// ANSWER and the !NEWKEY1! keying handshake, as app_rpt's answering side
// does.
func (s *session) answerIncoming() {
	c := s.c
	f := c.newFrame
	now := c.clock.Now()
	s.peerCall = f.SrcCall
	s.iseq = f.OSeq + 1
	s.lastRx = now
	var ies IEs
	ies.AddU32(IEFormat, FormatULaw)
	ies.AddFormat2(IEFormat2, uint64(FormatULaw))
	s.sendIAX(CmdAccept, ies)
	s.sendControl(CtlAnswer)
	s.state = stateUp
	s.nextPing = now.Add(c.cfg.PingInterval)
	s.nextLag = now.Add(c.cfg.LagInterval)
	s.nextLinkList = now.Add(linkListShort)
	s.sendText(TextNewKey1)
	close(c.answered)
}

// offersULaw reports whether a NEW offers ulaw. A NEW with no capability
// or format element at all is taken as ulaw, the only codec app_rpt links
// use.
func offersULaw(ies IEs) bool {
	seen := false
	if b, ok := ies.Get(IECapability2); ok && len(b) == 9 {
		seen = true
		if binary.BigEndian.Uint64(b[1:])&uint64(FormatULaw) != 0 {
			return true
		}
	}
	if v, ok := ies.U32(IECapability); ok {
		seen = true
		if v&FormatULaw != 0 {
			return true
		}
	}
	if v, ok := ies.Format(); ok {
		seen = true
		if v&uint64(FormatULaw) != 0 {
			return true
		}
	}
	return !seen
}

// validNode reports whether s is a node number (4 to 7 digits).
func validNode(s string) bool { return len(s) >= 4 && len(s) <= 7 && allDigits(s) }

// cleanName keeps printable ASCII, at most maxNameLen characters.
func cleanName(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < maxNameLen; i++ {
		if c := s[i]; c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}
