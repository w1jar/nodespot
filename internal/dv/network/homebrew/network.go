package homebrew

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// DefaultCallHang is the call_hang option's default, in seconds, and
// MaxCallHang its largest value (see Net.hangFor).
const (
	DefaultCallHang = 10
	MaxCallHang     = 300
)

// TGIF defaults (public master).
const (
	TGIFAddress = ctl.TGIFAddress
	TGIFPort    = ctl.TGIFPort

	// packageID is the RPTC package field without an MMDVM hat (with one,
	// NetConfig.Package names the hat's hardware, as other hotspot software
	// does). BrandMeister refused nodespot's config (MSTNAK) unless it started
	// with "MMDVM" (the Homebrew/MMDVM protocol family), and lists such a
	// login as an "MMDVM Host" (docs/DV.md); the rest names nodespot,
	// so the client is not passed off as other hotspot software or
	// DMRGateway. BrandMeister's dashboard shows it as "nodespot (MMDVM)".
	packageID = "MMDVM_nodespot"

	// fallbackDate is the software date when the binary carries no VCS time.
	fallbackDate = "20261129"
)

// softwareID is the RPTC software field: the build date as YYYYMMDD, "_",
// "nodespot". BrandMeister refuses (MSTNAK) a software field that does not
// start with an 8-digit date.
func softwareID() string { return buildDate() + "_nodespot" }

// buildDate is the commit date Go records in the binary (vcs.time), as
// YYYYMMDD, or fallbackDate.
func buildDate() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.time" {
				if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
					return t.UTC().Format("20060102")
				}
			}
		}
	}
	return fallbackDate
}

func init() {
	network.Register(ctl.ModeTGIF, func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
		return New(cfg, id)
	})
	network.Register(ctl.ModeBeacon, func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
		return New(cfg, id)
	})
	network.Register(ctl.ModeDMR, func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
		return New(cfg, id)
	})
}

type stage int

const (
	stLogin stage = iota // sent RPTL, want RPTACK(salt)
	stAuth               // sent RPTK, want RPTACK
	stConf               // sent RPTC, want RPTACK
	stOpts               // sent RPTO, want RPTACK
	stReady
)

// Net is one Homebrew master login.
type Net struct {
	cfg  ctl.NetConfig
	mode string
	addr string
	rid  uint32
	call string
	cc   int
	info rptcInfo
	opts string

	// log and label: where the login options are logged, and the prefix of the line.
	log   atomic.Pointer[slog.Logger]
	label atomic.Pointer[string]

	kerchunk bool
	// kcSilence is the number of silence frames in a key-up between its header and terminator (Beacon: a few,
	// so the server sees a short transmission; others send header and terminator only).
	kcSilence  int
	unlinkTG   uint32
	pingEvery  time.Duration
	stepTO     time.Duration
	bkMin      time.Duration
	bkMax      time.Duration
	rxTO       time.Duration
	missedMax  int
	srcDefault uint32
	rxAnySlot  bool // deliver calls of both slots (DMR - Other; TGIF filters on slot)
	// dualSlot is the rf_slots=3 option: the node runs this network on both
	// slots of a duplex hat. The login says so (slots byte '3'), calls of
	// both slots are delivered, and a call goes out on the slot its header
	// names.
	dualSlot bool
	// arb: one call at a time per slot, the first one plays to its end
	// (DMR and TGIF; see docs/DMR_STATICS.md). hangFor is the call hang (the
	// call_hang option, in seconds): after a group call ends, only its
	// talkgroup plays on that slot for this long. 0 turns it off.
	arb     bool
	hangFor time.Duration

	// ipsc3 is the ipsc3 option: the master is IPSC3 (ipsc3.go). camps is
	// the talkgroup linked per rx index, campTO the link timeout of each
	// talkgroup (SetCampTimeouts), linkGap the pause after a key-up
	// (LinkGap), keyEnd when the last key-up on each rx index ended and now
	// the clock (tests).
	ipsc3   bool
	camps   [3]campState
	campTO  func(tg uint32) time.Duration
	linkGap time.Duration
	keyEnd  [3]time.Time
	now     func() time.Time
	// fresh marks, per rx index, a tune made while not logged in or before
	// relink() has run (IPSC3) that changes the link: the operator's own.
	// relink() sends it as Tune would (TG 400 and a private call are keyed,
	// a lapsed link is linked again), not as a link carried over from before
	// the login. A tune to the talkgroup still linked is carried over.
	fresh [3]bool
	// linking is true from the login until relink() has taken the targets
	// (guarded by mu). On IPSC3 a tune in between only records its target:
	// relink() is the one sender of every slot's tune after a login, so a
	// tune at the login is keyed once and a talkgroup it replaced not at all.
	linking bool
	// loginN counts the logins: a link keyed or heard on this session
	// (campState.login) is up, and relink() does not key it again.
	loginN uint64

	relogin chan struct{} // a planned reconnect (DMR - Other retune), capacity 1
	settle  chan struct{} // open while a planned reconnect is not yet linked again (guarded by mu)

	kcMu   sync.Mutex // serialises kerchunks (Tune/Unlink vs the session's relink)
	mu     sync.Mutex
	conn   net.Conn
	lport  network.LocalPort // the local UDP port, kept across unanswered logins (Run's goroutine only)
	sink   network.Sink
	login  ctl.LoginState
	detail string
	ready  bool
	slot   int
	target *ctl.Target
	// slotT is the target of each slot with dualSlot (index 1 and 2);
	// target is then the one tuned last.
	slotT [3]*ctl.Target
	// rx is the received call, per slot with dualSlot (index 1 and 2, so
	// calls on the two slots run at once), else at index 0.
	rx      [3]*rxState
	rxTimer [3]*time.Timer
	// gone is the talkgroup unlinked last on each rx index (see rxKey), on
	// DMR: the master may still be sending it, and it must not be heard
	// (dropGoneLocked). A tune of that slot or a new login clears it.
	gone [3]goneTG
	// hang is, per rx index, the talkgroup of the group call that ended
	// last and until when only it plays there (hangFor; arb only).
	hang [3]hangTG
	// statics are the static talkgroups the node told (SetStatics). While
	// they are known, a group call on DMR plays only when its talkgroup is
	// tuned or static on its slot (wantedLocked), and gone is not used.
	statics network.Statics
	// unwanted is, per rx index, the talkgroups already logged as not played
	// since the slot's last tune (or the login, or a change of the statics),
	// and the last stream not played (onUnwanted is told once per stream).
	unwanted       [3]map[uint32]bool
	unwantedStream [3]uint32
	onUnwanted     func(slot int, tg uint32)
	// onSpeech is told when a group call with speech ends (OnSpeechCall).
	onSpeech func(slot int, tg uint32)
	// dropLogged is the last dropped stream logged per slot (Beacon trace: one line per dropped stream).
	dropLogged [4]struct {
		stream uint32
		ok     bool
	}
	// unkLogged are the packet types of the master already logged as unexpected (Beacon trace); the session
	// goroutine only.
	unkLogged map[string]bool
	txCall    *txState
	nextCall  uint64
	stream    uint32
	seq       byte
	runCtx    context.Context
}

