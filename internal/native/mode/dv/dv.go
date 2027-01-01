package dv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Timing defaults, the same as the DV module's.
const (
	DefaultRxSilence = 1500 * time.Millisecond // a received call with no voice this long ends
	DefaultTxTimeout = 300 * time.Millisecond  // a transmission with no audio this long ends
	DefaultLoginWait = 12 * time.Second        // how long a connect shows "waiting for login" before an error
	stopWait         = 3 * time.Second
	// unlinkWait bounds the TGIF calls to TG 4000 (at login and
	// before the logout), so a stuck network never holds up the loop or a stop.
	unlinkWait = 2 * time.Second
	// bmLoginDropWait bounds the BrandMeister API drop of an idle slot at login.
	bmLoginDropWait = 10 * time.Second
	// settleWait bounds how long a call after an RF retune waits for the
	// network to finish tuning (a master that is logged in to again).
	settleWait = 3 * time.Second
)

// Talkgroups with a meaning of their own for a call from RF.
const (
	unlinkTG = 4000 // an RF call to it unlinks, as the UI's unlink does
	parrotTG = 9990 // the parrot: a private call, never a retune
)

// Options are injectable for tests. Zero values use the real thing.
type Options struct {
	// NewNetwork builds the network client; default network.New.
	NewNetwork func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error)
	// AMBE is the AMBE vocoder; default Env.AMBE.
	AMBE      vocoder.AMBE
	NewIMBE   func() vocoder.IMBE
	NewCodec2 func() vocoder.Codec2
	NewDStar  func() vocoder.DStarCodec // used when no AMBE-3000 chip codes D-Star
	RxSilence time.Duration
	TxTimeout time.Duration
	LoginWait time.Duration
	// Tick is the housekeeping interval (20 ms).
	Tick time.Duration
	// TuneHold is how long a dynamic tune of a mode with timeslot
	// arbitration lasts without a keyup or a new tune (DefaultTuneHold;
	// < 0: forever).
	TuneHold time.Duration
	// VoiceHold, when not 0, replaces the Tune hold setting (KeyTuneHold)
	// for a tune held by voice (< 0: forever); tests set it.
	VoiceHold time.Duration
}

// netEvent is what the network's Sink reports, queued for the mode's loop.
type netEvent struct {
	gen    uint64
	hdr    *network.CallHeader
	frame  *network.VoiceFrame
	end    bool
	call   uint64
	login  bool
	state  ctl.LoginState
	detail string
}

type job struct {
	call  uint64
	seq   uint32
	codec network.Codec
	pcm   audio.Frame
	data  []byte
	end   bool
	start *network.CallHeader // the first frame of a transmission: StartTX first
	raw   bool                // data is already coded (frame passthrough)
	pkt   *network.PacketInfo // a received packet's first frame, of a network that follows the numbers
	fill  bool                // a silent frame the network put in the place of a lost one (network.VoiceFrame.Fill)
	tap   bool                // a received frame decoded for the listen tap only (frames on)
	only  bool                // start only, no voice frame (SendHeader)
	wait  bool                // the call follows an RF retune: let the network finish tuning before StartTX
	// session is the link session the coded call was keyed in, when the
	// network has sessions (bound; network.SessionTX): set on its start.
	session uint64
	bound   bool
}

type sink struct {
	m   *Mode
	gen uint64
}

func (s sink) push(ev netEvent) {
	ev.gen = s.gen
	select {
	case s.m.netEv <- ev:
	default: // never block the network
	}
}

func (s sink) Header(h network.CallHeader) { s.push(netEvent{hdr: &h}) }
func (s sink) Voice(f network.VoiceFrame) {
	f.Data = append([]byte(nil), f.Data...)
	s.push(netEvent{frame: &f})
}
func (s sink) End(c uint64) { s.push(netEvent{end: true, call: c}) }
func (s sink) Login(st ctl.LoginState, d string) {
	s.push(netEvent{login: true, state: st, detail: d})
}

// Mode is one DV network as a node mode.
type Mode struct {
	mode.Base

	d    def
	env  mode.Env
	s    mode.Settings
	cfg  ctl.NetConfig
	id   ctl.Identity
	opt  Options
	ambe vocoder.AMBE

	netEv  chan netEvent
	enc    chan job
	dec    chan job
	frameC chan mode.FrameEvent

	mu  sync.Mutex
	gen uint64
	// linked is when the link last changed (a start, a tune, an unlink, a
	// stop): an RF call the radio keyed up before it goes nowhere
	// (network.CallHeader.Keyed).
	linked   time.Time
	n        network.Network
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	loggedIn bool
	loginAt  time.Time // when a connect started waiting for the login
	target   *mode.Target
	nt       ctl.Target
	pending  bool // target set, Tune not yet done (waiting for login)
	// tuneSt is whether the network took target (tuneOK), is still being
	// tuned to it (tuneLinking) or refused it (tuneFailed); tuneGen
	// numbers that tune (tuneSeq). Only a target the network took is
	// transmitted to (tuneReadyLocked): a Connect publishes its target
	// before the network is tuned, and a Tune that fails leaves the network
	// on its old link, which the node no longer reports.
	tuneSt  tuneState
	tuneGen uint64
	tuneSeq uint64
	nextID  uint64

	// perSlot: a DMR mode on both slots of a duplex hat (Env.RFBothSlots,
	// no Timeslots limit) keeps one tune per slot in tunes; target and nt
	// are then the slot tuned last. Set by New.
	perSlot bool
	tunes   map[int]slotTune
	// drops are the BrandMeister API drops of idle slots started by a login.
	drops map[int]*loginDrop

	// TX (local transmission), guarded by mu.
	tx     uint64 // call id, 0 = none
	txSlot int    // the slot it goes out on
	txSeq  uint32
	txLast time.Time
	// refused is the transmission whose frame the vocoder refused, and
	// refusedWhy why (vocoder.ErrPinned, vocoder.ErrUnsupported): TxRefused.
	refused    uint64
	refusedWhy error
	// onRetune is told of a retune or unlink that an RF call caused;
	// onSlotRetune too, with the slot (preferred when set).
	onRetune     func(*mode.Target)
	onSlotRetune func(int, *mode.Target)
	// rfTalk is true while the transmission is an RF call's (SendHeader)
	// and its talker is shown; rfSlot is its slot.
	rfTalk bool
	rfSlot int

	// dynamic: a Homebrew connection to a BrandMeister master, where a
	// talkgroup that was keyed up is dynamic (dyn, guarded by mu).
	dynamic bool
	dyn     dynamicTimer
	// wantFacts: the network did not play a call since BMWantFacts was last
	// asked.
	wantFacts bool

	// frames: received calls go to frameC as coded frames, not to the
	// decoder (guarded by mu).
	frames bool
	// listenTap and listenWant are the browser's Listen of D-Star
	// (SetListenTap): with a tap, a call is decoded for it only.
	listenTap  func(call uint64, f *audio.Frame)
	listenWant func() bool
	netTap     atomic.Pointer[NetTap] // the D-Star test recorder (nettap.go)
	qual       quality
	muted      bool // in the background (SetMuted): received voice is dropped undecoded

	// RX (network calls), guarded by mu: one per slot with perSlot (index
	// 1 and 2, see rxKey), else at index 0.
	rx [3]rxState

	// The timeslot arbitration (timeslot.go), guarded by mu. held is, per
	// rx index, when its tune was made, last keyed up, or (a tune held by
	// voice, voiceHoldLocked) last carried a call with speech; hangTuning is
	// set while a keyup tunes the call hang's (or the only static's)
	// talkgroup (hangTune, with its slot); noTuneNoted, once a transmission
	// with nothing to go to was told so (NoTuneNote). tgifStatics are the
	// TGIF statics the node read through the TGIF API (TGIFStatics; not
	// Known without a token).
	held        [3]time.Time
	hangTuning  bool
	hangTune    mode.Target
	tgifStatics network.Statics
	lapseAt     time.Time // lapsedLocked's last check
	// netCalls maps our recent call ids to the network's (a ring), for
	// CallAired: the radio plays a call out after the network ended it.
	netCalls    [8]idPair
	netCallN    int
	noTuneNoted bool
	// ipsc3 is set for a DMR+ connection to an IPSC3 server (ipsc3.go),
	// srv is what is known of the server, looked up again now and then
	// (srvAt); campAt, campNote and linkDown are campCheck's last look,
	// the note it set and the tunes whose link is down.
	ipsc3    bool
	srv      atomic.Pointer[mode.IPSC3Server]
	srvAt    time.Time
	campAt   time.Time
	campNote string
	linkDown []mode.LinkDown
	linkUp   []mode.LinkUp
}

// rxState is one received network call.
type rxState struct {
	call uint64 // the network's call id
	id   uint64 // our call id
	last time.Time
	on   bool
	hdr  network.CallHeader // the call's header with Call = id, replayed when the mode comes out of the background
	// stale: the call was ended here for RxSilence, not by the network.
	// The network may still be in it (its own silence timer runs
	// separately), so a later frame of the same call starts it again.
	stale bool
	// tail is our id of the last call when its network ended it: the frames
	// of it that still wait for the vocoder are played (rxPlays). Any other
	// end, a tune or a transmission, drops them.
	tail uint64
}

// idPair is one of our call ids and the network's call id of that call.
type idPair struct{ id, call uint64 }

// slotTune is the tune of one slot of a mode on both slots (perSlot), and
// whether the network took it (Mode.tuneSt, numbered gen).
type slotTune struct {
	t   mode.Target
	nt  ctl.Target
	st  tuneState
	gen uint64
}

// tuneState is whether the network took a target (Mode.tuneSt).
type tuneState uint8

const (
	tuneOK      tuneState = iota // tuned, or nothing to tune
	tuneLinking                  // published, the network's Tune not done
	tuneFailed                   // the network's Tune refused it
)

var (
	_ mode.Mode        = (*Mode)(nil)
	_ mode.FrameMode   = (*Mode)(nil)
	_ mode.Retuner     = (*Mode)(nil)
	_ mode.SlotRetuner = (*Mode)(nil)
)

// OnSlotRetune is OnRetune with the slot the RF call retuned or unlinked
// (1 or 2 on a mode with a tune per slot, else 0).
func (m *Mode) OnSlotRetune(f func(int, *mode.Target)) {
	m.mu.Lock()
	m.onSlotRetune = f
	m.mu.Unlock()
}

// PerSlot reports whether the mode keeps one tune per slot: a DMR mode on
// both slots of a duplex hat with no Timeslots limit.
func (m *Mode) PerSlot() bool { return m.perSlot }

// rxKey is the index in rx of a network call on slot.
func (m *Mode) rxKey(slot int) int {
	if m.perSlot && (slot == 1 || slot == 2) {
		return slot
	}
	return 0
}

// OnRetune sets the function called after an RF call retuned the mode (the
// new target) or unlinked it (nil), so the node can remember it like a tune
// made from the UI.
func (m *Mode) OnRetune(f func(*mode.Target)) {
	m.mu.Lock()
	m.onRetune = f
	m.mu.Unlock()
}

