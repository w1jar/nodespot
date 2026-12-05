package node

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The guided test of the hat's outgoing level (mmdvm.outLevelDb). The radio
// talks a few times; each call of the radio is a take, measured the way the
// hat level check measures it (P.56 of the decoded frames, before the
// outgoing level, see hatMeter.finish), so the result does not depend on the
// level that is set now. The usable takes give the radio's level, and the
// suggested outgoing level brings it to HatCheckTargetDb.
//
// While the test runs the node is on the Parrot, so the talker hears the
// result and no network does; Cancel and Done put the previous mode back.

// States of the test.
const (
	HatOutIdle    = "idle"    // no test
	HatOutRunning = "running" // waiting for takes
	HatOutResult  = "result"  // the level is known; Apply or Cancel
	HatOutDone    = "done"    // applied; Done restores the mode
)

// Constants of the test.
const (
	// HatOutTakesMin is how many usable takes the test needs.
	HatOutTakesMin = 3
	// HatOutTakesMax is how many usable takes it asks for at most.
	HatOutTakesMax = 5
	// HatOutSpreadDb is the widest spread (max minus min) of the usable takes
	// the test accepts without asking for one more.
	HatOutSpreadDb = 6.0
	// HatOutFarDb is how far from the target the radio may be before the test
	// says to change the radio's mic gain.
	HatOutFarDb = 6.0
	// HatOutOnTargetDb is the difference below which the radio is on target.
	HatOutOnTargetDb = 1.0
	// HatOutIdleMax is how long a test may wait for a take before it ends by itself.
	HatOutIdleMax = 10 * time.Minute
)

// ErrHatOutNoResult is returned by Apply when the test has no result.
var ErrHatOutNoResult = errors.New("the test has no result to apply yet")

// HatOutTake is one transmission of the radio during the test.
type HatOutTake struct {
	// OK is whether the take counts.
	OK bool `json:"ok"`
	// LevelDb is the take's P.56 level, dBov (only with OK).
	LevelDb float64 `json:"levelDb,omitempty"`
	// SpeechSec is the active speech heard, seconds.
	SpeechSec float64 `json:"speechSec"`
	// Message says what was heard, or why the take was rejected.
	Message string `json:"message"`
}

// HatOutResultInfo is what the takes came to.
type HatOutResultInfo struct {
	// LevelDb is the radio's level, dBov (mean of the usable takes, median of five).
	LevelDb float64 `json:"levelDb"`
	// DiffDb is LevelDb minus the target: negative is quieter.
	DiffDb float64 `json:"diffDb"`
	// SuggestDb is the outgoing level that brings the radio to the target:
	// minus DiffDb, in 0.5 dB steps, within -12..+6.
	SuggestDb float64 `json:"suggestDb"`
	// TooFar is true when the radio is more than HatOutFarDb from the target.
	TooFar  bool   `json:"tooFar"`
	Message string `json:"message"`
}

// HatOutTune is the state of the guided test (GET /api/radio/hat/outtune).
type HatOutTune struct {
	// State is HatOutIdle, HatOutRunning, HatOutResult or HatOutDone.
	State string `json:"state"`
	// Takes are the transmissions so far, oldest first.
	Takes []HatOutTake `json:"takes"`
	// Usable is how many takes count, and Needed how many are wanted now (3,
	// or one more each time the usable takes spread too wide, up to 5).
	Usable int `json:"usable"`
	Needed int `json:"needed"`
	// MinSpeechSec is the speech a take needs.
	MinSpeechSec float64 `json:"minSpeechSec"`
	TargetDb     float64 `json:"targetDb"`
	// Parrot is whether the node is on the Parrot for the test, and Notice
	// says what the person should know about it (for instance that it is not set up).
	Parrot bool   `json:"parrot"`
	Notice string `json:"notice,omitempty"`
	// Result is set from HatOutResult on.
	Result *HatOutResultInfo `json:"result,omitempty"`
	// Applied is true after Apply; OutLevelDb is the outgoing level now.
	Applied    bool    `json:"applied"`
	OutLevelDb float64 `json:"outLevelDb"`
	// Message is the line to show (what to do now).
	Message string `json:"message"`
}

// hatOutTune is the test's state in the engine.
type hatOutTune struct {
	mu       sync.Mutex
	state    string
	takes    []HatOutTake
	levels   []float64 // of the usable takes
	result   *HatOutResultInfo
	applied  bool
	switched bool // the test switched to the Parrot
	parrot   bool
	notice   string
	prev     string       // the mode to restore ("" none)
	prevT    *mode.Target // and its target
	last     time.Time    // the last start or take
}

