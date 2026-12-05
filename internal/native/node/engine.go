package node

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
	"github.com/w1jar/nodespot/internal/native/rf"
)

var sprintf = fmt.Sprintf

// Options configures an Engine.
type Options struct {
	// StateDir is a directory the node may write its own state to. The node
	// keeps nothing there now; at start it deletes the folder the level
	// review's call recordings used (cleanOldRecordings). "" does nothing.
	StateDir string
	// Radio is the radio. Required; a node with no radio passes a
	// radio.Fake and RadioAbsent.
	Radio       radio.Radio
	RadioAbsent bool
	// RadioConfig is what the radio was opened with, for SA818 programming.
	// It should be Station.Radio.Wiring() of the config the radio was
	// opened from.
	RadioConfig radio.Config
	// RadioInfo is what radio.Open reported: the interface in use and the
	// chip found. Zero means the legacy case: a SHARI USB, or none when
	// RadioAbsent.
	RadioInfo radio.Info
	// RadioChanged, when set, is called in its own goroutine after a saved
	// station changes the radio wiring. The radio is opened only once, so
	// the daemon restarts itself to reopen it.
	RadioChanged func()
	// Modem is the MMDVM modem the daemon runs for the mmdvm preset, and
	// ModemConfig the settings it was opened with. Nil for other presets.
	Modem       Modem
	ModemConfig MMDVMSettings
	// IsBMMaster tells whether a master address is a BrandMeister master of
	// the DMR host list (see mode.Env). Nil: unknown.
	IsBMMaster func(host string) bool
	// TGName names a BrandMeister or TGIF talkgroup from the downloaded
	// talkgroup lists (see mode.Env). Nil: no names.
	TGName func(network, tg string) string
	// BMAPI is the BrandMeister API client of the BrandMeister card (default:
	// the real API, with the User-Agent "nodespot/dev").
	BMAPI *bmapi.Client
	// RF is the modem's RF endpoint. The engine links the active mode to
	// it (when the mode carries AMBE frames) so RF calls reach the network
	// as they are. Nil: no RF path.
	RF RFLink
	// Callers names a DMR ID's callsign, and CallerID gives a callsign's
	// DMR ID, for calls passed between a DMR radio and a YSF or NXDN
	// reflector. Nil: unknown.
	Callers  Lookup
	CallerID func(call string) uint32
	// Reflectors finds a YSF, NXDN, P25 or M17 reflector by number or name (YSF numbers are
	// five digits) when it is not in the mode's own reflector list, for a
	// reflector dialed from a DMR radio. Nil: the mode's list only.
	Reflectors func(modeName, ref string) (mode.Target, bool)
	// ReflectorNames lists the downloaded host list's reflector names of a
	// mode (M17 designators, for a code dialed with letters). Nil: none.
	ReflectorNames func(modeName string) []string
	// AMBE is the software AMBE vocoder a DMR radio on the hat uses to reach
	// ASL, EchoLink, P25 and M17 (default: one at Station.Advanced.MD380).
	AMBE vocoder.AMBE
	// Program programs the SA818 (default radio.ProgramSA818).
	Program func(radio.Config, sa818.Settings) error
	// ConfigPath is the config file; "" keeps changes in memory only.
	ConfigPath string
	// TunePath is the file of remembered tunes (default: tune.json next to
	// ConfigPath; "" with no ConfigPath keeps them in memory only).
	TunePath string
	// Build builds a mode (default mode.Build).
	Build func(name string, env mode.Env, s mode.Settings) (mode.Mode, error)
	// Log is where the node logs (default: discard).
	Log *slog.Logger
	// Now is the clock (default time.Now).
	Now func() time.Time
	// BMKeepTick is how often the BrandMeister background fetch looks at
	// whether one is due (default 5 seconds).
	BMKeepTick time.Duration
	// StopTimeout bounds how long a mode switch waits for the old mode.
	StopTimeout time.Duration
}

// instance is one built mode.
type instance struct {
	name     string
	m        mode.Mode
	settings mode.Settings
	env      mode.Env
	running  bool // Start succeeded and Stop has not been called
	cancel   context.CancelFunc
	done     chan struct{} // closed when the event pump and background work end
}