// New builds the DV mode name from its settings.
func New(name string, env mode.Env, s mode.Settings, opt Options) (*Mode, error) {
	d, ok := lookupDef(name)
	if !ok {
		return nil, fmt.Errorf("dv: unknown mode %q", name)
	}
	cfg, id, err := d.netConfig(env, s)
	if err != nil {
		return nil, err
	}
	if opt.NewNetwork == nil {
		opt.NewNetwork = network.New
	}
	if opt.NewIMBE == nil {
		opt.NewIMBE = func() vocoder.IMBE { return imbe.NewCodec() }
	}
	if opt.NewCodec2 == nil {
		opt.NewCodec2 = func() vocoder.Codec2 { return vocoder.NewCodec2() }
	}
	if opt.NewDStar == nil {
		opt.NewDStar = func() vocoder.DStarCodec { return vocoder.NewAMBE2400() }
	}
	if opt.RxSilence <= 0 {
		opt.RxSilence = DefaultRxSilence
	}
	if opt.TxTimeout <= 0 {
		opt.TxTimeout = DefaultTxTimeout
	}
	if opt.LoginWait <= 0 {
		opt.LoginWait = DefaultLoginWait
	}
	if opt.Tick <= 0 {
		opt.Tick = audio.FrameDuration
	}
	if opt.TuneHold == 0 {
		opt.TuneHold = DefaultTuneHold
	}
	m := &Mode{d: d, env: env, s: s.Clone(), cfg: cfg, id: id, opt: opt,
		netEv: make(chan netEvent, 512), enc: make(chan job, 64), dec: make(chan job, 64),
		frameC: make(chan mode.FrameEvent, 256)}
	m.dynamic = d.homebrewBM(env, s) || d.bmMaster(env, s)
	if srv, ok := d.ipsc3(env, s); ok {
		m.ipsc3 = true
		m.srv.Store(&srv)
	}
	m.perSlot = env.RFBothSlots && env.RFSlot == 0 && d.login && d.target == targetTG
	title := d.title
	if env.Title != "" && mode.IsDMRPlus(name) {
		title = env.Title
	}
	m.Init(d.name, title, env.Clock())
	m.SetSlotTalkers(m.perSlot)
	return m, nil
}

func (m *Mode) vocoder() vocoder.AMBE {
	if m.opt.AMBE != nil {
		return m.opt.AMBE
	}
	if m.env.AMBE != nil {
		return m.env.AMBE
	}
	return nil
}

// dstarVocoder is the mode's AMBE vocoder when it may also code D-Star (an
// AMBE-3000 chip; see dstarRefused), else nil.
func (m *Mode) dstarVocoder() vocoder.AMBE {
	for _, a := range []vocoder.AMBE{m.opt.AMBE, m.env.AMBE} {
		if _, ok := a.(vocoder.DStar); ok {
			return a
		}
	}
	return nil
}

// dstarRefused reports whether ambe turned out not to code D-Star.
func dstarRefused(ambe vocoder.AMBE) bool {
	r, ok := ambe.(vocoder.DStarRefuser)
	return ok && r.DStarRefused() != nil
}

// Start builds a fresh network client and runs it. A DMR network logs in
// to its master; the others wait for a target.
func (m *Mode) Start(context.Context) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return nil
	}
	n, err := m.opt.NewNetwork(m.cfg, m.id)
	if err != nil {
		m.mu.Unlock()
		m.SetState(mode.StateError, "", err.Error())
		return fmt.Errorf("%s: %w", m.d.title, err)
	}
	// A network that has log lines (BrandMeister, M17) logs to the node's
	// logger; its debug lines show with the node's -debug flag.
	if l, ok := n.(interface{ SetLogger(*slog.Logger) }); ok {
		l.SetLogger(m.env.Logger())
	}
	if l, ok := n.(interface{ SetLabel(string) }); ok {
		l.SetLabel(m.d.name)
	}
	// A DMR network plays a group call only when it is tuned or static on
	// its slot, once it knows the statics.
	if ss, ok := n.(network.StaticsSetter); ok {
		ss.OnUnwanted(m.unwanted)
		ss.SetStatics(m.staticsLocked())
	}
	m.campTimeouts(n)
	// A call with speech on a tuned static (any TGIF tune) restarts its hold.
	if st, ok := n.(network.SpeechTeller); ok {
		st.OnSpeechCall(func(slot int, tg uint32) { m.heardSpeech(n, slot, tg) })
	}
	m.gen++
	gen := m.gen
	m.n = n
	m.linked = m.Now()
	m.loggedIn = !m.d.login
	switch n.Codec() {
	case network.CodecAMBE:
		m.ambe = m.vocoder()
	case network.CodecDStar:
		// Nil without an AMBE-3000 chip: the software vocoder (dstarState)
		// codes then.
		m.ambe = m.dstarVocoder()
	}
	// The goroutines keep their own copy of the vocoder: Stop clears the
	// field, and a goroutine that outlives Stop's wait must not see nil.
	ambe := m.ambe
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.mu.Unlock()

	if m.d.login {
		m.SetState(mode.StateStarting, "logging in", "")
	} else {
		m.SetState(mode.StateReady, "", "")
	}
	m.wg.Add(4)
	go func() {
		defer m.wg.Done()
		if err := n.Run(ctx, sink{m, gen}); err != nil && ctx.Err() == nil {
			m.env.Logger().Warn(m.d.name+": network stopped", "err", err)
			m.SetState(mode.StateError, "", err.Error())
		}
	}()
	go m.loop(ctx, gen)
	go m.encoder(ctx, n, ambe)
	go m.decoder(ctx, ambe)
	return nil
}

// Connect tunes the network to t. A DMR network that has not logged in
// yet tunes once it has.
func (m *Mode) Connect(ctx context.Context, t mode.Target) error {
	if m.env.RFBothSlots && m.env.RFSlot != 0 {
		t.Slot = m.env.RFSlot // one slot only: a target's own slot does not count
	}
	if m.perSlot && t.Slot != 1 && t.Slot != 2 {
		if tg, err := strconv.ParseUint(strings.TrimSpace(t.ID), 10, 32); err == nil && m.ipsc3Slot(uint32(tg)) != 0 {
			t.Slot = m.ipsc3Slot(uint32(tg)) // IPSC3: the talkgroup's own slot
		}
	}
	if m.perSlot && t.Slot != 1 && t.Slot != 2 {
		// No slot named: the slot tuned last, else TS2.
		m.mu.Lock()
		t.Slot = 2
		if m.target != nil && (m.nt.Slot == 1 || m.nt.Slot == 2) {
			t.Slot = m.nt.Slot
		}
		m.mu.Unlock()
	}
	nt, err := m.d.netTarget(m.s, m.cfg, t)
	if err != nil {
		return fmt.Errorf("%s: %w", m.d.title, err)
	}
	if _, msg := m.slotBlock(nt.TG, nt.Private, nt.Slot); msg != "" && m.d.target == targetTG {
		return &mode.SlotBlockedError{Msg: msg}
	}
	if msg := m.ipsc3Refuse(nt.TG, nt.Private); msg != "" {
		return fmt.Errorf("%s: %s", m.d.title, msg)
	}
	if t.Name == "" {
		t.Name = nt.Name
	}
	if m.d.target == targetDStar {
		t.ID = nt.Room // "REF050 C", however it was typed
	}
	t.Private = nt.Private // the reported target agrees (BrandMeister's Parrot)
	m.mu.Lock()
	if m.cancel == nil {
		m.mu.Unlock()
		return fmt.Errorf("%s: mode is not started", m.d.title)
	}
	n, in := m.n, m.loggedIn
	tt := t
	m.target, m.nt = &tt, nt
	m.linked = m.Now()
	// Nothing is sent to tt until the network has taken it (tune): until
	// then the network is still on its old link, and after a failed Tune
	// it stays there.
	m.tuneSeq++
	gen := m.tuneSeq
	m.tuneSt, m.tuneGen = tuneLinking, gen
	if m.perSlot {
		// Only this slot's tune changes; the other slot stays linked.
		if m.tunes == nil {
			m.tunes = map[int]slotTune{}
		}
		m.tunes[nt.Slot] = slotTune{t: tt, nt: nt, st: tuneLinking, gen: gen}
	}
	m.pending = !in
	if !in {
		m.loginAt = m.Now()
	}
	m.holdLocked(nt.Slot)
	m.mu.Unlock()
	m.noteTune(nt.Slot)
	m.cutRXForTune(nt)
	m.SetTarget(&tt)
	m.SetNote("")
	if !in {
		if m.clientRelinks(n) {
			// IPSC3: the client sends it after the login (relink); it
			// sends nothing before.
			_ = n.Tune(ctx, nt)
		}
		// Only while it still waits: a login since the lock above has tuned
		// the target and set the state. Under mu, which onLogin holds to end
		// the wait, so the two cannot cross.
		m.mu.Lock()
		if m.pending && m.tuneGen == gen {
			m.SetState(mode.StateConnecting, "waiting for login", "")
		}
		m.mu.Unlock()
		return nil
	}
	return m.tune(ctx, n, tt, nt, gen)
}

// tune tunes network n to t (nt), the tune numbered gen (tuneSeq), and
// records whether the network took it (tuneSt): a target it refused is
// never transmitted to, until the next tune.
func (m *Mode) tune(ctx context.Context, n network.Network, t mode.Target, nt ctl.Target, gen uint64) error {
	return m.tuneWith(ctx, n, t, nt, gen, n.Tune)
}

// clientRelinks reports whether the client n sends every slot's tune after
// a login itself (IPSC3): onLogin then only reports the tunes as linked.
// One sender per login, so a tune at the login is keyed once, and a
// talkgroup a tune made during the login replaced is not keyed at all. A
// tune made while the mode is not logged in is given to the client at once.
func (m *Mode) clientRelinks(n network.Network) bool {
	_, ok := n.(network.Camper)
	return ok && m.ipsc3
}

// tuned is tuneWith for a tune the client sends itself (clientRelinks).
func tuned(context.Context, ctl.Target) error { return nil }

func (m *Mode) tuneWith(ctx context.Context, n network.Network, t mode.Target, nt ctl.Target, gen uint64, tune func(context.Context, ctl.Target) error) error {
	m.settleDrop(nt.Slot)
	m.SetState(mode.StateConnecting, "linking to "+m.describe(t), "")
	m.setTuneState(gen, tuneLinking)
	if err := tune(ctx, nt); err != nil {
		m.setTuneState(gen, tuneFailed)
		msg := fmt.Sprintf("link to %s: %v", m.describe(t), err)
		m.SetState(mode.StateError, "", msg)
		return fmt.Errorf("%s: %w", m.d.title, err)
	}
	m.setTuneState(gen, tuneOK)
	if m.d.login {
		// A master has no per-talkgroup answer: tuned is connected.
		m.SetState(mode.StateConnected, m.describe(t), "")
		m.mu.Lock()
		static := !nt.Private && m.staticsLocked().Has(nt.Slot, nt.TG)
		m.mu.Unlock()
		if m.cfg.Options["tune_kerchunk"] != "false" && !static {
			m.noteKeyUp(nt.TG, nt.Slot, nt.Private) // a static gets no kerchunk
		}
	}
	return nil
}

// setTuneState records st for the tune numbered gen, if it is still the
// mode's target or a slot's tune (a later Connect has its own number).
func (m *Mode) setTuneState(gen uint64, st tuneState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.target != nil && m.tuneGen == gen {
		m.tuneSt = st
	}
	for k, x := range m.tunes {
		if x.gen == gen {
			x.st = st
			m.tunes[k] = x
		}
	}
}

// tuneReadyLocked reports whether a transmission on slot (1 or 2 on a mode
// with a tune per slot, else any) may go to its target: the network took
// it, or nothing is tuned. Called with mu.
func (m *Mode) tuneReadyLocked(slot int) bool {
	if m.perSlot && (slot == 1 || slot == 2) {
		if st, ok := m.tunes[slot]; ok {
			return st.st == tuneOK
		}
	}
	return m.target == nil || m.tuneSt == tuneOK
}

// TuneReady reports whether the target of slot (as tuneReadyLocked) is
// one the network took: false while a tune is under way and after one
// failed, when the network may still be on the old link. The browser's
// push-to-talk is refused then.
func (m *Mode) TuneReady(slot int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tuneReadyLocked(slot)
}