// goneTG is a talkgroup unlinked on a slot: tg, the call on it that was being
// received at the unlink (stream, 0 for none), and whether a later call on it
// was logged.
type goneTG struct {
	tg     uint32
	stream uint32
	warned bool
}

// hangTG is the call hang of an rx index: until is when it ends, call the
// id of the call that started it (CallHeader.Call).
type hangTG struct {
	tg    uint32
	slot  int
	until time.Time
	call  uint64
}

type rxState struct {
	stream  uint32
	slot    int
	dst     uint32 // the talkgroup or ID called
	private bool
	id      uint64
	seq     uint32
	rx      *dmr.RX
	frames  int       // DMRD frames received (Beacon trace)
	start   time.Time // first frame (Beacon trace)
	// gain reads the gain index of the call's voice frames; speech counts
	// those above dmr.SpeechFloorDb (a call with fewer than hangMinSpeech
	// starts no call hang).
	gain   dmr.GainMeter
	speech int
}

type txState struct {
	call    uint64
	stream  uint32
	src     uint32
	dst     uint32
	private bool
	slot    int // the slot the call goes out on
	tx      *dmr.TX
	frames  int       // DMRD frames sent (Beacon trace)
	start   time.Time // call start (Beacon trace)
}

// New builds a Homebrew client for TGIF or DMR.
func New(cfg ctl.NetConfig, id ctl.Identity) (*Net, error) {
	n := &Net{cfg: cfg, mode: cfg.Mode, login: ctl.LoginOff, nextCall: 1 << 40, relogin: make(chan struct{}, 1)}
	o := cfg.Options
	host, port := cfg.Address, cfg.Port
	if n.mode == ctl.ModeTGIF {
		if host == "" {
			host = TGIFAddress
		}
		if port == 0 {
			port = TGIFPort
		}
	}
	if n.mode == ctl.ModeBeacon {
		// No built-in server: the address and port are per user (My hotspots on qso1.net).
		if host == "" || port == 0 {
			return nil, errors.New("Beacon: server address and port not set (copy them from My hotspots on qso1.net)")
		}
		if n.cfg.Password == "" {
			return nil, errors.New("Beacon: hotspot key not set (make one under My hotspots on qso1.net)")
		}
	}
	if n.mode == ctl.ModeDMR && n.cfg.Password == "" {
		n.cfg.Password = ctl.DefaultHomebrewPassword
	}
	if host == "" {
		return nil, errors.New("homebrew: address required")
	}
	if port == 0 {
		port = 62031
	}
	n.addr = net.JoinHostPort(host, strconv.Itoa(port))
	n.rid = uint32(optInt(o, "repeater_id", 0))
	if n.rid == 0 {
		n.rid = id.RepeaterID
	}
	if n.rid == 0 {
		n.rid = id.DMRID
	}
	if n.rid == 0 {
		return nil, errors.New("homebrew: repeater id required")
	}
	n.srcDefault = id.DMRID
	n.call = id.Callsign
	n.slot = optInt(o, "slot", 2)
	if n.mode == ctl.ModeTGIF || n.mode == ctl.ModeBeacon {
		// TGIF and Beacon are always timeslot 2 with no master options; a saved or sent
		// slot or options value has no effect.
		n.slot = 2
	}
	if n.slot != 1 && n.slot != 2 {
		return nil, fmt.Errorf("homebrew: bad slot %d", n.slot)
	}
	n.cc = optInt(o, "colour_code", 1)
	if n.mode != ctl.ModeTGIF && n.mode != ctl.ModeBeacon {
		n.opts = o["options"]
	}
	n.kerchunk = optBool(o, "tune_kerchunk", true)
	n.ipsc3 = n.mode == ctl.ModeDMR && optBool(o, "ipsc3", false)
	unlinkTG := 4000
	if n.mode == ctl.ModeBeacon || n.ipsc3 {
		// Beacon and IPSC3 take a key-up for a transmission only with voice
		// frames in it (IPSC3: a header and terminator may not link).
		n.kcSilence = optInt(o, "keyup_frames", BeaconKeyUpFrames)
	}
	if n.ipsc3 {
		unlinkTG = 400 // IPSC3's hangup; 4000 is "not a valid talkgroup" there
		n.linkGap = LinkGap
	}
	n.unlinkTG = uint32(optInt(o, "unlink_tg", unlinkTG))
	n.pingEvery = optMS(o, "ping_interval_ms", 5000)
	n.stepTO = optMS(o, "login_timeout_ms", 5000)
	n.bkMin = optMS(o, "backoff_min_ms", 1000)
	n.bkMax = optMS(o, "backoff_max_ms", 60000)
	n.rxTO = optMS(o, "rx_timeout_ms", 1500)
	n.rxAnySlot = optBool(o, "rx_any_slot", n.mode == ctl.ModeDMR || n.mode == ctl.ModeBeacon)
	if n.mode == ctl.ModeDMR || n.mode == ctl.ModeTGIF {
		n.arb = true
		h := optInt(o, "call_hang", DefaultCallHang)
		n.hangFor = time.Duration(min(max(h, 0), MaxCallHang)) * time.Second
	}
	slots := byte('4')
	if o["rf_slots"] == "3" && n.mode != ctl.ModeBeacon { // Beacon is timeslot 2 only, never on both slots
		n.dualSlot, n.rxAnySlot, slots = true, true, '3'
	}
	if o["rptc_slots"] == "3" {
		// A duplex hat that sends only one slot to this network: the login
		// says duplex, the slot handling stays as it is.
		slots = '3'
	}
	desc := o["description"]
	if desc == "" {
		desc = "nodespot"
	}
	n.missedMax = optInt(o, "missed_pongs", 3)
	n.stream = rand.Uint32()
	n.info = rptcInfo{
		ID: n.rid, Callsign: id.Callsign,
		RxFreq: uint32(optInt(o, "rx_freq", 0)), TxFreq: uint32(optInt(o, "tx_freq", 0)),
		Power: optInt(o, "power", 1), ColourCode: n.cc,
		Lat: optFloat(o, "latitude"), Lon: optFloat(o, "longitude"), Height: optInt(o, "height", 0), Location: o["location"], Description: desc,
		Slots: slots, URL: o["url"], Software: softwareID(), Package: packageID,
	}
	return n, nil
}

