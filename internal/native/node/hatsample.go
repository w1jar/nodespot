package node

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Play sample and the guided Listen test on a DMR hat.
//
// Play sample sends the reference voice of the sound chip's Listen step
// (referenceClip: the operator's levelcheck.pcm, or the mode name clips) to
// the radio as a DMR call on the hat, encoded by the software AMBE vocoder.
// The clip is brought to the leveler's target loudness (P.56, dBov) before it
// is encoded, which is where the leveler brings a network call, and the hat's
// driver then lowers it by the Radio volume as it does every DMR call it
// transmits. So the sample sounds on the radio as a leveled call does. It
// goes out as an announcement (rf.Endpoint.Announce): it does not start while
// the slot has a call, and a network call that starts on the slot while it
// plays is held back from the radio (counted as busy).
//
// The guided test of a hat has the sound chip's steps: Set volume (on the
// page), Listen, Talk, Results, Summary, then Apply with Undo. Each Too quiet
// or Too loud answer in Listen moves the trial setting by hatTuneStepBig dB
// the first time and hatTuneStepSmall dB after, and the sample plays again at
// once (hatTuneNext has the rules). Talk and Results are the takes of
// hatouttune.go: the radio talks, the node measures what the hat received
// and works out the outgoing level. Apply saves mmdvm.levelerTargetDb,
// mmdvm.voiceLevelDb and mmdvm.outLevelDb in one config write, and Undo puts
// all three back.

// Codes of a Play sample blocker (TuneBlocker.Code), also used by the guided
// Listen test of a hat.
const (
	HatSampleNoHat   = "no-hat"  // no MMDVM hat in DMR mode
	HatSampleVocoder = "vocoder" // the software vocoder is missing
	HatSampleTX      = "tx"      // the hat does not transmit (see HatSampleTXMsg)
	HatSampleBusy    = "busy"    // the slot has a call, or the sample is playing
	HatSampleNoCall  = "no-call" // no DMR ID to call the radio on
	HatTuneLeveler   = "leveler" // the guided test: the leveler is off
)

// Messages of the blockers.
const (
	HatSampleNoHatMsg   = "Play sample needs an MMDVM hat in DMR mode."
	HatSampleVocoderMsg = "Needs the software vocoder."
	HatSampleBusyMsg    = "The slot is busy with a call. Try again when it is quiet."
	HatSamplePlayingMsg = "The sample is already playing."
	HatSampleNoCallMsg  = "Set the station's DMR ID, so the node can call your radio."
	HatTuneLevelerMsg   = "The test sets the auto-leveler's target loudness. Turn the leveler on first."
)

// Steps of the guided Listen test of a hat, in dB.
const (
	hatTuneStepBig   = 3
	hatTuneStepSmall = 1
)

// Edges of the guided Listen test of a hat (TuneStatus.RefEdge).
const (
	HatTuneLoudest  = "loudest"  // Too quiet at the top of the range
	HatTuneQuietest = "quietest" // Too loud at the bottom of the range
)

// hatSampleWait is how long a sample waits for its slot to be free.
const hatSampleWait = 3 * time.Second

// ErrHatSampleNone is the answer to Stop with no sample playing.
var ErrHatSampleNone = errors.New("no sample is playing")

// HatTuneSettings are the settings the guided test of a hat changes.
type HatTuneSettings struct {
	// LevelerTargetDb is mmdvm.levelerTargetDb (dBov), VoiceLevelDb
	// mmdvm.voiceLevelDb, the Radio volume (dB, 0 or less), and OutLevelDb
	// mmdvm.outLevelDb, the outgoing level (dB).
	LevelerTargetDb int     `json:"levelerTargetDb"`
	VoiceLevelDb    int     `json:"voiceLevelDb"`
	OutLevelDb      float64 `json:"outLevelDb"`
}

// hatSample is a sample on the air. Guarded by Engine.mu.
type hatSample struct {
	cancel context.CancelFunc
	tune   bool // played by the guided test
}

