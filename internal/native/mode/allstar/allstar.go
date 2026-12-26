package allstar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/register"
	"github.com/w1jar/nodespot/internal/native/statpost"
)

// Link is the part of *iax2.Call the mode uses, so tests can fake it.
type Link interface {
	Recv() <-chan iax2.Frame
	Events() <-chan iax2.Event
	Done() <-chan struct{}
	Err() error
	Key(on bool) error
	Send(f iax2.Frame)
	Hangup() error
}

// Registrar is the part of *register.Registrar the mode uses.
type Registrar interface {
	Start(ctx context.Context) error
	Stop()
	Ready() bool
	Status() register.Status
	Changed() <-chan struct{}
}

// StatPost is the part of *statpost.Reporter the mode uses.
type StatPost interface {
	Start(ctx context.Context) error
	Stop()
	Keyed(on bool)
	LinksChanged()
}

// Options are injectable for tests. Zero values use the real network.
type Options struct {
	// Resolve maps a node number to its IAX2 address.
	Resolve func(ctx context.Context, node string) (netip.AddrPort, error)
	// Dial places the call.
	Dial func(ctx context.Context, cfg iax2.Config) (Link, error)
	// NewRegistrar builds the registrar.
	NewRegistrar func(cfg register.Config) (Registrar, error)
	// NewStatPost builds the status reporter.
	NewStatPost func(cfg statpost.Config) (StatPost, error)
	// RetryMin and RetryMax bound the reconnect delay (5 s and 60 s).
	RetryMin, RetryMax time.Duration
	// ReadyPoll is how often a waiting link checks the registrar (1 s).
	ReadyPoll time.Duration
	// ListenAddr overrides the incoming link listener's address (tests).
	ListenAddr netip.AddrPort
	// Server is the incoming link listener's template (tests: clock,
	// limits).
	Server iax2.ServerConfig
	// The monitored nodes' times (monitor.go; tests).
	MonitorStart, MonitorGrace, MonitorSettled, MonitorRefusedWait, MonitorTick time.Duration
}

// Mode is the AllStar mode.
type Mode struct {
	mode.Base

	env      mode.Env
	node     string
	password string
	callsign string
	doReg    bool
	keepReg  bool // register while the mode is off too
	regURL   string
	interval time.Duration
	doStat   bool // send status reports to AllStarLink
	statURL  string
	statIv   time.Duration
	linkWait time.Duration
	retry    bool
	iaxPort  int
	inbound  bool        // accept incoming links
	apps     bool        // and phone apps and the Web Transceiver
	policy   iax2.Policy // who may link in
	opt      Options

	// opMu orders Start, Stop, Connect, Disconnect and accepting an
	// incoming link.
	opMu    sync.Mutex
	mu      sync.Mutex
	started bool
	runKick chan struct{} // Start and Stop: RunBackground checks started
	srv     *iax2.Server  // the incoming link listener, while started
	running bool          // a link (or an attempt at one) owns the mode
	reg     Registrar
	regBG   bool               // RunBackground runs and registers while started
	sp      StatPost           // the status reporter, while RunBackground runs
	cancel  context.CancelFunc // the current link attempt
	wg      sync.WaitGroup
	link    Link
	keyed   bool
	keyc    chan bool // the wanted key state for the current link's keyer

	// The monitored nodes (monitor.go). mons, hangFor and holdFor never
	// change; monCancel is guarded by opMu, the rest by mu.
	mons      []*monitor
	hangFor   time.Duration // the call hang (0: off)
	holdFor   time.Duration // the tune hold (0: forever)
	monCancel context.CancelFunc
	monWg     sync.WaitGroup
	floor     *monitor // whose call plays
	hangNode  string   // the call hang's node, until hangUntil
	hangUntil time.Time
	heard     heardLast
	up        *keyup    // a keyup waiting for its link
	nowhere   bool      // this transmission had nowhere to go when it started
	dropping  bool      // the link is being dropped: the monitors wait
	heldAt    time.Time // the link's last keyup or call with speech
	onRetune  func(*mode.Target)
}

var _ mode.Mode = (*Mode)(nil)
var _ mode.Retuner = (*Mode)(nil)
var _ mode.LastHearer = (*Mode)(nil)
var _ mode.Background = (*Mode)(nil)
var _ mode.Muter = (*Mode)(nil)