func optInt(o map[string]string, k string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(o[k])); err == nil {
		return v
	}
	return def
}

func optFloat(o map[string]string, k string) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(o[k]), 64); err == nil {
		return v
	}
	return 0
}

func optBool(o map[string]string, k string, def bool) bool {
	if v, err := strconv.ParseBool(strings.TrimSpace(o[k])); err == nil {
		return v
	}
	return def
}

func optMS(o map[string]string, k string, defMS int) time.Duration {
	v := optInt(o, k, defMS)
	if v <= 0 {
		v = defMS
	}
	return time.Duration(v) * time.Millisecond
}

func (n *Net) Mode() string         { return n.mode }
func (n *Net) Codec() network.Codec { return network.CodecAMBE }

// Status never includes the password.
func (n *Net) Status() ctl.NetStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	return ctl.NetStatus{Mode: n.mode, Available: true, Enabled: n.cfg.Enabled, Login: n.login, Detail: n.detail}
}

func (n *Net) setLogin(s ctl.LoginState, d string) {
	n.mu.Lock()
	n.login, n.detail = s, d
	sink := n.sink
	n.mu.Unlock()
	if sink != nil {
		sink.Login(s, d)
	}
}

// Run logs in and keeps the session alive until ctx ends.
func (n *Net) Run(ctx context.Context, s network.Sink) error {
	n.mu.Lock()
	n.sink, n.runCtx = s, ctx
	n.mu.Unlock()
	bk := n.bkMin
	timeouts := 0 // login timeouts in a row
	for ctx.Err() == nil {
		ok, err := n.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if !errors.Is(err, errLoginTimeout) || ok {
			// the master answered this session: a late packet of it must not
			// reach the next login, so that one takes a new port
			n.lport.Reset()
		}
		if ok { // was logged in: restart the backoff
			bk = n.bkMin
			timeouts = 0
		}
		if errors.Is(err, errLoginTimeout) && !ok {
			timeouts++
			if timeouts == 1 {
				// A master that misses one login (as BrandMeister sometimes
				// does right after a logout) is not an error yet: the
				// mode stays "logging in" for the next try.
				n.logf("no answer from the master %s, trying again", n.addr)
				n.setLogin(ctl.LoginPending, "")
				err = nil
			}
		} else if err != nil {
			timeouts = 0
		}
		if errors.Is(err, errPlanned) {
			// the operator retuned: log in again at once, quietly
			bk = n.bkMin
			continue
		}
		if errors.Is(err, errClosed) {
			n.setLogin(ctl.LoginFailed, "closed by master")
		} else if err != nil {
			n.setLogin(ctl.LoginFailed, err.Error())
		}
		t := time.NewTimer(bk)
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		}
		if bk *= 2; bk > n.bkMax {
			bk = n.bkMax
		}
	}
	n.settled()
	n.setLogin(ctl.LoginOff, "")
	n.mu.Lock()
	n.sink = nil
	n.mu.Unlock()
	return nil
}