// hatTune is the hat part of a guided test (tuneSession.hat).
type hatTune struct {
	trial   HatTuneSettings // what Listen plays and Apply saves
	answers int             // Too quiet and Too loud answers
	comfort bool
	edge    string // HatTuneLoudest or HatTuneQuietest: the last answer could not move
	playErr string // why the last sample did not play
	prev    *HatTuneSettings
}

// hatSampleClip caches the encoded sample of one level.
type hatSampleClip struct {
	levelDb float64
	frames  [][]byte
}

// hatTuneNext is the trial setting after a Too quiet or Too loud answer in
// the guided Listen test of a hat. step is hatTuneStepBig for the first such
// answer (answers 0) and hatTuneStepSmall after.
//
//   - Too quiet raises the target loudness, to at most MaxLevelerTargetDb.
//     At the top, what is left of the step takes back a Radio volume cut.
//   - Too loud lowers the target loudness to DefaultLevelerTargetDb (-38), no
//     further: below that the Radio volume does the rest, to at most
//     MinVoiceLevelDb. A lower target set by hand is left as it is.
//
// moved is false when the setting is already at that end of the range.
func hatTuneNext(cur HatTuneSettings, verdict string, answers int) (next HatTuneSettings, moved bool) {
	step := hatTuneStepBig
	if answers > 0 {
		step = hatTuneStepSmall
	}
	next = cur
	switch verdict {
	case VerdictQuiet:
		up := min(step, max(MaxLevelerTargetDb-cur.LevelerTargetDb, 0))
		next.LevelerTargetDb += up
		next.VoiceLevelDb = min(cur.VoiceLevelDb+step-up, max(cur.VoiceLevelDb, 0))
	case VerdictLoud:
		down := min(step, max(cur.LevelerTargetDb-DefaultLevelerTargetDb, 0))
		next.LevelerTargetDb -= down
		next.VoiceLevelDb = max(cur.VoiceLevelDb-(step-down), min(cur.VoiceLevelDb, MinVoiceLevelDb))
	}
	return next, next != cur
}

// hatSampleBlockerLocked is why a sample cannot play, from what mu guards:
// the hat, the vocoder and transmit. The slot is checked by hatSampleBlocker.
// Called with mu.
func (e *Engine) hatSampleBlockerLocked() *TuneBlocker {
	if _, ok := e.o.RF.(announcer); !ok || e.hatLvl == nil || !e.dmrHat() {
		return &TuneBlocker{Code: HatSampleNoHat, Message: HatSampleNoHatMsg}
	}
	if e.hatLvl.vocMissing.Load() {
		return &TuneBlocker{Code: HatSampleVocoder, Message: HatSampleVocoderMsg}
	}
	mc := e.o.ModemConfig
	// No DMR ID is reported as such by the call check that follows.
	if !mc.Transmits() && mc.TXOff != TXOffDMRID {
		return &TuneBlocker{Code: HatSampleTX, Message: HatSampleTXMsg(mc.TXOff)}
	}
	return nil
}

// hatSampleCallLocked is the call a sample goes out as: the active mode's
// announcement call (hatCall), or with no mode a private call to the
// station's DMR ID on the default radio slot. Called with mu.
func (e *Engine) hatSampleCallLocked() (rf.Announcement, bool) {
	station, plan := e.cfg.Station.DMRID, e.cfg.DialPlan
	if a, ok := e.hatCallFor(e.active, station, plan, e.splitFor(e.cfg)); ok {
		return a, true
	}
	slots := e.o.RF.Slots()
	if station == 0 || len(slots) == 0 {
		return rf.Announcement{}, false
	}
	a := rf.Announcement{Slot: slots[len(slots)-1], Dst: station, Private: true, Src: plan.Code(mode.EchoTest)}
	for _, s := range slots {
		if s == mode.DefaultRadioSlot {
			a.Slot = s
		}
	}
	if a.Src == 0 {
		a.Src = station
	}
	return a, true
}

