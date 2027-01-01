// SPDX-License-Identifier: GPL-3.0-or-later

// Package dstar is the D-Star network (ctl.ModeDStar): a client of a D-Star
// reflector over UDP, DExtra (XRF and XLX reflectors, port 30001), DCS
// (port 30051) or DPlus (REF reflectors, port 20001). Packet layouts are in
// package internal/dv/dstar.
//
// The network carries D-Star frames (network.CodecDStar) as they are; the
// mode codes them (internal/native/mode/dv). A link to an XRF reflector has been seen to work; the voice has not been checked against a real one.
//
// # Link state machine
//
//	idle        nothing tuned; login off
//	connecting  link request sent, waiting for the ACK; login pending.
//	            Resent with doubling backoff (ack_timeout_ms .. 15x)
//	linked      ACK received (or a keepalive or voice, which a reflector
//	            only sends to a linked client); login ok. A keepalive goes
//	            out every keepalive_ms (3 s)
//	refused     NAK received: login failed; nothing more until the next Tune
//	kicked      the reflector sent an unlink: login failed; no relink until
//	            the next Tune
//
// linked falls back to connecting when nothing has come from the reflector
// for timeout_ms (30 s). Tune and Unlink send the unlink packet first.
//
// # DPlus
//
// A REF link takes two steps: the connect packet, resent with the same
// backoff, and, once the reflector echoes it, the login (the node's
// callsign). Only the login's answer from the reflector, on the session's
// socket, links: "OKRW" links with transmit allowed, "OKRO" links receive
// only (nothing is sent but keepalives), "BUSY", "FAIL" or anything else
// refuses the link. A keepalive (3 bytes, every second unless keepalive_ms
// says otherwise) or voice never links on DPlus. When the watchdog falls
// back to connecting, the access is gone and the login starts again.
//
// The link names no module: the reflector may send every module's streams.
// A stream is taken only from a header whose RPT2 or RPT1 is the tuned
// module ("REF050 C"); frames of any other stream, and frames whose header
// was not seen, are dropped.
//
// Each Tune is a session with a UDP socket of its own, opened before the
// last one is closed: a packet from the reflector for an earlier session
// (a late ACK, NAK, unlink echo or voice for the module tuned away from)
// goes to that session's closed port and never reaches the new one.
//
// # RX
//
// A stream (one stream ID) is a call: CallHeader.Src is the MY callsign
// without what follows it ("N0ABC C" and "N0ABC/H" are N0ABC; the MY suffix
// is dropped too) and Room the reflector and module ("XRF757 A"). A
// DExtra stream starts at its header packet (or, with the header lost, at
// its first voice packet, with no callsign); every DCS packet carries the
// header. Frames that went missing are filled with silent frames (sync at
// the start of each superframe), so the radio stays in step. A call ends
// at the last-packet flag or after rx_timeout_ms of silence.
//
// # TX
//
// A transmission belongs to the link session it was keyed in
// (network.SessionTX): once a Tune or an Unlink ends that session, its
// frames go nowhere, and StartTXIn refuses to start it on the next link.
// Losing the link ends the session too: the reflector's unlink, the
// watchdog (even when the link comes back), a NAK or a refused DPlus
// login. A session is over from the moment its unlink is sent: StartTXIn
// refuses while the node waits for the reflector's reply, and a
// transmission in progress sends neither frames nor its end. Session
// numbers are unique in the process, so a Net built again never reuses
// one. TxReady (network.TxReady) tells before a key-up whether a
// transmission could start: a push-to-talk is refused while the link is
// not up with write access.
//
// The header is the caller's MY and suffix (the node callsign when the
// call has none), UR "CQCQCQ", RPT1 the node ("N0CALL B") and RPT2 the
// reflector module ("XRF757 A"). Nothing goes out on a link without write
// access (a DPlus "OKRO" login). Frames go out as they come, numbered 0 to
// 20 in their superframe (a frame with the sync pattern starts a new one),
// and the end packet closes the stream.
//
// # Options
//
//	node_module    the node's own module, default B
//	ack_timeout_ms first link retry delay, default 2000
//	keepalive_ms   keepalive interval, default 3000 (DPlus 1000)
//	timeout_ms     silence that means a dead reflector, default 30000
//	rx_timeout_ms  end a received call after this much silence, default 1500
//	disc_wait_ms   wait for the unlink reply, default 500
//	tick_ms        housekeeping interval, default 100 (tests)
//
// Identity.Callsign is the node callsign (required, at most 7 characters).
package dstar

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ambe2400"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
)

