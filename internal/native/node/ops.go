package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Status is a snapshot of the node for the UI. It never carries a password.
type Status struct {
	Callsign string      `json:"callsign,omitempty"`
	Started  time.Time   `json:"started"`
	Radio    RadioStatus `json:"radio"`
	// Active is the active mode ("" when idle) and Mode its status.
	Active string       `json:"active,omitempty"`
	Since  time.Time    `json:"since,omitempty"`
	Mode   *mode.Status `json:"mode,omitempty"`
	// Registration is the AllStar registration, kept up while AllStar
	// runs, active or in the background.
	Registration *mode.Registration `json:"registration,omitempty"`
	// RefusedOut is the last AllStar link refused while the registration
	// was new (mode.Status.RefusedOut).
	RefusedOut *mode.RefusedOut `json:"refusedOut,omitempty"`
	// EchoTest is the level report of the echo test's last recording, kept
	// whether or not the echo test is the active mode.
	EchoTest *audio.Report `json:"echoTest,omitempty"`
	ID       IDStatus      `json:"id"`
	// Configured is false until the station has a callsign.
	Configured bool `json:"configured"`
	// RestartRequired: the saved radio wiring (preset, pins, polarity,
	// SA818 port) differs from what the radio was opened with.
	// The node opens the radio once, so it restarts itself to apply it
	// (Options.RadioChanged); until then the old wiring is in use.
	RestartRequired bool `json:"restartRequired,omitempty"`
	// Notice is a one-time remark on the answer of a disconnect (for example
	// that BrandMeister would not remove a static talkgroup). Status() never
	// sets it; it is not part of the node's state.
	Notice string `json:"notice,omitempty"`
	// Split is true when each timeslot runs its own mode. Slots then holds
	// both slots, TS1 first; Active, Since and Mode mirror TS2.
	Split bool         `json:"split,omitempty"`
	Slots []SlotStatus `json:"slots,omitempty"`
	// Background lists the modes running in the background (connected and
	// tuned, not the active mode), by name, each with its talker while a
	// call is on it: the mode chips light up. Empty in Split.
	Background []BackgroundStatus `json:"background,omitempty"`
	// Vocoder is the AMBE vocoder: which one, and the chip's state.
	Vocoder VocoderStatus `json:"vocoder,omitzero"`
}

// RadioStatus is the radio side.
type RadioStatus struct {
	Present bool `json:"present"`
	// Preset is the interface preset in use ("shari", "uri" or "none"),
	// Chip and USBID the detected sound chip ("CM108B", "0d8c:0012"), Product
	// its USB product string. Detected is true when a supported chip is
	// plugged in, whether or not the preset uses it. SA818 is true when the
	// interface has an SA818 module the node programs; otherwise the
	// frequency and tone are set on the radio.
	Preset   string `json:"preset"`
	Chip     string `json:"chip,omitempty"`
	USBID    string `json:"usbId,omitempty"`
	Product  string `json:"product,omitempty"`
	Detected bool   `json:"detected,omitempty"`
	SA818    bool   `json:"sa818"`
	// HatMode is the mode the MMDVM modem runs ("dmr", "ysf", "nxdn" or
	// "p25"); empty with any other preset.
	HatMode string `json:"hatMode,omitempty"`
	// Duplex is true on a DMR hat with two timeslots. The server then runs the
	// second software vocoder copy all the time (TS1 decodes on it).
	Duplex bool `json:"duplex,omitempty"`
	// VocoderMissing is set on a DMR, YSF or NXDN hat while the software
	// vocoder is missing or not answering: digital voice cannot be decoded,
	// so the browser cannot play it (Listen).
	VocoderMissing bool `json:"vocoderMissing,omitempty"`
	// Kind is "mmdvm" when the node runs an MMDVM hat (the sound-chip radio
	// is not used; Present is false), empty otherwise. Modem is then the
	// hat's state: "ready", "starting" (no open has finished or failed yet),
	// "not responding" (the device exists but did not answer, or stopped
	// answering) or "not found" (the serial device does not exist).
	Kind  string `json:"kind,omitempty"`
	Modem string `json:"modem,omitempty"`
	// PTT and COS: with a sound-chip radio, the transmitter key and the
	// carrier input. With a hat, PTT is on while a network call goes out
	// over the hat and COS while the hat receives an RF call (the RF
	// endpoint ends both with its hang and TX timeouts).
	PTT bool `json:"ptt"`
	COS bool `json:"cos"`
	// NeedsTuning is true when a radio is present, its sound chip has a
	// receive level control and the audio has not been tuned (or the reminder
	// dismissed) for this hardware: the page shows "tune your audio".
	NeedsTuning bool `json:"needsTuning"`
	// TuneRunning: a guided audio test is open (until it is applied,
	// cancelled or ended). The Dashboard shows a notice with Cancel.
	TuneRunning bool `json:"tuneRunning,omitempty"`
	// Level is the receive level over the last 100 ms (see InputLevel).
	Level InputLevel `json:"level"`
	// LastRx summarizes the last local transmission long enough to judge
	// (at least half a second of speech); it stays until the next one.
	LastRx *audio.RxSummary `json:"lastRx,omitempty"`
	// HatTrend is HatHot or HatQuiet when a DMR radio on the hat was that
	// way for its last three transmissions (see HatLevel.Trend), else empty.
	HatTrend string `json:"hatTrend,omitempty"`
	// RFQuality is the received quality of the RF call on the MMDVM hat
	// now (DMR only): BER and lost voice bursts so far.
	RFQuality *radio.RFQuality `json:"rfQuality,omitempty"`
	// RxActive: a local station is transmitting into the receiver and its
	// audio is being sent to the active mode.
	RxActive bool `json:"rxActive,omitempty"`
	// RxNotLinked: the local transmission in progress goes nowhere, as
	// nothing is linked. Analog (sound-chip) radios and YSF hats only: the
	// other hats' radios choose where a call goes.
	RxNotLinked bool `json:"rxNotLinked,omitempty"`
	// NetDropped counts frames of the active mode's audio the node threw
	// away instead of playing them: a local station was transmitting into
	// the receiver (it has priority) or the transmit timeout had locked
	// the network out. It restarts when the active mode changes.
	NetDropped uint64 `json:"netDropped,omitempty"`
	RxLocked   bool   `json:"rxLocked,omitempty"` // a local transmission timed out
	TxLocked   bool   `json:"txLocked,omitempty"` // the network timed out the transmitter
	// PTTStuck: unkeying the transmitter failed and is being retried, so
	// it may still be on the air.
	PTTStuck bool `json:"pttStuck,omitempty"`
	// TestTone: the transmit test tone is playing or waiting to key up.
	TestTone bool `json:"testTone,omitempty"`
}

