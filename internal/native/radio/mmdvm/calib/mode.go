package calib

import (
	"time"

	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// Mode is what measuring needs to know about the mode the hat receives.
type Mode struct {
	// Hat is the driver's mode (mmdvm.ModeDMR and so on), Name what to
	// call it.
	Hat  byte
	Name string
	// Frame is the air time of one received frame: a DMR burst (the
	// simplex slot), a YSF or NXDN frame, a P25 LDU.
	Frame time.Duration
	// Unusable is the bit error rate from which a voice frame counts as
	// lost. It is near what the FEC reports for noise, which differs by
	// code: it "corrects" noise into the nearest codeword.
	Unusable float64
	// Bursts is the voice frames that score an offset in the automatic
	// search, about 1.5 s of transmission. Span and Step are its range,
	// 21 offsets in every mode. Outside DMR the range is wider and the
	// steps coarser: those radios have been seen up to 700 Hz off where the
	// hat hears DMR best.
	Bursts, Span, Step int
}

// DMR counts an uncorrectable AMBE frame as 10 errors of 47 (the decoder's
// convention, in YSF V/D mode 1 and NXDN too), so 30 of the 141 bits is a
// burst of three of them. Noise read as YSF DN disagrees in 75% of the
// triplets, 25% of the bits; as P25, whose Golay codes correct at most 3 of
// 23, it reads about 10%.
var modes = []Mode{
	{Hat: mmdvm.ModeDMR, Name: "DMR", Frame: 60 * time.Millisecond, Unusable: 30.0 / 141, Bursts: 25, Span: 500, Step: 50},
	{Hat: mmdvm.ModeYSF, Name: "YSF", Frame: 100 * time.Millisecond, Unusable: 30.0 / 141, Bursts: 15, Span: 1000, Step: 100},
	{Hat: mmdvm.ModeNXDN, Name: "NXDN", Frame: 80 * time.Millisecond, Unusable: 30.0 / 141, Bursts: 19, Span: 1000, Step: 100},
	{Hat: mmdvm.ModeP25, Name: "P25", Frame: 180 * time.Millisecond, Unusable: 0.08, Bursts: 8, Span: 1000, Step: 100},
}

// ModeOf returns the measuring profile of a driver's mode (Settings.Hat).
// Anything it does not know, 0 included, is DMR.
func ModeOf(hat byte) Mode {
	for _, m := range modes {
		if m.Hat == hat {
			return m
		}
	}
	return modes[0]
}

// Auto returns the options of an automatic search in the mode, from the
// saved offset.
func (m Mode) Auto(saved int, log func(msg string, args ...any)) AutoOptions {
	return AutoOptions{Saved: saved, Span: m.Span, Step: m.Step, Bursts: m.Bursts, Log: log}
}
