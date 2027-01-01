package iax2

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"log/slog"
	"math"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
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

// Phone apps and the Web Transceiver call the stock ASL3 user
// "allstar-public" (iax.conf), which asks for MD5 authentication with a
// fixed password, then (extensions.conf) asks AllStarLink's server to
// confirm the caller.
const (
	// AppUsername is the IAX2 user apps call.
	AppUsername = "allstar-public"
	// AppSecret is that user's password. It is the published default of
	// every ASL3 node, so it is public and proves nothing by itself: the
	// real check is AllStarLink's confirmation of the caller.
	AppSecret = "allstar"
	// DefaultAppCheckURL is where an app caller's token is confirmed
	// (AllStarLink App Authentication, as the standard node dialplan
	// does: CURL of this URL with the query t=<token>&u=<callsign>).
	DefaultAppCheckURL = "https://api.allstarlink.org/v1/appauth/validate"
	// DefaultAuthTimeout is how long an app caller has to answer the
	// password challenge.
	DefaultAuthTimeout = 10 * time.Second

	// maxAppToken bounds the calling name an app sends: a token (a
	// 64-character SHA-256 digest) and, after a slash, its callsign
	// ("TOKEN/CALLSIGN"), or a legacy token alone.
	maxAppToken = 128
	// maxAppAnswer bounds the AllStarLink answer that is read.
	maxAppAnswer = 1024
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

// Check reports whether c may link in and, if not, which rule refused it.
// The lists hold node numbers and callsigns: a node caller matches by its
// node number, an app caller by its confirmed callsign (any letter case).
func (p Policy) Check(c Caller) (ok bool, rule string) {
	switch p.Mode {
	case PolicyBlockList:
		if listed(p.Block, c) {
			return false, c.who() + " is on the block list"
		}
	case PolicyAllowList:
		// The node we are linked to ourselves may test us (Caller.Linked).
		if !c.Linked && !listed(p.Allow, c) {
			return false, c.who() + " is not on the allow list"
		}
	}
	return true, ""
}

// who names what the lists were checked against: the node number of a node
// caller, the confirmed callsign of an app caller.
func (c Caller) who() string {
	if c.App {
		return "callsign " + c.Callsign
	}
	return "node " + c.Node
}

func listed(list []string, c Caller) bool {
	if !c.App {
		return slices.Contains(list, c.Node)
	}
	return c.Callsign != "" && slices.ContainsFunc(list, func(e string) bool { return strings.EqualFold(e, c.Callsign) })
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
	// MaxVerify caller checks (DNS lookups and app checks) at a time (4).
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
	Node string         // the calling number (the caller's node); empty for an app
	Name string         // the calling name, sanitized; often empty (never an app's token)
	Addr netip.AddrPort // where the call came from
	// App is a phone app or the Web Transceiver (user allstar-public).
	App bool
	// Callsign is the app caller's callsign, as AllStarLink confirmed it
	// (empty until then).
	Callsign string
	// Linked: when it called, we had a link up to this node already, one we
	// placed (ServerConfig.Linked). Such a call only tests whether we can
	// be reached; it never becomes the link, even if ours ends meanwhile.
	Linked bool
}

// String names the caller for logs and messages: the node number, or
// "app" and the callsign.
func (c Caller) String() string {
	switch {
	case !c.App:
		return c.Node
	case c.Callsign != "":
		return "app " + c.Callsign
	}
	return "app"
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
	// Linked reports whether we have a link up to node that we placed; it
	// sets Caller.Linked. Nil: never.
	Linked func(node string) bool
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
	// Apps accepts phone apps and the Web Transceiver (user
	// allstar-public), each confirmed with AllStarLink's server.
	Apps bool
	// AppCheckURL is where app callers are confirmed
	// (DefaultAppCheckURL); the token and callsign are its query.
	AppCheckURL string
	// HTTPClient makes the app check (default: a plain client).
	HTTPClient *http.Client
	// AuthTimeout bounds an app caller's answer to the password
	// challenge (DefaultAuthTimeout).
	AuthTimeout time.Duration
	// TokenTTL is the call token's validity (DefaultTokenTTL).
	TokenTTL time.Duration
	// VerifyTimeout bounds Resolve and the app check
	// (DefaultVerifyTimeout).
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
	Pokes       uint64 // POKEs answered
	AuthReqs    uint64 // app password challenges sent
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
	pending   map[peerKey]*setup // calls past the token, not yet answered or refused
	auths     map[uint16]*setup  // app calls by our call number, from the AUTHREQ on
	buckets   map[netip.Addr]*bucket
	global    bucket
	stats     ServerStats
	verifying int
	noted     map[string]time.Time // when note last logged each message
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
	if cfg.AuthTimeout <= 0 {
		cfg.AuthTimeout = DefaultAuthTimeout
	}
	if cfg.AppCheckURL == "" {
		cfg.AppCheckURL = DefaultAppCheckURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{}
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
		calls: map[uint16]*Call{}, byPeer: map[peerKey]*Call{}, pending: map[peerKey]*setup{}, auths: map[uint16]*setup{},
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
		s.note("ignored a datagram that is not IAX2", "from", from, "bytes", len(b))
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
		} else if st := s.auths[full.DstCall]; st != nil && st.key == (peerKey{from, full.SrcCall}) {
			s.mu.Unlock()
			s.handleAuth(st, full)
			return
		}
	case full.Type == TypeIAX && full.Subclass == CmdNew:
		k := peerKey{from, full.SrcCall}
		if s.byPeer[k] != nil {
			// A retransmitted NEW of an answered call.
			s.mu.Unlock()
			return
		}
		if st := s.pending[k]; st != nil {
			// A retransmitted NEW of a call being set up. An app caller
			// that lost our AUTHREQ gets it again, never larger than the
			// NEW.
			var again []byte
			if st.authReq != nil && !st.checking && len(st.authReq) <= len(b) {
				again = st.authReq
			}
			s.mu.Unlock()
			if again != nil {
				_, _ = s.w.WriteToUDPAddrPort(again, from)
			}
			return
		}
		s.mu.Unlock()
		s.handleNew(full, from, now)
		return
	case full.Type == TypeIAX && full.Subclass == CmdPoke:
		s.mu.Unlock()
		s.handlePoke(full, from, now)
		return
	}
	if c == nil {
		s.stats.Unknown++
		s.mu.Unlock()
		if full != nil && full.DstCall == 0 {
			s.note("ignored a frame for no call", "from", from, "type", full.Type, "subclass", full.Subclass)
		}
		return
	}
	s.mu.Unlock()
	c.deliver(inbound{full: full, mini: mini, at: now})
}