// Engine is the node: the radio, the modes and the one active mode.
type Engine struct {
	o   Options
	log *slog.Logger

	opMu sync.Mutex // serializes selects, saves and reloads

	// hat is the MMDVM hat's PTT, COS and RF-call-passed-on state as last
	// published (see stepHat).
	hatMu sync.Mutex
	hat   struct{ ptt, cos, rx bool }

	mu           sync.Mutex
	cfg          *Config
	params       stepParams
	modes        map[string]*instance
	buildErr     map[string]string
	tunes        map[string]Tune // what each mode reconnects to (see Tune)
	autoStat     AutosetStatus   // the last receive auto-set outcome
	active       *instance
	rfNote       string                    // why RF calls are not passed to the active mode ("" when they are)
	rfKey        string                    // how the RF endpoint slots are linked now (see syncRF)
	bridged      atomic.Bool               // the active mode reaches a DMR radio through rf.Bridge, which owns its Recv
	bridgeRF     atomic.Pointer[rf.Bridge] // the running bridge, for live level changes
	air          *airView                  // when the network calls are on the air (air.go)
	airRF        bool                      // the RF endpoint reports its air
	airLinked    atomic.Bool               // airRF, and the active mode is linked to the endpoint
	running      atomic.Bool               // Run steps the audio (the sound-chip radio's PTT is live)
	hatOut       *hatOutTune               // the guided test of the outgoing level (hatouttune.go), nil with hatLvl
	hatLvl       *hatMeter                 // the hat radio level check (hatlevel.go), nil without a DMR, YSF or NXDN hat
	hatPlay      *hatSample                // the Play sample on the air (hatsample.go), nil when none
	hatClip      *hatSampleClip            // the last sample encoded
	hatSampleErr string                    // why the last sample did not play ("" when it did)
	dial         atomic.Pointer[dialSnap]  // the dial plan the RF path reads (see publishDial)
	// annHook, when set (tests), replaces the playing of a mode announcement.
	annHook     func(name string, r *radioReply)
	annTokens   func(tokens []string) // tests: sees the words of every announcement
	annSkipOnce sync.Once             // the "no way to speak on this hat" log line
	ambeMu      sync.Mutex
	ambeOwn     *vocoder.MD380 // the vocoder client the engine made (see ambeVocoder)
	since       time.Time
	info        radio.Info
	capture     atomic.Bool // the sound chip has a receive level control (see hasCaptureControl)
	sx          simplex
	started     time.Time

	bm    bmCache // the BrandMeister card's cache (bmcard.go)
	heard heardLog
	hub   hub
	wg    sync.WaitGroup
	ctx   context.Context
	stop  context.CancelFunc
}

// New returns an engine with cfg. Call Start to bring the modes up.
func New(cfg *Config, o Options) (*Engine, error) {
	if o.Radio == nil {
		return nil, errors.New("node: no radio")
	}
	if cfg == nil {
		cfg = &Config{Version: ConfigVersion}
	}
	if o.Build == nil {
		o.Build = mode.Build
	}
	if o.Program == nil {
		o.Program = radio.ProgramSA818
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.StopTimeout <= 0 {
		o.StopTimeout = 10 * time.Second
	}
	cfg = cfg.Clone()
	info := o.RadioInfo
	if info.Interface.Preset == "" {
		info.Present, info.SHARI = !o.RadioAbsent, !o.RadioAbsent
		info.Interface, _ = radio.Resolve(radio.PresetAuto, radio.Overrides{}, info.SHARI)
	} else {
		o.RadioAbsent = !info.Present
	}
	e := &Engine{
		info: info, o: o, log: o.Log, cfg: cfg, params: paramsFor(cfg, info.Interface.SA818),
		modes: map[string]*instance{}, buildErr: map[string]string{}, tunes: map[string]Tune{},
	}
	if p := o.tunePath(); p != "" {
		t, err := loadTunes(p)
		if err != nil {
			o.Log.Warn("remembered tunes ignored", "err", err)
		}
		e.tunes = t
	}
	e.sx.modeAGC, e.sx.radioAGC = audio.NewAGC(), audio.NewAGC()
	e.sx.rxAcc = audio.NewRxAccum()
	e.sx.rxPL, e.sx.rxDeemph, e.sx.txPre = audio.NewPLFilter(), audio.NewDeemphasisNode(), audio.NewPreemphasisNode()
	e.ctx, e.stop = context.WithCancel(context.Background())
	if t, ok := o.RF.(interface{ SetTalkHandler(func(mode.Event)) }); ok {
		// An RF call heard with no mode selected shows as "via RF" in Now
		// calling and Last heard, though nothing is passed on.
		t.SetTalkHandler(e.rfOnlyEvent)
	}
	e.initHatMeter()
	e.initAir()
	e.publishDial(cfg)
	if t, ok := o.RF.(interface {
		SetModeSwitch(func(network.CallHeader) bool)
	}); ok && e.dmrHat() {
		// A DMR radio switches modes by private call to a mode's code.
		t.SetModeSwitch(e.modeSwitchRequest)
	}
	return e, nil
}

func (e *Engine) now() time.Time { return e.o.Now() }

// Config returns a copy of the current config.
func (e *Engine) Config() *Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Clone()
}

