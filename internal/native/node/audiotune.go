package node

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

// The guided audio test (Settings > Audio Tuning > Guided test).
//
// The steps are: set the volume (on the page), Listen (a reference clip as
// the network sounds on your radio; one answer covers all the clips and
// moves the single level, which sets the suggestion for
// txLevelDb), Talk, Results, Summary. In Talk the operator talks into the
// node's radio. Each take is the conditioned audio at the point just before
// the static receive gain (after the PL filter and de-emphasis), at most 15 s
// of it, and is judged on its P.56 active speech level: it is usable with at
// least 2 s of speech, no clipping and enough level for the radio AGC. Two
// usable takes are needed, and the test goes on with their average (the
// radio AGC levels the rest). When the two differ by more than 6 dB the
// status says offMic, so the page can suggest one was off the microphone, but
// the test is not held up.
//
// The averaged take is then run down every path the node sends audio on, one
// per codec: the static receive gain, a fresh radio AGC with that path's
// parameters, the codec. The codec's change of level is the trim that
// brings what the network gets to the path's target (see Advanced.LevelTrimDB).
// The operator can hear the take as it would be sent, at the network to radio
// level chosen in Listen. Nothing is saved until Apply, which writes the
// suggestions in one config save and keeps the old values for Undo.
//
// While a test runs the radio's audio is not passed to the mode only while a
// take is waited for or recorded and while the test plays audio on the radio;
// an abandoned test is ended after tuneIdleLimit.
const (
	tuneMinSpeech   = 2 * time.Second
	tuneMaxFrames   = int(15 * time.Second / audio.FrameDuration)
	tuneTakesNeeded = 2   // usable takes the test needs
	tuneOffMicDb    = 6.0 // takes further apart than this: one may have been off the microphone
	tuneMaxAttempts = 8
	tuneIdleLimit   = 5 * time.Minute
	tuneClipFrames  = 3 // samples at the clip level that count as clipped
	// tuneRefDb is the P.56 level (dBov) the reference clip is normalized to.
	tuneRefDb     = -26.0
	tuneRefGap    = 300 * time.Millisecond
	tuneGrace     = 3 * time.Second
	tuneStepBig   = 3.0
	tuneStepSmall = 1.5
	// tuneVocoderMaxFailed is how many frames the software AMBE vocoder may
	// fail before a path counts as not measurable.
	tuneVocoderMaxFailed = 3
	tuneMeasureTimeout   = 2 * time.Minute
)

// Guided test states.
const (
	TuneIdle      = "idle"
	TuneReference = "reference" // Listen: the network on your radio (the first step)
	TuneTaking    = "taking"    // Talk: waiting for a take, or recording one
	TuneMeasuring = "measuring" // running the takes down each path
	TuneResults   = "results"   // the table; hear yourself
	TuneSummary   = "summary"   // review; apply
	TuneApplied   = "applied"
	TuneAborted   = "aborted" // stopped by the node (Reason says why)
	TuneFailed    = "failed"  // no usable result (Reason says why)
)

// Reasons a take is not usable (TuneTake.Reason).
const (
	TakeShort   = "short"
	TakeClipped = "clipped"
	TakeQuiet   = "quiet"
)

// Actions of TuneStep.
const (
	TuneActPlay      = "play"      // hear yourself through Codec
	TuneActStop      = "stop"      // stop what plays
	TuneActNext      = "next"      // go on to the next step
	TuneActRedo      = "redo"      // talk again (the Listen answers are kept)
	TuneActReference = "reference" // play the reference clip through Codec
	TuneActAnswer    = "answer"    // Verdict: comfortable, quiet or loud
	TuneActUndo      = "undo"      // restore what Apply replaced
)

// Verdicts of the reference clip.
const (
	VerdictComfortable = "comfortable"
	VerdictQuiet       = "quiet"
	VerdictLoud        = "loud"
)

// Errors of the guided test.
var (
	ErrTuneBusy         = errors.New("a guided test is already running")
	ErrTuneNone         = errors.New("no guided test is running")
	ErrTuneStep         = errors.New("that is not possible at this step of the test")
	ErrTuneReceiving    = errors.New("the radio is receiving a signal: try again when the channel is clear")
	ErrTuneTransmitting = errors.New("the node is transmitting: try again when it is quiet")
	ErrTuneNoCodec      = errors.New("that path was not measured")
	ErrTuneNoUndo       = errors.New("there is nothing to undo")
)