// noteEvery is how often note logs the same message.
const noteEvery = 5 * time.Second

// note logs what reached the port and became no call, so that the log shows
// whether a far node's test got here. Anyone can send such datagrams, so
// each message is logged at most once every noteEvery.
func (s *Server) note(msg string, args ...any) {
	now := s.cfg.Clock.Now()
	s.mu.Lock()
	last, seen := s.noted[msg]
	if seen && now.Sub(last) < noteEvery {
		s.mu.Unlock()
		return
	}
	if s.noted == nil {
		s.noted = map[string]time.Time{}
	}
	s.noted[msg] = now
	s.mu.Unlock()
	s.log.Info("iax2: "+msg, args...)
}

// handlePoke answers a POKE ("are you there?") with a PONG, as Asterisk
// does: no call, no state, and a reply no larger than the POKE. It counts
// against the rate limits of NEW.
func (s *Server) handlePoke(f *FullFrame, from netip.AddrPort, now time.Time) {
	if !s.allow(from.Addr(), now) {
		s.count(func(st *ServerStats) { st.RateLimited++ })
		return
	}
	s.count(func(st *ServerStats) { st.Pokes++ })
	s.apathetic(f, from, CmdPong, nil)
	s.note("answered a POKE", "from", from)
}

// setup is an incoming call past the call token, until it is answered or
// refused.
type setup struct {
	key    peerKey
	caller Caller
	// last is the caller's latest setup frame (the NEW, then an app's
	// AUTHREP), without its data: replies answer it.
	last *FullFrame
	// opus: the caller offers Opus, and so do we.
	opus bool

	// App calls only.
	token     string      // the calling name AllStarLink confirms; never logged
	local     uint16      // our call number, from the AUTHREQ on (0 before)
	challenge string      // the MD5 challenge sent
	authReq   []byte      // the AUTHREQ datagram, resent on a retransmitted NEW
	checking  bool        // the AUTHREP arrived: AllStarLink is being asked
	timer     *time.Timer // the password challenge's timeout
}