// Start builds the configured modes, starts their background work and
// restores the active mode and target from the config. A mode that fails
// to come back is logged; the node runs idle.
func (e *Engine) Start(ctx context.Context) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	e.started = e.now()
	cfg := e.cfg
	e.mu.Unlock()
	if err := e.applyVolumes(cfg.Station.Radio); err != nil {
		e.logf(e.now(), "%v", err)
	}
	cleanOldRecordings(e.o.StateDir, e.log)
	e.migrate()
	e.startHatMeter()
	e.startAir()
	e.mu.Lock()
	cfg = e.cfg
	e.mu.Unlock()
	e.applyModes(cfg)
	if a := cfg.Station.Active; a != nil {
		if err := e.selectLocked(ctx, a.Mode, nil, false); err != nil {
			e.logf(e.now(), "restoring %s: %v", a.Mode, err)
			return err
		}
	}
	return nil
}

// Close stops every mode and unkeys the transmitter. It does not close
// the radio, which belongs to the caller.
func (e *Engine) Close() error {
	e.dropPTT()
	e.opMu.Lock()
	e.mu.Lock()
	all := make([]*instance, 0, len(e.modes))
	for _, in := range e.modes {
		all = append(all, in)
	}
	e.modes = map[string]*instance{}
	e.active = nil
	e.mu.Unlock()
	e.syncRF(nil)
	for _, in := range all {
		e.closeInstance(in)
	}
	e.closeAMBE()
	e.stop()
	// A DTMF command that was started before Close takes opMu itself and finds
	// no active mode, so it must not be waited for while opMu is held.
	e.opMu.Unlock()
	e.wg.Wait()
	e.dropPTT()
	return nil
}

// env is what the modes get from the station config.
func (e *Engine) env(c *Config) mode.Env {
	a := c.Station.Advanced
	md := a.MD380
	return mode.Env{
		Hat:          e.hatFor(c),
		IsBMMaster:   e.o.IsBMMaster,
		TGName:       e.o.TGName,
		Callsign:     c.Station.Callsign,
		DMRID:        c.Station.DMRID,
		NXDNID:       c.Station.NXDNID,
		Log:          e.log,
		Now:          e.o.Now,
		MD380:        md,
		MD380Timeout: time.Duration(a.MD380TimeoutMS) * time.Millisecond,
	}
}

func sameEnv(a, b mode.Env) bool {
	return a.Callsign == b.Callsign && a.DMRID == b.DMRID && a.NXDNID == b.NXDNID && a.MD380 == b.MD380 &&
		a.MD380Timeout == b.MD380Timeout && a.RFBothSlots == b.RFBothSlots && a.RFSlot == b.RFSlot && a.Hat == b.Hat
}

