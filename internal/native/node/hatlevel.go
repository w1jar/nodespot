package node

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Level check for a DMR, YSF or NXDN radio on an MMDVM hat.
//
// A DMR radio's AMBE frames pass to BrandMeister, TGIF, DMR+, YSF and NXDN
// untouched (and so do a YSF or NXDN hat's own frames), so the node cannot
// level them as audio (ASL, EchoLink, P25 and M17 are decoded by rf.Bridge,
// whose AGC levels the audio before it is encoded). To tell the user whether the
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
// DMR+) sends to a DMR hat, or the YSF or NXDN mode sends to a YSF or NXDN
// hat (rf.Endpoint.SetNetTap), into a second bounded queue, and the same
// worker decodes them. YSF, NXDN and DMR frames are the same 49-bit AMBE+2
// frames, so one meter reads them all. Announcements and test tones (the
// node's own audio), the Parrot's replay, calls to the echo
// talkgroup or a parrot target (the YSF parrot reflector, NXDN talkgroup 10),
// and calls from the radio's own source ID or callsign, or the station's own
// callsign or NXDN ID, never reach the tap, or are dropped here, so the median
// of those calls (othersDb) is other people's radios only. It is shown for comparison and
// drives nothing: hot radios bias it, so the target stays fixed.
//
// The leveler (an option, MMDVMConfig.LevelerOn) evens out those same
// calls on their way to the hat: DMR, YSF and NXDN calls alike, and the
// Bridge's (AllStar, EchoLink, P25, M17, see below). The RF endpoint reads the gain index level of
// each call's speech frames (not erasure, tone or silence frames, nor frames
// below dmr.SpeechFloorDb; rf.Endpoint.SetLeveler). After rf.LevelSpeechFrames
// of them (about 1 s) it asks hatMeter.level for a correction, and applies it
// to the frames that follow through the modem driver's single gain adjuster
// (network.VoiceFrame.GainDb, added to the DMR receive level; a YSF or NXDN
// hat has its own adjuster with no receive level). It asks once
// more after rf.LevelSettleFrames (about 3 s), and the answer then holds for
// the rest of the call, so the level does not drift. An early question at
// rf.LevelEarlyFrames (about 0.5 s) cuts a call already HatLevelEarlyDb over
// the target. The first decision may cut but not raise; a raise needs
// HatLevelBoostFrames speech frames. The refinement moves only when the new
// target differs by HatLevelStepDb: a cut in full, a raise by at most
// HatLevelStepDb.
//
// With the station memory on (MMDVMConfig.LevelerMemoryOn, the default) the
// node also remembers each station's estimated level by its DMR ID, its YSF
// callsign or its NXDN ID, each under the mode's own prefix (an exponential
// average over its calls, in memory only, at most HatMemoryMax stations in
// all). A call from a remembered station is leveled from its very first
// frame, from the header, and keeps that correction unless the live reading
// (at about 1 s and 3 s, or early) wants HatLevelStepDb or more more cut, when
// it switches to that; it is never raised above the remembered one. The
// call is still measured and its estimate joins the memory when it ends.
// Unknown stations decide, refine and lock as above.
//
// A Bridge call (NetTapEvent.Measure, LevelRequest.Bridge) is leveled the same
// way, with the same estimator, limits and per-frame gain, so every mode lands
// at the same level at the radio. It has no talker, so it never uses or writes
// the station memory: it decides by power or median like a new station. Its
// target is HatDefaultRefDb plus the trim (hatMeter.trimDb), the user's "Network
// on your radio" slider for the transcoded modes (advanced.txLevelDb, or the
// fixed level in Advanced), so at trim 0 it ends at HatDefaultRefDb like
// DMR and YSF. The trim is applied once, to the target: the Bridge's AGC already
// aims at -25 dBFS plus the trim, and its fixed makeup (hatOffsetLocked, 13 dB)
// takes the encoded level to about HatDefaultRefDb plus the trim minus a dB,
// so the leveler only trims that residual and keeps the slider's effect rather
// than undoing it. With the leveler off a Bridge call is only measured and
// logged ("hat level"), as before.
//
// The estimate is the median level of the speech frames plus the mean gap
// (P.56 minus median) of the radio's own calls, once HatMedianGapMin of them
// have one; until then it is the power mean plus the power gap
// (HatDefaultGapDb by default), so a fresh node is never miscalibrated.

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
	// HatMedianGapMin is how many of the radio's own calls the leveler needs
	// to estimate from the median reading plus their mean median gap instead
	// of from the power reading.
	HatMedianGapMin = 3
	// HatOwnCallsMin is how many calibrated own calls (each with a median
	// reading) the outgoing level suggestion needs.
	HatOwnCallsMin = HatMedianGapMin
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
	// HatLevelStepDb is the least a new target must differ from the current
	// correction for the refinement to move at all, and the most a refinement
	// may raise it (a cut is taken in full).
	HatLevelStepDb = 3.0
	// HatLevelEarlyDb is how far over the target the estimate at the early
	// mark (rf.LevelEarlyFrames, about half a second) must be for the leveler
	// to cut then. Early readings tend to read low (the decoder's gain
	// recursion starts at 0 at key-up), so one that is already this hot can be
	// trusted; anything less waits for the first decision.
	HatLevelEarlyDb = 10.0
	// HatHoldSpeech is how much active speech (decoded, P.56 gate open) a new
	// station's call needs before the leveler decides its level from the decoded
	// audio and lets the held speech go on the air (1 s). Silence does not
	// count: the hold starts at the call's first speech frame, so a station that
	// keys up and waits is not cut short. With less, the call waits for it, up
	// to rf.Config.LevelHoldMax (1.5 s after its first speech frame).
	HatHoldSpeech = time.Second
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
	// MedianDb is the median level of the voice frames above
	// dmr.SpeechFloorDb, dB (absent, 0, when there were none).
	MedianDb float64 `json:"medianDb,omitempty"`
	// MedianGapDb is P56Db minus MedianDb (absent with MedianDb).
	MedianGapDb float64 `json:"medianGapDb,omitempty"`

	median bool // MedianDb is a reading
}