// New builds the mode from its settings.
func New(env mode.Env, s mode.Settings, opt Options) (*Mode, error) {
	m := &Mode{env: env, opt: opt, runKick: make(chan struct{}, 1)}
	m.Init(mode.AllStar, "AllStar", env.Clock())
	var err error
	m.node = s.Get(KeyNode, "")
	m.password = s.Get(KeyPassword, "")
	m.callsign = env.Callsign
	if m.doReg, err = s.Bool(KeyRegister, true); err != nil {
		return nil, err
	}
	if m.keepReg, err = s.Bool(KeyKeepReg, true); err != nil {
		return nil, err
	}
	m.regURL = s.Get(KeyRegisterURL, register.DefaultURL)
	iv, err := s.Int(KeyIntervalS, 60)
	if err != nil {
		return nil, err
	}
	m.interval = time.Duration(iv) * time.Second
	if m.doStat, err = s.Bool(KeyStatPost, true); err != nil {
		return nil, err
	}
	m.statURL = s.Get(KeyStatPostURL, statpost.DefaultURL)
	siv, err := s.Int(KeyStatPostS, 60)
	if err != nil {
		return nil, err
	}
	m.statIv = statpost.ClampInterval(time.Duration(siv) * time.Second)
	lw, err := s.Int(KeyLinkWaitS, defaultLinkWait)
	if err != nil {
		return nil, err
	}
	m.linkWait = time.Duration(lw) * time.Second
	if m.retry, err = s.Bool(KeyReconnect, true); err != nil {
		return nil, err
	}
	if m.iaxPort, err = s.Int(KeyIAXPort, 0); err != nil {
		return nil, err
	}
	if m.inbound, err = s.Bool(KeyInbound, false); err != nil {
		return nil, err
	}
	if m.apps, err = s.Bool(KeyInboundApps, false); err != nil {
		return nil, err
	}
	m.policy = policy(s)
	if err = m.initMonitors(s); err != nil {
		return nil, err
	}
	if m.inbound {
		m.SetInbound(&mode.Inbound{Port: m.listenPort(), Reason: reasonInactive})
	}
	if m.opt.Resolve == nil {
		r := &iax2.Resolver{DNS: net.DefaultResolver, Domain: s.Get(KeyNodeDomain, "")}
		m.opt.Resolve = r.Resolve
	}
	if m.opt.Dial == nil {
		m.opt.Dial = func(ctx context.Context, cfg iax2.Config) (Link, error) {
			c, err := iax2.Dial(ctx, cfg)
			if err != nil {
				return nil, err
			}
			return c, nil
		}
	}
	if m.opt.NewRegistrar == nil {
		m.opt.NewRegistrar = func(cfg register.Config) (Registrar, error) {
			return register.New(cfg)
		}
	}
	if m.opt.NewStatPost == nil {
		m.opt.NewStatPost = func(cfg statpost.Config) (StatPost, error) {
			return statpost.New(cfg)
		}
	}
	if m.opt.RetryMin <= 0 {
		m.opt.RetryMin = 5 * time.Second
	}
	if m.opt.RetryMax <= 0 {
		m.opt.RetryMax = time.Minute
	}
	if m.opt.ReadyPoll <= 0 {
		m.opt.ReadyPoll = time.Second
	}
	return m, nil
}

// RunBackground keeps the node registered with AllStarLink and runs the
// status reporter, which reports only while the mode runs, until ctx ends.
// By default the node stays registered while AllStar is off too, so other
// nodes still know its address when it starts again. With "keep
// registration" off it registers only while the mode runs (active or in the
// background): then AllStarLink does not send incoming links for the node
// number to a node with AllStar off, which matters when another machine
// uses the same node number.
// Without a password, or with registration turned off, it does not
// register; with status reports off too it returns at once.
func (m *Mode) RunBackground(ctx context.Context) {
	if m.doStat {
		defer m.startStatPost(ctx)()
	}
	if !m.registers() {
		if m.doStat {
			<-ctx.Done()
		}
		return
	}
	m.mu.Lock()
	m.regBG = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.regBG = false
		m.mu.Unlock()
	}()
	for {
		if m.regWanted() {
			m.register(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.runKick:
		}
	}
}

// regWanted reports whether the node should be registered now.
func (m *Mode) regWanted() bool { return m.keepReg || m.isStarted() }

// registers reports whether the mode registers with AllStarLink.
func (m *Mode) registers() bool { return m.doReg && m.password != "" }

// kickRun tells RunBackground that the mode started or stopped.
func (m *Mode) kickRun() {
	select {
	case m.runKick <- struct{}{}:
	default:
	}
}