// applyModes makes the built modes match c: a mode whose settings or
// environment changed is rebuilt (and, if it was active, restarted on the
// same target); a mode no longer configured is closed. Called with opMu.
func (e *Engine) applyModes(c *Config) {
	e.mu.Lock()
	var stale []*instance
	restart := ""
	var restartTarget *mode.Target
	for name, in := range e.modes {
		s, ok := c.Modes[name]
		env := e.envFor(c, name)
		if ok && reflect.DeepEqual(norm(s), norm(in.settings)) && sameEnv(env, in.env) {
			continue
		}
		if !ok && reflect.DeepEqual(norm(in.settings), mode.Settings{}) && sameEnv(env, in.env) {
			continue // built on demand with no settings (the echo test)
		}
		if e.active == in {
			restart = name
			// An incoming link is the far node's call, not ours to redial.
			if t := in.m.Status().Target; t != nil && !t.Incoming {
				c := *t
				restartTarget = &c
			}
			e.active = nil
			e.resetRadioLocked()
		}
		delete(e.modes, name)
		stale = append(stale, in)
	}
	names := make([]string, 0, len(c.Modes))
	for n := range c.Modes {
		names = append(names, n)
	}
	sort.Strings(names)
	e.mu.Unlock()
	if len(stale) > 0 {
		e.syncRF(e.activeInstance())
	}

	for _, in := range stale {
		e.closeInstance(in)
		e.heard.end(in.name, e.now())
	}
	for _, n := range names {
		e.mu.Lock()
		_, have := e.modes[n]
		e.mu.Unlock()
		if !have {
			if _, err := e.build(n, c, e.envFor(c, n)); err != nil {
				e.logf(e.now(), "%s: %v", n, err)
			}
		}
	}
	if restart != "" {
		if err := e.selectLocked(e.ctx, restart, restartTarget, false); err != nil {
			e.logf(e.now(), "restarting %s: %v", restart, err)
		}
	}
}

func norm(s mode.Settings) mode.Settings {
	if _, ok := s.Values[dv.KeyBMAPIKey]; ok {
		// The BrandMeister card's API key does not touch the connection: a
		// change must not restart the mode.
		v := make(map[string]string, len(s.Values))
		for k, x := range s.Values {
			if k != dv.KeyBMAPIKey {
				v[k] = x
			}
		}
		s.Values = v
	}
	if len(s.Values) == 0 {
		s.Values = nil
	}
	if len(s.Favorites) == 0 {
		s.Favorites = nil
	}
	if len(s.Reflectors) == 0 {
		s.Reflectors = nil
	}
	return s
}

// build builds mode n from c and starts its event pump and background
// work. Called with opMu.
func (e *Engine) build(n string, c *Config, env mode.Env) (*instance, error) {
	s := c.Modes[n].Clone()
	m, err := e.o.Build(n, env, s)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		e.buildErr[n] = err.Error()
		return nil, err
	}
	delete(e.buildErr, n)
	ctx, cancel := context.WithCancel(e.ctx)
	in := &instance{name: n, m: m, settings: s, env: env, cancel: cancel, done: make(chan struct{})}
	e.modes[n] = in
	if r, ok := m.(mode.SlotRetuner); ok {
		r.OnSlotRetune(func(slot int, t *mode.Target) { go e.retunedSlot(in, slot, t) })
	} else if r, ok := m.(mode.Retuner); ok {
		r.OnRetune(func(t *mode.Target) { go e.retuned(in, t) })
	}
	var bg sync.WaitGroup
	if b, ok := m.(mode.Background); ok {
		bg.Add(1)
		go func() { defer bg.Done(); b.RunBackground(ctx) }()
	}
	if n == mode.BM {
		bg.Add(1)
		go func() { defer bg.Done(); e.bmKeepLoop(ctx, in) }()
	}
	bg.Add(1)
	go func() { defer bg.Done(); e.pump(ctx, in) }()
	e.wg.Add(1)
	go func() { defer e.wg.Done(); bg.Wait(); close(in.done) }()
	return in, nil
}

// closeInstance stops a mode that is no longer wanted and waits (bounded)
// for its goroutines.
func (e *Engine) closeInstance(in *instance) {
	if in.running {
		e.stopMode(in)
	}
	in.cancel()
	select {
	case <-in.done:
	case <-time.After(e.o.StopTimeout):
		e.log.Warn("mode did not stop in time", "mode", in.name)
	}
}