// InputLevel is the radio's receive level as the node hears it from the sound
// chip, before any AGC: the peak and RMS over the last 100 ms in dBFS (-90
// for silence, also when the radio has stopped delivering audio) and
// whether the carrier is on.
type InputLevel struct {
	PeakDb float64 `json:"peakDb"`
	RMSDb  float64 `json:"rmsDb"`
	COS    bool    `json:"cos"`
	// LastRx is the summary of the last local transmission, as in the
	// status's radio.lastRx; only the live level endpoint carries it here,
	// so the tuning page needs one poll.
	LastRx *audio.RxSummary `json:"lastRx,omitempty"`
	// Hat is the DMR radio level check of a node with a DMR hat (nil
	// without); only the live level endpoint carries it, as with LastRx.
	Hat *HatLevel `json:"hat,omitempty"`
	// Levels are the AGC targets in effect for the active mode's path (see
	// Levels); only the live level endpoint carries them, as with LastRx.
	Levels *Levels `json:"levels,omitempty"`
}

// IDStatus is the station ID.
type IDStatus struct {
	Enabled bool      `json:"enabled"`
	Owed    bool      `json:"owed"`
	Due     time.Time `json:"due,omitempty"`
	Last    time.Time `json:"last,omitempty"`
	Why     string    `json:"why,omitempty"`
	// Kind is "cw-hat" when the status is the hat's CW ID (an MMDVM hat; the
	// analog ID never runs for it), absent for the analog station ID.
	Kind string `json:"kind,omitempty"`
}

// rfStatuser is the RF endpoint's slot snapshot (*rf.Endpoint).
type rfStatuser interface{ Status() []rf.SlotStatus }

// hatState is the MMDVM hat's part of Status: kind "mmdvm" (empty without a
// hat), the modem's state, whether a network call is on the air (PTT) and
// whether an RF call is being received (COS), and whether an RF call is being
// passed on to the active mode (rx, the Dashboard's own-transmission tile). The
// sound-chip PTT and COS are not used with the hat. stepHat publishes the
// same values as events when they change. Called without mu.
//
// over is the radio's transmission in progress or its last one, on a YSF hat
// only (see notlinked.go).
func (e *Engine) hatState() (kind, state string, ptt, cos, rx bool, over rf.Over, ms radio.ModemStatus) {
	if e.o.Modem == nil {
		return
	}
	ms = e.o.Modem.Status()
	switch {
	case ms.Open:
		state = "ready"
	case ms.NotFound:
		state = "not found"
	case ms.Reopens > 0 || ms.Error != "":
		state = "not responding"
	default:
		state = "starting"
	}
	ptt = ms.Open && ms.TX
	cos = ms.Open && ms.RXCall != nil
	if rs, ok := e.o.RF.(rfStatuser); ok {
		for _, sl := range rs.Status() {
			ptt = ptt || sl.State == rf.StateNet
			cos = cos || sl.State == rf.StateRF
			rx = rx || sl.State == rf.StateRF && sl.Mode != ""
			if e.ysfHat() {
				over = sl.Over // its one slot's
			}
		}
	}
	return "mmdvm", state, ptt, cos, rx, over, ms
}

// stepHat publishes EventModem when the hat's modem state changes (it opens
// asynchronously, so a status read at startup may say "starting"), and
// EventPTT, EventCOS and EventRx for the MMDVM hat when its
// combined PTT, COS or "RF call passed on" changes (any slot's RF or network
// call starting, ending or hanging, or the modem's TX and RX flags), so the
// station card follows the hat live. It is what hatState reports in Status,
// checked after every step: the RF endpoint holds its lock while it changes
// state, so nothing is called back from there. The sound chip's own events
// are unchanged. Called without mu.
func (e *Engine) stepHat(now time.Time) {
	e.webHatSnap() // for the browser's push-to-talk, which the step checks under mu
	e.hatMu.Lock()
	defer e.hatMu.Unlock()
	kind, state, ptt, cos, rx, over, ms := e.hatState()
	if kind == "" {
		return
	}
	// The live BER of an RF call: re-read the status once a second while
	// it runs. A call that ended goes to Last heard and the log.
	if c := ms.RXCall; ms.Open && c != nil && c.Quality != nil && now.Sub(e.hat.rfAt) >= time.Second {
		e.hat.rfAt = now
		e.hub.publish(Event{Kind: EventRFQuality, At: now})
	}
	if l := ms.LastRXCall; l != nil && !l.End.Equal(e.hat.rfEnd) {
		e.hat.rfEnd = l.End
		e.rfCallEnded(*l, now)
	}
	if state != e.hat.modem {
		e.hat.modem = state
		e.hub.publish(Event{Kind: EventModem, At: now, Text: state})
	}
	if ptt != e.hat.ptt {
		e.hat.ptt = ptt
		e.publishOn(EventPTT, ptt, now)
	}
	if cos != e.hat.cos {
		e.hat.cos = cos
		e.publishOn(EventCOS, cos, now)
	}
	// "Not linked" comes before "receiving" and goes after it, so the tile
	// never says that the audio goes somewhere.
	notLinked := rx && over.On && over.Unlinked
	if notLinked && !e.hat.notLinked {
		e.hat.notLinked = true
		e.publishOn(EventNotLinked, true, now)
	}
	if rx != e.hat.rx {
		e.hat.rx = rx
		e.publishOn(EventRx, rx, now)
	}
	if !notLinked && e.hat.notLinked {
		e.hat.notLinked = false
		e.publishOn(EventNotLinked, false, now)
	}
	e.stepHatOver(over, now)
}

