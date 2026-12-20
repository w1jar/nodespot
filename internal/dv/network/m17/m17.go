// SPDX-License-Identifier: GPL-3.0-or-later

// Package m17 is the M17 network (ctl.ModeM17): a client of an M17 reflector
// (mrefd, urfd style) over UDP, port 17000 by default. Packet layouts are in
// package internal/dv/m17; the reflector side was cross-checked against
// mrefd (see that package's documentation).
//
// # Link state machine
//
//	idle        nothing tuned; login off
//	connecting  CONN(callsign, module) sent, waiting for ACKN; login pending.
//	            Resent with doubling backoff (ack_timeout_ms .. 15x). After
//	            the first unanswered CONN the detail is "no reply from ...,
//	            retrying" (ctl.NotAnswering)
//	linked      ACKN received (or a PING, which a reflector only sends to a
//	            linked client); login ok
//	refused     NACK received: login failed "refused by <name> (NACK)";
//	            nothing is sent again until the next Tune
//	kicked      server-initiated 10-byte DISC: login failed "disconnected by
//	            <name>"; no reconnect until the next Tune
//
// linked falls back to connecting (with a fresh CONN) when neither a PING,
// a PONG, nor stream data has come from the reflector for timeout_ms (30 s).
// Every PING is answered with a PONG carrying the node callsign. Tune (a new
// module or reflector) sends DISC to the old link, waits briefly for its
// 4-byte acknowledgement, then starts connecting. Unlink and Run's shutdown
// do the same and end in idle.
//
// # RX
//
// "M17 " stream packets from the linked reflector are parsed with
// m17.UnmarshalStream. A CRC mismatch is counted (CRCErrors) and the packet
// is still used, because many senders write a zero CRC. Packets are grouped
// by StreamID; each carries two 8-byte Codec2 3200 frames, passed to the
// sink as network.CodecC2 frames. A call starts at the first packet of a
// stream (CallHeader.Src is the SRC callsign, Room the DST) and ends at the
// last-frame bit of FN or after rx_timeout_ms without packets. A packet whose
// frame number is the newest one's or up to 31 behind it is a duplicate or
// late and is dropped; one further back means the sender started counting
// again (urfd does when a header is repeated) and is played. The 15-bit
// counter wraps from 0x7FFF to 0. A second
// stream while one is active is ignored until the first has been silent for
// 200 ms. Encrypted streams and non-3200 voice types carry nothing that can
// be played and are ignored.
//
// # TX
//
// Frames from the router are paired into 54-byte packets with a random
// non-zero StreamID per call, FN counting from 0, TYPE = m17.VoiceType(can),
// META zero and the last-frame bit on the final packet. An odd final frame is
// padded with the Codec2 silence frame. SRC is the node callsign (plus the
// optional suffix). DST is "M17-XXX C" (reflector designator, space, module),
// the form M17_inet describes and legacy reflectors need to forward the
// stream; mrefd rewrites any DST beginning "M17-" to @ALL and routes by the
// linked module. If the reflector designator is not known (no Room in the
// tune, no "reflector" option) DST is the broadcast address.
//
// # Target and options
//
// Tune links to Target.Host:Target.Port (default NetConfig.Address:Port,
// then port 17000) and the module from Target.Room "M17-XXX C"; without a
// Room the module comes from the "module" option. Nothing is linked until
// the first Tune.
//
//	module         default module A-Z when the tune has no Room
//	reflector      designator M17-XXX for DST when the tune has no Room
//	can            channel access number 0..15, default 0
//	suffix         appended to the node callsign ("N0CALL B")
//	ack_timeout_ms first CONN retry delay, default 2000
//	timeout_ms     silence that means a dead reflector, default 30000
//	rx_timeout_ms  end a received call after this much silence, default 1500
//	disc_wait_ms   wait for the DISC acknowledgement, default 500
//	tick_ms        housekeeping interval, default 100 (tests)
//
// Identity.Callsign is the node callsign (required).
package m17

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/m17"
	"github.com/w1jar/nodespot/internal/dv/network"
)

