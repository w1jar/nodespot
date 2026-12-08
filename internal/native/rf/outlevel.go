package rf

import (
	"math"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The outgoing level shifts the AMBE+2 voice of the radio's own calls on their
// way to the mode by one fixed amount for the whole call (no per-call
// adjustment), so a radio that reads too hot or too quiet lands near the
// level check's target on the network. It applies only where the frames pass
// through as they are: a DMR network (BrandMeister, DMR+, TGIF, the DMR echo
// talkgroup included), a YSF or NXDN mode on a YSF or NXDN hat, a YSF or NXDN
// mode through a Reflector, and the Parrot (so the owner hears it). The Bridge
// decodes the frames and levels them itself (AllStar, EchoLink, P25, M17), so
// it is left alone, and so is a hat that carries another codec (P25).
const (
	// MinOutLevelDb and MaxOutLevelDb limit the outgoing level. A cut of the
	// radio's frames never nears the -24 dB total cut that spoils the coarse
	// low end of the AMBE gain table (the driver's capCut), as no other
	// level applies to them.
	MinOutLevelDb = -12.0
	MaxOutLevelDb = 6.0
)

// ClampOutLevel is db limited to MinOutLevelDb..MaxOutLevelDb and rounded to
// 0.5 dB; NaN and infinities are 0 (unchanged).
func ClampOutLevel(db float64) float64 {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		return 0
	}
	return min(max(math.Round(db*2)/2, MinOutLevelDb), MaxOutLevelDb) + 0 // + 0: never -0
}

// SetOutLevel sets the outgoing level in dB (see ClampOutLevel; 0 leaves the
// frames untouched). It applies from the next RF call: a call on the air keeps
// the level it started with.
func (e *Endpoint) SetOutLevel(db float64) {
	e.mu.Lock()
	e.outDb = ClampOutLevel(db)
	e.mu.Unlock()
}

// outShifts reports whether the frames the radio sends to m pass through as
// they are, so the outgoing level applies: not the Bridge, and not a hat that
// carries IMBE (P25).
func (e *Endpoint) outShifts(m mode.FrameMode) bool {
	if m == nil || e.cfg.Codec != network.CodecAMBE {
		return false
	}
	switch m.(type) {
	case *Bridge:
		return false
	case *Reflector, *Parrot:
		return true
	}
	switch mode.BaseOf(m.Name()) {
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon, mode.YSF, mode.NXDN:
		return true
	}
	return false
}

// outShift is the adjuster of a new RF call to m (one per call), nil when the
// level is 0 or does not apply.
func (e *Endpoint) outShift(m mode.FrameMode) *dmr.GainAdjuster {
	if e.outDb == 0 || !e.outShifts(m) {
		return nil
	}
	return dmr.NewGainShift(e.outDb)
}

// shiftOut is the frame data with the call's shift applied, as a new slice.
func (e *Endpoint) shiftOut(g *dmr.GainAdjuster, data []byte) []byte {
	out := g.Adjust(dmr.AMBE(data))
	return out[:]
}