// HatOther is one call of another station that was measured.
type HatOther struct {
	At time.Time `json:"at"`
	// Mode is HatModeDMR, HatModeYSF or HatModeNXDN, the mode of the call.
	Mode string `json:"mode"`
	// Src is the talker's callsign as the network sent it, on YSF (where
	// SrcID is 0).
	Src       string  `json:"src,omitempty"`
	SrcID     uint32  `json:"srcId"`
	TG        uint32  `json:"tg"`
	P56Db     float64 `json:"p56Db"`
	SpeechSec float64 `json:"speechSec"`
	// LevelDb is the correction the leveler applied to the call, dB (0
	// when it was off, the call was within the deadband, or it was too short).
	LevelDb float64 `json:"levelDb"`
	// FromMemory is set when the correction came from the station memory
	// at the call's first frame and was held for the whole call.
	FromMemory bool `json:"fromMemory,omitempty"`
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

// gapSummary is the statistics of the radio's own gaps, other stations' gaps
// and both, rounded for the API.
func gapSummary(own, others []float64) HatGapSummary {
	return HatGapSummary{Own: gapStats(own).rounded(), Others: gapStats(others).rounded(),
		All: gapStats(append(slices.Clone(own), others...)).rounded()}
}

// hatGainOf is the gain reading of a finished call against its P.56 level,
// nil when the call had no active voice frame.
func hatGainOf(r dmr.GainReading, p56Db float64) *HatGain {
	if r.ActiveFrames == 0 {
		return nil
	}
	g := &HatGain{FramesDb: r.FramesDb, ActiveDb: r.ActiveDb, ActivePowDb: r.FramesPowDb, GapDb: p56Db - r.FramesPowDb}
	if r.MedianFrames > 0 {
		g.MedianDb, g.MedianGapDb, g.median = r.MedianDb, p56Db-r.MedianDb, true
	}
	return g
}

// rounded is the reading for the API: 0.1 dB.
func (g *HatGain) rounded() *HatGain {
	if g == nil {
		return nil
	}
	return &HatGain{FramesDb: round1(g.FramesDb), ActiveDb: round1(g.ActiveDb), ActivePowDb: round1(g.ActivePowDb), GapDb: round1(g.GapDb),
		MedianDb: round1(g.MedianDb), MedianGapDb: round1(g.MedianGapDb), median: g.median}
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
	// LevelerOn is whether the leveler is on.
	LevelerOn bool `json:"levelerOn"`
	// OutLevelDb is the outgoing level now (mmdvm.outLevelDb), dB.
	OutLevelDb float64 `json:"outLevelDb"`
	// MemoryOn is whether the leveler remembers each station's level
	// (mmdvm.levelerMemoryOn), and MemoryStations how many it remembers now.
	MemoryOn       bool    `json:"memoryOn"`
	MemoryStations int     `json:"memoryStations"`
	OKDb           float64 `json:"okDb"`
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
	// MedianGapStats is the same for the median reading (P.56 minus
	// MedianDb), over the calls that have one (EXPERIMENTAL).
	MedianGapStats HatGapSummary `json:"medianGapStats"`
	// OwnDb is the level of the radio's own transmissions on the target scale
	// (P.56 dBov, as the radio sent them, before any outgoing level): the mean
	// of its calibrated calls. Absent with fewer than HatOwnCallsMin of them.
	OwnDb *float64 `json:"ownDb,omitempty"`
	// OutSuggestDb is the outgoing level (mmdvm.outLevelDb) that would bring
	// OwnDb to TargetDb: TargetDb minus OwnDb, rounded to 0.5 dB and limited to
	// rf.MinOutLevelDb..rf.MaxOutLevelDb. Absent with OwnDb.
	OutSuggestDb *float64 `json:"outSuggestDb,omitempty"`
	// Recorder is the call recorder of the level review (mmdvm.recordCalls).
	Recorder RecorderStatus `json:"recorder"`
}

// ownLevel is the level of the radio's own transmissions on the target scale
// from the calls that carry a median reading, and how many that is: the
// leveler's own calibration read the other way. It estimates another station's
// call as its median reading plus the mean median gap (P.56 minus median) of
// these calls, so for the radio itself the estimate is the mean of the medians
// plus the mean gap, which is the mean of the calls' P.56 levels. Taken from
// the raw results, which are measured on the frames as the radio sent them
// (the RF tap sees them before the outgoing level), so the figure does not
// move with the outgoing level. ok is false with fewer than HatOwnCallsMin
// calls.
func ownLevel(raw []hatRaw) (db float64, n int, ok bool) {
	var med, gap []float64
	for _, r := range raw {
		if r.gain != nil && r.gain.median {
			med, gap = append(med, r.gain.MedianDb), append(gap, r.gain.MedianGapDb)
		}
	}
	if len(med) < HatOwnCallsMin {
		return 0, len(med), false
	}
	return gapStats(med).MeanDb + gapStats(gap).MeanDb, len(med), true
}

// outSuggest is the outgoing level that brings an own level of ownDb to
// HatDefaultRefDb: the difference rounded to 0.5 dB and limited to the range
// of the setting.
func outSuggest(ownDb float64) float64 {
	return rf.ClampOutLevel(HatDefaultRefDb - ownDb)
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
	mode, call      string
	src, tg         uint32
	p56Db, speechSc float64
	levelDb         float64
	fromMemory      bool
	gain            *HatGain
}

// hatLevelRec is the correction the leveler gave a call of a slot.
type hatLevelRec struct {
	call uint64
	db   float64 // the latest correction: the call's final one when it ends
	est  float64 // the latest estimate of the call's P.56 level, dBov
	// targetDb is the level the correction aims at (HatDefaultRefDb, plus the
	// trim for a Bridge call).
	targetDb float64
	has      bool // est is set (the leveler was asked)
	mem      bool // the correction came from the station memory
	// What the call's log line (finishNet) reports: the estimate and
	// estimator the final correction rests on, and whether it was refined.
	by      string
	estUsed float64
	refined bool
	// early is set when the call was cut at the early mark.
	early bool
	// memDb and memEst are what the station memory gave at the call header
	// (mem set): its correction, which the call is never raised above, and
	// the estimate it rests on.
	memDb, memEst float64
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
	mode, from   string        // the leveler's mode (HatMode*) and the YSF callsign as sent
	key          string        // the station's memory key ("" for none)
	network      string        // the mode name the call came through (the recorder's)
	lostSeen     uint64        // netLost at the last frame (the recorder's)
	started      time.Time     // the first frame's time (the recorder's)
	measure      bool          // a Bridge call: leveled with no memory, or only measured and logged when the leveler is off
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
	rec     *hatRecorder        // the call recorder of the level review
	rev     *reviewer           // the level review's audio cache and ratings
	par     LevelParams         // the live settings: always the defaults
	lvlOn   bool                // the leveler is on
	outDb   float64             // the outgoing level, dB (shown only)
	memOn   bool                // the leveler remembers stations
	mem     *hatMemory          // the stations' remembered levels
	ownCall string              // the station's own callsign (StationCall), "" unset
	ownNXDN uint32              // the station's own NXDN ID, 0 unset
	lvl     map[int]hatLevelRec // the last correction given to a call, by slot
	baseDb  float64             // the DMR receive level the driver adds to a correction (0 on a YSF or NXDN hat)
	trimDb  float64             // the transcoded modes' trim, dB, added to HatDefaultRefDb for a Bridge call
	// hold and dec are the decoder's side of a new station's hold (see
	// holdBegin), by slot: written by the worker as it decodes, read by the
	// endpoint's loop.
	hold map[int]*hatHold
	dec  map[int]hatDec

	// Worker state (only the worker goroutine touches these).
	calls     map[int]*hatCall
	netCalls  map[int]*hatCall
	fails     int
	downUntil atomic.Int64 // unix nanoseconds: no decoding until then (the worker sets it, holdBegin reads it)
	noVoc     atomic.Bool  // the last decode found no vocoder
	once      sync.Once
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, jobs: make(chan rf.TapEvent, hatQueue), calls: map[int]*hatCall{},
		netJobs: make(chan rf.NetTapEvent, hatQueue), netCalls: map[int]*hatCall{}, lvl: map[int]hatLevelRec{}, mem: newHatMemory(HatMemoryMax),
		hold: map[int]*hatHold{}, dec: map[int]hatDec{}, par: DefaultLevelParams(),
		rec: newHatRecorder(e.o.StateDir, e.log), rev: newReviewer()}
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
func (m *hatMeter) add(ctx context.Context, c *hatCall, b [vocoder.AMBEBytes]byte, now time.Time) (decoded bool) {
	c.last = now
	c.frames++
	// The frames are 49-bit AMBE+2 (no FEC), the form the driver's gain
	// adjuster takes, so they convert directly.
	c.gm.Add(dmr.AMBE(b))
	if c.measure {
		return true // read from the gain index alone: no decoding
	}
	pcm, ok := m.decode(ctx, b, now)
	if !ok {
		c.fail++
		return false
	}
	f := audio.Frame(pcm)
	c.acc.Add(&f, &f, 0, 0, false)
	return true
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
		// A call from the node itself (its callsign or NXDN ID) is not another
		// station either.
		c = &hatCall{call: ev.Call, acc: audio.NewRxAccum(), lost0: m.netLost.Load(), measure: ev.Measure,
			skip: !ev.Measure && (ev.Echo || ev.SrcID != 0 && ev.SrcID == ev.RadioID || m.own(ev.Mode, ev.Src, ev.SrcID)),
			src:  ev.SrcID, tg: ev.TG, slot: ev.Slot, mode: hatModeOf(ev.Mode), from: ev.Src, key: hatStationKey(ev.Mode, ev.Src, ev.SrcID),
			network: ev.Mode, lostSeen: m.netLost.Load(), started: now}
		if c.measure {
			// The Bridge's mode is named after the linked mode ("allstar"), "bridge" when unknown; it has no station memory key (no reliable talker).
			c.mode, c.key = ev.Mode, ""
			if c.mode == "" {
				c.mode = "bridge"
			}
			c.gm.SkipVoice = rf.LevelSkipFrames // as the leveler reads a call
		}
		m.netCalls[ev.Slot] = c
		if c.skip {
			reason := "own call"
			if ev.Echo {
				reason = "echo or parrot"
			}
			m.e.log.Debug("hat leveler: call skipped", "slot", ev.Slot, "mode", c.mode, "reason", reason)
		}
	}
	c.last = now
	if c.skip {
		return
	}
	ok := m.add(ctx, c, ev.Frame, now)
	m.publish(c, now, ok)
	m.recFrame(c, ev.Frame)
}

