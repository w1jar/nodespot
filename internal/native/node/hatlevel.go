package node

import (
	"context"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Level check for a DMR radio on an MMDVM hat.
//
// A DMR radio's AMBE frames pass to BrandMeister, TGIF, DMR+, YSF and NXDN
// untouched, so the node cannot level them (ASL, EchoLink, P25 and M17 are
// decoded by rf.Bridge, whose AGC levels them). To tell the user whether the
// radio's mic gain is right, the node decodes a copy of every RF frame with
// the software AMBE vocoder, purely to measure the ITU-T P.56 speech level,
// and compares it with the target of the vocoder path. The copy is never
// forwarded.
//
// The measurement is off the hot path. The RF endpoint hands a copy of each
// frame to hatMeter.tap, which only does a non-blocking send into a small
// queue (a full queue drops the copy and counts it). One goroutine decodes
// from the queue. A slow vocoder, or none, can therefore only cost
// measurements, never delay a frame to the network. A transmission that lost
// more than a tenth of its frames to the queue or to failed decodes is not
// judged.

// The verdicts of a transmission against the target.
const (
	HatOK    = "ok"
	HatHot   = "hot"   // louder than the networks expect
	HatQuiet = "quiet" // quieter than the networks expect
)

// Constants of the check.
const (
	// HatOKDb is how far from the target a level may be and still be good.
	HatOKDb = 3.0
	// HatMinSpeech is the least active speech a transmission needs to be
	// judged and kept in the history (shorter ones are kerchunks).
	HatMinSpeech = 2 * time.Second
	// HatTrendN is how many transmissions in a row must be hot, or quiet,
	// for the dashboard hint.
	HatTrendN = 3
	// HatHistoryN is how many results the history keeps.
	HatHistoryN = 5

	hatQueue         = 128 // frames: about 2.5 s of one call
	hatDecodeTimeout = 250 * time.Millisecond
	hatFailLimit     = 3                // consecutive failed decodes before backing off
	hatBackoff       = 30 * time.Second // no decoding for this long after that
	hatCallIdle      = 2 * time.Second  // a call with no frame for this long has ended
)

// HatVerdict classifies a level that is deltaDb above the target.
func HatVerdict(deltaDb float64) string {
	switch {
	case deltaDb > HatOKDb:
		return HatHot
	case deltaDb < -HatOKDb:
		return HatQuiet
	}
	return HatOK
}

// HatTrend is HatHot or HatQuiet when the last HatTrendN verdicts (oldest
// first) are all that one, and "" otherwise.
func HatTrend(verdicts []string) string {
	if len(verdicts) < HatTrendN {
		return ""
	}
	last := verdicts[len(verdicts)-HatTrendN:]
	if v := last[0]; (v == HatHot || v == HatQuiet) && !slices.ContainsFunc(last, func(x string) bool { return x != v }) {
		return v
	}
	return ""
}

// HatResult is one judged transmission.
type HatResult struct {
	At time.Time `json:"at"`
	// P56Db is the P.56 active speech level of the decoded audio, dBov.
	P56Db float64 `json:"p56Db"`
	// SpeechSec is the active speech heard, seconds.
	SpeechSec float64 `json:"speechSec"`
	// DeltaDb is P56Db minus the target now: positive is too loud.
	DeltaDb float64 `json:"deltaDb"`
	// Verdict is HatOK, HatHot or HatQuiet (HatVerdict of DeltaDb).
	Verdict string `json:"verdict"`
}

// HatLevel is the level check's state for GET /api/radio/input.
type HatLevel struct {
	// TargetDb is the P.56 level (dBov) the networks expect: the vocoder
	// path's target plus the level offset, or the Audio tab's target.
	TargetDb float64 `json:"targetDb"`
	OKDb     float64 `json:"okDb"`
	// MinSpeechSec is the speech a transmission needs to be judged.
	MinSpeechSec float64 `json:"minSpeechSec"`
	// Vocoder is "ok" once a frame was decoded, "down" while the software
	// AMBE vocoder is not answering, and "" before the first frame.
	Vocoder string `json:"vocoder,omitempty"`
	// History is the last results, newest first, judged against TargetDb.
	History []HatResult `json:"history"`
	// Trend is HatHot or HatQuiet when the last three results agree.
	Trend string `json:"trend,omitempty"`
}

// hatRaw is a judged transmission before it is compared with the target.
type hatRaw struct {
	at              time.Time
	p56Db, speechSc float64
}

type hatCall struct {
	call         uint64
	acc          *audio.RxAccum
	frames, fail int
	lost0        uint64
	last         time.Time
}

// hatMeter decodes copies of the radio's frames and keeps the results.
type hatMeter struct {
	e    *Engine
	jobs chan rf.TapEvent
	lost atomic.Uint64 // copies dropped because the queue was full

	mu      sync.Mutex
	raw     []hatRaw // oldest first, at most HatHistoryN
	vocoder string

	// Worker state (only the worker goroutine touches these).
	calls     map[int]*hatCall
	fails     int
	downUntil time.Time
	once      sync.Once
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, jobs: make(chan rf.TapEvent, hatQueue), calls: map[int]*hatCall{}}
}