const (
	DefaultModule     = 'B'
	DefaultAckTimeout = 2 * time.Second
	DefaultKeepalive  = 3 * time.Second
	DPlusKeepalive    = time.Second
	DefaultTimeout    = 30 * time.Second
	DefaultRxTimeout  = 1500 * time.Millisecond
	DefaultDiscWait   = 500 * time.Millisecond
	DefaultTick       = 100 * time.Millisecond
	maxBackoffAcks    = 15
	streamSwitchIdle  = 200 * time.Millisecond
	headerRepeats     = 2
	dplusHeaders      = 5 // as ircDDBGateway sends it

	OptNodeModule   = "node_module"
	OptAckTimeoutMS = "ack_timeout_ms"
	OptKeepaliveMS  = "keepalive_ms"
	OptTimeoutMS    = "timeout_ms"
	OptRxTimeoutMS  = "rx_timeout_ms"
	OptDiscWaitMS   = "disc_wait_ms"
	OptTickMS       = "tick_ms"
)

func init() {
	network.Register(ctl.ModeDStar, func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
		return New(cfg, id)
	})
}

func optMS(cfg ctl.NetConfig, key string, def time.Duration) time.Duration {
	if v, err := strconv.Atoi(cfg.Options[key]); err == nil && v > 0 {
		return time.Duration(v) * time.Millisecond
	}
	return def
}

// NodeCallsign is the node's repeater callsign ("N0CALL B") from the
// identity callsign and the node_module option.
func NodeCallsign(callsign string, opts map[string]string) (string, error) {
	mod := byte(DefaultModule)
	if v := strings.ToUpper(strings.TrimSpace(opts[OptNodeModule])); v != "" {
		if len(v) != 1 || !proto.ValidModule(v[0]) {
			return "", fmt.Errorf("dstar: node_module %q is not A to Z", v)
		}
		mod = v[0]
	}
	return proto.RepeaterCallsign(callsign, mod)
}

type state int

const (
	stIdle state = iota
	stConnecting
	stLinked
	stRefused
	stKicked
)

type link struct {
	host string
	port int
	name string // shown in status: "XRF757 A"
	tgt  proto.Target
}

type rxCall struct {
	id     uint64
	stream uint16
	seq    uint32 // frames passed to the sink
	next   byte   // the superframe place expected next
	last   time.Time
	stale  bool // a frame was dropped as late or repeated since the last one passed on
}

type txCall struct {
	id     uint64
	stream uint16
	hdr    proto.Header
	pos    int    // place of the next frame in its superframe
	count  uint32 // frames sent (DCS)
}

// Net is the D-Star network.
type Net struct {
	enabled bool
	cfg     ctl.NetConfig
	self    string // "N0CALL B"
	base    string // "N0CALL"
	ackTO   time.Duration
	keep    time.Duration
	keepSet bool // keepalive_ms was given
	timeout time.Duration
	rxTO    time.Duration
	discTO  time.Duration
	tick    time.Duration

	mu         sync.Mutex
	sink       network.Sink
	running    bool         // Run is up: a session may open a socket
	conn       *net.UDPConn // the session's socket
	readers    sync.WaitGroup
	tgt        *link
	addr       *net.UDPAddr
	gen        uint64
	st         state
	login      ctl.LoginState
	detail     string
	heard      time.Time // last packet from the reflector
	polled     time.Time // last keepalive sent
	next       time.Time // next link or resolve attempt
	backoff    time.Duration
	tries      int
	rw         bool // linked with write access
	loginSent  bool // DPlus: the login went out in this attempt to link
	rx         *rxCall
	tx         *txCall
	nextID     uint64
	discAck    chan struct{} // set from the unlink to the session's end
	pend       []func()
	delivering bool
}

// New builds the network.
func New(cfg ctl.NetConfig, id ctl.Identity) (*Net, error) {
	self, err := NodeCallsign(id.Callsign, cfg.Options)
	if err != nil {
		return nil, err
	}
	return &Net{
		enabled: cfg.Enabled,
		cfg:     cfg,
		self:    self,
		base:    proto.Trim(self[:proto.CallsignLen-1]),
		ackTO:   optMS(cfg, OptAckTimeoutMS, DefaultAckTimeout),
		keep:    optMS(cfg, OptKeepaliveMS, DefaultKeepalive),
		keepSet: optMS(cfg, OptKeepaliveMS, 0) > 0,
		timeout: optMS(cfg, OptTimeoutMS, DefaultTimeout),
		rxTO:    optMS(cfg, OptRxTimeoutMS, DefaultRxTimeout),
		discTO:  optMS(cfg, OptDiscWaitMS, DefaultDiscWait),
		tick:    optMS(cfg, OptTickMS, DefaultTick),
		login:   ctl.LoginOff,
		gen:     network.NextSession(), // numbered process-wide, with NXDN's and P25's
	}, nil
}

