package node

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Level check for a DMR, YSF or NXDN radio on an MMDVM hat, and the leveler
// of a DMR, YSF, NXDN or P25 hat.
//
// A DMR radio's AMBE frames pass to BrandMeister, TGIF, DMR+, YSF and NXDN
// untouched (and so do a YSF or NXDN hat's own frames), so the node cannot
// level them as audio (ASL, EchoLink, P25 and M17 are decoded by rf.Bridge,
// whose AGC levels the audio before it is encoded). To tell the user whether the
// radio's mic gain is right, the node decodes a copy of every RF frame with
// the software AMBE vocoder, purely to measure the ITU-T P.56 speech level,
// and compares it with a fixed target (HatCheckTargetDb). The copy is never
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
// A P25 hat has the leveler, but not the check of the radio's own level: its
// P25 calls are IMBE frames, which the meter decodes with the built-in codec
// (internal/dv/imbe). No vocoder is needed there, so none is probed and the
// leveler is never off for want of one. The correction goes into the frames'
// gain index (imbe.ShiftGain in the driver), as on AMBE+2: no second encode.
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
// A Bridge call (AllStar, EchoLink, P25, M17) is never leveled here: the
// Bridge's AGC levels it before it is encoded.
// The radio's own calls to such a mode are measured from the audio the Bridge
// decoded (rf.TapEvent.Decoded). They are not decoded again here: both would
// use one decoder, which builds each frame on the one before.
//
// The gain index readings of the radio's own calls feed the limiter's
// reference before it has seen speech (the power gap, HatDefaultGapDb by
// default) and the level of the radio's own calls shown beside the check.
// They never set the leveler's correction.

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
	// HatCheckTargetDb is the fixed target (P.56, dBov) the radio level check
	// judges the radio's OWN transmissions against (and the outgoing level
	// suggestion, the outgoing level test and the Bridge offset aim at). It
	// is also the default of the leveler's target loudness
	// (DefaultLevelerTargetDb), but it never follows that setting: the
	// leveler's target is how loud other stations play on the radio, this is
	// how loud the radio should sound to them. PROVISIONAL: it is the field reading of one radio that sounds
	// clean and normal on the network (decoded by the software AMBE
	// vocoder), not a survey.
	HatCheckTargetDb = -38.0
	// HatDefaultGapDb is the offset P.56 minus the gain index reading
	// (GainReading.FramesPowDb) used by the leveler until the radio's own
	// calls give a mean: -76.5 dB over 7 calls, standard deviation 2.8.
	HatDefaultGapDb = -76.5
	// HatOwnGapMin is how many of the radio's own calls the leveler needs to
	// use their mean gap instead of HatDefaultGapDb.
	HatOwnGapMin = 3
	// HatMedianGapMin is how many of the radio's own calls need a median
	// reading for the own level.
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
	// HatGapN is how many of the radio's own results the meter keeps (the
	// limiter's reference and the own level are taken from them).
	HatGapN = 20

	hatQueue         = 128 // frames: about 2.5 s of one call
	hatListenQueue   = 512 // frames the queues may hold while someone listens: about 10 s, so playback has no gaps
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

// hatGain is the gain index reading of a call: the loudness read from the
// AMBE+2 frames' gain field without decoding (dmr.GainMeter), against the
// decoded P.56 level. The scale is the decoder's log2 amplitude, not dBov, so
// the gaps have a constant offset; what matters is how steady it is.
type hatGain struct {
	// GapDb is P56Db minus the power-domain mean of the active frames, dB.
	GapDb float64
	// MedianDb is the median level of the voice frames above
	// dmr.SpeechFloorDb, dB, and MedianGapDb is P56Db minus it; both are
	// readings only when median is set.
	MedianDb, MedianGapDb float64
	median                bool
}