func describe(t mode.Target) string {
	if _, err := strconv.Atoi(t.ID); err == nil {
		return "TG " + t.ID
	}
	return t.ID
}

// tgName is the name the talkgroup lists give tg on this mode's network (the
// BrandMeister, TGIF and Beacon modes only); "" when unknown.
func (m *Mode) tgName(tg string) string {
	if n, err := strconv.ParseUint(tg, 10, 32); err == nil && m.ipsc3 {
		return m.ipsc3TGName(uint32(n))
	}
	if m.env.TGName == nil || (m.d.name != mode.BM && m.d.name != mode.TGIF && m.d.name != mode.Beacon) {
		return ""
	}
	if _, err := strconv.Atoi(tg); err != nil {
		return ""
	}
	return m.env.TGName(string(m.d.name), tg)
}

// describe is the target in words for the status line: "TG 91 World-wide", and with
// both slots of the radio in use "TG 91 World-wide · TS1", since the same number can be
// linked on either slot.
func (m *Mode) describe(t mode.Target) string {
	d := describe(t)
	if m.d.name == mode.Beacon && !t.Private {
		if _, err := strconv.Atoi(t.ID); err == nil {
			d = "Room " + t.ID // the room that was picked, not the talk talkgroup the voice goes to
		}
	}
	if n := m.tgName(t.ID); n != "" {
		d += " " + n
	}
	if m.env.RFBothSlots && (t.Slot == 1 || t.Slot == 2) {
		d += " · TS" + strconv.Itoa(t.Slot)
	}
	return d
}

// Disconnect unlinks: a DMR network drops its talkgroup, a reflector
// network leaves the reflector.
func (m *Mode) Disconnect(ctx context.Context) error {
	return m.disconnect(ctx, false)
}

// DisconnectQuiet is Disconnect without telling the master: a Homebrew
// network forgets its target and sends no kerchunk to the unlink talkgroup.
// The caller has cleared the master's side already (BrandMeister API). It
// returns ErrNoQuietDisconnect, changing nothing, when the network cannot.
func (m *Mode) DisconnectQuiet(ctx context.Context) error {
	m.mu.Lock()
	_, ok := m.n.(network.Forgetter)
	m.mu.Unlock()
	if !ok {
		return ErrNoQuietDisconnect
	}
	return m.disconnect(ctx, true)
}

// ErrNoQuietDisconnect is returned by DisconnectQuiet for a network that
// cannot forget its target silently.
var ErrNoQuietDisconnect = errors.New("dv: the network cannot unlink silently")

func (m *Mode) disconnect(ctx context.Context, quiet bool) error {
	m.mu.Lock()
	n := m.n
	m.target, m.pending = nil, false
	m.tunes = nil
	m.held = [3]time.Time{}
	m.linked = m.Now()
	in := m.loggedIn
	m.mu.Unlock()
	m.cutRX()
	m.SetTarget(nil)
	if n == nil {
		return nil
	}
	var err error
	if f, ok := n.(network.Forgetter); ok && quiet {
		err = f.Forget(ctx)
	} else {
		err = n.Unlink(ctx)
	}
	if in {
		m.SetState(mode.StateReady, "", "")
	} else {
		m.SetState(mode.StateStarting, "logging in", "")
	}
	if err != nil {
		return fmt.Errorf("%s: unlink: %w", m.d.title, err)
	}
	return nil
}

// DisconnectSlot unlinks one slot of a mode with a tune per slot (PerSlot):
// the network drops that slot's talkgroup (a kerchunk to the unlink
// talkgroup on that slot) and the other slot stays linked. With nothing
// linked on the slot it does nothing. On any other mode, or with slot 0, it
// is Disconnect.
func (m *Mode) DisconnectSlot(ctx context.Context, slot int) error {
	return m.disconnectSlot(ctx, slot, false)
}

// DisconnectQuietSlot is DisconnectSlot without telling the master (see
// DisconnectQuiet). It returns ErrNoQuietDisconnect, changing nothing, when
// the network cannot.
func (m *Mode) DisconnectQuietSlot(ctx context.Context, slot int) error {
	m.mu.Lock()
	_, ok := m.n.(network.Forgetter)
	m.mu.Unlock()
	if !ok {
		return ErrNoQuietDisconnect
	}
	return m.disconnectSlot(ctx, slot, true)
}

func (m *Mode) disconnectSlot(ctx context.Context, slot int, quiet bool) error {
	if !m.perSlot || (slot != 1 && slot != 2) {
		return m.disconnect(ctx, quiet)
	}
	m.mu.Lock()
	if _, ok := m.tunes[slot]; !ok {
		m.mu.Unlock()
		return nil
	}
	rest, left := m.tunes[3-slot]
	if !left {
		m.mu.Unlock()
		return m.disconnect(ctx, quiet)
	}
	delete(m.tunes, slot)
	m.linked = m.Now()
	rt := rest.t
	m.target, m.nt = &rt, rest.nt
	m.tuneSt, m.tuneGen = rest.st, rest.gen
	n, in, pending := m.n, m.loggedIn, m.pending
	m.mu.Unlock()
	m.cutRXFor(slot)
	m.SetTarget(&rt)
	if n == nil {
		return nil
	}
	var err error
	switch su, ok := n.(network.SlotUnlinker); {
	case ok && quiet:
		err = su.ForgetSlot(ctx, slot)
	case ok:
		err = su.UnlinkSlot(ctx, slot)
	default:
		// A network with one target: unlink it and tune the other slot again.
		if f, fok := n.(network.Forgetter); fok && quiet {
			err = f.Forget(ctx)
		} else {
			err = n.Unlink(ctx)
		}
		if in {
			err = errors.Join(err, n.Tune(ctx, rest.nt))
		}
	}
	if in && !pending {
		m.SetState(mode.StateConnected, m.describe(rt), "")
	}
	if err != nil {
		return fmt.Errorf("%s: unlink TS%d: %w", m.d.title, slot, err)
	}
	return nil
}

// Stop ends the network session. The next Start builds a new client.
func (m *Mode) Stop() error {
	m.mu.Lock()
	cancel, n := m.cancel, m.n
	tx := m.tx
	wasIn := m.loggedIn
	m.cancel, m.n, m.tx = nil, nil, 0
	m.target, m.pending, m.loggedIn = nil, false, false
	m.tunes = nil
	for _, d := range m.drops {
		d.cancel()
	}
	m.drops = nil
	m.rx = [3]rxState{}
	m.gen++
	m.linked = m.Now()
	if cancel != nil {
		m.ambe = nil
	}
	m.mu.Unlock()
	if cancel == nil {
		return nil
	}
	if wasIn { // a session that ends cleanly leaves a line too
		m.env.Logger().Info(m.d.name + ": logged out")
	}
	if tx != 0 && n != nil {
		_ = n.EndTX(tx)
	}
	if wasIn && n != nil {
		// Before the logout: cancel() ends the session, which sends it.
		m.unlinkSlots(n, m.loginSlots(), "stop")
	}
	cancel()
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopWait):
		m.env.Logger().Warn(m.d.name + ": network did not stop in time")
	}
	m.TalkEnd()
	m.Flush()
	m.SetTarget(nil)
	m.SetNote("")
	m.SetState(mode.StateIdle, "", "")
	return nil
}

// Send encodes one frame of radio audio for the network, starting a
// transmission on the first. It never blocks: StartTX, the encoding and
// the network writes run on the encoder goroutine, so a slow network
// cannot hold up the node's 20 ms step. D-Star takes no radio audio
// (PlayOnly): only the browser's (SendSlot).
func (m *Mode) Send(f audio.Frame) {
	if m.PlayOnly() {
		return
	}
	m.send(0, f, false, nil, nil)
}

// PlayOnly implements mode.PlayOnly: the node's analog radio plays D-Star,
// but its audio never goes to D-Star (docs/MMDVM-DSTAR.md). Only a D-Star
// radio (a hat, as coded frames) and the browser's push-to-talk do.
func (m *Mode) PlayOnly() bool { return m.d.name == mode.DStar }

// RecvHeadroomDb implements mode.Headroomer: D-Star is decoded
// mode.ListenHeadroomDb under its level, the other modes at it.
func (m *Mode) RecvHeadroomDb() float64 {
	if m.d.name == mode.DStar {
		return mode.ListenHeadroomDb
	}
	return 0
}

// ReceiveOnly is true while the network's link lets the node receive
// only (network.ReceiveOnly: a D-Star REF login answered "OKRO"). The
// browser's push-to-talk is refused then.
func (m *Mode) ReceiveOnly() bool {
	m.mu.Lock()
	n := m.n
	m.mu.Unlock()
	r, ok := n.(network.ReceiveOnly)
	return ok && r.ReceiveOnly()
}

// TxReady is the network's answer to whether a transmission could start
// now (network.TxReady: D-Star): network.ErrReceiveOnly on a receive-only
// link, network.ErrNotLinked while the link is not up (linking, logging
// in, refused, dropped). Nil for a network that does not tell. The
// browser's push-to-talk is refused at the key-up on an error, before any
// audio is coded.
func (m *Mode) TxReady() error {
	m.mu.Lock()
	n := m.n
	m.mu.Unlock()
	if r, ok := n.(network.TxReady); ok {
		return r.TxReady()
	}
	return nil
}

// SendSlot is Send for the browser's push-to-talk (docs/NATIVE_NODE.md
// "webtx"): on a mode with a tune per slot, slot 1 or 2 sends on that slot's
// talkgroup, and any other slot (or a mode with one tune) is Send. A frame
// never joins an RF call's transmission (SendHeader): it is dropped while one
// is in progress.
func (m *Mode) SendSlot(slot int, f audio.Frame) { m.send(slot, f, true, nil, nil) }

// LinkSession is the network's link session (network.SessionTX), and
// whether it has them: D-Star, NXDN and P25 do. The browser's push-to-talk takes
// it at the key-up and sends with SendSlotInTo, so its audio goes to the
// link it was keyed on or nowhere.
func (m *Mode) LinkSession() (uint64, bool) {
	m.mu.Lock()
	n := m.n
	m.mu.Unlock()
	sn, ok := n.(network.SessionTX)
	if !ok {
		return 0, false
	}
	return sn.Session(), true
}

// SendSlotIn is SendSlot for a transmission keyed in link session session
// (LinkSession): a call it starts belongs to that session, not to the one
// current when its first frame arrives, so once a retune or an unlink ends
// it the call goes nowhere (TxRefused: network.ErrSessionEnded). On a
// network without sessions it is SendSlot.
func (m *Mode) SendSlotIn(slot int, session uint64, f audio.Frame) {
	m.send(slot, f, true, &session, nil)
}

// SendSlotInTo is SendSlotIn and SendSlotTo at once, for the browser's
// push-to-talk on a network with link sessions: the frame goes for session
// only while the mode is still on dest, the target the browser keyed up on,
// reflector address included. A retune that failed leaves the network's
// session as it was but the mode on its new target: the frame is dropped
// and SendSlotInTo reports false, so the caller ends the transmission and
// none of its audio goes to the link it was taken off.
func (m *Mode) SendSlotInTo(slot int, session uint64, dest mode.Target, f audio.Frame) bool {
	return m.send(slot, f, true, &session, &dest)
}