// handleNew runs the checks of a NEW that belongs to no call: rate limits,
// call token, the call's elements and the policy, then starts the caller
// check (or, for an app, the password challenge). Until the call token is
// valid nothing but a CALLTOKEN challenge is ever sent, and that is smaller
// than the NEW.
func (s *Server) handleNew(f *FullFrame, from netip.AddrPort, now time.Time) {
	if f.SrcCall == 0 {
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	if !s.allow(from.Addr(), now) {
		s.count(func(st *ServerStats) { st.RateLimited++ })
		s.note("ignored a call over the rate limit", "from", from)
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
		s.note("ignored a call without call token support", "from", from)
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
	nf := *f
	nf.Data = nil
	st := &setup{key: peerKey{from, f.SrcCall}, last: &nf,
		caller: Caller{Node: ies.String(IECallingNumber), Name: cleanName(ies.String(IECallingName)), Addr: from}}
	user := ies.String(IEUsername)
	if user == AppUsername {
		s.newApp(f, ies, st)
		return
	}
	if !validNode(st.caller.Node) {
		s.refuse(st, "calling number is not a node number", false, false)
		return
	}
	if user != DefaultUsername {
		s.refuse(st, fmt.Sprintf("user %q is not %q", cleanName(user), DefaultUsername), false, true)
		return
	}
	if called := ies.String(IECalledNumber); called != s.cfg.LocalNode {
		s.refuse(st, fmt.Sprintf("called number %q is not this node", cleanName(called)), false, true)
		return
	}
	st.opus = s.cfg.Call.Opus && offers(ies, FormatOpus)
	if !st.opus && !offersULaw(ies) {
		s.refuse(st, "caller does not offer ulaw", false, true)
		return
	}
	st.caller.Linked = s.cfg.Linked != nil && s.cfg.Linked(st.caller.Node)
	if ok, rule := s.cfg.Policy.Check(st.caller); !ok {
		s.refuse(st, rule, false, true)
		return
	}
	if err := s.admit(st.caller); err != nil {
		s.refuse(st, err.Error(), errors.Is(err, ErrBusy), true)
		return
	}
	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		return
	case len(s.calls) > 0 || len(s.pending) > 0:
		s.mu.Unlock()
		s.refuse(st, "another incoming link is up or being set up", true, true)
		return
	case s.verifying >= s.cfg.Limits.MaxVerify:
		s.stats.RateLimited++
		s.mu.Unlock()
		return
	}
	s.pending[st.key] = st
	s.verifying++
	s.wg.Add(1)
	s.mu.Unlock()
	go s.verify(st)
}

// newApp checks the NEW of a phone app or the Web Transceiver and answers
// it with the MD5 password challenge (AUTHREQ), as Asterisk does for the
// stock allstar-public user. The calling number is the node the app joins
// (ours) and the calling name its token.
func (s *Server) newApp(f *FullFrame, ies IEs, st *setup) {
	num := st.caller.Node
	st.caller.App, st.caller.Node, st.caller.Name = true, "", ""
	if !s.cfg.Apps {
		s.refuse(st, "phone apps are not allowed", false, true)
		return
	}
	if num != s.cfg.LocalNode {
		s.refuse(st, fmt.Sprintf("app call for node %q, not this node", cleanName(num)), false, true)
		return
	}
	st.opus = s.cfg.Call.Opus && offers(ies, FormatOpus)
	if !st.opus && !offersULaw(ies) {
		s.refuse(st, "caller does not offer ulaw", false, true)
		return
	}
	st.token = ies.String(IECallingName)
	if reason := checkAppToken(st.token); reason != "" {
		s.refuse(st, reason, false, true)
		return
	}
	if err := s.admit(st.caller); err != nil {
		s.refuse(st, err.Error(), errors.Is(err, ErrBusy), true)
		return
	}
	st.challenge = newChallenge()
	var rq IEs
	rq.AddU16(IEAuthMethods, AuthMD5)
	rq.AddString(IEChallenge, st.challenge)
	rq.AddString(IEUsername, AppUsername)
	data, _ := rq.Encode()
	if len(data) > len(f.Data) {
		// Never send more than was received (a NEW with a token is far
		// larger, so this does not happen with a real app).
		s.count(func(st *ServerStats) { st.Malformed++ })
		return
	}
	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		return
	case len(s.calls) > 0 || len(s.pending) > 0:
		s.mu.Unlock()
		s.refuse(st, "another incoming link is up or being set up", true, true)
		return
	}
	st.local = s.newCallNo()
	r := FullFrame{SrcCall: st.local, DstCall: f.SrcCall, TS: f.TS, OSeq: 0, ISeq: f.OSeq + 1,
		Type: TypeIAX, Subclass: CmdAuthReq, Data: data}
	st.authReq, _ = r.Append(nil)
	s.pending[st.key] = st
	s.auths[st.local] = st
	s.stats.AuthReqs++
	st.timer = time.AfterFunc(s.cfg.AuthTimeout, func() { s.authExpired(st) })
	s.mu.Unlock()
	_, _ = s.w.WriteToUDPAddrPort(st.authReq, st.caller.Addr)
}