// meanOf is the mean of xs, 0 for none.
func meanOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// hatGainOf is the gain reading of a finished call against its P.56 level,
// nil when the call had no active voice frame.
func hatGainOf(r dmr.GainReading, p56Db float64) *hatGain {
	if r.ActiveFrames == 0 {
		return nil
	}
	g := &hatGain{GapDb: p56Db - r.FramesPowDb}
	if r.MedianFrames > 0 {
		g.MedianDb, g.MedianGapDb, g.median = r.MedianDb, p56Db-r.MedianDb, true
	}
	return g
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
	// TargetDb is the fixed P.56 level (dBov) the radio's own transmissions
	// are judged against (HatCheckTargetDb). It never follows
	// LevelerTargetDb.
	TargetDb float64 `json:"targetDb"`
	// LevelerTargetDb is the leveler's target loudness now
	// (mmdvm.levelerTargetDb), dBov: what other stations' calls are leveled
	// to on their way to the radio.
	LevelerTargetDb float64 `json:"levelerTargetDb"`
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
	// OwnDb is the level of the radio's own transmissions on the target scale
	// (P.56 dBov, as the radio sent them, before any outgoing level): the mean
	// of its calibrated calls. Absent with fewer than HatOwnCallsMin of them.
	OwnDb *float64 `json:"ownDb,omitempty"`
	// OutSuggestDb is the outgoing level (mmdvm.outLevelDb) that would bring
	// OwnDb to TargetDb: TargetDb minus OwnDb, rounded to 0.5 dB and limited to
	// rf.MinOutLevelDb..rf.MaxOutLevelDb. Absent with OwnDb.
	OutSuggestDb *float64 `json:"outSuggestDb,omitempty"`
	// SamplePlaying is set while Play sample is on the air. SampleBlocker is
	// why it cannot play now (code no-hat, vocoder, tx, busy or no-call), nil
	// when it can; SampleError why the last one did not play.
	SamplePlaying bool         `json:"samplePlaying,omitempty"`
	SampleBlocker *TuneBlocker `json:"sampleBlocker,omitempty"`
	SampleError   string       `json:"sampleError,omitempty"`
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
	return meanOf(med) + meanOf(gap), len(med), true
}

// outSuggest is the outgoing level that brings an own level of ownDb to
// HatCheckTargetDb: the difference rounded to 0.5 dB and limited to the range
// of the setting.
func outSuggest(ownDb float64) float64 {
	return rf.ClampOutLevel(HatCheckTargetDb - ownDb)
}

// hatRaw is a judged transmission before it is compared with the target.
type hatRaw struct {
	at              time.Time
	p56Db, speechSc float64
	gain            *hatGain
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
	mode, from   string          // the leveler's mode (HatMode*) and the YSF callsign as sent
	key          string          // the station's memory key ("" for none)
	gm           dmr.GainMeter   // the gain index reading of the radio's own call
	trk          *levelTrack     // the call's decoded level (an AMBE call the leveler follows)
	lst          listenStats     // what the listeners got of the call (listenlog.go)
	imbe         *imbe.Decoder   // the call's own decoder, on a P25 hat
	fill         audio.Concealer // what the listeners hear of frames that did not decode
	net          bool            // a call of a network (its frames reach the listeners in step with the radio, see hear)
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
	e *Engine
	// p25 is set on a P25 hat: the frames are IMBE, decoded with the built-in
	// codec, and no vocoder is probed.
	p25  bool
	jobs chan rf.TapEvent
	lost atomic.Uint64 // copies dropped because the queue was full

	netJobs chan rf.NetTapEvent // other stations' calls, for the reference
	netLost atomic.Uint64

	mu      sync.Mutex
	raw     []hatRaw  // oldest first, at most HatGapN (the history shows HatHistoryN)
	refs    []float64 // P.56 of the last other-station calls, oldest first, at most HatRefN
	vocoder string
	par     LevelParams     // the live settings: the defaults with the configured target (setTarget)
	lvlOn   bool            // the leveler is on
	outDb   float64         // the outgoing level, dB (shown only)
	memOn   bool            // the leveler remembers stations
	mem     *hatMemory      // the stations' remembered levels
	ownCall string          // the station's own callsign (StationCall), "" unset
	ownNXDN uint32          // the station's own NXDN ID, 0 unset
	echoTGs map[uint32]bool // Beacon rooms that are echo rooms (setEchoRooms)
	baseDb  float64         // the radio volume the driver adds to a correction (0 on a YSF or NXDN hat)
	// fol is the followed call of each slot (see followBegin): the worker
	// publishes what it decoded, the endpoint's loop polls it.
	fol map[int]*hatFollow
	// lastErr is the last call the leveler could not level (see
	// noteLevelResult), nil once a call is leveled again.
	lastErr *HatLevelError

	// Worker state (only the worker goroutine touches these).
	calls    map[int]*hatCall
	netCalls map[int]*hatCall
	// vocBackoff is the backoff of the main vocoder copy (and of a test's
	// injected one). The second copy of Split has its own (see backoffFor), so
	// a dead copy never backs off the other slot.
	vocBackoff
	// lagc is the listen-only AGC of each slot (the worker only): what the
	// browser hears is levelled, the meter never sees it.
	lagc map[int]*listenAGC
	// pace hands what hear decodes to the listeners at real time (listenpace.go).
	pace *listenPacer
	// synced is set when the endpoint tells what became of each network
	// frame (SetNetSent): the listeners then hear a network call in step with
	// the radio.
	synced atomic.Bool
	// decWhy is why the last decode failed ("timeout", "error", "backoff",
	// "no vocoder"; the worker only).
	decWhy string
	boMu   sync.Mutex
	other  map[string]*vocBackoff
	// vocMissing is set when the vocoder was missing or did not answer at the
	// last probe (at startup, at a config change, and every hatProbeEvery while
	// it is missing): the leveler is then off (levelerActive), whatever the
	// setting. probe asks the worker for a probe.
	vocMissing atomic.Bool
	probeAt    time.Time // worker: the last probe
	probed     bool      // worker: a probe has run
	probe      chan struct{}
	// flush asks the worker to throw away the network frames still waiting
	// to be decoded and the pacer's queue (flushListen).
	flush chan struct{}
	once  sync.Once
}