var errClosed = errors.New("closed")

// errLoginTimeout ends a login the master did not answer in time. Nothing
// came back at all: not a refusal (that is a MSTNAK, see refusal).
var errLoginTimeout = errors.New("no answer from the master")

// errPlanned ends a session for a planned reconnect.
var errPlanned = errors.New("planned reconnect")

func (n *Net) send(b []byte) error {
	n.mu.Lock()
	c := n.conn
	n.mu.Unlock()
	if c == nil {
		return errors.New("homebrew: not connected")
	}
	_, err := c.Write(b)
	return err
}

func (n *Net) idPkt(tag string) []byte { return append([]byte(tag), be32(n.rid)...) }

// session is one connect+login+keepalive cycle. ok reports whether login
// completed.
func (n *Net) session(ctx context.Context) (ok bool, err error) {
	n.setLogin(ctl.LoginPending, "")
	select { // a request made before this login is moot: the target is set already
	case <-n.relogin:
	default:
	}
	c, err := n.lport.DialUDP(ctx, n.addr)
	if err != nil {
		return false, err
	}
	n.mu.Lock()
	n.conn = c
	n.mu.Unlock()
	pkts := make(chan []byte, 128)
	rctx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 2048)
		for {
			m, err := c.Read(buf)
			if err != nil {
				if rctx.Err() != nil {
					return
				}
				// ICMP unreachable etc: keep reading, timeouts handle it.
				time.Sleep(10 * time.Millisecond)
				continue
			}
			p := append([]byte(nil), buf[:m]...)
			select {
			case pkts <- p:
			case <-rctx.Done():
				return
			}
		}
	}()
	defer func() {
		if ok || n.isReady() {
			_ = n.send(n.idPkt("RPTCL"))
		}
		n.mu.Lock()
		n.conn, n.ready, n.linking = nil, false, false
		n.txCall = nil
		n.hang = [3]hangTG{}
		n.mu.Unlock()
		n.endRX(-1, 0)
		stop()
		c.Close()
		wg.Wait()
	}()

	_ = n.send(n.idPkt("RPTL"))
	st := stLogin
	deadline := time.NewTimer(n.stepTO)
	defer deadline.Stop()
	var ping *time.Ticker
	var pingC <-chan time.Time
	defer func() {
		if ping != nil {
			ping.Stop()
		}
	}()
	missed := 0
	for {
		select {
		case <-ctx.Done():
			return ok, nil
		case <-deadline.C:
			if st != stReady {
				return ok, errLoginTimeout
			}
		case <-n.relogin:
			if st == stReady {
				return ok, errPlanned
			}
		case <-pingC:
			if missed >= n.missedMax {
				return ok, errors.New("keepalive lost")
			}
			missed++
			_ = n.send(n.idPkt("RPTPING"))
		case p := <-pkts:
			switch {
			case hasTag(p, "MSTNAK"):
				if st == stReady {
					return ok, errors.New("master requested relogin")
				}
				return ok, errors.New(refusal(st))
			case hasTag(p, "MSTCL"):
				return ok, errClosed
			case hasTag(p, "MSTPONG"):
				missed = 0
			case hasTag(p, "RPTACK") && st != stReady:
				next, perr := n.advance(st, p)
				if perr != nil {
					return ok, perr
				}
				st = next
				resetTimer(deadline, n.stepTO)
				if st == stReady {
					ok = true
					n.mu.Lock()
					n.ready, n.linking = true, true
					n.loginN++
					// a new session: the master has no dynamic talkgroup left
					n.gone = [3]goneTG{}
					n.unwanted = [3]map[uint32]bool{}
					n.mu.Unlock()
					n.setLogin(ctl.LoginOK, "")
					ping = time.NewTicker(n.pingEvery)
					pingC = ping.C
					deadline.Stop()
					go n.relink()
				}
			case len(p) >= 4 && string(p[:4]) == "DMRD":
				n.handleDMRD(p)
			default:
				n.traceUnknown(p)
			}
		}
	}
}

// refusal names the login step a MSTNAK came back for.
func refusal(st stage) string {
	switch st {
	case stLogin:
		return "master refused the ID"
	case stAuth:
		return "master refused the password"
	case stConf:
		return "master refused the hotspot details"
	case stOpts:
		return "master refused the options"
	}
	return "login rejected"
}