const (
	DefaultPort       = 17000
	DefaultAckTimeout = 2 * time.Second
	DefaultTimeout    = 30 * time.Second
	DefaultRxTimeout  = 1500 * time.Millisecond
	DefaultDiscWait   = 500 * time.Millisecond
	DefaultTick       = 100 * time.Millisecond
	maxBackoffAcks    = 15
	streamSwitchIdle  = 200 * time.Millisecond

	OptModule       = "module"
	OptReflector    = "reflector"
	OptCAN          = "can"
	OptSuffix       = "suffix"
	OptAckTimeoutMS = "ack_timeout_ms"
	OptTimeoutMS    = "timeout_ms"
	OptRxTimeoutMS  = "rx_timeout_ms"
	OptDiscWaitMS   = "disc_wait_ms"
	OptTickMS       = "tick_ms"
)

// Silence is the Codec2 3200 silence frame used to pad an odd last frame.
var Silence = [proto.CodecFrame]byte{0x01, 0x00, 0x09, 0x43, 0x9c, 0xe4, 0x21, 0x08}

func init() {
	network.Register(ctl.ModeM17, func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
		return New(cfg, id)
	})
}

func optMS(cfg ctl.NetConfig, key string, def time.Duration) time.Duration {
	if v, err := strconv.Atoi(cfg.Options[key]); err == nil && v > 0 {
		return time.Duration(v) * time.Millisecond
	}
	return def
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
	host      string
	port      int
	name      string // shown in status
	reflector string // "M17-XXX" or ""
	module    byte
}

type rxCall struct {
	id     uint64
	stream uint16
	src    string
	seq    uint32
	// The last packet played, not one held or dropped: the stream switch
	// guard and the rx timeout go by it, so a call that plays nothing ends.
	last     time.Time
	lastFN   uint16
	haveFN   bool
	endedFor bool
	held     []heldPkt // packets behind lastFN that may be the count starting again
	// After the count started again: where the old count stopped, and for
	// how many more packets a jump forward to it or before it is taken for
	// a late copy of the old count (see oldCopy).
	oldFN   uint16
	oldLeft int
	// The frame number of the last late copy a run confirmed forward
	// dropped (see playAhead), or of the last packet played: the count
	// goes on from it as well as from lastFN (see oldCopy).
	copyFN uint16
	// The last packets played, newest at played[next-1]: a late copy has
	// the frame number and payload of one of them (see copyOfPlayed).
	played [playedKeep]playedPkt
	next   int
	nPlay  int
}

type playedPkt struct {
	fn      uint16
	from    proto.Address // the packet's source (see endedCopy)
	payload [proto.PayloadLen]byte
}

// heldPkt is a packet held back while it is not known whether the count
// started again (see holdRestart).
type heldPkt struct {
	fn      uint16
	last    bool
	from    proto.Address
	payload [proto.PayloadLen]byte
}

type txCall struct {
	id      uint64
	stream  uint16
	fn      uint16
	buf     [][proto.CodecFrame]byte // 0 or 1 frame waiting for its pair
	pending *proto.Stream            // full packet held back until we know whether it is the last
}

// Net is the M17 network.
type Net struct {
	enabled  bool
	cfg      ctl.NetConfig
	self     string // node callsign with suffix
	addrSelf proto.Address
	can      uint8
	ackTO    time.Duration
	timeout  time.Duration
	rxTO     time.Duration
	discTO   time.Duration
	tick     time.Duration

	crcErrors atomic.Uint64
	log       atomic.Pointer[slog.Logger]

	mu         sync.Mutex
	sink       network.Sink
	conn       *net.UDPConn
	tgt        *link
	addr       *net.UDPAddr
	gen        uint64
	st         state
	login      ctl.LoginState
	detail     string
	heard      time.Time // last PING/PONG/ACKN/stream from the reflector
	next       time.Time // next CONN or resolve attempt
	backoff    time.Duration
	tries      int
	rx         *rxCall
	ended      [keepEnded]*rxCall // the last calls that ended, newest first (see endedCopy)
	tx         *txCall
	nextID     uint64
	discAck    chan struct{}
	pend       []func()
	delivering bool // a goroutine is making the sink calls in pend
}

