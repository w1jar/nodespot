package audio

import (
	"math"
	"time"
)

// Per-transmission receive summary: what the tuning page shows after a local
// station has talked, so the operator judges the whole transmission instead
// of a flickering live meter.
const (
	// RxMinSpeech is the least speech a transmission needs for its summary
	// to replace the previous one; a shorter one is a kerchunk.
	RxMinSpeech = 500 * time.Millisecond
	// RxClipSample is the magnitude at which an input sample counts as
	// clipped (a hair under full scale, as converters often stop there).
	RxClipSample = 32700
	// RxAtMaxMarginDb is how close to the AGC's maximum gain counts as
	// sitting at it.
	RxAtMaxMarginDb = 0.5
)

// RxSummary is the level summary of one received transmission. The input
// figures are measured on the audio the AGC is given: after the sound chip's
// level, the PL filter, de-emphasis and the static receive gain, before the
// AGC itself.
type RxSummary struct {
	At         time.Time `json:"at"`
	DurationMs int       `json:"durationMs"`
	// PeakDb is the loudest input sample, dBFS.
	PeakDb float64 `json:"peakDb"`
	// SpeechDb is the input RMS over the frames where the speech gate was
	// open, dBFS.
	SpeechDb float64 `json:"speechDb"`
	// AGCGainDb is the mean AGC gain over those frames (0 with the AGC off).
	AGCGainDb float64 `json:"agcGainDb"`
	// OutDb is the RMS of the same frames after the AGC, dBFS.
	OutDb float64 `json:"outDb"`
	// AGCAtMax: the AGC sat at its maximum gain for more than half of the
	// speech, so the input is too quiet for it to reach its target.
	AGCAtMax bool `json:"agcAtMax"`
	// Clipped counts input samples at or above RxClipSample.
	Clipped int `json:"clipped"`
	// P56Db is the ITU-T P.56 active speech level of the whole input, dBov
	// (FloorDb when it had no speech), and P56Activity the share of the
	// transmission that was active speech, 0 to 1 (see P56).
	P56Db       float64 `json:"p56Db"`
	P56Activity float64 `json:"p56Activity"`
	// P56OutDb is the same measure on the audio after the AGC (what the
	// node sends on to the network, before any codec), dBov; FloorDb when it
	// had no speech. With the AGC off it equals P56Db.
	P56OutDb float64 `json:"p56OutDb"`
	// Source says where the audio came from: "" for the sound card, SourceDMR
	// for a DMR radio on a hat, decoded with the software AMBE vocoder only
	// to measure it (nothing is leveled, so P56OutDb equals P56Db).
	Source string `json:"source,omitempty"`
}

// SourceDMR is RxSummary.Source of a DMR radio on a hat.
const SourceDMR = "dmr"

// RxAccum accumulates an RxSummary frame by frame. It runs its own speech
// gate (the AGC's detector) on the input, so it works with the AGC off. Use
// NewRxAccum; it is not safe for concurrent use.
type RxAccum struct {
	g                              gate
	frames, speech, atMax, clipped int
	peak                           int32
	sumIn, sumOut, sumGain         float64
	p56, p56Out                    P56
}

// NewRxAccum returns an empty accumulator.
func NewRxAccum() *RxAccum { a := &RxAccum{}; a.Reset(); return a }

// Reset starts a new transmission.
func (a *RxAccum) Reset() { *a = RxAccum{}; a.g.reset(); a.p56.Reset(); a.p56Out.Reset() }

// Add counts one frame: in is the frame the AGC was given, out what it
// produced (the same frame when the AGC is off), gainDb the AGC's gain for
// it and maxGainDb its limit.
func (a *RxAccum) Add(in, out *Frame, gainDb, maxGainDb float64, agcOn bool) {
	var sqIn, sqOut float64
	for i, s := range in {
		v := int32(s)
		if v < 0 {
			v = -v
		}
		if v > a.peak {
			a.peak = v
		}
		if v >= RxClipSample {
			a.clipped++
		}
		sqIn += float64(s) * float64(s)
		o := float64(out[i])
		sqOut += o * o
	}
	a.p56.Add(in)
	a.p56Out.Add(out)
	a.frames++
	level := linToDb(math.Sqrt(sqIn/FrameSamples) / 32768)
	if a.g.update(level) != gateOpen {
		return
	}
	a.speech++
	a.sumIn += sqIn
	a.sumOut += sqOut
	if agcOn {
		a.sumGain += gainDb
		if gainDb >= maxGainDb-RxAtMaxMarginDb {
			a.atMax++
		}
	}
}

// Summary returns the summary so far, stamped at. ok is false when there was
// less than RxMinSpeech of speech.
func (a *RxAccum) Summary(at time.Time) (s RxSummary, ok bool) {
	if a.speech == 0 || time.Duration(a.speech)*FrameDuration < RxMinSpeech {
		return RxSummary{}, false
	}
	n := float64(a.speech * FrameSamples)
	s = RxSummary{
		At: at, DurationMs: a.frames * int(FrameDuration/time.Millisecond),
		PeakDb:    linToDb(float64(a.peak) / 32768),
		SpeechDb:  linToDb(math.Sqrt(a.sumIn/n) / 32768),
		AGCGainDb: a.sumGain / float64(a.speech),
		OutDb:     linToDb(math.Sqrt(a.sumOut/n) / 32768),
		AGCAtMax:  a.atMax*2 > a.speech,
		Clipped:   a.clipped,
		P56Db:     FloorDb,
		P56OutDb:  FloorDb,
	}
	if lvl, act, ok := a.p56.Level(); ok {
		s.P56Db, s.P56Activity = lvl, act
	}
	if lvl, _, ok := a.p56Out.Level(); ok {
		s.P56OutDb = lvl
	}
	return s, true
}

// SpeechDuration is how much speech (gate open) has been counted.
func (a *RxAccum) SpeechDuration() time.Duration { return time.Duration(a.speech) * FrameDuration }