func (n *Net) Mode() string         { return ctl.ModeDStar }
func (n *Net) Codec() network.Codec { return network.CodecDStar }

// Status reports the link.
func (n *Net) Status() ctl.NetStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	return ctl.NetStatus{Mode: ctl.ModeDStar, Available: true, Enabled: n.enabled, Login: n.login, Detail: n.detail}
}

// unlock releases mu and makes the queued sink calls in order, one
// delivering goroutine at a time (as in the M17 network).
func (n *Net) unlock() {
	if n.delivering {
		n.mu.Unlock()
		return
	}
	n.delivering = true
	for len(n.pend) > 0 {
		p := n.pend
		n.pend = nil
		n.mu.Unlock()
		for _, f := range p {
			f()
		}
		n.mu.Lock()
	}
	n.delivering = false
	n.mu.Unlock()
}

func (n *Net) setLogin(st ctl.LoginState, d string) {
	if st == n.login && d == n.detail {
		return
	}
	n.login, n.detail = st, d
	if s := n.sink; s != nil {
		n.pend = append(n.pend, func() { s.Login(st, d) })
	}
}

func (n *Net) send(b []byte) {
	if n.conn != nil && n.addr != nil {
		n.conn.WriteToUDP(b, n.addr) //nolint:errcheck // UDP; loss is handled by retry and the watchdog
	}
}

// Run keeps the link until ctx ends. The session's socket opens with the
// first link request.
func (n *Net) Run(ctx context.Context, s network.Sink) error {
	n.mu.Lock()
	n.sink, n.running = s, true
	if n.tgt == nil {
		n.setLogin(ctl.LoginOff, "")
	}
	n.next = time.Time{}
	n.unlock()

	t := time.NewTicker(n.tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			n.discAndWait(context.Background())
			n.mu.Lock()
			n.dropLink()
			n.closeConn()
			n.running = false
			n.setLogin(ctl.LoginOff, "")
			n.unlock()
			n.readers.Wait()
			return nil
		case now := <-t.C:
			n.housekeeping(ctx, now)
		}
	}
}

// openConn (mu held) opens the session's socket and its reader.
func (n *Net) openConn() error {
	c, err := net.ListenUDP("udp", &net.UDPAddr{})
	if err != nil {
		return err
	}
	n.conn = c
	n.readers.Add(1)
	go n.read(c)
	return nil
}

// closeConn (mu held) closes the session's socket; its reader ends.
func (n *Net) closeConn() {
	if n.conn != nil {
		n.conn.Close()
		n.conn = nil
	}
}

// read passes what comes on c to onPacket until c is closed.
func (n *Net) read(c *net.UDPConn) {
	defer n.readers.Done()
	buf := make([]byte, 2048)
	for {
		l, from, err := c.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		n.onPacket(c, from, buf[:l], time.Now())
	}
}

// resolveTarget reads the tune: Room is the reflector and module, Host and
// Port where it is (the port defaults to the protocol's).
func (n *Net) resolveTarget(t ctl.Target) (link, error) {
	var l link
	room := t.Room
	if room == "" {
		room = t.Name
	}
	tg, err := proto.ParseTarget(room)
	if err != nil {
		return l, err
	}
	l.tgt = tg
	l.host, l.port = t.Host, t.Port
	if l.host == "" {
		l.host = n.cfg.Address
	}
	if l.port <= 0 {
		l.port = tg.Proto.Port()
	}
	if l.host == "" {
		return l, errors.New("dstar: target has no host")
	}
	if l.port > 65535 {
		return l, errors.New("dstar: bad port")
	}
	l.name = tg.String()
	return l, nil
}

func resolve(ctx context.Context, host string, port int) (*net.UDPAddr, error) {
	if ip := net.ParseIP(host); ip != nil {
		return &net.UDPAddr{IP: ip, Port: port}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if ip.IP.To4() != nil {
			return &net.UDPAddr{IP: ip.IP, Port: port}, nil
		}
	}
	if len(ips) == 0 {
		return nil, errors.New("no address")
	}
	return &net.UDPAddr{IP: ips[0].IP, Port: port}, nil
}

