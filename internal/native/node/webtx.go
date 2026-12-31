package node

import (
	"errors"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Push-to-talk from the browser (docs/API.md "Listen in the browser",
// docs/NATIVE_NODE.md "webtx"). The operator talks from the web app to the
// network of the tile's mode, as the station callsign. The audio goes to the
// network only: it never keys the node's radio (analog or hat), never reaches
// the radio's audio, Listen or the station ID timer. One browser transmits at a
// time, and every way the browser can go away ends the transmission: the
// audio socket closing (WebRelease), no frame for webDeadMan, the transmit
// timeout, a mode switch, a local station on the radio, and the engine
// stopping. A DMR, YSF or M17 transmission also ends when its slot is
// retuned since the keyup, a D-Star, NXDN or P25 one when its link is
// retuned or unlinked, and one coded with AMBE when its vocoder stops answering or the
// chip is taken by the other timeslot.

// Browser transmission states (WebState.PTT).
const (
	WebIdle    = "idle"    // not transmitting (after an unkey)
	WebTX      = "tx"      // transmitting; Left counts down
	WebBusy    = "busy"    // refused: someone else is talking (Talker, Why)
	WebDenied  = "denied"  // refused: it cannot work now (Why)
	WebTimeout = "timeout" // the transmit timeout ended it; locked until an unkey
	WebEnded   = "ended"   // ended by the node (Why)
)

// Why a browser transmission was refused or ended (WebState.Why).
const (
	WebWhyRF      = "rf"       // the radio is receiving a local station
	WebWhyNet     = "net"      // a network caller is talking
	WebWhyVocoder = "vocoder"  // the software AMBE vocoder is missing, or the AMBE-3000 chip is down or does not code the mode
	WebWhyPinned  = "pinned"   // the AMBE-3000 chip is pinned to the other timeslot
	WebWhyMode    = "mode"     // no mode (or no link up) on that slot, or it changed (or was retuned, unlinked or lost its link under a D-Star call)
	WebWhyRO      = "readonly" // the reflector lets the node receive only (a D-Star REF login answered OKRO)
	WebWhyTarget  = "target"   // the slot has no selected talkgroup or target (statics only)
	WebWhyTone    = "tone"     // a test tone, guided test, auto-set or sample runs
	WebWhyOther   = "other"    // another browser talks, no audio arrived, a bad slot
)

// WebState is what the node tells a browser about its transmission: the JSON
// of an AudioState message.
type WebState struct {
	PTT    string `json:"ptt"`
	Slot   int    `json:"slot"`
	Talker string `json:"talker,omitempty"`
	Why    string `json:"why,omitempty"`
	Left   int    `json:"left,omitempty"` // seconds to the transmit timeout (tx)
	// Rate is the sample rate the browser may send at (tx): 48000 on a link
	// that carries it (AudioTXWide), else absent: 8000.
	Rate int `json:"rate,omitempty"`
}

const (
	// webPrebuf is how many frames wait before the first goes to the mode,
	// to ride out the browser's jitter; webQueueCap bounds the queue (the
	// oldest frame is dropped beyond it).
	webPrebuf   = 3
	webQueueCap = 25
	// webDeadMan ends a transmission no frame arrived for. Until then a
	// missing frame is sent as silence, so the call stays open.
	webDeadMan = time.Second
	// webStateQueue is how many states wait for a slow reader; the oldest is
	// dropped beyond it, so the newest always arrives.
	webStateQueue = 8
)

// WebOwner is one browser (one audio connection) that may transmit. States
// for it arrive on C.
type WebOwner struct {
	C chan WebState

	locked bool // timed out: KEY is refused until an UNKEY (under Engine.mu)
}

// NewWebOwner returns an owner for a new connection.
func NewWebOwner() *WebOwner { return &WebOwner{C: make(chan WebState, webStateQueue)} }

// webFrame is 20 ms of the browser's audio, and the same at 48 kHz when it
// came that way.
type webFrame struct {
	audio.Frame
	wide *audio.Wide
}

// webTx is the browser transmission in progress. Guarded by Engine.mu.
type webTx struct {
	owner *WebOwner // nil: none
	slot  int       // the tile's slot (0, 1 or 2)
	in    *instance // the mode it goes to
	q     []webFrame
	// playing: the prebuffer has filled; got: a frame arrived since the last
	// step; sent: a frame went to the mode (so it hears the end).
	playing, got, sent bool
	keyAt, lastAt      time.Time // the step clock: keyed, last frame (zero until the first step)
	left               int       // the Left last told
	talk               string    // the mode the talker is shown on ("" none)
	talkSlot, heardKey int       // the talker's slot and its last-heard slot key
	// session is the mode's link session at the key-up, when its network
	// has them (bound; linkSessioner: D-Star, NXDN, P25): the transmission goes to
	// that link or nowhere.
	session uint64
	bound   bool
	// agc levels the browser's audio to the mode's network target, as the
	// radio's audio is (radioAGC); fresh for every transmission.
	agc audio.AGC
	// noLevel: the operator sets the level by hand (KeyNoLevel), so agc and
	// wideAGC are not used.
	noLevel bool
	// The 48 kHz side of the browser's audio (WebFrameWide).
	down    *audio.Down
	wideAGC audio.AGC
	// dest is the target the transmission keyed up on, for a mode that
	// sends only there (webDestSender); nil for another mode.
	dest *mode.Target
}

// webSender is a mode that sends the browser's audio on a slot's own
// talkgroup and never into an RF call (dv.Mode).
type webSender interface {
	SendSlot(slot int, f audio.Frame)
	EndSlotTx()
}

// txRefuser is a mode whose vocoder can refuse its transmission in progress
// (dv.Mode): the AMBE-3000 chip taken by the other timeslot after the key-up
// was let through, or a rate the chip does not code. The transmission ended
// there, and the browser's ends with it.
type txRefuser interface {
	TxRefused() error
}

var _ txRefuser = (*dv.Mode)(nil)

// linkSessioner is a mode whose network has link sessions (dv.Mode on
// D-Star, NXDN and P25, network.SessionTX). The browser's transmission belongs to the
// session current at its key-up and to the target it keyed up on: it ends
// (mode) when a retune, an unlink or a lost link (D-Star) ends that session,
// with the audio still buffered here, and its frames are sent for that
// session and that target (SendSlotInTo), so none reaches the next link. The
// target is checked as well because a retune that fails leaves the old
// session current while the mode is already on the new target: the
// transmission ends there too, and nothing more goes to the link it was
// taken off.
type linkSessioner interface {
	LinkSession() (uint64, bool)
	SendSlotInTo(slot int, session uint64, dest mode.Target, f audio.Frame) bool
}

// txReadier is a mode whose network tells whether a transmission could
// start now (dv.Mode on D-Star, network.TxReady).
type txReadier interface {
	TxReady() error
}

// webDestSender is a webSender that sends a slot's audio only while the slot
// is still on the target the transmission keyed up on, and reports false,
// sending nothing, once it is not (dv.Mode.SendSlotTo): a retune or an
// unlink ends the transmission, and its queued audio never reaches the new
// target.
type webDestSender interface {
	SendSlotTo(slot int, dest mode.Target, f audio.Frame) bool
}

// tuneReadier is a mode that publishes a target before its network is tuned
// to it (dv.Mode): TuneReady is false while the tune is under way and after
// it failed, and the browser's key-up is refused (mode).
type tuneReadier interface {
	TuneReady(slot int) bool
}

// vocoderDowner is a mode whose AMBE vocoder can stop answering (dv.Mode): a
// transmission would carry no speech.
type vocoderDowner interface {
	VocoderDown() bool
}

var (
	_ linkSessioner = (*dv.Mode)(nil)
	_ txReadier     = (*dv.Mode)(nil)
	_ webDestSender = (*dv.Mode)(nil)
	_ vocoderDowner = (*dv.Mode)(nil)
	_ tuneReadier   = (*dv.Mode)(nil)
)

// hangTargeter is a mode with a call hang (dv.Mode): the talkgroup a keyup on
// slot with nothing tuned goes to, or nil.
type hangTargeter interface {
	HangTarget(slot int) *mode.Target
}

// webSend sends frame f of transmission w to its mode, and reports false,
// sending nothing, when the mode's slot is no longer on the target w keyed up
// on (webDestSender, linkSessioner).
func (e *Engine) webSend(w *webTx, wf webFrame) bool {
	in, slot, f := w.in, w.slot, wf.Frame
	if e.parrotAudio(in.name) {
		// The Parrot on a hat: its playback is a call to the radio (rf.Parrot),
		// and the mode's own audio path goes nowhere.
		if p := in.parrotRF.Load(); p != nil {
			p.SendAudio(e.webParrotSlot(in, slot), f)
		}
		return true
	}
	if s, ok := in.m.(linkSessioner); ok && w.bound && w.dest != nil {
		return s.SendSlotInTo(slot, w.session, *w.dest, f)
	}
	if s, ok := in.m.(webDestSender); ok && w.dest != nil {
		return s.SendSlotTo(slot, *w.dest, f)
	}
	if s, ok := in.m.(webSender); ok {
		s.SendSlot(slot, f)
		return true
	}
	sendRF(in.m, f, wf.wide)
	return true
}

// webSessionLocked reports whether the link session w was keyed in is
// still its mode's (true without sessions). Called with mu.
func webSessionLocked(w *webTx) bool {
	if !w.bound {
		return true
	}
	ls, ok := w.in.m.(linkSessioner)
	if !ok {
		return false
	}
	s, ok := ls.LinkSession()
	return ok && s == w.session
}

func (e *Engine) webEndTx(in *instance) {
	if e.parrotAudio(in.name) {
		if p := in.parrotRF.Load(); p != nil {
			p.EndAudio()
		}
		return
	}
	if s, ok := in.m.(webSender); ok {
		s.EndSlotTx()
		return
	}
	in.m.EndTx()
}

// webParrotSlot is the radio slot the Parrot on a hat plays the browser's
// audio back on: the tile's timeslot, else the mode's slot.
func (e *Engine) webParrotSlot(in *instance, slot int) int {
	if slot == 1 || slot == 2 {
		return slot
	}
	return e.radioSlot(in)
}

// webNotify gives o a state, dropping the oldest waiting one when its queue is
// full. Every caller holds Engine.mu, so there is one sender at a time.
func webNotify(o *WebOwner, st WebState) {
	if o == nil {
		return
	}
	for {
		select {
		case o.C <- st:
			return
		default:
		}
		select {
		case <-o.C:
		default:
		}
	}
}

// RF endpoint slot bits of the hat snapshot (webHat): bit s is an RF call on
// slot s, bit s+4 a network call on the air there (slot 0: a radio without
// timeslots).
const webAllSlots uint32 = 0b111

func webBit(slot int) uint32 {
	if slot < 0 || slot > 2 {
		slot = 0
	}
	return 1 << slot
}

// webHatSnap reads what the hat's slots carry and keeps it for the step, which
// runs under mu and so must not call the RF endpoint. Called without mu (after
// every step, and before a key).
func (e *Engine) webHatSnap() uint32 {
	rs, ok := e.o.RF.(rfStatuser)
	if !ok {
		return 0
	}
	var b uint32
	for _, sl := range rs.Status() {
		switch sl.State {
		case rf.StateRF:
			b |= webBit(sl.Slot)
		case rf.StateNet, rf.StatePending:
			b |= webBit(sl.Slot) << 4
		}
	}
	e.webHat.Store(b)
	return b
}

// webHatSlotsLocked is which hat slots matter to a transmission of in from
// the tile of slot: an RF call on an rfm slot takes the mode's transmission
// (a mode on both slots has one for both), a network call on a netm slot is
// on the tile's own slot. Called with mu.
func (e *Engine) webHatSlotsLocked(in *instance, slot int) (rfm, netm uint32) {
	if e.o.RF == nil || in == nil {
		return 0, 0
	}
	if s := in.slot.Load(); s != 0 { // Split: the mode's own slot
		return webBit(int(s)), webBit(int(s))
	}
	if _, per := perSlot(in); per && (slot == 1 || slot == 2) {
		return webAllSlots, webBit(slot)
	}
	if e.duplexHat() {
		b := webBit(e.radioSlot(in))
		return b, b
	}
	return webAllSlots, webAllSlots
}

// webTargetLocked is the mode a tile's transmission goes to: in Split TS1's
// tile goes to the mode on TS1, any other tile to the active mode. A bridged
// mode (rf.Bridge; ASL, EchoLink, P25, M17 on a DMR hat) counts: its own Send takes the
// audio. Called with mu.
func (e *Engine) webTargetLocked(slot int) *instance {
	if slot == 1 && e.splitFor(e.cfg) {
		return e.active1
	}
	return e.active
}

// webSlotsLocked is the talker's slot and its last-heard slot key for a
// transmission of in from slot, as pump keys a network call. Called with mu.
func webSlots(in *instance, slot int) (talker, heard int) {
	if _, per := perSlot(in); per && (slot == 1 || slot == 2) {
		return slot, slot
	}
	return int(in.slot.Load()), -1
}

// webChipSlot is the timeslot a browser transmission of in from slot codes
// on, for the AMBE chip's pin (chipPinnedAwayLocked): on a mode with a call
// per slot (Duplex on a duplex hat), the tile's slot, or keyed from no tile
// the slot of the mode's target; 0 on any other mode, whose pin is the slot
// it is selected on in Split.
func webChipSlot(in *instance, slot int, st mode.Status) int {
	if _, per := perSlot(in); !per {
		return 0
	}
	if slot == 1 || slot == 2 {
		return slot
	}
	if st.Target != nil {
		return st.Target.Slot
	}
	return 0
}

// webTestBusyLocked reports whether something the operator started plays or
// measures now: the test tone, the guided test, the receive auto-set or the
// hat's sample. Called with mu.
func (e *Engine) webTestBusyLocked() bool {
	s := &e.sx
	return s.tone != nil || s.tp != nil || e.tuneOn() || s.auto != nil || e.hatPlay != nil
}

// callOn is the talker of slot in st (a mode with a call per slot), else the
// mode's talker.
func callOn(st mode.Status, slot int, per bool) *mode.Talker {
	if !per {
		return st.Talker
	}
	for _, ss := range st.Slots {
		if ss.Slot == slot {
			return ss.Talker
		}
	}
	return nil
}

// ambeMode reports whether mode name codes the browser's audio with the
// software AMBE vocoder (a DMR network, YSF, NXDN).
func ambeMode(name string) bool {
	return IsDMRNet(name) || name == mode.YSF || name == mode.NXDN
}

// WebKey asks to transmit from the tile of slot (0: the one tile, 1 or 2: a
// timeslot's). The answer, also sent on o.C, is tx, or why not: busy while
// someone else talks on that slot (a network caller, a local station on the
// radio, another browser) or a test runs; denied with no linked mode, or with
// the vocoder missing; timeout until o unkeys after a timeout.
func (e *Engine) WebKey(o *WebOwner, slot int) WebState { return e.webKey(o, slot, false) }

// WebKeyNoLevel is WebKey for audio whose level the operator set by hand: it
// goes out as it comes, also with the radio AGC on. A key repeated during a
// transmission does not change how that one is leveled.
func (e *Engine) WebKeyNoLevel(o *WebOwner, slot int) WebState { return e.webKey(o, slot, true) }

func (e *Engine) webKey(o *WebOwner, slot int, noLevel bool) WebState {
	hat := e.webHatSnap()
	e.mu.Lock()
	defer e.mu.Unlock()
	had := e.web.owner == o
	st := e.webKeyLocked(o, slot, hat, e.now())
	if !had && e.web.owner == o {
		e.web.noLevel = noLevel
	}
	webNotify(o, st)
	return st
}

func (e *Engine) webKeyLocked(o *WebOwner, slot int, hat uint32, now time.Time) WebState {
	w := &e.web
	refuse := func(state, why, talker string) WebState {
		return WebState{PTT: state, Slot: slot, Why: why, Talker: talker}
	}
	switch {
	case slot < 0 || slot > 2:
		return refuse(WebDenied, WebWhyOther, "")
	case o.locked:
		return refuse(WebTimeout, "", "")
	case w.owner == o:
		return e.webTxStateLocked()
	case w.owner != nil:
		return refuse(WebBusy, WebWhyOther, "Web")
	}
	in := e.webTargetLocked(slot)
	if in == nil {
		return refuse(WebDenied, WebWhyMode, "")
	}
	if e.webTestBusyLocked() {
		return refuse(WebBusy, WebWhyTone, "")
	}
	st := in.m.Status()
	_, per := perSlot(in)
	per = per && (slot == 1 || slot == 2)
	t := callOn(st, slot, per)
	rfm, netm := e.webHatSlotsLocked(in, slot)
	s := &e.sx
	switch {
	case s.cos && !s.ptt || s.rfOn || hat&rfm != 0 || t != nil && t.Via != "":
		who := e.webCallsignLocked()
		if t != nil && t.Via != "" {
			who = t.Callsign
		}
		return refuse(WebBusy, WebWhyRF, who)
	case hat&(netm<<4) != 0 || t != nil || !per && in.m.Talking():
		who := ""
		if t != nil {
			who = t.Callsign
		}
		return refuse(WebBusy, WebWhyNet, who)
	}
	if v, ok := in.m.(vocoderDowner); ok && v.VocoderDown() ||
		e.hatLvl != nil && e.hatLvl.vocMissing.Load() && (ambeMode(in.name) || e.parrotRadio(in.name) && e.airCodec() == network.CodecAMBE) {
		e.kickChip() // a chip plugged back in is found by the next try
		return refuse(WebDenied, WebWhyVocoder, "")
	}
	if e.slotWithoutLocked(in, webChipSlot(in, slot, st)) {
		return refuse(WebDenied, WebWhyVocoder, "")
	}
	if e.chipPinnedAwayLocked(in, webChipSlot(in, slot, st)) {
		return refuse(WebDenied, WebWhyPinned, "")
	}
	if r, ok := in.m.(txReadier); ok {
		// D-Star: only a link that is up with write access takes it. Not
		// linked (linking, logging in, refused, dropped by the reflector)
		// is "mode"; a receive-only link (a REF login answered OKRO) is
		// "readonly".
		switch err := r.TxReady(); {
		case errors.Is(err, network.ErrReceiveOnly):
			return refuse(WebDenied, WebWhyRO, "")
		case err != nil:
			return refuse(WebDenied, WebWhyMode, "")
		}
	}
	tgt := st.Target
	if per {
		tgt = slotTarget(st, slot)
	}
	if tgt == nil {
		// Nothing tuned: during the call hang the talkgroup heard last
		// takes the transmission, and the mode tunes it (dv.Mode.HangTarget).
		if h, ok := in.m.(hangTargeter); ok {
			tgt = h.HangTarget(slot)
		}
	}
	if tgt == nil {
		if per {
			// A DMR slot with statics only: nothing selected to talk on.
			return refuse(WebDenied, WebWhyTarget, "")
		}
		return refuse(WebDenied, WebWhyMode, "")
	}
	if r, ok := in.m.(tuneReadier); ok && !r.TuneReady(slot) {
		// The network has not taken the target shown (a tune under way,
		// or one that failed and left it on the old link): a key-up now
		// would talk to a link the node no longer reports.
		return refuse(WebDenied, WebWhyMode, "")
	}
	left := int(e.params.txTimeout / time.Second)
	*w = webTx{owner: o, slot: slot, in: in, q: make([]webFrame, 0, webQueueCap), left: left,
		agc: *audio.NewAGC(), down: audio.NewDown(), wideAGC: *audio.NewAGC()}
	if ls, ok := in.m.(linkSessioner); ok {
		w.session, w.bound = ls.LinkSession() // D-Star, NXDN, P25: the link it is keyed on
	}
	if _, ok := in.m.(webDestSender); ok && !e.parrotRadio(in.name) {
		// The audio goes only to the target keyed up on: a retune before
		// it has all gone ends the transmission (stepWeb), a failed one
		// too. D-Star, NXDN and P25 are also bound to their link session
		// (above), and their target's reflector address is checked too.
		d := *tgt
		w.dest = &d
	}
	e.webTalkerLocked(true, tgt, now)
	e.logf(now, "web push-to-talk: transmitting on %s", in.name)
	return e.webTxStateLocked()
}

// webTxStateLocked is the state of the transmission in progress. Called with
// mu.
func (e *Engine) webTxStateLocked() WebState {
	w := &e.web
	st := WebState{PTT: WebTX, Slot: w.slot, Talker: e.webCallsignLocked(), Left: w.left}
	if m, ok := w.in.m.(mode.WideMode); ok && m.WideTx() {
		st.Rate = audio.WideRate
	}
	return st
}

// WebUnkey ends o's transmission (the browser let go), or clears its timeout
// lock.
func (e *Engine) WebUnkey(o *WebOwner) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o.locked = false
	if e.web.owner == o {
		e.webEndLocked(e.now(), WebIdle, "")
		return
	}
	webNotify(o, WebState{PTT: WebIdle})
}

// WebRelease ends o's transmission at once: its connection closed.
func (e *Engine) WebRelease(o *WebOwner) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o.locked = false
	if e.web.owner == o {
		e.webEndLocked(e.now(), "", "")
	}
}