// TuneBlocker says why a guided test cannot start now.
type TuneBlocker struct {
	// Code: "no-radio", "no-mode", "linked" or "busy". The page offers to
	// switch to the Parrot for the last three.
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TuneTake is one take.
type TuneTake struct {
	N      int  `json:"n"`
	Usable bool `json:"usable"`
	// Reason is why it is not usable: short, clipped or quiet.
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
	// P56Db and PeakDb are the level into the node (after the static
	// receive gain): the P.56 active speech level (dBov) and the loudest
	// sample (dBFS). SpeechSec is the active speech.
	P56Db     float64 `json:"p56Db"`
	PeakDb    float64 `json:"peakDb"`
	SpeechSec float64 `json:"speechSec"`
}

// TuneRow is the result for one codec: the paths of the modes that use it.
type TuneRow struct {
	Codec string    `json:"codec"`
	Modes []string  `json:"modes"` // titles
	Path  LevelPath `json:"path"`
	// Available is false when the path could not be measured (Note says why).
	Available bool   `json:"available"`
	Note      string `json:"note,omitempty"`
	// AGC: the radio AGC is on for this path, so the trim can work.
	AGC bool `json:"agc"`
	// TargetDb is the P.56 level (dBov) the path aims at; SentDb and
	// SentPeakDb the level after the AGC and the codec; DiffDb is SentDb
	// minus TargetDb. CodecShiftDb is the codec's change of the P.56 level.
	TargetDb     float64 `json:"targetDb"`
	SentDb       float64 `json:"sentDb"`
	SentPeakDb   float64 `json:"sentPeakDb"`
	DiffDb       float64 `json:"diffDb"`
	CodecShiftDb float64 `json:"codecShiftDb"`
	// TrimDb is the correction suggested for the codec, ExpectedDb the
	// level it should give.
	TrimDb     float64 `json:"trimDb"`
	ExpectedDb float64 `json:"expectedDb"`

	sent []audio.Frame // what goes to the network, for Play
}

// TuneSettings are the settings the test changes.
type TuneSettings struct {
	RxLevelDb     float64            `json:"rxLevelDb"`
	TxLevelDb     float64            `json:"txLevelDb"`
	LevelTrimDb   map[string]float64 `json:"levelTrimDb,omitempty"`
	RxAgcTargetDb float64            `json:"rxAgcTargetDb"` // 0: not set
	TxAgcTargetDb float64            `json:"txAgcTargetDb"`
	// LevelTunedAt is when the test applied the levels (RFC 3339), "" if never.
	LevelTunedAt string `json:"levelTunedAt,omitempty"`
}

// TuneStatus is the state of the guided test.
type TuneStatus struct {
	State string `json:"state"`
	// Reason is why the test was aborted or failed.
	Reason  string       `json:"reason,omitempty"`
	Blocker *TuneBlocker `json:"blocker,omitempty"` // when it cannot start
	// Take is the number of the usable take being waited for or recorded
	// (1 to TakesNeeded). SpeechSec is the active speech heard so far in the
	// take being recorded and MinSpeechSec what a take needs.
	Take         int     `json:"take"`
	TakesNeeded  int     `json:"takesNeeded"`
	Recording    bool    `json:"recording"`
	SpeechSec    float64 `json:"speechSec"`
	MinSpeechSec float64 `json:"minSpeechSec"`
	// Takes are the takes so far, usable or not (with the reason).
	Takes []TuneTake `json:"takes"`
	// OffMic says the two takes were more than 6 dB (SpreadDb) apart, so one
	// may have been off the microphone. The test goes on with their average.
	OffMic   bool    `json:"offMic,omitempty"`
	SpreadDb float64 `json:"spreadDb,omitempty"`
	// InDb and InPeakDb: the average of the takes, into the node.
	InDb     float64   `json:"inDb"`
	InPeakDb float64   `json:"inPeakDb"`
	Rows     []TuneRow `json:"rows,omitempty"`
	// Playing is the codec of what plays on the radio now, Playback what
	// it is: "hear" (the take as sent) or "reference".
	Playing  string `json:"playing,omitempty"`
	Playback string `json:"playback,omitempty"`
	// Reference (Listen): the network on your radio. RefAGC is false when the
	// level to the radio is not automatic, so the step is skipped. RefPaths
	// are the paths the clip can be played through.
	RefAGC     bool       `json:"refAgc"`
	RefPaths   []TunePath `json:"refPaths,omitempty"`
	RefAnswers int        `json:"refAnswers"`
	RefComfort bool       `json:"refComfortable"`
	RefStepDb  float64    `json:"refNextStepDb"`
	// Current and Suggested settings, and what Apply will clear.
	Current          *TuneSettings `json:"current,omitempty"`
	Suggested        *TuneSettings `json:"suggested,omitempty"`
	ClearsRxOverride bool          `json:"clearsRxOverride,omitempty"`
	ClearsTxOverride bool          `json:"clearsTxOverride,omitempty"`
	// Previous: the settings Apply replaced, for Undo.
	Previous *TuneSettings `json:"previous,omitempty"`
	Undone   bool          `json:"undone,omitempty"`
	// Hat says the test is the guided test of an MMDVM hat: the same steps,
	// with HatCurrent, HatSuggested and HatPrevious in place of Current,
	// Suggested and Previous, and HatOut (from Results on) in place of Rows.
	// Its takes are the radio's calls measured by the hat. RefEdge is
	// HatTuneLoudest or HatTuneQuietest when the last answer could not move
	// the setting, and PlayError why the last sample did not play. Parrot is
	// set while the node is on the Parrot for Talk, and Notice says what the
	// person should know about it.
	Hat          bool              `json:"hat,omitempty"`
	RefEdge      string            `json:"refEdge,omitempty"`
	PlayError    string            `json:"playError,omitempty"`
	HatCurrent   *HatTuneSettings  `json:"hatCurrent,omitempty"`
	HatSuggested *HatTuneSettings  `json:"hatSuggested,omitempty"`
	HatPrevious  *HatTuneSettings  `json:"hatPrevious,omitempty"`
	HatOut       *HatOutResultInfo `json:"hatOut,omitempty"`
	Parrot       bool              `json:"parrot,omitempty"`
	Notice       string            `json:"notice,omitempty"`
}

// TunePath is a codec the reference clip can be played through, with the
// modes that use it.
type TunePath struct {
	Codec string   `json:"codec"`
	Modes []string `json:"modes"` // titles
}

// TuneAction is one request of TuneStep.
type TuneAction struct {
	Action  string `json:"action"`
	Codec   string `json:"codec,omitempty"`
	Verdict string `json:"verdict,omitempty"`
}

// tuneSession is a guided test in progress. Guarded by Engine.mu.
type tuneSession struct {
	state    string
	reason   string
	lastAct  time.Time
	takes    []TuneTake
	frames   [][]audio.Frame // the usable takes' audio, parallel to takes
	cur      []audio.Frame
	curClip  int
	skipRF   bool          // the take ended at the limit: ignore the rest of the transmission
	combined []audio.Frame // the usable takes at their average level, one after the other
	offMic   bool
	spreadDb float64
	rows     []TuneRow
	inDb     float64
	inPeak   float64
	playing  string
	playback string

	sugTx      float64
	refAnswers int
	refComfort bool
	refCoded   map[string][]audio.Frame // reference clip after each codec, before the radio chain
	refBase    []audio.Frame

	prev    *TuneSettings
	undone  bool
	measure context.CancelFunc
	hat     *hatTune // the guided Listen test of a hat, nil on a sound chip
}

// tuneCodecs are the codec rows in order, with the modes that use each.
type tuneCodec struct {
	codec string
	modes []string
}

var tuneCodecs = []tuneCodec{
	{CodecAMBE, []string{mode.BM, mode.DMR, mode.TGIF, mode.YSF, mode.NXDN}},
	{CodecIMBE, []string{mode.P25}},
	{CodecCodec2, []string{mode.M17}},
	{CodecGSM, []string{mode.EchoLink}},
	{CodecULaw, []string{mode.AllStar}},
}

func tuneModeTitles(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = n
		if sp, ok := mode.Lookup(n); ok && sp.Title != "" {
			out[i] = sp.Title
		}
	}
	return out
}

