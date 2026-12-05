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
// The leveler (an option, MMDVMConfig.LevelerOn) evens out those same calls
// on their way to the hat, as one loop (rf.Follower) with three parts. It
// needs the software vocoder: the worker probes it at startup, at every
// config change and every hatProbeEvery while it is missing, and without it
// the leveler is off (HatLevel.VocoderMissing, the web disables the
// checkbox). Off, a call goes to the radio untouched: no gate, hold, limiter
// or silence dropping.
//
// A slow follower. The meter decodes the call's frames and measures the level
// of its active speech over a sliding window of about HatLevelWindow of it
// (audio.SpeechWindow: the P.56 activity gate leaves out silence and pauses,
// so the level holds between words, and one loud word counts for a fraction
// of its excess). The correction it asks for is the target minus that level,
// limited to HatLevelMinDb..HatLevelMaxDb, and no boost for a level under
// HatLevelBoostFloorDb. The RF endpoint polls it (hatMeter.followPoll: a
// non-blocking read of what the worker published, under the meter's lock)
// for every frame it writes and moves the correction it applies toward it at
// rf.FollowRateDb per frame (6 dB per second), so the volume changes
// gradually and never in a jump. With less than half a second of speech in
// the window it keeps the correction the call started at. When the vocoder
// fails during a call, or the meter fell behind and lost frames of the call,
// the leveler stops for that call and changes nothing (see failure below).
//
// A fast limiter, in the endpoint, with no latency: each frame about to be
// written is compared with the call's own running gain index speech level (the
// same scale, so the estimator's bias cancels), and one more than
// rf.LimitThreshDb louder is cut to that threshold at once, the extra cut
// released over rf.LimitReleaseFrames (0.3 s), at most rf.LimitMaxCutDb. A
// single loud word is pulled down on its own, and the rest of the call is
// left at the follower's level.
//
// A starting point, behind a speech gate. Every leveled call loses its
// leading silence in the endpoint: frames before the first one whose gain
// index level is over dmr.SpeechFloorDb are dropped, so the radio keys on the
// first word (the gate reads a frame's own bits, so it adds no delay). A
// station the memory knows starts at once at the correction of its
// remembered level (the level its last calls settled at: the window level
// averaged over their speech, an exponential average per station, in memory
// only, at most HatMemoryMax stations; MMDVMConfig.LevelerMemoryOn). A new
// station is held from its first speech frame until HatHoldSpeech of speech
// has been decoded, with no time limit, and then goes out at the follower's
// correction, paced at the real-time rate. A call that ends first plays at
// the level decoded so far, else at 0 dB; a call with no speech at all never
// keys the radio and is listed as heard with no audio.
//
// No fallback. The gain index is a speech gate only (a yes or no per frame,
// above dmr.SpeechFloorDb) and never sets a level. If the vocoder fails on a
// call, or the meter falls behind and loses frames of it, the leveler stops for
// that call: a held call is released at 0 dB, a known station keeps its
// remembered level, nothing is saved to the memory, the call is logged at Warn
// and the last such failure is shown in HatLevel.LevelerError until the next
// call is leveled (or hatErrorKeep passes).
//
// A Bridge call (NetTapEvent.Measure: AllStar, EchoLink, P25, M17) is never
// leveled here: the Bridge's AGC levels it before it is encoded. It is only
// measured and logged ("hat level"), never limited, and never uses the
// station memory or the reference.
//
// The gain index readings of a call also feed the limiter's reference before
// it has seen speech (the power gap, HatDefaultGapDb by default) and the
// information shown beside the check (the gap statistics, the level of the
// radio's own calls, the log line of a Bridge call). They never set the
// leveler's correction.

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
	// HatLevelMinDb and HatLevelMaxDb limit the leveler's correction.
	HatLevelMinDb = -24.0
	HatLevelMaxDb = 6.0
	// HatLevelBoostFloorDb is the level below which the leveler never raises a
	// call: a kerchunk, an open mic or noise reads around -60 to -70 dBov and
	// must not be boosted.
	HatLevelBoostFloorDb = -50.0
	// HatLevelWindow is how much of a call's recent active speech its level is
	// measured over.
	HatLevelWindow = 2 * time.Second
	// HatHoldSpeech is how much active speech (decoded, P.56 gate open) a new
	// station's call needs before the follower has its level and the held
	// speech goes on the air (1 s). Silence does not count: the hold starts at
	// the call's first speech frame, so a station that keys up and waits is not
	// cut short. With less, the call waits for it with no time limit; a call
	// that ends first plays at the level decoded so far, else at 0 dB.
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
	// LevelDb is the correction the leveler applied to the call's speech on
	// average, dB (0 when it was off or the call was not followed).
	LevelDb float64 `json:"levelDb"`
	// FromMemory is set when the call started at the station memory's level.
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

