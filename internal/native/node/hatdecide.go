package node

import (
	"math"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The leveler's decisions as pure functions of their inputs. The live meter
// (hatMeter.followBegin, followPoll, publish) and the replay of a recorded
// call (hatreplay.go) both call these, together with rf.Follower, so a replay
// at the default settings makes the decisions the node made. Nothing here
// reads a clock, a lock or a queue.

// LevelParams are the leveler's tunable numbers. The defaults are the live
// constants (DefaultLevelParams); the live meter always runs on the defaults,
// and the Level review page replays recorded calls on other values.
type LevelParams struct {
	// TargetDb is the P.56 level (dBov) a call is leveled to.
	TargetDb float64 `json:"targetDb"`
	// FollowDbPerSec is how fast the applied correction moves toward the one
	// the call's level asks for, dB per second.
	FollowDbPerSec float64 `json:"followDbPerSec"`
	// WindowSec is how much of the call's recent active speech the level is
	// measured over, seconds.
	WindowSec float64 `json:"windowSec"`
	// LimitDb is how far above the call's running level a frame may be before
	// the limiter cuts it, LimitReleaseSec how long the cut takes to release,
	// and MaxCutDb the most it adds.
	LimitDb         float64 `json:"limitDb"`
	LimitReleaseSec float64 `json:"limitReleaseSec"`
	MaxCutDb        float64 `json:"maxCutDb"`
	// HoldSpeechSec is how much decoded active speech a new station's call
	// needs before it is let go (there is no time limit).
	HoldSpeechSec float64 `json:"holdSpeechSec"`
	// MemoryOn starts a station heard before at its remembered level.
	MemoryOn bool `json:"memoryOn"`
}

// DefaultLevelParams are the live constants.
func DefaultLevelParams() LevelParams {
	return LevelParams{TargetDb: HatDefaultRefDb, FollowDbPerSec: rf.FollowRateDb / audio.FrameDuration.Seconds(), WindowSec: HatLevelWindow.Seconds(),
		LimitDb: rf.LimitThreshDb, LimitReleaseSec: float64(rf.LimitReleaseFrames) * audio.FrameDuration.Seconds(), MaxCutDb: rf.LimitMaxCutDb,
		HoldSpeechSec: HatHoldSpeech.Seconds(), MemoryOn: true}
}

// Clamped is p with every number brought into a sane range (and NaN to the
// default), so a replay request can never ask for nonsense.
func (p LevelParams) Clamped() LevelParams {
	d := DefaultLevelParams()
	f := func(v, lo, hi, def float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return def
		}
		return min(max(v, lo), hi)
	}
	p.TargetDb = f(p.TargetDb, -60, -10, d.TargetDb)
	p.FollowDbPerSec = f(p.FollowDbPerSec, 0.5, 60, d.FollowDbPerSec)
	p.WindowSec = f(p.WindowSec, 0.5, 5, d.WindowSec)
	p.LimitDb = f(p.LimitDb, 1, 24, d.LimitDb)
	p.LimitReleaseSec = f(p.LimitReleaseSec, 0.02, 3, d.LimitReleaseSec)
	p.MaxCutDb = f(p.MaxCutDb, 0, 24, d.MaxCutDb)
	p.HoldSpeechSec = f(p.HoldSpeechSec, 0.5, 3, d.HoldSpeechSec)
	return p
}

// holdSpeech is HoldSpeechSec as a duration.
func (p LevelParams) holdSpeech() time.Duration {
	return time.Duration(p.HoldSpeechSec * float64(time.Second))
}

// windowFrames is the level window in frames (at least the 0.5 s it needs).
func (p LevelParams) windowFrames() int {
	return max(int(math.Round(p.WindowSec/audio.FrameDuration.Seconds())), int(audio.SpeechWindowMin/audio.FrameDuration))
}

// follow is the rf follower's numbers at p for a call whose gain index to P.56
// gap is gapDb.
func (p LevelParams) follow(gapDb float64) rf.FollowParams {
	fp := rf.DefaultFollowParams(p.TargetDb, gapDb)
	fp.RateDb = p.FollowDbPerSec * audio.FrameDuration.Seconds()
	fp.ThreshDb = p.LimitDb
	fp.ReleaseFrames = max(int(math.Round(p.LimitReleaseSec/audio.FrameDuration.Seconds())), 1)
	fp.MaxCutDb = p.MaxCutDb
	return fp
}