func roundHalf(v float64) float64 { return math.Round(v*2) / 2 }

// ---- Pure logic ----

// peakDbOf is the loudest sample of frames, dBFS (FloorDb when silent).
func peakDbOf(frames []audio.Frame) float64 {
	var pk int32
	for i := range frames {
		for _, s := range frames[i] {
			v := int32(s)
			if v < 0 {
				v = -v
			}
			pk = max(pk, v)
		}
	}
	if pk == 0 {
		return audio.FloorDb
	}
	return math.Max(20*math.Log10(float64(pk)/32768), audio.FloorDb)
}

// clipCount counts the samples of f at the clip level.
func clipCount(f *audio.Frame) int {
	n := 0
	for _, s := range f {
		if s >= audio.RxClipSample || s <= -audio.RxClipSample {
			n++
		}
	}
	return n
}

// judgeTake judges one take: frames are the audio before the static receive
// gain (gainDb, which is added to the levels reported), clipped the number
// of raw samples at the clip level, quietBelow the P.56 level (dBov, after
// the gain) under which the take is too quiet.
func judgeTake(n int, frames []audio.Frame, clipped int, gainDb, quietBelow float64) TuneTake {
	t := TuneTake{N: n, P56Db: audio.FloorDb, PeakDb: audio.FloorDb}
	lvl, act, ok := audio.P56Of(frames)
	t.SpeechSec = act * float64(len(frames)) * audio.FrameDuration.Seconds()
	if ok {
		t.P56Db = lvl + gainDb
		t.PeakDb = peakDbOf(frames) + gainDb
	}
	switch {
	case !ok || t.SpeechSec < tuneMinSpeech.Seconds():
		t.Reason = TakeShort
		t.Message = fmt.Sprintf("Too short: I heard %.1f seconds of speech and need %.0f.", t.SpeechSec, tuneMinSpeech.Seconds())
	case clipped >= tuneClipFrames:
		t.Reason = TakeClipped
		t.Message = "Too loud: the sound was distorted. Turn your handheld's volume down a little."
	case t.P56Db < quietBelow:
		t.Reason = TakeQuiet
		t.Message = "Too quiet. Turn your handheld's volume up a little."
	default:
		t.Usable = true
		t.Message = fmt.Sprintf("Good: %.1f seconds of speech.", t.SpeechSec)
	}
	return t
}

// combineTakes puts the takes' audio one after the other, each brought to
// the average of their levels (levels are the P.56 levels, dBov, after the
// static receive gain, parallel to takes). It returns the audio and the
// average level.
func combineTakes(takes [][]audio.Frame, levels []float64) ([]audio.Frame, float64) {
	if len(takes) == 0 || len(takes) != len(levels) {
		return nil, audio.FloorDb
	}
	var sum float64
	for _, l := range levels {
		sum += l
	}
	avg := sum / float64(len(levels))
	gap := make([]audio.Frame, int(tuneRefGap/audio.FrameDuration))
	var out []audio.Frame
	for i, tk := range takes {
		if i > 0 {
			out = append(out, gap...)
		}
		for _, f := range tk {
			audio.ApplyGain(&f, avg-levels[i])
			out = append(out, f)
		}
	}
	return out, avg
}

// takeSpread is how far apart the levels of the takes are, dB.
func takeSpread(levels []float64) float64 {
	if len(levels) < 2 {
		return 0
	}
	lo, hi := slices.Min(levels), slices.Max(levels)
	return hi - lo
}

// tuneMeasureCfg is what measuring a path needs.
type tuneMeasureCfg struct {
	Adv    Advanced
	AMBE   vocoder.AMBE
	Titles func([]string) []string
}