// HatLevelError is a call the leveler did not level.
type HatLevelError struct {
	// At is when the call ended.
	At time.Time `json:"at"`
	// Slot is the slot the call was on and Src who sent it (a DMR ID, an NXDN ID
	// or a YSF callsign, "" when unknown).
	Slot int    `json:"slot"`
	Src  string `json:"src,omitempty"`
	// Reason says why, in words.
	Reason string `json:"reason"`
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
	// LevelerOn is whether the leveler is on (the setting).
	LevelerOn bool `json:"levelerOn"`
	// VocoderMissing is set when the software vocoder was missing or not
	// answering at the last check: the leveler is then off whatever the
	// setting, and calls go to the radio untouched.
	VocoderMissing bool `json:"vocoderMissing,omitempty"`
	// LevelerError is the last call the leveler could not level because the
	// vocoder failed or the meter fell behind (the call played at the gain it
	// had, and nothing was remembered). It clears when a later call is leveled,
	// or hatErrorKeep (10 minutes) passes.
	LevelerError *HatLevelError `json:"levelerError,omitempty"`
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
	trk          *levelTrack   // the call's decoded level (an AMBE call the leveler follows)
}

// hatFollow is a followed call of a slot (rf.LevelFollow): what the endpoint
// asked at its header, what the worker has decoded since (st, published for
// the endpoint's poll), and what the endpoint reported at its end.
type hatFollow struct {
	call   uint64
	lostAt uint64 // netLost at the header: a frame lost after it means the meter is behind
	// start is where the call's first correction came from (Start*).
	start string
	// failed is set, and stays set for the call, once the vocoder failed on it,
	// the meter fell behind, or the vocoder was known to be down at its header;
	// failReason says which (hatFail*). The call is then not leveled.
	failed     bool
	failReason string
	// memLevel is the remembered level the call started from (start memory).
	memLevel float64
	st       followState
	done     bool
	held     time.Duration
	stats    rf.FollowStats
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
	rec     *hatRecorder // the call recorder of the level review
	rev     *reviewer    // the level review's audio cache and ratings
	par     LevelParams  // the live settings: always the defaults
	lvlOn   bool         // the leveler is on
	outDb   float64      // the outgoing level, dB (shown only)
	memOn   bool         // the leveler remembers stations
	mem     *hatMemory   // the stations' remembered levels
	ownCall string       // the station's own callsign (StationCall), "" unset
	ownNXDN uint32       // the station's own NXDN ID, 0 unset
	baseDb  float64      // the DMR receive level the driver adds to a correction (0 on a YSF or NXDN hat)
	// fol is the followed call of each slot (see followBegin): the worker
	// publishes what it decoded, the endpoint's loop polls it.
	fol map[int]*hatFollow
	// lastErr is the last call the leveler could not level (see
	// noteLevelResult), nil once a call is leveled again.
	lastErr *HatLevelError

	// Worker state (only the worker goroutine touches these).
	calls     map[int]*hatCall
	netCalls  map[int]*hatCall
	fails     int
	downUntil atomic.Int64 // unix nanoseconds: no decoding until then (the worker sets it, followBegin reads it)
	noVoc     atomic.Bool  // the last decode found no vocoder
	// vocMissing is set when the vocoder was missing or did not answer at the
	// last probe (at startup, at a config change, and every hatProbeEvery while
	// it is missing): the leveler is then off (levelerActive), whatever the
	// setting. probe asks the worker for a probe.
	vocMissing atomic.Bool
	probeAt    time.Time // worker: the last probe
	probed     bool      // worker: a probe has run
	probe      chan struct{}
	once       sync.Once
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, jobs: make(chan rf.TapEvent, hatQueue), calls: map[int]*hatCall{},
		netJobs: make(chan rf.NetTapEvent, hatQueue), netCalls: map[int]*hatCall{}, mem: newHatMemory(HatMemoryMax),
		fol: map[int]*hatFollow{}, par: DefaultLevelParams(), probe: make(chan struct{}, 1),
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
	m.probeVocoder(ctx, m.e.now())
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-m.jobs:
			m.handle(ctx, ev, m.e.now())
		case ev := <-m.netJobs:
			m.handleNet(ctx, ev, m.e.now())
		case <-m.probe:
			m.probeVocoder(ctx, m.e.now())
		case <-tick.C:
			now := m.e.now()
			if m.vocMissing.Load() && now.Sub(m.probeAt) >= hatProbeEvery {
				m.probeVocoder(ctx, now)
			}
			m.expire(now)
		}
	}
}