// Status returns a snapshot of the node.
func (e *Engine) Status() Status {
	hasCapture := e.hasCaptureControl()
	kind, modemState, hatPTT, hatCOS, hatRx, hatOver, ms := e.hatState()
	e.mu.Lock()
	hatCW := kind != "" && e.cfg.Station.Radio.MMDVM.Resolved().CWID
	needsTuning := hasCapture && !e.cfg.Station.Tuned(HardwareID(e.info))
	hat, duplex := "", e.duplexHat()
	if e.o.Modem != nil {
		hat = e.o.ModemConfig.HatMode
	}
	st := Status{
		Callsign: e.cfg.Station.Callsign,
		Started:  e.started,
		Radio: RadioStatus{
			Present: !e.o.RadioAbsent, PTT: e.sx.ptt, COS: e.sx.cos, Kind: kind, Modem: modemState,
			Level: e.inputLevelLocked(), LastRx: e.sx.lastRx,
			Preset: string(e.info.Interface.Preset), Chip: e.info.Chip, USBID: e.info.USBID,
			Product: e.info.Product, Detected: e.info.Detected, SA818: e.info.Interface.SA818, HatMode: hat, Duplex: duplex,
			RxActive: e.sx.rfOn, RxNotLinked: e.sx.notLinked, NetDropped: e.sx.netDropped, RxLocked: e.sx.rfLocked, TxLocked: e.sx.txLocked, PTTStuck: e.sx.pttStuck,
			TestTone:    e.sx.tone != nil,
			NeedsTuning: needsTuning, HatTrend: e.hatTrendLocked(), TuneRunning: e.tuneOn(),
		},
		ID: IDStatus{
			Enabled: e.params.id.on, Owed: e.sx.idT.owed,
			Last: e.sx.idT.lastID, Why: string(e.sx.idT.lastWhy),
		},
		Configured:      e.cfg.Station.Callsign != "",
		RestartRequired: e.wiringChanged(e.cfg.Station),
	}
	st.Vocoder = e.vocoderStatusLocked()
	if e.hatLvl != nil && e.hatLvl.vocMissing.Load() {
		st.Radio.VocoderMissing = true
	}
	if kind != "" {
		st.Radio.PTT, st.Radio.COS, st.Radio.RxActive = hatPTT, hatCOS, hatRx
		st.Radio.RxNotLinked = hatRx && hatOver.On && hatOver.Unlinked
		if ms.Open && ms.RXCall != nil {
			st.Radio.RFQuality = ms.RXCall.Quality
		}
	}
	if e.sx.idT.owed {
		st.ID.Due = e.sx.idT.deadline
	}
	if kind != "" { // a hat: the ID is the hat's CW ID; the analog switch does not count
		e.hatID.mu.Lock()
		t := e.hatID.t
		e.hatID.mu.Unlock()
		st.ID = IDStatus{Kind: "cw-hat", Enabled: hatCW}
		if hatCW {
			st.ID.Owed, st.ID.Last, st.ID.Why = t.owed, t.lastID, string(t.lastWhy)
			if t.owed {
				st.ID.Due = t.deadline
			}
		}
	}
	in := e.active
	as := e.modes[mode.AllStar]
	et := e.modes[mode.EchoTest]
	if in != nil {
		st.Active, st.Since = in.name, e.since
	}
	split, in1, since1 := e.splitFor(e.cfg), e.active1, e.since1
	gov, gov1 := e.airGovOfLocked(in), e.airGovOfLocked(in1)
	bg := e.backgroundLocked()
	e.mu.Unlock()
	for _, b := range bg {
		ms := b.m.Status()
		st.Background = append(st.Background, BackgroundStatus{Mode: b.name, State: ms.State, Talker: ms.Talker, Target: ms.Target, Slots: ms.Slots})
	}
	if in != nil {
		ms := in.m.Status()
		ms.Active = true
		e.air.apply(in.name, gov, &ms)
		st.Mode = &ms
	}
	if split {
		st.Split = true
		ts1 := SlotStatus{Slot: 1}
		if in1 != nil {
			ms := in1.m.Status()
			ms.Active = true
			e.air.apply(in1.name, gov1, &ms)
			ts1.Active, ts1.Since, ts1.Mode = in1.name, since1, &ms
		}
		st.Slots = []SlotStatus{ts1, {Slot: 2, Active: st.Active, Since: st.Since, Mode: st.Mode}}
	}
	if as != nil {
		as := as.m.Status()
		st.Registration = as.Registration
		st.RefusedOut = as.RefusedOut
	}
	if et != nil {
		st.EchoTest = et.m.Status().Levels
	}
	return st
}

// BackgroundStatus is one mode running in the background (Status.Background).
type BackgroundStatus struct {
	Mode   string       `json:"mode"`
	State  mode.State   `json:"state"`
	Talker *mode.Talker `json:"talker,omitempty"`
	// Target is what the mode is tuned to; Slots the two slots of a DMR
	// mode that runs on both slots of a duplex hat (see mode.Status).
	Target *mode.Target      `json:"target,omitempty"`
	Slots  []mode.SlotStatus `json:"slots,omitempty"`
}

