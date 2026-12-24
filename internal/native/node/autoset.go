package node

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// Receive auto-set: the operator presses a button, keys up a handheld and
// talks for about five seconds; the node measures the raw capture (before
// the PL filter, any gain and the AGC) while the carrier is on, and picks
// the sound chip's capture step.
//
// The step is the lowest one where the expected speech level is at least
// autosetFloor (the AGC target minus its maximum gain plus
// autosetHeadroomDb, so the AGC can always reach its target with some gain
// to spare) and the expected peak is at most autosetPeakDb. Both grow with
// the step, so that is a range of steps; when it is empty (a very peaky
// signal) clipping is the worse fault and the highest step that does not
// clip wins. The expected level at another step is the measured level plus
// the difference of the two steps' gains in dB, from the control's TLV
// (dB) information. A control without it is assumed to give
// autosetFallbackDb per step, which the result flags (Estimated); the next
// transmission's summary shows whether that was right.
//
// Two outcomes take another measurement, of the same or the next
// transmission. Samples that clipped hide how loud the input really is, so
// after stepping down from there the node measures again. And when even the
// lowest step is too loud, it switches the chip's microphone boost off, if it
// is on, and measures again. The level and the boost are saved only at the end;
// a run that fails or is cancelled puts them back. Too loud with no boost left
// to switch off is a failure that says so: the radio's own output is too high.
//
// There is no transmit counterpart: the node cannot hear what it sends, so
// it has no measurement to set the playback level from.
const (
	autosetWait         = 15 * time.Second // for the carrier
	autosetTalk         = 5 * time.Second  // of speech to measure
	autosetMinSpeech    = 1500 * time.Millisecond
	autosetHeadroomDb   = 6.0
	autosetPeakDb       = -3.0
	autosetFallbackDb   = 1.0
	autosetSettle       = 15  // frames not measured after the chip was changed
	autosetNoAGCBelowDb = 6.0 // with the AGC off: speech floor is target-6
)

// Auto-set states.
const (
	AutosetIdle      = "idle"
	AutosetWaiting   = "waiting"   // for a transmission
	AutosetMeasuring = "measuring" // a transmission
	AutosetDone      = "done"
	AutosetFailed    = "failed"
)

// AutosetResult is the outcome of a receive auto-set.
type AutosetResult struct {
	Step  int      `json:"step"`
	Steps int      `json:"steps"`
	Db    *float64 `json:"db"` // the gain at Step, null without dB information
	// SpeechDb and PeakDb are the measured speech RMS and peak, dBFS, at
	// the step that was set when measuring.
	SpeechDb float64 `json:"speechDb"`
	PeakDb   float64 `json:"peakDb"`
	// Estimated: the control has no dB information, so the step size was
	// assumed.
	Estimated bool `json:"estimated,omitempty"`
	// BoostOff: the run switched the microphone boost off.
	BoostOff bool `json:"boostOff,omitempty"`
}

// AutosetStatus is the state of the receive auto-set.
type AutosetStatus struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Again: the run turned the input down and waits for, or takes, another
	// measurement.
	Again  bool           `json:"again,omitempty"`
	Result *AutosetResult `json:"result,omitempty"`
}

// autoRun is a receive auto-set in progress. Guarded by Engine.mu.
type autoRun struct {
	acc       *audio.RxAccum
	deadline  time.Time
	measuring bool
	done      bool // measured; the level is being set or put back
	skip      int  // frames to leave out, see autosetSettle
	step      int  // the capture step and boost measured with
	boost     bool
	steps     int
	dbs       []float64
	target    float64
	maxGain   float64
	agcOn     bool
	// again is true from the second measurement on: the chip was changed
	// from rx0 and boost0, which a run without a result puts back.
	again  bool
	rx0    float64
	boost0 bool
}

