package rf

import (
	"math"
	"sort"
)

// The leveler of a network call on its way to the radio is one loop with two
// parts, both run per frame written (Follower): a slow follower that moves the
// call's correction toward the level the meter wants (SetLevelFollow), at a
// limited rate, and a fast limiter that cuts a frame much louder than the
// call's own running level, with no latency. The endpoint and a replay of a
// recorded call both use Follower, so a replay makes the live decisions.
const (
	// FollowRateDb is how far the applied correction may move toward the
	// wanted one per frame written: 0.12 dB per 20 ms frame, 6 dB per second.
	FollowRateDb = 0.12
	// LimitThreshDb is how much louder than the call's running level (gain
	// index scale) a frame may be before the limiter cuts it.
	LimitThreshDb = 6.0
	// LimitReleaseFrames is how many frames the limiter's extra cut takes to
	// release to 0 (about 0.3 s).
	LimitReleaseFrames = 15
	// LimitMaxCutDb is the most extra cut the limiter adds.
	LimitMaxCutDb = 18.0
	// LimitRefFrames is how many speech frames the running level covers (about
	// 2 s), and LimitRefMin how many it needs before it is used; until then the
	// level implied by the correction and the target stands in.
	LimitRefFrames = 100
	LimitRefMin    = 10
	// FollowMinDb and FollowMaxDb clamp the GainDb a frame carries (the same
	// limits as the correction itself). The modem driver also caps the total of
	// its receive level and GainDb at -24 dB (a cut it cannot make deeper), so a
	// frame at the clamp may still be cut less than asked there.
	FollowMinDb = -24.0
	FollowMaxDb = 6.0
)

// FollowParams are the follower's numbers.
type FollowParams struct {
	// TargetDb is the P.56 level (dBov) the call is leveled to, and GapDb the
	// offset P.56 minus the gain index level (HatDefaultGapDb): together with
	// the applied correction they give the gain index level a call at the
	// target would have, the limiter's reference until it has seen
	// LimitRefMin speech frames.
	TargetDb, GapDb float64
	// RateDb is the follower's step per frame, dB.
	RateDb float64
	// ThreshDb, ReleaseFrames and MaxCutDb are the limiter's threshold, release
	// and largest extra cut.
	ThreshDb      float64
	ReleaseFrames int
	MaxCutDb      float64
	// RefFrames and RefMin are the running level's span and its minimum.
	RefFrames, RefMin int
}

// DefaultFollowParams are the live settings for a call with the given target
// and gap.
func DefaultFollowParams(targetDb, gapDb float64) FollowParams {
	return FollowParams{TargetDb: targetDb, GapDb: gapDb, RateDb: FollowRateDb, ThreshDb: LimitThreshDb,
		ReleaseFrames: LimitReleaseFrames, MaxCutDb: LimitMaxCutDb, RefFrames: LimitRefFrames, RefMin: LimitRefMin}
}

// FollowStats is what a Follower did over a call, for its log line. The gain
// figures are over the speech frames only (what the follower and limiter
// applied to them, extra cut included).
type FollowStats struct {
	// StartDb is the gain of the first frame written.
	StartDb float64
	// AvgDb, MinDb and MaxDb are the mean, lowest and highest GainDb of the
	// speech frames (0 when there were none).
	AvgDb, MinDb, MaxDb float64
	// SpeechFrames is how many speech frames the figures cover.
	SpeechFrames int
	// LimitedFrames is how many frames the limiter cut (the extra above 0),
	// LimitMaxDb its largest extra cut.
	LimitedFrames int
	LimitMaxDb    float64
}

// Follower is the gain of one network call: the applied correction, the
// limiter and the running level. The zero value is not usable; use
// NewFollower. It is the endpoint's own bookkeeping and also what a replay of
// a recorded call runs. Not safe for concurrent use.
type Follower struct {
	p                FollowParams
	applied, desired float64
	ring             []float64 // gain index level of the last RefFrames speech frames
	head, n          int
	sorted           []float64 // scratch for the median
	extra, peak      float64   // the limiter's extra cut now, and where its release started
	started          bool
	frozen           bool // not leveled any more: Freeze
	st               FollowStats
	gainSum          float64
}

// NewFollower returns a follower at correction 0.
func NewFollower(p FollowParams) *Follower {
	if p.RefFrames <= 0 {
		p.RefFrames = LimitRefFrames
	}
	return &Follower{p: p, ring: make([]float64, p.RefFrames), sorted: make([]float64, 0, p.RefFrames)}
}