// ModeInfo describes one mode for the settings UI.
type ModeInfo struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	TargetLabel string `json:"targetLabel,omitempty"`
	TargetHelp  string `json:"targetHelp,omitempty"`
	NeedsHost   bool   `json:"needsHost,omitempty"`
	NeedsAmbe   bool   `json:"needsAmbe,omitempty"` // needs the software AMBE vocoder
	// Experimental: the UI marks the mode as such (none is now).
	Experimental bool         `json:"experimental,omitempty"`
	Fields       []mode.Field `json:"fields"`
	// Base is the kind of mode: the name itself, except for a DMR+
	// connection, whose base is "dmr" (see mode.BaseOf).
	Base string `json:"base"`
	// Conn is set for a DMR+ connection: the user-defined mode (name and
	// preset). Title is its name. Absent for every built-in mode.
	Conn *ConnInfo `json:"conn,omitempty"`
	// Settings are the saved settings with every secret blank; SecretsSet
	// says which secrets have a value.
	Settings   mode.Settings   `json:"settings"`
	SecretsSet map[string]bool `json:"secretsSet,omitempty"`
	// Configured says the mode is ready to use: every required value is
	// set, by the mode or by the station (callsign, DMR ID, NXDN ID), and
	// it builds. The echo test needs nothing, so it is always ready.
	Configured bool `json:"configured"`
	// Missing lists the keys of the required fields that have no value and
	// no station fallback.
	Missing []string `json:"missing,omitempty"`
	// MissingText says why a setting is needed when the field list alone
	// does not (for example the BrandMeister hotspot password).
	MissingText []string `json:"missingText,omitempty"`
	// Warnings are non-blocking remarks on the settings (admins).
	Warnings []string `json:"warnings,omitempty"`
	// Hat is true when an MMDVM hat is fitted: the fields marked HatOnly apply.
	Hat bool `json:"hat,omitempty"`
	// Connection is the BrandMeister mode's connection, mode.ConnHomebrew or
	// mode.ConnRewind (empty for every other mode).
	Connection string `json:"connection,omitempty"`
	// Slots is [1, 2] when the mode runs on both slots of an MMDVM hat (a
	// DMR network on a duplex hat): every talkgroup target then carries a
	// slot, and Slot is the one a target without one gets (the slot last
	// used on the mode, else 2). Both are empty for every other mode.
	Slots []int `json:"slots,omitempty"`
	Slot  int   `json:"slot,omitempty"`
	// Radio says how the hat's radio reaches the mode, when it is not as it
	// is; empty for every other mode. It starts with the hat's name, here a
	// DMR hat's: "DMR, repacked" for a mode with the same voice frames in
	// other calls (YSF and NXDN; the DMR networks on a YSF or NXDN hat), with
	// no vocoder; "DMR, via vocoder" for ASL and EchoLink, and "DMR,
	// transcoded" for a mode with other voice frames (P25 and M17; on a P25
	// hat all but P25), where the radio's voice is decoded to audio and the
	// mode's audio is encoded back (see rf.Bridge). For Parrot on any hat it
	// is the hat's name alone ("DMR", "YSF", "NXDN", "P25"): the frames are
	// recorded and replayed as they came.
	Radio string `json:"radio,omitempty"`
	// RadioWarning is the quality warning for the radio on a mode that codes
	// the audio again ("transcoded"). With Radio empty it says that the hat
	// does not transmit the mode at all (D-Star): the tile shows it too.
	RadioWarning string `json:"radioWarning,omitempty"`
	// HatVocoder says the hat's radio needs the software AMBE vocoder to use
	// the mode (NeedsAmbe is then set too).
	HatVocoder bool `json:"hatVocoder,omitempty"`
	// Statics are the static talkgroups of the DMR+ mode, each on its slot
	// (TS2 for all on a simplex hat); StaticsDuplex says the slots are real.
	// Both are empty for every other mode.
	Statics       []dv.Static `json:"statics,omitempty"`
	StaticsDuplex bool        `json:"staticsDuplex,omitempty"`
	// Saved says the mode has saved settings.
	Saved  bool `json:"saved"`
	Active bool `json:"active"`
	// Background says the mode runs in the background: connected and tuned
	// but not the active mode, its calls shown and its audio dropped. A mode
	// stays there once switched away from, until powered off.
	Background bool `json:"background,omitempty"`
	// OnSlot is the timeslot the mode is selected on in Split (1 or 2), 0
	// otherwise.
	OnSlot int `json:"onSlot,omitempty"`
	// Last is the last target, shown with Reconnect; the mode reconnects to
	// it when activated unless the operator disconnected (nil when it never
	// connected).
	Last *mode.Target `json:"last,omitempty"`
	// LastSlots is every slot's last target, ordered by slot, on a mode
	// that keeps a talkgroup per slot (empty otherwise); Last is then the
	// one tuned last.
	LastSlots []mode.Target `json:"lastSlots,omitempty"`
	// Unlinked says the operator disconnected the mode on purpose: Last and
	// LastSlots stay for display and Reconnect, but starting the mode links
	// nothing. OffSlots is the same for single slots of a mode with a
	// talkgroup per slot (the other slot stays linked on start).
	Unlinked bool         `json:"unlinked,omitempty"`
	OffSlots []int        `json:"offSlots,omitempty"`
	Status   *mode.Status `json:"status,omitempty"`
	Error    string       `json:"error,omitempty"` // why it could not be built
}

// Modes lists every mode with its settings. Passwords are never returned.
func (e *Engine) Modes() []ModeInfo {
	e.mu.Lock()
	cfg := e.cfg
	built := make(map[string]*instance, len(e.modes))
	for k, v := range e.modes {
		built[k] = v
	}
	active, active1 := e.active, e.active1
	tunes := make(map[string]Tune, len(e.tunes))
	for k, v := range e.tunes {
		tunes[k] = v
	}
	errs := make(map[string]string, len(e.buildErr))
	for k, v := range e.buildErr {
		errs[k] = v
	}
	env := e.env(cfg)
	e.mu.Unlock()
	out := []ModeInfo{}
	for _, sp := range mode.SpecsFor(cfg.Connections) {
		s, ok := cfg.Modes[sp.Name]
		shown := s
		if !ok && mode.IsDMRPlus(sp.Name) {
			shown = presetDefaults(cfg, sp.Name)
		}
		red, set := sp.Redact(shown)
		mi := ModeInfo{
			Name: sp.Name, Title: sp.Title, Base: mode.BaseOf(sp.Name), Conn: connInfo(cfg, sp.Name), TargetLabel: sp.TargetLabel,
			TargetHelp: sp.TargetHelp, NeedsHost: sp.NeedsHost, NeedsAmbe: sp.AMBENeeded(s), Experimental: sp.Experimental, Fields: sp.Fields,
			Settings: red, SecretsSet: set, Saved: ok, Error: errs[sp.Name],
			Last: cloneTarget(tunes[sp.Name].Target), LastSlots: lastSlotsOf(tunes[sp.Name]),
			Unlinked: tunes[sp.Name].Unlinked, OffSlots: append([]int(nil), tunes[sp.Name].Off...),
		}
		for _, f := range sp.Missing(env, s) {
			mi.Missing = append(mi.Missing, f.Key)
		}
		mi.MissingText = sp.MissingText(env, s)
		mi.Warnings = sp.Warnings(env, s)
		mi.Hat = env.Hat.Set
		if env.Hat.Set {
			mi.Radio, mi.RadioWarning = e.radioText(sp.Name)
			mi.HatVocoder = e.bridgeNeedsAMBE(sp.Name)
			if e.parrotRadio(sp.Name) {
				mi.NeedsAmbe = false // the frames are replayed as they came, whatever codec is saved
			}
			if mi.HatVocoder {
				mi.NeedsAmbe = true
			}
		}
		if e.bothSlots(cfg, sp.Name, env) {
			mi.Slots, mi.Slot = []int{1, 2}, e.defaultSlot(sp.Name)
			if o := dv.OnlySlot(s); o != 0 {
				mi.Slots, mi.Slot = []int{o}, o // Timeslots: one slot only
			}
		}
		if sp.Name == mode.BM {
			mi.Connection = mode.BMConnection(env, s)
		}
		if mode.IsDMRPlus(sp.Name) {
			ds := dmrStatics(e.bothSlots(cfg, sp.Name, env), s)
			if srv, ok := dv.IPSC3Of(sp.Name, env, shown); ok {
				// IPSC3: the server's call channel is the static, and the
				// master is picked from the IPSC3 servers.
				ds.Statics = dv.IPSC3Statics(srv, ds.Duplex)
				mi.Fields = ipsc3Fields(mi.Fields)
			}
			mi.Statics, mi.StaticsDuplex = ds.Statics, ds.Duplex
		}
		mi.Configured = len(mi.Missing) == 0 && mi.Error == ""
		if in := built[sp.Name]; in != nil {
			ms := in.m.Status()
			mi.Active = in == active || in == active1 && active1 != nil
			mi.OnSlot = int(in.slot.Load())
			mi.Background = !mi.Active && in.bg.Load()
			ms.Active = mi.Active
			if mi.Active {
				e.mu.Lock()
				gov := e.airGovOfLocked(in)
				e.mu.Unlock()
				e.air.apply(in.name, gov, &ms)
			}
			mi.Status = &ms
		}
		out = append(out, mi)
	}
	return out
}