// restart waits for another measurement.
func (a *autoRun) restart(now time.Time) {
	a.acc.Reset()
	a.measuring, a.done, a.skip, a.deadline = false, false, autosetSettle, now.Add(autosetWait)
}

// Errors of AutosetRx.
var (
	ErrAutosetNoRadio = errors.New("no radio is connected")
	ErrAutosetNoSteps = errors.New("the sound chip has no receive level control")
	ErrAutosetBusy    = errors.New("an auto-set is already running")
)

// stepDbs returns the gain of every step 0..steps for choosing, and whether
// it is estimated. Unknown (NaN) steps, such as a mute step, count as far
// down.
func stepDbs(dbs []float64, steps int) ([]float64, bool) {
	known := 0
	if len(dbs) == steps+1 {
		for _, d := range dbs {
			if !math.IsNaN(d) && !math.IsInf(d, 0) {
				known++
			}
		}
	}
	out := make([]float64, steps+1)
	if known < 2 {
		for k := range out {
			out[k] = float64(k) * autosetFallbackDb
		}
		return out, true
	}
	for k, d := range dbs {
		if math.IsNaN(d) || math.IsInf(d, 0) {
			d = -200
		}
		out[k] = d
	}
	return out, false
}

// chooseCaptureStep picks the capture step from a measurement taken at step
// cur: speechDb and peakDb are the measured levels, floorDb the lowest
// acceptable speech level. tooQuiet is true when even the highest step does
// not reach the floor without clipping the peak (the step returned is then
// the highest that does not clip, and nothing should be set).
func chooseCaptureStep(dbs []float64, cur int, speechDb, peakDb, floorDb float64) (step int, tooQuiet bool) {
	steps := len(dbs) - 1
	cur = min(max(cur, 0), steps)
	speechAt := func(k int) float64 { return speechDb + dbs[k] - dbs[cur] }
	peakAt := func(k int) float64 { return peakDb + dbs[k] - dbs[cur] }
	lo := -1 // lowest step reaching the floor
	for k := 0; k <= steps; k++ {
		if speechAt(k) >= floorDb {
			lo = k
			break
		}
	}
	hi := -1 // highest step that does not clip
	for k := steps; k >= 0; k-- {
		if peakAt(k) <= autosetPeakDb {
			hi = k
			break
		}
	}
	switch {
	case lo >= 0 && hi >= lo:
		return lo, false
	case hi >= 0 && lo >= 0: // too peaky: do not clip
		return hi, false
	case lo < 0: // too quiet even at the top
		return steps, true
	default: // even the lowest step clips
		return 0, false
	}
}

// AutosetStatus returns the state of the receive auto-set.
func (e *Engine) AutosetStatus() AutosetStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.autoStatusLocked()
}

func (e *Engine) autoStatusLocked() AutosetStatus {
	st := e.autoStat
	if st.State == "" {
		st.State = AutosetIdle
	}
	if a := e.sx.auto; a != nil {
		st.State, st.Again = AutosetWaiting, a.again
		if a.measuring {
			st.State = AutosetMeasuring
		}
	}
	return st
}

// AutosetRx starts a receive auto-set: the node waits up to 15 seconds for
// a local transmission, measures about 5 seconds of it and sets the capture
// level.
func (e *Engine) AutosetRx() (AutosetStatus, error) {
	if e.o.RadioAbsent {
		return AutosetStatus{}, ErrAutosetNoRadio
	}
	lv := e.o.Radio.Levels()
	if lv.CaptureSteps < 1 {
		return AutosetStatus{}, ErrAutosetNoSteps
	}
	dbs, _ := stepDbs(lv.CaptureDbs, lv.CaptureSteps)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.auto != nil {
		return AutosetStatus{}, ErrAutosetBusy
	}
	p := e.stepParamsLocked()
	e.sx.auto = &autoRun{
		acc: audio.NewRxAccum(), deadline: e.now().Add(autosetWait),
		step: lv.CaptureStep, steps: lv.CaptureSteps, dbs: dbs,
		boost: lv.Boost, rx0: lv.CaptureVolume, boost0: lv.Boost,
		target: p.rxAGC.TargetDb, maxGain: p.rxAGC.MaxGainDb, agcOn: p.radioAGC,
	}
	e.autoStat = AutosetStatus{}
	return e.autoStatusLocked(), nil
}