// register keeps the registration current until it is no longer wanted
// (regWanted) or ctx ends.
func (m *Mode) register(ctx context.Context) {
	cfg := register.Config{
		Node: m.node, Password: m.password, Port: m.regPort(),
		URL: m.regURL, Interval: m.interval,
		LookupHost: net.DefaultResolver.LookupHost,
	}
	r, err := m.opt.NewRegistrar(cfg)
	if err != nil {
		m.env.Logger().Warn("allstar: registration not started", "err", err)
		m.SetRegistration(&mode.Registration{LastError: err.Error()})
		return
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := r.Start(rctx); err != nil {
		m.env.Logger().Warn("allstar: registration not started", "err", err)
		return
	}
	m.mu.Lock()
	m.reg = r
	m.mu.Unlock()
	m.updateReg(r)
	defer func() {
		r.Stop()
		m.mu.Lock()
		if m.reg == r {
			m.reg = nil
		}
		m.mu.Unlock()
		m.SetRegistration(nil)
		m.Emit(mode.Event{Kind: mode.EventState, State: m.State()})
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.Changed():
			m.updateReg(r)
		case <-m.runKick:
			if !m.regWanted() {
				return
			}
		}
	}
}

// startStatPost starts the status reporter and returns the func that stops
// it. A reporter that cannot start is logged and the node runs without it.
func (m *Mode) startStatPost(ctx context.Context) (stop func()) {
	sp, err := m.opt.NewStatPost(statpost.Config{
		Node: m.node, URL: m.statURL, Interval: m.statIv, Version: m.env.Version,
		Links: m.statLinks, Running: m.isStarted, Logger: m.env.Logger(),
	})
	if err == nil {
		err = sp.Start(ctx)
	}
	if err != nil {
		m.env.Logger().Warn("allstar: status reports not started", "err", err)
		return func() {}
	}
	m.mu.Lock()
	m.sp = sp
	keyed := m.keyed
	m.mu.Unlock()
	if keyed {
		sp.Keyed(true)
	}
	return func() {
		m.mu.Lock()
		if m.sp == sp {
			m.sp = nil
		}
		m.mu.Unlock()
		sp.Stop()
	}
}

// SetTarget and SetState change what statLinks reports, so they tell the
// status reporter, which then posts the links at once as app_rpt does.
func (m *Mode) SetTarget(t *mode.Target) {
	m.Base.SetTarget(t)
	m.statKick()
}

func (m *Mode) SetState(s mode.State, detail, err string) {
	m.Base.SetState(s, detail, err)
	m.statKick()
}

func (m *Mode) statKick() {
	m.mu.Lock()
	sp := m.sp
	m.mu.Unlock()
	if sp != nil {
		sp.LinksChanged()
	}
}

// isStarted reports whether the mode runs, active or in the background.
// Status reports are sent only then: a node with AllStar off is not on
// AllStarLink's stats page.
func (m *Mode) isStarted() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.started
}

// statLinks are the links for the status report: the current one, "T" once up,
// "C" while it is being dialed or retried, and the monitored nodes.
func (m *Mode) statLinks() []statpost.Link {
	st := m.Status()
	mons := m.monitorLinks()
	if st.Target == nil || st.Target.ID == "" {
		return mons
	}
	lm := rune(statpost.ModeConnecting)
	if st.State == mode.StateConnected {
		lm = statpost.ModeTransceive
	}
	return append([]statpost.Link{{Node: st.Target.ID, Mode: lm}}, mons...)
}

func (m *Mode) updateReg(r Registrar) {
	st := r.Status()
	prev := m.Status().Registration
	m.SetRegistration(&mode.Registration{
		Registered: st.Registered, Ready: r.Ready(), PublicIP: st.PublicIP, DNSOK: st.DNSOK,
		LastAttempt: st.LastAttempt, LastSuccess: st.LastSuccess, Since: st.Since, LastError: st.LastError,
		HTTPStatus: st.HTTPStatus,
	})
	if prev == nil || prev.Registered != st.Registered || prev.LastError != st.LastError {
		if st.Registered {
			m.env.Logger().Info("allstar: registered", "node", m.node)
		} else if st.LastError != "" {
			m.env.Logger().Warn("allstar: registration failed", "node", m.node, "err", st.LastError)
		}
		m.Emit(mode.Event{Kind: mode.EventState, State: m.State()})
	}
}

// reasonInactive is why a mode that is not active does not listen.
const reasonInactive = "ASL is not the active mode"

