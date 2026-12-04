package node

import (
	"math"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The replay of a recorded call: the endpoint's and the meter's timeline run
// again frame by frame, at any LevelParams, on the call's recorded frames and
// their decoded audio. It calls the same pieces the live leveler does: the
// endpoint's own question marks and ramp (rf.LevelMarks, rf.LevelRamp, which
// the endpoint now uses itself) and the decision functions of hatdecide.go
// (decideLevel, holdDecision, readDec, readFor, memoryStart, decodedStart),
// so the numbers differ from the live ones only when the settings do.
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
	// The estimate's inputs at the time of the call (RecHeader).
	powGap, medGap float64
	hasMed         bool
	// memEst is the remembered estimate of the call's station, with hasMem.
	memEst float64
	hasMem bool
	// canDecode is whether the vocoder was available (a call with no decoded
	// frame at all is not held, as live).
	canDecode bool
}

// ReplayDecision is one answer of the leveler in a replay.
type ReplayDecision struct {
	Frame        int     `json:"frame"` // the frame the question was asked at
	SpeechFrames int     `json:"speechFrames"`
	Early        bool    `json:"early"`
	By           string  `json:"by"`
	EstimateDbov float64 `json:"estimateDbov"`
	CorrectionDb float64 `json:"correctionDb"`
}

// ReplayResult is what the leveler does with a call at some settings.
type ReplayResult struct {
	// Decided is whether the leveler ended with a decision, and then By,
	// EstimateDbov, CorrectionDb, Refined, Early and TargetDb are the numbers
	// of the call's log line (see RecLive).
	Decided      bool    `json:"decided"`
	By           string  `json:"by,omitempty"`
	EstimateDbov float64 `json:"estimateDbov"`
	TargetDb     float64 `json:"targetDb"`
	CorrectionDb float64 `json:"correctionDb"`
	Refined      bool    `json:"refined"`
	Early        bool    `json:"early"`
	// Hold is how a new station's hold ended: "decoded", "timeout",
	// "fallback" or "ended", "" when the call was not held (a remembered
	// station, or no vocoder). HeldMs is how long it lasted.
	Hold   string `json:"hold,omitempty"`
	HeldMs int64  `json:"heldMs"`
	// OutDbov is the call's decoded level plus the final correction (the live
	// log line's outDbov), absent without CallDbov.
	OutDbov  *float64 `json:"outDbov,omitempty"`
	CallDbov *float64 `json:"callDbov,omitempty"`
	// LeveledDbov is the P.56 level of the call's audio with the per-frame
	// gains applied (what the listener hears), absent with too little speech.
	LeveledDbov *float64 `json:"leveledDbov,omitempty"`
	// MaxGainDb and MinGainDb are the extremes of the per-frame gain.
	MaxGainDb float64 `json:"maxGainDb"`
	MinGainDb float64 `json:"minGainDb"`
	// Decisions are the answers in order.
	Decisions []ReplayDecision `json:"decisions,omitempty"`
	// GainDb is the gain of every frame, dB (the ramp included), for the
	// playback and the level curves; not sent in lists.
	GainDb []float32 `json:"-"`
	// MemUsed is the station memory's estimate the call started from, when it
	// did (the replay's own memory, see ReplaySequence).
	MemoryEstDbov *float64 `json:"memoryEstDbov,omitempty"`
}