func hatOutNeeded(levels []float64) int {
	n := len(levels)
	if n < HatOutTakesMin {
		return HatOutTakesMin
	}
	if n >= HatOutTakesMax || spread(levels) <= HatOutSpreadDb {
		return n
	}
	return n + 1
}

func spread(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	return slices.Max(v) - slices.Min(v)
}

// hatOutLevel is the level of the usable takes: the mean, or the median of five.
func hatOutLevel(v []float64) float64 {
	if len(v) >= HatOutTakesMax {
		s := slices.Clone(v)
		slices.Sort(s)
		return s[len(s)/2]
	}
	var sum float64
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

// hatOutResult judges a radio level against the target.
func hatOutResult(level float64) HatOutResultInfo {
	level = round1(level)
	diff := round1(level - HatCheckTargetDb)
	r := HatOutResultInfo{LevelDb: level, DiffDb: diff, SuggestDb: outSuggest(level), TooFar: math.Abs(diff) > HatOutFarDb}
	dir := "quieter"
	if diff > 0 {
		dir = "louder"
	}
	switch n := math.Abs(diff); {
	case n < HatOutOnTargetDb:
		r.Message = "You're on target."
	case r.TooFar:
		r.Message = fmt.Sprintf("You're %.0f dB %s than the target. Change your radio's mic gain one step and run the test again.", math.Round(n), dir)
	default:
		r.Message = fmt.Sprintf("You're %.0f dB %s than the target.", math.Round(n), dir)
	}
	return r
}

// status is the test as the API shows it. Called with t.mu.
func (t *hatOutTune) status(outDb float64) HatOutTune {
	st := HatOutTune{State: t.state, Takes: slices.Clone(t.takes), Usable: len(t.levels), MinSpeechSec: HatMinSpeech.Seconds(),
		TargetDb: HatCheckTargetDb, Parrot: t.parrot, Notice: t.notice, Result: t.result, Applied: t.applied, OutLevelDb: outDb}
	if st.State == "" {
		st.State = HatOutIdle
	}
	if st.Takes == nil {
		st.Takes = []HatOutTake{}
	}
	st.Needed = hatOutNeeded(t.levels)
	switch st.State {
	case HatOutRunning:
		st.Message = "Talk for about 5 seconds in your normal voice."
	case HatOutResult:
		st.Message = t.result.Message
	case HatOutDone:
		st.Message = "Talk on the Parrot to hear it."
	}
	return st
}

// hatOutTake judges one transmission of the radio, which the hat level check
// measured: p56Db and speech are what hatMeter.finish read; lossy is a call
// that lost too many frames. It runs on the meter's goroutine and takes only
// the test's lock.
func (e *Engine) hatOutTake(p56Db float64, speech time.Duration, lossy bool) {
	t := e.hatOut
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.state != HatOutRunning {
		t.mu.Unlock()
		return
	}
	t.last = e.now()
	sec := round1(speech.Seconds())
	tk := HatOutTake{SpeechSec: sec}
	switch {
	case lossy:
		tk.Message = "I lost part of that one. Try again."
	case speech < HatMinSpeech:
		tk.Message = fmt.Sprintf("Too short: I heard %s s of speech and need %.0f.", trimFloat(sec), HatMinSpeech.Seconds())
	case p56Db <= audio.FloorDb:
		tk.Message = "I could not hear any speech. Try again."
	default:
		tk.OK, tk.LevelDb = true, round1(p56Db)
		tk.Message = fmt.Sprintf("Heard %s s at %.1f dBov.", trimFloat(sec), tk.LevelDb)
		t.levels = append(t.levels, p56Db)
	}
	t.takes = append(t.takes, tk)
	if tk.OK && len(t.levels) >= hatOutNeeded(t.levels) {
		r := hatOutResult(hatOutLevel(t.levels))
		t.result, t.state = &r, HatOutResult
	}
	t.mu.Unlock()
	e.hub.publish(Event{Kind: EventLevel, At: e.now()})
}

func trimFloat(f float64) string { return fmt.Sprintf("%g", f) }

// hatOutStale is true when a running test has heard nothing for HatOutIdleMax.
func (e *Engine) hatOutStale(now time.Time) bool {
	t := e.hatOut
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state != HatOutIdle && t.state != "" && now.Sub(t.last) >= HatOutIdleMax
}

// HatOutStatus is the state of the guided test of the outgoing level.
func (e *Engine) HatOutStatus() HatOutTune {
	if e.hatOut == nil {
		return HatOutTune{State: HatOutIdle, Takes: []HatOutTake{}, MinSpeechSec: HatMinSpeech.Seconds(), TargetDb: HatCheckTargetDb}
	}
	out := e.hatOutDb()
	e.hatOut.mu.Lock()
	defer e.hatOut.mu.Unlock()
	return e.hatOut.status(out)
}

func (e *Engine) hatOutDb() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Station.Radio.MMDVM.Resolved().OutLevelDb
}