// stopMode stops in's mode, bounded by StopTimeout.
func (e *Engine) stopMode(in *instance) {
	in.running = false
	done := make(chan error, 1)
	go func() { done <- in.m.Stop() }()
	select {
	case err := <-done:
		if err != nil {
			e.log.Warn("stopping mode", "mode", in.name, "err", err)
		}
	case <-time.After(e.o.StopTimeout):
		e.log.Warn("mode did not stop in time", "mode", in.name)
	}
}

// pump forwards in's events to the last-heard list (when it is the active
// mode) and to subscribers.
func (e *Engine) pump(ctx context.Context, in *instance) {
	evs := in.m.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-evs:
			e.mu.Lock()
			active := e.active == in
			gov, keyed := e.airGovLocked(), e.sx.ptt
			e.mu.Unlock()
			if active {
				// A mode with a talkgroup per slot has a call per slot.
				slot := -1
				if _, per := perSlot(in); per && ev.Talker != nil && (ev.Talker.Slot == 1 || ev.Talker.Slot == 2) {
					slot = ev.Talker.Slot
				}
				if ev.Mode == "" {
					ev.Mode = in.name
				}
				if e.air.take(in.name, slot, ev, gov, keyed, e.now()) {
					continue // shown when it is on the air
				}
				switch ev.Kind {
				case mode.EventTalkStart:
					if ev.Talker != nil {
						e.heard.startSlot(in.name, slot, *ev.Talker)
					}
				case mode.EventTalkEnd:
					e.heard.endSlot(in.name, slot, ev.At)
				}
			}
			e.hub.publish(Event{Kind: EventMode, At: ev.At, Mode: &ev})
		}
	}
}

// instanceFor returns the built mode n, building it from the config (with
// empty settings when the config has none, which suits a mode such as the
// echo test). Called with opMu.
func (e *Engine) instanceFor(n string) (*instance, error) {
	e.mu.Lock()
	in := e.modes[n]
	c := e.cfg
	e.mu.Unlock()
	if in != nil {
		return in, nil
	}
	in, err := e.build(n, c, e.envFor(c, n))
	if err != nil {
		return nil, fmt.Errorf("%s is not set up: %w", n, err)
	}
	return in, nil
}

// Select makes mode n the active mode, connected to t when t is not nil.
// The old mode is dropped first: networks are never bridged. An empty n
// makes the node idle. The choice is saved so it comes back at boot. With
// no t, a mode that becomes active reconnects to the target it remembers
// (the last one connected), unless the operator disconnected it on
// purpose; an explicit t is remembered once the mode accepts it.
func (e *Engine) Select(ctx context.Context, n string, t *mode.Target) error {
	return e.selectWith(ctx, n, t, false)
}

// SelectAnnounced is Select for a switch the node announces by voice (a
// schedule's): when the mode changes, it says the new mode's name on the air
// (see announceSwitch). Select, which the web app and the API use, never does.
func (e *Engine) SelectAnnounced(ctx context.Context, n string, t *mode.Target) error {
	return e.selectWith(ctx, n, t, true)
}

func (e *Engine) selectWith(ctx context.Context, n string, t *mode.Target, announce bool) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	before := e.activeInstance()
	var was *mode.Target
	if before != nil {
		was = before.m.Status().Target
	}
	err := e.selectLocked(ctx, n, t, true)
	if after := e.activeInstance(); announce && after != nil {
		// Never blocks: the clip plays elsewhere.
		switch {
		case after != before:
			e.announceLinked(after, true, nil)
		case t != nil && err == nil && (was == nil || was.ID != t.ID):
			e.announceLinked(after, false, nil) // the same mode, tuned to another target
		}
	}
	return err
}