// decode decodes one frame with the software AMBE vocoder, with a backoff
// while it does not answer (or is not there), so a missing vocoder costs
// nothing.
func (m *hatMeter) decode(ctx context.Context, b [vocoder.AMBEBytes]byte, now time.Time) ([vocoder.PCMSamples]int16, bool) {
	var none [vocoder.PCMSamples]int16
	if now.UnixNano() < m.downUntil.Load() {
		return none, false
	}
	voc := m.e.ambeVocoder()
	m.noVoc.Store(voc == nil)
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
			m.downUntil.Store(now.Add(hatBackoff).UnixNano())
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
	if m.e.hatOutStale(now) {
		m.e.wg.Add(1)
		go func() { defer m.e.wg.Done(); m.e.HatOutEnd(m.e.ctx) }()
	}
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
	defer m.dropHold(c)
	if c.skip {
		return
	}
	// The call's P.56 level as the audio arrived, for the log line and the
	// reference. A Bridge call is read from the gain index alone and never
	// decoded, so it has none.
	sum, ok := c.acc.Summary(now)
	ok = ok && c.acc.SpeechDuration() >= HatMinSpeech && sum.P56Db > audio.FloorDb
	if c.measure {
		// Leveled (the leveler was asked and logs its one line), or, with the
		// leveler off, measured only. Never remembered, never in the history.
		if !m.logLevel(c, sum.P56Db, ok) {
			m.logMeasured(c)
		}
		return
	}
	m.logLevel(c, sum.P56Db, ok)
	if c.frames == 0 {
		return
	}
	m.recEnd(c, sum.P56Db, ok)
	lost := int(m.netLost.Load() - c.lost0)
	good := (c.fail+lost)*10 <= c.frames+lost
	// The memory takes the real level when the decoded audio is good.
	m.remember(c, sum.P56Db, ok && good)
	if !good || !ok {
		return
	}
	m.mu.Lock()
	var levelDb float64
	var fromMem bool
	if r := m.lvl[c.slot]; r.call == c.call {
		levelDb, fromMem = r.db, r.mem
	}
	m.mu.Unlock()
	m.addOther(hatOtherRaw{at: now, mode: c.mode, call: c.from, src: c.src, tg: c.tg, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds(),
		levelDb: levelDb, fromMemory: fromMem, gain: hatGainOf(c.gm.Result(), sum.P56Db)})
	// The others' median counts the call last, so a reader that sees it also
	// sees the call in the list.
	m.addRef(sum.P56Db)
	m.e.hub.publish(Event{Kind: EventLevel, At: now})
}