func (n *Net) isReady() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ready
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

func hasTag(p []byte, tag string) bool { return len(p) >= len(tag) && string(p[:len(tag)]) == tag }

// advance handles a RPTACK in stage st and sends the next login packet.
func (n *Net) advance(st stage, p []byte) (stage, error) {
	switch st {
	case stLogin:
		if len(p) < 10 {
			return st, errors.New("bad challenge")
		}
		h := sha256.New()
		h.Write(p[6:10])
		h.Write([]byte(n.cfg.Password))
		pkt := append(n.idPkt("RPTK"), h.Sum(nil)...)
		return stAuth, n.send(pkt)
	case stAuth:
		info := n.info
		if n.cfg.Package != nil {
			if p := n.cfg.Package(); strings.HasPrefix(p, "MMDVM") {
				info.Package = p
			}
		}
		n.mu.Lock()
		info.Slots = n.slotsByte()
		n.mu.Unlock()
		return stConf, n.send(marshalRPTC(info))
	case stConf:
		if n.opts != "" {
			n.logf("login options: %s", RedactOptions(n.opts))
			return stOpts, n.send(append(n.idPkt("RPTO"), n.opts...))
		}
		return stReady, nil
	case stOpts:
		return stReady, nil
	}
	return st, nil
}

// slotsByte is the RPTC slots byte, as other hotspot software sends it:
// '4' for a simplex hotspot (masters accept both slot values from it), or '3'
// for a duplex hotspot that runs the network on both slots (rf_slots=3).
func (n *Net) slotsByte() byte { return n.info.Slots }

// ---- DMR packets ----

// nextSeq numbers the packets of a stream from 0, as other hotspot software does.
func (n *Net) nextSeq() byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.seq
	n.seq++
	return s
}

// newStream starts a stream: a new non-zero stream ID and sequence number 0.
func (n *Net) newStream() uint32 {
	n.stream++
	if n.stream == 0 {
		n.stream++
	}
	n.seq = 0
	return n.stream
}

func (n *Net) sendDMRD(d dmrd) error {
	d.Repeater = n.rid
	d.Seq = n.nextSeq()
	return n.send(d.marshal())
}

func (n *Net) failIfNotReady() error {
	if !n.ready {
		return errors.New("homebrew: not logged in")
	}
	return nil
}

// BeaconKeyUpFrames is the number of silence voice frames (20 ms each) between the header and the terminator of
// a Beacon key-up: two bursts, 120 ms of silence.
const BeaconKeyUpFrames = 6

// kerchunkTo sends a header and terminator to tg (Beacon: with kcSilence silence frames in between, a short
// transmission).
func (n *Net) kerchunkTo(tg uint32, slot int, private bool) error {
	// One kerchunk at a time: otherwise two streams share the sequence
	// counter and their frames interleave on the wire.
	n.kcMu.Lock()
	defer n.kcMu.Unlock()
	return n.kerchunkHeld(tg, slot, private)
}

// kerchunkHeld is kerchunkTo with kcMu held by the caller.
func (n *Net) kerchunkHeld(tg uint32, slot int, private bool) error {
	n.mu.Lock()
	if err := n.failIfNotReady(); err != nil {
		n.mu.Unlock()
		return err
	}
	src := n.srcDefault
	if src == 0 {
		src = n.rid
	}
	tx := n.newTXLocked(0, src, tg, private)
	n.keyedLocked(slot, tg, private)
	n.mu.Unlock()
	n.trace("beacon key-up dst=%d slot=%d src=%d private=%t unlink=%t", tg, slot, src, private, tg == n.unlinkTG && !private)
	if err := n.sendFrames(*tx, slot, tx.tx.Start()); err != nil {
		return err
	}
	for i := 0; i < n.kcSilence; i++ {
		if err := n.sendFrames(*tx, slot, tx.tx.Write(dmr.SilenceAMBE)); err != nil {
			return err
		}
	}
	err := n.sendFrames(*tx, slot, tx.tx.End())
	if n.ipsc3 {
		n.mu.Lock()
		n.keyEnd[n.rxKey(slot)] = n.clock()
		n.mu.Unlock()
	}
	return err
}

// relink re-applies the tuned TG after a (re)login: the master forgets
// dynamic TGs when the session ends. It runs once per login: the first
// relink() after it takes the targets, and a later one (a login that ended
// before its relink ran) does nothing. On IPSC3 it is the one sender of the
// tunes after a login (linking): it holds kcMu from taking the targets to
// its last key-up, so a tune made after it took them is keyed after them.
func (n *Net) relink() {
	defer n.settled()
	type key struct {
		tg      uint32
		slot    int
		private bool
	}
	n.kcMu.Lock()
	defer n.kcMu.Unlock()
	n.mu.Lock()
	if !n.linking {
		n.mu.Unlock()
		return
	}
	n.linking = false
	var links []ctl.Target
	if n.dualSlot {
		for s := 1; s <= 2; s++ {
			if t := n.slotT[s]; t != nil {
				tt := *t
				tt.Slot = s
				links = append(links, tt)
			}
		}
	}
	if len(links) == 0 && n.target != nil {
		tt := *n.target
		tt.Slot = n.slot
		links = append(links, tt)
	}
	var keys []key
	if n.kerchunk {
		for _, t := range links {
			tg, private := n.relinkTGLocked(t.Slot, t, n.fresh[n.rxKey(t.Slot)])
			if tg == 0 {
				continue
			}
			// Counted keyed now, so a tune or call made before the key-up
			// goes out does not key it again.
			n.keyedLocked(t.Slot, tg, private)
			keys = append(keys, key{tg, t.Slot, private})
		}
	}
	n.fresh = [3]bool{}
	n.mu.Unlock()
	for _, k := range keys {
		_ = n.kerchunkHeld(k.tg, k.slot, k.private)
	}
}