// hatProbeEvery is how often the worker looks again for a vocoder that was
// missing, and hatProbeTimeout how long a probe waits for its answer.
const (
	hatProbeEvery   = time.Minute
	hatProbeTimeout = time.Second
)

// probeVocoder decodes one silence frame to see whether the software vocoder
// is there and answering, and sets vocMissing. Only the worker calls it.
func (m *hatMeter) probeVocoder(ctx context.Context, now time.Time) {
	m.probeAt = now
	ok := false
	if voc := m.e.ambeVocoder(); voc != nil {
		pctx, cancel := context.WithTimeout(ctx, hatProbeTimeout)
		_, err := voc.Decode(pctx, [vocoder.AMBEBytes]byte(dmr.SilenceAMBE))
		cancel()
		ok = err == nil
	}
	if ctx.Err() != nil {
		return
	}
	defer func() { m.probed = true }()
	if was := m.vocMissing.Swap(!ok); was != !ok || !ok && !m.probed {
		if ok {
			m.e.log.Info("hat leveler: the software vocoder answers")
		} else {
			m.e.log.Warn("hat leveler: off, the software vocoder is missing or not answering")
		}
		m.e.hub.publish(Event{Kind: EventLevel, At: now})
	}
	if ok {
		m.setVocoder("ok")
	} else {
		m.setVocoder("down")
	}
}

// reprobe asks the worker to probe the vocoder again (a config change).
func (m *hatMeter) reprobe() {
	select {
	case m.probe <- struct{}{}:
	default:
	}
}

// levelerActive reports whether the leveler levels calls now: it is on, and
// the vocoder was there at the last probe. Called with mu.
func (m *hatMeter) levelerActiveLocked() bool { return m.lvlOn && !m.vocMissing.Load() }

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
		if c.trk != nil {
			c.trk.add(nil)
		}
		return false
	}
	f := audio.Frame(pcm)
	c.acc.Add(&f, &f, 0, 0, false)
	if c.trk != nil {
		c.trk.add(&f)
	}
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
		if !c.measure && !c.skip {
			c.trk = newLevelTrack(m.par)
		}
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
	defer m.dropFollow(c)
	if c.skip {
		return
	}
	// The call's P.56 level as the audio arrived, for the log line and the
	// reference. A Bridge call is read from the gain index alone and never
	// decoded, so it has none.
	sum, ok := c.acc.Summary(now)
	ok = ok && c.acc.SpeechDuration() >= HatMinSpeech && sum.P56Db > audio.FloorDb
	if c.measure {
		// Measured only: the hat leveler never touches a Bridge call (its AGC
		// already leveled it). Never remembered, never in the history.
		m.logMeasured(c)
		return
	}
	m.noteLevelResult(c, now)
	m.logLevel(c, sum.P56Db, ok)
	if c.frames == 0 {
		return
	}
	m.recEnd(c, sum.P56Db, ok)
	lost := int(m.netLost.Load() - c.lost0)
	good := (c.fail+lost)*10 <= c.frames+lost
	// The memory takes the real level when the decoded audio is good.
	if good {
		m.remember(c)
	}
	if !good || !ok {
		return
	}
	m.mu.Lock()
	var levelDb float64
	var fromMem bool
	if f := m.fol[c.slot]; f != nil && f.call == c.call && f.done {
		levelDb, fromMem = f.stats.AvgDb, f.start == StartMemory
	}
	m.mu.Unlock()
	m.addOther(hatOtherRaw{at: now, mode: c.mode, call: c.from, src: c.src, tg: c.tg, p56Db: sum.P56Db, speechSc: c.acc.SpeechDuration().Seconds(),
		levelDb: levelDb, fromMemory: fromMem, gain: hatGainOf(c.gm.Result(), sum.P56Db)})
	// The others' median counts the call last, so a reader that sees it also
	// sees the call in the list.
	m.addRef(sum.P56Db)
	m.e.hub.publish(Event{Kind: EventLevel, At: now})
}