// logLevel writes the one Info line of a leveled call, at its end: who, how
// it was decided, the final correction and whether the total cut hit the
// limit. A call the leveler was never asked about (it ended before the first
// decision, or the leveler was off) logs nothing and gives false.
//
// callDbov is the whole call's P.56 level as the audio arrived (before any
// correction), given with hasCall; with too little speech, or for a call that
// was not decoded, both it and outDbov are left out. outDbov is the call's
// level after the final correction: callDbov plus r.db. It is approximate
// when the correction changed during the call (the early, first and settle
// answers each applied to the frames after them), since it takes the last
// correction for the whole call. early is whether the call was cut at the
// early mark; for a remembered station memoryDb is the correction the memory
// gave at the header, and by is "memory" while the call kept it, else the
// estimator of the live reading that overrode it.
func (m *hatMeter) logLevel(c *hatCall, callDb float64, hasCall bool) bool {
	m.mu.Lock()
	r, ok := m.lvl[c.slot]
	base := m.baseDb
	var heldMs int64
	if h := m.hold[c.slot]; h != nil && h.call == c.call {
		heldMs = h.held.Milliseconds()
	}
	m.mu.Unlock()
	if !ok || r.call != c.call || r.by == "" {
		return false
	}
	caller := c.key
	if i := strings.IndexByte(caller, ':'); i >= 0 {
		caller = caller[i+1:]
	}
	args := []any{"slot", c.slot, "mode", c.mode, "caller", caller, "by", r.by,
		"estimateDbov", round1(r.estUsed), "targetDb", round1(r.targetDb), "correctionDb", round1(r.db), "refined", r.refined, "capped", base+r.db < HatLevelMinDb}
	if hasCall {
		args = append(args, "callDbov", round1(callDb), "outDbov", round1(callDb+r.db))
	}
	args = append(args, "early", r.early, "heldMs", heldMs)
	if r.mem {
		args = append(args, "memoryDb", round1(r.memDb))
	}
	m.e.log.Info("hat leveler", args...)
	return true
}

// hatFrameSec is the length of one AMBE+2 voice frame, seconds.
const hatFrameSec = 0.02

// logMeasured writes the one Info line of a Bridge call at its end when the
// leveler was off: the same estimate the leveler would decide on (the gain
// index reading plus the radio's own gaps, on frames before the hat's level
// shift), when the call had as much speech as the leveler's first decision
// needs. Nothing is leveled, remembered or shown in the history.
func (m *hatMeter) logMeasured(c *hatCall) {
	r := c.gm.Result()
	if r.MedianFrames < rf.LevelSpeechFrames {
		return
	}
	m.mu.Lock()
	est, by := m.levelEstimateLocked(rf.LevelRequest{ActivePowDb: r.FramesPowDb, MedianDb: r.MedianDb, SpeechFrames: r.MedianFrames})
	m.mu.Unlock()
	m.e.log.Info("hat level", "slot", c.slot, "mode", c.mode, "estimateDbov", round1(est), "by", by,
		"speechSec", round1(float64(r.MedianFrames)*hatFrameSec))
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

// setTrim sets the transcoded modes' trim (dB): what a Bridge call's target
// sits above HatDefaultRefDb. It applies at the call's next decision.
func (m *hatMeter) setTrim(db float64) {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		db = 0
	}
	m.mu.Lock()
	m.trimDb = db
	m.mu.Unlock()
}

// hatTrim is the trim of the transcoded modes in a: the network to radio AGC
// target (advanced.txLevelDb, or the fixed level) above its default. The
// Bridge's AGC aims at that target, so a leveler aiming at HatDefaultRefDb
// plus the same number keeps the slider's effect instead of undoing it.
func hatTrim(a Advanced) float64 {
	return a.Levels(PathVocoder).TxTargetDb - TargetToRadioDb
}

// setOut sets the outgoing level the snapshot shows (the RF endpoint applies it).
func (m *hatMeter) setOut(db float64) {
	m.mu.Lock()
	m.outDb = db
	m.mu.Unlock()
}

// setBase sets the DMR receive level (dB, 0 or less) that the driver adds to
// every correction, 0 on a YSF or NXDN hat. The call's log line uses it to
// report whether the total cut hit the limit.
func (m *hatMeter) setBase(db float64) {
	m.mu.Lock()
	m.baseDb = min(db, 0)
	m.mu.Unlock()
}

// setOwn sets the station's own callsign and NXDN ID: a YSF call from that
// callsign, or an NXDN call from that ID, is the node's own and is not
// leveled nor measured as another station's. It applies from the next call.
func (m *hatMeter) setOwn(call string, nxdnID uint32) {
	m.mu.Lock()
	m.ownCall, m.ownNXDN = rf.StationCall(call), nxdnID
	m.mu.Unlock()
}

// own reports whether a network call of the mode called name from src or id
// is the station's own (see setOwn).
func (m *hatMeter) own(name, src string, id uint32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ownLocked(name, src, id)
}