// SendSlotTo is SendSlot for a transmission keyed up on dest: the slot's
// target (talkgroup, room or reflector, and private or group) when the
// browser keyed up, or the talkgroup of the call hang it tunes. While the
// slot is still tuned to dest (or, with nothing tuned, the keyup still tunes
// it) the frame goes as SendSlot sends it. Once a retune or an unlink has
// taken the slot elsewhere the frame is dropped and SendSlotTo reports false:
// the transmission's audio never goes to another destination, and the caller
// ends it. A call already started goes on to its own talkgroup (the network
// keeps the header's) until the caller ends it.
func (m *Mode) SendSlotTo(slot int, dest mode.Target, f audio.Frame) bool {
	return m.send(slot, f, true, nil, &dest)
}

// EndSlotTx ends a transmission of SendSlot frames, like EndTx, but leaves an
// RF call's transmission (SendHeader) alone: an RF call that took over the
// mode is not cut by the end of the browser's.
func (m *Mode) EndSlotTx() {
	m.mu.Lock()
	m.noTuneNoted = false
	if m.rfTalk {
		m.mu.Unlock()
		return
	}
	id := m.tx
	m.tx = 0
	n := m.n
	m.mu.Unlock()
	m.endCall(n, id)
}

// VocoderDown reports whether the mode codes AMBE and its vocoder is down (it
// stopped answering): a transmission would carry no speech. Never on D-Star:
// the software vocoder codes when the chip does not.
func (m *Mode) VocoderDown() bool {
	m.mu.Lock()
	n, ambe := m.n, m.ambe
	m.mu.Unlock()
	if n == nil || n.Codec() != network.CodecAMBE {
		return false
	}
	return ambe == nil || vocoderDown(ambe)
}

// send queues frame f for the network. keyed, when set, is the link session
// the transmission was keyed in (SendSlotIn); dest, when set, is the
// destination it was keyed up on (SendSlotTo, and with keyed SendSlotInTo,
// where the reflector address must match too): send reports false, sending
// nothing, once the slot is tuned elsewhere.
func (m *Mode) send(want int, f audio.Frame, web bool, keyed *uint64, dest *mode.Target) bool {
	m.mu.Lock()
	n := m.n
	if n != nil && !hasVocoder(n.Codec()) {
		m.mu.Unlock()
		return true
	}
	if dest != nil && n != nil && !m.destLocked(n, want, *dest, keyed != nil) {
		m.mu.Unlock()
		return false
	}
	if n == nil || m.target == nil || m.pending || web && m.rfTalk {
		untuned := n != nil && m.target == nil && !m.pending && m.tx == 0
		m.mu.Unlock()
		if untuned {
			m.untunedKeyUp(want)
		}
		return true
	}
	base := m.nt
	if web && m.perSlot && (want == 1 || want == 2) {
		st, ok := m.tunes[want]
		if !ok {
			untuned := m.tx == 0
			m.mu.Unlock()
			if untuned {
				m.untunedKeyUp(want)
			}
			return true // nothing linked on that slot
		}
		base = st.nt
	}
	if !m.tuneReadyLocked(want) {
		// The network has not taken the target (a tune under way, or one
		// that failed and left it on the old link): the frame goes nowhere,
		// and the browser's transmission ends.
		m.mu.Unlock()
		return false
	}
	now := m.Now()
	start := m.tx == 0
	if start {
		m.holdLocked(base.Slot)
	}
	if start {
		m.nextID++
		m.tx, m.txSeq = m.nextID, 0
	}
	id := m.tx
	seq := m.txSeq
	m.txSeq++
	m.txLast = now
	j := job{call: id, seq: seq, codec: n.Codec(), pcm: f}
	slot := base.Slot
	if start {
		m.txSlot = slot
		j.start = &network.CallHeader{Call: id, Src: m.id.Callsign, SrcID: m.id.DMRID,
			TG: base.TG, Room: base.Room, Slot: base.Slot, Private: base.Private}
		if sn, ok := n.(network.SessionTX); ok {
			// The call goes to the link it is keyed on, or nowhere.
			j.session, j.bound = sn.Session(), true
			if keyed != nil {
				j.session = *keyed
			}
		}
	}
	m.mu.Unlock()
	if start {
		m.cutRXFor(slot) // the local transmission wins over a received call (on its slot)
	}
	select {
	case m.enc <- j:
	default:
		if start {
			// The header did not make it: start again on the next frame.
			m.mu.Lock()
			if m.tx == id {
				m.tx = 0
			}
			m.mu.Unlock()
		}
	}
	return true
}

// destLocked reports whether a transmission keyed up on dest still goes
// there from slot want (SendSlotTo): the slot's tune is dest, or with nothing
// tuned the keyup still tunes dest (HangTarget). With link, dest is a link's
// target (SendSlotInTo), and its host and port must be the tune's too: a
// retune to the same name on another address is another destination. Called
// with mu.
func (m *Mode) destLocked(n network.Network, want int, dest mode.Target, link bool) bool {
	cur := m.target
	if m.perSlot && (want == 1 || want == 2) {
		cur = nil
		if st, ok := m.tunes[want]; ok {
			c := st.t
			cur = &c
		}
	}
	if cur == nil {
		cur = m.hangTargetLocked(n, want)
	}
	return cur != nil && sameDest(*cur, dest) && (!link || cur.Host == dest.Host && cur.Port == dest.Port)
}

// sameDest reports whether targets a and b are one destination: the same
// talkgroup, room or reflector, private or group alike, on the same slot when
// both name one.
func sameDest(a, b mode.Target) bool {
	return a.ID == b.ID && a.Private == b.Private && (a.Slot == 0 || b.Slot == 0 || a.Slot == b.Slot)
}

// EndTx ends the transmission behind the frames already queued. Like Send
// it never blocks.
func (m *Mode) EndTx() {
	m.mu.Lock()
	m.noTuneNoted = false
	id := m.tx
	m.tx = 0
	n := m.n
	rfTalk, rfSlot := m.rfTalk, m.rfSlot
	m.rfTalk = false
	m.mu.Unlock()
	if rfTalk {
		m.talkEndFor(rfSlot)
	}
	m.endCall(n, id)
}

// endCall queues the end of transmission id (none when 0) behind its frames.
func (m *Mode) endCall(n network.Network, id uint64) {
	if id == 0 {
		return
	}
	select {
	case m.enc <- job{call: id, end: true}:
	default:
		if n != nil {
			go func() { _ = n.EndTX(id) }()
		}
	}
}

// encoder codes the transmission's frames and sends them to the network.
// A call coded here (the node's own audio, the browser's) starts on the
// network with its first coded frame: its header is held until then, so a
// vocoder that refuses the call's first frame (pinned to the other timeslot,
// a rate the chip does not code) sends nothing at all, rather than a header
// and an end with no voice between them. On D-Star that first frame is the
// first one coded: a frame the chip failed is not sent ahead of the header as
// silence. Once started, a D-Star call rides out a frame that failed (silence
// in its place). The software vocoder codes D-Star without a chip, and takes
// over a call for good when the chip cannot code it: it is down, pinned to the
// other timeslot, or does not take the D-Star rate.
//
// On a network with link sessions (network.SessionTX: D-Star, NXDN, P25) every call,
// coded here or the radio's own coded frames (SendHeader), goes only to the
// link it was keyed on: when a retune or an unlink ends that session (or
// while its unlink waits for the reply), its frames still queued here or
// being coded go nowhere, and its header never starts it on the next link.
func (m *Mode) encoder(ctx context.Context, n network.Network, ambe vocoder.AMBE) {
	defer m.wg.Done()
	im := &imbeState{newf: m.opt.NewIMBE}
	c2 := &c2State{newf: m.opt.NewCodec2}
	soft := &dstarState{newf: m.opt.NewDStar}
	var softCall uint64          // the D-Star call the software vocoder codes
	var failed uint64            // a call that failed to start, was refused or lost its vocoder: its frames are dropped
	var held *network.CallHeader // the header of a call that has no frame coded yet
	var keyed keyedOn            // the call's link session
	sn, _ := n.(network.SessionTX)
	probe := time.NewTicker(vocoderProbe)
	defer probe.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-probe.C:
			if _, self := ambe.(vocoder.SelfRecovering); ambe != nil && !self && vocoderDown(ambe) {
				// Down: a frame now and then finds out when it answers
				// again (the vocoder clears its down flag then), so a
				// transmission is let in again without waiting for one.
				// The AMBE-3000 chip finds out by itself, and a frame
				// would take its pin.
				var pcm [vocoder.PCMSamples]int16
				_, _, _ = vocoder.EncodeChecked(ctx, ambe, &pcm)
			}
		case j := <-m.enc:
			if j.call == failed {
				continue
			}
			if held != nil && held.Call != j.call {
				held = nil // that call never had a frame coded: it never started
			}
			if j.end {
				if held != nil && held.Call == j.call {
					held = nil // it never started: nothing to end
					continue
				}
				if err := n.EndTX(j.call); err != nil {
					m.env.Logger().Warn(m.d.name+": end transmit", "err", err)
				}
				continue
			}
			if j.start != nil {
				if j.wait {
					// Frames queue behind this job, so the call stays in
					// order while the network finishes tuning.
					if st, ok := n.(network.Settler); ok {
						wctx, cancel := context.WithTimeout(ctx, settleWait)
						_ = st.WaitTuned(wctx)
						cancel()
					}
				}
				keyed = keyedOn{call: j.call, session: j.session, bound: j.bound, slot: j.start.Slot}
				if j.only || j.raw {
					// The radio's coded call (SendHeader) starts now, in
					// the session it keyed up in.
					if !m.startTX(n, j.start, keyed) {
						failed = j.call
						continue
					}
				} else {
					held = j.start // started with its first coded frame
				}
			}
			if keyed.bound && keyed.call == j.call && sn != nil && sn.Session() != keyed.session {
				// Retuned or unlinked since the key-up: not worth coding.
				m.refusedOut(n, j.call, held == nil, network.ErrSessionEnded)
				failed, held = j.call, nil
				continue
			}
			if j.only {
				continue
			}
			pcm := [vocoder.PCMSamples]int16(j.pcm)
			f := network.VoiceFrame{Call: j.call, Seq: j.seq, Codec: j.codec}
			switch {
			case j.raw:
				f.Data = j.data
			case j.codec == network.CodecDStar:
				ds, ok := ambe.(vocoder.DStar)
				if !ok || dstarRefused(ambe) || vocoderDown(ambe) {
					softCall = j.call
				}
				var b [vocoder.DStarBytes]byte
				var err error
				if softCall != j.call {
					b, err = ds.EncodeDStar(ctx, &pcm)
					if ctx.Err() != nil {
						return
					}
					if refusal(err) || err != nil && vocoderDown(ambe) {
						m.env.Logger().Info(m.d.name+": the software vocoder codes this call", "err", err)
						softCall = j.call
					}
				}
				if softCall == j.call {
					b, err = soft.encode(j.call, &pcm), nil
				}
				if err != nil && held != nil {
					continue // nothing coded yet: the call starts with a coded frame, not silence
				}
				f.Data = dstarFrame(b, err)
			case !hasVocoder(j.codec):
				continue
			case j.codec == network.CodecIMBE:
				b := im.encode(j.call, &pcm)
				f.Data = b[:]
			case j.codec == network.CodecC2:
				b := c2.encode(j.call, &pcm)
				f.Data = b[:]
			default:
				if ambe == nil {
					continue
				}
				ectx := ctx
				if m.perSlot && keyed.call == j.call && (keyed.slot == 1 || keyed.slot == 2) {
					// The chip is pinned per timeslot: this call codes
					// on its own slot (vocoder.WithSlot).
					ectx = vocoder.WithSlot(ctx, keyed.slot)
				}
				b, coded, err := vocoder.EncodeChecked(ectx, ambe, &pcm)
				switch {
				case refusal(err):
					m.refusedOut(n, j.call, held == nil, err)
					failed, held = j.call, nil
					continue
				case coded:
				case ctx.Err() != nil:
					return
				case vocoderDown(ambe):
					// The vocoder stopped answering: end the call rather
					// than carry on with silence.
					m.refusedOut(n, j.call, held == nil, errVocoderDown)
					failed, held = j.call, nil
					continue
				case held != nil:
					continue // not started: the call starts with a coded frame, not silence
				default:
					b = vocoder.SilenceAMBE // a frame missed in a call: silence keeps it going
				}
				f.Data = b[:]
			}
			if held != nil {
				h := held
				held = nil
				if !m.startTX(n, h, keyed) {
					failed = j.call
					continue
				}
			}
			if err := n.WriteVoice(f); err != nil {
				m.env.Logger().Debug(m.d.name+": write voice", "err", err)
			}
		}
	}
}