// logLevel writes the one Info line of a followed call, at its end: where it
// started (start: memory, held or none), how long it was held,
// the gain it carried (the first frame's, and the mean, lowest and highest
// over its speech, extra cut included), how long and how far the limiter cut,
// callDbov is the whole call's P.56 level as the audio
// arrived (before any correction), given with hasCall; outDbov is that level
// plus the mean gain over the speech. With too little speech both are left
// out. A call the leveler did not follow (it was off, or the call is the node's
// own) logs nothing and gives false.
func (m *hatMeter) logLevel(c *hatCall, callDb float64, hasCall bool) bool {
	m.mu.Lock()
	f := m.fol[c.slot]
	var fc hatFollow
	if f != nil && f.call == c.call && f.done {
		fc = *f
	}
	m.mu.Unlock()
	if fc.call != c.call || !fc.done {
		return false
	}
	caller := c.key
	if i := strings.IndexByte(caller, ':'); i >= 0 {
		caller = caller[i+1:]
	}
	st := fc.stats
	args := []any{"slot", c.slot, "mode", c.mode, "caller", caller, "start", fc.start, "heldMs", fc.held.Milliseconds(),
		"startDb", round1(st.StartDb), "avgGainDb", round1(st.AvgDb), "minGainDb", round1(st.MinDb), "maxGainDb", round1(st.MaxDb),
		"limitedMs", int64(st.LimitedFrames) * audio.FrameDuration.Milliseconds(), "limitMaxDb", round1(st.LimitMaxDb)}
	if hasCall {
		args = append(args, "callDbov", round1(callDb), "outDbov", round1(callDb+st.AvgDb))
	}
	m.e.log.Info("hat leveler", args...)
	return true
}

// hatFrameSec is the length of one AMBE+2 voice frame, seconds.
const hatFrameSec = 0.02

// logMeasured writes the one Info line of a Bridge call at its end: the
// estimate of its level (the gain index reading plus the radio's own gaps,
// for the log only),
// when the call had at least rf.LevelSpeechFrames of speech. Nothing is
// leveled, remembered or shown in the history: the Bridge's AGC levels its
// calls before they are encoded.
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

// remember adds the level a finished call settled at to its station's
// remembered level, with the leveler and the memory on: the window level
// averaged over the call's speech. A call whose decode failed, or of less than
// HatHoldSpeech of speech, is not remembered. The memory is in memory only,
// and a station's entry is averaged with each call heard.
func (m *hatMeter) remember(c *hatCall) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.fol[c.slot]
	if !m.levelerActiveLocked() || !m.memOn || c.key == "" || f == nil || f.call != c.call || f.failed || c.frames < int(HatHoldSpeech/audio.FrameDuration) {
		return
	}
	if lv, ok := f.st.settled(); ok {
		m.mem.update(c.key, lv)
	}
}

// followBegin is rf.LevelFollow.Begin, the endpoint's header hook for a
// network call. A call the leveler follows (it is on, and not the node's own)
// gets the follower's numbers; a station the memory knows starts at the
// correction of its remembered level; any other is held for its decoded level
// unless the vocoder is known to be down or missing (then the call is not
// leveled: no hold, no change). It runs in the endpoint's loop and must never block.
func (m *hatMeter) followBegin(l rf.LevelStart) rf.FollowBegin {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.levelerActiveLocked() || m.ownLocked(l.Mode, l.Src, l.SrcID) {
		// Off (or no vocoder): the call goes to the radio untouched, with no
		// gate, hold, limiter or silence dropping.
		return rf.FollowBegin{}
	}
	pow, _, _ := m.ownGapsLocked()
	b := rf.FollowBegin{Follow: true, Params: m.par.follow(pow)}
	f := &hatFollow{call: l.Call, lostAt: m.netLost.Load(), start: StartNone}
	key := hatStationKey(l.Mode, l.Src, l.SrcID)
	switch lv, known := m.mem.get(key); {
	case m.memOn && m.par.MemoryOn && key != "" && known:
		f.start, f.memLevel = StartMemory, lv
		b.Known, b.Db = true, m.par.desired(lv)
	case m.noVoc.Load() || m.e.now().UnixNano() < m.downUntil.Load():
		f.failed, f.failReason = true, hatFailUnavailable
	default:
		b.Hold = true
	}
	m.fol[l.Slot] = f
	m.e.log.Debug("hat leveler: follow", "slot", l.Slot, "mode", hatModeOf(l.Mode), "start", f.start, "startDb", round1(b.Db))
	return b
}

