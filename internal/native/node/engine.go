package node

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ambecfg "github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
	"github.com/w1jar/nodespot/internal/native/rf"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

var sprintf = fmt.Sprintf

// Options configures an Engine.
type Options struct {
	// Version is nodespot's version, passed to the modes (Env.Version).
	Version string
	// StateDir is a directory the node may write its own state to. The node
	// keeps nothing there now; at start it deletes the folder the level
	// review's call recordings used (cleanOldRecordings). "" does nothing.
	StateDir string
	// Debug is set when the node runs with -debug: the frames given to the
	// listeners are also written to WAV files (listenwav.go).
	Debug bool
	// ListenCaptureDir is where they go; "": ListenCaptureDir.
	ListenCaptureDir string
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
	// RXTuner is the receive tuner when the daemon started in the tuning
	// mode (rxtune.go); Modem is nil then.
	RXTuner RXTuner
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
	// FavoriteName is the label the owner gave a mode's favorite target, for
	// the status display; "" when it is no favorite. Nil: no names.
	FavoriteName func(modeName, target string) string
	// IPSC3 finds the IPSC3 server at a master address from the downloaded
	// IPSC3 list (see mode.Env). Nil: only the built-in servers.
	IPSC3 func(host string) (mode.IPSC3Server, bool)
	// BMAPI is the BrandMeister API client of the BrandMeister card (default:
	// the real API, with the User-Agent "nodespot/dev").
	BMAPI *bmapi.Client
	// TGIFAPI is the TGIF Static Talkgroups API client (default: the real
	// API, with the User-Agent "nodespot/dev").
	TGIFAPI *tgifapi.Client
	// RF is the modem's RF endpoint. The engine links the active mode to
	// it (when the mode carries AMBE frames) so RF calls reach the network
	// as they are. Nil: no RF path.
	RF RFLink
	// Callers names a DMR ID's callsign, and CallerID gives a callsign's
	// DMR ID, for calls passed between the hat's radio and a mode with other
	// IDs. Nil: unknown.
	Callers  Lookup
	CallerID func(call string) uint32
	// CallerNames names a caller by callsign for the text a D-Star radio is
	// sent (dstartext.go), from memory. Nil: no text.
	CallerNames Lookup
	// NXDNCallers and NXDNCallerID are the same for NXDN IDs.
	NXDNCallers  Lookup
	NXDNCallerID func(call string) uint32
	// Reflectors finds a YSF, NXDN, P25 or M17 reflector by number or name (YSF numbers are
	// five digits) when it is not in the mode's own reflector list, for a
	// reflector dialed from the radio. Nil: the mode's list only.
	Reflectors func(modeName, ref string) (mode.Target, bool)
	// ReflectorNames lists the downloaded host list's reflector names of a
	// mode (M17 designators, for a code dialed with letters). Nil: none.
	ReflectorNames func(modeName string) []string
	// Rooms lists the targets of a mode from the downloaded lists (its
	// reflectors or talkgroups, in number order), and Favorites the web app's
	// favorites of it, for the room list of a YSF radio (wiresx.go). They are
	// called for each request of a radio. Nil: none.
	Rooms     func(modeName string) []DialRoom
	Favorites func(modeName string) []DialRoom
	// AMBE is the AMBE vocoder for everything, in tests (default: the
	// encoders of an AMBE server, see vocoder.go).
	AMBE vocoder.AMBE
	// AMBESettings is the settings file of this machine's AMBE server
	// (default config.DefaultPath of ambeserver).
	AMBESettings string
	// Program programs the SA818 (default radio.ProgramSA818).
	Program func(radio.Config, sa818.Settings) error
	// K4H818 runs one K4H818 session, programming the settings or, when
	// they are nil, only reading (default radio.RunK4H818).
	K4H818 func(radio.Config, *k4h818.Settings) (k4h818.Result, error)
	// ConfigPath is the config file; "" keeps changes in memory only.
	ConfigPath string
	// TunePath is the file of remembered tunes (default: tune.json next to
	// ConfigPath; "" with no ConfigPath keeps them in memory only).
	TunePath string
	// BMStaticsPath is the file of the remembered timeslots of the
	// BrandMeister statics (default: bmstatics.json next to ConfigPath; ""
	// with no ConfigPath keeps them in memory only).
	BMStaticsPath string
	// Build builds a mode (default mode.Build).
	Build func(name string, env mode.Env, s mode.Settings) (mode.Mode, error)
	// Log is where the node logs (default: discard).
	Log *slog.Logger
	// Now is the clock (default time.Now).
	Now func() time.Time
	// BMKeepTick is how often the BrandMeister background fetch looks at
	// whether one is due (default 5 seconds).
	BMKeepTick time.Duration
	// TGIFKeepTick is how often the TGIF login watch looks at the mode's
	// state (default 3 seconds). It asks TGIF only when a read is due.
	TGIFKeepTick time.Duration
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
	// slot is the radio slot the mode runs on in Split (1 or 2), 0 in
	// Duplex and while it is not selected. Read without locks.
	slot   atomic.Int32
	cancel context.CancelFunc
	done   chan struct{} // closed when the event pump and background work end
	// parrotRF is the Parrot's wrapper for a DMR radio (rf.Parrot), when the
	// mode is the Parrot on a hat: the browser's push-to-talk goes to it.
	parrotRF atomic.Pointer[rf.Parrot]
	// bg says the mode runs in the background: started and tuned, not
	// selected, its received audio dropped (background.go). Read without locks.
	bg atomic.Bool
}