// vocBackoff is the failure state of one vocoder client.
type vocBackoff struct {
	fails     int          // worker only
	downUntil atomic.Int64 // unix nanoseconds: no decoding until then (the worker sets it, followBegin reads it)
	noVoc     atomic.Bool  // the last decode found no vocoder
}

// backoffFor is the backoff of the vocoder client key names ("" is the main
// copy, else the address of the second).
func (m *hatMeter) backoffFor(key string) *vocBackoff {
	if key == "" {
		return &m.vocBackoff
	}
	m.boMu.Lock()
	defer m.boMu.Unlock()
	if m.other == nil {
		m.other = map[string]*vocBackoff{}
	}
	b := m.other[key]
	if b == nil {
		b = &vocBackoff{}
		m.other[key] = b
	}
	return b
}

func newHatMeter(e *Engine) *hatMeter {
	return &hatMeter{e: e, p25: e.o.ModemConfig.HatMode == HatP25, pace: newListenPacer(&e.listen, e.log), jobs: make(chan rf.TapEvent, hatListenQueue), calls: map[int]*hatCall{},
		netJobs: make(chan rf.NetTapEvent, hatListenQueue), netCalls: map[int]*hatCall{}, mem: newHatMemory(HatMemoryMax),
		fol: map[int]*hatFollow{}, par: DefaultLevelParams(), probe: make(chan struct{}, 1), flush: make(chan struct{}, 1)}
}

// flushListen asks the worker to drop what the listeners would still hear
// of the calls before a mode or target change: the network frames queued
// for the vocoder (a slow decoder can be seconds behind) and the pacer's
// backlog. It never blocks; requests made before the worker gets to it
// merge into one. The radio's own frames (jobs) are kept: the level check
// measures them and Listen never plays them. The pacer is emptied here
// already: it plays on its own clock while the worker is busy decoding.
func (m *hatMeter) flushListen() {
	m.pace.flush()
	select {
	case m.flush <- struct{}{}:
	default:
	}
}

// flushNet is flushListen in the worker: queued call ends are still handled
// (they close the calls and settle the pacer), every queued frame is
// dropped undecoded, then the pacer is emptied.
func (m *hatMeter) flushNet(ctx context.Context) {
	dropped := 0
	for {
		select {
		case ev := <-m.netJobs:
			if ev.End {
				m.handleNet(ctx, ev, m.e.now())
				continue
			}
			dropped++
			m.pace.dropFrame(m.listenTag(ev.Slot))
			continue
		default:
		}
		break
	}
	m.pace.flush()
	if dropped > 0 {
		m.e.log.Debug("listen: flushed after a switch", "dropped", dropped)
	}
}