// relinkTGLocked is what relink() keys for t on slot (0: nothing), and
// whether it is a private call. fresh is a tune made at the login (IPSC3):
// it is keyed as Tune keys it. Otherwise the link is carried over from
// before the login: a private call and a dynamic talkgroup are keyed again,
// except on IPSC3 one whose link has lapsed or that is up on this session
// already (a call keyed it, or the server is sending it).
func (n *Net) relinkTGLocked(slot int, t ctl.Target, fresh bool) (uint32, bool) {
	switch {
	case t.Private:
		return t.TG, true
	case n.ipsc3 && fresh:
		return n.ipsc3TGLocked(slot, t.TG), false
	case !n.relinkLocked(slot, t) || n.statics.Has(slot, t.TG):
		return 0, false
	}
	if c := n.camps[n.rxKey(slot)]; n.ipsc3 && c.tg == t.TG && c.login == n.loginN {
		return 0, false
	}
	return t.TG, false
}

// settled ends the wait of WaitTuned: the master is logged in again and
// the target is linked.
func (n *Net) settled() {
	n.mu.Lock()
	ch := n.settle
	n.settle = nil
	n.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// WaitTuned blocks while a retune is still re-logging in to the master
// (DMR - Other drops a talkgroup only with a fresh login), so that a call
// sent next goes out on the new session, after the link.
func (n *Net) WaitTuned(ctx context.Context) error {
	n.mu.Lock()
	ch := n.settle
	n.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Tune remembers the target and, if tune_kerchunk, links the dynamic TG by
// sending a short header+terminator to it. A talkgroup that is a known static
// on the slot gets none: the master already sends it, and a kerchunk would be
// a keyup on it (in its last heard, or doubling a call in progress). With
// dualSlot a target with a slot replaces only that slot's target: the other
// slot stays tuned.
//
// On IPSC3 a tune made while not logged in, or at the login before relink()
// has run, only records the target: relink() sends it.
func (n *Net) Tune(ctx context.Context, t ctl.Target) error {
	n.mu.Lock()
	old := n.target
	tt := t
	if t.Slot == 1 || t.Slot == 2 {
		if n.dualSlot {
			old = n.slotT[t.Slot]
			n.slotT[t.Slot] = &tt
		}
		n.slot = t.Slot
	}
	n.target = &tt
	slot := n.slot
	n.gone[n.rxKey(slot)] = goneTG{}
	n.hang[n.rxKey(slot)] = hangTG{}
	if n.dualSlot && slot != 1 && slot != 2 {
		n.unwanted = [3]map[uint32]bool{}
	} else {
		n.unwanted[n.rxKey(slot)] = nil
	}
	if n.ipsc3 && (!n.ready || n.linking) {
		// relink() sends it after the login
		n.fresh[n.rxKey(slot)] = t.Private || !n.liveLocked(slot, t.TG)
		n.mu.Unlock()
		return nil
	}
	// DMR+ keeps a talkgroup the operator activated for about 15 minutes and
	// ignores the unlink for it; a fresh login drops it. So a retune from one
	// talkgroup to another logs in again, and relink() tunes the new one.
	// A static was never activated (no kerchunk), so leaving it needs no login.
	static := !t.Private && n.statics.Has(slot, t.TG)
	reconnect := n.mode == ctl.ModeDMR && !n.ipsc3 && n.ready && old != nil && !old.Private && old.TG != 0 &&
		!t.Private && t.TG != old.TG && !n.statics.Has(slot, old.TG)
	if reconnect && n.settle == nil {
		n.settle = make(chan struct{})
	}
	if n.ipsc3 && !t.Private {
		tg := uint32(0)
		if n.kerchunk {
			tg = n.ipsc3TGLocked(slot, t.TG)
		}
		n.mu.Unlock()
		if tg == 0 {
			return nil
		}
		if err := n.kerchunkTo(tg, slot, false); err != nil && n.isReady() {
			return err
		}
		return nil
	}
	n.mu.Unlock()
	if reconnect {
		select {
		case n.relogin <- struct{}{}:
		default:
		}
		return nil
	}
	if !n.kerchunk || static {
		return nil
	}
	if err := n.kerchunkTo(t.TG, slot, t.Private); err != nil && n.isReady() {
		return err
	}
	return nil // not logged in yet: relink() does it after login
}

// Forget forgets the target without sending anything: no kerchunk to
// unlink_tg, which BrandMeister answers with a spoken "not linked". The
// caller has already cleared the master's side (the BrandMeister API's drop
// of the dynamic talkgroups).
func (n *Net) Forget(_ context.Context) error {
	n.mu.Lock()
	ends := n.goneAllLocked()
	n.target = nil
	n.slotT = [3]*ctl.Target{}
	n.mu.Unlock()
	n.endGone(ends)
	return nil
}

// Unlink forgets the target and sends a kerchunk to unlink_tg (default
// 4000), with dualSlot on each slot that was tuned.
func (n *Net) Unlink(ctx context.Context) error {
	n.mu.Lock()
	slots := []int{n.slot}
	if n.dualSlot && (n.slotT[1] != nil || n.slotT[2] != nil) {
		slots = slots[:0]
		for s := 1; s <= 2; s++ {
			if n.slotT[s] != nil {
				slots = append(slots, s)
			}
		}
	}
	ends := n.goneAllLocked()
	n.target = nil
	n.slotT = [3]*ctl.Target{}
	n.mu.Unlock()
	n.endGone(ends)
	if n.unlinkTG == 0 || !n.isReady() {
		return nil
	}
	var err error
	for _, s := range slots {
		err = errors.Join(err, n.kerchunkTo(n.unlinkTG, s, false))
	}
	return err
}

// UnlinkIdle sends a group call to unlink_tg (default 4000) on slot, the same
// call Unlink and UnlinkSlot send, a short header and terminator, and forgets nothing: the target stays as it
// is. TGIF keeps the last link of an ID and slot across logins; this call
// clears it. The frames are written to the socket before it returns, so a
// logout sent next follows them on the wire. With no unlink_tg or no login it
// sends nothing.
func (n *Net) UnlinkIdle(_ context.Context, slot int) error {
	if n.unlinkTG == 0 || !n.isReady() || (slot != 1 && slot != 2) {
		return nil
	}
	return n.kerchunkTo(n.unlinkTG, slot, false)
}

// dropSlot forgets the target of slot (dualSlot); the other slot's target,
// if any, becomes the current one. Without dualSlot it forgets the target.
// It reports whether slot had a target.
func (n *Net) dropSlot(slot int) bool {
	n.mu.Lock()
	if !n.dualSlot || (slot != 1 && slot != 2) {
		had := n.target != nil
		ends := n.goneAllLocked()
		n.target = nil
		n.slotT = [3]*ctl.Target{}
		n.mu.Unlock()
		n.endGone(ends)
		return had
	}
	had := n.slotT[slot] != nil
	n.hang[n.rxKey(slot)] = hangTG{}
	ends := n.goneLocked(slot, n.slotT[slot], nil)
	n.slotT[slot] = nil
	n.target = n.slotT[3-slot]
	if n.target != nil {
		n.slot = 3 - slot
	}
	n.mu.Unlock()
	n.endGone(ends)
	return had
}

// goneLocked remembers t, unlinked on slot, as gone (DMR group talkgroups
// only) and appends to ends the call being received on it, which endGone
// ends: the master may keep sending it until the talker lets go.
func (n *Net) goneLocked(slot int, t *ctl.Target, ends []goneEnd) []goneEnd {
	if n.mode != ctl.ModeDMR || t == nil || t.Private || t.TG == 0 {
		return ends
	}
	k := n.rxKey(slot)
	n.hang[k] = hangTG{}
	g := goneTG{tg: t.TG}
	if rc := n.rx[k]; rc != nil && rc.dst == t.TG {
		g.stream = rc.stream
		ends = append(ends, goneEnd{k, rc.stream})
	}
	n.gone[k] = g
	return ends
}

// goneAllLocked is goneLocked for every tuned slot (or the single target).
func (n *Net) goneAllLocked() []goneEnd {
	var ends []goneEnd
	n.hang = [3]hangTG{}
	if n.dualSlot && (n.slotT[1] != nil || n.slotT[2] != nil) {
		for s := 1; s <= 2; s++ {
			ends = n.goneLocked(s, n.slotT[s], ends)
		}
		return ends
	}
	return n.goneLocked(n.slot, n.target, ends)
}

type goneEnd struct {
	k      int
	stream uint32
}

// endGone ends the received calls goneLocked collected (without n.mu).
func (n *Net) endGone(ends []goneEnd) {
	for _, e := range ends {
		n.endRX(e.k, e.stream)
	}
}

// ForgetSlot forgets the target of one slot without sending anything (see
// Forget); the other slot stays tuned.
func (n *Net) ForgetSlot(_ context.Context, slot int) error {
	n.dropSlot(slot)
	return nil
}

// UnlinkSlot forgets the target of one slot and sends a kerchunk to
// unlink_tg on that slot; the other slot stays tuned.
func (n *Net) UnlinkSlot(_ context.Context, slot int) error {
	if !n.dualSlot || (slot != 1 && slot != 2) {
		return n.Unlink(context.Background())
	}
	n.dropSlot(slot)
	if n.unlinkTG == 0 || !n.isReady() {
		return nil
	}
	return n.kerchunkTo(n.unlinkTG, slot, false)
}

// ReleaseSlot forgets the target of slot (every target when slot is not 1
// or 2, or without dualSlot) without telling the master and without marking
// it gone: the tune has lapsed, the talkgroup may still be linked on the
// master and plays again like any other call (network.Releaser). A call
// hang keeps running: a net still on the talkgroup holds the slot a little
// longer, then it is open.
func (n *Net) ReleaseSlot(_ context.Context, slot int) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.dualSlot || (slot != 1 && slot != 2) {
		n.target = nil
		n.slotT = [3]*ctl.Target{}
		n.unwanted = [3]map[uint32]bool{}
		return nil
	}
	n.slotT[slot] = nil
	n.target = n.slotT[3-slot]
	if n.target != nil {
		n.slot = 3 - slot
	}
	n.unwanted[n.rxKey(slot)] = nil
	return nil
}

// HangTG reports the call hang of slot (network.Hanger): the talkgroup of
// the group call that ended last there, its slot, and how long only it
// still plays. tg is 0 when no hang is running.
func (n *Net) HangTG(slot int) (tg uint32, tgSlot int, left time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	h := n.hang[n.rxKey(slot)]
	left = time.Until(h.until)
	if h.tg == 0 || left <= 0 {
		return 0, 0, 0
	}
	return h.tg, h.slot, left
}

// StartHang starts the call hang of tg on slot with no call
// (network.HangStarter).
func (n *Net) StartHang(slot int, tg uint32) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := n.rxKey(slot)
	if !n.arb || n.hangFor <= 0 || tg == 0 || n.rx[k] != nil || n.tunedLocked(slot) != 0 {
		return false
	}
	now := time.Now()
	if h := n.hang[k]; h.tg != 0 && now.Before(h.until) {
		return false
	}
	n.hang[k] = hangTG{tg: tg, slot: slot, until: now.Add(n.hangFor)}
	return true
}