// keyedOn is the link session a coded call was keyed in (job.session), and
// the timeslot its header is on.
type keyedOn struct {
	call, session uint64
	bound         bool
	slot          int
}

// errVocoderDown ends a coded AMBE transmission when its vocoder is down
// (vocoderDown): its frames would all go out as silence.
var errVocoderDown = errors.New("dv: the AMBE vocoder is down")

// vocoderDown reports whether ambe says it is down (its Stats).
func vocoderDown(ambe vocoder.AMBE) bool {
	s, ok := ambe.(interface{ Stats() vocoder.Stats })
	return ok && s.Stats().Down
}

// vocoderProbe is how often a down vocoder is tried with a frame of
// silence while nothing is transmitted (the encoder).
const vocoderProbe = time.Second

// KeyedBeforeLink reports whether h was keyed up (h.Keyed, a late header)
// before the mode's link last changed, and logs it when it was.
func (m *Mode) KeyedBeforeLink(h network.CallHeader) bool {
	m.mu.Lock()
	changed := m.keyedBeforeLinkLocked(h)
	m.mu.Unlock()
	if changed {
		m.logLinkChanged(h)
	}
	return changed
}

func (m *Mode) keyedBeforeLinkLocked(h network.CallHeader) bool {
	return !h.Keyed.IsZero() && h.Keyed.Before(m.linked)
}

func (m *Mode) logLinkChanged(h network.CallHeader) {
	m.env.Logger().Info(m.d.name+": RF call not passed on: the link changed after the radio keyed up",
		"src", h.SrcID, "tg", h.TG)
}

// startTX starts transmission h on the network: in the link session it
// was keyed in (k, network.SessionTX) when it was keyed in one. When it
// fails the caller drops the call's frames, and the mode's next frame
// starts a new one (in the same session, for the browser: SendSlotInTo);
// when that session has ended or is ending the transmission ends
// (refusedOut, network.ErrSessionEnded), for good, and its frames go
// nowhere. Called from the encoder.
func (m *Mode) startTX(n network.Network, h *network.CallHeader, k keyedOn) bool {
	var err error
	if sn, ok := n.(network.SessionTX); ok && k.bound && k.call == h.Call {
		err = sn.StartTXIn(k.session, *h)
	} else {
		err = n.StartTX(*h)
	}
	switch {
	case errors.Is(err, network.ErrSessionEnded), errors.Is(err, network.ErrReceiveOnly):
		m.refusedOut(n, h.Call, false, err)
		return false
	case err != nil:
		m.env.Logger().Warn(m.d.name+": start transmit", "err", err)
		m.mu.Lock()
		if m.tx == h.Call {
			m.tx = 0 // the next frame tries again
		}
		m.mu.Unlock()
		return false
	}
	return true
}

// refusal reports whether err is the vocoder refusing a frame outright: the
// chip pinned to the other timeslot (vocoder.ErrPinned), or a rate it does
// not code (vocoder.ErrUnsupported). Silence sent as the call's speech would
// look like a working transmission.
func refusal(err error) bool {
	return errors.Is(err, vocoder.ErrPinned) || errors.Is(err, vocoder.ErrUnsupported)
}

// refusedOut ends transmission call, which cannot go on (why): the vocoder
// refused its frame (refusal), the chip is down (errVocoderDown), or the
// link it was keyed on is gone (network.ErrSessionEnded). It ends on the
// network when it started there (started), and for the browser, which
// TxRefused tells to stop. The caller drops the rest of its frames; the
// next transmission tries again. The browser's push-to-talk is refused
// while the pin is elsewhere, so a pinned refusal is the rare case of the
// other timeslot taking the chip between the key-up and a frame. Called
// from the encoder.
func (m *Mode) refusedOut(n network.Network, call uint64, started bool, why error) {
	m.env.Logger().Warn(m.d.name+": transmission ended", "err", why)
	m.mu.Lock()
	m.refused, m.refusedWhy = call, why
	m.mu.Unlock()
	if !started {
		return
	}
	if err := n.EndTX(call); err != nil {
		m.env.Logger().Warn(m.d.name+": end transmit", "err", err)
	}
}

// TxRefused reports why the transmission in progress ended under it
// (refusedOut: vocoder.ErrPinned, vocoder.ErrUnsupported, the chip down,
// network.ErrSessionEnded): its frames go nowhere. Nil while there is
// none, or while it goes out. The browser's push-to-talk ends on it
// (docs/NATIVE_NODE.md "webtx").
func (m *Mode) TxRefused() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tx != 0 && m.tx == m.refused {
		return m.refusedWhy
	}
	return nil
}

// chipHeadroom brings the D-Star audio of an AMBE-3000 chip to
// mode.ListenHeadroomDb under its level.
var chipHeadroom = math.Pow(10, -mode.ListenHeadroomDb/20)

func (m *Mode) decoder(ctx context.Context, ambe vocoder.AMBE) {
	defer m.wg.Done()
	im := &imbeState{newf: m.opt.NewIMBE}
	c2 := &c2State{newf: m.opt.NewCodec2}
	soft := &dstarState{newf: m.opt.NewDStar}
	var fill audio.Concealer // for the frames the vocoder did not answer in time
	var fillCall, softCall uint64
	var hold holdLevel
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-m.dec:
			if j.call != fillCall {
				fill.Reset()
				hold = holdLevel{}
				fillCall, softCall = j.call, 0
			}
			if j.pkt != nil && !j.tap {
				m.fillLost(j, &fill, &hold)
			}
			if j.fill && !j.tap {
				m.qual.decoded.Add(1)
				continue // the packet after it tells of it (fillLost)
			}
			var pcm [vocoder.PCMSamples]int16
			missing := j.fill
			switch codec := j.codec; {
			case missing:
			case codec == network.CodecIMBE:
				var b [vocoder.IMBEBytes]byte
				copy(b[:], j.data)
				pcm = im.decode(j.call, &b)
			case codec == network.CodecC2:
				var b [vocoder.C2Bytes]byte
				copy(b[:], j.data)
				pcm = c2.decode(j.call, &b)
			case codec == network.CodecDStar:
				if len(j.data) < vocoder.DStarBytes {
					continue
				}
				b := [vocoder.DStarBytes]byte(j.data)
				ds, ok := ambe.(vocoder.DStar)
				if !ok {
					pcm = soft.decode(j.call, &b)
					break
				}
				p, err := ds.DecodeDStar(ctx, b)
				if ctx.Err() != nil || errors.Is(err, vocoder.ErrPinned) {
					continue
				}
				// The software fills in while there is no chip to ask: it is
				// down, its link is being opened again, or it codes no D-Star.
				// One late or lost answer is filled below.
				useSoft := err != nil && (!errors.Is(err, vocoder.ErrTimeout) || vocoderDown(ambe))
				if useSoft != (softCall == j.call) {
					fill.Cut()
					softCall = 0
				}
				if useSoft {
					softCall = j.call
					pcm = soft.decode(j.call, &b)
					break
				}
				if missing = err != nil; missing {
					break
				}
				for i, v := range p { // the headroom the software has (mode.ListenHeadroomDb)
					pcm[i] = int16(math.Round(float64(v) * chipHeadroom))
				}
			default:
				var b [vocoder.AMBEBytes]byte
				copy(b[:], j.data)
				if ambe == nil {
					continue
				}
				p, err := ambe.Decode(ctx, b)
				if err != nil && !errors.Is(err, vocoder.ErrTimeout) {
					continue
				}
				pcm, missing = p, err != nil
			}
			if !m.rxPlays(j) {
				continue
			}
			if f := (*audio.Frame)(&pcm); missing {
				fill.Missing(f)
			} else {
				fill.Good(f)
			}
			if j.tap {
				m.mu.Lock()
				tap := m.listenTap
				m.mu.Unlock()
				if tap != nil {
					f := audio.Frame(pcm)
					tap(j.call, &f)
				}
				continue
			}
			m.Deliver(audio.Frame(pcm))
			m.qual.decoded.Add(1)
		}
	}
}

// rxCurrent reports whether call is still the received call (a cut call's
// queued audio is dropped).
func (m *Mode) rxCurrent(id uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rx {
		if r.on && r.id == id {
			return true
		}
	}
	return false
}

// rxPlays reports whether the decoded frame of j is still played: its call is
// on, or its network ended it while the frame waited for the vocoder (an
// AMBE stick needs about 11 ms a frame, and D-Star ends a call right after its
// last one). The listen tap is told of a call's end at once, and takes none.
func (m *Mode) rxPlays(j job) bool {
	if m.rxCurrent(j.call) {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rx {
		if !j.tap && r.tail == j.call && j.call != 0 {
			return true
		}
	}
	return false
}

// rxOf is the index of the received call with the network's id call, or -1.
// Called with mu.
func (m *Mode) rxOf(call uint64) int {
	for k, r := range m.rx {
		if r.on && r.call == call {
			return k
		}
	}
	return -1
}

func (m *Mode) loop(ctx context.Context, gen uint64) {
	defer m.wg.Done()
	t := time.NewTicker(m.opt.Tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-m.netEv:
			if ev.gen != gen {
				continue
			}
			m.onNet(ctx, ev)
		case <-t.C:
			m.housekeeping()
		}
	}
}

func (m *Mode) onNet(ctx context.Context, ev netEvent) {
	now := m.Now()
	m.tapNet(&ev)
	switch {
	case ev.login:
		m.onLogin(ctx, ev.state, ev.detail)
	case ev.hdr != nil:
		m.startRX(ev.hdr, now)
	case ev.frame != nil:
		f := ev.frame
		m.mu.Lock()
		k := m.rxOf(f.Call)
		m.mu.Unlock()
		if k < 0 {
			k = m.resumeRX(f.Call, now)
		}
		m.mu.Lock()
		ok := k >= 0
		var id uint64
		if ok {
			m.rx[k].last = now
			id = m.rx[k].id
		}
		frames, muted := m.frames, m.muted
		tap, want := m.listenTap, m.listenWant
		m.mu.Unlock()
		if !ok || muted || codecLen(f.Codec) == 0 || len(f.Data) != codecLen(f.Codec) {
			return // in the background the voice is dropped before any vocoder sees it
		}
		m.qual.count(f)
		if frames {
			// The radio plays the frame as it is.
			m.pushFrame(mode.FrameEvent{Kind: mode.FrameVoice, Call: id,
				Frame: network.VoiceFrame{Call: id, Seq: f.Seq, Codec: f.Codec, Data: f.Data}})
		}
		if f.Codec == network.CodecDStar && tap != nil {
			// No analog radio plays it (docs/MMDVM-DSTAR.md), so its audio
			// does not go to Recv. It is decoded for the browser's Listen,
			// which has no other copy of it, and only while somebody listens:
			// a decode on an AMBE-3000 chip takes the chip's pin for this
			// mode's timeslot.
			if want != nil && want() {
				select {
				case m.dec <- job{call: id, seq: f.Seq, codec: f.Codec, data: f.Data, fill: f.Fill, tap: true}:
				default:
				}
			}
			return
		}
		if frames {
			return // the other codecs on a radio are heard through the hat's leveler
		}
		if f.Stale {
			return // its place in the voice is past
		}
		select {
		case m.dec <- job{call: id, seq: f.Seq, codec: f.Codec, data: f.Data, pkt: f.Pkt, fill: f.Fill}:
		default:
		}
	case ev.end:
		m.mu.Lock()
		k := m.rxOf(ev.call)
		if k < 0 {
			for i := range m.rx {
				if m.rx[i].stale && m.rx[i].call == ev.call {
					m.rx[i].stale = false // the network ended it too: nothing to resume
				}
			}
		}
		m.mu.Unlock()
		if k >= 0 {
			m.cutRXKey(k)
			m.mu.Lock()
			m.rx[k].tail = m.rx[k].id
			m.mu.Unlock()
		}
	}
}