func (e *Engine) selectLocked(ctx context.Context, n string, t *mode.Target, persist bool) error {
	n = strings.ToLower(strings.TrimSpace(n))
	if n == "none" {
		n = ""
	}
	var in *instance
	if n != "" {
		var err error
		if in, err = e.instanceFor(n); err != nil {
			return err
		}
	}
	e.mu.Lock()
	old := e.active
	if old != in {
		e.active = nil
		e.resetRadioLocked()
	}
	e.mu.Unlock()
	if old != in {
		e.syncRF(nil)
	}

	if old != nil && old != in {
		e.stopMode(old)
		e.heard.end(old.name, e.now())
	}
	if in == nil {
		e.mu.Lock()
		e.since = e.now()
		e.mu.Unlock()
		e.hub.publish(Event{Kind: EventSelect, At: e.now()})
		if persist {
			return e.persistActive(nil)
		}
		return nil
	}
	if !in.running {
		if err := in.m.Start(ctx); err != nil {
			return fmt.Errorf("starting %s: %w", n, err)
		}
		in.running = true
	}
	e.mu.Lock()
	if e.active != in {
		e.active = in
		e.since = e.now()
	}
	e.mu.Unlock()
	e.syncRF(in)
	if old != in {
		e.hub.publish(Event{Kind: EventSelect, At: e.now(), Text: n})
	}
	explicit := t != nil
	if !explicit && old != in {
		t = e.lastTarget(n) // activated: pick up where it was
		e.connectOtherSlots(ctx, in)
	}
	t = e.withSlot(in, t)
	var connErr error
	if t != nil {
		if explicit && old == in {
			e.bmBeforeTune(ctx, in, t)
		}
		connErr = in.m.Connect(ctx, *t)
		var blocked *mode.SlotBlockedError
		if errors.As(connErr, &blocked) {
			connErr = blocked // the operator's message as it is
		} else if connErr != nil {
			connErr = fmt.Errorf("connecting %s: %w", n, connErr)
			if !explicit {
				// The remembered target no longer works: the mode is
				// active anyway, and the target stays remembered.
				e.logf(e.now(), "%v", connErr)
				connErr = nil
			}
		}
	}
	var saveErr error
	if persist {
		if explicit && connErr == nil {
			tu := Tune{Target: cloneTarget(t)}
			if _, ok := perSlot(in); ok {
				// The other slot's remembered target stays, and stays
				// unlinked if it was.
				prior, _ := e.tuneOf(n)
				was := map[int]bool{}
				for _, s := range prior.offSlots() {
					was[s] = true
				}
				tu = tuneWithSlots(prior, tunedSlots(in.m.Status()), t, func(s int) bool { return was[s] })
			}
			saveErr = e.setTune(n, tu)
		}
		saveErr = errors.Join(saveErr, e.persistActive(&Selection{Mode: n}))
	}
	return errors.Join(connErr, saveErr)
}

// connectOtherSlots connects, on activation, the remembered targets of the
// slots other than the one tuned last (a mode with a talkgroup per slot,
// on both slots of a duplex hat). A failure is logged: the mode is active
// anyway. Called with opMu.
func (e *Engine) connectOtherSlots(ctx context.Context, in *instance) {
	if _, ok := perSlot(in); !ok || !in.env.RFBothSlots || in.env.RFSlot != 0 {
		return
	}
	for _, st := range e.lastSlots(in.name) {
		t := e.withSlot(in, &st)
		if err := in.m.Connect(ctx, *t); err != nil {
			e.logf(e.now(), "connecting %s on TS%d: %v", in.name, t.Slot, err)
		}
	}
}

// retuned remembers a target change the mode made itself (an RF call to
// another talkgroup, or to the unlink talkgroup) like one made from the UI:
// the next activation, or a restart, comes back to it. The mode's own
// target is what counts, so a UI tune made in the meantime is not undone.
func (e *Engine) retuned(in *instance, t *mode.Target) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.retunedLocked(in, t)
}

// retunedLocked is retuned with opMu held.
func (e *Engine) retunedLocked(in *instance, t *mode.Target) {
	e.mu.Lock()
	cur := e.modes[in.name] == in
	e.mu.Unlock()
	if !cur {
		return
	}
	now := in.m.Status().Target
	switch {
	case t == nil && now == nil:
		// Like an explicit Disconnect: keep the target for "Last" and
		// Reconnect, but do not come back to it on activation.
		kept, _ := e.tuneOf(in.name)
		kept.Unlinked = true
		if err := e.setTune(in.name, kept); err != nil {
			e.logf(e.now(), "saving the tune of %s: %v", in.name, err)
		}
	case t != nil && now != nil && now.ID == t.ID:
		if err := e.setTune(in.name, Tune{Target: cloneTarget(now)}); err != nil {
			e.logf(e.now(), "saving the tune of %s: %v", in.name, err)
		}
	}
}