// desired is the correction a call whose active speech reads levelDb (P.56,
// dBov) asks for: the target minus the level, limited to HatLevelMinDb..
// HatLevelMaxDb, and never a boost for a level under HatLevelBoostFloorDb
// (a kerchunk, an open mic or noise).
func (p LevelParams) desired(levelDb float64) float64 {
	d := min(max(p.TargetDb-levelDb, HatLevelMinDb), HatLevelMaxDb)
	if levelDb < HatLevelBoostFloorDb {
		d = min(d, 0)
	}
	return d
}

// followState is the decoder side's reading of a call so far, which the
// endpoint polls (see LevelParams.poll).
type followState struct {
	// Speech is how much active speech has been decoded; Level is the level of
	// the window of the last of it (dBov), HaveLevel once the window holds
	// audio.SpeechWindowMin.
	Speech    time.Duration
	Level     float64
	HaveLevel bool
	// Avg is the window level averaged over the call's speech so far (the
	// level the call settled at), over NAvg frames.
	Avg  float64
	NAvg int
	// Failed is set when the decoder is not giving the level: frames fail to
	// decode, or the meter lost frames of the call. The call is not leveled.
	Failed bool
}

// poll is the answer to the endpoint's poll: the level the follower follows
// and whether a hold may end. The decoded window level is the only input.
// When the decoder failed or fell behind the answer is Stop: the call is not
// leveled and the correction stays where it is. last is the poll of a hold that is ending without a release (the call
// ended or stalled before HatHoldSpeech): the decoded level so far, or
// nothing (the call plays at 0 dB).
func (p LevelParams) poll(s followState, last bool) rf.FollowPoll {
	if !s.Failed {
		if s.HaveLevel {
			return rf.FollowPoll{Have: true, Db: p.desired(s.Level), Release: s.Speech >= p.holdSpeech()}
		}
		return rf.FollowPoll{}
	}
	return rf.FollowPoll{Release: true, Stop: true}
}

// Start labels of a call: where its first correction came from.
const (
	StartMemory = "memory" // the station's remembered level
	StartHeld   = "held"   // a new station, held until its decoded level was known
	StartNone   = "none"   // a new station that ended before any reading, or whose decode failed (it plays at 0 dB)
)

// startLabel is the start of a held call at its release or last poll fp, cur
// being what it was (StartNone while the hold is open): a poll that releases
// or is the last decides it.
func startLabel(cur string, fp rf.FollowPoll, last bool) string {
	if cur != StartNone || !fp.Release && !last {
		return cur
	}
	if fp.Have {
		return StartHeld
	}
	return StartNone
}

// levelTrack is the decoder side of one call: its speech window and what it
// has averaged to. The live worker and the replay both feed it the same
// decoded frames.
type levelTrack struct {
	win   *audio.SpeechWindow
	sum   float64
	n     int
	level float64
	have  bool
}

func newLevelTrack(p LevelParams) *levelTrack {
	return &levelTrack{win: audio.NewSpeechWindow(p.windowFrames())}
}

// add counts one decoded frame (nil for one that failed to decode).
func (t *levelTrack) add(f *audio.Frame) {
	if f == nil || !t.win.Add(f) {
		return
	}
	if db, ok := t.win.LevelDb(); ok {
		t.level, t.have = db, true
		t.sum += db
		t.n++
	}
}

// state is the follow state after frames frames, fail of them failed, and lost
// whether the meter lost any.
func (t *levelTrack) state(frames, fail int, lost bool) followState {
	s := followState{Speech: t.win.Speech(), Level: t.level, HaveLevel: t.have, NAvg: t.n,
		Failed: lost || fail*10 > frames}
	if t.n > 0 {
		s.Avg = t.sum / float64(t.n)
	}
	return s
}

// settled is the level (dBov) the station is remembered at after a call: the
// window level averaged over its speech. A call whose decode failed has none.
func (s followState) settled() (float64, bool) {
	if !s.Failed && s.NAvg > 0 && s.Speech >= HatHoldSpeech {
		return s.Avg, true
	}
	return 0, false
}