// resumeRX starts again the call the network calls call when it was ended
// here for silence (rxState.stale) and its frames keep coming: the
// network's own silence timer did not end it. Without this the rest of the
// transmission would be dropped, as frames of a call that is not on. It
// gives the index in rx of the call, or -1.
func (m *Mode) resumeRX(call uint64, now time.Time) int {
	m.mu.Lock()
	var h network.CallHeader
	found := false
	for k := range m.rx {
		if r := &m.rx[k]; !r.on && r.stale && r.call == call && call != 0 {
			r.stale = false
			h, found = r.hdr, true
			h.Call = call
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return -1
	}
	m.env.Logger().Info(m.d.name+": call resumed after a silence", "from", h.Callsign(),
		"silence", m.opt.RxSilence.String())
	m.startRX(&h, now)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rxOf(call)
}

// startRX starts the received call of the network's header h, unless its
// slot is busy or not on the radio.
func (m *Mode) startRX(h *network.CallHeader, now time.Time) {
	k := m.rxKey(h.Slot)
	m.mu.Lock()
	// A call on a slot that is receiving or transmitting already waits;
	// with a tune per slot the other slot is free.
	busy := m.rx[k].on || (m.tx != 0 && m.rxKey(m.txSlot) == k)
	m.mu.Unlock()
	if busy {
		return
	}
	if only := m.env.RFSlot; m.env.RFBothSlots && only != 0 && (h.Slot == 1 || h.Slot == 2) && h.Slot != only {
		return // one slot only: the other slot's traffic does not reach the radio
	}
	m.mu.Lock()
	m.nextID++
	hh := *h
	hh.Call = m.nextID
	m.rx[k] = rxState{on: true, call: h.Call, id: m.nextID, last: now, hdr: hh, tail: m.rx[k].tail}
	m.netCalls[m.netCallN%len(m.netCalls)] = idPair{id: m.nextID, call: h.Call}
	m.netCallN++
	frames, id := m.frames && !m.muted, m.nextID
	m.mu.Unlock()
	if frames {
		m.pushFrame(mode.FrameEvent{Kind: mode.FrameHeader, Call: id, Header: hh})
	}
	tgt := h.Room
	if tgt == "" && h.TG != 0 {
		tgt = strconv.FormatUint(uint64(h.TG), 10)
	}
	tk := mode.Talker{Callsign: h.Callsign(), ID: h.SrcID, Target: tgt, Since: now}
	if k != 0 {
		tk.Slot = k
	}
	m.TalkStart(tk)
}

// CallAired tells the mode that its call id (FrameEvent.Call) finished
// playing on the node's radio at at: the network's call hang that call
// started runs from then (network.HangAirer). The status is read again, so
// the hang's new end shows.
func (m *Mode) CallAired(id uint64, at time.Time) {
	m.mu.Lock()
	n := m.n
	var call uint64
	for _, p := range m.netCalls {
		if p.id == id && id != 0 {
			call = p.call
		}
	}
	m.mu.Unlock()
	h, ok := n.(network.HangAirer)
	if !ok || call == 0 || !m.arbitrates() {
		return
	}
	h.HangAired(call, at)
	st := m.Status()
	m.Emit(mode.Event{Kind: mode.EventState, State: st.State, Text: st.Detail})
}

func (m *Mode) onLogin(ctx context.Context, st ctl.LoginState, detail string) {
	m.mu.Lock()
	n, tgt, nt, pending, gen := m.n, m.target, m.nt, m.pending, m.tuneGen
	m.mu.Unlock()
	switch st {
	case ctl.LoginOK:
		if m.d.login {
			m.mu.Lock()
			first := !m.loggedIn
			// The target is read in the lock that ends the login: a Connect
			// before it left its tune to this login, one after it finds the
			// mode logged in and tunes itself.
			n, tgt, nt, pending, gen = m.n, m.target, m.nt, m.pending, m.tuneGen
			m.loggedIn, m.pending = true, false
			m.mu.Unlock()
			if first {
				m.env.Logger().Info(m.d.name + ": logged in")
			}
			m.unlinkIdleSlots(n)
			if tgt != nil && pending {
				again := func(t mode.Target, nt ctl.Target, gen uint64) {
					if m.clientRelinks(n) {
						_ = m.tuneWith(ctx, n, t, nt, gen, tuned)
					} else {
						_ = m.tune(ctx, n, t, nt, gen)
					}
				}
				for _, st := range m.otherTunes() {
					again(st.t, st.nt, st.gen)
				}
				again(*tgt, nt, gen)
			} else if tgt == nil {
				// Ready only while still nothing is tuned: a Connect since
				// the read above has set its own state. Under mu, which
				// Connect holds to set its target, so the two cannot cross.
				m.mu.Lock()
				if m.target == nil {
					m.SetState(mode.StateReady, detail, "")
				}
				m.mu.Unlock()
			}
			return
		}
		if tgt != nil {
			d := m.describe(*tgt)
			if a, ok := n.(interface{ Access() string }); ok && a.Access() != "" {
				d += " · " + a.Access() // a REF login's answer
			}
			m.SetState(mode.StateConnected, d, "")
		}
	case ctl.LoginPending:
		if m.d.login {
			m.mu.Lock()
			was := m.loggedIn
			m.loggedIn = false
			if m.target != nil {
				m.pending = true
				m.loginAt = m.Now()
			}
			m.mu.Unlock()
			if was { // the session ended (a planned relogin on a DMR+ retune, or a lost Rewind session): say so
				m.env.Logger().Info(m.d.name + ": session ended, logging in again")
			}
			m.SetState(mode.StateStarting, "logging in", "")
		} else if tgt != nil {
			m.SetState(mode.StateConnecting, "linking to "+m.describe(*tgt), "")
		}
	case ctl.LoginFailed:
		// "failed", not "refused": the detail says whether the master
		// refused a step ("master refused the password") or never answered
		// ("no answer from the master").
		msg := "login failed"
		if !m.d.login {
			msg = "link failed"
		}
		if detail != "" {
			msg += ": " + detail
		}
		if m.d.login {
			m.mu.Lock()
			m.loggedIn = false
			m.mu.Unlock()
		}
		m.env.Logger().Warn(m.d.name + ": " + msg)
		m.SetState(mode.StateError, "", msg)
	case ctl.LoginOff, ctl.LoginIdle:
		if !m.d.login && tgt == nil {
			m.SetState(mode.StateReady, "", "")
		}
	}
}

// otherTunes is the tunes of the slots other than the one tuned last (a
// mode with a tune per slot), to tune again after a login.
func (m *Mode) otherTunes() []slotTune {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []slotTune
	for s := 1; s <= 2; s++ {
		if st, ok := m.tunes[s]; ok && s != m.nt.Slot {
			out = append(out, st)
		}
	}
	return out
}

// cutRX ends every received call now.
func (m *Mode) cutRX() {
	for k := range m.rx {
		m.cutRXKey(k)
	}
}

// cutRXFor ends the received call a tune or transmission on slot cuts: the
// one on that slot with a tune per slot, else every one.
func (m *Mode) cutRXFor(slot int) {
	if k := m.rxKey(slot); k != 0 {
		m.cutRXKey(k)
		return
	}
	m.cutRX()
}

// cutRXForTune ends the received call on the slot of a new tune nt,
// unless that call is to nt's talkgroup: tuning the static that is playing
// keeps playing it. A cut call is not picked up again (its frames have no
// header), so it would go silent until the next call.
func (m *Mode) cutRXForTune(nt ctl.Target) {
	keys := []int{m.rxKey(nt.Slot)}
	if keys[0] == 0 {
		keys = keys[:0]
		for k := range m.rx {
			keys = append(keys, k) // one tune: every received call, as cutRX
		}
	}
	for _, k := range keys {
		m.mu.Lock()
		r := m.rx[k]
		keep := r.on && nt.TG != 0 && r.hdr.TG == nt.TG && r.hdr.Private == nt.Private
		m.mu.Unlock()
		if !keep {
			m.cutRXKey(k)
		}
	}
}

// cutRXKey ends the received call at index k of rx.
func (m *Mode) cutRXKey(k int) { m.endRXKey(k, false) }

// endRXKey ends the received call at index k of rx; stale marks a call
// ended for silence, which resumeRX may start again.
func (m *Mode) endRXKey(k int, stale bool) {
	m.mu.Lock()
	was := m.rx[k].on
	m.rx[k].on, m.rx[k].tail = false, 0
	m.rx[k].stale = stale && was
	frames, id := m.frames, m.rx[k].id
	m.mu.Unlock()
	if was {
		if frames {
			m.pushFrame(mode.FrameEvent{Kind: mode.FrameEnd, Call: id})
		}
		m.talkEndFor(k)
	}
}

// talkEndFor ends the talker of slot: only that slot's with a tune per
// slot, else the mode's.
func (m *Mode) talkEndFor(slot int) {
	if k := m.rxKey(slot); k != 0 {
		m.TalkEndSlot(k)
		return
	}
	m.TalkEnd()
}

func (m *Mode) housekeeping() {
	now := m.Now()
	m.mu.Lock()
	var rxStale []int
	for k, r := range m.rx {
		if r.on && now.Sub(r.last) > m.opt.RxSilence {
			rxStale = append(rxStale, k)
		}
	}
	txStale := m.tx != 0 && now.Sub(m.txLast) > m.opt.TxTimeout
	loginLate := m.pending && m.target != nil && !m.loginAt.IsZero() && now.Sub(m.loginAt) > m.opt.LoginWait
	if loginLate {
		m.loginAt = time.Time{}
	}
	lapsed := m.lapsedLocked(now)
	m.mu.Unlock()
	m.refreshServer(now)
	m.campCheck(now)
	for _, k := range rxStale {
		m.endRXKey(k, true)
	}
	for _, k := range lapsed {
		m.releaseTune(k)
	}
	if txStale {
		m.EndTx()
	}
	if loginLate {
		msg := "not logged in yet"
		if d := m.netDetail(); d != "" {
			msg += ": " + d
		}
		msg += m.loginHint()
		m.mu.Lock()
		if m.pending { // not logged in since the check above (see Connect)
			m.SetState(mode.StateConnecting, "waiting for login", msg)
		}
		m.mu.Unlock()
	}
}

// loginHint is appended to the "not logged in yet" message of the DMR
// networks: the usual cause of a login that never completes.
func (m *Mode) loginHint() string {
	if mode.IsDMRPlus(m.Name()) {
		return " (is another device logged in with the same DMR ID? the master keeps the first login)"
	}
	switch m.Name() {
	case mode.BM:
		return " (is another device logged in with the same DMR ID? BrandMeister keeps the first login)"
	case mode.TGIF, mode.Beacon:
		return " (is another device logged in with the same DMR ID? the master keeps the first login)"
	}
	return ""
}

func (m *Mode) netDetail() string {
	m.mu.Lock()
	n := m.n
	m.mu.Unlock()
	if n == nil {
		return ""
	}
	return n.Status().Detail
}

// Talking reports whether a network call is being received.
func (m *Mode) Talking() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rx {
		if r.on {
			return true
		}
	}
	return false
}