// followPoll is rf.LevelFollow.Poll: the correction the call's level asks for
// now (see LevelParams.poll), from what the worker last published. A call the
// meter has no record of is released and left alone (Stop). Runs in the
// endpoint's loop and must never block.
func (m *hatMeter) followPoll(slot int, call uint64, last bool) rf.FollowPoll {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.fol[slot]
	if f == nil || f.call != call {
		return rf.FollowPoll{Release: true, Stop: true}
	}
	st := f.st
	f.markFailed(&st, m.netLost.Load() > f.lostAt)
	p := m.par.poll(st, last)
	f.start = startLabel(f.start, p, last)
	return p
}

// followDone is rf.LevelFollow.Done: what the endpoint did with the call, for
// its log line. It comes before the call's end reaches the worker.
func (m *hatMeter) followDone(slot int, call uint64, d rf.FollowDone) {
	m.mu.Lock()
	if f := m.fol[slot]; f != nil && f.call == call {
		f.done, f.held, f.stats = true, d.Held, d.Stats
	}
	m.mu.Unlock()
}

// dropFollow forgets the decoder-side state of a finished call.
func (m *hatMeter) dropFollow(c *hatCall) {
	m.mu.Lock()
	if f := m.fol[c.slot]; f != nil && f.call == c.call {
		delete(m.fol, c.slot)
	}
	m.mu.Unlock()
}

// publish records what the worker has decoded of a network call after one more
// frame, for the endpoint's poll.
func (m *hatMeter) publish(c *hatCall, now time.Time, ok bool) {
	if c.measure || c.trk == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.fol[c.slot]
	if f == nil || f.call != c.call {
		return
	}
	f.st = c.trk.state(c.frames, c.fail, false)
	f.markFailed(&f.st, m.netLost.Load() > f.lostAt)
}

// Why a call was not leveled (HatLevelError.Reason).
const (
	hatFailDecode      = "the vocoder did not decode its frames"
	hatFailBehind      = "the meter fell behind and lost frames of it"
	hatFailUnavailable = "the vocoder was not answering when it began"
)

// markFailed makes st carry the call's failure, once it has one: a failure
// stays for the rest of the call (a call that came back from it is not
// leveled halfway), and the first one gives the reason. lost is whether the
// meter lost frames of the call.
func (f *hatFollow) markFailed(st *followState, lost bool) {
	if st.Failed || lost {
		if !f.failed {
			f.failed, f.failReason = true, hatFailDecode
			if lost {
				f.failReason = hatFailBehind
			}
		}
	}
	st.Failed = f.failed
}

// hatErrorKeep is how long the last failure to level a call stays in the
// status when no later call is leveled.
const hatErrorKeep = 10 * time.Minute

// noteLevelResult is called when a followed call of another station ends: a
// call the leveler could not level sets the status error and logs it at Warn;
// a leveled one (it kept its speech on a working decoder) clears it.
func (m *hatMeter) noteLevelResult(c *hatCall, now time.Time) {
	m.mu.Lock()
	f := m.fol[c.slot]
	if f == nil || f.call != c.call {
		m.mu.Unlock()
		return
	}
	caller := c.key
	if i := strings.IndexByte(caller, ':'); i >= 0 {
		caller = caller[i+1:]
	}
	var failed bool
	switch {
	case f.failed:
		failed = true
		m.lastErr = &HatLevelError{At: now, Slot: c.slot, Src: caller, Reason: f.failReason}
	case f.done && f.stats.SpeechFrames > 0:
		m.lastErr = nil
	default:
		m.mu.Unlock()
		return
	}
	reason := f.failReason
	m.mu.Unlock()
	if failed {
		m.e.log.Warn("hat leveler: vocoder failed, call not leveled", "slot", c.slot, "src", caller, "reason", reason)
	}
	m.e.hub.publish(Event{Kind: EventLevel, At: now})
}