// HangAired restarts the call hang that call started (network.HangAirer)
// from at, when the call finished playing on the node's radio: the hang
// then runs its full length after the last word the radio played, not after
// the master's end of the call, which the radio plays out later (the hat's
// buffer, the leveler's hold). It only moves the end later, and changes
// nothing when another call started a hang since, the slot was tuned or
// logged in again (which clears the hang), or a call to another talkgroup
// is arriving on the slot.
func (n *Net) HangAired(call uint64, at time.Time) {
	if call == 0 {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for k := range n.hang {
		h := &n.hang[k]
		if h.tg == 0 || h.call != call {
			continue
		}
		if rc := n.rx[k]; rc != nil && (rc.private || rc.dst != h.tg) {
			return
		}
		if u := at.Add(n.hangFor); u.After(h.until) {
			h.until = u
		}
		return
	}
}

var (
	_ network.HangAirer    = (*Net)(nil)
	_ network.HangStarter  = (*Net)(nil)
	_ network.SlotUnlinker = (*Net)(nil)
	_ network.IdleUnlinker = (*Net)(nil)
	_ network.Releaser     = (*Net)(nil)
	_ network.Hanger       = (*Net)(nil)
	_ network.Camper       = (*Net)(nil)
)

// SetLogger sets the logger of the login options line (the node's logger).
func (n *Net) SetLogger(l *slog.Logger) { n.log.Store(l) }

// SetLabel sets the prefix of that line, such as the connection's mode ID.
func (n *Net) SetLabel(s string) { n.label.Store(&s) }

// trace logs one line of the Beacon traffic trace (Beacon only; the line has no prefix).
func (n *Net) trace(format string, a ...any) {
	if n.mode != ctl.ModeBeacon {
		return
	}
	if l := n.log.Load(); l != nil {
		l.Info(fmt.Sprintf(format, a...))
	}
}

// traceUnknown logs, once per type, a packet of the master that Beacon does not use. Only the type (letters
// of the tag) and the length are logged, never the payload.
func (n *Net) traceUnknown(p []byte) {
	if n.mode != ctl.ModeBeacon {
		return
	}
	tag := make([]byte, 0, 8)
	for _, c := range p {
		if len(tag) == 8 || c < 'A' || c > 'Z' {
			break
		}
		tag = append(tag, c)
	}
	k := string(tag)
	if k == "" {
		k = "?"
	}
	if n.unkLogged == nil {
		n.unkLogged = map[string]bool{}
	}
	if n.unkLogged[k] {
		return
	}
	n.unkLogged[k] = true
	n.trace("beacon rx unexpected packet type=%s len=%d", k, len(p))
}

func (n *Net) logf(format string, a ...any) {
	l := n.log.Load()
	if l == nil {
		return
	}
	label := n.mode
	if p := n.label.Load(); p != nil && *p != "" {
		label = *p
	}
	l.Info(label + ": " + fmt.Sprintf(format, a...))
}

// RedactOptions is the login OPTIONS string with the value of PASS hidden, for logs: "TS2=91;PASS=<redacted>".
func RedactOptions(s string) string {
	parts := strings.Split(s, ";")
	for i, f := range parts {
		if k, _, ok := strings.Cut(f, "="); ok && strings.EqualFold(strings.TrimSpace(k), "pass") {
			parts[i] = strings.TrimSpace(k) + "=<redacted>"
		} else if ok && strings.EqualFold(strings.TrimSpace(k), "dashboardtoken") {
			parts[i] = strings.TrimSpace(k) + "=<redacted>" // IPSC3's dashboard secret
		}
	}
	return strings.Join(parts, ";")
}