// dropLink (mu held) forgets the link without telling the reflector. The
// caller closes the session's socket.
func (n *Net) dropLink() {
	n.endRX()
	n.tx = nil
	n.rw, n.loginSent = false, false
	n.tgt, n.addr, n.st = nil, nil, stIdle
	n.discAck = nil
	n.endSession()
}

// endSession (mu held) ends the link session: a transmission keyed in it
// goes nowhere from now on (StartTXIn, the mode's and the browser's
// session checks), even when the link comes back. A Tune, an Unlink and the
// end of Run end it, and so does losing the link: the reflector's unlink,
// the watchdog, a refused link or login.
func (n *Net) endSession() { n.gen = network.NextSession() }

func (n *Net) linkPacket() []byte {
	switch n.tgt.tgt.Proto {
	case proto.DCS:
		return proto.DCSLink(n.self, n.tgt.tgt)
	case proto.DPlus:
		return proto.DPlusConnect()
	}
	return proto.DExtraLink(n.self, n.tgt.tgt)
}

func (n *Net) pollPacket() []byte {
	switch n.tgt.tgt.Proto {
	case proto.DCS:
		return proto.DCSPoll(n.self, n.tgt.tgt)
	case proto.DPlus:
		return proto.DPlusPoll()
	}
	return proto.DExtraPoll(n.self)
}

// keepalive (mu held) is the keepalive interval of the tuned protocol.
func (n *Net) keepalive() time.Duration {
	if !n.keepSet && n.isDPlus() {
		return DPlusKeepalive
	}
	return n.keep
}

// discAndWait sends the unlink when a link is up or being set up and waits
// up to disc_wait_ms for the reflector's reply. It does not change the state;
// the caller drops the link next, and until then anything the reflector
// sends to drop it answers the unlink.
func (n *Net) discAndWait(ctx context.Context) {
	n.mu.Lock()
	if n.addr == nil || n.conn == nil || n.tgt == nil || (n.st != stLinked && n.st != stConnecting) {
		n.mu.Unlock()
		return
	}
	ch := make(chan struct{}, 1)
	n.discAck = ch
	switch n.tgt.tgt.Proto {
	case proto.DPlus:
		n.send(proto.DPlusUnlink())
	case proto.DCS:
		n.send(proto.DCSUnlink(n.self, n.tgt.tgt))
		n.send(proto.DExtraUnlink(n.self)) // xlxd takes this form for DCS too
	default:
		n.send(proto.DExtraUnlink(n.self))
	}
	n.mu.Unlock()
	t := time.NewTimer(n.discTO)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
}

// Tune links to t, unlinking first. The new session's socket opens before
// the old one closes, so it cannot get the old one's port.
func (n *Net) Tune(ctx context.Context, t ctl.Target) error {
	l, err := n.resolveTarget(t)
	if err != nil {
		return err
	}
	n.discAndWait(ctx)
	now := time.Now()
	n.mu.Lock()
	old := n.conn
	n.conn = nil
	n.dropLink()
	if n.running {
		n.openConn() //nolint:errcheck // housekeeping tries again and reports it
	}
	if old != nil {
		old.Close()
	}
	n.tgt = &l
	n.st = stConnecting
	n.backoff, n.tries, n.next = n.ackTO, 0, now
	n.heard = now
	n.setLogin(ctl.LoginPending, "linking to "+l.name)
	n.unlock()
	n.housekeeping(ctx, now)
	return nil
}

// Unlink sends the unlink, waits briefly for the reply and drops the link.
func (n *Net) Unlink(ctx context.Context) error {
	n.discAndWait(ctx)
	n.mu.Lock()
	n.dropLink()
	n.closeConn()
	n.setLogin(ctl.LoginOff, "")
	n.unlock()
	return nil
}