// measureRows runs take (before the static receive gain) down every codec
// path. The measure uses the settings Apply will leave: no target set on the
// Audio tab and no trim.
func measureRows(ctx context.Context, take []audio.Frame, c tuneMeasureCfg) []TuneRow {
	adv := c.Adv
	adv.RxAGCTarget, adv.TxAGCTarget, adv.LevelTrimDB = 0, 0, nil
	titles := c.Titles
	if titles == nil {
		titles = tuneModeTitles
	}
	var rows []TuneRow
	for _, tc := range tuneCodecs {
		path := PathFor("", "")
		switch tc.codec {
		case CodecAMBE, CodecIMBE, CodecCodec2:
			path = PathVocoder
		case CodecGSM:
			path = PathEchoLink
		}
		r := TuneRow{Codec: tc.codec, Modes: titles(tc.modes), Path: path, TargetDb: adv.P56Target(path)}
		rx, _, _, agcOn := adv.AGCFor(path, tc.codec)
		r.AGC = agcOn
		pre := slices.Clone(take)
		agc := audio.NewAGC()
		for i := range pre {
			audio.ApplyGain(&pre[i], adv.RxGainDB)
			if agcOn {
				agc.Process(&pre[i], rx)
			}
		}
		beforeDb, _, okBefore := audio.P56Of(pre)
		coded, failed := echotest.CodeFramesLimit(ctx, tc.codec, c.AMBE, pre, tuneVocoderMaxFailed)
		switch {
		case !okBefore:
			r.Note = "There was no speech to measure."
		case len(coded) < len(pre) || failed > tuneVocoderMaxFailed:
			r.Note = "Not available: the software AMBE vocoder is not answering."
		}
		if r.Note != "" {
			rows = append(rows, r)
			continue
		}
		afterDb, _, okAfter := audio.P56Of(coded)
		if !okAfter {
			r.Note = "The codec returned no speech."
			rows = append(rows, r)
			continue
		}
		r.Available = true
		r.sent = coded
		r.SentDb, r.SentPeakDb = afterDb, peakDbOf(coded)
		r.DiffDb = r.SentDb - r.TargetDb
		r.CodecShiftDb = afterDb - beforeDb
		if agcOn {
			r.TrimDb = math.Min(math.Max(roundHalf(-r.CodecShiftDb), -MaxTrimDb), MaxTrimDb)
		} else {
			r.Note = "The radio AGC is off for this path, so no correction can be made."
		}
		r.ExpectedDb = r.SentDb + r.TrimDb
		rows = append(rows, r)
	}
	return rows
}

// referenceClip is the level check clip: the operator's own file, or the
// mode name clips one after the other with short gaps, normalized to
// tuneRefDb (P.56).
func referenceClip() []audio.Frame {
	clip := prompts.LevelCheck()
	if len(clip) == 0 {
		gap := make([]audio.Frame, int(tuneRefGap/audio.FrameDuration))
		for _, tc := range tuneCodecs {
			for _, m := range tc.modes {
				if fr := prompts.Frames(m); len(fr) > 0 {
					clip = append(clip, fr...)
					clip = append(clip, gap...)
				}
			}
		}
		if fr := prompts.Frames(mode.EchoTest); len(fr) > 0 {
			clip = append(clip, fr...)
		}
	}
	return normalizeP56(clip, tuneRefDb)
}

// normalizeP56 returns frames scaled to a P.56 level of db (unchanged when
// there is no speech in them).
func normalizeP56(frames []audio.Frame, db float64) []audio.Frame {
	out := slices.Clone(frames)
	lvl, _, ok := audio.P56Of(out)
	if !ok {
		return out
	}
	for i := range out {
		audio.ApplyGain(&out[i], db-lvl)
	}
	return out
}

// suggestTx is the txLevelDb after a verdict on the reference: 3 dB the
// first time, 1.5 after, limited to the range of the setting.
func suggestTx(cur float64, verdict string, answers int) float64 {
	step := tuneStepBig
	if answers > 0 {
		step = tuneStepSmall
	}
	switch verdict {
	case VerdictQuiet:
		cur += step
	case VerdictLoud:
		cur -= step
	}
	return math.Min(math.Max(cur, -MaxLevelOffsetDb), MaxLevelOffsetDb)
}

// chainSource plays frames the way the network's audio goes to the radio:
// the transmit gain, the software pre-emphasis when audio is flat, the
// network to radio AGC.
type chainSource struct {
	src    []audio.Frame
	i      int
	gainDb float64
	pre    *audio.Emphasis // nil: none
	agc    *audio.AGC      // nil: none
	p      audio.AGCParams
}

func (c *chainSource) Next(f *audio.Frame) bool {
	if c.i >= len(c.src) {
		*f = audio.Frame{}
		return false
	}
	*f = c.src[c.i]
	c.i++
	audio.ApplyGain(f, c.gainDb)
	if c.pre != nil {
		c.pre.Process(f)
	}
	if c.agc != nil {
		c.agc.Process(f, c.p)
	}
	return true
}

// ---- Engine ----

func (e *Engine) tuneSettingsLocked() TuneSettings {
	a := e.cfg.Station.Advanced
	return TuneSettings{
		RxLevelDb: a.RxLevelDB, TxLevelDb: a.TxLevelDB,
		LevelTrimDb:   maps.Clone(a.LevelTrimDB),
		RxAgcTargetDb: a.RxAGCTarget, TxAgcTargetDb: a.TxAGCTarget,
		LevelTunedAt: a.LevelTunedAt,
	}
}