// handleAuth takes a frame an app caller sent to the call number of our
// AUTHREQ: its AUTHREP (the password answer) or its HANGUP. The ACK of our
// AUTHREQ and anything else is ignored.
func (s *Server) handleAuth(st *setup, f *FullFrame) {
	if f.Type != TypeIAX || (f.Subclass != CmdAuthRep && f.Subclass != CmdHangup) {
		return
	}
	s.mu.Lock()
	if s.closed || s.pending[st.key] != st {
		s.mu.Unlock()
		return
	}
	if f.Subclass == CmdHangup {
		// The caller gave up; a running check finds the call gone.
		s.forget(st)
		s.mu.Unlock()
		return
	}
	if st.checking {
		// A retransmitted AUTHREP: our ACK was lost.
		s.mu.Unlock()
		s.reply(f, st.caller.Addr, st.local, 1, CmdAck, nil)
		return
	}
	st.checking = true
	st.timer.Stop()
	nf := *f
	nf.Data = nil
	st.last = &nf
	s.mu.Unlock()
	// Acknowledge at once: the AllStarLink check takes a while.
	s.reply(f, st.caller.Addr, st.local, 1, CmdAck, nil)

	ies, err := ParseIEs(f.Data)
	got := ""
	if err == nil {
		// Asterisk compares without regard to case.
		got = strings.ToLower(ies.String(IEMD5Result))
	}
	want := MD5Response(st.challenge, AppSecret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		s.mu.Lock()
		s.forget(st)
		s.mu.Unlock()
		s.refuse(st, "bad app password", false, true)
		return
	}
	s.mu.Lock()
	switch {
	case s.closed:
		s.forget(st)
		s.mu.Unlock()
		return
	case s.verifying >= s.cfg.Limits.MaxVerify:
		s.forget(st)
		s.stats.RateLimited++
		s.mu.Unlock()
		s.refuse(st, "too many caller checks at once", true, true)
		return
	}
	s.verifying++
	s.wg.Add(1)
	s.mu.Unlock()
	go s.verify(st)
}

// authExpired refuses an app caller that did not answer the password
// challenge in time.
func (s *Server) authExpired(st *setup) {
	s.mu.Lock()
	if s.closed || s.pending[st.key] != st || st.checking {
		s.mu.Unlock()
		return
	}
	s.forget(st)
	s.mu.Unlock()
	s.refuse(st, "no answer to the app password challenge", false, true)
}