func (n *Net) housekeeping(ctx context.Context, now time.Time) {
	n.mu.Lock()
	if n.rx != nil && now.Sub(n.rx.last) > n.rxTO {
		n.endRX()
	}
	if n.tgt == nil || (n.st != stConnecting && n.st != stLinked) || n.discAck != nil {
		n.unlock()
		return
	}
	if n.st == stLinked {
		if now.Sub(n.heard) <= n.timeout {
			if now.Sub(n.polled) >= n.keepalive() {
				n.polled = now
				n.send(n.pollPacket())
			}
			n.unlock()
			return
		}
		// watchdog: the reflector is gone, link again (a DPlus link logs
		// in again)
		n.st = stConnecting
		n.rw, n.loginSent = false, false
		n.endRX()
		n.tx = nil
		n.endSession()
		n.tries = 1
		n.backoff, n.next = n.ackTO, now
	}
	if now.Before(n.next) {
		n.unlock()
		return
	}
	if n.addr == nil {
		l, gen := *n.tgt, n.gen
		n.unlock()
		a, err := resolve(ctx, l.host, l.port)
		n.mu.Lock()
		if gen != n.gen {
			n.unlock()
			return
		}
		if err != nil {
			n.setLogin(ctl.LoginFailed, "cannot resolve "+l.host)
			n.retryLater(now)
			n.unlock()
			return
		}
		n.addr = a
	}
	if n.conn == nil && n.running {
		if err := n.openConn(); err != nil {
			n.setLogin(ctl.LoginFailed, "cannot open a socket: "+err.Error())
			n.retryLater(now)
			n.unlock()
			return
		}
	}
	n.send(n.linkPacket())
	if n.tries > 0 {
		n.setLogin(ctl.LoginPending, ctl.DetailNoReply+n.tgt.name+", retrying")
	} else {
		n.setLogin(ctl.LoginPending, "linking to "+n.tgt.name)
	}
	n.tries++
	n.retryLater(now)
	n.unlock()
}

func (n *Net) retryLater(now time.Time) {
	n.next = now.Add(n.backoff)
	n.backoff *= 2
	if m := n.ackTO * maxBackoffAcks; n.backoff > m {
		n.backoff = m
	}
}

func sameAddr(a, b *net.UDPAddr) bool {
	return a != nil && b != nil && a.Port == b.Port && a.IP.Equal(b.IP)
}

// onPacket takes a packet that came on socket c. Only the current
// session's socket counts: what comes on an earlier one is for a link
// tuned away from.
func (n *Net) onPacket(c *net.UDPConn, from *net.UDPAddr, p []byte, now time.Time) {
	n.mu.Lock()
	defer n.unlock()
	if c != n.conn || !sameAddr(from, n.addr) || n.tgt == nil {
		return
	}
	if n.isDPlus() {
		n.onDPlus(p, now)
		return
	}
	dcs := n.tgt.tgt.Proto == proto.DCS
	var v proto.Voice
	var voice bool
	if dcs {
		v, voice = proto.ParseDCS(p)
	} else {
		v, voice = proto.ParseDSVT(p)
	}
	switch {
	case voice:
		// only a linked client gets voice: a lost ACK does not matter
		if n.st == stConnecting {
			n.setLinked(now)
		}
		if n.st == stLinked {
			n.heard = now
			n.onVoice(v, now)
		}
		return
	case proto.LinkReply(p) != proto.NoReply:
		n.onLinkReply(p, now)
		return
	case proto.UnlinkFor(p, n.self, n.tgt.tgt), dcs && proto.DCSDisconnectFor(p, n.self, n.tgt.tgt):
		n.onUnlink()
		return
	case len(p) == 11 && p[9] == ' ':
		return // an unlink that names another client: not for this one
	case len(p) == 11 && p[9] == n.tgt.tgt.Module && proto.For(p, n.self):
		// an older DExtra reflector answers a link with the request itself
		if n.st == stConnecting {
			n.setLinked(now)
		}
		return
	}
	// anything else (keepalives: 9 bytes on DExtra, 17 or 22 on DCS) means
	// the reflector has us
	if n.st == stConnecting && (len(p) == 9 || len(p) == 17 || len(p) == 22) {
		n.setLinked(now)
	}
	if n.st == stLinked {
		n.heard = now
	}
}

// onLinkReply (mu held) takes a 14-byte ACK or NAK. Only an answer to this
// node's request for the module being linked counts: one for a module
// tuned away from, or for another client, is late or not ours and is
// dropped. One with no module answers an unlink, never a link.
func (n *Net) onLinkReply(p []byte, now time.Time) {
	if !proto.For(p, n.self) {
		return
	}
	if p[9] == ' ' {
		n.unlinkAnswered()
		return
	}
	if p[9] != n.tgt.tgt.Module {
		return
	}
	switch r := proto.LinkReply(p); {
	case r == proto.ACK && n.st == stConnecting:
		n.setLinked(now)
	case r == proto.ACK && n.st == stLinked:
		n.heard = now
	case r == proto.NAK && n.st == stConnecting:
		n.st = stRefused
		n.tx = nil
		n.endSession()
		n.setLogin(ctl.LoginFailed, "refused by "+n.tgt.name+" (NAK)")
	}
}