// netTap is the RF endpoint's hook for network calls (rf.Endpoint.SetNetTap).
// It runs in the endpoint's loop and must never block.
func (m *hatMeter) netTap(ev rf.NetTapEvent) {
	if len(m.netJobs) < m.queueLimit() {
		select {
		case m.netJobs <- ev:
			return
		default:
		}
	}
	if !ev.End {
		m.netLost.Add(1)
		if m.synced.Load() && m.e.listen.Active() {
			// Keep the frame's place for the radio side's decision.
			var f audio.Frame
			m.pace.push(m.listenTag(ev.Slot), ev.Call, &f, true, time.Now())
		}
	}
}

// queueLimit is how many events a queue takes before it drops: hatQueue for
// the meter, more while a listener is there, so the playback has no gaps.
func (m *hatMeter) queueLimit() int {
	if m.e.listen.Active() {
		return hatListenQueue
	}
	return hatQueue
}

// tap is the RF endpoint's hook (rf.Endpoint.SetTap). It runs in the
// endpoint's loop and must never block.
func (m *hatMeter) tap(ev rf.TapEvent) {
	if len(m.jobs) < m.queueLimit() {
		select {
		case m.jobs <- ev:
			return
		default:
		}
	}
	if !ev.End {
		m.lost.Add(1)
	} // a lost end is found by the idle check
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
		case <-m.flush:
			m.flushNet(ctx)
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
	// hatChipWait is how long a probe waits for an AMBE chip to be opened
	// and reset.
	hatChipWait = 3 * time.Second
)

// probeVocoder decodes one silence frame to see whether the software vocoder
// is there and answering, and sets vocMissing. Only the worker calls it. A P25
// hat needs none, so there vocMissing stays unset.
func (m *hatMeter) probeVocoder(ctx context.Context, now time.Time) {
	if m.p25 {
		return
	}
	m.probeAt = now
	ok := false
	if voc, _ := m.e.vocoderAt(0); voc != nil {
		if w, ok := voc.(interface{ WaitReady(context.Context) error }); ok {
			// An AMBE chip opens and resets in the background: wait for it.
			wctx, cancel := context.WithTimeout(ctx, hatChipWait)
			_ = w.WaitReady(wctx)
			cancel()
		}
		pctx, cancel := context.WithTimeout(ctx, hatProbeTimeout)
		_, err := voc.Decode(pctx, [vocoder.AMBEBytes]byte(dmr.SilenceAMBE))
		cancel()
		ok = err == nil
		if now, _ := m.e.vocoderAt(0); !ok && now != voc {
			m.reprobe() // the settings chose another one meanwhile
		}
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
		c = &hatCall{call: ev.Call, acc: audio.NewRxAccum(), lost0: m.lost.Load(), slot: ev.Slot}
		m.calls[ev.Slot] = c
	}
	// The frames are 49-bit AMBE+2 (no FEC), the form the driver's gain
	// adjuster takes, so they convert directly.
	c.gm.Add(dmr.AMBE(ev.Frame))
	if ev.Decoded { // by the bridge, on the vocoder that would be asked here
		var pcm [vocoder.PCMSamples]int16
		if ev.PCM != nil {
			pcm = *ev.PCM
			m.setVocoder("ok")
		}
		m.add(c, pcm, ev.PCM != nil, now)
		return
	}
	start := time.Now()
	pcm, ok := m.decode(ctx, c.slot, ev.Frame, now)
	m.e.voiceRec.coded(recRadio, c.slot, (*audio.Frame)(&pcm), ev.Frame, ok, time.Since(start))
	m.add(c, pcm, ok, now)
}

// add takes one frame of c as decoded (ok), or one that did not decode.
func (m *hatMeter) add(c *hatCall, pcm [vocoder.PCMSamples]int16, ok bool, now time.Time) {
	c.last = now
	c.frames++
	if !ok {
		m.listenMiss(c, now)
		m.hearMissing(c)
		c.fail++
		if c.trk != nil {
			c.trk.add(nil)
		}
		return
	}
	f := audio.Frame(pcm)
	m.hear(c, f)
	c.lst.heard++
	c.acc.Add(&f, &f, 0, 0, false)
	if c.trk != nil {
		c.trk.add(&f)
	}
}