// WebFrame queues 20 ms of o's audio for its transmission on slot. A frame of
// a browser that is not transmitting, or for another slot, is dropped.
func (e *Engine) WebFrame(o *WebOwner, slot int, f audio.Frame) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.web.owner == o && slot == e.web.slot {
		e.web.queue(webFrame{Frame: f})
	}
}

// WebFrameWide is WebFrame at 48 kHz.
func (e *Engine) WebFrameWide(o *WebOwner, slot int, wide *audio.Wide) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if w := &e.web; w.owner == o && slot == w.slot {
		w.queue(webFrame{Frame: w.down.Frame(wide), wide: wide})
	}
}

// queue adds f to the transmission's queue, dropping the oldest frame of a
// full one.
func (w *webTx) queue(f webFrame) {
	if len(w.q) == webQueueCap {
		copy(w.q, w.q[1:])
		w.q = w.q[:len(w.q)-1]
	}
	w.q = append(w.q, f)
	w.got = true
}

// webStop ends a browser transmission because the engine stops.
func (e *Engine) webStop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.webEndLocked(e.now(), WebEnded, WebWhyMode)
}

// webEndForLocked ends the browser transmission to in: in is no longer
// selected. Called with mu.
func (e *Engine) webEndForLocked(in *instance) {
	if in != nil && e.web.owner != nil && e.web.in == in {
		e.webEndLocked(e.now(), WebEnded, WebWhyMode)
	}
}