func clampDb(db float64) float64 {
	if math.IsNaN(db) {
		return 0
	}
	return min(max(db, FollowMinDb), FollowMaxDb)
}

// Start sets the correction the call starts at (a remembered station's, or the
// first one a held call is released at): the frames carry it at once.
func (f *Follower) Start(db float64) {
	f.desired = clampDb(db)
	f.applied = f.desired
}

// Want sets the correction the follower moves toward.
func (f *Follower) Want(db float64) { f.desired = clampDb(db) }

// Jump puts the applied correction at the wanted one: nothing of the call has
// played yet (a hold that ends).
func (f *Follower) Jump() { f.applied = f.desired }

// Freeze stops the leveling of the call: the gain stays where it is now (the
// limiter's cut included) for the rest of the call, with no further follower
// step and no limiter. Used when the decoder failed or fell behind.
func (f *Follower) Freeze() {
	f.applied = clampDb(f.applied - f.extra)
	f.desired, f.extra, f.frozen = f.applied, 0, true
}

// Applied and Desired are the applied and the wanted correction.
func (f *Follower) Applied() float64 { return f.applied }
func (f *Follower) Desired() float64 { return f.desired }

// Reference is the level (gain index scale) the limiter compares a frame
// with: the median of the call's last RefFrames speech frames once it has
// RefMin of them (a loud word is a minority, so it does not lift the level it
// is judged against), else the level a call at the target would have at the
// correction applied now.
func (f *Follower) Reference() float64 {
	if f.n >= f.p.RefMin {
		f.sorted = append(f.sorted[:0], f.ring[:f.n]...)
		sort.Float64s(f.sorted)
		return f.sorted[f.n/2]
	}
	return f.p.TargetDb - f.applied - f.p.GapDb
}

// Frame is the GainDb of the next frame written: the follower steps one frame
// toward the wanted correction, and, for a speech frame (speech, with its gain
// index level levelDb), the limiter cuts it when it is more than ThreshDb above
// the running level, at once, and releases over ReleaseFrames. The result is
// clamped to FollowMinDb..FollowMaxDb.
func (f *Follower) Frame(levelDb float64, speech bool) float64 {
	if f.frozen {
		return f.record(f.applied, speech)
	}
	if d := f.desired - f.applied; math.Abs(d) <= f.p.RateDb {
		f.applied = f.desired
	} else {
		f.applied += math.Copysign(f.p.RateDb, d)
	}
	need := 0.0
	if speech {
		ref := f.Reference()
		ceil := ref + f.p.ThreshDb
		need = min(max(levelDb-ceil, 0), f.p.MaxCutDb)
		f.push(levelDb)
	}
	if need >= f.extra {
		f.extra, f.peak = need, need
	} else if f.p.ReleaseFrames > 0 {
		f.extra = max(f.extra-f.peak/float64(f.p.ReleaseFrames), need, 0)
		if f.extra < 1e-9 {
			f.extra = 0 // rounding: the release ends on its last frame
		}
	} else {
		f.extra = need
	}
	return f.record(clampDb(f.applied-f.extra), speech)
}

// record counts the gain g of the frame just written and returns it.
func (f *Follower) record(g float64, speech bool) float64 {
	if !f.started {
		f.started, f.st.StartDb = true, g
	}
	if f.extra > 0 {
		f.st.LimitedFrames++
		f.st.LimitMaxDb = max(f.st.LimitMaxDb, f.extra)
	}
	if speech {
		if f.st.SpeechFrames == 0 {
			f.st.MinDb, f.st.MaxDb = g, g
		}
		f.st.SpeechFrames++
		f.gainSum += g
		f.st.MinDb, f.st.MaxDb = min(f.st.MinDb, g), max(f.st.MaxDb, g)
	}
	return g
}

func (f *Follower) push(db float64) {
	if f.n < len(f.ring) {
		f.n++
	}
	f.ring[f.head] = db
	if f.head++; f.head == len(f.ring) {
		f.head = 0
	}
}

// Stats is what the follower did so far.
func (f *Follower) Stats() FollowStats {
	s := f.st
	if s.SpeechFrames > 0 {
		s.AvgDb = f.gainSum / float64(s.SpeechFrames)
	}
	return s
}
