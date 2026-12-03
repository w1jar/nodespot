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
// and compares it with the level of other stations: the median P.56 level of
// the last calls from DMR networks that reached the radio as they came (the
// reference, below). The copy is never forwarded.
//
// The measurement is off the hot path. The RF endpoint hands a copy of each
// frame to hatMeter.tap, which only does a non-blocking send into a small
// queue (a full queue drops the copy and counts it). One goroutine decodes
// from the queue. A slow vocoder, or none, can therefore only cost
// measurements, never delay a frame to the network. A transmission that lost
// more than a tenth of its frames to the queue or to failed decodes is not
// judged.
//
// The reference is measured the same way, from the other direction: the RF
// endpoint copies the frames of the calls a DMR network (BrandMeister, TGIF,
// DMR+) sends to the radio (rf.Endpoint.SetNetTap) into a second bounded
// queue, and the same worker decodes them. Calls the node encoded itself
// (the Bridge, announcements, test tones), the Parrot's replay, calls to the
// echo talkgroup or a parrot target, and calls from the radio's own source ID
// never reach the tap, or are dropped here, so the reference is other
// people's radios only.

// The verdicts of a transmission against the reference.
const (
	HatOK    = "ok"
	HatHot   = "hot"   // louder than other stations
	HatQuiet = "quiet" // quieter than other stations
)

// Constants of the check.
const (
	// HatOKDb is how far from the reference a level may be and still be good.
	HatOKDb = 3.0
	// HatDefaultRefDb is the reference (P.56, dBov) used until HatRefMinCalls
	// calls from other stations were heard. PROVISIONAL: it is the field
	// reading of one radio that sounds clean and normal on the network
	// (decoded by the software AMBE vocoder), not a survey. The learned median replaces it as soon as it is ready.
	HatDefaultRefDb = -38.0
	// HatRefN is how many calls of other stations the reference keeps.
	HatRefN = 20
	// HatRefMinCalls is how many it needs to be ready.
	HatRefMinCalls = 3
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

// HatVerdict classifies a level that is deltaDb above the reference.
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
	// DeltaDb is P56Db minus the reference now: positive is too loud.
	DeltaDb float64 `json:"deltaDb"`
	// Verdict is HatOK, HatHot or HatQuiet (HatVerdict of DeltaDb).
	Verdict string `json:"verdict"`
}

// HatLevel is the level check's state for GET /api/radio/input.
type HatLevel struct {
	// TargetDb is the P.56 level (dBov) the radio is judged against: the
	// reference (RefDb).
	TargetDb float64 `json:"targetDb"`
	// RefDb is the reference: the median P.56 level (dBov) of the last calls
	// from other stations, or HatDefaultRefDb until RefReady.
	RefDb float64 `json:"refDb"`
	// RefCalls is how many calls of other stations the reference holds (at
	// most HatRefN).
	RefCalls int `json:"refCalls"`
	// RefReady is true with at least HatRefMinCalls calls.
	RefReady bool `json:"refReady"`
	// RefDefault is true while the provisional default is in use (not RefReady).
	RefDefault bool    `json:"refDefault"`
	OKDb       float64 `json:"okDb"`
	// MinSpeechSec is the speech a transmission needs to be judged.
	MinSpeechSec float64 `json:"minSpeechSec"`
	// Vocoder is "ok" once a frame was decoded, "down" while the software
	// AMBE vocoder is not answering, and "" before the first frame.
	Vocoder string `json:"vocoder,omitempty"`
	// History is the last results, newest first, judged against RefDb.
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
	skip         bool // an excluded call: not decoded, not kept
}

// hatMeter decodes copies of the radio's frames and keeps the results.
type hatMeter struct {
	e    *Engine
	jobs chan rf.TapEvent
	lost atomic.Uint64 // copies dropped because the queue was full

	netJobs chan rf.NetTapEvent // other stations' calls, for the reference
	netLost atomic.Uint64

	mu      sync.Mutex
	raw     []hatRaw  // oldest first, at most HatHistoryN
	refs    []float64 // P.56 of the last other-station calls, oldest first, at most HatRefN
	vocoder string

	// Worker state (only the worker goroutine touches these).
	calls     map[int]*hatCall
	netCalls  map[int]*hatCall
	fails     int
	downUntil time.Time
	once      sync.Once
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, jobs: make(chan rf.TapEvent, hatQueue), calls: map[int]*hatCall{},
		netJobs: make(chan rf.NetTapEvent, hatQueue), netCalls: map[int]*hatCall{}}
}

// netTap is the RF endpoint's hook for network calls (rf.Endpoint.SetNetTap).
// It runs in the endpoint's loop and must never block.
func (m *hatMeter) netTap(ev rf.NetTapEvent) {
	select {
	case m.netJobs <- ev:
	default:
		if !ev.End {
			m.netLost.Add(1)
		}
	}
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
		case ev := <-m.netJobs:
			m.handleNet(ctx, ev, m.e.now())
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
	m.add(ctx, c, ev.Frame, now)
}

// add decodes one frame into c.
func (m *hatMeter) add(ctx context.Context, c *hatCall, b [vocoder.AMBEBytes]byte, now time.Time) {
	c.last = now
	c.frames++
	pcm, ok := m.decode(ctx, b, now)
	if !ok {
		c.fail++
		return
	}
	f := audio.Frame(pcm)
	c.acc.Add(&f, &f, 0, 0, false)
}