// webEndLocked ends the browser transmission, if any: the mode hears the end
// (when it got audio), the talker goes, and the owner is told state ("": the
// owner is gone). Called with mu.
func (e *Engine) webEndLocked(now time.Time, state, why string) {
	w := &e.web
	if w.owner == nil {
		return
	}
	o, slot, in, sent := w.owner, w.slot, w.in, w.sent
	e.webTalkerLocked(false, nil, now)
	*w = webTx{}
	if sent && in != nil {
		e.webEndTx(in)
	}
	if state != "" {
		webNotify(o, WebState{PTT: state, Slot: slot, Why: why})
	}
}

// stepWeb runs one 20 ms frame of the browser transmission: it ends it on a
// mode change, a retune or an unlink of the D-Star link it was keyed on
// (linkSessioner), a local station (rfActive, or an RF call on the hat), the
// transmit timeout or webDeadMan without audio, and otherwise sends one frame
// (silence when none is queued) to the mode, after the radio to network AGC
// (p.rxAGC of the mode's path, when the radio AGC is on). Nothing goes to the radio. It
// reports whether a browser transmits. Called with mu, from Step.
func (e *Engine) stepWeb(now time.Time, rfActive bool, p stepParams) bool {
	w := &e.web
	if w.owner == nil {
		return false
	}
	if w.keyAt.IsZero() {
		w.keyAt, w.lastAt = now, now
	}
	if w.got {
		w.lastAt, w.got = now, false
	}
	timeout := e.params.txTimeout
	rfm, _ := e.webHatSlotsLocked(w.in, w.slot)
	switch {
	case e.webTargetLocked(w.slot) != w.in:
		e.webEndLocked(now, WebEnded, WebWhyMode)
		return false
	case !webSessionLocked(w):
		// Retuned, unlinked or the link lost since the key-up (D-Star),
		// even before its first frame went out, and even when the link
		// came back: its buffered audio is for the old link.
		e.logf(now, "web push-to-talk: ended: %s was retuned or unlinked, or lost its link", w.in.name)
		e.webEndLocked(now, WebEnded, WebWhyMode)
		return false
	case rfActive || e.webHat.Load()&rfm != 0:
		e.logf(now, "web push-to-talk: ended: a local station is transmitting into the radio")
		e.webEndLocked(now, WebEnded, WebWhyRF)
		return false
	case now.Sub(w.keyAt) >= timeout:
		e.logf(now, "web push-to-talk: transmit timeout after %s", timeout)
		w.owner.locked = true
		e.webEndLocked(now, WebTimeout, "")
		return false
	case now.Sub(w.lastAt) >= webDeadMan:
		e.logf(now, "web push-to-talk: ended: no audio from the browser for %s", webDeadMan)
		e.webEndLocked(now, WebEnded, WebWhyOther)
		return false
	case webVocoderDown(w.in):
		// The mode ended the call itself (dv.Mode's encoder) rather than
		// send silence; the browser is told, and may key up again once the
		// vocoder answers.
		e.logf(now, "web push-to-talk: ended: the AMBE vocoder stopped answering")
		e.webEndLocked(now, WebEnded, WebWhyVocoder)
		return false
	}
	if r, ok := w.in.m.(txRefuser); ok && w.sent {
		if err := r.TxRefused(); err != nil {
			why := WebWhyVocoder
			switch {
			case errors.Is(err, vocoder.ErrPinned):
				why = WebWhyPinned
			case errors.Is(err, network.ErrSessionEnded):
				why = WebWhyMode // retuned or unlinked under it
			case errors.Is(err, network.ErrReceiveOnly):
				why = WebWhyRO // relinked receive-only under it
			}
			e.logf(now, "web push-to-talk: ended: %v", err)
			e.webEndLocked(now, WebEnded, why)
			return false
		}
	}
	if left := int((timeout - now.Sub(w.keyAt) + time.Second - 1) / time.Second); left != w.left {
		// Once a second: the countdown, and whether the mode is still linked.
		w.left = left
		st := w.in.m.Status()
		tgt := st.Target
		if _, per := perSlot(w.in); per && (w.slot == 1 || w.slot == 2) {
			tgt = slotTarget(st, w.slot)
		}
		if h, ok := w.in.m.(hangTargeter); ok && tgt == nil {
			tgt = h.HangTarget(w.slot) // keyed during the call hang: the tune is on its way
		}
		if tgt == nil {
			e.webEndLocked(now, WebEnded, WebWhyMode)
			return false
		}
		webNotify(w.owner, e.webTxStateLocked())
	}
	if !w.playing && len(w.q) >= webPrebuf {
		w.playing = true
	}
	var f webFrame // silence while the queue fills again
	sound := false
	switch {
	case w.playing && len(w.q) > 0:
		f, sound = w.q[0], true
		copy(w.q, w.q[1:])
		w.q = w.q[:len(w.q)-1]
	case w.playing:
		w.playing = false // ran dry: fill the prebuffer again
		fallthrough
	default:
		if !w.sent {
			return true // nothing sent yet: the call starts with audio
		}
	}
	if sound && p.radioAGC && !w.noLevel {
		// The same leveling as the radio's audio before the network: the AGC
		// to the target of the mode's path and codec.
		rx, _ := p.agcFor(e.levelPathOf(w.in.name), e.levelCodecOf(w.in.name))
		w.agc.Process(&f.Frame, rx)
		if f.wide != nil {
			w.wideAGC.ProcessWide(f.wide, rx)
		}
	}
	if !e.webSend(w, f) {
		// Retuned or unlinked since the keyup: the rest of the audio is
		// dropped with the transmission.
		e.logf(now, "web push-to-talk: ended: %s was retuned since the keyup", w.in.name)
		e.webEndLocked(now, WebEnded, WebWhyMode)
		return false
	}
	w.sent = true
	return true
}