// forget drops a call being set up from the tables and reports whether it
// was still there (not given up or refused). Called with mu.
func (s *Server) forget(st *setup) bool {
	live := s.pending[st.key] == st
	if live {
		delete(s.pending, st.key)
	}
	if st.local != 0 && s.auths[st.local] == st {
		delete(s.auths, st.local)
	}
	if st.timer != nil {
		st.timer.Stop()
	}
	return live
}

// newCallNo picks a free call number of ours. Called with mu.
func (s *Server) newCallNo() uint16 {
	for {
		n := uint16(1 + mrand.IntN(callNoMask))
		if n != 1 && s.calls[n] == nil && s.auths[n] == nil {
			return n
		}
	}
}

// newChallenge returns an MD5 challenge as Asterisk makes one: a random
// decimal number (here always 9 or 10 digits).
func newChallenge() string {
	n, err := rand.Int(rand.Reader, big.NewInt(math.MaxInt32-1e8+1))
	if err != nil {
		panic(err) // crypto/rand never fails on supported systems
	}
	return strconv.FormatInt(n.Int64()+1e8, 10)
}

// checkAppToken checks the token an app sends as its calling name: present,
// at most maxAppToken bytes, printable ASCII without spaces. It returns the
// refusal reason, or "". The reason never contains the token.
func checkAppToken(tok string) string {
	switch {
	case tok == "":
		return "app sent no token"
	case len(tok) > maxAppToken:
		return "app token too long"
	}
	for i := 0; i < len(tok); i++ {
		if c := tok[i]; c <= ' ' || c >= 0x7f {
			return "app token has characters that are not allowed"
		}
	}
	return ""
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

// verify runs the caller check (for an app, the AllStarLink confirmation
// and then the policy, which needs the callsign), then admits the call.
func (s *Server) verify(st *setup) {
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(s.ctx, s.cfg.VerifyTimeout)
	var reason string
	var sameNet, canceled bool
	if st.caller.App {
		reason, canceled = s.confirmApp(ctx, st)
		if reason == "" && !canceled {
			if ok, rule := s.cfg.Policy.Check(st.caller); !ok {
				reason = rule
			}
		}
	} else {
		reason, sameNet, canceled = s.checkCaller(ctx, st.caller)
	}
	cancel()
	if canceled {
		s.done(st)
		return
	}
	if reason == "" {
		if aerr := s.admit(st.caller); aerr != nil {
			if s.done(st) {
				s.refuse(st, aerr.Error(), errors.Is(aerr, ErrBusy), true)
			}
			return
		}
	} else {
		if s.done(st) {
			s.refuse(st, reason, false, true)
		}
		return
	}
	c := s.accept(st)
	if c == nil {
		return
	}
	switch {
	case st.caller.App:
		s.log.Info("iax2: accepted incoming app connection", "callsign", st.caller.Callsign, "from", st.caller.Addr)
	case sameNet:
		s.log.Info("iax2: accepted incoming link from the same network", "node", st.caller.Node, "from", st.caller.Addr)
	default:
		s.log.Info("iax2: accepted incoming link", "node", st.caller.Node, "from", st.caller.Addr)
	}
	if s.cfg.OnCall == nil {
		go func() { _ = c.Hangup() }()
		return
	}
	go s.cfg.OnCall(c)
}

// done ends a caller check that does not accept the call and reports
// whether the call was still being set up (the caller did not give up).
func (s *Server) done(st *setup) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verifying--
	return s.forget(st)
}

// errNotConfirmed is the refusal of an app caller AllStarLink did not
// confirm.
var errNotConfirmed = errors.New("AllStarLink did not confirm the app caller")

// confirmApp asks AllStarLink's server to confirm an app caller's token,
// as the stock allstar-public dialplan does, and sets the caller's
// callsign. It returns the refusal reason, or "". A canceled server
// returns canceled = true.
func (s *Server) confirmApp(ctx context.Context, st *setup) (reason string, canceled bool) {
	cs, err := s.checkApp(ctx, st.token)
	if s.ctx.Err() != nil {
		return "", true
	}
	if err != nil {
		return err.Error(), false
	}
	st.caller.Callsign = cs
	return "", false
}