// Status adds the network's own detail when the mode has none.
func (m *Mode) Status() mode.Status {
	st := m.Base.Status()
	if st.Detail == "" {
		st.Detail = m.netDetail()
	}
	st.Detail = m.statusDetail(st)
	if m.perSlot {
		st.Slots = m.slotStatus(st)
	} else {
		m.mu.Lock()
		slot := m.nt.Slot
		m.mu.Unlock()
		st.Hang = m.hangInfo(st, slot)
	}
	if st.State == mode.StateConnected && m.ReceiveOnly() {
		st.ReceiveOnly = true
	}
	m.mu.Lock()
	if len(m.linkDown) > 0 {
		st.LinkDown = append([]mode.LinkDown(nil), m.linkDown...)
	}
	if len(m.linkUp) > 0 {
		st.LinkUp = append([]mode.LinkUp(nil), m.linkUp...)
	}
	m.mu.Unlock()
	return st
}

// ---- coded-frame passthrough (mode.FrameMode) ----

// Errors of the frame methods.
var (
	ErrNotStarted error = unlinkedError("dv: mode is not started")
	ErrNotLinked  error = unlinkedError("dv: no link to transmit on")
	// ErrNotLoggedIn: a login network (the DMR networks) has not accepted the login yet, so a call would be lost.
	ErrNotLoggedIn error = unlinkedError("dv: not logged in yet")
	ErrNoTX              = errors.New("dv: no transmission")
	ErrCodec             = errors.New("dv: frame codec does not match the network")
	ErrBusy              = errors.New("dv: transmit queue full")
)

// unlinkedError is a refusal that is also a mode.ErrNothingLinked.
type unlinkedError string

func (e unlinkedError) Error() string        { return string(e) }
func (e unlinkedError) Is(target error) bool { return target == mode.ErrNothingLinked }

// FrameCodec is the network's codec.
func (m *Mode) FrameCodec() (network.Codec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n == nil {
		return 0, false
	}
	return m.n.Codec(), true
}

// SetListenTap implements mode.ListenTapper: a D-Star call is decoded for
// the browser's Listen only, as long as want says somebody listens. With no
// tap it is decoded to Recv, for the analog radio. A radio's raw frames
// (SetFrames) are not changed.
func (m *Mode) SetListenTap(tap func(call uint64, f *audio.Frame), want func() bool) {
	m.mu.Lock()
	m.listenTap, m.listenWant = tap, want
	m.mu.Unlock()
}

// SetFrames switches received calls to RecvFrames (on) or to decoded audio.
func (m *Mode) SetFrames(on bool) {
	m.mu.Lock()
	m.frames = on
	m.mu.Unlock()
}

// SetMuted puts the mode in the background (on): received voice is dropped
// before the vocoder or codec, and what is queued for decoding or for the
// radio is dropped. Back out of it (off), a call in progress plays from the
// next frame: on the frames path its header is sent again first, so the
// radio gets a whole call. A frame that sees the mode unmuted is always
// behind that header (both happen under mu).
func (m *Mode) SetMuted(on bool) {
	m.mu.Lock()
	m.muted = on
	m.Base.SetMuted(on)
	for {
		select {
		case <-m.dec:
			continue
		case <-m.frameC:
			continue
		default:
		}
		break
	}
	if !on && m.frames {
		for _, r := range m.rx {
			if r.on {
				m.pushFrame(mode.FrameEvent{Kind: mode.FrameHeader, Call: r.id, Header: r.hdr})
			}
		}
	}
	m.mu.Unlock()
}

// RecvFrames carries received calls as coded frames while SetFrames(true).
func (m *Mode) RecvFrames() <-chan mode.FrameEvent { return m.frameC }

func (m *Mode) pushFrame(ev mode.FrameEvent) {
	select {
	case m.frameC <- ev:
	default:
	}
}

// SendHeader starts a transmission of coded frames. On a DMR network the
// talkgroup and private flag of h are used when h.TG is set (the radio
// user's choice); otherwise the mode's target supplies them. The source
// is h.SrcID and h.Src when set, else the node's own.
//
// On a DMR network (BrandMeister, TGIF, DMR) a group call from RF to a
// talkgroup other than the target's retunes the mode first, through
// Connect as a tune from the UI does; see rfRetune.
//
// On D-Star, NXDN and P25 (network.SessionTX) the call belongs to the
// link session current when its header is taken: queued behind a slow
// encode until after a retune or an unlink, it goes nowhere (the encoder).
//
// A header that comes late (h.Keyed, an MMDVM hat's late entry) is
// refused with mode.ErrLinkChanged when the mode started, tuned or
// unlinked after the radio keyed up: on any network the speech held from
// before goes nowhere rather than to the new link. The two checks cover
// the two stages: Keyed the hold before the header, the session the
// queue after it; both are read in one lock, and Connect marks the link
// changed before it tunes, so no retune falls between them.
func (m *Mode) SendHeader(h network.CallHeader) error {
	if m.KeyedBeforeLink(h) {
		// Checked again with the session below; here so that a stale call
		// does not retune a DMR mode (rfRetune).
		return mode.ErrLinkChanged
	}
	if m.d.name == mode.BM && h.TG == parrotTG {
		h.Private = true // BrandMeister's Parrot is always a private call
	}
	if m.d.login {
		if short, msg := m.slotBlock(h.TG, h.Private, h.Slot); msg != "" {
			// Not passed on at all: no retune, nothing to the network.
			m.env.Logger().Info(m.d.name+": "+short, "src", h.SrcID)
			m.SetNote(msg)
			return mode.ErrCallConsumed
		}
	}
	if h.TG == 0 && m.d.login && m.arbitrates() {
		// A keyup with no talkgroup and nothing tuned goes to the call
		// hang's talkgroup, else the only static, which it tunes (rfRetune).
		m.mu.Lock()
		n, untuned := m.n, !m.tunedKeyLocked(m.rxKey(h.Slot))
		var tg uint32
		var ts int
		if untuned {
			tg, ts, _ = m.keyupTGLocked(n, h.Slot)
		}
		m.mu.Unlock()
		if untuned {
			if tg != 0 {
				h.TG, h.Private = tg, false
				if m.perSlot {
					h.Slot = ts
				}
			} else {
				m.SetNote(NoTuneNote)
			}
		}
	}
	retuned, err := m.rfRetune(h)
	if err != nil {
		return err
	}
	m.mu.Lock()
	n := m.n
	switch {
	case !retuned && m.keyedBeforeLinkLocked(h):
		// The link changed since the check above: taken with the session
		// (start.session) in this lock, so the call is refused here or
		// bound to the session it keyed up in.
		m.mu.Unlock()
		m.logLinkChanged(h)
		return mode.ErrLinkChanged
	case n == nil:
		m.mu.Unlock()
		return ErrNotStarted
	case m.pending && !retuned:
		// (After a retune the network may be logging in again, which marks
		// the mode pending; the header job waits for it, see rfRetune.)
		m.mu.Unlock()
		return ErrNotLinked
	case h.TG == 0 && m.rxKey(h.Slot) != 0 && !m.tunedKeyLocked(m.rxKey(h.Slot)):
		// A slot with nothing tuned has no destination; the other slot's
		// tune is not this one's.
		m.mu.Unlock()
		return ErrNotLinked
	case m.target == nil && m.d.login && !m.loggedIn:
		m.mu.Unlock()
		return ErrNotLoggedIn
	case m.target == nil && (h.TG == 0 || !m.d.login):
		m.mu.Unlock()
		return ErrNotLinked
	case !m.tuneReadyLocked(h.Slot):
		// The network has not taken the target: still tuning, or the tune
		// failed and the network may still be on the old link.
		m.mu.Unlock()
		return ErrNotLinked
	}
	prev := m.tx
	m.nextID++
	id := m.nextID
	m.tx, m.txSeq, m.txLast = id, 0, m.Now()
	base := m.nt
	if st, ok := m.tunes[h.Slot]; ok && m.perSlot {
		base = st.nt // the tune of the call's own slot
	}
	hdr := network.CallHeader{Call: id, Src: m.id.Callsign, SrcID: m.id.DMRID,
		TG: base.TG, Room: base.Room, Slot: base.Slot, Private: base.Private}
	if h.Src != "" {
		hdr.Src = h.Src
	}
	if h.SrcID != 0 {
		hdr.SrcID = h.SrcID
	}
	hdr.Suffix, hdr.DGID = h.Suffix, h.DGID
	if h.TG != 0 && m.d.login {
		hdr.TG, hdr.Private = h.TG, h.Private
	}
	if m.env.RFBothSlots && (h.Slot == 1 || h.Slot == 2) {
		hdr.Slot = h.Slot
	}
	m.txSlot = hdr.Slot
	m.holdLocked(hdr.Slot)
	start := job{call: id, start: &hdr, only: true, wait: retuned}
	if sn, ok := n.(network.SessionTX); ok {
		// The radio's call goes to the link it keyed up on, or nowhere:
		// queued behind a slow encode, it may reach the encoder after a
		// retune. Read with m.linked above, in this lock: a Connect after
		// it ends this session (Tune), so StartTXIn refuses the call.
		start.session, start.bound = sn.Session(), true
	}
	m.mu.Unlock()
	m.noteKeyUp(hdr.TG, hdr.Slot, hdr.Private)
	m.cutRXFor(hdr.Slot)
	m.rfTalkStart(h, hdr)
	if prev != 0 {
		select {
		case m.enc <- job{call: prev, end: true}:
		default:
			go func() { _ = n.EndTX(prev) }()
		}
	}
	select {
	case m.enc <- start:
		m.SetNote("")
		return nil
	default:
		m.mu.Lock()
		failed := m.tx == id
		if failed {
			m.tx, m.rfTalk = 0, false
		}
		m.mu.Unlock()
		if failed {
			m.talkEndFor(h.Slot)
		}
		return ErrBusy
	}
}