// handleNet takes one event of a network call to the radio.
func (m *hatMeter) handleNet(ctx context.Context, ev rf.NetTapEvent, now time.Time) {
	c := m.netCalls[ev.Slot]
	if ev.End {
		if c != nil && c.call == ev.Call {
			m.finishNet(c, now)
			delete(m.netCalls, ev.Slot)
		}
		return
	}
	if c == nil || c.call != ev.Call {
		if c != nil {
			m.finishNet(c, now)
		}
		// A call from the radio's own ID is the radio heard back (a parrot
		// echo): not another station.
		c = &hatCall{call: ev.Call, acc: audio.NewRxAccum(), lost0: m.netLost.Load(),
			skip: ev.SrcID != 0 && ev.SrcID == ev.RadioID}
		m.netCalls[ev.Slot] = c
	}
	c.last = now
	if c.skip {
		return
	}
	m.add(ctx, c, ev.Frame, now)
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
	for n, c := range m.netCalls {
		if now.Sub(c.last) >= hatCallIdle {
			m.finishNet(c, now)
			delete(m.netCalls, n)
		}
	}
}

// finishNet turns a finished call of another station into one reference
// level, when it has HatMinSpeech of speech and did not lose too many frames.
func (m *hatMeter) finishNet(c *hatCall, now time.Time) {
	if c.skip || c.frames == 0 {
		return
	}
	lost := int(m.netLost.Load() - c.lost0)
	if (c.fail+lost)*10 > c.frames+lost {
		return
	}
	sum, ok := c.acc.Summary(now)
	if !ok || c.acc.SpeechDuration() < HatMinSpeech || sum.P56Db <= audio.FloorDb {
		return
	}
	m.addRef(sum.P56Db)
	// A newly learned reference applies to the bridge from its next call.
	m.e.refreshBridgeLevels()
	m.e.hub.publish(Event{Kind: EventLevel, At: now})
}

// addRef keeps the level of one more call of another station.
func (m *hatMeter) addRef(p56 float64) {
	m.mu.Lock()
	m.refs = append(m.refs, p56)
	if len(m.refs) > HatRefN {
		m.refs = m.refs[len(m.refs)-HatRefN:]
	}
	m.mu.Unlock()
}

// reference is the level other stations are judged by: the median of the
// calls kept, rounded to 0.1 dB, once there are HatRefMinCalls of them, else
// HatDefaultRefDb. calls is how many are kept.
func (m *hatMeter) reference() (db float64, calls int, ready bool) {
	m.mu.Lock()
	refs := slices.Clone(m.refs)
	m.mu.Unlock()
	return refDb(refs)
}

func refDb(refs []float64) (float64, int, bool) {
	n := len(refs)
	if n < HatRefMinCalls {
		return HatDefaultRefDb, n, false
	}
	slices.Sort(refs)
	med := refs[n/2]
	if n%2 == 0 {
		med = (refs[n/2-1] + refs[n/2]) / 2
	}
	return math.Round(med*10) / 10, n, true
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

// snapshot is the check's state judged against the reference.
func (m *hatMeter) snapshot() HatLevel {
	m.mu.Lock()
	raw, voc, refs := slices.Clone(m.raw), m.vocoder, slices.Clone(m.refs)
	m.mu.Unlock()
	targetDb, calls, ready := refDb(refs)
	h := HatLevel{TargetDb: targetDb, RefDb: targetDb, RefCalls: calls, RefReady: ready, RefDefault: !ready,
		OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(),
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
	if n, ok := e.o.RF.(interface{ SetNetTap(func(rf.NetTapEvent)) }); ok {
		n.SetNetTap(e.hatLvl.netTap)
	}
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

// hatOffsetLocked is the makeup gain (dB, 0 to rf.MaxHatOffsetDb) of a DMR
// radio on a hat for the Bridge: the vocoder path's RX target (the AGC target
// the node levels to, -25 by default) minus the reference of other stations,
// so a radio at the reference level reaches the mode at the target and the
// mode's audio reaches the radio at the reference level. 0 without a DMR hat
// level check. Called with mu.
func (e *Engine) hatOffsetLocked() float64 {
	if e.hatLvl == nil {
		return 0
	}
	ref, _, _ := e.hatLvl.reference()
	return hatOffset(e.cfg.Station.Advanced.LevelsFor(PathVocoder, "").RxTargetDb, ref)
}

// hatOffset is target minus ref, clamped to 0..rf.MaxHatOffsetDb.
func hatOffset(targetDb, refDb float64) float64 { return rf.ClampHatOffset(targetDb - refDb) }

// bridgeLevelsLocked are the Bridge's levels for the path and codec,
// including the hat makeup gain. Called with mu.
func (e *Engine) bridgeLevelsLocked(path LevelPath, codec string) rf.Levels {
	l := bridgeLevels(e.params, path, codec)
	l.HatOffsetDb = e.hatOffsetLocked()
	return l
}

// refreshBridgeLevels gives the running Bridge the current levels, the hat
// offset among them. The Bridge applies a new offset from the next call.
func (e *Engine) refreshBridgeLevels() {
	b := e.bridgeRF.Load()
	if b == nil {
		return
	}
	e.mu.Lock()
	l := e.bridgeLevelsLocked(e.levelPathLocked(), e.levelCodecLocked())
	e.mu.Unlock()
	b.SetLevels(l)
}

// hatLevelLocked is HatLevelNow with mu held.
func (e *Engine) hatLevelLocked() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	h := e.hatLvl.snapshot()
	return &h
}

// hatTrendLocked is the trend of the check, "" without a DMR hat. Called with mu.
func (e *Engine) hatTrendLocked() string {
	if e.hatLvl == nil {
		return ""
	}
	return e.hatLvl.snapshot().Trend
}

// HatLevelNow is the level check's state, nil when the node has no DMR hat.
func (e *Engine) HatLevelNow() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	h := e.hatLvl.snapshot()
	return &h
}