// listenPort is the UDP port incoming links arrive on.
func (m *Mode) listenPort() int {
	if m.iaxPort > 0 {
		return m.iaxPort
	}
	return iax2.DefaultPort
}

// regPort is the port the registration announces: the listener's while
// incoming links are on (other nodes call it), else the local IAX2 port
// (0: the registration server's default).
func (m *Mode) regPort() int {
	if m.inbound {
		return m.listenPort()
	}
	return m.iaxPort
}

// Start makes the mode ready. AllStar has no login of its own: the
// registration runs in the background. With incoming links on it starts
// the listener; a listener that cannot bind is reported in the status,
// and the mode is ready for outgoing links anyway.
func (m *Mode) Start(context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.started = true
	m.mu.Unlock()
	m.kickRun() // register
	m.SetState(mode.StateReady, "node "+m.node, "")
	if m.inbound {
		m.listen()
	}
	m.startMonitors()
	return nil
}

// listen starts the incoming link listener. Called with opMu.
func (m *Mode) listen() {
	cfg := m.opt.Server
	cfg.LocalNode = m.node
	cfg.ListenAddr = netip.AddrPortFrom(netip.IPv4Unspecified(), uint16(m.listenPort()))
	if m.opt.ListenAddr.IsValid() {
		cfg.ListenAddr = m.opt.ListenAddr
	}
	cfg.Resolve = m.opt.Resolve
	cfg.Policy = m.policy
	cfg.Apps = m.apps
	cfg.Admit = m.admit
	cfg.OnCall = m.acceptIncoming
	cfg.OnRefuse = m.refused
	cfg.Call.Callsign = m.callsign
	if cfg.Logger == nil {
		cfg.Logger = m.env.Logger()
	}
	cfg.Call.Logger = cfg.Logger
	srv, err := iax2.Listen(cfg)
	if err != nil {
		m.env.Logger().Warn("allstar: not accepting incoming connections", "port", m.listenPort(), "err", err)
		reason := fmt.Sprintf("cannot listen on UDP %d", m.listenPort())
		if errors.Is(err, syscall.EADDRINUSE) {
			reason += ": the port is in use by another program"
		} else {
			reason += ": " + err.Error()
		}
		m.UpdateInbound(func(in *mode.Inbound) { in.Listening, in.Reason = false, reason })
		return
	}
	m.mu.Lock()
	m.srv = srv
	m.mu.Unlock()
	port := int(srv.Addr().Port())
	m.env.Logger().Info("allstar: accepting incoming connections", "node", m.node, "port", port)
	m.UpdateInbound(func(in *mode.Inbound) { in.Listening, in.Port, in.Reason = true, port, "" })
}

// unlisten closes the listener. Called with opMu.
func (m *Mode) unlisten() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	m.UpdateInbound(func(in *mode.Inbound) { in.Listening, in.Port, in.Reason = false, m.listenPort(), reasonInactive })
}

// admit answers busy unless the mode is started and has no link and no
// link attempt.
func (m *Mode) admit(iax2.Caller) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case !m.started:
		return fmt.Errorf("%w: %s", iax2.ErrBusy, reasonInactive)
	case m.running || m.link != nil:
		return fmt.Errorf("%w: already linked", iax2.ErrBusy)
	}
	return nil
}

// refused records a refused incoming link for the status.
func (m *Mode) refused(r iax2.Refusal) {
	m.UpdateInbound(func(in *mode.Inbound) {
		in.LastRefused = &mode.Refused{Node: r.Node, Name: r.Name, App: r.App, Callsign: r.Callsign,
			Addr: r.Addr.Addr().String(), At: r.At, Reason: r.Reason, Busy: r.Busy}
	})
	m.Emit(mode.Event{Kind: mode.EventState, State: m.State(), Text: "incoming link from " + r.Caller.String() + " refused"})
}