// hatSampleBlocker is why a sample cannot play now (nil when it can) and the
// call it would go out as. start also refuses while a sample plays. The RF
// endpoint's slots are read without mu.
func (e *Engine) hatSampleBlocker(start bool) (*TuneBlocker, rf.Announcement) {
	e.mu.Lock()
	b := e.hatSampleBlockerLocked()
	var a rf.Announcement
	ok := false
	if b == nil {
		a, ok = e.hatSampleCallLocked()
	}
	playing := e.hatPlay != nil
	e.mu.Unlock()
	switch {
	case b != nil:
		return b, a
	case start && playing:
		return &TuneBlocker{Code: HatSampleBusy, Message: HatSamplePlayingMsg}, a
	case !ok:
		return &TuneBlocker{Code: HatSampleNoCall, Message: HatSampleNoCallMsg}, a
	case e.hatSlotBusy(a.Slot):
		return &TuneBlocker{Code: HatSampleBusy, Message: HatSampleBusyMsg}, a
	}
	return nil, a
}

// hatSlotBusy reports whether slot has a call (an RF or network call, or one
// about to start). Called without mu.
func (e *Engine) hatSlotBusy(slot int) bool {
	rs, ok := e.o.RF.(rfStatuser)
	if !ok {
		return false
	}
	for _, s := range rs.Status() {
		if s.Slot == slot && (s.State == rf.StateRF || s.State == rf.StateNet || s.State == rf.StatePending) {
			return true
		}
	}
	return false
}

// HatSample plays the sample at the leveler's target loudness and the Radio
// volume as saved. It returns when the sample has started (or was refused);
// the error is the reason it cannot play.
func (e *Engine) HatSample() (*HatLevel, error) {
	e.mu.Lock()
	mc := e.cfg.Station.Radio.MMDVM.Resolved()
	e.mu.Unlock()
	err := e.hatSamplePlay(float64(mc.LevelerTargetDb), false)
	return e.HatLevelFull(), err
}

// HatSampleStop stops the sample.
func (e *Engine) HatSampleStop() (*HatLevel, error) {
	e.mu.Lock()
	p := e.hatPlay
	e.hatStopLocked(false)
	e.mu.Unlock()
	if p == nil {
		return e.HatLevelFull(), ErrHatSampleNone
	}
	return e.HatLevelFull(), nil
}

// hatStopLocked stops the sample on the air; onlyTune stops only the guided
// test's. Called with mu.
func (e *Engine) hatStopLocked(onlyTune bool) {
	if p := e.hatPlay; p != nil && (!onlyTune || p.tune) {
		p.cancel()
		e.hatPlay = nil
	}
}

// hatSamplePlay starts the sample, brought to levelDb (P.56, dBov) before it
// is encoded; tune marks the guided test's. It is encoded and sent in its own
// goroutine.
func (e *Engine) hatSamplePlay(levelDb float64, tune bool) error {
	b, a := e.hatSampleBlocker(true)
	if b != nil {
		return errors.New(b.Message)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	p := &hatSample{cancel: cancel, tune: tune}
	e.mu.Lock()
	if e.hatPlay != nil {
		e.mu.Unlock()
		cancel()
		return errors.New(HatSamplePlayingMsg)
	}
	e.hatPlay, e.hatSampleErr = p, ""
	e.mu.Unlock()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		err := e.hatSampleSend(ctx, a, levelDb)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.hatPlay == p {
			e.hatPlay = nil
		}
		if err != nil && ctx.Err() == nil {
			e.hatSampleErr = err.Error()
			if t := e.sx.tune; tune && t != nil && t.hat != nil {
				t.hat.playErr = err.Error()
			}
			e.log.Info("hat sample: not played: " + err.Error())
		}
	}()
	return nil
}