// HatOutStart starts the test (or starts it again from a result): the node
// switches to the Parrot unless it is on it, remembering the mode and target
// to put back at the end.
func (e *Engine) HatOutStart(ctx context.Context) (HatOutTune, error) {
	if e.hatOut == nil {
		return HatOutTune{}, errors.New("this node has no DMR, YSF or NXDN hat")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	t := e.hatOut
	t.mu.Lock()
	if t.state == HatOutRunning {
		t.mu.Unlock()
		return e.HatOutStatus(), nil
	}
	again := t.state == HatOutResult || t.state == HatOutDone
	t.mu.Unlock()
	var (
		prev     string
		prevT    *mode.Target
		switched bool
		parrot   bool
		notice   string
	)
	if !again {
		before := e.activeInstance()
		if before != nil {
			prev, prevT = before.name, before.m.Status().Target
		}
		if prev == mode.EchoTest {
			parrot = true
		} else if err := e.selectLocked(ctx, mode.EchoTest, nil, true); err != nil {
			notice = "The Parrot is not set up, so your test calls go to the active mode."
			if before == nil {
				notice = "The Parrot is not set up, so nothing plays your test calls back."
			}
		} else {
			switched, parrot = true, true
		}
	}
	t.mu.Lock()
	if !again {
		t.prev, t.prevT, t.switched, t.parrot, t.notice = prev, prevT, switched, parrot, notice
	}
	t.state, t.takes, t.levels, t.result, t.applied = HatOutRunning, nil, nil, nil, false
	t.last = e.now()
	t.mu.Unlock()
	e.hub.publish(Event{Kind: EventLevel, At: e.now()})
	return e.HatOutStatus(), nil
}

// HatOutApply saves the suggested outgoing level, as the slider does, and
// ends the test with "done"; the previous mode comes back with HatOutEnd.
func (e *Engine) HatOutApply(ctx context.Context) (HatOutTune, error) {
	if e.hatOut == nil {
		return HatOutTune{}, errors.New("this node has no DMR, YSF or NXDN hat")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	t := e.hatOut
	t.mu.Lock()
	if t.state != HatOutResult || t.result == nil {
		t.mu.Unlock()
		return e.HatOutStatus(), ErrHatOutNoResult
	}
	db := t.result.SuggestDb
	t.mu.Unlock()
	c := e.Config()
	if c.Station.Radio.MMDVM == nil {
		c.Station.Radio.MMDVM = &MMDVMConfig{}
	}
	if db == 0 {
		c.Station.Radio.MMDVM.OutLevelDb = nil // the default is left out
	} else {
		c.Station.Radio.MMDVM.OutLevelDb = &db
	}
	c.Normalize()
	if err := c.Validate(); err != nil {
		return e.HatOutStatus(), err
	}
	if err := e.commit(c, false); err != nil {
		return e.HatOutStatus(), err
	}
	t.mu.Lock()
	t.state, t.applied, t.last = HatOutDone, true, e.now()
	t.mu.Unlock()
	e.hub.publish(Event{Kind: EventLevel, At: e.now()})
	return e.HatOutStatus(), nil
}

// HatOutEnd ends the test at any time (Cancel, or Done after Apply): the mode
// that was active before the test is put back when the test switched to the
// Parrot and the node is still on it. Nothing else changes.
func (e *Engine) HatOutEnd(ctx context.Context) (HatOutTune, error) {
	if e.hatOut == nil {
		return HatOutTune{}, errors.New("this node has no DMR, YSF or NXDN hat")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	t := e.hatOut
	t.mu.Lock()
	switched, prev, prevT := t.switched, t.prev, t.prevT
	t.state, t.takes, t.levels, t.result, t.applied = HatOutIdle, nil, nil, nil, false
	t.switched, t.parrot, t.notice, t.prev, t.prevT = false, false, "", "", nil
	t.mu.Unlock()
	var err error
	if switched {
		if in := e.activeInstance(); in != nil && in.name == mode.EchoTest {
			err = e.selectLocked(ctx, prev, prevT, true)
		}
	}
	e.hub.publish(Event{Kind: EventLevel, At: e.now()})
	return e.HatOutStatus(), err
}