// splitAppName splits an app's calling name like the node dialplan does
// (CUT(name,/,1) and CUT(name,/,2)): the token is the text before the first
// slash, the callsign the text between the first and second slash, in upper
// case. A legacy token has no slash, so its callsign is empty.
func splitAppName(name string) (token, callsign string) {
	parts := strings.SplitN(name, "/", 3)
	token = parts[0]
	if len(parts) > 1 {
		callsign = strings.ToUpper(parts[1])
	}
	return token, callsign
}

// checkApp makes the HTTPS request of the app check and returns the
// confirmed callsign. name is the app's calling name ("TOKEN/CALLSIGN" or a
// legacy token). Its errors never contain the token (or the URL that
// carries it).
func (s *Server) checkApp(ctx context.Context, name string) (string, error) {
	token, callsign := splitAppName(name)
	if token == "" {
		return "", errNotConfirmed
	}
	q := url.Values{"t": {token}, "u": {callsign}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.AppCheckURL+"?"+q, nil)
	if err != nil {
		return "", errors.New("app check failed: bad check URL")
	}
	req.Header.Set("User-Agent", useragent.String())
	resp, err := s.cfg.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("app check failed: %v", stripURL(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("app check failed: HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAppAnswer))
	if err != nil {
		return "", fmt.Errorf("app check failed: %v", stripURL(err))
	}
	confirmed, err := parseAppAnswer(string(body))
	if err != nil {
		return "", err
	}
	// The callsign the app gave must be the confirmed one; an app that
	// gave none (a legacy token) takes the confirmed one.
	if callsign != "" && callsign != confirmed {
		return "", errNotConfirmed
	}
	return confirmed, nil
}

// stripURL drops the URL (with the token in it) from an HTTP client error.
func stripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// parseAppAnswer reads AllStarLink's answer: "OHYES" followed by the
// caller's callsign confirms it; anything else does not.
func parseAppAnswer(body string) (string, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(body), "OHYES")
	if !ok {
		return "", errNotConfirmed
	}
	cs := strings.ToUpper(strings.TrimSpace(rest))
	if !validCallsign(cs) {
		return "", errNotConfirmed
	}
	return cs, nil
}

// validCallsign reports whether s (upper case) looks like a callsign:
// 3 to 12 letters, digits and slashes.
func validCallsign(s string) bool {
	if len(s) < 3 || len(s) > 12 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/') {
			return false
		}
	}
	return true
}

// accept creates the call and starts it: its loop sends ACCEPT, ANSWER and
// !NEWKEY1!. An app call keeps the call number of our AUTHREQ, which took
// our first sequence number.
func (s *Server) accept(st *setup) *Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.forget(st)
	s.verifying--
	if s.closed || !live {
		return nil
	}
	local, oseq := st.local, uint8(1)
	if local == 0 {
		local, oseq = s.newCallNo(), 0
	}
	caller := st.caller
	cfg := s.cfg.Call
	cfg.LocalNode = s.cfg.LocalNode
	cfg.RemoteNode = caller.Node
	name := caller.Name
	if caller.App {
		cfg.RemoteNode, name = caller.Callsign, caller.Callsign
	}
	cfg.Addr = caller.Addr
	cfg.setDefaults()
	c := &Call{
		log:        cfg.Logger.With("iax2", cfg.RemoteNode),
		dbg:        cfg.Logger.Enabled(context.Background(), slog.LevelDebug),
		cfg:        cfg,
		clock:      cfg.Clock,
		out:        &serverConn{s: s, local: local, peer: st.key},
		local:      s.addr,
		peer:       caller.Addr,
		localCall:  local,
		incoming:   true,
		newFrame:   st.last,
		firstOSeq:  oseq,
		caller:     caller,
		remoteName: name,
		inbound:    make(chan inbound, 256),
		cmds:       make(chan command, 16),
		recv:       make(chan audio.Sound, recvQueue),
		acceptOpus: st.opus,
		events:     make(chan Event, eventQueue),
		answered:   make(chan struct{}),
		done:       make(chan struct{}),
	}
	c.s.init(c)
	s.calls[local] = c
	s.byPeer[st.key] = c
	s.stats.Accepted++
	go c.loop(c.clock.NewTicker(tickInterval))
	return c
}