// hatSampleSend encodes the sample at levelDb (cached for the last level) and
// sends it as a, waiting up to hatSampleWait for the slot.
func (e *Engine) hatSampleSend(ctx context.Context, a rf.Announcement, levelDb float64) error {
	e.mu.Lock()
	c := e.hatClip
	e.mu.Unlock()
	if c == nil || c.levelDb != levelDb {
		frames, _, err := e.hatEncode(ctx, a.Slot, normalizeP56(referenceClip(), levelDb))
		if err != nil {
			if errors.Is(err, errVocoderSilent) {
				return err
			}
			return fmt.Errorf("the AMBE vocoder failed: %w", err)
		}
		c = &hatSampleClip{levelDb: levelDb, frames: frames}
		e.mu.Lock()
		e.hatClip = c
		e.mu.Unlock()
	}
	a.Frames = c.frames
	ann := e.o.RF.(announcer)
	deadline := time.Now().Add(hatSampleWait)
	for {
		if ctx.Err() != nil { // stopped while encoding
			return nil
		}
		err := ann.Announce(ctx, a)
		if !errors.Is(err, rf.ErrNoticeBusy) {
			if err == nil {
				e.log.Info("hat sample: sent", "slot", a.Slot, "dst", a.Dst, "private", a.Private, "levelDb", levelDb)
			}
			return err
		}
		if time.Now().After(deadline) {
			return errors.New(HatSampleBusyMsg)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// hatSampleState fills the sample part of the hat's state. Called without mu.
func (e *Engine) hatSampleState(h *HatLevel) {
	if h == nil {
		return
	}
	b, _ := e.hatSampleBlocker(false)
	e.mu.Lock()
	h.SamplePlaying = e.hatPlay != nil
	h.SampleError = e.hatSampleErr
	e.mu.Unlock()
	h.SampleBlocker = b
}

// ---- The guided Listen test of a hat ----

// hatTuneBlockerLocked is why the guided test cannot start on a hat. Called
// with mu.
func (e *Engine) hatTuneBlockerLocked() *TuneBlocker {
	if b := e.hatSampleBlockerLocked(); b != nil {
		if b.Code == HatSampleNoHat {
			// A YSF, NXDN or P25 hat: the sample is a DMR call.
			if e.hatLvl.p25 { // it has no radio level check to point to
				return &TuneBlocker{Code: "hat", Message: HatTuneP25Message}
			}
			return &TuneBlocker{Code: "hat", Message: HatTuneMessage}
		}
		return b
	}
	if !e.hatLvl.levelerActiveLocked() {
		return &TuneBlocker{Code: HatTuneLeveler, Message: HatTuneLevelerMsg}
	}
	return nil
}

// hatSavedLocked is the hat's settings as saved. Called with mu.
func (e *Engine) hatSavedLocked() HatTuneSettings {
	mc := e.cfg.Station.Radio.MMDVM.Resolved()
	return HatTuneSettings{LevelerTargetDb: mc.LevelerTargetDb, VoiceLevelDb: mc.VoiceLevelDb, OutLevelDb: mc.OutLevelDb}
}

// hatTrialLevelLocked is the level the sample is encoded at for the trial: the
// trial target, plus the trial Radio volume minus the saved one (the driver
// applies the saved one to every call it sends). Called with mu.
func (e *Engine) hatTrialLevelLocked(h *hatTune) float64 {
	return float64(h.trial.LevelerTargetDb + h.trial.VoiceLevelDb - e.hatSavedLocked().VoiceLevelDb)
}

// hatTuneStatusLocked fills the hat part of st. Called with mu.
func (e *Engine) hatTuneStatusLocked(t *tuneSession, st *TuneStatus) {
	h := t.hat
	st.Hat = true
	st.Takes, st.TakesNeeded, st.MinSpeechSec = []TuneTake{}, HatOutTakesMin, HatMinSpeech.Seconds()
	st.RefAGC = true
	st.RefAnswers, st.RefComfort, st.RefEdge = h.answers, h.comfort, h.edge
	st.RefStepDb = hatTuneStepBig
	if h.answers > 0 {
		st.RefStepDb = hatTuneStepSmall
	}
	st.PlayError = h.playErr
	if p := e.hatPlay; p != nil && p.tune {
		st.Playing, st.Playback = CodecAMBE, "reference"
	}
	if o := e.hatOut; o != nil && (t.state == TuneTaking || t.state == TuneResults || t.state == TuneSummary) {
		o.mu.Lock()
		ot := o.status()
		o.mu.Unlock()
		st.Parrot, st.Notice = ot.Parrot, ot.Notice
		st.TakesNeeded = ot.Needed
		st.Take = min(ot.Usable+1, ot.Needed)
		for i, k := range ot.Takes {
			st.Takes = append(st.Takes, TuneTake{N: i + 1, Usable: k.OK, Message: k.Message, P56Db: k.LevelDb, SpeechSec: k.SpeechSec})
		}
		st.HatOut = ot.Result
	}
	cur := e.hatSavedLocked()
	switch t.state {
	case TuneReference, TuneTaking, TuneResults, TuneSummary:
		trial := h.trial
		st.HatCurrent, st.HatSuggested = &cur, &trial
	case TuneApplied:
		st.HatCurrent, st.HatPrevious, st.Undone = &cur, h.prev, t.undone
	}
}

// hatTuneStep does one thing in the guided test of a hat: reference (play the
// sample), stop, answer, next (Listen to Talk, Results to the summary) or
// redo (talk again, from the results or the summary). An answer that moves
// the setting plays the sample again.
func (e *Engine) hatTuneStep(a TuneAction) (TuneStatus, error) {
	e.mu.Lock()
	t := e.sx.tune
	if t == nil || t.hat == nil {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, ErrTuneNone
	}
	h := t.hat
	t.lastAct = e.now()
	fail := func(err error) (TuneStatus, error) {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, err
	}
	play, talk := false, false
	switch a.Action {
	case TuneActStop:
		e.hatStopLocked(true)
	case TuneActReference:
		if t.state != TuneReference {
			return fail(ErrTuneStep)
		}
		e.hatStopLocked(true)
		play = true
	case TuneActAnswer:
		if t.state != TuneReference {
			return fail(ErrTuneStep)
		}
		switch a.Verdict {
		case VerdictComfortable:
			h.comfort, h.edge = true, ""
		case VerdictQuiet, VerdictLoud:
			next, moved := hatTuneNext(h.trial, a.Verdict, h.answers)
			h.answers++
			h.comfort = false
			h.edge = ""
			if moved {
				h.trial = next
				e.hatStopLocked(true)
				play = true
			} else if a.Verdict == VerdictQuiet {
				h.edge = HatTuneLoudest
			} else {
				h.edge = HatTuneQuietest
			}
		default:
			return fail(fmt.Errorf("the answer must be %s, %s or %s", VerdictComfortable, VerdictQuiet, VerdictLoud))
		}
	case TuneActNext:
		switch t.state {
		case TuneReference:
			e.hatStopLocked(true)
			t.state = TuneTaking
			talk = true
		case TuneResults:
			t.state = TuneSummary
		default:
			return fail(ErrTuneStep)
		}
	case TuneActRedo:
		if t.state != TuneResults && t.state != TuneSummary {
			return fail(ErrTuneStep)
		}
		h.trial.OutLevelDb = e.hatSavedLocked().OutLevelDb
		t.state = TuneTaking
		talk = true
	case TuneActPlay:
		return fail(ErrTuneStep)
	default:
		return fail(fmt.Errorf("unknown action %q", a.Action))
	}
	level := e.hatTrialLevelLocked(h)
	if play {
		h.playErr = ""
	}
	e.mu.Unlock()
	if talk {
		e.hatTalkStart()
	}
	if play {
		if err := e.hatSamplePlay(level, true); err != nil {
			e.mu.Lock()
			if e.sx.tune == t {
				h.playErr = err.Error()
			}
			e.mu.Unlock()
			if a.Action == TuneActReference {
				return e.TuneStatus(), err
			}
			// The answer counted; the status says why the sample did not play.
		}
	}
	return e.TuneStatus(), nil
}

// hatTuneApplyLocked saves the trial setting and keeps the old one for Undo.
// Called with opMu and mu; it returns with mu released.
func (e *Engine) hatTuneApplyLocked(t *tuneSession) (TuneStatus, error) {
	if t.state != TuneSummary {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, ErrTuneStep
	}
	prev, sug := e.hatSavedLocked(), t.hat.trial
	c := e.cfg.Clone()
	e.mu.Unlock()
	if err := e.hatTuneSave(c, sug); err != nil {
		return e.TuneStatus(), err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.tune == t {
		e.hatStopLocked(true)
		t.state, t.hat.prev, t.undone = TuneApplied, &prev, false
	}
	return e.tuneStatusLocked(), nil
}

// hatTuneUndoLocked puts back what Apply replaced. Called with opMu and mu;
// it returns with mu released.
func (e *Engine) hatTuneUndoLocked(t *tuneSession) (TuneStatus, error) {
	if t.state != TuneApplied || t.hat.prev == nil || t.undone {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, ErrTuneNoUndo
	}
	prev := *t.hat.prev
	c := e.cfg.Clone()
	e.mu.Unlock()
	if err := e.hatTuneSave(c, prev); err != nil {
		return e.TuneStatus(), err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.tune == t {
		t.undone = true
	}
	return e.tuneStatusLocked(), nil
}

// hatTuneSave writes s into c and commits it; all apply live. Called with opMu.
func (e *Engine) hatTuneSave(c *Config, s HatTuneSettings) error {
	r := &c.Station.Radio
	if r.MMDVM == nil {
		r.MMDVM = &MMDVMConfig{}
	}
	target := s.LevelerTargetDb
	r.MMDVM.LevelerTargetDb = &target
	r.MMDVM.OutLevelDb = nil // the default is left out
	if s.OutLevelDb != 0 {
		o := s.OutLevelDb
		r.MMDVM.OutLevelDb = &o
	}
	r.MMDVM.VoiceLevelDb = nil
	if s.VoiceLevelDb != 0 {
		v := s.VoiceLevelDb
		r.MMDVM.VoiceLevelDb = &v
	}
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	return e.commit(c, false)
}

// hatTuneStartLocked starts the guided test of a hat, at Listen. Called with mu.
func (e *Engine) hatTuneStartLocked() {
	e.sx.tune = &tuneSession{state: TuneReference, lastAct: e.now(), hat: &hatTune{trial: e.hatSavedLocked()}}
}

// hatTalkStart starts the takes of Talk (or starts them again): the node goes
// to the Parrot. Called without mu or opMu.
func (e *Engine) hatTalkStart() {
	if _, err := e.HatOutStart(e.ctx); err != nil {
		e.log.Warn("guided test: the takes did not start: " + err.Error())
	}
}

// hatTalkEnd ends the takes and puts the previous mode back. Called without
// mu or opMu.
func (e *Engine) hatTalkEnd() {
	if e.hatOut == nil {
		return
	}
	if _, err := e.HatOutEnd(e.ctx); err != nil {
		e.log.Warn("guided test: the previous mode did not come back: " + err.Error())
	}
}

// hatTuneTaken is called after the takes counted one: a take is activity, and
// the takes that came to a result move the test from Talk to Results with
// the outgoing level they suggest. Called without mu.
func (e *Engine) hatTuneTaken() {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.sx.tune
	if t == nil || t.hat == nil || t.state != TuneTaking || e.hatOut == nil {
		return
	}
	t.lastAct = e.now()
	e.hatOut.mu.Lock()
	r := e.hatOut.result
	e.hatOut.mu.Unlock()
	if r != nil {
		t.state = TuneResults
		t.hat.trial.OutLevelDb = r.SuggestDb
	}
}

// HatSampleTXMsg says why the hat cannot send the sample: what is missing from
// the settings (reason is MMDVMSettings.TXOff).
func HatSampleTXMsg(reason string) string {
	why := "The hat does not transmit."
	switch reason {
	case TXOffHold:
		why = TXHoldNote
	case TXOffPower0:
		why = "RF power is 0 (Settings > Radio), so the hat listens only."
	case TXOffCallsign:
		why = "The station callsign is not set."
	case TXOffDMRID:
		why = "The station DMR ID is not set."
	case TXOffNoFreq:
		why = "The receive and transmit frequencies are not set (Settings > Radio)."
	}
	return "The node cannot send the sample to your radio. " + why
}