// tap is the RF endpoint's hook (rf.Endpoint.SetTap). It runs in the
// endpoint's loop and must never block.
func (m *hatMeter) tap(ev rf.TapEvent) {
	select {
	case m.jobs <- ev:
	default:
		if !ev.End {
			m.lost.Add(1)
		} // a lost end is found by the idle check
	}
}

// run decodes until ctx ends.
func (m *hatMeter) run(ctx context.Context) {
	tick := time.NewTicker(hatCallIdle / 4)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-m.jobs:
			m.handle(ctx, ev, m.e.now())
		case <-tick.C:
			m.expire(m.e.now())
		}
	}
}

// handle takes one event.
func (m *hatMeter) handle(ctx context.Context, ev rf.TapEvent, now time.Time) {
	c := m.calls[ev.Slot]
	if ev.End {
		if c != nil && c.call == ev.Call {
			m.finish(c, now)
			delete(m.calls, ev.Slot)
		}
		return
	}
	if c == nil || c.call != ev.Call {
		if c != nil {
			m.finish(c, now)
		}
		c = &hatCall{call: ev.Call, acc: audio.NewRxAccum(), lost0: m.lost.Load()}
		m.calls[ev.Slot] = c
	}
	c.last = now
	c.frames++
	pcm, ok := m.decode(ctx, ev.Frame, now)
	if !ok {
		c.fail++
		return
	}
	f := audio.Frame(pcm)
	c.acc.Add(&f, &f, 0, 0, false)
}

// decode decodes one frame with the software AMBE vocoder, with a backoff
// while it does not answer (or is not there), so a missing vocoder costs
// nothing.
func (m *hatMeter) decode(ctx context.Context, b [vocoder.AMBEBytes]byte, now time.Time) ([vocoder.PCMSamples]int16, bool) {
	var none [vocoder.PCMSamples]int16
	if now.Before(m.downUntil) {
		return none, false
	}
	voc := m.e.ambeVocoder()
	if voc == nil {
		return none, false
	}
	dctx, cancel := context.WithTimeout(ctx, hatDecodeTimeout)
	pcm, err := voc.Decode(dctx, b)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return none, false
		}
		if m.fails++; m.fails >= hatFailLimit {
			m.downUntil = now.Add(hatBackoff)
			m.fails = 0
			m.setVocoder("down")
		}
		return none, false
	}
	m.fails = 0
	m.setVocoder("ok")
	return pcm, true
}

func (m *hatMeter) setVocoder(s string) {
	m.mu.Lock()
	m.vocoder = s
	m.mu.Unlock()
}

// expire ends the calls that have gone quiet (their end was lost).
func (m *hatMeter) expire(now time.Time) {
	for n, c := range m.calls {
		if now.Sub(c.last) >= hatCallIdle {
			m.finish(c, now)
			delete(m.calls, n)
		}
	}
}