// onUnlink (mu held) takes an unlink from the reflector: the answer to
// this node's own unlink while it waits for one, else the reflector
// dropping it. A late answer, after a retune, comes on the closed socket
// of the session it answers.
func (n *Net) onUnlink() {
	if n.discAck != nil {
		n.unlinkAnswered()
		return
	}
	if n.st == stLinked || n.st == stConnecting {
		n.endRX()
		n.tx = nil
		n.rw, n.loginSent = false, false
		n.st = stKicked
		n.endSession()
		n.setLogin(ctl.LoginFailed, "disconnected by "+n.tgt.name)
	}
}

// unlinkAnswered (mu held) ends discAndWait's wait; an answer that comes
// with no unlink sent has nothing to end.
func (n *Net) unlinkAnswered() {
	if n.discAck != nil {
		select {
		case n.discAck <- struct{}{}:
		default:
		}
	}
}

// setLinked (mu held) links with write access (DExtra, DCS).
func (n *Net) setLinked(now time.Time) { n.linkUp(now, true, "linked to "+n.tgt.name) }

func (n *Net) linkUp(now time.Time, rw bool, detail string) {
	n.st = stLinked
	n.rw = rw
	n.heard = now
	n.polled = now
	n.tries = 0
	n.backoff = n.ackTO
	n.send(n.pollPacket())
	n.setLogin(ctl.LoginOK, detail)
}

// ---- DPlus ----

// onDPlus (mu held) takes a packet from a REF reflector on the session's
// socket.
func (n *Net) onDPlus(p []byte, now time.Time) {
	if v, ok := proto.ParseDPlus(p); ok {
		// voice never links: only the login's answer does
		if n.st == stLinked {
			n.heard = now
			n.onDPlusVoice(v, now)
		}
		return
	}
	if r, ok := proto.DPlusLoginReply(p); ok {
		n.onDPlusLogin(r, now)
		return
	}
	switch {
	case proto.IsDPlusConnect(p):
		// the connect echoed: step two, the login
		if n.st == stConnecting && n.discAck == nil {
			n.loginSent = true
			n.send(proto.DPlusLogin(n.base))
			n.setLogin(ctl.LoginPending, "logging in to "+n.tgt.name+" as "+n.base)
		}
	case proto.IsDPlusUnlink(p):
		n.onUnlink()
	case proto.IsDPlusPoll(p):
		// a keepalive keeps a link up but never makes one
		if n.st == stLinked {
			n.heard = now
		}
	}
}

// onDPlusLogin (mu held) takes the answer to the login. Only an answer to
// a login sent in this attempt to link counts.
func (n *Net) onDPlusLogin(r string, now time.Time) {
	if n.st != stConnecting || !n.loginSent || n.discAck != nil {
		return
	}
	switch r {
	case proto.DPlusOKRW:
		n.linkUp(now, true, "linked to "+n.tgt.name+" (read/write)")
	case proto.DPlusOKRO:
		n.linkUp(now, false, "linked to "+n.tgt.name+" (receive only)")
	default:
		n.st = stRefused
		n.rw, n.loginSent = false, false
		n.tx = nil
		n.endSession()
		n.send(proto.DPlusUnlink())
		why := fmt.Sprintf("refused by %s (%s)", n.tgt.name, printable(r))
		switch r {
		case proto.DPlusBusy:
			why += ": the reflector is busy"
		case proto.DPlusFail:
			why += ": the reflector did not accept " + n.base + "; REF reflectors may need the callsign registered"
		}
		n.setLogin(ctl.LoginFailed, why)
	}
}

// printable is r with anything but printable ASCII shown as '?'.
func printable(r string) string {
	b := []byte(r)
	for i, c := range b {
		if c < 0x20 || c > 0x7E {
			b[i] = '?'
		}
	}
	return string(b)
}

// onDPlusVoice (mu held) takes a voice packet of a REF reflector, which
// may carry every module. A stream starts only at a header for the tuned
// module; any other packet counts only for the stream already taken.
func (n *Net) onDPlusVoice(v proto.Voice, now time.Time) {
	if v.HasHeader {
		want := n.tgt.tgt.Callsign()
		if proto.Trim(v.Header.RPT2) != want && proto.Trim(v.Header.RPT1) != want {
			return // another module
		}
	} else if n.rx == nil || n.rx.stream != v.Stream {
		return // a stream whose header was not taken
	}
	n.onVoice(v, now)
}

// ---- RX ----

func (n *Net) startRX(v proto.Voice, now time.Time) {
	n.endRX()
	n.nextID++
	n.rx = &rxCall{id: n.nextID, stream: v.Stream, last: now}
	h := network.CallHeader{Call: n.rx.id, Room: n.tgt.name}
	if v.HasHeader {
		h.Src = bareCall(v.Header.MY)
	}
	if sk := n.sink; sk != nil {
		n.pend = append(n.pend, func() { sk.Header(h) })
	}
}

