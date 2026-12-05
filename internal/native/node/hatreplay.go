package node

import (
	"math"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The replay of a recorded call: the endpoint's and the meter's timeline run
// again frame by frame, at any LevelParams, on the call's recorded frames and
// their decoded audio. It runs the same pieces the live leveler does: the
// endpoint's own follower and limiter (rf.Follower) and the poll, start and
// window functions of hatdecide.go (LevelParams.poll, startLabel,
// levelTrack), so the numbers differ from the live ones only when the
// settings do.
//
// What it assumes, because it cannot know it: frames arrive exactly every
// 20 ms (the live timing had jitter, which is not recorded), and the decoder
// is one frame behind the endpoint (the live one is a few frames behind, more
// when busy). The gain the replay applies to the audio is a plain dB gain on
// the decoded samples (replayPCM); the node's own playback of a leveled call
// (WAV and radio) applies it in the AMBE domain, as the driver does.

// replayIn is a recorded call, ready to replay.
type replayIn struct {
	call   uint64
	mode   string // the leveler's mode (dmr, ysf or nxdn)
	frames [][vocoder.AMBEBytes]byte
	// noData and meterLost mark frames (see RecHeader.Lost and MeterLost).
	noData, meterLost []bool
	// pcm holds the decoded audio of each frame, ok whether it decoded.
	pcm []audio.Frame
	ok  []bool
	// The radio's own mean power gap at the time of the call (RecHeader): the
	// limiter's reference before it has seen speech.
	powGap float64
	// memLevel is the remembered level (dBov) of the call's station, with hasMem.
	memLevel float64
	hasMem   bool
	// canDecode is whether the vocoder was available (a call with no decoded
	// frame at all is not held, as live).
	canDecode bool
}

// ReplayResult is what the leveler does with a call at some settings.
type ReplayResult struct {
	// Start is how the call began: memory, held or none: the live log line's
	// start. Failed is set when the vocoder failed or the meter fell behind:
	// the leveler stopped for the call (see LevelParams.poll).
	Start  string `json:"start"`
	Failed bool   `json:"failed,omitempty"`
	// Hold is how a new station's hold ended: "decoded", "failed" or
	// "ended", "" when the call was not held (a remembered
	// station, or no vocoder). HeldMs is how long it lasted.
	Hold   string `json:"hold,omitempty"`
	HeldMs int64  `json:"heldMs"`
	// StartDb is the correction the call started at, AvgGainDb, MinGainDb and
	// MaxGainDb the gain over its speech (the limiter's cut included),
	// LimitedMs and LimitMaxDb how long and how far the limiter cut.
	StartDb    float64 `json:"startDb"`
	AvgGainDb  float64 `json:"avgGainDb"`
	MinGainDb  float64 `json:"minGainDb"`
	MaxGainDb  float64 `json:"maxGainDb"`
	LimitedMs  int64   `json:"limitedMs"`
	LimitMaxDb float64 `json:"limitMaxDb"`
	// OutDbov is the call's decoded level plus the mean gain (the live log
	// line's outDbov), absent without CallDbov.
	OutDbov  *float64 `json:"outDbov,omitempty"`
	CallDbov *float64 `json:"callDbov,omitempty"`
	// LeveledDbov is the P.56 level of the call's audio with the per-frame
	// gains applied (what the listener hears), absent with too little speech.
	LeveledDbov *float64 `json:"leveledDbov,omitempty"`
	// GainDb is the gain of every frame, dB, for the playback and the level
	// curves; not sent in lists.
	GainDb []float32 `json:"-"`
	// Settled is the level (dBov) the call settled at, which the station memory
	// takes, when there is one.
	Settled *float64 `json:"settledDbov,omitempty"`
	// MemoryDbov is the remembered level the call started from, when it did
	// (the replay's own memory, see ReplaySequence).
	MemoryDbov *float64 `json:"memoryDbov,omitempty"`
}

// replayCall runs one call at p. The live meter's frame loop, in the order of
// the endpoint's: the follower is polled as a frame arrives (from what the
// decoder had of the frames before it), then the frame is decoded, then a
// held call's release is looked at.
func replayCall(p LevelParams, in replayIn) (res ReplayResult, settled followState) {
	n := len(in.frames)
	res.GainDb = make([]float32, n)
	fol := rf.NewFollower(p.follow(in.powGap))
	trk := newLevelTrack(p)
	var egm dmr.GainMeter // the endpoint's own gain index meter

	res.Start = StartNone
	held := false
	switch {
	case p.MemoryOn && in.hasMem:
		res.Start = StartMemory
		fol.Start(p.desired(in.memLevel))
		m := in.memLevel
		res.MemoryDbov = &m
	case in.canDecode:
		held = true
	}
	// The speech gate: the frames before the first speech frame are dropped
	// (never written, GainDb 0). A held call's hold starts at that frame,
	// holdAt, and has no time limit.
	holdAt := -1
	spoke := false
	type qf struct {
		lv     float64
		speech bool
	}
	q := make([]qf, n)
	frames, fail := 0, 0
	lostSeen := false
	// failed is the call's failure, sticky as live (hatFollow.markFailed). With
	// no vocoder every frame failed live.
	failed := !in.canDecode
	prev := followState{Failed: failed}
	poll := func(st followState, last bool) rf.FollowPoll {
		fp := p.poll(st, last)
		switch {
		case fp.Stop:
			fol.Freeze() // not leveled: the gain stays where it is
		case fp.Have && !math.IsNaN(fp.Db) && !math.IsInf(fp.Db, 0):
			fol.Want(fp.Db)
		}
		res.Start = startLabel(res.Start, fp, last)
		return fp
	}
	write := func(j int) { res.GainDb[j] = float32(fol.Frame(q[j].lv, q[j].speech)) }
	end := func(i int, st followState, release bool, why string) {
		if !release {
			poll(st, true) // the best correction there is
		}
		held = false
		res.Hold = why
		from := i + 1 // no speech held: only the frame the call ended on
		if holdAt >= 0 {
			from = holdAt
			res.HeldMs = int64(i-holdAt) * audio.FrameDuration.Milliseconds()
		}
		fol.Jump() // nothing has played yet: the call starts at the correction
		for j := from; j <= i; j++ {
			write(j)
		}
	}
	var cur followState
	// check is the endpoint's holdCheck: poll the held call and end the hold on
	// a release, or force (the call ended).
	check := func(i int, force bool) {
		fp := poll(cur, false)
		switch {
		case fp.Release && fp.Stop:
			end(i, cur, true, "failed")
		case fp.Release:
			end(i, cur, true, "decoded")
		case force:
			end(i, cur, false, "ended")
		}
	}
	for i := 0; i < n; i++ {
		// 1. The endpoint reads the frame and, not held, polls the follower.
		egm.Add(dmr.AMBE(in.frames[i]))
		lv, voice := egm.LastLevel()
		q[i] = qf{lv: lv, speech: voice && lv > dmr.SpeechFloorDb}
		if !held {
			poll(prev, false)
		} else if holdAt < 0 && q[i].speech {
			holdAt = i
		}
		// 2. The decoder: this frame, as the meter's worker does it.
		if in.meterLost[i] {
			lostSeen = true
		} else {
			frames++
			if in.ok[i] && !in.noData[i] {
				f := in.pcm[i]
				trk.add(&f)
			} else {
				fail++
				trk.add(nil)
			}
			prev = trk.state(frames, fail, lostSeen)
			failed = failed || prev.Failed // a failure stays for the rest of the call
			prev.Failed = failed
		}
		cur = prev
		// 3. The gate drops the leading silence; the endpoint looks at the held
		// call (holdCheck) once its speech has started.
		if !spoke && !q[i].speech {
			continue
		}
		spoke = true
		if held && holdAt >= 0 {
			check(i, false)
			continue
		}
		write(i)
	}
	if held { // the call ended while held (or before its first word)
		if holdAt >= 0 {
			check(n-1, true)
		} else {
			res.Hold = "ended"
		}
	}
	res.Failed = cur.Failed
	st := fol.Stats()
	res.StartDb = round1(st.StartDb)
	res.AvgGainDb, res.MinGainDb, res.MaxGainDb = round1(st.AvgDb), round1(st.MinDb), round1(st.MaxDb)
	res.LimitedMs = int64(st.LimitedFrames) * audio.FrameDuration.Milliseconds()
	res.LimitMaxDb = round1(st.LimitMaxDb)
	if lv, ok := cur.settled(); ok {
		v := round1(lv)
		res.Settled = &v
	}
	return res, cur
}

// replayPCM is a frame with a gain of db dB applied (clipped), the
// replay's stand-in for the driver's AMBE-domain gain (see the file comment).
func replayPCM(f audio.Frame, db float64) audio.Frame {
	if db == 0 {
		return f
	}
	k := math.Pow(10, db/20)
	for i, v := range f {
		f[i] = int16(math.Max(-32768, math.Min(32767, math.Round(float64(v)*k))))
	}
	return f
}

// callP56 is the P.56 level of frames (decoded ones only), gains applied when
// gain is not nil, and whether there is enough speech to read it.
func callP56(pcm []audio.Frame, ok []bool, gain []float32) (float64, bool) {
	acc := audio.NewRxAccum()
	for i := range pcm {
		if !ok[i] {
			continue
		}
		f := pcm[i]
		if gain != nil {
			f = replayPCM(f, float64(gain[i]))
		}
		acc.Add(&f, &f, 0, 0, false)
	}
	sum, sok := acc.Summary(time.Unix(0, 0))
	if !sok || acc.SpeechDuration() < HatMinSpeech || sum.P56Db <= audio.FloorDb {
		return 0, false
	}
	return sum.P56Db, true
}

// CurvePoint is the decoded P.56 level of one half second of a call, before
// and after leveling (absent: no speech in it).
type CurvePoint struct {
	AtSec    float64  `json:"atSec"`
	BeforeDb *float64 `json:"beforeDbov,omitempty"`
	AfterDb  *float64 `json:"afterDbov,omitempty"`
	GainDb   float64  `json:"gainDb"`
}

// curveFrames is a curve window: 25 frames, 0.5 s.
const curveFrames = 25

// levelCurve is the call's level per half second.
func levelCurve(pcm []audio.Frame, ok []bool, gain []float32) []CurvePoint {
	var out []CurvePoint
	for s := 0; s < len(pcm); s += curveFrames {
		e := min(s+curveFrames, len(pcm))
		var before, after []audio.Frame
		var g float64
		for i := s; i < e; i++ {
			if !ok[i] {
				continue
			}
			before = append(before, pcm[i])
			after = append(after, replayPCM(pcm[i], float64(gain[i])))
			g += float64(gain[i])
		}
		pt := CurvePoint{AtSec: float64(s) * audio.FrameDuration.Seconds()}
		if len(before) > 0 {
			pt.GainDb = round1(g / float64(len(before)))
			if db, _, k := audio.P56Of(before); k {
				v := round1(db)
				pt.BeforeDb = &v
			}
			if db, _, k := audio.P56Of(after); k {
				v := round1(db)
				pt.AfterDb = &v
			}
		}
		out = append(out, pt)
	}
	return out
}