// rfRetune is the first step of SendHeader on a DMR network, a radio keying
// up the way a hotspot's radio does with other hotspot software: a group call to a
// talkgroup the mode is not tuned to tunes the mode to it first, through
// Connect (the target, state and network subscription change exactly as for
// a tune from the UI), and a call to TG 4000, group or private, unlinks,
// through Disconnect, and is not passed on (ErrCallConsumed). It does nothing
// for any other private call (the parrot, TG 9990, included), a mode that is not logged in, or while a
// network call is being received (on IPSC3 the unlink excepted): SendHeader then works as before.
//
// The tune is done when it returns: BrandMeister's CANCELLING and
// SUBSCRIPTION are written before the voice header is queued, on one
// socket, so the master sees them in that order and the call is not
// answered with "Talkgroup Blocked". retuned is true when the call follows
// a retune; the header job then also waits for a network that tunes in the
// background (network.Settler: DMR - Other logs in again).
func (m *Mode) rfRetune(h network.CallHeader) (retuned bool, err error) {
	if !m.d.login || h.TG == 0 || h.TG == parrotTG {
		return false, nil
	}
	if h.Private && !m.isUnlinkTG(h.TG) {
		return false, nil // a private call retunes nothing; only the unlink is the node's
	}
	if msg := m.ipsc3Refuse(h.TG, h.Private); msg != "" && !m.isUnlinkTG(h.TG) {
		// Not passed on: the server would only answer "not a valid talkgroup".
		// TG 4000 is not on the server's list but unlinks, as on DMR+.
		m.env.Logger().Info(m.d.name+": "+msg, "src", h.SrcID)
		m.SetNote(msg)
		return false, mode.ErrCallConsumed
	}
	if m.d.name == mode.Beacon && h.TG == ctl.BeaconTalkTG && !h.Private {
		return false, nil // TG 9 is where a Beacon node talks: the room stays as it is
	}
	slotted := m.rxKey(h.Slot) != 0 // a tune per slot: only the call's slot counts
	unlink := m.isUnlinkTG(h.TG)
	m.mu.Lock()
	// A Beacon room is busy with someone else's speech nearly all the time, so a radio's key-up on another
	// room's number dials it even while a call is received (the local call wins; Connect cuts the received one).
	// On IPSC3 an unlink unlinks then too: the server does not know TG 4000, so passed on it would only be
	// answered "not a valid talkgroup" (elsewhere the master unlinks on 4000 itself). On a hat this is a
	// network call not on the air yet: once it is, the RF endpoint refuses every key-up as busy.
	if m.n == nil || m.pending || !m.loggedIn || (m.rx[m.rxKey(h.Slot)].on && m.d.name != mode.Beacon && !(unlink && m.ipsc3)) {
		m.mu.Unlock()
		return false, nil
	}
	var from *mode.Target
	cur := m.nt
	if slotted {
		if st, ok := m.tunes[h.Slot]; ok {
			c := st.t
			from, cur = &c, st.nt
		}
	} else if m.target != nil {
		c := *m.target
		from = &c
	}
	m.mu.Unlock()
	log := m.env.Logger()
	rslot := 0
	if slotted {
		rslot = h.Slot
	}

	if unlink {
		if from != nil {
			log.Info(m.d.name+": unlinked from RF (TG "+strconv.FormatUint(uint64(h.TG), 10)+")", "from", fromName(from))
			if err := m.DisconnectSlot(context.Background(), rslot); err != nil {
				return false, err
			}
			m.retuned(rslot, nil)
		}
		return false, mode.ErrCallConsumed
	}
	both := m.env.RFBothSlots && (h.Slot == 1 || h.Slot == 2)
	// With both slots in use the same talkgroup on the other slot is
	// another target.
	if from != nil && cur.TG == h.TG && !cur.Private && (!both || cur.Slot == 0 || cur.Slot == h.Slot) {
		return false, nil
	}
	t := mode.Target{ID: strconv.FormatUint(uint64(h.TG), 10)}
	switch {
	case both:
		t.Slot = h.Slot
	case from != nil:
		t.Slot = from.Slot
	}
	log.Info(m.d.name+": retuned from RF", "from", fromName(from), "to", describe(t))
	if err := m.Connect(context.Background(), t); err != nil {
		return false, err
	}
	m.mu.Lock()
	var now *mode.Target
	if st, ok := m.tunes[h.Slot]; ok && slotted {
		c := st.t
		now = &c
	} else if m.target != nil {
		c := *m.target
		now = &c
	}
	m.mu.Unlock()
	m.retuned(rslot, now)
	return true, nil
}

func fromName(t *mode.Target) string {
	if t == nil {
		return "none"
	}
	return describe(*t)
}

func (m *Mode) retuned(slot int, t *mode.Target) {
	m.mu.Lock()
	f, fs := m.onRetune, m.onSlotRetune
	m.mu.Unlock()
	switch {
	case fs != nil:
		fs(slot, t)
	case f != nil:
		f(t)
	}
}

// rfTalkStart shows the RF call's talker (Via "rf"): the DMR ID and
// talkgroup of the call, and the slot it came in on. The callsign is left
// for the lookup by ID, as for a network talker with no callsign. A call
// that follows another one ends it first, so each gets its own entry.
func (m *Mode) rfTalkStart(h, hdr network.CallHeader) {
	m.mu.Lock()
	again, was := m.rfTalk, m.rfSlot
	m.rfTalk, m.rfSlot = true, h.Slot
	m.mu.Unlock()
	if again {
		m.talkEndFor(was)
	}
	tgt := hdr.Room
	if tgt == "" && hdr.TG != 0 {
		tgt = strconv.FormatUint(uint64(hdr.TG), 10)
	}
	call := network.CallHeader{Src: h.Src, SrcID: hdr.SrcID}.Callsign()
	m.TalkStart(mode.Talker{Callsign: call, ID: hdr.SrcID, Target: tgt, Via: "rf", Slot: h.Slot, Since: m.Now()})
}

// SendFrame queues one coded frame of the transmission.
func (m *Mode) SendFrame(f network.VoiceFrame) error {
	m.mu.Lock()
	n := m.n
	if n == nil {
		m.mu.Unlock()
		return ErrNotStarted
	}
	if m.tx == 0 {
		m.mu.Unlock()
		return ErrNoTX
	}
	codec := n.Codec()
	if f.Codec != codec || len(f.Data) != codecLen(codec) {
		m.mu.Unlock()
		return ErrCodec
	}
	id, seq := m.tx, m.txSeq
	m.txSeq++
	m.txLast = m.Now()
	m.mu.Unlock()
	select {
	case m.enc <- job{call: id, seq: seq, codec: codec, data: append([]byte(nil), f.Data...), raw: true}:
		return nil
	default:
		return ErrBusy
	}
}

// EndFrames ends the transmission.
func (m *Mode) EndFrames() error {
	m.EndTx()
	return nil
}

// unlinksIdle reports whether this mode sends a group call to TG 4000
// at login and before the logout. TGIF always does: it keeps the last link of
// an ID and slot across logins, so a talkgroup linked in an earlier session
// would stay linked, unseen by the node. BrandMeister (the BrandMeister mode
// on Homebrew, and DMR+ pointed at a BrandMeister master, which logs in the
// same way) does too, as the fallback when the node has no BrandMeister API
// key: the master keeps the dynamic talkgroups across logins. With a key the
// node drops them through the API instead, quietly (a 4000 call is answered
// with a spoken "not linked"). DMR+ on another master and BrandMeister over
// Rewind send nothing.
func (m *Mode) unlinksIdle() bool {
	return m.d.name == mode.TGIF || m.d.name == mode.Beacon || (m.dynamic && !m.hasBMKey())
}

// hasBMKey reports whether the BrandMeister mode has an API key (only its
// own settings hold one; DMR+ never has). The key itself is never logged.
func (m *Mode) hasBMKey() bool {
	return m.d.name == mode.BM && m.s.Get(KeyBMAPIKey, "") != ""
}

// dropsByAPI reports whether the login clears idle slots through the node's
// BrandMeister API drop (Env.BMDropDynamics) instead of a 4000 call.
func (m *Mode) dropsByAPI() bool {
	return m.dynamic && m.hasBMKey() && m.env.BMDropDynamics != nil
}

// loginSlots are the network slots of this mode's login: both for a duplex
// login (the hat's two slots go to this network), else the network's TS2.
func (m *Mode) loginSlots() []int {
	if m.env.RFBothSlots {
		return []int{1, 2}
	}
	return []int{2}
}

// unlinkSlots sends a group call to TG 4000 (as Unlink does) on each of
// slots, bounded by
// unlinkWait: the calls are written to the master before it returns.
// TGIF and BrandMeister without an API key do (unlinksIdle); any other mode sends nothing. Each send is logged at Info.
func (m *Mode) unlinkSlots(n network.Network, slots []int, why string) {
	pu, ok := n.(network.IdleUnlinker)
	if !ok || !m.unlinksIdle() || len(slots) == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, s := range slots {
			m.env.Logger().Info(fmt.Sprintf("%s: unlink: 4000 on TS%d (%s)", m.d.name, s, why))
			if err := pu.UnlinkIdle(context.Background(), s); err != nil {
				m.env.Logger().Warn(m.d.name+": unlink: call to 4000 failed", "slot", s, "err", err)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(unlinkWait):
		m.env.Logger().Warn(m.d.name + ": call to TG 4000 did not finish in time")
	}
}

// unlinkIdleSlots is called at each login: it sends the call to TG 4000
// on every network slot of the login that the mode has nothing tuned on (no
// target set, or none on that slot), before the tunes of a connect that
// waited for the login. A slot with a target to tune gets none.
func (m *Mode) unlinkIdleSlots(n network.Network) {
	priv := m.unlinksIdle()
	if !priv && !m.dropsByAPI() {
		return
	}
	m.mu.Lock()
	tuned := map[int]bool{}
	switch {
	case m.perSlot:
		for s := range m.tunes {
			tuned[s] = true
		}
	case m.target != nil:
		s := m.nt.Slot
		if s != 1 && s != 2 {
			s = 2
		}
		tuned[s] = true
	}
	m.mu.Unlock()
	var idle []int
	for _, s := range m.loginSlots() {
		if !tuned[s] {
			idle = append(idle, s)
		}
	}
	if priv {
		m.unlinkSlots(n, idle, "login, nothing to tune")
		return
	}
	m.dropIdleByAPI(idle)
}

// loginDrop is a BrandMeister API drop running for a slot since the login.
type loginDrop struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// dropIdleByAPI drops, in the background so the login is not held up, the
// dynamics BrandMeister may still hold on each idle slot, through the node's
// API drop. It is bounded by bmLoginDropWait, and a tune of the slot cancels
// it and waits for it (settleDrop) before the tune goes out, so a drop never
// lands after the new link; the goroutine also skips a slot that has got a
// target since the login.
func (m *Mode) dropIdleByAPI(slots []int) {
	for _, s := range slots {
		ctx, cancel := context.WithTimeout(context.Background(), bmLoginDropWait)
		d := &loginDrop{cancel: cancel, done: make(chan struct{})}
		m.mu.Lock()
		if m.drops == nil {
			m.drops = map[int]*loginDrop{}
		}
		if old := m.drops[s]; old != nil {
			old.cancel()
		}
		m.drops[s] = d
		m.mu.Unlock()
		go func(s int) {
			defer close(d.done)
			defer cancel()
			m.mu.Lock()
			busy := m.slotTunedLocked(s)
			m.mu.Unlock()
			if busy || ctx.Err() != nil {
				return
			}
			m.env.BMDropDynamics(ctx, s)
		}(s)
	}
}

// slotTunedLocked: the mode has a target on network slot s. Needs mu.
func (m *Mode) slotTunedLocked(s int) bool {
	if m.perSlot {
		_, ok := m.tunes[s]
		return ok
	}
	return m.target != nil && netSlot(m.nt.Slot) == s
}

// netSlot is the network slot 1 or 2 of a target slot (0 is TS2).
func netSlot(s int) int {
	if s == 1 {
		return 1
	}
	return 2
}

// settleDrop cancels the login drop of slot s, if any, and waits for it to
// end (a cancelled request returns at once), so a tune of the slot is never
// overtaken by it.
func (m *Mode) settleDrop(s int) {
	s = netSlot(s)
	m.mu.Lock()
	d := m.drops[s]
	delete(m.drops, s)
	m.mu.Unlock()
	if d == nil {
		return
	}
	d.cancel()
	select {
	case <-d.done:
	case <-time.After(unlinkWait):
	}
}

// LoopGuardExempt is true for Beacon. A QSO One echo room plays the radio's
// own call back under the radio's own DMR ID, which the RF endpoint's loop
// guard would otherwise drop as its own transmission coming back. No QSO One
// room relays a station's own call in any other way, so there is no loop to
// guard against.
func (m *Mode) LoopGuardExempt() bool { return m.d.name == mode.Beacon }