// acceptIncoming takes an answered incoming call as the mode's link. It
// behaves like an outgoing link until either side ends it, and is never
// redialed.
func (m *Mode) acceptIncoming(c *iax2.Call) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	if !m.started || m.running || m.link != nil {
		m.mu.Unlock()
		m.env.Logger().Info("allstar: incoming link dropped: busy", "node", c.RemoteNode())
		_ = c.Hangup()
		return
	}
	m.ownLocked()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.mu.Unlock()
	// An app caller's RemoteNode and RemoteName are its callsign.
	t := mode.Target{ID: c.RemoteNode(), Name: c.RemoteName(), Incoming: true, App: c.Caller().App}
	m.SetTarget(&t)
	m.SetLinkStats(nil)
	m.SetLinks(nil)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer m.release()
		err := m.pump(ctx, t, c, false)
		if ctx.Err() != nil {
			_ = c.Hangup()
			return
		}
		msg := "incoming link from " + t.ID + " ended"
		if err != nil && !farEnded(err) {
			msg = fmt.Sprintf("incoming link from %s: %v", t.ID, err)
		}
		m.env.Logger().Info("allstar: "+msg, "node", m.node)
		m.SetTarget(nil)
		m.SetLinks(nil)
		m.SetState(mode.StateReady, "node "+m.node, "")
	}()
}

// release marks the mode free for an incoming link and the monitored nodes.
func (m *Mode) release() {
	m.mu.Lock()
	m.running = false
	m.up = nil // the link a keyup waited for did not come up
	m.mu.Unlock()
	m.kickMonitors()
}

// Connect links to node t.ID, dropping the current link.
func (m *Mode) Connect(ctx context.Context, t mode.Target) error {
	if !ValidNode(t.ID) {
		return fmt.Errorf("ASL: %q is not a node number", t.ID)
	}
	if t.ID == m.node {
		return errors.New("ASL: cannot link to our own node")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return errors.New("ASL: mode is not started")
	}
	m.mu.Unlock()
	m.connectLocked(t)
	return nil
}

// connectLocked is Connect with opMu held, the mode started and t checked.
func (m *Mode) connectLocked(t mode.Target) {
	m.drop()
	lctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancel = cancel
	m.ownLocked()
	m.mu.Unlock()
	tt := t
	tt.Incoming, tt.App = false, false
	if tt.Name == "" {
		tt.Name = nodeName(t.ID)
	}
	m.SetTarget(&tt)
	m.SetLinkStats(nil)
	m.SetState(mode.StateConnecting, "linking to "+t.ID, "")
	m.wg.Add(1)
	go m.run(lctx, tt)
}

// drop cancels the current link and waits for it. The monitored nodes stay
// silent until undrop, or ownLocked and that link's end.
func (m *Mode) drop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.dropping = true
	m.hangNode = ""
	m.floor = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
	m.TalkEnd()
	m.Flush()
}

// undrop lets the monitored nodes play after drop. A keyup that was about to
// connect does not any more: the operator has just disconnected.
func (m *Mode) undrop() {
	m.mu.Lock()
	m.dropping, m.up = false, nil
	m.mu.Unlock()
	m.kickMonitors()
}

// Disconnect drops the link.
func (m *Mode) Disconnect(context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.drop()
	m.SetTarget(nil)
	defer m.undrop()
	m.mu.Lock()
	started := m.started
	m.mu.Unlock()
	if started {
		m.SetState(mode.StateReady, "node "+m.node, "")
	}
	return nil
}

// Stop drops the link. The registration keeps running in RunBackground.
func (m *Mode) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.started = false // refuse incoming links from here
	m.mu.Unlock()
	m.kickRun() // stop registering
	m.drop()
	m.stopMonitors()
	m.undrop()
	m.unlisten()
	m.SetTarget(nil)
	m.SetState(mode.StateIdle, "", "")
	return nil
}

// Send sends one frame of radio audio, keying the link on the first. It
// never blocks: keying is a round trip to the IAX2 session, so it is handed
// to the link's keyer goroutine. Frames queued before the key takes effect
// are kept by the call and sent once it is keyed. With no link, a keyup during
// the call hang connects to the monitored node heard last.
func (m *Mode) Send(f audio.Frame) {
	m.mu.Lock()
	l := m.link
	if l == nil {
		m.sendUnlinkedLocked(f)
	} else {
		m.heldAt = m.Now()
	}
	keyNow := l != nil && !m.keyed
	sp := m.sp
	if keyNow {
		m.keyed = true
		wantKey(m.keyc, true)
	}
	m.mu.Unlock()
	if l == nil {
		return
	}
	if keyNow && sp != nil {
		sp.Keyed(true)
	}
	l.Send(f)
}

// TxLinked reports whether audio sent now goes anywhere: a node is linked,
// whichever side called, or a keyup connects to a monitored one.
func (m *Mode) TxLinked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.link != nil || m.up != nil || m.keyupNodeLocked(m.Now()) != ""
}