// decodeNet decodes one frame of the network call c: an IMBE frame (a P25 hat)
// with the call's own built-in decoder, which never fails, any other with the
// AMBE vocoder.
func (m *hatMeter) decodeNet(ctx context.Context, c *hatCall, ev rf.NetTapEvent, now time.Time) ([vocoder.PCMSamples]int16, bool) {
	if ev.Codec != network.CodecIMBE {
		return m.decode(ctx, c.slot, ev.Frame, now)
	}
	if c.imbe == nil {
		c.imbe = imbe.NewDecoder()
	}
	return c.imbe.Decode(&ev.IMBE), true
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
		c = &hatCall{call: ev.Call, acc: audio.NewRxAccum(), lost0: m.netLost.Load(),
			skip: ev.Echo || ev.SrcID != 0 && ev.SrcID == ev.RadioID && mode.BaseOf(ev.Mode) != mode.Beacon || m.own(ev.Mode, ev.Src, ev.SrcID),
			src:  ev.SrcID, tg: ev.TG, slot: ev.Slot, mode: hatModeOf(ev.Mode), from: ev.Src, key: hatStationKey(ev.Mode, ev.Src, ev.SrcID), net: true}
		if !c.skip {
			c.trk = newLevelTrack(m.par)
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
		// Excluded from the meter, but a listener hears it (a copy of the
		// meter's path with nothing kept).
		if m.e.listen.Active() {
			c.frames++
			if pcm, ok := m.decodeNet(ctx, c, ev, now); ok {
				m.hear(c, audio.Frame(pcm))
				c.lst.heard++
			} else {
				m.listenMiss(c, now)
				m.hearMissing(c)
			}
		}
		return
	}
	pcm, ok := m.decodeNet(ctx, c, ev, now)
	m.add(c, pcm, ok, now)
	m.publish(c, now, ok)
}

// hear gives a decoded frame of c to the listeners, through the slot's own
// listen-only AGC (a copy: the meter keeps the frame as decoded). The slot is
// 1 or 2 on a duplex hat, 0 on a hat with one. A network call's frame waits in
// the pacer for the radio side's word (see listenpace.go). An RF call (the
// radio's own transmission) is never played. Only the worker calls it.
func (m *hatMeter) hear(c *hatCall, f audio.Frame) {
	if !c.net {
		return
	}
	if !m.e.listen.Active() {
		c.lst.unheard++
		return
	}
	a := m.lagc[c.slot]
	if a == nil {
		if m.lagc == nil {
			m.lagc = map[int]*listenAGC{}
		}
		a = newListenAGC()
		m.lagc[c.slot] = a
	}
	if c.frames == 1 {
		a.Reset()
	}
	a.Process(&f)
	c.fill.Good(&f)
	m.pace.push(m.listenTag(c.slot), c.call, &f, m.synced.Load(), time.Now())
}

// hearMissing is hear for a frame that did not decode: a frame that goes on
// with the last sound, or silence (audio.Concealer), keeps its place, so the
// frames of the call stay one to one with what the radio sends.
func (m *hatMeter) hearMissing(c *hatCall) {
	if !c.net || !m.e.listen.Active() {
		return
	}
	if c.frames == 1 {
		if a := m.lagc[c.slot]; a != nil {
			a.Reset()
		}
	}
	var f audio.Frame
	c.fill.Missing(&f)
	m.pace.push(m.listenTag(c.slot), c.call, &f, m.synced.Load(), time.Now())
}

// netSent is the RF endpoint's word on what became of tapped network frames
// (rf.Endpoint.SetNetSent). It runs in the endpoint's loop and must never
// block.
func (m *hatMeter) netSent(ev rf.NetSentEvent) {
	m.pace.decide(m.listenTag(ev.Slot), ev.Call, ev.Sent, ev.N)
}

