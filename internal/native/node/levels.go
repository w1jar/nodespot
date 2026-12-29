package node

import (
	"math"
	"slices"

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
	PathVocoder  LevelPath = "vocoder"  // DMR networks, YSF, NXDN, P25, M17, D-Star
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

	// MaxTrimDb is the range of a codec's level trim, either way.
	MaxTrimDb = 6

	// P56OffsetDb is how far a path's P.56 active speech level (dBov) sits
	// from its AGC target (voiced RMS, dBFS): the plan's -26 dBov is -25 as
	// voiced RMS.
	P56OffsetDb = -1
)

// The codecs a level trim is kept for: the keys of advanced.levelTrimDb.
const (
	CodecAMBE   = echotest.CodecAMBE   // DMR networks, YSF, NXDN
	CodecIMBE   = echotest.CodecIMBE   // P25
	CodecCodec2 = echotest.CodecCodec2 // M17
	CodecGSM    = echotest.CodecGSM    // EchoLink
	CodecULaw   = echotest.CodecULaw   // AllStar
)

// TrimCodecs lists the codecs of the level trim.
var TrimCodecs = []string{CodecAMBE, CodecIMBE, CodecCodec2, CodecGSM, CodecULaw}

// CodecFor is the codec of the audio a mode sends to the network ("" for
// none: the Parrot with the plain codec, no mode). codec is the Parrot's
// codec setting and is read only for it. D-Star has none here: its AMBE is
// another one than that of DMR, YSF and NXDN, and the guided test, which finds
// the trims, does not measure it.
func CodecFor(modeName, codec string) string {
	switch mode.BaseOf(modeName) {
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon, mode.YSF, mode.NXDN:
		return CodecAMBE
	case mode.P25:
		return CodecIMBE
	case mode.M17:
		return CodecCodec2
	case mode.EchoLink:
		return CodecGSM
	case mode.AllStar:
		return CodecULaw
	case mode.EchoTest:
		if slices.Contains(TrimCodecs, codec) {
			return codec
		}
	}
	return ""
}

// normalizeTrim drops the trims that do nothing (0), and the map when none is
// left, so the file never holds an empty one.
func (a *Advanced) normalizeTrim() {
	for k, v := range a.LevelTrimDB {
		if v == 0 {
			delete(a.LevelTrimDB, k)
		}
	}
	if len(a.LevelTrimDB) == 0 {
		a.LevelTrimDB = nil
	}
}

// P56Target is the P.56 active speech level (dBov) the radio to network
// audio of path should reach: the path's target plus the level offset, as
// P.56.
func (a Advanced) P56Target(path LevelPath) float64 {
	return clampTarget(path.RxTarget()+a.RxLevelDB) + P56OffsetDb
}

// PathFor is the level path of the active mode (empty: none, an RF-only
// station). codec is the Parrot's codec setting and is read only for it.
// A mode with no network audio takes the analog path, as the radio's audio
// then goes nowhere but the level meters.
func PathFor(modeName, codec string) LevelPath {
	switch mode.BaseOf(modeName) {
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon, mode.YSF, mode.NXDN, mode.P25, mode.M17, mode.DStar:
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
	// RxTrimDb is the codec's level trim included in RxTargetDb (0 when none
	// or when RxOverride).
	RxTrimDb float64 `json:"rxTrimDb,omitempty"`
}

func clampTarget(v float64) float64 {
	return math.Min(math.Max(v, audio.MinTargetDb), audio.MaxTargetDb)
}

// Levels returns the effective targets on path: a target set on the Audio
// tab applies as it is on every path; otherwise the path's default plus the
// direction's level offset, limited to the AGC's range.
func (a Advanced) Levels(path LevelPath) Levels { return a.LevelsFor(path, "") }

// LevelsFor is Levels for a mode that uses codec: the radio to network
// target also takes the codec's level trim (not under an Audio tab target).
func (a Advanced) LevelsFor(path LevelPath, codec string) Levels {
	l := Levels{Path: path, RxOverride: a.RxAGCTarget != 0, TxOverride: a.TxAGCTarget != 0}
	l.RxTrimDb = a.LevelTrimDB[codec]
	l.RxTargetDb = clampTarget(path.RxTarget() + a.RxLevelDB + l.RxTrimDb)
	if l.RxOverride {
		l.RxTargetDb, l.RxTrimDb = clampTarget(a.RxAGCTarget), 0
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
	return PathFor(name, e.parrotCodecOf(name))
}

// levelCodecOf is the codec of mode name under the current config. Called with mu.
func (e *Engine) levelCodecOf(name string) string {
	return CodecFor(name, e.parrotCodecOf(name))
}

// parrotCodecOf is the Parrot's codec setting for the Parrot, "" for any other mode.
func (e *Engine) parrotCodecOf(name string) string {
	if name == mode.EchoTest {
		return e.parrotCodec(e.cfg)
	}
	return ""
}

// levelCodecLocked is the codec of the active mode. Called with mu.
func (e *Engine) levelCodecLocked() string {
	if e.active == nil {
		return ""
	}
	return e.levelCodecOf(e.active.name)
}

// stepParamsLocked is the step settings with the AGC targets of the active
// mode's path. The path follows the active mode, so a mode change takes
// effect on the next frame. Called with mu.
func (e *Engine) stepParamsLocked() stepParams {
	p := e.params
	p.rxAGC, p.txAGC = p.agcFor(e.levelPathLocked(), e.levelCodecLocked())
	return p
}

// LevelsNow is the AGC targets in effect, for the status.
func (e *Engine) LevelsNow() Levels {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Station.Advanced.LevelsFor(e.levelPathLocked(), e.levelCodecLocked())
}