// EndTx unkeys the link. Like Send it never blocks.
func (m *Mode) EndTx() {
	m.mu.Lock()
	was := m.keyed
	if m.link != nil && was {
		wantKey(m.keyc, false)
	}
	m.keyed = false
	m.nowhere = false
	if m.up != nil {
		m.up.ended = true
	}
	sp := m.sp
	m.mu.Unlock()
	if was && sp != nil {
		sp.Keyed(false)
	}
}

// wantKey records on as the wanted key state in c (buffer 1), replacing a
// state the keyer has not picked up yet, so the keyer always ends on the
// latest request. Called with m.mu, so there is one writer at a time.
func wantKey(c chan bool, on bool) {
	if c == nil {
		return
	}
	select {
	case <-c:
	default:
	}
	select {
	case c <- on:
	default:
	}
}

// keyer applies the wanted key state to l until stop closes.
func (m *Mode) keyer(l Link, c <-chan bool, stop <-chan struct{}) {
	applied := false
	for {
		select {
		case <-stop:
			return
		case on := <-c:
			if on == applied {
				continue
			}
			if err := l.Key(on); err != nil {
				m.env.Logger().Debug("allstar: key", "on", on, "err", err)
				continue
			}
			applied = on
		}
	}
}

// waitReady holds a link until the registrar says DNS is ready, up to
// linkWait. It returns false when ctx ends.
func (m *Mode) waitReady(ctx context.Context) bool {
	return m.regWait(ctx, func() { m.SetState(mode.StateConnecting, "waiting for registration", "") })
}

// regWait waits, up to linkWait, until the registration is ready, so that
// the far node can link back. The registrar starts with the mode, so right
// after Start it may not be there yet. onWait, if not nil, is called once
// before a wait. False: ctx ended.
func (m *Mode) regWait(ctx context.Context, onWait func()) bool {
	ready := func() bool {
		m.mu.Lock()
		r, bg := m.reg, m.regBG
		m.mu.Unlock()
		return !bg || (r != nil && r.Ready()) // no RunBackground: no registrar to wait for
	}
	if !m.registers() || m.linkWait <= 0 || ready() {
		return ctx.Err() == nil
	}
	if onWait != nil {
		onWait()
	}
	deadline := time.NewTimer(m.linkWait)
	defer deadline.Stop()
	tick := time.NewTicker(m.opt.ReadyPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			m.env.Logger().Warn("allstar: registration not ready, dialing anyway", "node", m.node)
			return true
		case <-tick.C:
			if ready() {
				return true
			}
		}
	}
}

// run keeps the link to t until ctx ends.
func (m *Mode) run(ctx context.Context, t mode.Target) {
	defer m.wg.Done()
	defer m.release()
	delay := m.opt.RetryMin
	l := m.takeMonitor(t.ID) // its call goes on as the link
	for {
		if l == nil {
			if !m.waitReady(ctx) {
				return
			}
			m.SetState(mode.StateConnecting, "linking to "+t.ID, "")
		}
		began := time.Now()
		err := m.linkOnce(ctx, t, l)
		l = nil
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errLapsed) {
			m.env.Logger().Info("allstar: tune ended, no voice for the tune hold", "node", t.ID)
			m.SetTarget(nil)
			m.SetLinks(nil)
			m.SetState(mode.StateReady, "node "+m.node, "")
			m.retuned(nil)
			return
		}
		msg := "link to " + t.ID + " dropped"
		if err != nil {
			msg = fmt.Sprintf("link to %s: %v", t.ID, err)
			if errors.Is(err, iax2.ErrHungUp) || errors.Is(err, iax2.ErrRejected) {
				msg += m.registrationHint()
				if since, _, ok := m.newReg(); ok {
					m.SetRefusedOut(&mode.RefusedOut{
						Node: t.ID, Cause: causeOf(err), At: m.env.Clock()(),
						Registered: since, Until: since.Add(newRegistration),
					})
				}
			}
		}
		m.env.Logger().Warn("allstar: "+msg, "node", m.node)
		if farEnded(err) {
			// The far node dropped us on purpose (a disconnect string or a
			// hangup). Like app_rpt we do not redial: the far operator must
			// be able to end the link. The node clears the saved target
			// when it sees the mode ready with none.
			if _, _, newReg := m.newReg(); !newReg && time.Since(began) >= m.opt.MonitorSettled {
				m.endMonitor(t.ID, monitorErr(err)) // not a refusal
			}
			m.SetTarget(nil)
			m.SetState(mode.StateReady, "node "+m.node, msg)
			return
		}
		m.SetState(mode.StateError, "", msg)
		if !m.retry || errors.Is(err, iax2.ErrRejected) || errors.Is(err, iax2.ErrAuth) || errors.Is(err, iax2.ErrNodeNotFound) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay *= 2
		if delay > m.opt.RetryMax {
			delay = m.opt.RetryMax
		}
	}
}