// bareCall is the callsign of a received MY field without its suffix: a
// module letter or other text after a space ("N0ABC C"), or a part after "/"
// or "-" ("N0ABC/H"). A short part before "/" is a prefix of the callsign
// after it ("F/N0ABC") and stays.
func bareCall(my string) string {
	f := strings.FieldsFunc(my, func(r rune) bool { return r == ' ' || r == 0 })
	if len(f) == 0 {
		return ""
	}
	call := f[0]
	for {
		i := strings.LastIndexAny(call, "/-")
		if i <= 0 || i < len(call)-1-i {
			return call
		}
		call = call[:i]
	}
}

func (n *Net) endRX() {
	if n.rx == nil {
		return
	}
	id := n.rx.id
	n.rx = nil
	if s := n.sink; s != nil {
		n.pend = append(n.pend, func() { s.End(id) })
	}
}

// voiceOut hands on a frame that came in after lost others, or with fill a
// silent one in the place of a lost one.
func (n *Net) voiceOut(r *rxCall, f [proto.FrameLen]byte, lost int, fill bool) {
	if sk := n.sink; sk != nil {
		vf := network.VoiceFrame{Call: r.id, Seq: r.seq, Codec: network.CodecDStar, Data: f[:], Fill: fill}
		if !fill {
			vf.Pkt = &network.PacketInfo{Step: network.Step{Lost: lost, Stale: r.stale}, LostFrames: lost,
				BitErrs: ambe2400.BitErrors([ambe2400.FrameBytes]byte(f[:]))}
			r.stale = false
		}
		n.pend = append(n.pend, func() { sk.Voice(vf) })
	}
	r.seq++
}

func (n *Net) onVoice(v proto.Voice, now time.Time) {
	if v.HasHeader && v.Header.Data() {
		return // a data transmission: nothing to play
	}
	if n.rx != nil && n.rx.stream != v.Stream {
		if now.Sub(n.rx.last) < streamSwitchIdle {
			return
		}
		n.endRX()
	}
	if n.rx == nil {
		if v.Last {
			return
		}
		n.startRX(v, now)
	}
	r := n.rx
	r.last = now
	if !n.isDCS() && v.HasHeader {
		return // a DExtra or DPlus header packet carries no frame
	}
	if v.Seq >= proto.SuperFrame {
		return
	}
	gap := (int(v.Seq) - int(r.next) + proto.SuperFrame) % proto.SuperFrame
	if gap > proto.SuperFrame/2 {
		r.stale = true
		return // late or repeated
	}
	if v.Last {
		n.endRX()
		return
	}
	for i := 0; i < gap; i++ {
		n.voiceOut(r, proto.NullFrame(int(r.next)), 0, true)
		r.next = (r.next + 1) % proto.SuperFrame
	}
	f := v.Frame
	proto.SetSync(f[:], int(v.Seq))
	n.voiceOut(r, f, gap, false)
	r.next = (v.Seq + 1) % proto.SuperFrame
}

func (n *Net) isDCS() bool { return n.tgt != nil && n.tgt.tgt.Proto == proto.DCS }

func (n *Net) isDPlus() bool { return n.tgt != nil && n.tgt.tgt.Proto == proto.DPlus }

// writable (mu held) is true while the link allows sending voice: it is
// up, with write access, and not going: from the moment the unlink is sent
// (discAck) a transmission in progress sends neither frames nor its end.
func (n *Net) writable() bool { return n.st == stLinked && n.rw && n.discAck == nil }

// ---- TX ----

func newStreamID() uint16 {
	var b [2]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return uint16(time.Now().UnixNano()) | 1
		}
		if id := binary.BigEndian.Uint16(b[:]); id != 0 {
			return id
		}
	}
}

// Session is the link session (network.SessionTX): it changes with every
// Tune and Unlink, and when Run ends.
func (n *Net) Session() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.gen
}

// StartTXIn is StartTX for a transmission keyed in session
// (network.SessionTX): once that session has ended, or while it ends (its
// unlink is sent and the reply awaited), it sends nothing and returns
// network.ErrSessionEnded.
func (n *Net) StartTXIn(session uint64, h network.CallHeader) error {
	n.mu.Lock()
	defer n.unlock()
	if session != n.gen || n.discAck != nil {
		return network.ErrSessionEnded
	}
	return n.startTX(h)
}