// refuse answers a call being set up with REJECT: plain (no reason) for a
// refusal, with a busy cause for busy. report passes it to OnRefuse. Before
// an AUTHREQ the reply is apathetic; after it, it comes from the AUTHREQ's
// call number.
func (s *Server) refuse(st *setup, reason string, busy, report bool) {
	var ies IEs
	if busy {
		ies.AddString(IECause, "Busy")
		ies.AddU8(IECauseCode, 17) // user busy
		s.count(func(st *ServerStats) { st.Busy++ })
	} else {
		s.count(func(st *ServerStats) { st.Refused++ })
	}
	data, _ := ies.Encode()
	if st.local == 0 {
		s.apathetic(st.last, st.caller.Addr, CmdReject, data)
	} else {
		s.reply(st.last, st.caller.Addr, st.local, 1, CmdReject, data)
	}
	verb := "refused"
	if busy {
		verb = "answered busy to"
	}
	s.log.Info("iax2: "+verb+" incoming link", "caller", st.caller.String(), "from", st.caller.Addr, "rule", reason)
	if report && s.cfg.OnRefuse != nil {
		s.cfg.OnRefuse(Refusal{Caller: st.caller, Reason: reason, Busy: busy, At: s.cfg.Clock.Now()})
	}
}

// apathetic sends a reply that belongs to no call, as Asterisk's
// send_apathetic_reply does: source call 1, the caller's call number and
// timestamp.
func (s *Server) apathetic(f *FullFrame, to netip.AddrPort, sc uint32, data []byte) {
	s.reply(f, to, 1, 0, sc, data)
}

// reply answers the caller's frame f from our call number src with our
// sequence number oseq, echoing f's timestamp.
func (s *Server) reply(f *FullFrame, to netip.AddrPort, src uint16, oseq uint8, sc uint32, data []byte) {
	r := FullFrame{
		SrcCall: src, DstCall: f.SrcCall, TS: f.TS, OSeq: oseq, ISeq: f.OSeq + 1,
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

// answerIncoming starts an accepted incoming call: ACCEPT with the codec, then
// ANSWER and the !NEWKEY1! keying handshake, as app_rpt's answering side
// does.
func (s *session) answerIncoming() {
	c := s.c
	f := c.newFrame
	now := c.clock.Now()
	s.peerCall = f.SrcCall
	s.oseq = c.firstOSeq
	s.iseq = f.OSeq + 1
	s.lastRx = now
	var ies IEs
	if c.acceptOpus && s.useOpus() {
		ies.AddU32(IEFormat, 0) // it has no 32-bit value, as Asterisk says it
		ies.AddFormat2(IEFormat2, FormatOpus)
	} else {
		ies.AddU32(IEFormat, FormatULaw)
		ies.AddFormat2(IEFormat2, uint64(FormatULaw))
	}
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
// or format element at all is taken as ulaw, what every app_rpt link has.
func offersULaw(ies IEs) bool {
	c2, _ := ies.Get(IECapability2)
	_, c := ies.U32(IECapability)
	_, f := ies.Format()
	return offers(ies, uint64(FormatULaw)) || len(c2) != 9 && !c && !f
}

// offers reports whether a NEW offers format, as a capability or as the
// format it asks for.
func offers(ies IEs, format uint64) bool {
	if b, ok := ies.Get(IECapability2); ok && len(b) == 9 && binary.BigEndian.Uint64(b[1:])&format != 0 {
		return true
	}
	if v, ok := ies.U32(IECapability); ok && uint64(v)&format != 0 {
		return true
	}
	v, ok := ies.Format()
	return ok && v&format != 0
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