// Engine is the node: the radio, the modes and the one active mode.
type Engine struct {
	o   Options
	log *slog.Logger
	// secrets are the saved secret values of the modes, scrubbed from every log line (logredact.go).
	secrets atomic.Pointer[[]string]

	opMu sync.Mutex // serializes selects, saves and reloads

	// The receive tuner's end (rxtune.go).
	rxTuneOnce  sync.Once
	rxTuneUntil time.Time // under mu
	rxTuneTimer *time.Timer
	// k4h818Mu serializes K4H818 sessions; radioSetup is true while one
	// runs, which holds PTT off (the module is in setup mode).
	k4h818Mu   sync.Mutex
	radioSetup atomic.Bool

	// hat is the MMDVM hat's PTT, COS and RF-call-passed-on state as last
	// published (see stepHat).
	hatMu sync.Mutex
	hat   struct {
		ptt, cos, rx, notLinked bool

		modem string
		over  hatOver // the radio's transmission (notlinked.go)
		// rfAt is when EventRFQuality was last published for a call in
		// progress; rfEnd the end of the last RF call handled.
		rfAt, rfEnd time.Time
	}

	mu           sync.Mutex
	cfg          *Config
	params       stepParams
	modes        map[string]*instance
	buildErr     map[string]string
	tunes        map[string]Tune            // what each mode reconnects to (see Tune)
	bgSaved      []string                   // the background modes saved in the tune file, sorted (background.go)
	bmm          bmMemState                 // the remembered timeslots of the BrandMeister statics (see bmstatics.go)
	autoStat     AutosetStatus              // the last receive auto-set outcome
	active       *instance                  // the selected mode; in Split the mode on TS2
	active1      *instance                  // in Split the mode on TS1, else nil
	ts1          atomic.Pointer[instance]   // active1, for what must not take mu (hostsChangedLocked)
	since1       time.Time                  // when active1 was selected
	rfNote       string                     // why RF calls are not passed to the active mode ("" when they are)
	rfKey        string                     // how the RF endpoint slots are linked now (see syncRF)
	bridged      atomic.Bool                // the active mode reaches a DMR radio through rf.Bridge, which owns its Recv
	bridgeRF     atomic.Pointer[rf.Bridge]  // the running bridge, for live level changes
	radioLast    atomic.Pointer[func() int] // a mode on one slot of a duplex hat: the slot the radio last used (rf.ShareAny)
	rfKey1       string                     // in Split, rfKey of TS1 (rfKey is TS2's)
	rfSplit      bool                       // the RF endpoint is linked for Split (opMu)
	bridgeRF1    atomic.Pointer[rf.Bridge]  // in Split, the bridge on TS1 (bridgeRF is TS2's)
	air          *airView                   // when the network calls are on the air (air.go)
	airRF        bool                       // the RF endpoint reports its air
	listenSlots  atomic.Bool                // the dashboard shows a tile per timeslot (Split, or a DMR network on both slots of a duplex hat): Listen frames carry their slot (listenTagOf)
	airLinked    atomic.Bool                // airRF, and the active mode is linked to the endpoint
	running      atomic.Bool                // Run steps the audio (the sound-chip radio's PTT is live)
	hatOut       *hatOutTune                // the Talk step of the hat guided test (hatouttune.go), nil with hatLvl
	hatLvl       *hatMeter                  // the hat radio level check (hatlevel.go), nil without a DMR, YSF, NXDN or P25 hat
	hatPlay      *hatSample                 // the Play sample on the air (hatsample.go), nil when none
	hatClip      *hatSampleClip             // the last sample encoded
	hatSampleErr string                     // why the last sample did not play ("" when it did)
	dial         atomic.Pointer[dialSnap]   // the dial plan the RF path reads (see publishDial)
	wx           wxEngine                   // Wires-X (wiresx.go)
	// annHook, when set (tests), replaces the playing of a mode announcement.
	annHook     func(name string, r *radioReply)
	annTokens   func(tokens []string) // tests: sees the words of every announcement
	annSkipOnce sync.Once             // the "no way to speak on this hat" log line
	ambeMu      sync.Mutex
	ambe1       *ambe3000.Client // the main encoder's client, and TS1's own if it has one (see encoders), under ambeMu
	ambe2       *ambe3000.Client
	ambeEnd     bool   // the clients are closed for good, under ambeMu
	pin         vocPin // the timeslot the encoder is pinned to, under ambeMu
	chipUse     chipUse
	localMu     sync.Mutex
	local       ambecfg.Settings // of this machine's AMBE server, as read at localAt, under localMu
	localAt     time.Time
	since       time.Time
	info        radio.Info
	capture     atomic.Bool // the sound chip has a receive level control (see hasCaptureControl)
	sx          simplex
	listen      ListenHub     // the tap of what the node hears (listen.go); its own lock, safe under mu
	tap         modeTap       // a mode's own decode for the listeners (listentap.go)
	dstarRec    *dstarRec     // the D-Star test recorder (dstarrec.go)
	hatID       hatCWID       // the hat's CW ID timer (hatcwid.go)
	web         webTx         // the browser's push-to-talk (webtx.go)
	webHat      atomic.Uint32 // the hat's slot calls for webtx, as stepHat last read them (webHatSnap)
	started     time.Time

	bm bmCache // the BrandMeister card's cache (bmcard.go)
	// bmStopDrops counts the API drops of a stopped BrandMeister mode still
	// running (bmDropOnStop); BrandMeister does not start again before they end.
	bmStopDrops sync.WaitGroup
	tgif        tgifCache // the TGIF statics card's cache (tgifcard.go)
	heard       heardLog
	hub         hub
	wg          sync.WaitGroup
	ctx         context.Context
	stop        context.CancelFunc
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
	if o.K4H818 == nil {
		o.K4H818 = radio.RunK4H818
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AMBESettings == "" {
		o.AMBESettings = ambecfg.DefaultPath
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.StopTimeout <= 0 {
		o.StopTimeout = 10 * time.Second
	}
	cfg = cfg.Clone()
	cfg.migrateConnections() // a config built in code, with DMR+ settings and no connection list
	cfg.syncConnectionCodes()
	info := o.RadioInfo
	if info.Interface.Preset == "" {
		info.Present, info.SHARI = !o.RadioAbsent, !o.RadioAbsent
		info.Interface, _ = radio.Resolve(radio.PresetAuto, radio.Overrides{}, info.SHARI)
	} else {
		o.RadioAbsent = !info.Present
	}
	e := &Engine{
		info: info, o: o, log: o.Log, cfg: cfg, params: paramsFor(cfg, info.Interface),
		modes: map[string]*instance{}, buildErr: map[string]string{}, tunes: map[string]Tune{},
		dstarRec: newDStarRec(o.StateDir, o.Log),
	}
	if p := o.tunePath(); p != "" {
		t, err := loadTunes(p)
		if err != nil {
			o.Log.Warn("remembered tunes ignored", "err", err)
		}
		e.tunes = t
		e.bgSaved = loadBackground(p)
	}
	if p := o.bmStaticsPath(); p != "" {
		m, err := loadBMMemory(p)
		if err != nil {
			o.Log.Warn("remembered BrandMeister static timeslots ignored", "err", err)
		}
		e.bmm.mem = m
	}
	e.sx.modeAGC, e.sx.radioAGC = audio.NewSoundAGC(), audio.NewSoundAGC()
	e.sx.rxAcc = audio.NewRxAccum()
	e.sx.rxPL, e.sx.rxDeemph, e.sx.txPre = audio.NewPLFilter(), audio.NewDeemphasisNode(), audio.NewPreemphasisNode()
	e.sx.txEss = audio.NewDeEsser()
	e.sx.airUp, e.sx.listenUp = audio.NewUp(), audio.NewUp()
	e.noteSecrets(cfg)
	e.log = slog.New(secretLog{next: o.Log.Handler(), secrets: &e.secrets})
	e.o.Log = e.log
	e.ctx, e.stop = context.WithCancel(context.Background())
	if t, ok := o.RF.(interface{ SetTalkHandler(func(mode.Event)) }); ok {
		// An RF call heard with no mode selected shows as "via RF" in Now
		// calling and Last heard, though nothing is passed on.
		t.SetTalkHandler(e.rfOnlyEvent)
	}
	e.syncListenEmph()
	e.tap.pace = newListenPacer(&e.listen, e.log)
	e.initHatMeter()
	e.initAir()
	e.publishDial(cfg)
	if t, ok := o.RF.(interface {
		SetModeSwitch(func(network.CallHeader) bool)
	}); ok && e.dmrHat() {
		// A DMR radio switches modes by private call to a mode's code.
		t.SetModeSwitch(e.modeSwitchRequest)
	}
	if t, ok := o.RF.(wiresXRF); ok && o.ModemConfig.HatMode == HatYSF {
		t.SetWiresX(e.wiresXRequest)
	}
	if t, ok := o.RF.(interface {
		SetDStarCommand(func(string, dstar.Command))
	}); ok && o.ModemConfig.HatMode == HatDStar {
		t.SetDStarCommand(e.dstarCommand)
	}
	if t, ok := o.RF.(interface {
		SetCallText(func(string, func(string) bool))
	}); ok && o.ModemConfig.HatMode == HatDStar {
		t.SetCallText(e.dstarCallText)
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
	e.startRXTuneLimit()
	e.migrate()
	e.startHatMeter()
	e.startTap()
	e.startListenCapture()
	e.startDStarRec()
	e.startAir()
	e.startHatCWID()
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
	if a := cfg.Station.ActiveTS1; a != nil && e.splitFor(cfg) {
		if err := e.selectOnLocked(ctx, 1, a.Mode, nil, false); err != nil {
			e.logf(e.now(), "restoring %s on TS1: %v", a.Mode, err)
			if errors.Is(err, ErrSameNetwork) {
				return nil // the node runs with TS2 only; the operator picks again
			}
			return err
		}
	}
	e.restoreBackground(ctx)
	return nil
}

// Close stops every mode and unkeys the transmitter. It does not close
// the radio, which belongs to the caller.
func (e *Engine) Close() error {
	e.dropPTT()
	if e.rxTuneTimer != nil {
		e.rxTuneTimer.Stop()
	}
	e.opMu.Lock()
	e.bmDropHostsOnStop()
	e.mu.Lock()
	all := make([]*instance, 0, len(e.modes))
	for _, in := range e.modes {
		all = append(all, in)
	}
	e.webEndLocked(e.now(), WebEnded, WebWhyMode)
	e.modes = map[string]*instance{}
	e.active, e.active1 = nil, nil
	e.hostsChangedLocked()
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
	return mode.Env{
		RFSplit:        e.splitFor(c),
		ESSID:          e.essidFor(c),
		Hat:            e.hatFor(c),
		HatPackage:     e.hatPackageFor(c),
		IsBMMaster:     e.o.IsBMMaster,
		BMDropDynamics: e.bmDropNetSlot,
		TGName:         e.o.TGName,
		IPSC3:          e.o.IPSC3,
		Callsign:       c.Station.Callsign,
		Version:        e.o.Version,
		DMRID:          c.Station.DMRID,
		NXDNID:         c.Station.NXDNID,
		Log:            e.log,
		Now:            e.o.Now,
		AMBE:           e.o.AMBE, // or envFor's
	}
}

func sameEnv(a, b mode.Env) bool {
	return a.Callsign == b.Callsign && a.DMRID == b.DMRID && a.NXDNID == b.NXDNID && a.AMBE == b.AMBE &&
		a.RFBothSlots == b.RFBothSlots && a.RFSlot == b.RFSlot && a.RFSplit == b.RFSplit && a.ESSID == b.ESSID && a.Hat == b.Hat
}

// applyModes makes the built modes match c: a mode whose settings or
// environment changed is rebuilt (and, if it was active, restarted on the
// same target), unless it takes the change while it runs (mode.LiveSetter); a
// mode no longer configured is closed. Called with opMu.
func (e *Engine) applyModes(c *Config) {
	e.mu.Lock()
	var stale []*instance
	type restartOn struct {
		slot   int
		name   string
		target *mode.Target
	}
	var restart []restartOn
	var restartBG []string
	type setLive struct {
		name string
		m    mode.LiveSetter
		s    mode.Settings
	}
	var live []setLive
	for name, in := range e.modes {
		s, ok := c.Modes[name]
		env := e.envFor(c, name)
		lm, isLive := in.m.(mode.LiveSetter)
		var liveKeys []string
		if isLive {
			liveKeys = lm.LiveKeys() // in.settings keeps the values the mode was built with
		}
		if ok && reflect.DeepEqual(norm(s.Without(liveKeys...)), norm(in.settings.Without(liveKeys...))) && sameEnv(env, in.env) {
			if isLive {
				live = append(live, setLive{name, lm, s})
			}
			if r, can := in.m.(mode.Retitler); can && env.Title != "" {
				r.SetTitle(env.Title) // a renamed connection keeps running
			}
			continue
		}
		if !ok && reflect.DeepEqual(norm(in.settings), mode.Settings{}) && sameEnv(env, in.env) {
			continue // built on demand with no settings (the echo test)
		}
		if e.isHostLocked(in) {
			r := restartOn{slot: int(in.slot.Load()), name: name}
			// An incoming link is the far node's call, not ours to redial.
			if t := in.m.Status().Target; t != nil && !t.Incoming {
				c := *t
				r.target = &c
			}
			restart = append(restart, r)
			*e.hostRef(r.slot) = nil
			in.slot.Store(0)
			e.resetRadioLocked()
		}
		if in.bg.Load() && ok {
			restartBG = append(restartBG, name) // rebuilt, it goes back to the background
		}
		e.webEndForLocked(in)
		delete(e.modes, name)
		stale = append(stale, in)
	}
	names := make([]string, 0, len(c.Modes))
	for n := range c.Modes {
		names = append(names, n)
	}
	sort.Strings(names)
	e.mu.Unlock()
	for _, l := range live {
		if err := l.m.SetLive(l.s); err != nil { // it may call a link again: not with mu
			e.logf(e.now(), "%s: %v", l.name, err)
		}
	}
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
	for _, r := range restart {
		if err := e.selectOnLocked(e.ctx, r.slot, r.name, r.target, false); err != nil {
			e.logf(e.now(), "restarting %s: %v", r.name, err)
		}
	}
	sort.Strings(restartBG)
	for _, n := range restartBG {
		if err := e.startBackground(e.ctx, n); err != nil {
			e.logf(e.now(), "restarting %s in the background: %v", n, err)
		}
	}
	if len(stale) > 0 {
		e.saveBackground() // a mode no longer configured is no longer in the background
	}
}

func norm(s mode.Settings) mode.Settings {
	_, hasBM := s.Values[dv.KeyBMAPIKey]
	_, hasTGIF := s.Values[dv.KeyTGIFToken]
	if hasBM || hasTGIF {
		// The BrandMeister card's API key and the TGIF API token do not touch
		// the connection: a change must not restart the mode.
		v := make(map[string]string, len(s.Values))
		for k, x := range s.Values {
			if k != dv.KeyBMAPIKey && k != dv.KeyTGIFToken {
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
	e.setListenTap(in)
	e.setDStarRec(in)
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
	if n == mode.TGIF {
		bg.Add(1)
		go func() { defer bg.Done(); e.tgifKeepLoop(ctx, in) }()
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
// startMode starts in. The BrandMeister mode first waits for the API drops of
// its last stop (bmDropOnStop, at most bmStopDropTimeout), so a late drop
// cannot clear the talkgroup it links to now. Called with opMu.
func (e *Engine) startMode(ctx context.Context, in *instance) error {
	if in.name == mode.BM {
		e.bmStopDrops.Wait()
	}
	return in.m.Start(ctx)
}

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
	e.air.stopped(in.name, e.now())
}

// pump forwards in's events to the last-heard list (when it is the active
// mode or runs in the background) and to subscribers.
func (e *Engine) pump(ctx context.Context, in *instance) {
	evs := in.m.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-evs:
			e.mu.Lock()
			active := e.isHostLocked(in)
			gov, keyed := e.airGovOfLocked(in), e.sx.ptt
			e.mu.Unlock()
			if s := in.slot.Load(); active && s != 0 && ev.Talker != nil {
				// Split: the call is on the mode's radio slot, whatever
				// slot the network carries it on.
				t := *ev.Talker
				t.Slot = int(s)
				ev.Talker = &t
			}
			if !active && in.bg.Load() {
				// In the background: the call shows (the mode's chip, Last
				// heard) but never goes on the air.
				if ev.Mode == "" {
					ev.Mode = in.name
				}
				slot := -1
				if _, per := perSlot(in); per && ev.Talker != nil && (ev.Talker.Slot == 1 || ev.Talker.Slot == 2) {
					slot = ev.Talker.Slot
				}
				switch ev.Kind {
				case mode.EventTalkStart:
					if ev.Talker != nil {
						e.heard.startSlot(in.name, slot, *ev.Talker)
					}
				case mode.EventTalkEnd:
					// A call that went on the air before the switch ends there.
					if !e.air.take(in.name, slot, ev, gov, keyed, e.now()) {
						e.heard.endSlot(in.name, slot, ev.At)
					}
				}
				e.hub.publish(Event{Kind: EventMode, At: ev.At, Mode: &ev, Background: true})
				continue
			}
			if active {
				// A mode with a talkgroup per slot has a call per slot.
				slot := -1
				if _, per := perSlot(in); per && ev.Talker != nil && (ev.Talker.Slot == 1 || ev.Talker.Slot == 2) {
					slot = ev.Talker.Slot
				}
				if ev.Mode == "" {
					ev.Mode = in.name
				}
				if ev.Kind == mode.EventState && ev.Target != nil {
					e.air.retarget(in.name, ev.Target.ID, e.now())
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
	return e.selectWith(ctx, 0, n, t, false)
}

// SelectAnnounced is Select for a switch the node announces by voice (a
// schedule's): when the mode changes, it says the new mode's name on the air
// (see announceSwitch). Select, which the web app and the API use, never does.
func (e *Engine) SelectAnnounced(ctx context.Context, n string, t *mode.Target) error {
	return e.selectWith(ctx, 0, n, t, true)
}

// SelectSlotAnnounced is SelectAnnounced on one timeslot in Split (see
// SelectSlot); in Duplex the slot is ignored.
func (e *Engine) SelectSlotAnnounced(ctx context.Context, slot int, n string, t *mode.Target) error {
	return e.selectWith(ctx, slot, n, t, true)
}

func (e *Engine) selectWith(ctx context.Context, want int, n string, t *mode.Target, announce bool) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	slot := 0
	if e.splitOn() && (want == 1 || want == 2) {
		slot = want // Split: announce on the slot asked for
	}
	if in := e.modeNamed(n); in != nil {
		e.mu.Lock()
		if hs := e.hostSlotLocked(in.name); hs != 0 {
			slot = hs // Split: announce on the mode's own slot
		}
		e.mu.Unlock()
	}
	before := e.hostFor(slot)
	var was *mode.Target
	if before != nil {
		was = before.m.Status().Target
	}
	err := e.selectOnLocked(ctx, want, n, t, true)
	if after := e.hostFor(slot); announce && after != nil {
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
	return e.selectOnLocked(ctx, 0, n, t, persist)
}

// modeNamed is the built mode n, or nil.
func (e *Engine) modeNamed(n string) *instance {
	n = strings.ToLower(strings.TrimSpace(n))
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modes[n]
}

// selectOnLocked is selectLocked on a timeslot in Split (see SelectSlot). In
// Duplex slot is ignored. In Split an empty n on slot 0 idles both slots.
func (e *Engine) selectOnLocked(ctx context.Context, slot int, n string, t *mode.Target, persist bool) error {
	flushed := false
	defer func() {
		if !flushed {
			e.flushListen() // what is still queued for the listeners belongs to the call before the switch
		}
	}()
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
	split := e.splitFor(e.cfg)
	if split && in == nil && slot != 1 && slot != 2 {
		e.mu.Unlock()
		return errors.Join(e.selectOnLocked(ctx, 1, "", nil, persist), e.selectOnLocked(ctx, 2, "", nil, persist))
	}
	slot, err := e.pickSlotLocked(slot, in)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	if split && in != nil {
		if err := e.sameNetworkLocked(slot, in); err != nil {
			e.mu.Unlock()
			return err
		}
	}
	ref := e.hostRef(slot)
	old := *ref
	if old != in {
		e.webEndForLocked(old)
		*ref = nil
		e.hostsChangedLocked()
		e.resetRadioLocked()
	}
	e.mu.Unlock()
	if old != in {
		if old != nil {
			old.slot.Store(0)
		}
		e.syncRF(nil)
	}

	bgChanged := false
	if old != nil && old != in {
		if e.keepsBackground(old, in, split) {
			e.toBackground(old) // still connected and tuned: its calls show, its audio is dropped
		} else {
			e.bmDropOnStop(ctx, old)
			e.stopMode(old)
			e.heard.end(old.name, e.now())
		}
		bgChanged = true
	}
	if old != in {
		// Now that the old mode is off the radio and quiet, and not after
		// the new one has connected: that can take seconds, with the old
		// call still playing to the listeners.
		e.flushListen()
		flushed = true
	}
	wasBG := in != nil && in.bg.Load()
	if wasBG {
		bgChanged = true
	}
	if bgChanged {
		defer e.saveBackground()
	}
	if in == nil {
		e.mu.Lock()
		e.setSinceLocked(slot)
		e.mu.Unlock()
		e.hub.publish(Event{Kind: EventSelect, At: e.now()})
		if persist {
			return e.persistOn(slot, nil)
		}
		return nil
	}
	if !in.running {
		if err := e.startMode(ctx, in); err != nil {
			return fmt.Errorf("starting %s: %w", n, err)
		}
		in.running = true
	}
	if wasBG && split {
		// Split keeps no background modes (none should be running): a
		// mode selected out of the background restarts as if it was off.
		e.stopBackground(in)
		wasBG = false
		if err := e.startMode(ctx, in); err != nil {
			return fmt.Errorf("starting %s: %w", n, err)
		}
		in.running = true
	}
	e.mu.Lock()
	if *ref != in {
		*ref = in
		e.hostsChangedLocked()
		e.setSinceLocked(slot)
	}
	e.mu.Unlock()
	in.slot.Store(int32(slot)) // before syncRF: it links the mode to its slot
	e.syncRF(in)
	if wasBG {
		e.fromBackground(in) // after syncRF: a call in progress goes to the radio whole
	}
	if old != in {
		e.hub.publish(Event{Kind: EventSelect, At: e.now(), Text: n})
	}
	explicit := t != nil
	if !explicit && old != in && !wasBG && !startsOpen(in) { // a background mode is tuned already
		t = e.lastTarget(n) // activated: pick up where it was
		e.connectOtherSlots(ctx, in)
	}
	t = e.withSlot(in, t)
	var connErr error
	// A mode already linked to t (the active one, or one in the background:
	// its chip, a pin or favorite of the same target) is left as it is or
	// only becomes active: dialing again would drop the link. A link that
	// dropped or failed is dialed again.
	if t != nil && !((wasBG || old == in) && linkedTo(in.m.Status(), t) && !linkDown(in.m, t)) {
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
		saveErr = errors.Join(saveErr, e.persistOn(slot, &Selection{Mode: n}))
	}
	return errors.Join(connErr, saveErr)
}

// setSinceLocked marks now as when the selection of slot changed.
// Called with mu.
func (e *Engine) setSinceLocked(slot int) {
	if slot == 1 {
		e.since1 = e.now()
	} else {
		e.since = e.now()
	}
}

// startsOpen reports whether in starts with nothing tuned
// (mode.OpenStarter): activating it reconnects no remembered target.
func startsOpen(in *instance) bool {
	o, ok := in.m.(mode.OpenStarter)
	return ok && o.StartsOpen()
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
	e.sx.txEss.Reset()
	e.sx.fm.reset()
}

// Connect connects the active mode to t (in Split the mode on TS2).
func (e *Engine) Connect(ctx context.Context, t mode.Target) error {
	return e.ConnectSlot(ctx, 0, t)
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
	e.noteSecrets(c)
	e.params = paramsFor(c, e.info.Interface)
	e.mu.Unlock()
	e.syncListenEmph()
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
	in, in1, split := e.active, e.active1, e.splitFor(e.cfg)
	e.mu.Unlock()
	if !split {
		return e.callingOn(in)
	}
	// Split: the call on TS2, else the one on TS1; Calls has both.
	var calls []Calling
	for _, h := range []*instance{in, in1} {
		if c := e.callingOn(h); c != nil {
			calls = append(calls, *c)
		}
	}
	if len(calls) == 0 {
		return nil
	}
	c := calls[0]
	c.Calls = calls
	return &c
}

// callingOn is NowCalling of mode in alone.
func (e *Engine) callingOn(in *instance) *Calling {
	if in == nil {
		return nil
	}
	st := in.m.Status()
	e.mu.Lock()
	gov := e.airGovOfLocked(in)
	e.mu.Unlock()
	e.air.apply(in.name, gov, &st)
	if st.Talker == nil {
		return nil
	}
	c := &Calling{Mode: in.name, Talker: *st.Talker, Target: st.Target}
	if s := in.slot.Load(); s != 0 {
		c.Talker.Slot = int(s) // Split: the radio slot, not the network's
	}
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
	// Calls is every call in progress in Split, one per timeslot.
	Calls []Calling `json:"calls,omitempty"`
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
	if t, ok := e.o.RF.(interface{ SetBeaconAir(rf.BeaconAir) }); ok {
		t.SetBeaconAir(beaconAir(c))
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
		if mc.HatMode == HatDMR || mc.HatMode == HatP25 {
			base = float64(mc.VoiceLevelDb)
		}
		e.hatLvl.setBase(base)
		e.hatLvl.setOwn(c.Station.Callsign, c.Station.NXDNID)
		e.hatLvl.setEchoRooms(c.Modes[mode.Beacon])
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

// beaconAir is how Beacon's calls are shown to the radio under c: the Beacon
// settings "ID for app callers" and "Show calls on", and the DMR ID the mode
// logs in with (its own setting, else the station's), which QSO One puts on
// its app users' calls.
func beaconAir(c *Config) rf.BeaconAir {
	s := c.Modes[mode.Beacon]
	a := rf.BeaconAir{OwnID: c.Station.DMRID, ZeroAppID: dv.AppCallerZero(s), ShowRoom: dv.ShowOnRoomNumber(s)}
	if n, err := strconv.ParseUint(strings.TrimSpace(s.Get(dv.KeyDMRID, "")), 10, 32); err == nil && n != 0 {
		a.OwnID = uint32(n)
	}
	return a
}