// replayCall runs one call at p. The live meter's frame loop, in the order of
// the endpoint's: questions are asked as a frame arrives (from what the
// decoder had of the frames before it), then the frame is decoded, then a
// held call's decision is looked at.
func replayCall(p LevelParams, in replayIn) (res ReplayResult, rec hatLevelRec, started bool) {
	n := len(in.frames)
	res.GainDb = make([]float32, n)
	var marks rf.LevelMarks
	var ramp rf.LevelRamp
	acc := audio.NewRxAccum()
	base := time.Unix(0, 0)
	var has bool

	held := false
	var h hatHold
	releaseAt := -1
	switch {
	case p.MemoryOn && in.hasMem:
		var corr float64
		corr, rec = memoryStart(p, in.call, in.memEst)
		ramp.Set(corr, false, p.RampFrames)
		ramp.Release()
		has, started = true, true
		est := in.memEst
		res.MemoryEstDbov = &est
	case in.canDecode && p.HoldMaxSec > 0:
		held = true
	default:
	}
	// A held call plays its leading silence as it comes; the hold starts at
	// its first speech frame (marks.Speech, the endpoint's own test), frame
	// holdAt, and the limit counts from it. onAir is false while the speech is
	// held (nothing of it has played, so the correction applies at once).
	holdAt := -1
	onAir := true
	frames, fail := 0, 0
	lostSeen := false
	var prev hatDec
	prevLost := false
	end := func(i int, why string) {
		held = false
		res.Hold = why
		from := i + 1 // no speech held: only the frame the call ended on
		if holdAt >= 0 {
			from = holdAt
			res.HeldMs = int64(i-holdAt) * audio.FrameDuration.Milliseconds()
		}
		ramp.Release()
		onAir = true
		for j := from; j <= i; j++ {
			res.GainDb[j] = float32(ramp.Gain())
		}
		releaseAt = i
	}
	for i := 0; i < n; i++ {
		t := base.Add(time.Duration(i) * audio.FrameDuration)
		// 1. The endpoint's questions (levelFrame).
		if q, ask := marks.Add(in.frames[i][:]); ask {
			req := rf.LevelRequest{Slot: 1, Call: in.call, Mode: in.mode, ActivePowDb: q.ActivePowDb, MedianDb: q.MedianDb, SpeechFrames: q.SpeechFrames, Early: q.Early}
			est, by := levelEstimateGap(req, in.powGap, in.medGap, in.hasMed)
			if p56, ok := p.readFor(prev, req, !prevLost); ok {
				est, by = p56, "decoded"
			}
			corr, rec2, decision := decideLevel(p, levelAsk{req: req, est: est, by: by, rec: rec, hasRec: has})
			if decision {
				rec, has, started = rec2, true, true
				res.Decisions = append(res.Decisions, ReplayDecision{Frame: i, SpeechFrames: req.SpeechFrames, Early: req.Early, By: rec.by, EstimateDbov: round1(est), CorrectionDb: round1(corr)})
			}
			ramp.Set(corr, onAir, p.RampFrames)
		}
		if held && holdAt < 0 && marks.Speech() {
			holdAt, onAir = i, false
		}
		// 2. The decoder: this frame, as the meter's worker does it.
		if in.meterLost[i] {
			lostSeen = true
		} else {
			frames++
			if in.ok[i] && !in.noData[i] {
				f := in.pcm[i]
				acc.Add(&f, &f, 0, 0, false)
			} else {
				fail++
			}
			prev = readDec(acc, t, in.call, 0, frames, fail, !lostSeen)
			prevLost = lostSeen
			if held && !h.ready && !h.failed {
				switch {
				case !in.ok[i] || in.noData[i] || lostSeen:
					h.failed = true
				default:
					if ready, db := p.holdDecision(prev); ready {
						h.ready, h.p56, h.db = true, prev.p56, db
					}
				}
			}
		}
		// 3. The endpoint looks at the held call (holdCheck), once its speech
		// has started.
		if held && holdAt >= 0 {
			switch {
			case h.ready:
				rec, has, started = decodedStart(p, in.call, h.db, h.p56), true, true
				res.Decisions = append(res.Decisions, ReplayDecision{Frame: i, SpeechFrames: int(prev.speech / audio.FrameDuration), By: "decoded", EstimateDbov: round1(h.p56), CorrectionDb: round1(h.db)})
				ramp.Set(h.db, false, p.RampFrames)
				marks.SkipTo(rf.LevelSettleFrames)
				end(i, "decoded")
			case h.failed:
				end(i, "fallback")
			case holdAt >= 0 && time.Duration(i-holdAt)*audio.FrameDuration >= p.holdMax():
				end(i, "timeout")
			}
		}
		if !held || holdAt < 0 {
			if i > releaseAt {
				res.GainDb[i] = float32(ramp.Gain())
				ramp.Step()
			}
		}
	}
	if held { // the call ended while held (or before its first word)
		end(n-1, "ended")
	}
	res.Decided = started && rec.by != ""
	if res.Decided {
		res.By, res.EstimateDbov, res.TargetDb, res.CorrectionDb = rec.by, round1(rec.estUsed), round1(rec.targetDb), round1(rec.db)
		res.Refined, res.Early = rec.refined, rec.early
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, g := range res.GainDb {
		lo, hi = min(lo, float64(g)), max(hi, float64(g))
	}
	if n > 0 {
		res.MinGainDb, res.MaxGainDb = round1(lo), round1(hi)
	}
	return res, rec, started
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