// newRegistration is how long after registering other nodes may still
// refuse us: they only learn our address when their node lists update.
const newRegistration = 10 * time.Minute

// registrationHint explains a refused or dropped link when our registration
// is recent, or returns "".
func (m *Mode) registrationHint() string {
	_, age, ok := m.newReg()
	if !ok {
		return ""
	}
	return fmt.Sprintf(" (registered %d min ago; other nodes may refuse calls for up to ~10 min until their node lists update)", int(age/time.Minute))
}

// newReg reports whether our registration is recent enough that other
// nodes may still refuse us, with when it started and its age.
func (m *Mode) newReg() (since time.Time, age time.Duration, ok bool) {
	m.mu.Lock()
	r := m.reg
	m.mu.Unlock()
	if r == nil {
		return time.Time{}, 0, false
	}
	since = r.Status().Since
	if since.IsZero() {
		return time.Time{}, 0, false
	}
	age = m.env.Clock()().Sub(since)
	if age < 0 || age >= newRegistration {
		return time.Time{}, 0, false
	}
	return since, age, true
}

// causeOf is the far node's reason in a hang-up or reject error ("cause
// code 0"), or "".
func causeOf(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 {
		return s[i+2:]
	}
	return ""
}

// linkStats converts call counters for the status.
func linkStats(st iax2.Stats) *mode.LinkStats {
	return &mode.LinkStats{
		RxVoiceFull: st.RxVoiceFull, RxVoiceMini: st.RxVoiceMini, TxVoice: st.TxVoice,
		VNAKSent: st.VNAKSent, VNAKRecv: st.VNAKRecv, Retransmits: st.Retransmits,
		ParseErrors: st.ParseErrors, Dropped: st.Dropped, Gaps: st.Gaps,
	}
}

// statsLink is the optional part of a Link that reports counters.
type statsLink interface{ Stats() iax2.Stats }

// farEnded reports whether err means the far node ended the link itself,
// as opposed to a transport failure or a timeout worth retrying.
func farEnded(err error) bool {
	return errors.Is(err, iax2.ErrDisconnected) || errors.Is(err, iax2.ErrHungUp)
}

// fixedPort reports whether outgoing links leave from the IAX port: they
// do while incoming links are off and a port is set.
func (m *Mode) fixedPort() bool { return m.iaxPort > 0 && !m.inbound }

// linkOnce pumps one call until it ends or ctx ends: l, a monitor's, or one it
// dials. A call that is left while it is up goes back to the monitor of its
// node, or is hung up.
func (m *Mode) linkOnce(ctx context.Context, t mode.Target, l Link) error {
	taken := l != nil
	if !taken {
		var err error
		if l, err = m.dial(ctx, t.ID, true); err != nil {
			return err
		}
	}
	err := m.pump(ctx, t, l, taken)
	if errors.Is(err, errLeft) || errors.Is(err, errLapsed) {
		// Unkeyed for certain (pump stopped the keyer): a monitor never sends.
		if kerr := l.Key(false); kerr != nil || !m.giveBack(t.ID, l) {
			_ = l.Hangup()
		}
	}
	return err
}

// dial calls node. ownPort: from the IAX2 port when one is set (fixedPort).
func (m *Mode) dial(ctx context.Context, node string, ownPort bool) (Link, error) {
	addr, err := m.opt.Resolve(ctx, node)
	if err != nil {
		return nil, err
	}
	cfg := iax2.Config{LocalNode: m.node, RemoteNode: node, Addr: addr,
		Secret: m.password, Callsign: m.callsign, Logger: m.env.Logger()}
	// The listener owns the local port while incoming links are on, so
	// outgoing calls then leave from a free port (app_rpt checks only the
	// IP).
	if ownPort && m.fixedPort() {
		cfg.ListenAddr = netip.AddrPortFrom(netip.IPv4Unspecified(), uint16(m.iaxPort))
	}
	return m.opt.Dial(ctx, cfg)
}