// ownLocked is own with mu held.
func (m *hatMeter) ownLocked(name, src string, id uint32) bool {
	switch hatModeOf(name) {
	case HatModeYSF:
		return m.ownCall != "" && rf.StationCall(src) == m.ownCall
	case HatModeNXDN:
		return m.ownNXDN != 0 && id == m.ownNXDN
	}
	return false
}

// setMemory turns the station memory on or off. It applies from the next
// call; the memory itself is kept while it is off.
func (m *hatMeter) setMemory(on bool) {
	m.mu.Lock()
	m.memOn = on
	m.mu.Unlock()
}

// forget empties the station memory and returns how many stations it held.
func (m *hatMeter) forget() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.mem.len()
	m.mem.clear()
	return n
}

// remember adds the level of a finished call to its station's remembered
// level, with the leveler and the memory on: the call's decoded P.56 level
// (p56Db, when decoded is set: the call had enough speech and decoded well),
// which is the real level, else the leveler's last estimate when it was asked
// about the call (at least rf.LevelSpeechFrames speech frames, or a decision
// from decoded audio). The memory is in memory only, so there is nothing to
// migrate: an earlier build's entries were estimates, but they are gone at a
// restart, and a station's entry is averaged with each call heard.
func (m *hatMeter) remember(c *hatCall, p56Db float64, decoded bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.lvl[c.slot]
	if !m.lvlOn || !m.memOn || c.key == "" || r.call != c.call {
		return
	}
	switch {
	case decoded:
		m.mem.update(c.key, p56Db)
	case r.has:
		m.mem.update(c.key, r.est)
	}
}

// levelStart is the RF endpoint's header hook (rf.Endpoint.SetLevelStart):
// the correction of a call from a remembered station, from its remembered
// estimate (the same rules as any decision: deadband, -24 to +6, never
// raised below the floor, a raise allowed at once), and true; false for an
// unknown station, with the leveler or the memory off. It runs in the
// endpoint's loop and must never block.
func (m *hatMeter) levelStart(l rf.LevelStart) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hatStationKey(l.Mode, l.Src, l.SrcID)
	if !m.lvlOn || !m.memOn || key == "" || m.ownLocked(l.Mode, l.Src, l.SrcID) {
		return 0, false
	}
	est, ok := m.mem.get(key)
	if !ok {
		return 0, false
	}
	corr, rec := memoryStart(m.par, l.Call, est)
	m.lvl[l.Slot] = rec
	m.e.log.Debug("hat leveler: decision", "slot", l.Slot, "mode", hatModeOf(l.Mode), "by", "memory", "estimateDbov", round1(est), "correctionDb", round1(corr))
	return corr, true
}

// hatHold is a new station's call that the endpoint holds off the air for a
// decision from decoded audio (rf.LevelHold). The endpoint's loop starts it
// (holdBegin) and polls it (holdPoll); the worker, as it decodes the call's
// frames, fills in the decision (publish). Both sides go through the meter's
// lock only for a few assignments, so neither ever waits on the other.
type hatHold struct {
	call   uint64
	lostAt uint64 // netLost at the header: a frame lost after it means the meter is behind
	// ready is set with the decision: the correction toward the target at the
	// decoded P.56 level p56 (boost allowed, see publish). failed is set when
	// a frame did not decode (no vocoder, a timeout), so the endpoint falls
	// back to the estimate at once.
	ready, failed bool
	db, p56       float64
	held          time.Duration // how long the endpoint held the call (holdDone)
}

// hatDec is the worker's latest reading of a network call decoded so far, by
// slot, for the questions at the 1 s and 3 s marks (see decodedLocked).
type hatDec struct {
	call   uint64
	p56    float64
	speech time.Duration // decoded active speech
	usable bool          // enough decoded well, with no frame lost to the queue
	lostAt uint64        // netLost the call counts from
}

// holdBegin is rf.LevelHold.Begin: the call of a station with no remembered
// level is held for a decoded decision, unless the leveler is off, it is the
// node's own call, or the vocoder is known to be down or missing (then the
// estimate decides at once). Runs in the endpoint's loop: must not block.
func (m *hatMeter) holdBegin(l rf.LevelStart) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lvlOn || m.ownLocked(l.Mode, l.Src, l.SrcID) || m.noVoc.Load() || m.e.now().UnixNano() < m.downUntil.Load() {
		return false
	}
	m.hold[l.Slot] = &hatHold{call: l.Call, lostAt: m.netLost.Load()}
	delete(m.dec, l.Slot)
	return true
}

// holdPoll is rf.LevelHold.Poll: the decision once the worker has made it
// (it then becomes the call's correction, "decoded"), or a fallback when the
// decoder failed or the queue dropped a frame of the call. Runs in the
// endpoint's loop: must not block.
func (m *hatMeter) holdPoll(slot int, call uint64) rf.HoldPoll {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hold[slot]
	switch {
	case h == nil || h.call != call:
		return rf.HoldPoll{Fallback: true}
	case h.ready:
		m.lvl[slot] = decodedStart(m.par, call, h.db, h.p56)
		m.e.log.Debug("hat leveler: decision", "slot", slot, "by", "decoded", "estimateDbov", round1(h.p56), "targetDb", round1(HatDefaultRefDb), "correctionDb", round1(h.db))
		return rf.HoldPoll{Ready: true, Db: h.db}
	case h.failed || m.netLost.Load() > h.lostAt:
		return rf.HoldPoll{Fallback: true}
	}
	return rf.HoldPoll{}
}

// holdDone is rf.LevelHold.Done: how long the call was held, for its log line.
func (m *hatMeter) holdDone(slot int, call uint64, held time.Duration) {
	m.mu.Lock()
	if h := m.hold[slot]; h != nil && h.call == call {
		h.held = held
	}
	m.mu.Unlock()
}

// dropHold forgets the decoder-side state of a finished call.
func (m *hatMeter) dropHold(c *hatCall) {
	m.mu.Lock()
	if h := m.hold[c.slot]; h != nil && h.call == c.call {
		delete(m.hold, c.slot)
	}
	if d, ok := m.dec[c.slot]; ok && d.call == c.call {
		delete(m.dec, c.slot)
	}
	m.mu.Unlock()
}