// AutosetCancel stops a receive auto-set that waits or measures, and puts
// back the level and the boost if it had changed them.
func (e *Engine) AutosetCancel() AutosetStatus {
	e.mu.Lock()
	a := e.sx.auto
	if a != nil {
		e.sx.auto = nil
		e.autoStat = AutosetStatus{}
	}
	st := e.autoStatusLocked()
	again := a != nil && a.again
	e.mu.Unlock()
	if again {
		e.opMu.Lock()
		defer e.opMu.Unlock()
		e.autosetPutBack(a)
	}
	return st
}

// autosetFail ends the run with a failure. Called with mu.
func (e *Engine) autosetFail(msg string) {
	a := e.sx.auto
	fail := func() {
		e.sx.auto = nil
		e.autoStat = AutosetStatus{State: AutosetFailed, Error: msg}
	}
	if a == nil || !a.again {
		fail()
		return
	}
	// The chip is put back first, in the background: that waits on locks and
	// on the device.
	a.done = true
	go func() {
		e.opMu.Lock()
		defer e.opMu.Unlock()
		e.mu.Lock()
		cur := e.sx.auto == a
		e.mu.Unlock()
		if !cur {
			return // cancelled, which puts it back
		}
		e.autosetPutBack(a)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.sx.auto == a {
			fail()
		}
	}()
}

// autosetPutBack sets the chip as it was before the run. Called with opMu.
func (e *Engine) autosetPutBack(a *autoRun) {
	if err := e.autosetChip(a.rx0, a.boost0); err != nil {
		e.logf(e.now(), "auto-set: putting the receive level back: %v", err)
	}
}

// autosetChip sets the capture level and the boost on the chip without saving
// them. Called with opMu.
func (e *Engine) autosetChip(rx float64, boost bool) error {
	lv := e.o.Radio.Levels()
	var errs []error
	if b, ok := e.o.Radio.(radio.Booster); ok && lv.BoostAvailable && lv.Boost != boost {
		errs = append(errs, b.SetBoost(boost))
	}
	return errors.Join(append(errs, e.o.Radio.SetVolumes(rx, lv.PlaybackVolume))...)
}

// autosetTick fails a run that waited too long for a transmission. Called
// with mu, on every step.
func (e *Engine) autosetTick(now time.Time) {
	if a := e.sx.auto; a != nil && !a.measuring && !a.done && now.After(a.deadline) {
		e.autosetFail("No transmission heard in 15 seconds. Key up the radio and talk, then try again.")
	}
}

// autosetFrame measures one raw frame of a transmission. Called with mu.
func (e *Engine) autosetFrame(f *audio.Frame) {
	a := e.sx.auto
	if a == nil || a.done {
		return
	}
	if a.skip > 0 {
		a.skip--
		return
	}
	a.measuring = true
	a.acc.Add(f, f, 0, 0, false)
	if a.acc.SpeechDuration() >= autosetTalk {
		e.autosetFinish(false)
	}
}

// autosetRFEnd is called when a transmission ends. Called with mu.
func (e *Engine) autosetRFEnd() {
	if a := e.sx.auto; a != nil && a.measuring && !a.done {
		e.autosetFinish(true)
	}
}

// autosetFinish takes the measurement and sets the level in the background
// (setting it saves the config, which waits on locks the step holds).
func (e *Engine) autosetFinish(early bool) {
	a := e.sx.auto
	sum, ok := a.acc.Summary(e.now())
	if early && a.acc.SpeechDuration() < autosetMinSpeech || !ok {
		if a.again { // the end of the transmission measured before
			a.restart(e.now())
			return
		}
		e.autosetFail("That was too short. Talk for about 5 seconds, then try again.")
		return
	}
	a.done = true
	e.autoStat = AutosetStatus{}
	go e.autosetApply(a, sum)
}