// tuneBlockerLocked says why a test cannot run now, nil when it can. Called
// with mu.
func (e *Engine) tuneBlockerLocked(start bool) *TuneBlocker {
	if e.hatLvl != nil {
		return e.hatTuneBlockerLocked()
	}
	if e.o.RadioAbsent {
		return &TuneBlocker{Code: "no-radio", Message: "No radio is connected, so there is nothing to test."}
	}
	in := e.active
	if in == nil {
		return &TuneBlocker{Code: "no-mode", Message: "No mode is selected. The test needs the Parrot, which plays back what you say, so no live link hears you."}
	}
	st := in.m.Status()
	if in.name != mode.EchoTest && (st.Target != nil || st.State == mode.StateConnected || st.State == mode.StateConnecting) {
		where := st.Title
		if where == "" {
			where = in.name
		}
		if st.Target != nil {
			name := st.Target.Name
			if name == "" {
				name = st.Target.ID
			}
			where += " " + name
		}
		return &TuneBlocker{Code: "linked", Message: fmt.Sprintf("The node is linked to %s. The test would be heard there, so switch to the Parrot first.", where)}
	}
	if start && (in.m.Talking() || len(in.m.Recv()) > 0) {
		return &TuneBlocker{Code: "busy", Message: "The active mode is talking right now. Try again when it is quiet."}
	}
	return nil
}

// TuneStatus returns the state of the guided test.
func (e *Engine) TuneStatus() TuneStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tuneStatusLocked()
}

func (e *Engine) tuneStatusLocked() TuneStatus {
	t := e.sx.tune
	st := TuneStatus{State: TuneIdle, TakesNeeded: tuneTakesNeeded, MinSpeechSec: tuneMinSpeech.Seconds(), Takes: []TuneTake{}}
	if t == nil {
		st.Blocker = e.tuneBlockerLocked(true)
		return st
	}
	st.State, st.Reason = t.state, t.reason
	if t.hat != nil {
		e.hatTuneStatusLocked(t, &st)
		return st
	}
	st.Takes = slices.Clone(t.takes)
	st.Take = min(usableTakes(t.takes)+1, tuneTakesNeeded)
	st.Recording = t.state == TuneTaking && len(t.cur) > 0 && !t.skipRF
	if st.Recording {
		if _, act, ok := audio.P56Of(t.cur); ok {
			st.SpeechSec = act * float64(len(t.cur)) * audio.FrameDuration.Seconds()
		}
	}
	st.Playing, st.Playback = "", ""
	if e.sx.tp != nil {
		st.Playing, st.Playback = t.playing, t.playback
	}
	if t.combined != nil {
		st.OffMic, st.SpreadDb = t.offMic, t.spreadDb
		st.InDb, st.InPeakDb = t.inDb, t.inPeak
	}
	for _, tc := range tuneCodecs {
		st.RefPaths = append(st.RefPaths, TunePath{Codec: tc.codec, Modes: tuneModeTitles(tc.modes)})
	}
	st.Rows = slices.Clone(t.rows)
	st.RefAGC = e.cfg.Station.Advanced.agcModeOn()
	st.RefAnswers, st.RefComfort = t.refAnswers, t.refComfort
	st.RefStepDb = tuneStepBig
	if t.refAnswers > 0 {
		st.RefStepDb = tuneStepSmall
	}
	switch t.state {
	case TuneResults, TuneReference, TuneSummary:
		cur, sug := e.tuneSettingsLocked(), e.tuneSuggestLocked(t)
		st.Current, st.Suggested = &cur, &sug
		st.ClearsRxOverride = cur.RxAgcTargetDb != 0
		st.ClearsTxOverride = cur.TxAgcTargetDb != 0
	case TuneApplied:
		cur := e.tuneSettingsLocked()
		st.Current, st.Previous, st.Undone = &cur, t.prev, t.undone
	}
	return st
}

// agcModeOn reports whether the network to radio AGC is on.
func (a Advanced) agcModeOn() bool {
	_, _, on, _ := a.AGC(PathFor("", ""))
	return on
}

// tuneSuggestLocked is the settings Apply would save. Called with mu.
func (e *Engine) tuneSuggestLocked(t *tuneSession) TuneSettings {
	s := e.tuneSettingsLocked()
	s.RxAgcTargetDb, s.TxAgcTargetDb = 0, 0
	s.TxLevelDb = t.sugTx
	trims := map[string]float64{}
	if s.LevelTrimDb != nil {
		trims = s.LevelTrimDb
	}
	for _, r := range t.rows {
		if r.Available && r.AGC {
			trims[r.Codec] = r.TrimDb
		}
	}
	for k, v := range trims {
		if v == 0 {
			delete(trims, k)
		}
	}
	s.LevelTrimDb = nil
	if len(trims) > 0 {
		s.LevelTrimDb = trims
	}
	return s
}

// TuneStart starts a guided test. It is refused while the node is linked,
// with no mode or with no radio (the error is the reason).
func (e *Engine) TuneStart() (TuneStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if tuneRunning(e.sx.tune) {
		return e.tuneStatusLocked(), ErrTuneBusy
	}
	if b := e.tuneBlockerLocked(true); b != nil {
		return e.tuneStatusLocked(), errors.New(b.Message)
	}
	e.tuneEndLocked()
	if e.hatLvl != nil {
		e.hatTuneStartLocked()
		return e.tuneStatusLocked(), nil
	}
	// Listen comes first; it is skipped when the level to the radio is not automatic.
	first := TuneReference
	if !e.cfg.Station.Advanced.agcModeOn() {
		first = TuneTaking
	}
	e.sx.tune = &tuneSession{state: first, lastAct: e.now(), sugTx: e.cfg.Station.Advanced.TxLevelDB}

	return e.tuneStatusLocked(), nil
}

