package node

import (
	"math"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The leveler's decisions as pure functions of their inputs. The live meter
// (hatMeter.level, publish, levelStart) and the replay of a recorded call
// (hatreplay.go) both call these, so a replay at the default settings makes
// the decisions the node made. Nothing here reads a clock, a lock or a queue.

// LevelParams are the leveler's tunable numbers. The defaults are the live
// constants (DefaultLevelParams); the live meter always runs on the defaults,
// and the Level review page replays recorded calls on other values.
type LevelParams struct {
	// TargetDb is the P.56 level (dBov) a call is leveled to.
	TargetDb float64 `json:"targetDb"`
	// HoldSpeechSec is how much decoded active speech a new station's call
	// needs before it is decided; HoldMaxSec is how long after its first voice
	// frame the call is held at most.
	HoldSpeechSec float64 `json:"holdSpeechSec"`
	HoldMaxSec    float64 `json:"holdMaxSec"`
	// DeadbandDb is how far from the target a call may be and be left alone.
	DeadbandDb float64 `json:"deadbandDb"`
	// StepDb is the least a new target must differ from the current
	// correction for the refinement to move, and the most it may raise it.
	StepDb float64 `json:"stepDb"`
	// RampFrames is how many frames a change on the air takes to arrive.
	RampFrames int `json:"rampFrames"`
	// MaxBoostDb and MaxCutDb limit the correction (up and down, both 0 or more).
	MaxBoostDb float64 `json:"maxBoostDb"`
	MaxCutDb   float64 `json:"maxCutDb"`
	// BoostFrames is how many speech frames a call needs before a decision
	// not decoded may raise it, and BoostFloorDb the estimate below which a call
	// is never raised.
	BoostFrames  int     `json:"boostFrames"`
	BoostFloorDb float64 `json:"boostFloorDb"`
	// EarlyOn lets the early mark cut a call that is already EarlyDb over the
	// target.
	EarlyOn bool    `json:"earlyOn"`
	EarlyDb float64 `json:"earlyDb"`
	// MemoryOn levels a station heard before from its first frame.
	MemoryOn bool `json:"memoryOn"`
}

// DefaultLevelParams are the live constants.
func DefaultLevelParams() LevelParams {
	return LevelParams{TargetDb: HatDefaultRefDb, HoldSpeechSec: HatHoldSpeech.Seconds(), HoldMaxSec: rf.DefaultLevelHoldMax.Seconds(),
		DeadbandDb: HatLevelDeadbandDb, StepDb: HatLevelStepDb, RampFrames: rf.LevelRampFrames, MaxBoostDb: HatLevelMaxDb, MaxCutDb: -HatLevelMinDb,
		BoostFrames: HatLevelBoostFrames, BoostFloorDb: HatLevelBoostFloorDb, EarlyOn: true, EarlyDb: HatLevelEarlyDb, MemoryOn: true}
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
	p.HoldSpeechSec = f(p.HoldSpeechSec, 0.1, 3, d.HoldSpeechSec)
	p.HoldMaxSec = f(p.HoldMaxSec, 0, 5, d.HoldMaxSec)
	p.DeadbandDb = f(p.DeadbandDb, 0, 12, d.DeadbandDb)
	p.StepDb = f(p.StepDb, 0.5, 12, d.StepDb)
	p.MaxBoostDb = f(p.MaxBoostDb, 0, 20, d.MaxBoostDb)
	p.MaxCutDb = f(p.MaxCutDb, 0, 40, d.MaxCutDb)
	p.BoostFloorDb = f(p.BoostFloorDb, -80, -20, d.BoostFloorDb)
	p.EarlyDb = f(p.EarlyDb, 0, 30, d.EarlyDb)
	p.RampFrames = min(max(p.RampFrames, 0), 150)
	p.BoostFrames = min(max(p.BoostFrames, 0), 400)
	return p
}

// holdSpeech is HoldSpeechSec as a duration.
func (p LevelParams) holdSpeech() time.Duration {
	return time.Duration(p.HoldSpeechSec * float64(time.Second))
}

// holdMax is HoldMaxSec as a duration.
func (p LevelParams) holdMax() time.Duration {
	return time.Duration(p.HoldMaxSec * float64(time.Second))
}

// correctionTo is the correction toward targetDb for a call whose estimated
// P.56 level is estDb, limited to -MaxCutDb..MaxBoostDb, 0 inside the
// deadband. A raise needs BoostFrames speech frames; with fewer, a positive
// result is 0 (a cut may apply from the first decision). An estimate below
// BoostFloorDb is never raised either.
func (p LevelParams) correctionTo(targetDb, estDb float64, speechFrames int) float64 {
	d := targetDb - estDb
	if math.Abs(d) < p.DeadbandDb || (d > 0 && (speechFrames < p.BoostFrames || estDb < p.BoostFloorDb)) {
		return 0
	}
	return min(max(d, -p.MaxCutDb), p.MaxBoostDb)
}

// refine is the correction after a later reading of a call whose current
// correction is first, when the reading asks for target: first when target is
// within StepDb of it; a cut (target at least StepDb lower) in full, so a call
// that started quiet and turns out loud is not left blasting; a raise (at least
// StepDb higher) by at most StepDb, so the level never jumps up.
func (p LevelParams) refine(first, target float64) float64 {
	if math.Abs(target-first) < p.StepDb {
		return first
	}
	return min(target, first+p.StepDb)
}

// holdDecision is whether a held call can be decided from what has been
// decoded of it (d), and the correction: the decoded P.56 so far toward the
// target, a raise allowed (the level is decoded, so no BoostFrames wait; the
// floor still applies).
func (p LevelParams) holdDecision(d hatDec) (ready bool, db float64) {
	if !d.usable || d.speech < p.holdSpeech() {
		return false, 0
	}
	return true, p.correctionTo(p.TargetDb, d.p56, p.BoostFrames)
}

// readDec is the worker's reading of a call from what it has decoded so far
// (acc, frames counted and failed), usable when there is speech, it decoded
// well and no frame was lost to the queue (lostOK).
func readDec(acc *audio.RxAccum, now time.Time, call, lostAt uint64, frames, fail int, lostOK bool) hatDec {
	sum, sok := acc.Summary(now)
	d := hatDec{call: call, speech: acc.SpeechDuration(), lostAt: lostAt}
	d.usable = sok && sum.P56Db > audio.FloorDb && fail*10 <= frames && lostOK
	if d.usable {
		d.p56 = sum.P56Db
	}
	return d
}

// readFor is the decoded P.56 level (dBov) of the call a question r is about,
// when d has enough of it: at least the hold's speech and half of the speech
// the question's mark stands for. Not for an early question or a Bridge call
// (never decoded). lostOK is whether no frame of the call was lost to the queue.
func (p LevelParams) readFor(d hatDec, r rf.LevelRequest, lostOK bool) (float64, bool) {
	if r.Bridge || r.Early || d.call != r.Call || !d.usable || !lostOK {
		return 0, false
	}
	need := max(p.holdSpeech(), time.Duration(r.SpeechFrames)*audio.FrameDuration/2)
	return d.p56, d.speech >= need
}

// levelAsk is one question to the leveler with what it is decided from.
type levelAsk struct {
	req     rf.LevelRequest
	est     float64     // the estimate (decoded P.56 when there is one)
	by      string      // how it was estimated: "decoded", "median" or "power"
	trimDb  float64     // a Bridge call's trim above the target
	rec     hatLevelRec // the call's record so far (zero for none)
	hasRec  bool        // rec is this call's
	decided bool        // false: a no-op (the early question that cut nothing)
}

// decideLevel is the leveler's answer to one question (hatMeter.level's
// rules): the correction, the call's new record, and whether it is a decision
// (false for an early question that changed nothing: the record is then not
// stored). The early question cuts only a call at least EarlyDb over the
// target; the first decides; the settle refines (see hatMeter.level).
func decideLevel(p LevelParams, a levelAsk) (corr float64, rec hatLevelRec, decision bool) {
	r, est, by := a.req, a.est, a.by
	target := p.TargetDb
	if r.Bridge {
		target += a.trimDb
	}
	again := a.hasRec && a.rec.call == r.Call
	rec = a.rec
	if !again {
		rec = hatLevelRec{}
	}
	live := p.correctionTo(target, est, r.SpeechFrames)
	if r.Early {
		// Not a decision: it only cuts a call that is already very hot, and
		// leaves the rest (and the estimate kept for the memory) to the first.
		if !p.EarlyOn || est-target < p.EarlyDb || live >= rec.db || rec.mem && live > rec.memDb-p.StepDb {
			return rec.db, rec, false
		}
		rec.call, rec.db, rec.targetDb, rec.early = r.Call, live, target, true
		rec.by, rec.estUsed, rec.refined = by, est, rec.mem
		return live, rec, true
	}
	prev := rec.db
	corr = live
	if rec.mem {
		// Leveled from memory: the live reading may only cut further.
		if live > rec.memDb-p.StepDb {
			live = rec.memDb
		}
		corr = p.refine(prev, live)
	} else if again {
		corr = p.refine(prev, live) // after an early cut, or the first decision
	}
	rec.call, rec.db, rec.est, rec.has, rec.targetDb = r.Call, corr, est, true, target
	if rec.mem && corr == rec.memDb {
		rec.by, rec.estUsed, rec.refined = "memory", rec.memEst, false
	} else {
		rec.by, rec.estUsed, rec.refined = by, est, rec.refined || again && corr != prev
	}
	return corr, rec, true
}

// memoryStart is the correction and record of a call from a remembered
// station at its header, from the remembered estimate est.
func memoryStart(p LevelParams, call uint64, est float64) (float64, hatLevelRec) {
	corr := p.correctionTo(p.TargetDb, est, p.BoostFrames)
	return corr, hatLevelRec{call: call, db: corr, mem: true, by: "memory", estUsed: est, targetDb: p.TargetDb, memDb: corr, memEst: est}
}

// decodedStart is the record of a held call decided from its decoded audio.
func decodedStart(p LevelParams, call uint64, db, p56 float64) hatLevelRec {
	return hatLevelRec{call: call, db: db, est: p56, has: true, targetDb: p.TargetDb, by: "decoded", estUsed: p56}
}