// levelEstimateLocked is an estimate of a call's P.56 level (dBov) from its
// gain index readings, for the log line of a Bridge call, and which estimator
// gave it: "median" (the median
// reading plus the mean median gap of the radio's own calls) once
// HatMedianGapMin of them have one, else "power" (the power reading plus
// their mean power gap, HatDefaultGapDb with fewer than HatOwnGapMin).
// Called with mu.
func (m *hatMeter) levelEstimateLocked(r rf.LevelRequest) (estDb float64, by string) {
	pow, med, hasMed := m.ownGapsLocked()
	return levelEstimateGap(r, pow, med, hasMed)
}

// ownGapsLocked is what the estimate takes from the radio's own calls: the
// power gap (also the limiter's reference), the median gap and whether there
// are enough median readings to use it. Called with mu.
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

// levelEstimateGap is the estimate from a request, the mean power gap and,
// with hasMed, the mean median gap of the radio's own calls. Only the log line
// of a Bridge call uses it.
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
	var lerr *HatLevelError
	if e := m.lastErr; e != nil && m.e.now().Sub(e.At) < hatErrorKeep {
		c := *e
		lerr = &c
	}
	m.mu.Unlock()
	raw := all[max(0, len(all)-HatHistoryN):]
	targetDb := HatDefaultRefDb
	othersDb, calls := othersMedian(refs)
	h := HatLevel{TargetDb: targetDb, OthersDb: othersDb, OthersCalls: calls, LevelerOn: lvlOn, VocoderMissing: m.vocMissing.Load(), OutLevelDb: outDb, MemoryOn: memOn, MemoryStations: memN,
		OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(), LevelerError: lerr,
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
	t.SetTap(e.hatLvl.tap)
	if n, ok := e.o.RF.(interface{ SetNetTap(func(rf.NetTapEvent)) }); ok {
		// Bridge calls are only measured: no leveler is set for them
		// (rf.Endpoint.SetLeveler), their AGC already levels them.
		n.SetNetTap(e.hatLvl.netTap)
		if l, ok := e.o.RF.(interface{ SetLevelFollow(*rf.LevelFollow) }); ok {
			l.SetLevelFollow(&rf.LevelFollow{Begin: e.hatLvl.followBegin, Poll: e.hatLvl.followPoll, Done: e.hatLvl.followDone})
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
	m.rec.frame(recJob{slot: c.slot, call: c.call, start: c.started, mode: c.mode, network: c.network, key: c.key, src: c.from, srcID: c.src, tg: c.tg, frame: f, meterMiss: miss})
}

// recEnd hands the finished call, with what the leveler did, to the recorder.
// callDb is the call's decoded P.56 level, valid with hasCall.
func (m *hatMeter) recEnd(c *hatCall, callDb float64, hasCall bool) {
	if !m.rec.recording() || c.measure || c.skip {
		return
	}
	m.mu.Lock()
	var f hatFollow
	if p := m.fol[c.slot]; p != nil && p.call == c.call && p.done {
		f = *p
	}
	pow, _, _ := m.ownGapsLocked()
	m.mu.Unlock()
	h := &RecHeader{Decoded: c.frames - c.fail, DecodeFail: c.fail, GapPowDb: pow}
	if f.done {
		st := f.stats
		l := RecLive{Decided: true, Start: f.start, Failed: f.failReason, HeldMs: f.held.Milliseconds(), StartDb: round1(st.StartDb),
			AvgGainDb: round1(st.AvgDb), MinGainDb: round1(st.MinDb), MaxGainDb: round1(st.MaxDb),
			LimitedMs: int64(st.LimitedFrames) * audio.FrameDuration.Milliseconds(), LimitMaxDb: round1(st.LimitMaxDb)}
		if hasCall {
			cd, od := round1(callDb), round1(callDb+st.AvgDb)
			l.CallDbov, l.OutDbov = &cd, &od
		}
		if lv, ok := f.st.settled(); ok {
			v := round1(lv)
			l.LevelDbov = &v
		}
		if f.start == StartMemory {
			v := round1(f.memLevel)
			l.MemoryDbov = &v
		}
		h.Live = l
	}
	m.rec.end(c.slot, c.call, h)
}