// TuneCancel ends the test (the settings are unchanged; one that was
// applied stays applied). On a hat the mode that was active before Talk comes
// back.
func (e *Engine) TuneCancel() TuneStatus {
	e.mu.Lock()
	hat := e.hatLvl != nil
	e.tuneEndLocked()
	e.sx.tune = nil
	st := e.tuneStatusLocked()
	e.mu.Unlock()
	if hat {
		e.hatTalkEnd()
	}
	return st
}

// tuneEndLocked stops what the test plays and measures. Called with mu.
func (e *Engine) tuneEndLocked() {
	t := e.sx.tune
	if t == nil {
		return
	}
	e.hatStopLocked(true)
	if t.measure != nil {
		t.measure()
		t.measure = nil
	}
	e.tuneStopPlayLocked(e.now())
}

// tuneStopPlayLocked stops the playback and lets go of the transmitter at
// once. Called with mu.
func (e *Engine) tuneStopPlayLocked(now time.Time) {
	if e.sx.tp != nil {
		e.sx.tp = nil
		e.sx.hangUntil = now // do not hold the carrier for the hang time
	}
}

// tuneAbortLocked ends a running test with a reason, keeping the settings.
// Called with mu.
func (e *Engine) tuneAbortLocked(reason string) {
	t := e.sx.tune
	if t == nil {
		return
	}
	e.tuneEndLocked()
	t.state, t.reason = TuneAborted, reason
	t.cur, t.frames, t.rows, t.combined = nil, nil, nil, nil
	e.logf(e.now(), "guided audio test stopped: %s", reason)
	if t.hat != nil {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); e.hatTalkEnd() }()
	}
}

func tuneRunning(t *tuneSession) bool {
	return t != nil && slices.Contains([]string{TuneReference, TuneTaking, TuneMeasuring, TuneResults, TuneSummary}, t.state)
}

// usableTakes counts the usable takes.
func usableTakes(takes []TuneTake) int {
	n := 0
	for _, k := range takes {
		if k.Usable {
			n++
		}
	}
	return n
}

// tuneTick checks a running test every step: a link or a call that starts
// ends it. Called with mu.
func (e *Engine) tuneTick(now time.Time, m mode.Mode) {
	t := e.sx.tune
	if !tuneRunning(t) {
		return
	}
	switch {
	case now.Sub(t.lastAct) > tuneIdleLimit:
		e.tuneAbortLocked("The test was left for 5 minutes, so it was stopped.")
	case t.hat != nil:
		// A hat's test plays its sample as a call of its own; network calls
		// on that slot are held back while it plays.
	case e.active == nil:
		e.tuneAbortLocked("The mode was switched off during the test.")
	case m != nil && e.active.name != mode.EchoTest && e.tuneLinked(e.active):
		e.tuneAbortLocked("The node linked to " + e.active.name + " during the test, so it was stopped. Your settings were not changed.")
	case m != nil && (m.Talking() || len(m.Recv()) > 0):
		e.tuneAbortLocked("A call came in from the network during the test, so it was stopped. Your settings were not changed.")
	}
}

func (e *Engine) tuneLinked(in *instance) bool {
	st := in.m.Status()
	return st.Target != nil || st.State == mode.StateConnected || st.State == mode.StateConnecting
}

// tuneOn reports whether a test is running. Called with mu.
func (e *Engine) tuneOn() bool { return tuneRunning(e.sx.tune) }

// tuneBlocksRF reports whether the radio's audio must not reach the active
// mode now: while a take is waited for or recorded (it is the operator
// testing, not a call), and while the test plays on the radio. In the other
// steps the mode hears the radio as usual. Called with mu.
func (e *Engine) tuneBlocksRF() bool {
	t := e.sx.tune
	if t == nil {
		return false
	}
	return t.state == TuneTaking || t.skipRF || e.sx.tp != nil
}

// tuneFrame takes one conditioned frame of a transmission, before the static
// receive gain, into the take being recorded. clipped is the number of raw
// samples at the clip level. Called with mu.
func (e *Engine) tuneFrame(f *audio.Frame, clipped int) {
	t := e.sx.tune
	if t == nil || t.state != TuneTaking || t.skipRF {
		return
	}
	t.cur = append(t.cur, *f)
	t.curClip += clipped
	if len(t.cur) >= tuneMaxFrames {
		e.tuneEndTake()
		t.skipRF = true
	}
}

// tuneRFEnd is called when a transmission ends. Called with mu.
func (e *Engine) tuneRFEnd() {
	t := e.sx.tune
	if t == nil {
		return
	}
	if t.state == TuneTaking && len(t.cur) > 0 {
		e.tuneEndTake()
	}
	t.skipRF = false
}

// quietLimitLocked is the P.56 level under which a take is too quiet: the
// level the vocoder path's AGC can still bring up to its target.
func (e *Engine) quietLimitLocked() float64 {
	adv := e.cfg.Station.Advanced
	rx, _, _, on := adv.AGCFor(PathVocoder, CodecAMBE)
	target := rx.TargetDb + P56OffsetDb
	if on {
		return target - rx.MaxGainDb + 3
	}
	return target - 10
}