// decode decodes one frame with the software AMBE vocoder, with a backoff
// while it does not answer (or is not there), so a missing vocoder costs
// nothing.
func (m *hatMeter) decode(ctx context.Context, slot int, b [vocoder.AMBEBytes]byte, now time.Time) ([vocoder.PCMSamples]int16, bool) {
	var none [vocoder.PCMSamples]int16
	m.decWhy = ""
	voc, key := m.e.vocoderAt(slot)
	if m.e.twoSlots() && !m.e.chipShare(slot, now) {
		m.decWhy = "pinned" // the AMBE chip codes the other timeslot's call
		return none, false
	}
	bo := m.backoffFor(key)
	if now.UnixNano() < bo.downUntil.Load() {
		m.decWhy = "backoff"
		return none, false
	}
	bo.noVoc.Store(voc == nil)
	if voc == nil {
		m.decWhy = "no vocoder"
		return none, false
	}
	dctx, cancel := context.WithTimeout(ctx, hatDecodeTimeout)
	pcm, err := voc.Decode(dctx, b)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return none, false
		}
		// A timeout is a failure like any other: it counts toward the backoff
		// and no silent frame is passed on as if it had decoded.
		m.decWhy = "error"
		if errors.Is(err, vocoder.ErrTimeout) {
			m.decWhy = "timeout"
		}
		if bo.fails++; bo.fails >= hatFailLimit {
			bo.downUntil.Store(now.Add(hatBackoff).UnixNano())
			bo.fails = 0
			m.setVocoder("down")
		}
		return none, false
	}
	bo.fails = 0
	m.setVocoder("ok")
	if c, ok := voc.(*ambe3000.Client); ok {
		m.e.coded(slot, c)
	}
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
	defer m.dropFollow(c)
	m.listenEnd(c)
	if c.skip {
		return
	}
	// The call's P.56 level as the audio arrived, for the log line and the
	// reference.
	sum, ok := c.acc.Summary(now)
	ok = ok && c.acc.SpeechDuration() >= HatMinSpeech && sum.P56Db > audio.FloorDb
	m.noteLevelResult(c, now)
	m.logLevel(c, sum.P56Db, ok)
	if c.frames == 0 {
		return
	}
	lost := int(m.netLost.Load() - c.lost0)
	good := (c.fail+lost)*10 <= c.frames+lost
	// The memory takes the real level when the decoded audio is good.
	if good {
		m.remember(c)
	}
	if !good || !ok {
		return
	}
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