func (e *Engine) autosetApply(a *autoRun, sum audio.RxSummary) {
	fail := func(msg string) {
		e.mu.Lock()
		if e.sx.auto == a {
			e.autosetFail(msg)
		}
		e.mu.Unlock()
	}
	lv := e.o.Radio.Levels()
	if lv.CaptureSteps != a.steps || lv.CaptureStep != a.step || lv.Boost != a.boost {
		e.mu.Lock()
		a.again = false // keep what was set meanwhile
		e.mu.Unlock()
		fail("The receive level was changed while measuring. Try again.")
		return
	}
	floor := a.target - a.maxGain + autosetHeadroomDb
	if !a.agcOn {
		floor = a.target - autosetNoAGCBelowDb
	}
	step, quiet := chooseCaptureStep(a.dbs, a.step, sum.SpeechDb, sum.PeakDb, floor)
	if quiet {
		fail("Too quiet even at the highest receive level. Check the radio's volume and try again.")
		return
	}
	hot := sum.PeakDb+a.dbs[step]-a.dbs[a.step] > autosetPeakDb // only at the lowest step
	switch {
	case sum.Clipped > 0 && step < a.step:
		e.autosetAgain(a, step, a.boost, fail)
		return
	case hot && a.boost:
		e.autosetAgain(a, step, false, fail)
		return
	}
	// The set level is exact on the step grid: step/steps.
	f := float64(step) / float64(a.steps)
	var boost *bool
	if a.boost != a.boost0 {
		boost = &a.boost
	}
	e.mu.Lock()
	cur, again := e.sx.auto == a, a.again
	a.again = false // saved from here on: a cancel no longer puts the chip back
	e.mu.Unlock()
	if !cur {
		return
	}
	if err := e.Tune(&f, nil, boost); err != nil {
		e.mu.Lock()
		a.again = again
		e.mu.Unlock()
		fail(fmt.Sprintf("Could not set the receive level: %v", err))
		return
	}
	res := &AutosetResult{Step: step, Steps: a.steps, SpeechDb: sum.SpeechDb, PeakDb: sum.PeakDb, BoostOff: boost != nil}
	if len(lv.CaptureDbs) == a.steps+1 && !math.IsNaN(lv.CaptureDbs[step]) {
		d := lv.CaptureDbs[step]
		res.Db = &d
	}
	_, res.Estimated = stepDbs(lv.CaptureDbs, a.steps)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sx.auto != a {
		return // cancelled
	}
	e.sx.auto = nil
	e.autoStat = AutosetStatus{State: AutosetDone, Result: res}
	if hot {
		// The lowest level is set and saved, but it is not enough.
		where := "Lower the radio's own volume or audio output"
		if i := e.info.Interface; i.SA818 || i.K4H818 {
			where = "Lower the radio module's volume in Settings, Station, Radio"
		}
		e.autoStat = AutosetStatus{State: AutosetFailed, Error: "Still too loud at the lowest receive level. " + where + ", then try again."}
	}
}

// autosetAgain sets the chip to step and boost, without saving them, and takes
// another measurement.
func (e *Engine) autosetAgain(a *autoRun, step int, boost bool, fail func(string)) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	cur := e.sx.auto == a
	if cur {
		a.again = true // from here a cancel puts the chip back, after opMu
	}
	e.mu.Unlock()
	if !cur {
		return
	}
	if err := e.autosetChip(float64(step)/float64(a.steps), boost); err != nil {
		fail(fmt.Sprintf("Could not set the receive level: %v", err))
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	a.step, a.boost = step, boost
	a.restart(e.now())
}