// resetRadioLocked forgets the link between the radio and the old mode.
// Called with mu when the active mode changes.
func (e *Engine) resetRadioLocked() {
	e.sx.rfSentTo = nil
	e.sx.netStart, e.sx.txLocked = time.Time{}, false
	e.sx.netPlaying, e.sx.prebufAt = false, time.Time{}
	e.sx.netDropped = 0
	e.sx.modeAGC.Reset()
}

// Connect connects the active mode to t.
func (e *Engine) Connect(ctx context.Context, t mode.Target) error {
	e.mu.Lock()
	in := e.active
	e.mu.Unlock()
	if in == nil {
		return errors.New("no mode is active: select one first")
	}
	return e.Select(ctx, in.name, &t)
}

// ErrNoDirectory is returned by SearchDirectory for a mode without a
// station directory.
var ErrNoDirectory = errors.New("the mode has no station directory")

// SearchDirectory searches the station directory of mode n (EchoLink). A
// mode that is not built or not running has nothing loaded: the result has
// Loaded false and no entries. It never starts a mode or a login.
func (e *Engine) SearchDirectory(ctx context.Context, n, q string, limit int) (mode.DirResult, error) {
	n = strings.ToLower(strings.TrimSpace(n))
	if _, ok := mode.Lookup(n); !ok {
		return mode.DirResult{}, fmt.Errorf("unknown mode %q", n)
	}
	e.mu.Lock()
	in := e.modes[n]
	running := in != nil && in.running
	e.mu.Unlock()
	empty := mode.DirResult{Results: []mode.DirEntry{}}
	if in == nil {
		return empty, nil
	}
	s, ok := in.m.(mode.Searcher)
	if !ok {
		return mode.DirResult{}, ErrNoDirectory
	}
	if !running {
		return empty, nil
	}
	r, err := s.SearchDirectory(ctx, q, limit)
	if r.Results == nil {
		r.Results = []mode.DirEntry{}
	}
	return r, err
}

// persistActive saves the active selection. Called with opMu.
func (e *Engine) persistActive(sel *Selection) error {
	e.mu.Lock()
	if reflect.DeepEqual(e.cfg.Station.Active, sel) {
		e.mu.Unlock()
		return nil
	}
	c := e.cfg.Clone()
	c.Station.Active = sel
	e.mu.Unlock()
	return e.commit(c, false)
}

// commit saves c and makes it current; with apply it also rebuilds the
// modes and station settings that changed. Called with opMu.
func (e *Engine) commit(c *Config, apply bool) error {
	if e.o.ConfigPath != "" {
		if err := SaveConfig(e.o.ConfigPath, c); err != nil {
			return err
		}
	}
	e.mu.Lock()
	e.cfg = c.Clone()
	e.params = paramsFor(c, e.info.Interface.SA818)
	e.mu.Unlock()
	e.publishDial(c)
	e.applyModemTimers(c)
	if apply {
		e.applyModes(c)
	}
	e.hub.publish(Event{Kind: EventConfig, At: e.now()})
	return nil
}

// Heard returns up to n calls, newest first.
func (e *Engine) Heard(n int) []mode.Heard { return e.heard.list(n) }

// NowCalling returns who is talking on the active mode, or nil.
func (e *Engine) NowCalling() *Calling {
	e.mu.Lock()
	in := e.active
	e.mu.Unlock()
	if in == nil {
		return nil
	}
	st := in.m.Status()
	e.mu.Lock()
	gov := e.airGovLocked()
	e.mu.Unlock()
	e.air.apply(in.name, gov, &st)
	if st.Talker == nil {
		return nil
	}
	c := &Calling{Mode: in.name, Talker: *st.Talker, Target: st.Target}
	if len(st.Talkers) > 1 {
		c.Talkers = st.Talkers
	}
	return c
}