// New builds the network.
func New(cfg ctl.NetConfig, id ctl.Identity) (*Net, error) {
	self, err := proto.NodeCallsign(id.Callsign, cfg.Options[OptSuffix])
	if err != nil {
		return nil, fmt.Errorf("m17: node callsign: %w", err)
	}
	a, _ := proto.EncodeCallsign(self)
	var can uint8
	if v := cfg.Options[OptCAN]; v != "" {
		c, err := strconv.Atoi(v)
		if err != nil || c < 0 || c > 15 {
			return nil, fmt.Errorf("m17: can %q out of range 0..15", v)
		}
		can = uint8(c)
	}
	if _, err := proto.VoiceType(can); err != nil {
		return nil, err
	}
	return &Net{
		enabled:  cfg.Enabled,
		cfg:      cfg,
		self:     self,
		addrSelf: a,
		can:      can,
		ackTO:    optMS(cfg, OptAckTimeoutMS, DefaultAckTimeout),
		timeout:  optMS(cfg, OptTimeoutMS, DefaultTimeout),
		rxTO:     optMS(cfg, OptRxTimeoutMS, DefaultRxTimeout),
		discTO:   optMS(cfg, OptDiscWaitMS, DefaultDiscWait),
		tick:     optMS(cfg, OptTickMS, DefaultTick),
		login:    ctl.LoginOff,
	}, nil
}

func (n *Net) Mode() string         { return ctl.ModeM17 }
func (n *Net) Codec() network.Codec { return network.CodecC2 }

// SetLogger sets the logger of the RX lines (the node's logger): a call
// that ends without its last frame and a frame number that goes back are
// Info, every call's start is Debug.
func (n *Net) SetLogger(l *slog.Logger) { n.log.Store(l) }

func (n *Net) logger() *slog.Logger {
	if l := n.log.Load(); l != nil {
		return l
	}
	return slog.New(slog.DiscardHandler)
}

// CRCErrors is the number of received stream packets whose CRC did not match.
func (n *Net) CRCErrors() uint64 { return n.crcErrors.Load() }

// Status reports the link.
func (n *Net) Status() ctl.NetStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	return ctl.NetStatus{Mode: ctl.ModeM17, Available: true, Enabled: n.enabled, Login: n.login, Detail: n.detail}
}

// unlock releases mu and then makes the sink calls queued under it, in the
// order they were queued. Only one goroutine delivers at a time (the others
// leave their calls on the queue for it): delivering outside the lock from
// two goroutines would let a stale event, such as the retry "pending" queued
// by the ticker, reach the sink after the "ok" the reader queued later.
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

func (n *Net) send(c proto.Control) {
	b, err := c.Marshal()
	if err != nil {
		return
	}
	n.sendRaw(b)
}

func (n *Net) sendRaw(b []byte) {
	if n.conn != nil && n.addr != nil {
		n.conn.WriteToUDP(b, n.addr) //nolint:errcheck // UDP; loss is handled by retry and the watchdog
	}
}

// Run opens the socket and keeps the link until ctx ends.
func (n *Net) Run(ctx context.Context, s network.Sink) error {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{})
	if err != nil {
		return fmt.Errorf("m17: %w", err)
	}
	n.mu.Lock()
	n.sink, n.conn = s, conn
	if n.tgt == nil {
		n.setLogin(ctl.LoginOff, "")
	}
	n.next = time.Time{}
	n.unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 2048)
		for {
			l, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			n.onPacket(from, buf[:l], time.Now())
		}
	}()

	t := time.NewTicker(n.tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			n.discAndWait(context.Background())
			n.mu.Lock()
			n.dropLink()
			n.conn = nil
			n.setLogin(ctl.LoginOff, "")
			n.unlock()
			conn.Close()
			<-done
			return nil
		case now := <-t.C:
			n.housekeeping(ctx, now)
		}
	}
}