// StartTX opens a transmission; the header packet goes out now (DExtra) or
// with every frame (DCS).
func (n *Net) StartTX(h network.CallHeader) error {
	n.mu.Lock()
	defer n.unlock()
	return n.startTX(h)
}

// startTX (mu held) is StartTX. Nothing starts while the node waits for
// the answer to its unlink: the link is going.
func (n *Net) startTX(h network.CallHeader) error {
	if n.st != stLinked || n.addr == nil || n.conn == nil || n.discAck != nil {
		return network.ErrNotLinked
	}
	if !n.rw {
		return ErrReceiveOnly
	}
	my := strings.ToUpper(strings.TrimSpace(h.Src))
	if my == "" || len(my) > proto.CallsignLen {
		my = n.base
	}
	t := &txCall{id: h.Call, stream: newStreamID(), hdr: proto.Header{
		RPT1: n.self, RPT2: n.tgt.tgt.Callsign(), UR: proto.CQ, MY: my, Suffix: h.Suffix,
	}}
	n.tx = t
	switch {
	case n.isDPlus():
		p := proto.DPlusHeader(t.stream, t.hdr)
		for i := 0; i < dplusHeaders; i++ {
			n.send(p)
		}
	case !n.isDCS():
		p := proto.DSVTHeader(t.stream, t.hdr)
		for i := 0; i < headerRepeats; i++ {
			n.send(p)
		}
	}
	return nil
}

var (
	_ network.SessionTX = (*Net)(nil)
	_ network.TxReady   = (*Net)(nil)
)

// ErrReceiveOnly: the reflector let the node in to listen only (a DPlus
// "OKRO" login).
var ErrReceiveOnly = network.ErrReceiveOnly

// Access is the access a DPlus login was given while its link is up,
// "read/write" or "receive only"; "" for any other link.
func (n *Net) Access() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.st != stLinked || !n.isDPlus():
		return ""
	case n.rw:
		return "read/write"
	}
	return "receive only"
}

// ReceiveOnly is true while the link is up without write access (a DPlus
// "OKRO" login): StartTX refuses with ErrReceiveOnly (network.ReceiveOnly).
func (n *Net) ReceiveOnly() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st == stLinked && !n.rw
}

// TxReady (network.TxReady) is nil while StartTX would take a transmission
// now: the link is up with write access and not going. ErrReceiveOnly on a
// receive-only link (a DPlus "OKRO" login), network.ErrNotLinked otherwise
// (nothing tuned, linking or logging in, refused, dropped by the
// reflector, or unlinking).
func (n *Net) TxReady() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.st != stLinked || n.addr == nil || n.conn == nil || n.discAck != nil:
		return network.ErrNotLinked
	case !n.rw:
		return ErrReceiveOnly
	}
	return nil
}

// WriteVoice sends one 12-byte D-Star frame.
func (n *Net) WriteVoice(f network.VoiceFrame) error {
	if f.Codec != network.CodecDStar || len(f.Data) != proto.FrameLen {
		return fmt.Errorf("dstar: voice frame is %d bytes of codec %d, want %d D-Star", len(f.Data), f.Codec, proto.FrameLen)
	}
	n.mu.Lock()
	defer n.unlock()
	t := n.tx
	if t == nil || t.id != f.Call || n.tgt == nil || !n.writable() {
		return nil
	}
	fr := append([]byte(nil), f.Data...)
	if proto.IsSync(fr) {
		t.pos = 0
	}
	proto.SetSync(fr, t.pos)
	seq := byte(t.pos % proto.SuperFrame)
	switch {
	case n.isDCS():
		n.send(proto.DCSVoice(t.hdr, t.stream, seq, fr, t.count))
	case n.isDPlus():
		n.send(proto.DPlusData(t.stream, seq, fr))
	default:
		n.send(proto.DSVTData(t.stream, seq, fr))
	}
	t.pos = (t.pos + 1) % proto.SuperFrame
	t.count++
	return nil
}

// EndTX closes the stream with the end packet.
func (n *Net) EndTX(call uint64) error {
	n.mu.Lock()
	defer n.unlock()
	t := n.tx
	if t == nil || t.id != call {
		return nil
	}
	n.tx = nil
	if n.tgt == nil || !n.writable() {
		return nil
	}
	seq := byte(t.pos % proto.SuperFrame)
	switch {
	case n.isDCS():
		n.send(proto.DCSLast(t.hdr, t.stream, seq, t.count))
	case n.isDPlus():
		n.send(proto.DPlusLast(t.stream, seq))
	default:
		n.send(proto.DSVTLast(t.stream, seq))
	}
	return nil
}

func (n *Net) String() string { return "dstar " + n.self }