// SaveStation replaces the station settings (but not the active mode,
// which Select manages), saves them and applies them. When the radio's
// channel changed and a radio is present, the SA818 is programmed.
func (e *Engine) SaveStation(st Station) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	old := c.Station
	wasSplit := e.splitFor(c)
	st.Active = old.Active
	st.ActiveTS1 = old.ActiveTS1
	st.AudioTuned = old.AudioTuned
	c.Station = st
	if old.Callsign == "" {
		e.newStationBoost(&c.Station)
	}
	if r := st.Radio.RxVolume; r != nil && (old.Radio.RxVolume == nil || *old.Radio.RxVolume != *r) {
		e.markTuned(c, false)
	}
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	if err := sa818.CheckPortChoice(c.Station.Radio.SA818Port); err != nil {
		return fmt.Errorf("radio: %w", err)
	}
	if err := e.checkSticks(c.Station); err != nil {
		return err
	}
	if wasSplit != e.splitFor(c) {
		// Duplex and Split link the networks differently: every mode stops
		// and the operator selects again.
		// The saved selections are cleared too. If the save fails the
		// config stays as it was, so the modes are selected again.
		type sel struct {
			slot int
			name string
		}
		var was []sel
		e.mu.Lock()
		if e.active1 != nil {
			was = append(was, sel{1, e.active1.name})
		}
		if e.active != nil {
			was = append(was, sel{2, e.active.name})
		}
		e.mu.Unlock()
		e.quietDropBM()
		e.stopAllLocked()
		c.Station.Active, c.Station.ActiveTS1 = nil, nil
		e.hub.publish(Event{Kind: EventSelect, At: e.now()})
		if err := e.commit(c, true); err != nil {
			for _, w := range was {
				if rerr := e.selectOnLocked(e.ctx, w.slot, w.name, nil, false); rerr != nil {
					e.logf(e.now(), "restoring %s: %v", w.name, rerr)
				}
			}
			return err
		}
	} else if err := e.commit(c, true); err != nil {
		return err
	}
	if c.Station.OneMode() && !old.OneMode() {
		e.stopAllBackground() // one mode at a time from now on
	}
	var errs []error
	if e.wiringChanged(c.Station) && e.o.RadioChanged != nil {
		go e.o.RadioChanged()
	}
	if !reflect.DeepEqual(old.Radio, c.Station.Radio) {
		if err := e.applyVolumes(c.Station.Radio); err != nil {
			errs = append(errs, err)
		}
		if channelChanged(old.Radio, c.Station.Radio) && c.Station.Radio.FrequencyMHz != 0 && e.hasSA818() {
			if err := e.program(c.Station.Radio); err != nil {
				errs = append(errs, err)
			}
		}
		if k4h818Changed(old.Radio, c.Station.Radio) && c.Station.Radio.K4H818.Configured() && e.hasK4H818() {
			if err := e.programK4H818(c.Station.Radio); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// wiringChanged reports whether r would open the radio differently from how
// it is open now. The preset and overrides are resolved first, so naming the
// preset that was already chosen automatically changes nothing.
func (e *Engine) wiringChanged(st Station) bool {
	r := st.Radio
	iface, err := r.InterfaceFor(e.info.AutoPreset())
	if err != nil || iface != e.info.Interface || r.SA818Port != e.o.RadioConfig.SA818Port {
		return true
	}
	// Any MMDVM setting reopens the modem with the new settings.
	return iface.Preset == radio.PresetMMDVM && (e.o.Modem == nil || !sameWiring(r.MMDVM.ResolvedFor(st), e.o.ModemConfig))
}

// sameWiring is Equal without the DMR receive level, the outgoing level, the leveler, the air
// timing (the gap between calls, the radio delay) and the CW ID, which
// are applied to the running modem and need no reopen.
func sameWiring(a, b MMDVMSettings) bool {
	a.VoiceLevelDb, b.VoiceLevelDb = 0, 0
	a.OutLevelDb, b.OutLevelDb = 0, 0
	a.LevelerOn, b.LevelerOn = false, false
	a.LevelerMemoryOn, b.LevelerMemoryOn = false, false
	a.LevelerTargetDb, b.LevelerTargetDb = 0, 0
	a.CallGapMs, b.CallGapMs = 0, 0
	a.RadioDelayMs, b.RadioDelayMs = 0, 0
	a.CWID, b.CWID = false, false   // read live by the hat's CW ID
	a.Split, b.Split = false, false // switched live (see SaveStation)
	return a.Equal(b)
}

// hasSA818 reports whether the radio in use has an SA818 module to program.
func (e *Engine) hasSA818() bool { return !e.o.RadioAbsent && e.info.Interface.SA818 }

func channelChanged(a, b RadioConfig) bool {
	return a.FrequencyMHz != b.FrequencyMHz || a.Tone != b.Tone ||
		a.SquelchLevel() != b.SquelchLevel() || a.Narrow != b.Narrow || a.SA818Port != b.SA818Port ||
		moduleValuesChanged(a, b)
}

// moduleValuesChanged reports whether the SA818's volume, tail tone or
// filters differ between a and b.
func moduleValuesChanged(a, b RadioConfig) bool {
	return !sameModuleValues(sa818.Settings{Volume: a.sa818Volume(), Tail: a.SA818Tail, Filters: a.Filters()},
		sa818.Settings{Volume: b.sa818Volume(), Tail: b.SA818Tail, Filters: b.Filters()})
}

func (r RadioConfig) sa818Volume() int {
	if r.SA818Volume != nil {
		return *r.SA818Volume
	}
	return sa818.DefaultSettings().Volume
}

func sameModuleValues(a, b sa818.Settings) bool {
	return a.Volume == b.Volume && a.Filters == b.Filters && equalTail(a.Tail, b.Tail)
}

func equalTail(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// SaveMode merges upd into mode n's saved settings (a blank secret keeps
// the saved one unless upd.Clear names it), checks, saves and applies them. The active mode is
// restarted on its target when its settings changed.
func (e *Engine) SaveMode(n string, upd mode.Settings) error {
	n = strings.ToLower(strings.TrimSpace(n))
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	sp, ok := c.Spec(n)
	if !ok {
		return fmt.Errorf("mode %q is not a known mode", n)
	}
	if err := sp.CheckClear(upd); err != nil {
		return err
	}
	s := sp.Merge(c.Modes[n], upd)
	// Clearing a required password is allowed (the mode then reports not
	// ready), so the check sees a placeholder in the cleared fields.
	chk := s.Clone()
	for _, k := range upd.Clear {
		if f, ok := sp.Field(k); ok && f.Required {
			chk.Values[k] = "-"
		} else {
			delete(chk.Values, k)
		}
	}
	if err := sp.CheckEnv(e.env(c), chk); err != nil {
		return err
	}
	if err := e.checkSameNetworkOnSave(c, n, s); err != nil {
		return err
	}
	if cn, isConn := c.Connection(n); isConn {
		if err := c.checkIPSC3Move(cn, s.Values[dv.KeyAddress]); err != nil {
			return err
		}
	}
	c.Modes[n] = s
	return e.commit(c, true)
}

// checkSameNetworkOnSave refuses new settings s of mode n when n runs on a
// timeslot in Split and they would log it in to the network the mode on the
// other slot uses (a master host that was edited).
func (e *Engine) checkSameNetworkOnSave(c *Config, n string, s mode.Settings) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.splitFor(e.cfg) {
		return nil
	}
	in := e.modes[n]
	if in == nil || !e.isHostLocked(in) {
		return nil
	}
	slot := int(in.slot.Load())
	if slot != 1 && slot != 2 {
		return nil
	}
	other := *e.hostRef(3 - slot)
	if other == nil || other == in {
		return nil
	}
	if network, same := dv.SameLoginNetwork(e.env(c), n, s, other.name, other.settings); same {
		return sameNetworkError{dv.SameLoginNetworkMessage(other.name, 3-slot, n, network, c.ModeTitle)}
	}
	return nil
}

// DeleteMode forgets mode n's settings. An active mode is dropped first.
func (e *Engine) DeleteMode(ctx context.Context, n string) error {
	n = strings.ToLower(strings.TrimSpace(n))
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	act := e.active != nil && e.active.name == n
	act1 := e.active1 != nil && e.active1.name == n
	_, had := e.cfg.Modes[n]
	e.mu.Unlock()
	if !had {
		return fmt.Errorf("mode %q has no saved settings", n)
	}
	if act {
		if err := e.selectOnLocked(ctx, 2, "", nil, true); err != nil {
			return err
		}
	}
	if act1 {
		if err := e.selectOnLocked(ctx, 1, "", nil, true); err != nil {
			return err
		}
	}
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	delete(c.Modes, n)
	err := e.forgetTune(n)
	return errors.Join(err, e.commit(c, true))
}

// Reload reads the config file again and applies it. A bad file is
// reported and the running config is kept.
func (e *Engine) Reload(ctx context.Context) error {
	if e.o.ConfigPath == "" {
		return errors.New("no config file")
	}
	c, err := LoadConfig(e.o.ConfigPath)
	if err != nil {
		return err
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	same := reflect.DeepEqual(c, e.cfg)
	e.mu.Unlock()
	if !same && e.splitFor(c) != e.splitOn() {
		// Duplex and Split link the networks differently: stop every mode
		// while the old config is still current (so each one is found on
		// the slot it ran on), then select the new config's modes below.
		e.quietDropBM()
		e.stopAllLocked()
	}
	e.mu.Lock()
	cur, cur1 := "", ""
	if e.active != nil {
		cur = e.active.name
	}
	if e.active1 != nil {
		cur1 = e.active1.name
	}
	oldRadio := e.cfg.Station.Radio
	e.cfg = c.Clone()
	e.noteSecrets(c)
	e.params = paramsFor(c, e.info.Interface)
	e.mu.Unlock()
	e.syncListenEmph()
	e.publishDial(c)
	e.applyModemTimers(c)
	if e.hatLvl != nil {
		e.hatLvl.setEchoRooms(c.Modes[mode.Beacon])
	}
	if same {
		return nil
	}
	if c.Station.OneMode() {
		e.stopAllBackground() // one mode at a time: nothing stays in the background
	}
	e.syncRF(e.activeInstance()) // a changed dial plan reaches the active mode's radio link
	e.applyModes(c)
	var errs []error
	if !reflect.DeepEqual(oldRadio, c.Station.Radio) {
		errs = append(errs, e.applyVolumes(c.Station.Radio))
	}
	want := ""
	var t *mode.Target
	if a := c.Station.Active; a != nil {
		want, t = a.Mode, a.Target
	}
	want1 := ""
	if a := c.Station.ActiveTS1; a != nil && e.splitFor(c) {
		want1 = a.Mode
	}
	if want1 != cur1 && want1 == "" {
		errs = append(errs, e.selectOnLocked(ctx, 1, "", nil, false))
	}
	if want != cur {
		errs = append(errs, e.selectOnLocked(ctx, 2, want, t, false))
	}
	if want1 != cur1 && want1 != "" {
		errs = append(errs, e.selectOnLocked(ctx, 1, want1, nil, false))
	}
	e.hub.publish(Event{Kind: EventConfig, At: e.now(), Text: "reloaded"})
	return errors.Join(errs...)
}

// Tune sets the sound chip's mixer (0 to 1 each; nil keeps a level) and the
// receive boost (nil keeps it) and saves them.
func (e *Engine) Tune(rx, tx *float64, boost *bool) error {
	for _, v := range []*float64{rx, tx} {
		if v != nil && (*v < 0 || *v > 1) {
			return errors.New("levels must be 0 to 1")
		}
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	if rx != nil {
		v := *rx
		c.Station.Radio.RxVolume = &v
		e.markTuned(c, false)
	}
	if tx != nil {
		v := *tx
		c.Station.Radio.TxVolume = &v
	}
	if boost != nil {
		v := *boost
		c.Station.Radio.RxBoost = &v
	}
	if err := e.applyVolumes(c.Station.Radio); err != nil {
		return err
	}
	return e.commit(c, false)
}

// hasCaptureControl reports whether a radio is present and its sound chip has
// a receive level control. A chip's controls do not change while it is open,
// so the mixer is read once (a positive answer is kept; a fake that gains
// steps later is asked again).
func (e *Engine) hasCaptureControl() bool {
	if e.o.RadioAbsent {
		return false
	}
	if e.capture.Load() {
		return true
	}
	ok := e.o.Radio.Levels().CaptureSteps > 0
	e.capture.Store(ok)
	return ok
}

// markTuned records in c that the audio is tuned (or, with dismissed, that the
// reminder was dismissed) for the hardware in use.
func (e *Engine) markTuned(c *Config, dismissed bool) {
	c.Station.AudioTuned = &AudioTuned{At: e.now().UTC().Truncate(time.Second), Interface: HardwareID(e.info), Dismissed: dismissed}
}

// DismissTuning records that an admin dismissed the "tune your audio"
// reminder for this hardware and saves it.
func (e *Engine) DismissTuning() error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	e.markTuned(c, true)
	return e.commit(c, false)
}

// cm119bUSB is the USB id of the CM119B.
const cm119bUSB = "0d8c:0013"

// newStationBoost saves the receive boost as off in st, a station that is set
// up for the first time (it gets its callsign now) on a board that wants it
// off. The CM119B keeps it on, as AllStarLink does. An older node has no such
// setting and is left as it is: its levels are tuned with the boost on.
func (e *Engine) newStationBoost(st *Station) {
	if st.Callsign == "" || st.Radio.RxBoost != nil || st.AudioTuned != nil || st.legacyTuned() || e.info.USBID == cm119bUSB {
		return
	}
	if iface, err := st.Radio.InterfaceFor(e.info.AutoPreset()); err == nil && iface.DefaultRxBoostOff {
		st.Radio.RxBoost = ptrTo(false)
	}
}

func (e *Engine) applyVolumes(r RadioConfig) error {
	var errs []error
	boost := r.RxBoost
	if boost == nil && e.info.Interface.DefaultRxBoostOff && !e.o.Radio.Levels().BoostAGC {
		// The SA818 boards' manuals all switch the boost off; a setting of
		// the station's own wins. The "Auto Gain Control" switch is left
		// alone: older versions never touched it, so the station's levels
		// may be tuned with it on (a new station has a setting, see
		// newStationBoost).
		off := false
		boost = &off
	}
	if boost != nil {
		// A chip with no boost control has nothing to apply: not an error.
		if b, ok := e.o.Radio.(radio.Booster); ok && e.o.Radio.Levels().BoostAvailable {
			if err := b.SetBoost(*boost); err != nil {
				errs = append(errs, fmt.Errorf("radio receive boost: %w", err))
			}
		}
	}
	if r.RxVolume == nil && r.TxVolume == nil {
		return errors.Join(errs...)
	}
	cur := e.o.Radio.Levels()
	rx, tx := cur.CaptureVolume, cur.PlaybackVolume
	if r.RxVolume != nil {
		rx = *r.RxVolume
	}
	if r.TxVolume != nil {
		tx = *r.TxVolume
	}
	if err := e.o.Radio.SetVolumes(rx, tx); err != nil {
		errs = append(errs, fmt.Errorf("radio levels: %w", err))
	}
	return errors.Join(errs...)
}

// Levels returns the radio's levels.
func (e *Engine) Levels() radio.Levels { return e.o.Radio.Levels() }

// ProgramRadio programs the SA818 with the station's channel.
func (e *Engine) ProgramRadio() error {
	if e.o.RadioAbsent {
		return errors.New("no radio is connected")
	}
	e.mu.Lock()
	r := e.cfg.Station.Radio
	e.mu.Unlock()
	if e.info.Interface.K4H818 {
		return e.programK4H818(r)
	}
	if !e.info.Interface.SA818 {
		return errors.New("this radio interface has no SA818 to program: set the frequency and tone on the radio")
	}
	return e.program(r)
}

// ProgramIfChanged programs the SA818 at boot when the station's channel,
// volume, tail tone or filters differ from what the module was last
// programmed with (or nothing is recorded).
func (e *Engine) ProgramIfChanged() error {
	e.mu.Lock()
	r := e.cfg.Station.Radio
	e.mu.Unlock()
	if e.hasK4H818() {
		// Programming at start only when the settings changed keeps the
		// module's EEPROM writes down (docs/K4H818.md, questions).
		if !r.K4H818.Configured() {
			return nil
		}
		want, err := r.k4h818Settings()
		if err != nil {
			return fmt.Errorf("K4H818: %w", err)
		}
		if e.k4h818UpToDate(want) {
			return nil
		}
		return e.programK4H818(r)
	}
	if !e.hasSA818() || r.FrequencyMHz == 0 {
		return nil
	}
	want, err := r.SA818()
	if err != nil {
		return err
	}
	if st, err := radio.SavedSA818(e.o.RadioConfig); err == nil && sameChannel(st.Settings, want) && sameModuleValues(st.Settings, want) {
		return nil
	}
	return e.program(r)
}

func sameChannel(a, b sa818.Settings) bool {
	return a.RxMHz == b.RxMHz && a.TxMHz == b.TxMHz && a.RxTone == b.RxTone &&
		a.TxTone == b.TxTone && a.Squelch == b.Squelch && a.Bandwidth == b.Bandwidth
}

func (e *Engine) program(r RadioConfig) error {
	s, err := r.SA818()
	if err != nil {
		return fmt.Errorf("radio: %w", err)
	}
	rc := e.o.RadioConfig
	// The port comes from the resolved interface: the preset's (usb or
	// uart), or the one r picks.
	rc.SA818Port = e.info.Interface.SA818Port
	if iface, err := r.InterfaceFor(e.info.AutoPreset()); err == nil && iface.SA818 {
		rc.SA818Port = iface.SA818Port
	}
	if err := e.o.Program(rc, s); err != nil {
		return fmt.Errorf("programming the SA818: %w", err)
	}
	e.log.Info("programmed the SA818", "mhz", s.RxMHz, "squelch", s.Squelch)
	return nil
}

// WatchConfig reloads the config whenever the file's modification time
// changes, checking every interval, until ctx ends.
func (e *Engine) WatchConfig(ctx context.Context, interval time.Duration) {
	if e.o.ConfigPath == "" {
		return
	}
	mtime := func() time.Time {
		fi, err := os.Stat(e.o.ConfigPath)
		if err != nil {
			return time.Time{}
		}
		return fi.ModTime()
	}
	last := mtime()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m := mtime()
			if m.Equal(last) {
				continue
			}
			last = m
			if err := e.Reload(ctx); err != nil {
				e.logf(e.now(), "config reload: %v", err)
			}
		}
	}
}

// RadioDetail is what the radio settings pages need: the hardware found, the
// settings in use, the presets and the configured preset.
type RadioDetail struct {
	radio.Info
	// Preset is the configured preset; empty means automatic.
	Preset  string             `json:"preset"`
	Presets []radio.PresetInfo `json:"presets"`
	// Resolved is what the saved settings would run with after a restart
	// (the settings in use are Info.Interface). Error says why they do not
	// resolve.
	Resolved        *radio.Interface `json:"resolved,omitempty"`
	RestartRequired bool             `json:"restartRequired,omitempty"`
	// SA818Filters is what the SA818's audio filters were last programmed to,
	// from the state file. It is absent when the module has never been
	// programmed by this node (the filters are then unknown).
	SA818Filters *ProgrammedFilters `json:"sa818Filters,omitempty"`
	// SA818Programmed is everything the channel and module values were last
	// programmed to, from the same state file. Absent when unknown.
	SA818Programmed *ProgrammedSA818 `json:"sa818Programmed,omitempty"`
	// K4H818 is the saved K4H818 state, when the interface has one.
	K4H818 *K4H818Detail `json:"k4h818,omitempty"`
	// AudioUnsupported is true on a 32-bit board (armhf, such as the Raspberry
	// Pi Zero W), where analog radio interfaces are not supported: a preset with
	// audio is not blocked, but the pages warn. AudioUnsupportedReason is the
	// text to show.
	AudioUnsupported       bool   `json:"audioUnsupported,omitempty"`
	AudioUnsupportedReason string `json:"audioUnsupportedReason,omitempty"`
}

// Is32Bit is true when this binary is a 32-bit ARM build (the armhf package,
// GOARCH arm). A variable so tests can set it.
var Is32Bit = runtime.GOARCH == "arm"

// AudioUnsupported32 is the warning for an analog radio interface on a
// 32-bit board. Without an audio interface (the None preset) the AllStarLink
// and EchoLink modes still connect to their networks, but there is no local
// radio to hear or key.
const AudioUnsupported32 = "Analog radio interfaces (USB sound cards, SA818 audio, AllStarLink or EchoLink voice through a local radio) are not supported on 32-bit boards. " +
	"Use a 64-bit OS (Raspberry Pi Zero 2 W or newer) for them. On this board, pick None as the radio interface: AllStarLink and EchoLink still connect to their networks, but no audio reaches a local radio."

// ProgrammedSA818 is what the SA818 was last programmed with besides the
// frequency and tone. Tail is absent when nodespot sent no tail command, so
// the module's own setting is unknown.
type ProgrammedSA818 struct {
	Squelch int               `json:"squelch"`
	Volume  int               `json:"volume"`
	Tail    *bool             `json:"tail,omitempty"`
	Filters ProgrammedFilters `json:"filters"`
	At      time.Time         `json:"at"`
}

// ProgrammedFilters are the SA818 filter flags last sent to the module, true
// meaning the filter is on (wire value 0; 1 bypasses it), and when.
type ProgrammedFilters struct {
	Emphasis bool      `json:"emphasis"`
	HighPass bool      `json:"highPass"`
	LowPass  bool      `json:"lowPass"`
	At       time.Time `json:"at"`
}

// RadioInfo describes the radio interface.
func (e *Engine) RadioInfo() RadioDetail {
	e.mu.Lock()
	st := e.cfg.Station
	r := st.Radio
	e.mu.Unlock()
	d := RadioDetail{Info: e.info, Preset: r.Preset, Presets: radio.Presets(), RestartRequired: e.wiringChanged(st)}
	d.Info.Present = !e.o.RadioAbsent
	if Is32Bit {
		d.AudioUnsupported, d.AudioUnsupportedReason = true, AudioUnsupported32
	}
	if iface, err := r.InterfaceFor(e.info.AutoPreset()); err == nil {
		d.Resolved = &iface
	}
	if e.hasK4H818() {
		k := e.K4H818Detail()
		d.K4H818 = &k
	}
	if e.hasSA818() {
		// Read only: showing the saved state sends nothing to the module.
		if st, err := radio.SavedSA818(e.o.RadioConfig); err == nil {
			f := st.Settings.Filters
			d.SA818Filters = &ProgrammedFilters{Emphasis: f.Emphasis, HighPass: f.HighPass, LowPass: f.LowPass, At: st.AppliedAt}
			d.SA818Programmed = &ProgrammedSA818{Squelch: st.Settings.Squelch, Volume: st.Settings.Volume,
				Tail: st.Settings.Tail, Filters: *d.SA818Filters, At: st.AppliedAt}
		}
	}
	return d
}

// inputStale is how long after its last frame the receive level reads as
// silence.
const inputStale = 200 * time.Millisecond

// InputLevel returns the radio's current receive level (cheap: no I/O).
func (e *Engine) InputLevel() InputLevel {
	e.mu.Lock()
	l := e.inputLevelLocked()
	l.LastRx = e.sx.lastRx
	lv := e.cfg.Station.Advanced.LevelsFor(e.levelPathLocked(), e.levelCodecLocked())
	l.Levels = &lv
	l.Hat = e.hatLevelLocked()
	e.mu.Unlock()
	e.hatSampleState(l.Hat) // reads the RF endpoint, without mu
	return l
}

func (e *Engine) inputLevelLocked() InputLevel {
	l := InputLevel{PeakDb: audio.FloorDb, RMSDb: audio.FloorDb, COS: e.sx.cos}
	if !e.sx.rxAt.IsZero() && e.now().Sub(e.sx.rxAt) <= inputStale {
		l.PeakDb, l.RMSDb = e.sx.rx.Levels()
	}
	return l
}

// lastSlotsOf is every slot's remembered target in tu, ordered by slot: the
// slots remembered, plus the target when a slot of its own is not among them
// (a tune from before the slots were kept).
func lastSlotsOf(tu Tune) []mode.Target {
	if len(tu.Slots) == 0 {
		return nil
	}
	return mergeSlots(tu.Slots, nil)
}

// ipsc3Fields are the fields of an IPSC3 connection: the master picker
// offers the IPSC3 servers in place of the DMR+ masters.
func ipsc3Fields(fs []mode.Field) []mode.Field {
	out := slices.Clone(fs)
	for i := range out {
		if out[i].HostList == mode.HostListDMROther {
			out[i].HostList = mode.HostListIPSC3
		}
	}
	return out
}