// pump runs one call, outgoing or incoming, until it ends (its error), ctx
// ends (errLeft) or the tune hold does (errLapsed); after the last two the
// call is still up, and unkeyed or about to be, for the caller to end. taken:
// the call was a monitor's, and may be in the middle of the far side's keyup.
func (m *Mode) pump(ctx context.Context, t mode.Target, l Link, taken bool) error {
	keyc, stop := make(chan bool, 1), make(chan struct{})
	var kwg sync.WaitGroup
	kwg.Add(1)
	go func() { defer kwg.Done(); m.keyer(l, keyc, stop) }()
	m.mu.Lock()
	m.link = l
	m.keyed = false
	m.keyc = keyc
	m.heldAt = m.Now()
	var stat StatPost
	if !t.Incoming {
		if first := m.takeKeyupLocked(t.ID); len(first) > 0 {
			// The keyup that made this link: what it said so far.
			m.keyed = true
			wantKey(keyc, true)
			for _, f := range first {
				l.Send(f)
			}
			stat = m.sp
		}
	}
	m.mu.Unlock()
	if stat != nil {
		stat.Keyed(true)
	}
	detail := "linked to " + t.ID
	if t.Incoming {
		detail = "incoming link from " + t.ID
		if t.App {
			detail = "incoming from app " + t.ID
		}
		m.env.Logger().Info("allstar: incoming link", "node", m.node, "from", t.ID, "app", t.App)
	} else {
		m.env.Logger().Info("allstar: linked", "node", m.node, "to", t.ID)
	}
	m.SetRefusedOut(nil) // a working link: other nodes know our address
	m.SetState(mode.StateConnected, detail, "")
	defer func() {
		m.mu.Lock()
		m.link = nil
		was := m.keyed
		m.keyed = false
		m.keyc = nil
		sp := m.sp
		m.mu.Unlock()
		if was && sp != nil {
			sp.Keyed(false)
		}
		// The call has ended (or Hangup returned), so a Key in progress
		// returns and the keyer sees stop.
		close(stop)
		kwg.Wait()
		m.TalkEnd()
	}()
	recv, events := l.Recv(), l.Events()
	if taken && rxKeyed(l) {
		m.handle(t, iax2.Event{Kind: iax2.EventRxKey, Keyed: true})
	}
	var holdTick <-chan time.Time
	speech := 0 // frames with sound since the far side keyed
	if m.holds(&t) {
		tk := time.NewTicker(m.opt.MonitorTick)
		defer tk.Stop()
		holdTick = tk.C
	}
	var statTick <-chan time.Time
	sl, hasStats := l.(statsLink)
	if hasStats {
		tk := time.NewTicker(2 * time.Second)
		defer tk.Stop()
		statTick = tk.C
		defer func() {
			m.SetLinkStats(linkStats(sl.Stats()))
		}()
	}
	for {
		select {
		case <-statTick:
			m.SetLinkStats(linkStats(sl.Stats()))
		case <-ctx.Done():
			return errLeft
		case <-holdTick:
			m.mu.Lock()
			over := !m.keyed && m.Now().Sub(m.heldAt) >= m.holdFor
			m.mu.Unlock()
			if over {
				return errLapsed
			}
		case f, ok := <-recv:
			if !ok {
				recv = nil
				continue
			}
			if holdTick != nil && hasSound(&f) {
				if speech++; speech >= monitorMinSpeech { // not a kerchunk
					m.mu.Lock()
					m.heldAt = m.Now()
					m.mu.Unlock()
				}
			}
			m.Deliver(f)
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Kind == iax2.EventRxKey {
				speech = 0 // at both ends: a frame can come before its key-up
			}
			m.handle(t, ev)
		case <-l.Done():
			if err := l.Err(); err != nil {
				return err
			}
			return errors.New("call ended")
		}
	}
}

func (m *Mode) handle(t mode.Target, ev iax2.Event) {
	switch ev.Kind {
	case iax2.EventRxKey:
		if ev.Keyed {
			m.TalkStart(mode.Talker{Callsign: t.ID, Name: t.Name, Target: t.ID})
		} else {
			m.TalkEnd()
		}
	case iax2.EventLinkList:
		var l []string
		for _, e := range ev.Links {
			l = append(l, e.String())
		}
		m.SetLinks(l)
		m.Emit(mode.Event{Kind: mode.EventState, State: mode.StateConnected, Text: "links changed"})
	case iax2.EventText:
		if ev.Text.Body != "" || ev.Text.Raw != "" {
			txt := ev.Text.Body
			if txt == "" {
				txt = ev.Text.Raw
			}
			m.Emit(mode.Event{Kind: mode.EventText, Text: txt})
		}
	}
}