// Calling is who is talking now. Talker is the call that started last;
// Talkers lists every call when a mode with a talkgroup per slot has one on
// each slot at once (ordered by slot), and is empty otherwise.
type Calling struct {
	Mode    string        `json:"mode"`
	Talker  mode.Talker   `json:"talker"`
	Talkers []mode.Talker `json:"talkers,omitempty"`
	Target  *mode.Target  `json:"target,omitempty"`
}

// Subscribe returns a channel of node events and a function to stop.
func (e *Engine) Subscribe() (<-chan Event, func()) {
	c := e.hub.subscribe()
	return c, func() { e.hub.unsubscribe(c) }
}

// RFLink is what the engine needs of the modem's RF endpoint: the slots it
// has and a way to link a mode to one (nil unlinks). The mode linked is the
// active mode itself, or rf.Reflector or rf.Bridge around it. *rf.Endpoint is one.
type RFLink interface {
	Slots() []int
	Link(slot int, m mode.FrameMode) error
}

func (e *Engine) activeInstance() *instance {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.active
}

// ModemTXTimeoutMargin keeps the MMDVM driver's own TX timeout a little
// behind the RF endpoint's, so the endpoint normally ends a long call first.
const ModemTXTimeoutMargin = 2 * time.Second

// applyModemTimers passes the hang time and TX timeout of the advanced
// settings to the modem's RF endpoint and driver, so a change takes effect
// without a restart. Radios without them ignore it.
func (e *Engine) applyModemTimers(c *Config) {
	adv := c.Station.Advanced
	if t, ok := e.o.RF.(interface {
		SetTimers(hang, txTimeout time.Duration)
	}); ok {
		t.SetTimers(adv.Hang(), adv.TxTimeout())
	}
	if t, ok := e.o.Modem.(interface{ SetTXTimeout(time.Duration) }); ok {
		t.SetTXTimeout(adv.TxTimeout() + ModemTXTimeoutMargin)
	}
	if t, ok := e.o.Modem.(interface{ SetVoiceLevelDb(int) }); ok {
		t.SetVoiceLevelDb(c.Station.Radio.MMDVM.Resolved().VoiceLevelDb)
	}
	if t, ok := e.o.Modem.(interface {
		SetAirTiming(callGap, radioDelay time.Duration)
	}); ok {
		mc := c.Station.Radio.MMDVM.Resolved()
		t.SetAirTiming(time.Duration(mc.CallGapMs)*time.Millisecond, time.Duration(mc.RadioDelayMs)*time.Millisecond)
	}
	if t, ok := e.o.RF.(interface{ SetOutLevel(float64) }); ok {
		t.SetOutLevel(c.Station.Radio.MMDVM.Resolved().OutLevelDb)
	}
	if e.hatLvl != nil {
		mc := c.Station.Radio.MMDVM.Resolved()
		e.hatLvl.setLeveler(mc.LevelerOn)
		e.hatLvl.reprobe() // the vocoder's address may have changed
		e.hatLvl.setMemory(mc.LevelerMemoryOn)
		e.hatLvl.setTarget(float64(mc.LevelerTargetDb))
		e.hatLvl.setOut(mc.OutLevelDb)
		base := 0.0
		if mc.HatMode == HatDMR {
			base = float64(mc.VoiceLevelDb)
		}
		e.hatLvl.setBase(base)
		e.hatLvl.setOwn(c.Station.Callsign, c.Station.NXDNID)
	}
	e.refreshBridgeLevels()
}

// rfOnlyEvent folds a talk event of an RF call into the last-heard list and
// the event stream, as a mode's own would be: one heard with no mode selected
// (mode.RFOnly), or one an rf.Bridge passes to its mode (named after the mode).
func (e *Engine) rfOnlyEvent(ev mode.Event) {
	switch ev.Kind {
	case mode.EventTalkStart:
		if ev.Talker != nil {
			e.heard.start(ev.Mode, *ev.Talker)
		}
	case mode.EventTalkEnd:
		e.heard.end(ev.Mode, ev.At)
	}
	e.hub.publish(Event{Kind: EventMode, At: ev.At, Mode: &ev})
}
