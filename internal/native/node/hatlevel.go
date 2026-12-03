package node

import (
	"context"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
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
// and compares it with a fixed target (HatDefaultRefDb). The copy is never
// forwarded.
//
// The measurement is off the hot path. The RF endpoint hands a copy of each
// frame to hatMeter.tap, which only does a non-blocking send into a small
// queue (a full queue drops the copy and counts it). One goroutine decodes
// from the queue. A slow vocoder, or none, can therefore only cost
// measurements, never delay a frame to the network. A transmission that lost
// more than a tenth of its frames to the queue or to failed decodes is not
// judged.
//
// Other stations are measured the same way, from the other direction: the RF
// endpoint copies the frames of the calls a DMR network (BrandMeister, TGIF,
// DMR+) sends to the radio (rf.Endpoint.SetNetTap) into a second bounded
// queue, and the same worker decodes them. Calls the node encoded itself
// (the Bridge, announcements, test tones), the Parrot's replay, calls to the
// echo talkgroup or a parrot target, and calls from the radio's own source ID
// never reach the tap, or are dropped here, so the median of those calls
// (othersDb) is other people's radios only. It is shown for comparison and
// drives nothing: hot radios bias it, so the target stays fixed.
//
// The DMR leveler (an option, MMDVMConfig.LevelerOn) evens out those same
// calls on their way to the hat. The RF endpoint reads the gain index level of
// each call's speech frames (not erasure, tone or silence frames, nor frames
// far below the call's loudest; rf.Endpoint.SetLeveler). After
// rf.LevelSpeechFrames of them (about 1 s) and again every that many, it asks
// hatMeter.level for a correction over the whole call so far, and applies the
// latest to the frames that follow through the modem driver's single gain
// adjuster (network.VoiceFrame.GainDb, added to the DMR receive level). The
// first decision may cut but not raise; a raise needs HatLevelBoostFrames
// speech frames, and later updates move at most HatLevelStepDb.

// The verdicts of a transmission against the target.
const (
	HatOK    = "ok"
	HatHot   = "hot"   // louder than the target
	HatQuiet = "quiet" // quieter than the target
)

// Constants of the check.
const (
	// HatOKDb is how far from the target a level may be and still be good.
	HatOKDb = 3.0
	// HatDefaultRefDb is the fixed target (P.56, dBov) of the check and the
	// leveler. PROVISIONAL: it is the field reading of one radio that sounds
	// clean and normal on the network (decoded by the software AMBE
	// vocoder), not a survey.
	HatDefaultRefDb = -38.0
	// HatDefaultGapDb is the offset P.56 minus the gain index reading
	// (GainReading.FramesPowDb) used by the leveler until the radio's own
	// calls give a mean: -76.5 dB over 7 calls, standard deviation 2.8.
	HatDefaultGapDb = -76.5
	// HatOwnGapMin is how many of the radio's own calls the leveler needs to
	// use their mean gap instead of HatDefaultGapDb.
	HatOwnGapMin = 3
	// HatLevelDeadbandDb is how far from the target an estimate may be and
	// the leveler still leaves the call alone.
	HatLevelDeadbandDb = 3.0
	// HatLevelMinDb and HatLevelMaxDb limit the leveler's correction.
	HatLevelMinDb = -24.0
	HatLevelMaxDb = 6.0
	// HatLevelBoostFrames is how many speech frames (about 2 s) a call needs
	// before the leveler may raise it; fewer count as no correction.
	HatLevelBoostFrames = 100
	// HatLevelBoostFloorDb is the estimated level below which the leveler
	// never raises a call: a kerchunk, an open mic or noise reads around -60
	// to -70 dBov and must not be boosted.
	HatLevelBoostFloorDb = -50.0
	// HatLevelStepDb is the most a later update may move the correction
	// from the one before it.
	HatLevelStepDb = 6.0
	// HatRefN is how many calls of other stations the median keeps.
	HatRefN = 20
	// HatMinSpeech is the least active speech a transmission needs to be
	// judged and kept in the history (shorter ones are kerchunks).
	HatMinSpeech = 2 * time.Second
	// HatTrendN is how many transmissions in a row must be hot, or quiet,
	// for the dashboard hint.
	HatTrendN = 3
	// HatHistoryN is how many results the history keeps.
	HatHistoryN = 5
	// HatOthersN is how many calls of other stations the "others" list shows.
	HatOthersN = 10
	// HatGapN is how many results of each kind the gap statistics cover (and
	// how many of each the meter keeps).
	HatGapN = 20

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

// HatGain is the experimental gain index reading of a call: the loudness
// read from the AMBE+2 frames' gain field without decoding (dmr.GainMeter),
// next to the decoded P.56 level. The scale is the decoder's log2 amplitude,
// not dBov, so GapDb has a constant offset; what matters is how steady it is.
type HatGain struct {
	// FramesDb is the mean frame level over every counted frame, silence
	// included, dB.
	FramesDb float64 `json:"framesDb"`
	// ActiveDb is the mean over the voice frames within 20 dB of the loudest,
	// dB (an approximation of speech only).
	ActiveDb float64 `json:"activeDb"`
	// ActivePowDb is the power-domain mean over the same frames, dB.
	ActivePowDb float64 `json:"activePowDb"`
	// GapDb is P56Db minus ActivePowDb.
	GapDb float64 `json:"gapDb"`
}

// HatOther is one call of another station that was measured.
type HatOther struct {
	At        time.Time `json:"at"`
	SrcID     uint32    `json:"srcId"`
	TG        uint32    `json:"tg"`
	P56Db     float64   `json:"p56Db"`
	SpeechSec float64   `json:"speechSec"`
	// LevelDb is the correction the DMR leveler applied to the call, dB (0
	// when it was off, the call was within the deadband, or it was too short).
	LevelDb float64 `json:"levelDb"`
	*HatGain
}

// HatGapStats summarizes gaps: count, mean, sample standard deviation (0 for
// fewer than two), smallest and largest, dB.
type HatGapStats struct {
	N      int     `json:"n"`
	MeanDb float64 `json:"meanDb"`
	SdDb   float64 `json:"sdDb"`
	MinDb  float64 `json:"minDb"`
	MaxDb  float64 `json:"maxDb"`
}

// HatGapSummary is the gap statistics over the last HatGapN results of the
// radio's own transmissions, of other stations' calls, and both.
type HatGapSummary struct {
	Own    HatGapStats `json:"own"`
	Others HatGapStats `json:"others"`
	All    HatGapStats `json:"all"`
}

// gapStats computes HatGapStats of gaps (not changed).
func gapStats(gaps []float64) HatGapStats {
	n := len(gaps)
	if n == 0 {
		return HatGapStats{}
	}
	var sum float64
	lo, hi := gaps[0], gaps[0]
	for _, g := range gaps {
		sum += g
		lo, hi = math.Min(lo, g), math.Max(hi, g)
	}
	mean := sum / float64(n)
	var sd float64
	if n > 1 {
		var ss float64
		for _, g := range gaps {
			ss += (g - mean) * (g - mean)
		}
		sd = math.Sqrt(ss / float64(n-1))
	}
	return HatGapStats{N: n, MeanDb: mean, SdDb: sd, MinDb: lo, MaxDb: hi}
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

func (s HatGapStats) rounded() HatGapStats {
	return HatGapStats{N: s.N, MeanDb: round1(s.MeanDb), SdDb: round1(s.SdDb), MinDb: round1(s.MinDb), MaxDb: round1(s.MaxDb)}
}

// hatGainOf is the gain reading of a finished call against its P.56 level,
// nil when the call had no active voice frame.
func hatGainOf(r dmr.GainReading, p56Db float64) *HatGain {
	if r.ActiveFrames == 0 {
		return nil
	}
	return &HatGain{FramesDb: r.FramesDb, ActiveDb: r.ActiveDb, ActivePowDb: r.FramesPowDb, GapDb: p56Db - r.FramesPowDb}
}

// rounded is the reading for the API: 0.1 dB.
func (g *HatGain) rounded() *HatGain {
	if g == nil {
		return nil
	}
	return &HatGain{FramesDb: round1(g.FramesDb), ActiveDb: round1(g.ActiveDb), ActivePowDb: round1(g.ActivePowDb), GapDb: round1(g.GapDb)}
}

// HatResult is one judged transmission.
type HatResult struct {
	At time.Time `json:"at"`
	// P56Db is the P.56 active speech level of the decoded audio, dBov.
	P56Db float64 `json:"p56Db"`
	// SpeechSec is the active speech heard, seconds.
	SpeechSec float64 `json:"speechSec"`
	// DeltaDb is P56Db minus the target: positive is too loud.
	DeltaDb float64 `json:"deltaDb"`
	// Verdict is HatOK, HatHot or HatQuiet (HatVerdict of DeltaDb).
	Verdict string `json:"verdict"`
	// The experimental gain index reading (absent without active frames).
	*HatGain
}

// HatLevel is the level check's state for GET /api/radio/input.
type HatLevel struct {
	// TargetDb is the fixed P.56 level (dBov) the radio is judged against
	// (HatDefaultRefDb), and the leveler's target.
	TargetDb float64 `json:"targetDb"`
	// OthersDb is the median P.56 level (dBov) of the last calls from other
	// stations, for comparison only (0 with OthersCalls 0); it changes no
	// advice, target or gain.
	OthersDb float64 `json:"othersDb"`
	// OthersCalls is how many calls the median covers (at most HatRefN).
	OthersCalls int `json:"othersCalls"`
	// LevelerOn is whether the DMR leveler is on.
	LevelerOn bool    `json:"levelerOn"`
	OKDb      float64 `json:"okDb"`
	// MinSpeechSec is the speech a transmission needs to be judged.
	MinSpeechSec float64 `json:"minSpeechSec"`
	// Vocoder is "ok" once a frame was decoded, "down" while the software
	// AMBE vocoder is not answering, and "" before the first frame.
	Vocoder string `json:"vocoder,omitempty"`
	// History is the last results, newest first, judged against TargetDb.
	History []HatResult `json:"history"`
	// Trend is HatHot or HatQuiet when the last three results agree.
	Trend string `json:"trend,omitempty"`
	// Others is the last HatOthersN measured calls of other stations, newest
	// first (EXPERIMENTAL, with GapStats).
	Others []HatOther `json:"others"`
	// GapStats is the gap between P.56 and the gain index reading over the
	// last HatGapN results (EXPERIMENTAL).
	GapStats HatGapSummary `json:"gapStats"`
}

// hatRaw is a judged transmission before it is compared with the target.
type hatRaw struct {
	at              time.Time
	p56Db, speechSc float64
	gain            *HatGain
}

// hatOtherRaw is a measured call of another station.
type hatOtherRaw struct {
	at              time.Time
	src, tg         uint32
	p56Db, speechSc float64
	levelDb         float64
	gain            *HatGain
}

// hatLevelRec is the correction the leveler gave a call of a slot.
type hatLevelRec struct {
	call   uint64
	db     float64 // the latest correction: the call's final one when it ends
	logged float64 // the last correction written to the log
}

type hatCall struct {
	call         uint64
	acc          *audio.RxAccum
	frames, fail int
	lost0        uint64
	last         time.Time
	skip         bool // an excluded call: not decoded, not kept
	slot         int
	src, tg      uint32
	gm           dmr.GainMeter // the experimental gain index reading
}

// hatMeter decodes copies of the radio's frames and keeps the results.
type hatMeter struct {
	e    *Engine
	jobs chan rf.TapEvent
	lost atomic.Uint64 // copies dropped because the queue was full

	netJobs chan rf.NetTapEvent // other stations' calls, for the reference
	netLost atomic.Uint64

	mu      sync.Mutex
	raw     []hatRaw      // oldest first, at most HatGapN (the history shows HatHistoryN)
	others  []hatOtherRaw // oldest first, at most HatGapN
	refs    []float64     // P.56 of the last other-station calls, oldest first, at most HatRefN
	vocoder string
	lvlOn   bool                // the DMR leveler is on
	lvl     map[int]hatLevelRec // the last correction given to a call, by slot

	// Worker state (only the worker goroutine touches these).
	calls     map[int]*hatCall
	netCalls  map[int]*hatCall
	fails     int
	downUntil time.Time
	once      sync.Once
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, jobs: make(chan rf.TapEvent, hatQueue), calls: map[int]*hatCall{},
		netJobs: make(chan rf.NetTapEvent, hatQueue), netCalls: map[int]*hatCall{}, lvl: map[int]hatLevelRec{}}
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
	// The frames are 49-bit AMBE+2 (no FEC), the form the driver's gain
	// adjuster takes, so they convert directly.
	c.gm.Add(dmr.AMBE(b))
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
			skip: ev.SrcID != 0 && ev.SrcID == ev.RadioID, src: ev.SrcID, tg: ev.TG, slot: ev.Slot}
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
	m.mu.Lock()
	var levelDb float64
	if r := m.lvl[c.slot]; r.call == c.call {
		levelDb = r.db
	}
	m.mu.Unlock()
	m.addOther(hatOtherRaw{at: now, src: c.src, tg: c.tg, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds(),
		levelDb: levelDb, gain: hatGainOf(c.gm.Result(), sum.P56Db)})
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

// addOther keeps one measured call of another station.
func (m *hatMeter) addOther(o hatOtherRaw) {
	m.mu.Lock()
	m.others = append(m.others, o)
	if len(m.others) > HatGapN {
		m.others = m.others[len(m.others)-HatGapN:]
	}
	m.mu.Unlock()
}

// othersMedian is the median of the P.56 levels of other stations' calls,
// rounded to 0.1 dB, and how many calls it covers (0, 0 with none). It is
// information only.
func othersMedian(refs []float64) (float64, int) {
	n := len(refs)
	if n == 0 {
		return 0, 0
	}
	refs = slices.Clone(refs)
	slices.Sort(refs)
	med := refs[n/2]
	if n%2 == 0 {
		med = (refs[n/2-1] + refs[n/2]) / 2
	}
	return math.Round(med*10) / 10, n
}

// setLeveler turns the DMR leveler on or off. It applies from the next call.
func (m *hatMeter) setLeveler(on bool) {
	m.mu.Lock()
	m.lvlOn = on
	m.mu.Unlock()
}

// ownGapLocked is the gap the leveler adds to a call's gain index reading to
// estimate its P.56 level: the mean gap of the radio's own calls with
// HatOwnGapMin or more of them, else HatDefaultGapDb. Called with mu.
func (m *hatMeter) ownGapLocked() float64 {
	var gaps []float64
	for _, r := range m.raw {
		if r.gain != nil {
			gaps = append(gaps, r.gain.GapDb)
		}
	}
	return levelGap(gaps)
}

// levelGap is the mean of the radio's own gaps, or HatDefaultGapDb with fewer
// than HatOwnGapMin.
func levelGap(own []float64) float64 {
	if len(own) < HatOwnGapMin {
		return HatDefaultGapDb
	}
	return gapStats(own).MeanDb
}

// levelDecision is the leveler's choice for a call whose speech frames have
// the gain index reading (power mean, dB) activePowDb: the estimated P.56
// level (activePowDb + gapDb) and the correction toward HatDefaultRefDb,
// clamped to HatLevelMinDb to HatLevelMaxDb, 0 inside the deadband. A
// boost needs HatLevelBoostFrames speech frames; with fewer, a positive
// result is 0 (a cut may apply from the first decision). An estimate below
// HatLevelBoostFloorDb is never raised either.
func levelDecision(activePowDb, gapDb float64, speechFrames int) (estDb, corrDb float64) {
	estDb = activePowDb + gapDb
	d := HatDefaultRefDb - estDb
	if math.Abs(d) < HatLevelDeadbandDb || (d > 0 && (speechFrames < HatLevelBoostFrames || estDb < HatLevelBoostFloorDb)) {
		return estDb, 0
	}
	return estDb, min(max(d, HatLevelMinDb), HatLevelMaxDb)
}

// level is the RF endpoint's leveler (rf.Endpoint.SetLeveler): the
// correction in dB for a network call, 0 with the leveler off. It is asked
// after every rf.LevelSpeechFrames speech frames of the call, with the reading
// over the whole call so far. The first answer may be any correction; each
// later one moves at most HatLevelStepDb from the one before. It runs in the
// endpoint's loop and must never block.
func (m *hatMeter) level(r rf.LevelRequest) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lvlOn {
		return 0
	}
	est, corr := levelDecision(r.ActivePowDb, m.ownGapLocked(), r.SpeechFrames)
	rec, again := m.lvl[r.Slot]
	again = again && rec.call == r.Call
	if again {
		corr = min(max(corr, rec.db-HatLevelStepDb), rec.db+HatLevelStepDb)
	}
	logged := rec.logged
	if !again || math.Abs(corr-logged) >= 1 {
		logged = corr
		m.e.log.Info("hat leveler", "slot", r.Slot, "speechFrames", r.SpeechFrames, "estimateDbov", round1(est), "correctionDb", round1(corr))
	}
	m.lvl[r.Slot] = hatLevelRec{call: r.Call, db: corr, logged: logged}
	return corr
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
	m.raw = append(m.raw, hatRaw{at: now, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds(),
		gain: hatGainOf(c.gm.Result(), sum.P56Db)})
	if len(m.raw) > HatGapN {
		m.raw = m.raw[len(m.raw)-HatGapN:]
	}
	m.mu.Unlock()
}

// snapshot is the check's state judged against the reference.
func (m *hatMeter) snapshot() HatLevel {
	m.mu.Lock()
	all, voc, refs, others, lvlOn := slices.Clone(m.raw), m.vocoder, slices.Clone(m.refs), slices.Clone(m.others), m.lvlOn
	m.mu.Unlock()
	raw := all[max(0, len(all)-HatHistoryN):]
	targetDb := HatDefaultRefDb
	othersDb, calls := othersMedian(refs)
	h := HatLevel{TargetDb: targetDb, OthersDb: othersDb, OthersCalls: calls, LevelerOn: lvlOn,
		OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(),
		Vocoder: voc, History: make([]HatResult, 0, len(raw)), Others: make([]HatOther, 0, min(len(others), HatOthersN))}
	verdicts := make([]string, 0, len(raw))
	for _, r := range raw {
		d := math.Round((r.p56Db-targetDb)*10) / 10
		v := HatVerdict(d)
		verdicts = append(verdicts, v)
		h.History = append(h.History, HatResult{At: r.at, P56Db: r.p56Db, SpeechSec: r.speechSc, DeltaDb: d, Verdict: v, HatGain: r.gain.rounded()})
	}
	h.Trend = HatTrend(verdicts)
	slices.Reverse(h.History)
	var ownGaps, otherGaps []float64
	for _, r := range all {
		if r.gain != nil {
			ownGaps = append(ownGaps, r.gain.GapDb)
		}
	}
	for _, o := range others {
		if o.gain != nil {
			otherGaps = append(otherGaps, o.gain.GapDb)
		}
	}
	h.GapStats = HatGapSummary{Own: gapStats(ownGaps).rounded(), Others: gapStats(otherGaps).rounded(),
		All: gapStats(append(slices.Clone(ownGaps), otherGaps...)).rounded()}
	for i := len(others) - 1; i >= 0 && len(h.Others) < HatOthersN; i-- {
		o := others[i]
		h.Others = append(h.Others, HatOther{At: o.at, SrcID: o.src, TG: o.tg, P56Db: o.p56Db, SpeechSec: o.speechSc, LevelDb: round1(o.levelDb), HatGain: o.gain.rounded()})
	}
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
	e.hatLvl.lvlOn = e.cfg.Station.Radio.MMDVM.Resolved().LevelerOn
	t.SetTap(e.hatLvl.tap)
	if n, ok := e.o.RF.(interface{ SetNetTap(func(rf.NetTapEvent)) }); ok {
		n.SetNetTap(e.hatLvl.netTap)
		if l, ok := e.o.RF.(interface {
			SetLeveler(func(rf.LevelRequest) float64)
		}); ok {
			l.SetLeveler(e.hatLvl.level)
		}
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
// the node levels to, -25 by default) minus the fixed target of the check
// (HatDefaultRefDb), so a radio at the target reaches the mode at the RX
// target and the mode's audio reaches the radio at the target. 0 without a
// DMR hat level check. Called with mu.
func (e *Engine) hatOffsetLocked() float64 {
	if e.hatLvl == nil {
		return 0
	}
	return hatOffset(e.cfg.Station.Advanced.LevelsFor(PathVocoder, "").RxTargetDb, HatDefaultRefDb)
}

// hatOffset is target minus ref (dB), clamped to 0..rf.MaxHatOffsetDb.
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