// publish records what the worker has decoded of a network call after one
// more frame (ok: it decoded), for the hold's decision and for the later
// marks. A held call is decided once it has HatHoldSpeech of decoded speech:
// the correction toward HatDefaultRefDb at its P.56 so far, allowed to raise
// up to HatLevelMaxDb (the level is decoded, so no HatLevelBoostFrames wait;
// the floor still applies). A frame that did not decode fails the hold.
func (m *hatMeter) publish(c *hatCall, now time.Time, ok bool) {
	if c.measure {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hold[c.slot]
	if h != nil && h.call != c.call {
		h = nil
	}
	lostAt := c.lost0
	if h != nil {
		lostAt = h.lostAt
	}
	d := readDec(c.acc, now, c.call, lostAt, c.frames, c.fail, m.netLost.Load() == lostAt)
	m.dec[c.slot] = d
	if h == nil || h.ready || h.failed {
		return
	}
	switch {
	case !ok || m.netLost.Load() > h.lostAt:
		h.failed = true
	default:
		if ready, db := m.par.holdDecision(d); ready {
			h.ready, h.p56, h.db = true, d.p56, db
		}
	}
}

// decodedLocked is the decoded P.56 level (dBov) of the call a question r is
// about, when the worker has enough of it: at least HatHoldSpeech and half of
// the speech the question's mark stands for, decoded well, and no frame of the
// call lost to the queue (the meter is not behind). Not for an early question
// or a Bridge call (never decoded). Called with mu.
func (m *hatMeter) decodedLocked(r rf.LevelRequest) (float64, bool) {
	d, ok := m.dec[r.Slot]
	if !ok {
		return 0, false
	}
	return m.par.readFor(d, r, m.netLost.Load() == d.lostAt)
}

// levelEstimateLocked is the leveler's estimate of a call's P.56 level (dBov)
// from the readings so far, and which estimator gave it: "median" (the median
// reading plus the mean median gap of the radio's own calls) once
// HatMedianGapMin of them have one, else "power" (the power reading plus
// their mean power gap, HatDefaultGapDb with fewer than HatOwnGapMin).
// Called with mu.
func (m *hatMeter) levelEstimateLocked(r rf.LevelRequest) (estDb float64, by string) {
	pow, med, hasMed := m.ownGapsLocked()
	return levelEstimateGap(r, pow, med, hasMed)
}

// ownGapsLocked is what the estimate takes from the radio's own calls: the
// power gap, the median gap and whether there are enough median readings to
// use it. Called with mu.
func (m *hatMeter) ownGapsLocked() (pow, med float64, hasMed bool) {
	var powGaps, medGaps []float64
	for _, o := range m.raw {
		if o.gain == nil {
			continue
		}
		powGaps = append(powGaps, o.gain.GapDb)
		if o.gain.median {
			medGaps = append(medGaps, o.gain.MedianGapDb)
		}
	}
	pow = levelGap(powGaps)
	if len(medGaps) >= HatMedianGapMin {
		return pow, gapStats(medGaps).MeanDb, true
	}
	return pow, 0, false
}

// levelEstimate is the estimate from a request and the gaps of the radio's own
// calls (see levelEstimateLocked).
func levelEstimate(r rf.LevelRequest, powGaps, medGaps []float64) (float64, string) {
	if len(medGaps) >= HatMedianGapMin {
		return levelEstimateGap(r, 0, gapStats(medGaps).MeanDb, true)
	}
	return levelEstimateGap(r, levelGap(powGaps), 0, false)
}

// levelEstimateGap is the estimate from a request, the mean power gap and,
// with hasMed, the mean median gap of the radio's own calls. The live leveler
// and the replay of a recorded call both estimate this way.
func levelEstimateGap(r rf.LevelRequest, powGap, medGap float64, hasMed bool) (float64, string) {
	if hasMed {
		return r.MedianDb + medGap, "median"
	}
	return r.ActivePowDb + powGap, "power"
}

// levelGap is the mean of the radio's own gaps, or HatDefaultGapDb with fewer
// than HatOwnGapMin.
func levelGap(own []float64) float64 {
	if len(own) < HatOwnGapMin {
		return HatDefaultGapDb
	}
	return gapStats(own).MeanDb
}

// levelCorrection is the correction toward HatDefaultRefDb (see
// levelCorrectionTo).
func levelCorrection(estDb float64, speechFrames int) float64 {
	return levelCorrectionTo(HatDefaultRefDb, estDb, speechFrames)
}

// levelCorrectionTo is the correction toward targetDb at the default
// settings (see LevelParams.correctionTo).
func levelCorrectionTo(targetDb, estDb float64, speechFrames int) float64 {
	return DefaultLevelParams().correctionTo(targetDb, estDb, speechFrames)
}

// levelRefine is the refinement at the default settings (see LevelParams.refine).
func levelRefine(first, target float64) float64 {
	return DefaultLevelParams().refine(first, target)
}

// level is the RF endpoint's leveler (rf.Endpoint.SetLeveler): the
// correction in dB for a network call, 0 with the leveler off. It is asked
// three times per call, at speech frame marks:
//
//   - Early (r.Early, rf.LevelEarlyFrames, about 0.5 s): it cuts only a call
//     whose estimate is at least HatLevelEarlyDb over the target (a call from
//     memory: and that wants at least HatLevelStepDb more cut than the
//     memory gave), by the full correction. Otherwise it returns the current
//     correction (0, or the memory's) and does not count as a decision. Early
//     readings tend to read low, so one that is already very hot is trusted.
//   - First (rf.LevelSpeechFrames, about 1 s): the first decision, when any
//     correction may apply (a boost only with HatLevelBoostFrames speech
//     frames). After an early cut it decides fresh, but may ease that cut by
//     at most HatLevelStepDb (see levelRefine).
//   - Settle (rf.LevelSettleFrames, about 3 s): a refinement by levelRefine
//     (a cut of HatLevelStepDb or more in full, a raise by at most
//     HatLevelStepDb, nothing for less than HatLevelStepDb). The endpoint then
//     holds that correction.
//
// A call from memory (rec.mem, the correction of the station at the header)
// follows the same two rules at the first and settle marks: a live correction
// at least HatLevelStepDb lower than the remembered one replaces it (by is
// then the live estimator, refined is set, and the log line keeps memoryDb);
// otherwise the remembered correction stays, and a call is never raised above
// it. Its estimate is kept either way, for the memory when the call ends. A
// Bridge call (r.Bridge) aims at HatDefaultRefDb plus the trim (read now, so a
// slider change applies at the next question), and never takes a remembered
// level; with the leveler off it gets 0 and is only measured. It runs in the
// endpoint's loop and must never block.
func (m *hatMeter) level(r rf.LevelRequest) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lvlOn || !r.Bridge && m.ownLocked(r.Mode, r.Src, r.SrcID) {
		m.e.log.Debug("hat leveler: call skipped", "slot", r.Slot, "mode", hatModeOf(r.Mode), "reason", map[bool]string{true: "own call", false: "leveler off"}[m.lvlOn])
		return 0
	}
	est, by := m.levelEstimateLocked(r)
	if p56, ok := m.decodedLocked(r); ok {
		// The decoded audio's own level, which the gain index only estimates.
		est, by = p56, "decoded"
	}
	rec, has := m.lvl[r.Slot]
	corr, rec, decision := decideLevel(m.par, levelAsk{req: r, est: est, by: by, trimDb: m.trimDb, rec: rec, hasRec: has})
	if !decision {
		return corr
	}
	if r.Early {
		m.e.log.Debug("hat leveler: decision", "slot", r.Slot, "mode", hatModeOf(r.Mode), "speechFrames", r.SpeechFrames, "by", by, "estimateDbov", round1(est), "targetDb", round1(rec.targetDb), "correctionDb", round1(corr), "early", true)
	} else {
		m.e.log.Debug("hat leveler: decision", "slot", r.Slot, "mode", hatModeOf(r.Mode), "speechFrames", r.SpeechFrames, "by", rec.by, "estimateDbov", round1(est), "targetDb", round1(rec.targetDb), "correctionDb", round1(corr), "refined", rec.refined)
	}
	m.lvl[r.Slot] = rec
	return corr
}