// tuneEndTake judges the take just recorded and decides what is next. Called
// with mu.
func (e *Engine) tuneEndTake() {
	t := e.sx.tune
	now := e.now()
	gain := e.cfg.Station.Advanced.RxGainDB
	tk := judgeTake(len(t.takes)+1, t.cur, t.curClip, gain, e.quietLimitLocked())
	t.takes = append(t.takes, tk)
	if tk.Usable {
		t.frames = append(t.frames, t.cur)
	} else {
		t.frames = append(t.frames, nil)
	}
	t.cur, t.curClip, t.lastAct = nil, 0, now
	var levels []float64
	var frames [][]audio.Frame
	for i, k := range t.takes {
		if k.Usable {
			levels = append(levels, k.P56Db)
			frames = append(frames, t.frames[i])
		}
	}
	if len(levels) < tuneTakesNeeded {
		if len(t.takes) >= tuneMaxAttempts {
			t.state, t.reason = TuneFailed, "None of the takes could be used. Turn your handheld's volume to about half and try again."
		}
		return
	}
	t.combined, t.inDb = combineTakes(frames, levels)
	t.inPeak = peakDbOf(t.combined) + gain
	t.spreadDb = takeSpread(levels)
	t.offMic = t.spreadDb > tuneOffMicDb
	t.frames = nil
	t.state = TuneMeasuring
	e.tuneMeasureStartLocked(t)
}

// tuneMeasureStartLocked runs the averaged takes down the paths in the
// background (the vocoder may take a while). Called with mu.
func (e *Engine) tuneMeasureStartLocked(t *tuneSession) {
	take := slices.Clone(t.combined)
	adv := e.cfg.Station.Advanced
	ctx, cancel := context.WithTimeout(e.ctx, tuneMeasureTimeout)
	t.measure = cancel
	go func() {
		defer cancel()
		rows := measureRows(ctx, take, tuneMeasureCfg{Adv: adv, AMBE: e.ambeVocoder()})
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.sx.tune != t || t.state != TuneMeasuring || ctx.Err() != nil {
			return
		}
		t.measure, t.rows, t.state, t.lastAct = nil, rows, TuneResults, e.now()
		if !slices.ContainsFunc(rows, func(r TuneRow) bool { return r.Available }) {
			t.reason = "No path could be measured."
		}
	}()
}