// finish turns a finished call into the last transmission (any with half a
// second of speech) and, with HatMinSpeech of it, a history result. A call
// that lost too many frames is dropped: its level would read too low.
func (m *hatMeter) finish(c *hatCall, now time.Time) {
	lost := int(m.lost.Load() - c.lost0)
	if c.frames == 0 || (c.fail+lost)*10 > c.frames+lost {
		return
	}
	sum, ok := c.acc.Summary(now)
	if !ok {
		return
	}
	// Nothing is leveled here, so the audio "after the AGC" is the audio
	// that was measured: P56OutDb equals P56Db.
	sum.Source = audio.SourceDMR
	e := m.e
	e.mu.Lock()
	e.sx.lastRx = &sum
	e.mu.Unlock()
	defer e.hub.publish(Event{Kind: EventLevel, At: now})
	if c.acc.SpeechDuration() < HatMinSpeech || sum.P56Db <= audio.FloorDb {
		return
	}
	m.mu.Lock()
	m.raw = append(m.raw, hatRaw{at: now, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds()})
	if len(m.raw) > HatHistoryN {
		m.raw = m.raw[len(m.raw)-HatHistoryN:]
	}
	m.mu.Unlock()
}

// snapshot is the check's state judged against targetDb (P.56, dBov).
func (m *hatMeter) snapshot(targetDb float64) HatLevel {
	m.mu.Lock()
	raw, voc := slices.Clone(m.raw), m.vocoder
	m.mu.Unlock()
	h := HatLevel{TargetDb: targetDb, OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(),
		Vocoder: voc, History: make([]HatResult, 0, len(raw))}
	verdicts := make([]string, 0, len(raw))
	for _, r := range raw {
		d := math.Round((r.p56Db-targetDb)*10) / 10
		v := HatVerdict(d)
		verdicts = append(verdicts, v)
		h.History = append(h.History, HatResult{At: r.at, P56Db: r.p56Db, SpeechSec: r.speechSc, DeltaDb: d, Verdict: v})
	}
	h.Trend = HatTrend(verdicts)
	slices.Reverse(h.History)
	return h
}

// ---- Engine ----

// HatTuneMessage is why the guided test does not run on a DMR hat.
const HatTuneMessage = "The guided test records from a sound card, and a hat has none. Use the radio level check instead: key up and talk, and the node tells you whether to change your radio's mic gain."

// initHatMeter links the meter to the RF endpoint. Called from New.
func (e *Engine) initHatMeter() {
	t, ok := e.o.RF.(interface{ SetTap(func(rf.TapEvent)) })
	if !ok || !e.dmrHat() {
		return
	}
	e.hatLvl = newHatMeter(e)
	t.SetTap(e.hatLvl.tap)
}

// startHatMeter starts the decoding goroutine. Called from Start.
func (e *Engine) startHatMeter() {
	m := e.hatLvl
	if m == nil {
		return
	}
	m.once.Do(func() {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); m.run(e.ctx) }()
	})
}

// hatTargetLocked is the P.56 target (dBov) a DMR radio's level is judged
// against: the vocoder path's AGC target (the Audio tab's rxAgcTargetDb when
// set, else the default plus rxLevelDb), as P.56. Called with mu.
func (e *Engine) hatTargetLocked() float64 {
	return e.cfg.Station.Advanced.LevelsFor(PathVocoder, "").RxTargetDb + P56OffsetDb
}

// hatLevelLocked is HatLevelNow with mu held.
func (e *Engine) hatLevelLocked() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	h := e.hatLvl.snapshot(e.hatTargetLocked())
	return &h
}

// hatTrendLocked is the trend of the check, "" without a DMR hat. Called with mu.
func (e *Engine) hatTrendLocked() string {
	if e.hatLvl == nil {
		return ""
	}
	return e.hatLvl.snapshot(e.hatTargetLocked()).Trend
}

// HatLevelNow is the level check's state, nil when the node has no DMR hat.
func (e *Engine) HatLevelNow() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	e.mu.Lock()
	t := e.hatTargetLocked()
	e.mu.Unlock()
	h := e.hatLvl.snapshot(t)
	return &h
}