// resolveTarget gives the link for t with the fallbacks of the package doc.
func (n *Net) resolveTarget(t ctl.Target) (link, error) {
	var l link
	if t.Room != "" {
		r, m, err := proto.ParseTarget(t.Room)
		if err != nil {
			return l, err
		}
		l.reflector, l.module = r, m
	} else {
		mod := n.cfg.Options[OptModule]
		if len(mod) != 1 || !proto.ValidModule(mod[0]) {
			return l, errors.New("m17: target has no module (Room \"M17-XXX C\" or the module option)")
		}
		l.module = mod[0]
		if r := n.cfg.Options[OptReflector]; r != "" {
			if _, _, err := proto.ParseTarget(r + " " + mod); err != nil {
				return l, err
			}
			l.reflector = r
		}
	}
	l.host, l.port = t.Host, t.Port
	if l.host == "" {
		l.host = n.cfg.Address
	}
	if l.port <= 0 {
		l.port = n.cfg.Port
	}
	if l.port <= 0 {
		l.port = DefaultPort
	}
	if l.host == "" {
		return l, errors.New("m17: target has no host")
	}
	if l.port > 65535 {
		return l, errors.New("m17: bad port")
	}
	switch {
	case t.Name != "":
		l.name = t.Name
	case l.reflector != "":
		l.name = l.reflector + " " + string(l.module)
	default:
		l.name = net.JoinHostPort(l.host, strconv.Itoa(l.port)) + " " + string(l.module)
	}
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

// dropLink (mu held) forgets the link without telling the reflector.
func (n *Net) dropLink() {
	n.endRX()
	n.ended = [keepEnded]*rxCall{}
	n.tx = nil
	n.tgt, n.addr, n.st = nil, nil, stIdle
	n.gen++
}

// discAndWait sends DISC when a link is up or being set up and waits up to
// disc_wait_ms for the reflector's 4-byte acknowledgement. It does not change
// the state.
func (n *Net) discAndWait(ctx context.Context) {
	n.mu.Lock()
	if n.addr == nil || n.conn == nil || (n.st != stLinked && n.st != stConnecting) {
		n.mu.Unlock()
		return
	}
	ch := make(chan struct{}, 1)
	n.discAck = ch
	n.send(proto.Disc(n.addrSelf))
	n.mu.Unlock()
	t := time.NewTimer(n.discTO)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
	n.mu.Lock()
	n.discAck = nil
	n.mu.Unlock()
}

// Tune links to t, unlinking from the current reflector or module first.
func (n *Net) Tune(ctx context.Context, t ctl.Target) error {
	l, err := n.resolveTarget(t)
	if err != nil {
		return err
	}
	n.discAndWait(ctx)
	now := time.Now()
	n.mu.Lock()
	n.dropLink()
	n.tgt = &l
	n.st = stConnecting
	n.backoff, n.tries, n.next = n.ackTO, 0, now
	n.heard = now
	n.setLogin(ctl.LoginPending, "linking to "+l.name)
	n.unlock()
	n.housekeeping(ctx, now)
	return nil
}

// Unlink sends DISC, waits briefly for the acknowledgement and drops the link.
func (n *Net) Unlink(ctx context.Context) error {
	n.discAndWait(ctx)
	n.mu.Lock()
	n.dropLink()
	n.setLogin(ctl.LoginOff, "")
	n.unlock()
	return nil
}

func (n *Net) housekeeping(ctx context.Context, now time.Time) {
	n.mu.Lock()
	if r := n.rx; r != nil && now.Sub(r.last) > n.rxTO {
		n.logger().Info("m17: call ended without its last frame", "from", r.src,
			"stream", fmt.Sprintf("%04X", r.stream), "silent", n.rxTO.String())
		n.endRX()
	}
	if n.tgt == nil || (n.st != stConnecting && n.st != stLinked) {
		n.unlock()
		return
	}
	if n.st == stLinked {
		if now.Sub(n.heard) <= n.timeout {
			n.unlock()
			return
		}
		// watchdog: the reflector is gone, link again
		n.st = stConnecting
		n.endRX()
		n.tx = nil
		n.tries = 1 // already known silent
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
	n.send(proto.Conn(n.addrSelf, n.tgt.module))
	if n.tries > 0 {
		n.setLogin(ctl.LoginPending, ctl.DetailNoReply+n.tgt.name+", retrying")
	} else {
		n.setLogin(ctl.LoginPending, "linking to "+n.tgt.name)
	}
	n.tries++
	n.retryLater(now)
	n.unlock()
}

// retryLater (mu held) schedules the next CONN with exponential backoff.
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

func (n *Net) onPacket(from *net.UDPAddr, p []byte, now time.Time) {
	n.mu.Lock()
	defer n.unlock()
	if !sameAddr(from, n.addr) || n.tgt == nil {
		return
	}
	if proto.IsStream(p) {
		if n.st == stLinked {
			n.heard = now
			n.onStream(p, now)
		}
		return
	}
	c, err := proto.UnmarshalControl(p)
	if err != nil {
		return
	}
	switch c.Kind {
	case proto.KindACKN:
		if n.st == stConnecting {
			n.setLinked(now)
		}
	case proto.KindNACK:
		if n.st == stConnecting {
			n.st = stRefused
			n.setLogin(ctl.LoginFailed, "refused by "+n.tgt.name+" (NACK)")
		}
	case proto.KindPING:
		// a reflector pings only clients it has linked: a lost ACKN does not matter
		if n.st == stConnecting {
			n.setLinked(now)
		}
		if n.st == stLinked {
			n.heard = now
		}
		n.send(proto.Pong(n.addrSelf))
	case proto.KindPONG:
		if n.st == stLinked {
			n.heard = now
		}
	case proto.KindDISC:
		if c.Short {
			if n.discAck != nil {
				select {
				case n.discAck <- struct{}{}:
				default:
				}
			}
			return
		}
		if n.st == stLinked || n.st == stConnecting {
			n.endRX()
			n.tx = nil
			n.st = stKicked
			n.setLogin(ctl.LoginFailed, "disconnected by "+n.tgt.name)
		}
	}
}

func (n *Net) setLinked(now time.Time) {
	n.st = stLinked
	n.heard = now
	n.tries = 0
	n.backoff = n.ackTO
	n.setLogin(ctl.LoginOK, "linked to "+n.tgt.name)
}

// ---- RX ----

func (n *Net) startRX(s *proto.Stream, now time.Time) {
	n.endRX()
	n.nextID++
	src, dst := s.LSF.Src.String(), s.LSF.Dst.String()
	n.rx = &rxCall{id: n.nextID, stream: s.StreamID, src: src, last: now}
	if s.LSF.Dst == proto.AddrBroadcast {
		dst = "@ALL"
	}
	n.logger().Debug("m17: call", "from", src, "to", dst,
		"stream", fmt.Sprintf("%04X", s.StreamID), "fn", s.Counter())
	h := network.CallHeader{Call: n.rx.id, Src: src, Room: dst}
	if sk := n.sink; sk != nil {
		n.pend = append(n.pend, func() { sk.Header(h) })
	}
}

func (n *Net) endRX() {
	if n.rx == nil {
		return
	}
	id := n.rx.id
	copy(n.ended[1:], n.ended[:])
	n.ended[0], n.rx = n.rx, nil
	if s := n.sink; s != nil {
		n.pend = append(n.pend, func() { s.End(id) })
	}
}

func (n *Net) onStream(p []byte, now time.Time) {
	s, err := proto.UnmarshalStream(p)
	if err != nil {
		if !errors.Is(err, proto.ErrStreamCRC) {
			return
		}
		n.crcErrors.Add(1)
	}
	if !s.LSF.Type.IsVoice() || s.LSF.Type.Encrypted() || s.StreamID == 0 {
		return
	}
	if (n.rx == nil || n.rx.stream != s.StreamID) && n.endedCopy(&s, now) {
		return
	}
	if n.rx != nil && n.rx.stream != s.StreamID {
		if now.Sub(n.rx.last) < streamSwitchIdle {
			return
		}
		n.endRX()
	}
	if n.rx == nil {
		n.startRX(&s, now)
	}
	r := n.rx
	fn := s.Counter()
	if !r.haveFN || (newerFN(fn, r.lastFN) && !r.oldCopy(fn)) {
		if r.leadsInto(fn) {
			// Held as possible late copies of the old count, but they
			// count up into this packet: they came after lost packets.
			n.playAhead(r, r.held, now)
		}
		r.held = r.held[:0] // the count goes on: anything else held was stale
		n.play(r, fn, s.LSF.Src, &s.Payload, now)
		if s.Last() {
			n.endRX()
		}
		return
	}
	if !holdRestart(r, fn, &s) {
		return
	}
	held := r.held
	r.held = nil
	if back := !newerFN(held[0].fn, r.lastFN); back {
		n.logger().Info("m17: frame number went back, playing on", "from", r.src,
			"stream", fmt.Sprintf("%04X", r.stream), "fn", r.lastFN, "to", held[0].fn)
		r.oldFN, r.oldLeft = r.lastFN, oldWindow
		for i := range held {
			n.play(r, held[i].fn, held[i].from, &held[i].payload, now)
		}
	} else {
		// A jump forward after a restart that the packets after it
		// confirmed: a gap of lost packets.
		n.playAhead(r, held, now)
	}
	if held[len(held)-1].last {
		n.endRX()
	}
}

// playAhead plays packets held as possible late copies of the old count
// (oldCopy) once the packets after them show they are the count going on
// after lost packets. One with the frame number and payload of a packet
// already played is not played: it is the late copy after all, its fresh
// packet lost. It does not move the count, as it may be a late copy of the
// old count ahead of a new count still to come, but the packets just after
// it play at once (see oldCopy): a fresh packet that is the same as the old
// one, both silence say, costs its 40 ms of that sound, once, and not all
// of it to where the old count stopped. It plays nothing, so it does not
// keep the call open either (see rxCall.last).
func (n *Net) playAhead(r *rxCall, held []heldPkt, now time.Time) {
	for i := range held {
		if r.copyOfPlayed(held[i].fn, &held[i].payload) {
			r.copyFN = held[i].fn
		} else {
			n.play(r, held[i].fn, held[i].from, &held[i].payload, now)
		}
	}
}

// play hands the two Codec2 frames of a packet to the sink.
func (n *Net) play(r *rxCall, fn uint16, from proto.Address, payload *[proto.PayloadLen]byte, now time.Time) {
	r.last = now
	if r.oldLeft > 0 {
		r.oldLeft--
	}
	r.lastFN, r.copyFN, r.haveFN = fn, fn, true
	r.played[r.next] = playedPkt{fn, from, *payload}
	r.next = (r.next + 1) % playedKeep
	if r.nPlay < playedKeep {
		r.nPlay++
	}
	if sk := n.sink; sk != nil {
		for i := 0; i < 2; i++ {
			d := make([]byte, proto.CodecFrame)
			copy(d, payload[i*proto.CodecFrame:])
			f := network.VoiceFrame{Call: r.id, Seq: r.seq, Codec: network.CodecC2, Data: d}
			n.pend = append(n.pend, func() { sk.Voice(f) })
			r.seq++
		}
	}
}

// newerFN reports whether frame number fn (15 bits) comes after last: up to
// half the counter ahead, as the counter wraps from 0x7FFF to 0. A packet
// that is not newer is a duplicate, a late arrival or the sender counting
// from a new start on the same stream (urfd starts again at 0 when a header
// is repeated mid-stream).
func newerFN(fn, last uint16) bool {
	ahead := (fn - last) & proto.FNMask
	return ahead != 0 && ahead < 0x4000
}

// restartRun is how many packets counting up from a frame number behind the
// last one played make it a new start of the count: one or two such
// packets are taken for duplicates or late arrivals, and are dropped as soon
// as the old count goes on. Holding them costs 80 ms at the start. This is a
// guess from the counts alone: restartRun late copies in a row play as a
// restart, as they look the same.
const restartRun = 3

// restartGap is the largest step between two held packets that still counts
// as counting up (a packet lost between them).
const restartGap = 2

// oldWindow is for how many packets after the count started again a jump
// forward to where the old count stopped (or before it) is held as a
// possible late copy of the old count (see oldCopy).
const oldWindow = 32

// playedKeep is how many played packets are kept to tell a late copy from
// a fresh packet with the same frame number: the old count's packets that
// oldCopy holds were played at most about oldWindow packets before.
const playedKeep = 2 * oldWindow

// copyOfPlayed reports whether one of the last playedKeep packets played
// had frame number fn and payload p. Only the same frame number counts: the
// same sound under another number (silence, a steady tone) is fresh.
func (r *rxCall) copyOfPlayed(fn uint16, p *[proto.PayloadLen]byte) bool {
	for i := 0; i < r.nPlay; i++ {
		if r.played[i].fn == fn && r.played[i].payload == *p {
			return true
		}
	}
	return false
}

// keepEnded is how many calls that ended are kept to tell late copies of
// their packets (see endedCopy).
const keepEnded = 4

// endedAge is how long after a call's last packet played a packet can still
// be a late copy of one of its packets (see endedCopy). Late copies come
// within a second or two; past this, a packet with the same stream ID, frame
// number and payload is the caller again with a steady sound or silence.
const endedAge = 5 * time.Second

// endedCopy reports whether a packet that is not on the open call's stream
// is a late copy of a packet a call that ended played (a duplicate of its
// last packet, say): it neither starts a call nor ends the open one, as it
// plays nothing. A copy has the stream ID, frame number, payload and source
// of a packet played, and comes soon after the call: another caller reusing
// the stream ID, or the same caller much later, starts a call with the same
// sound.
func (n *Net) endedCopy(s *proto.Stream, now time.Time) bool {
	fn := s.Counter()
	for _, e := range n.ended {
		if e == nil || e.stream != s.StreamID || now.Sub(e.last) > endedAge {
			continue
		}
		for _, p := range e.played[:e.nPlay] {
			if p.fn == fn && p.from == s.LSF.Src && p.payload == s.Payload {
				return true
			}
		}
	}
	return false
}

// oldCopy reports whether fn, newer than the last packet played, may be a
// late copy of the count before it started again: soon after the restart, a
// jump of more than restartGap that does not pass where the old count
// stopped, and is not counting up from a late copy dropped (copyFN). It is
// held: the next packet of the new count drops it, and a gap of lost
// packets is confirmed by the packets after it, as a restart.
func (r *rxCall) oldCopy(fn uint16) bool {
	return r.oldLeft > 0 && (fn-r.lastFN)&proto.FNMask > restartGap && !newerFN(fn, r.oldFN) &&
		!(newerFN(fn, r.copyFN) && (fn-r.copyFN)&proto.FNMask <= restartGap)
}

// leadsInto reports whether the held packets are ahead of the last one
// played and count up into fn (each step at most restartGap): packets held
// as possible late copies of the old count (oldCopy) that are the new count
// going on after lost packets.
func (r *rxCall) leadsInto(fn uint16) bool {
	k := len(r.held)
	if k == 0 || !newerFN(r.held[0].fn, r.lastFN) {
		return false
	}
	step := (fn - r.held[k-1].fn) & proto.FNMask
	return step != 0 && step <= restartGap
}

// holdRestart holds a packet that is not to play at once: its frame number
// is not newer than the last one played, or it may be a late copy of the old
// count (oldCopy). It reports whether the held packets now are the count
// starting again: restartRun frame numbers counting up, or a run of 2 ending
// with the last frame (a short call's end is not lost). A lone packet with
// the last frame ends the call only when it is ahead of the last one played
// (the call's end after lost packets, held by oldCopy): one from behind may
// be an old call's end arriving late, or the end of an earlier call on a
// reused stream ID.
//
// A packet with the frame number of the last one held is a duplicate when
// it has the payload of one held, or of a packet played (copyOfPlayed),
// except that its last frame is kept (the old count's packets have no last
// frame: it started again mid-call). Its payload takes the held one's place
// when the held one is a copy of a packet played. Otherwise both are held,
// and both play: the count started again twice in a row, or one of them is
// a late packet of the old count. Nothing tells which, so a late one plays
// once, out of order (40 ms of old audio), rather than a fresh one being
// lost.
func holdRestart(r *rxCall, fn uint16, s *proto.Stream) bool {
	if k := len(r.held); k > 0 {
		h := &r.held[k-1]
		step := (fn - h.fn) & proto.FNMask
		if step == 0 {
			dup := r.copyOfPlayed(fn, &s.Payload)
			for i := k - 1; i >= 0 && r.held[i].fn == fn; i-- {
				dup = dup || r.held[i].payload == s.Payload
			}
			switch {
			case dup:
				if !s.Last() || h.last {
					return false // a duplicate of a held packet
				}
			case r.copyOfPlayed(fn, &h.payload):
				h.payload, h.from = s.Payload, s.LSF.Src
			default:
				r.held = append(r.held, heldPkt{fn: fn, last: s.Last(), from: s.LSF.Src, payload: s.Payload})
				return r.heldRestart()
			}
			h.last = h.last || s.Last()
			return r.heldRestart()
		}
		if step > restartGap {
			r.held = r.held[:0] // not counting up from the held ones: start over from this one
		}
	}
	r.held = append(r.held, heldPkt{fn: fn, last: s.Last(), from: s.LSF.Src, payload: s.Payload})
	return r.heldRestart()
}

// heldRestart reports whether the packets held are the count starting
// again (see holdRestart).
func (r *rxCall) heldRestart() bool {
	fns := 0
	for i := range r.held {
		if i == 0 || r.held[i].fn != r.held[i-1].fn {
			fns++
		}
	}
	h := r.held[len(r.held)-1]
	return fns >= restartRun || (h.last && (fns >= 2 || newerFN(h.fn, r.lastFN)))
}

// ---- TX ----

func (n *Net) newStreamID() uint16 {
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

func (n *Net) lsf() proto.LSF {
	var l proto.LSF
	l.Src = n.addrSelf
	l.Dst = proto.AddrBroadcast
	if t := n.tgt; t != nil && t.reflector != "" {
		if s, err := proto.FormatTarget(t.reflector, t.module); err == nil {
			if a, err := proto.EncodeCallsign(s); err == nil {
				l.Dst = a
			}
		}
	}
	l.Type, _ = proto.VoiceType(n.can)
	return l
}

func (n *Net) sendStream(s *proto.Stream) {
	b := s.Marshal()
	n.sendRaw(b[:])
}

// flushPending sends the held-back packet; with last it is the final one.
func (t *txCall) flush(n *Net, last bool) {
	if t.pending == nil {
		return
	}
	if last {
		t.pending.FN |= proto.LastFrame
	}
	n.sendStream(t.pending)
	t.pending = nil
}

// StartTX opens a transmission. The packets go out as frames arrive.
func (n *Net) StartTX(h network.CallHeader) error {
	n.mu.Lock()
	defer n.unlock()
	if n.st != stLinked || n.addr == nil || n.conn == nil {
		return errors.New("m17: not linked")
	}
	n.tx = &txCall{id: h.Call, stream: n.newStreamID()}
	return nil
}

func (t *txCall) packet(n *Net, a, b []byte) *proto.Stream {
	s := &proto.Stream{StreamID: t.stream, LSF: n.lsf(), FN: t.fn}
	t.fn = proto.NextFN(t.fn)
	copy(s.Payload[:], a)
	copy(s.Payload[proto.CodecFrame:], b)
	return s
}

// WriteVoice queues one 8-byte Codec2 frame; every second one completes a
// packet. A completed packet is held until the next one is complete or the
// call ends, so that the last packet can carry the last-frame bit.
func (n *Net) WriteVoice(f network.VoiceFrame) error {
	if len(f.Data) != proto.CodecFrame {
		return fmt.Errorf("m17: voice frame is %d bytes, want %d", len(f.Data), proto.CodecFrame)
	}
	n.mu.Lock()
	defer n.unlock()
	t := n.tx
	if t == nil || t.id != f.Call {
		return nil
	}
	var a [proto.CodecFrame]byte
	copy(a[:], f.Data)
	t.buf = append(t.buf, a)
	if len(t.buf) == 2 {
		t.flush(n, false)
		t.pending = t.packet(n, t.buf[0][:], t.buf[1][:])
		t.buf = t.buf[:0]
	}
	return nil
}

// EndTX sends the rest of the call with the last-frame bit.
func (n *Net) EndTX(call uint64) error {
	n.mu.Lock()
	defer n.unlock()
	t := n.tx
	if t == nil || t.id != call {
		return nil
	}
	n.tx = nil
	if len(t.buf) == 1 {
		t.flush(n, false)
		t.pending = t.packet(n, t.buf[0][:], Silence[:])
	} else if t.pending == nil {
		// no voice at all: a lone silent packet closes the stream
		t.pending = t.packet(n, Silence[:], Silence[:])
	}
	t.flush(n, true)
	return nil
}

func (n *Net) String() string { return strings.ToLower(ctl.ModeM17) + " " + n.self }
