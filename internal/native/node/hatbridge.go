package node

import (
	"math"

	"github.com/w1jar/nodespot/internal/native/rf"
)

// The Bridge's leveler (AllStar, EchoLink, P25 and M17 calls). Their audio is
// never decoded by the meter, so they keep the estimate-and-trim decision of
// the gain index reading: rf.Endpoint asks hatMeter.level at the early, first
// and settle marks (rf.LevelMarks), and the answer is the correction of the
// frames that follow. The AMBE net calls do not use it: they follow their
// decoded level (see hatdecide.go).

// bridgeCorrectionTo is the correction toward targetDb for a call whose
// estimated P.56 level is estDb, limited to HatLevelMinDb..HatLevelMaxDb, 0
// inside the deadband. A raise needs HatLevelBoostFrames speech frames; with
// fewer, a positive result is 0 (a cut may apply from the first decision). An
// estimate below HatLevelBoostFloorDb is never raised either.
func bridgeCorrectionTo(targetDb, estDb float64, speechFrames int) float64 {
	d := targetDb - estDb
	if math.Abs(d) < HatLevelDeadbandDb || (d > 0 && (speechFrames < HatLevelBoostFrames || estDb < HatLevelBoostFloorDb)) {
		return 0
	}
	return min(max(d, HatLevelMinDb), HatLevelMaxDb)
}

// bridgeRefine is the correction after a later reading of a call whose
// current correction is first, when the reading asks for target: first when
// target is within HatLevelStepDb of it; a cut in full, so a call that started
// quiet and turns out loud is not left blasting; a raise by at most
// HatLevelStepDb, so the level never jumps up.
func bridgeRefine(first, target float64) float64 {
	if math.Abs(target-first) < HatLevelStepDb {
		return first
	}
	return min(target, first+HatLevelStepDb)
}

// hatLevelRec is the correction the leveler gave a Bridge call of a slot.
type hatLevelRec struct {
	call uint64
	db   float64 // the latest correction: the call's final one when it ends
	est  float64 // the latest estimate of the call's P.56 level, dBov
	// targetDb is the level the correction aims at (HatDefaultRefDb plus the
	// trim).
	targetDb float64
	has      bool // est is set (the leveler was asked)
	// What the call's log line reports: the estimate and estimator the final
	// correction rests on, and whether it was refined.
	by      string
	estUsed float64
	refined bool
	// early is set when the call was cut at the early mark.
	early bool
}

// levelAsk is one question to the Bridge's leveler with what it is decided from.
type levelAsk struct {
	req    rf.LevelRequest
	est    float64     // the estimate
	by     string      // how it was estimated: "median" or "power"
	trimDb float64     // the call's trim above the target
	rec    hatLevelRec // the call's record so far (zero for none)
	hasRec bool        // rec is this call's
}

// decideLevel is the Bridge leveler's answer to one question: the correction,
// the call's new record, and whether it is a decision (false for an early
// question that changed nothing: the record is then not stored). The early
// question cuts only a call at least HatLevelEarlyDb over the target; the
// first decides; the settle refines.
func decideLevel(a levelAsk) (corr float64, rec hatLevelRec, decision bool) {
	r, est, by := a.req, a.est, a.by
	target := HatDefaultRefDb + a.trimDb
	again := a.hasRec && a.rec.call == r.Call
	rec = a.rec
	if !again {
		rec = hatLevelRec{}
	}
	live := bridgeCorrectionTo(target, est, r.SpeechFrames)
	if r.Early {
		if est-target < HatLevelEarlyDb || live >= rec.db {
			return rec.db, rec, false
		}
		rec.call, rec.db, rec.targetDb, rec.early = r.Call, live, target, true
		rec.by, rec.estUsed = by, est
		return live, rec, true
	}
	prev := rec.db
	corr = live
	if again {
		corr = bridgeRefine(prev, live) // after an early cut, or the first decision
	}
	rec.call, rec.db, rec.est, rec.has, rec.targetDb = r.Call, corr, est, true, target
	rec.by, rec.estUsed, rec.refined = by, est, rec.refined || again && corr != prev
	return corr, rec, true
}