// TuneStep does one thing in the test: play, stop, go on, redo, reference,
// answer or undo.
func (e *Engine) TuneStep(a TuneAction) (TuneStatus, error) {
	if a.Action == TuneActUndo {
		return e.tuneUndo()
	}
	e.mu.Lock()
	hat := e.sx.tune != nil && e.sx.tune.hat != nil
	e.mu.Unlock()
	if hat {
		return e.hatTuneStep(a)
	}
	// The reference clip goes through a codec that may be slow (the software
	// AMBE vocoder), so it is made before the lock is taken.
	var coded []audio.Frame
	if a.Action == TuneActReference {
		var err error
		if coded, err = e.tuneReferenceCoded(a.Codec); err != nil {
			return e.TuneStatus(), err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.sx.tune
	if t == nil {
		return e.tuneStatusLocked(), ErrTuneNone
	}
	now := e.now()
	t.lastAct = now
	switch a.Action {
	case TuneActStop:
		e.tuneStopPlayLocked(now)
	case TuneActPlay:
		if t.state != TuneResults {
			return e.tuneStatusLocked(), ErrTuneStep
		}
		r := tuneRowOf(t, a.Codec)
		if r == nil || !r.Available {
			return e.tuneStatusLocked(), ErrTuneNoCodec
		}
		if err := e.tunePlayLocked(t, "hear", r.Codec, r.sent, e.tuneAirLocked(t)); err != nil {
			return e.tuneStatusLocked(), err
		}
	case TuneActNext:
		e.tuneStopPlayLocked(now)
		switch t.state {
		case TuneReference:
			t.state = TuneTaking
		case TuneResults:
			t.state = TuneSummary
		default:
			return e.tuneStatusLocked(), ErrTuneStep
		}
	case TuneActRedo:
		if t.state != TuneResults && t.state != TuneSummary {
			return e.tuneStatusLocked(), ErrTuneStep
		}
		e.tuneStopPlayLocked(now)
		// Only the takes are done again: what was chosen in Listen stays.
		*t = tuneSession{
			state: TuneTaking, lastAct: now, sugTx: t.sugTx,
			refAnswers: t.refAnswers, refComfort: t.refComfort, refCoded: t.refCoded, refBase: t.refBase,
		}
	case TuneActReference:
		if t.state != TuneReference {
			return e.tuneStatusLocked(), ErrTuneStep
		}
		if err := e.tunePlayLocked(t, "reference", a.Codec, coded, e.tuneAirLocked(t)); err != nil {
			return e.tuneStatusLocked(), err
		}
	case TuneActAnswer:
		if t.state != TuneReference {
			return e.tuneStatusLocked(), ErrTuneStep
		}
		e.tuneStopPlayLocked(now)
		switch a.Verdict {
		case VerdictComfortable:
			t.refComfort = true
		case VerdictQuiet, VerdictLoud:
			t.sugTx = suggestTx(t.sugTx, a.Verdict, t.refAnswers)
			t.refAnswers++
			t.refComfort = false
		default:
			return e.tuneStatusLocked(), fmt.Errorf("the answer must be %s, %s or %s", VerdictComfortable, VerdictQuiet, VerdictLoud)
		}
	default:
		return e.tuneStatusLocked(), fmt.Errorf("unknown action %q", a.Action)
	}
	return e.tuneStatusLocked(), nil
}

// tuneAirLocked is the settings as the test will leave them for the network
// to radio direction: the level chosen in Listen (what Apply saves) and no
// target set on the Audio tab (Apply clears it). What the test plays on the
// radio then sounds as the network will. Called with mu.
func (e *Engine) tuneAirLocked(t *tuneSession) Advanced {
	adv := e.cfg.Station.Advanced
	adv.TxLevelDB, adv.TxAGCTarget = t.sugTx, 0
	return adv
}

func tuneRowOf(t *tuneSession, codec string) *TuneRow {
	for i := range t.rows {
		if t.rows[i].Codec == codec {
			return &t.rows[i]
		}
	}
	return nil
}

// tuneReferenceCoded is the reference clip through codec (cached for the
// test). It takes the lock only to read and store.
func (e *Engine) tuneReferenceCoded(codec string) ([]audio.Frame, error) {
	e.mu.Lock()
	t := e.sx.tune
	if t == nil || t.state != TuneReference {
		e.mu.Unlock()
		return nil, ErrTuneStep
	}
	if !slices.ContainsFunc(tuneCodecs, func(tc tuneCodec) bool { return tc.codec == codec }) {
		e.mu.Unlock()
		return nil, ErrTuneNoCodec
	}
	if c, ok := t.refCoded[codec]; ok {
		e.mu.Unlock()
		return c, nil
	}
	base := t.refBase
	e.mu.Unlock()
	if base == nil {
		base = referenceClip()
	}
	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	coded, failed := echotest.CodeFramesLimit(ctx, codec, e.ambeVocoder(), base, tuneVocoderMaxFailed)
	if len(coded) < len(base) || failed > tuneVocoderMaxFailed {
		return nil, errors.New("the software AMBE vocoder is not answering, so this path cannot be played")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.tune == t {
		t.refBase = base
		if t.refCoded == nil {
			t.refCoded = map[string][]audio.Frame{}
		}
		t.refCoded[codec] = coded
	}
	return coded, nil
}

// tunePlayLocked plays frames on the radio through the network to radio
// chain with adv's levels. Called with mu.
func (e *Engine) tunePlayLocked(t *tuneSession, kind, codec string, frames []audio.Frame, adv Advanced) error {
	s := &e.sx
	switch {
	case s.ptt && s.tp == nil || s.pttStuck:
		return ErrTuneTransmitting
	case s.tone != nil:
		return ErrTuneTransmitting
	case s.cos || e.o.Radio.Carrier():
		return ErrTuneReceiving
	}
	_, tx, modeOn, _ := adv.AGCFor(PathFor("", ""), "")
	c := &chainSource{src: frames, gainDb: adv.TxGainDB, p: tx}
	if e.params.flatAudio {
		c.pre = audio.NewPreemphasisNode()
	}
	if modeOn {
		c.agc = audio.NewAGC()
	}
	now := e.now()
	s.tp = c
	s.tpLimit = now.Add(time.Duration(len(frames))*audio.FrameDuration + e.params.txOnDelay + tuneGrace)
	t.playing, t.playback = codec, kind
	return nil
}

// tunePlayEnd ends the playback when it finishes or is cut short. Called with mu.
func (e *Engine) tunePlayEnd(now time.Time, why string) {
	e.tuneStopPlayLocked(now)
	if why != "" {
		e.logf(now, "%s", why)
	}
}

// TuneApply saves the suggested levels and trims in one config write and
// keeps the old ones for Undo. Nothing changes before this.
func (e *Engine) TuneApply() (TuneStatus, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	t := e.sx.tune
	if t != nil && t.hat != nil {
		return e.hatTuneApplyLocked(t)
	}
	if t == nil || t.state != TuneSummary {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, ErrTuneStep
	}
	prev := e.tuneSettingsLocked()
	sug := e.tuneSuggestLocked(t)
	sug.LevelTunedAt = e.now().UTC().Truncate(time.Second).Format(time.RFC3339)
	c := e.cfg.Clone()
	e.mu.Unlock()
	if err := e.tuneSave(c, sug); err != nil {
		return e.TuneStatus(), err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.tune == t {
		e.tuneStopPlayLocked(e.now())
		t.state, t.prev, t.undone = TuneApplied, &prev, false
	}
	return e.tuneStatusLocked(), nil
}

// tuneSave writes s into c and commits it. Called with opMu.
func (e *Engine) tuneSave(c *Config, s TuneSettings) error {
	a := &c.Station.Advanced
	a.RxLevelDB, a.TxLevelDB = s.RxLevelDb, s.TxLevelDb
	a.RxAGCTarget, a.TxAGCTarget = s.RxAgcTargetDb, s.TxAgcTargetDb
	a.LevelTrimDB = maps.Clone(s.LevelTrimDb)
	a.LevelTunedAt = s.LevelTunedAt
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	return e.commit(c, false)
}

// tuneUndo puts back what Apply replaced.
func (e *Engine) tuneUndo() (TuneStatus, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	t := e.sx.tune
	if t != nil && t.hat != nil {
		return e.hatTuneUndoLocked(t)
	}
	if t == nil || t.state != TuneApplied || t.prev == nil || t.undone {
		st := e.tuneStatusLocked()
		e.mu.Unlock()
		return st, ErrTuneNoUndo
	}
	prev := *t.prev
	c := e.cfg.Clone()
	e.mu.Unlock()
	if err := e.tuneSave(c, prev); err != nil {
		return e.TuneStatus(), err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.tune == t {
		t.undone = true
	}
	return e.tuneStatusLocked(), nil
}