// webVocoderDown reports whether in's AMBE vocoder stopped answering
// (vocoderDowner).
func webVocoderDown(in *instance) bool {
	v, ok := in.m.(vocoderDowner)
	return ok && v.VocoderDown()
}

// webCallsignLocked is who a browser transmission is shown as: the station.
// Called with mu.
func (e *Engine) webCallsignLocked() string {
	if c := e.cfg.Station.Callsign; c != "" {
		return c
	}
	return "Web"
}

// webTalkerLocked shows the browser transmission as a talker of its mode (Via
// mode.ViaWeb), as localTalker shows a local station, on an analog radio and
// on a hat alike; tgt is the target it is on. Called with mu.
func (e *Engine) webTalkerLocked(on bool, tgt *mode.Target, now time.Time) {
	w := &e.web
	if !on {
		if w.talk == "" {
			return
		}
		name := w.talk
		w.talk = ""
		t := mode.Talker{Callsign: e.webCallsignLocked(), Via: mode.ViaWeb, Slot: w.talkSlot, Since: now}
		ev := mode.Event{Kind: mode.EventTalkEnd, Mode: name, At: now, Talker: &t}
		e.heard.endSlot(name, w.heardKey, now)
		e.hub.publish(Event{Kind: EventMode, At: now, Mode: &ev})
		return
	}
	ts, hk := webSlots(w.in, w.slot)
	t := mode.Talker{Callsign: e.webCallsignLocked(), Via: mode.ViaWeb, Slot: ts, Since: now}
	if tgt != nil {
		t.Target = tgt.ID
	}
	w.talk, w.talkSlot, w.heardKey = w.in.name, ts, hk
	e.heard.startSlot(w.in.name, hk, t)
	ev := mode.Event{Kind: mode.EventTalkStart, Mode: w.in.name, At: now, Talker: &t}
	e.hub.publish(Event{Kind: EventMode, At: now, Mode: &ev})
}

// StepWeb steps the browser transmission alone, for an engine that is not Run
// (the demo node): its audio goes to the mode and the dead-man, the timeout and
// the mode checks apply. An engine that is Run steps it itself.
func (e *Engine) StepWeb(now time.Time) {
	e.webHatSnap()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stepWeb(now, false, e.stepParamsLocked())
}