// finish turns a finished call into the last transmission (any with half a
// second of speech) and, with HatMinSpeech of it, a history result. A call
// that lost too many frames is dropped: its level would read too low.
func (m *hatMeter) finish(c *hatCall, now time.Time) {
	lost := int(m.lost.Load() - c.lost0)
	if c.frames == 0 {
		return
	}
	if (c.fail+lost)*10 > c.frames+lost {
		m.e.hatOutTake(0, 0, true)
		return
	}
	sum, ok := c.acc.Summary(now)
	if !ok {
		m.e.hatOutTake(0, c.acc.SpeechDuration(), false)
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
	// The guided test of the outgoing level takes this call's level, as the
	// check measured it (before the outgoing level), whatever its length.
	e.hatOutTake(sum.P56Db, c.acc.SpeechDuration(), false)
	if c.acc.SpeechDuration() < HatMinSpeech || sum.P56Db <= audio.FloorDb {
		return
	}
	gain := hatGainOf(c.gm.Result(), sum.P56Db)
	if gain != nil && gain.median {
		m.e.log.Debug("hat leveler: own call calibrated", "medianDb", round1(gain.MedianDb), "medianGapDb", round1(gain.MedianGapDb))
	}
	m.mu.Lock()
	m.raw = append(m.raw, hatRaw{at: now, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds(),
		gain: gain})
	if len(m.raw) > HatGapN {
		m.raw = m.raw[len(m.raw)-HatGapN:]
	}
	m.mu.Unlock()
}

// snapshot is the check's state judged against the reference.
func (m *hatMeter) snapshot() HatLevel {
	m.mu.Lock()
	all, voc, refs, others, lvlOn := slices.Clone(m.raw), m.vocoder, slices.Clone(m.refs), slices.Clone(m.others), m.lvlOn
	outDb := m.outDb
	memOn, memN := m.memOn, m.mem.len()
	m.mu.Unlock()
	raw := all[max(0, len(all)-HatHistoryN):]
	targetDb := HatDefaultRefDb
	othersDb, calls := othersMedian(refs)
	h := HatLevel{TargetDb: targetDb, OthersDb: othersDb, OthersCalls: calls, LevelerOn: lvlOn, OutLevelDb: outDb, MemoryOn: memOn, MemoryStations: memN,
		OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(),
		Recorder: m.rec.status(),
		Vocoder:  voc, History: make([]HatResult, 0, len(raw)), Others: make([]HatOther, 0, min(len(others), HatOthersN))}
	verdicts := make([]string, 0, len(raw))
	for _, r := range raw {
		d := math.Round((r.p56Db-targetDb)*10) / 10
		v := HatVerdict(d)
		verdicts = append(verdicts, v)
		h.History = append(h.History, HatResult{At: r.at, P56Db: r.p56Db, SpeechSec: r.speechSc, DeltaDb: d, Verdict: v, HatGain: r.gain.rounded()})
	}
	h.Trend = HatTrend(verdicts)
	slices.Reverse(h.History)
	var ownGaps, otherGaps, ownMed, otherMed []float64
	for _, r := range all {
		if r.gain != nil {
			ownGaps = append(ownGaps, r.gain.GapDb)
			if r.gain.median {
				ownMed = append(ownMed, r.gain.MedianGapDb)
			}
		}
	}
	for _, o := range others {
		if o.gain != nil {
			otherGaps = append(otherGaps, o.gain.GapDb)
			if o.gain.median {
				otherMed = append(otherMed, o.gain.MedianGapDb)
			}
		}
	}
	h.GapStats = gapSummary(ownGaps, otherGaps)
	h.MedianGapStats = gapSummary(ownMed, otherMed)
	if own, _, ok := ownLevel(all); ok {
		sug := outSuggest(own)
		own = round1(own)
		h.OwnDb, h.OutSuggestDb = &own, &sug
	}
	for i := len(others) - 1; i >= 0 && len(h.Others) < HatOthersN; i-- {
		o := others[i]
		h.Others = append(h.Others, HatOther{At: o.at, Mode: o.mode, Src: o.call, SrcID: o.src, TG: o.tg, P56Db: o.p56Db, SpeechSec: o.speechSc, LevelDb: round1(o.levelDb), FromMemory: o.fromMemory, HatGain: o.gain.rounded()})
	}
	return h
}

// ---- Engine ----

// HatTuneMessage is why the guided test does not run on a hat.
const HatTuneMessage = "The guided test records from a sound card, and a hat has none. Use the radio level check instead: key up and talk, and the node tells you whether to change your radio's mic gain."

// initHatMeter links the meter to the RF endpoint. Called from New.
func (e *Engine) initHatMeter() {
	t, ok := e.o.RF.(interface{ SetTap(func(rf.TapEvent)) })
	if !ok || !e.leveledHat() {
		return
	}
	e.hatLvl = newHatMeter(e)
	e.hatOut = &hatOutTune{}
	e.hatLvl.lvlOn = e.cfg.Station.Radio.MMDVM.Resolved().LevelerOn
	e.hatLvl.memOn = e.cfg.Station.Radio.MMDVM.Resolved().LevelerMemoryOn
	e.hatLvl.outDb = e.cfg.Station.Radio.MMDVM.Resolved().OutLevelDb
	mc := e.cfg.Station.Radio.MMDVM.Resolved()
	e.hatLvl.setRecording(mc.RecordCalls, mc.RecordMaxMB, mc.RecordDays)
	e.hatLvl.setOwn(e.cfg.Station.Callsign, e.cfg.Station.NXDNID)
	e.hatLvl.setTrim(hatTrim(e.cfg.Station.Advanced))
	t.SetTap(e.hatLvl.tap)
	if n, ok := e.o.RF.(interface{ SetNetTap(func(rf.NetTapEvent)) }); ok {
		n.SetNetTap(e.hatLvl.netTap)
		if l, ok := e.o.RF.(interface {
			SetLeveler(func(rf.LevelRequest) float64)
		}); ok {
			l.SetLeveler(e.hatLvl.level)
		}
		if l, ok := e.o.RF.(interface {
			SetLevelStart(func(rf.LevelStart) (float64, bool))
		}); ok {
			l.SetLevelStart(e.hatLvl.levelStart)
		}
		if l, ok := e.o.RF.(interface{ SetLevelHold(*rf.LevelHold) }); ok {
			l.SetLevelHold(&rf.LevelHold{Begin: e.hatLvl.holdBegin, Poll: e.hatLvl.holdPoll, Done: e.hatLvl.holdDone})
		}
	}
}

// leveledHat is true when the modem runs a mode whose frames the level check
// and the leveler read: DMR, YSF or NXDN (all AMBE+2). P25 is IMBE.
func (e *Engine) leveledHat() bool {
	return e.dmrHat() || e.o.ModemConfig.HatMode == HatYSF || e.o.ModemConfig.HatMode == HatNXDN
}

// startHatMeter starts the decoding goroutine. Called from Start.
func (e *Engine) startHatMeter() {
	m := e.hatLvl
	if m == nil {
		return
	}
	if m.rec.available() {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); m.rec.run(e.ctx) }()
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
// hat level check. Called with mu.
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

// hatTrendLocked is the trend of the check, "" without a leveled hat. Called with mu.
func (e *Engine) hatTrendLocked() string {
	if e.hatLvl == nil {
		return ""
	}
	return e.hatLvl.snapshot().Trend
}

// HatForget empties the leveler's station memory and returns the check's
// state; nil when the node has no DMR, YSF or NXDN hat.
func (e *Engine) HatForget() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	e.hatLvl.forget()
	return e.HatLevelNow()
}