// addRef keeps the level of one more call of another station.
func (m *hatMeter) addRef(p56 float64) {
	m.mu.Lock()
	m.refs = append(m.refs, p56)
	if len(m.refs) > HatRefN {
		m.refs = m.refs[len(m.refs)-HatRefN:]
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

// setTarget sets the leveler's target loudness (dBov). It applies live: the
// next poll of a call on the air asks for the correction toward the new
// target (the follower moves there at its usual rate), and the next call's
// limiter reference and start use it.
//
// The station memory needs no change: it keeps each station's estimated
// absolute level (P.56, dBov), not the correction it was given, and the
// correction is worked out from it with the target at the start of each call
// (LevelParams.desired). A new target therefore moves every remembered
// station by the same amount, as it moves stations heard for the first time,
// and nothing is forgotten or relearned. Only the HatLevelMinDb..
// HatLevelMaxDb limits and the boost floor can make a station's correction
// move less than the target did.
func (m *hatMeter) setTarget(db float64) {
	m.mu.Lock()
	m.par.TargetDb = db
	m.mu.Unlock()
}

// setOut sets the outgoing level the snapshot shows (the RF endpoint applies it).
func (m *hatMeter) setOut(db float64) {
	m.mu.Lock()
	m.outDb = db
	m.mu.Unlock()
}

// setBase sets the radio volume (dB, 0 or less) that the driver adds to
// every correction (DMR and P25), 0 on a YSF or NXDN hat. The call's log line uses it to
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

// setEchoRooms sets the Beacon rooms that are echo rooms from the Echo rooms
// setting of the saved Beacon settings. The web app's favorites are kept by the
// web server and never reach the node, so a favorite's name cannot mark one.
func (m *hatMeter) setEchoRooms(s mode.Settings) {
	rooms := map[uint32]bool{}
	if l, err := dv.ParseEchoRooms(s.Get(dv.KeyEchoRooms, "")); err == nil {
		for _, r := range l {
			rooms[r] = true
		}
	}
	m.mu.Lock()
	m.echoTGs = rooms
	m.mu.Unlock()
}

// echoRoom reports whether the Beacon call h is in an echo room: the room the
// mode is tuned to, or the call's talkgroup, is one (setEchoRooms). It runs
// in the RF endpoint's loop (rf.Endpoint.SetEchoRoom).
func (m *hatMeter) echoRoom(fm mode.FrameMode, h network.CallHeader) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.echoTGs) == 0 {
		return false
	}
	if m.echoTGs[h.TG] {
		return true
	}
	if t := fm.Status().Target; t != nil {
		if id, err := strconv.ParseUint(strings.TrimSpace(t.ID), 10, 32); err == nil {
			return m.echoTGs[uint32(id)]
		}
	}
	return false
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
	bo := m.backoffFor(m.e.vocoderKey(l.Slot))
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.levelerActiveLocked() || m.ownLocked(l.Mode, l.Src, l.SrcID) {
		// Off (or no vocoder): the call goes to the radio untouched, with no
		// gate, hold, limiter or silence dropping.
		return rf.FollowBegin{}
	}
	pow := m.ownGapLocked()
	b := rf.FollowBegin{Follow: true, Params: m.par.follow(pow)}
	f := &hatFollow{call: l.Call, lostAt: m.netLost.Load(), start: StartNone}
	key := hatStationKey(l.Mode, l.Src, l.SrcID)
	switch lv, known := m.mem.get(key); {
	case m.memOn && m.par.MemoryOn && key != "" && known:
		f.start, f.memLevel = StartMemory, lv
		b.Known, b.Db = true, m.par.desired(lv)
	case bo.noVoc.Load() || m.e.now().UnixNano() < bo.downUntil.Load():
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
	if c.trk == nil {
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

// ownGapLocked is the mean power gap of the radio's own calls, the limiter's
// reference (HatDefaultGapDb with fewer than HatOwnGapMin of them). Called
// with mu.
func (m *hatMeter) ownGapLocked() float64 {
	var gaps []float64
	for _, o := range m.raw {
		if o.gain != nil {
			gaps = append(gaps, o.gain.GapDb)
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
	return meanOf(own)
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
	// The Talk step of the guided test takes this call's level, as the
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
	all, voc, refs, lvlOn := slices.Clone(m.raw), m.vocoder, slices.Clone(m.refs), m.lvlOn
	outDb, lvlTarget := m.outDb, m.par.TargetDb
	memOn, memN := m.memOn, m.mem.len()
	var lerr *HatLevelError
	if e := m.lastErr; e != nil && m.e.now().Sub(e.At) < hatErrorKeep {
		c := *e
		lerr = &c
	}
	m.mu.Unlock()
	raw := all[max(0, len(all)-HatHistoryN):]
	targetDb := HatCheckTargetDb // the check's own target, never the leveler's
	othersDb, calls := othersMedian(refs)
	h := HatLevel{TargetDb: targetDb, LevelerTargetDb: lvlTarget, OthersDb: othersDb, OthersCalls: calls, LevelerOn: lvlOn, VocoderMissing: m.vocMissing.Load(), OutLevelDb: outDb, MemoryOn: memOn, MemoryStations: memN,
		OKDb: HatOKDb, MinSpeechSec: HatMinSpeech.Seconds(), LevelerError: lerr,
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
	if own, _, ok := ownLevel(all); ok {
		sug := outSuggest(own)
		own = round1(own)
		h.OwnDb, h.OutSuggestDb = &own, &sug
	}
	return h
}

// ---- Engine ----

// HatTuneMessage is why the guided test does not run with the hat in
// YSF or NXDN mode: its sample is a DMR call.
const HatTuneMessage = "The guided test plays its sample as a DMR call, so it needs the MMDVM hat in DMR mode. Use the radio level check instead: key up and talk, and the node tells you whether to change your radio's mic gain."

// HatTuneP25Message is HatTuneMessage in P25 mode, which has no radio level
// check either.
const HatTuneP25Message = "The guided test plays its sample as a DMR call, so it needs the MMDVM hat in DMR mode."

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
	e.hatLvl.par.TargetDb = float64(e.cfg.Station.Radio.MMDVM.Resolved().LevelerTargetDb)
	e.hatLvl.setOwn(e.cfg.Station.Callsign, e.cfg.Station.NXDNID)
	e.hatLvl.setEchoRooms(e.cfg.Modes[mode.Beacon])
	if !e.hatLvl.p25 {
		t.SetTap(e.hatLvl.tap) // the check of the radio's own level: its target is for AMBE+2 radios
	}
	if n, ok := e.o.RF.(interface{ SetNetTap(func(rf.NetTapEvent)) }); ok {
		n.SetNetTap(e.hatLvl.netTap)
		if ns, ok := e.o.RF.(interface{ SetNetSent(func(rf.NetSentEvent)) }); ok {
			e.hatLvl.synced.Store(true)
			ns.SetNetSent(e.hatLvl.netSent)
		}
		if r, ok := e.o.RF.(interface {
			SetEchoRoom(func(mode.FrameMode, network.CallHeader) bool)
		}); ok {
			r.SetEchoRoom(e.hatLvl.echoRoom)
		}
		if l, ok := e.o.RF.(interface{ SetLevelFollow(*rf.LevelFollow) }); ok {
			l.SetLevelFollow(&rf.LevelFollow{Begin: e.hatLvl.followBegin, Poll: e.hatLvl.followPoll, Done: e.hatLvl.followDone})
		}
	}
}

// leveledHat is true when the modem runs a mode whose frames the leveler
// reads: DMR, YSF or NXDN (AMBE+2), or P25 (IMBE).
func (e *Engine) leveledHat() bool {
	switch e.o.ModemConfig.HatMode {
	case HatYSF, HatNXDN, HatP25:
		return true
	}
	return e.dmrHat()
}

// flushListen drops the hat's decoding backlog and Listen queue after a mode
// or target change (hatMeter.flushListen; nothing of it without a hat level
// check), and the listen tap's queue (listentap.go). Never blocks.
func (e *Engine) flushListen() {
	e.flushTap()
	if e.hatLvl != nil {
		e.hatLvl.flushListen()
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
		e.wg.Add(1)
		go func() { defer e.wg.Done(); m.pace.run(e.ctx) }()
	})
}

// hatOffsetLocked is the makeup gain (dB, 0 to rf.MaxHatOffsetDb) of a
// radio on a hat for the Bridge: the vocoder path's RX target (the AGC target
// the node levels to, -25 by default) minus the fixed target of the check
// (HatCheckTargetDb), so a radio at the target reaches the mode at the RX
// target and the mode's audio reaches the radio at the target. 0 without a
// hat level check. Called with mu.
func (e *Engine) hatOffsetLocked() float64 {
	if e.hatLvl == nil {
		return 0
	}
	return hatOffset(e.cfg.Station.Advanced.LevelsFor(PathVocoder, "").RxTargetDb, HatCheckTargetDb)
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
	b, b1 := e.bridgeRF.Load(), e.bridgeRF1.Load()
	if b == nil && b1 == nil {
		return
	}
	e.mu.Lock()
	l, l1 := e.bridgeLevelsLocked(e.levelPathLocked(), e.levelCodecLocked()), rf.Levels{}
	if b1 != nil {
		path, codec := PathFor("", ""), CodecFor("", "")
		if e.active1 != nil { // Split: TS1 has its own mode
			path, codec = e.levelPathOf(e.active1.name), e.levelCodecOf(e.active1.name)
		}
		l1 = e.bridgeLevelsLocked(path, codec)
	}
	e.mu.Unlock()
	if b != nil {
		b.SetLevels(l)
	}
	if b1 != nil {
		b1.SetLevels(l1)
	}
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
// state; nil when the node has no MMDVM hat.
func (e *Engine) HatForget() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	e.hatLvl.forget()
	return e.HatLevelFull()
}

// HatLevelFull is HatLevelNow with the Play sample state, which reads the RF
// endpoint (GET /api/radio/input). Called without mu.
func (e *Engine) HatLevelFull() *HatLevel {
	h := e.HatLevelNow()
	e.hatSampleState(h)
	return h
}

// HatLevelNow is the level check's state, nil when the node has no DMR,
// YSF, NXDN or P25 hat.
func (e *Engine) HatLevelNow() *HatLevel {
	if e.hatLvl == nil {
		return nil
	}
	h := e.hatLvl.snapshot()
	return &h
}
