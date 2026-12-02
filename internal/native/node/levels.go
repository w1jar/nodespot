package node

import (
	"math"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
)

// LevelPath is the kind of audio path the radio's audio takes to the network.
// It decides the AGC target of the radio to network direction: vocoders
// distort on hot input, analog paths do not.
type LevelPath string

// The paths. EchoLink (GSM) is analog in level, but its own path so it can
// get its own target later.
const (
	PathVocoder  LevelPath = "vocoder"  // DMR networks, YSF, NXDN, P25, M17
	PathAnalog   LevelPath = "analog"   // AllStar (ulaw or plain), and no network audio
	PathEchoLink LevelPath = "echolink" // EchoLink (GSM)
)

// Default AGC targets by path, dBFS of the AGC's voiced RMS. The vocoder
// target is about -26 dBov ITU-T P.56 active speech level; the analog
// ones are -23 dBov. The network to radio target is the same on every path.
const (
	TargetVocoderDb  = -25
	TargetAnalogDb   = -22
	TargetEchoLinkDb = -22 // analog for now
	TargetToRadioDb  = -25

	// MaxLevelOffsetDb is the range of the user's level offsets, either way.
	MaxLevelOffsetDb = 6
)

// PathFor is the level path of the active mode (empty: none, an RF-only
// station). codec is the Parrot's codec setting and is read only for it.
// A mode with no network audio takes the analog path, as the radio's audio
// then goes nowhere but the level meters.
func PathFor(modeName, codec string) LevelPath {
	switch modeName {
	case mode.BM, mode.DMR, mode.TGIF, mode.YSF, mode.NXDN, mode.P25, mode.M17:
		return PathVocoder
	case mode.EchoLink:
		return PathEchoLink
	case mode.EchoTest:
		switch codec {
		case echotest.CodecAMBE, echotest.CodecIMBE, echotest.CodecCodec2:
			return PathVocoder
		case echotest.CodecGSM:
			return PathEchoLink
		}
	}
	return PathAnalog // AllStar, the Parrot with no or ulaw codec, no mode
}

// RxTarget is the default radio to network AGC target of the path.
func (p LevelPath) RxTarget() float64 {
	switch p {
	case PathVocoder:
		return TargetVocoderDb
	case PathEchoLink:
		return TargetEchoLinkDb
	}
	return TargetAnalogDb
}

// Levels is the AGC targets in effect on a path, for the status.
type Levels struct {
	Path       LevelPath `json:"path"`
	RxTargetDb float64   `json:"rxTargetDb"` // radio to network, dBFS
	TxTargetDb float64   `json:"txTargetDb"` // network to radio, dBFS
	// RxOverride and TxOverride: the target is the one set on the Audio tab
	// (advanced rxAgcTargetDb, txAgcTargetDb), used on every path, and the
	// level offset is not applied.
	RxOverride bool `json:"rxOverride"`
	TxOverride bool `json:"txOverride"`
}

func clampTarget(v float64) float64 {
	return math.Min(math.Max(v, audio.MinTargetDb), audio.MaxTargetDb)
}

// Levels returns the effective targets on path: a target set on the Audio
// tab applies as it is on every path; otherwise the path's default plus the
// direction's level offset, limited to the AGC's range.
func (a Advanced) Levels(path LevelPath) Levels {
	l := Levels{Path: path, RxOverride: a.RxAGCTarget != 0, TxOverride: a.TxAGCTarget != 0}
	l.RxTargetDb = clampTarget(path.RxTarget() + a.RxLevelDB)
	if l.RxOverride {
		l.RxTargetDb = clampTarget(a.RxAGCTarget)
	}
	l.TxTargetDb = clampTarget(TargetToRadioDb + a.TxLevelDB)
	if l.TxOverride {
		l.TxTargetDb = clampTarget(a.TxAGCTarget)
	}
	return l
}

// levelPathLocked is the path of the active mode. Called with mu.
func (e *Engine) levelPathLocked() LevelPath {
	if e.active == nil {
		return PathFor("", "")
	}
	return e.levelPathOf(e.active.name)
}

// levelPathOf is the path of mode name under the current config. Called with mu.
func (e *Engine) levelPathOf(name string) LevelPath {
	codec := ""
	if name == mode.EchoTest {
		codec = parrotCodec(e.cfg)
	}
	return PathFor(name, codec)
}

// stepParamsLocked is the step settings with the AGC targets of the active
// mode's path. The path follows the active mode, so a mode change takes
// effect on the next frame. Called with mu.
func (e *Engine) stepParamsLocked() stepParams {
	p := e.params
	p.rxAGC, p.txAGC = p.agcFor(e.levelPathLocked())
	return p
}

// LevelsNow is the AGC targets in effect, for the status.
func (e *Engine) LevelsNow() Levels {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Station.Advanced.Levels(e.levelPathLocked())
}