// HatLevelNow is the level check's state, nil when the node has no DMR, YSF or NXDN hat.
func (e *Engine) HatLevelNow() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	h := e.hatLvl.snapshot()
	return &h
}

// setRecording applies the call recorder's settings.
func (m *hatMeter) setRecording(on bool, maxMB, days int) { m.rec.set(on, maxMB, days) }

// recFrame offers one frame of a network call to the recorder (never
// blocks), with the frames the meter's queue lost just before it.
func (m *hatMeter) recFrame(c *hatCall, f [vocoder.AMBEBytes]byte) {
	if !m.rec.recording() || c.measure || c.skip {
		return
	}
	lost := m.netLost.Load()
	miss := int(lost - c.lostSeen)
	c.lostSeen = lost
	m.rec.frame(recJob{slot: c.slot, call: c.call, start: c.started, mode: c.mode, network: c.network, key: c.key, tg: c.tg, frame: f, meterMiss: miss})
}

// recEnd hands the finished call, with what the leveler did, to the recorder.
// callDb is the call's decoded P.56 level, valid with hasCall.
func (m *hatMeter) recEnd(c *hatCall, callDb float64, hasCall bool) {
	if !m.rec.recording() || c.measure || c.skip {
		return
	}
	m.mu.Lock()
	r, ok := m.lvl[c.slot]
	base := m.baseDb
	var heldMs int64
	if h := m.hold[c.slot]; h != nil && h.call == c.call {
		heldMs = h.held.Milliseconds()
	}
	pow, med, hasMed := m.ownGapsLocked()
	m.mu.Unlock()
	h := &RecHeader{Decoded: c.frames - c.fail, DecodeFail: c.fail, GapPowDb: pow, GapMedDb: med, HasMedGap: hasMed}
	if ok && r.call == c.call && r.by != "" {
		l := RecLive{Decided: true, By: r.by, EstimateDbov: round1(r.estUsed), TargetDb: round1(r.targetDb), CorrectionDb: round1(r.db), Refined: r.refined,
			Capped: base+r.db < HatLevelMinDb, Early: r.early, HeldMs: heldMs}
		if hasCall {
			cd, od := round1(callDb), round1(callDb+r.db)
			l.CallDbov, l.OutDbov = &cd, &od
		}
		if r.mem {
			md, me := round1(r.memDb), round1(r.memEst)
			l.MemoryDb, l.MemoryEstDbov = &md, &me
		}
		h.Live = l
	}
	m.rec.end(c.slot, c.call, h)
}
