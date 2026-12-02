package audio

import (
	"math"
	"testing"
	"time"
)

// toneBursts returns secs seconds of a 500 Hz sine at amp (peak, fraction of
// full scale) that is on for onSec and off (digital silence) for offSec,
// repeating.
func toneBursts(secs, onSec, offSec, amp float64) []Frame {
	n := int(secs * SampleRate / FrameSamples)
	out := make([]Frame, n)
	period := onSec + offSec
	for i := range out {
		for j := range out[i] {
			k := i*FrameSamples + j
			t := float64(k) / SampleRate
			if math.Mod(t, period) < onSec {
				out[i][j] = int16(math.Round(amp * 32767 * math.Sin(2*math.Pi*500*t)))
			}
		}
	}
	return out
}

// speechLike is a deterministic stand-in for speech: noise filtered to a
// voice-like band, shaped by a syllable envelope (about 4 per second, 0.6 of
// the time on, with a slow swell), in words with pauses, over a low noise
// floor. It returns the frames and the level of the speech in dBFS (the RMS
// over the syllables).
func speechLike(secs float64, peakAmp float64) []Frame {
	n := int(secs * SampleRate / FrameSamples)
	out := make([]Frame, n)
	seed := uint32(12345)
	rnd := func() float64 {
		seed = seed*1664525 + 1013904223
		return float64(seed>>8)/float64(1<<23) - 1
	}
	var lp1, lp2 float64
	for i := range out {
		for j := range out[i] {
			k := i*FrameSamples + j
			t := float64(k) / SampleRate
			// Words of 1.4 s with 0.6 s of pause; syllables inside a word.
			w := math.Mod(t, 2.0)
			env := 0.0
			if w < 1.4 {
				syl := math.Mod(w, 0.25) / 0.25
				env = math.Sin(math.Pi*syl) * (0.5 + 0.5*math.Sin(math.Pi*w/1.4))
				env *= env
			}
			x := rnd()
			lp1 += 0.35 * (x - lp1) // low-pass
			lp2 += 0.05 * (lp1 - lp2)
			band := lp1 - lp2 // band-pass, roughly 150 Hz to 1.5 kHz
			v := peakAmp*env*band*6 + 0.0015*rnd()
			out[i][j] = int16(math.Max(-32768, math.Min(32767, math.Round(v*32767))))
		}
	}
	return out
}

func TestP56Table(t *testing.T) {
	const tol = 0.4
	cases := []struct {
		name         string
		frames       []Frame
		want, wantAF float64 // dBov, activity (-1: unchecked)
		afTol        float64
		silence      bool
	}{
		{"full-scale sine is its RMS", sineFrames(250, 1), -3.01, 1, 0.01, false},
		{"half-scale sine", sineFrames(250, 0.5), -9.03, 1, 0.01, false},
		{"quiet sine", sineFrames(250, 0.01), -43.01, 1, 0.01, false},
		// P.56 bridges gaps: a tone burst counts as active for its length
		// plus the 0.2 s hangover plus the envelope's decay down to the
		// threshold (about 0.285 s together at this level). So a tone that
		// is on for on seconds in every on+off reads 10*log10(on/(on+0.285))
		// under its RMS, and its activity is (on+0.285)/(on+off). Silence
		// beyond that does not lower the level (see TestP56SilenceDoesNotMatter).
		{"tone with gaps", toneBursts(30, 0.5, 1.0, 0.25), -15.05 + 10*math.Log10(0.5/0.785), 0.785 / 1.5, 0.04, false},
		{"tone with long gaps", toneBursts(30, 1.0, 2.0, 0.25), -15.05 + 10*math.Log10(1/1.285), 1.285 / 3.0, 0.04, false},
		{"long bursts", toneBursts(30, 3.0, 1.0, 0.25), -15.05 + 10*math.Log10(3/3.285), 3.285 / 4.0, 0.04, false},
		{"digital silence", make([]Frame, 250), FloorDb, 0, 0, true},
	}
	for _, c := range cases {
		lvl, af, ok := P56Of(c.frames)
		if c.silence {
			if ok || lvl != FloorDb || af != 0 {
				t.Errorf("%s: level %.2f activity %.2f ok %v", c.name, lvl, af, ok)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: no level", c.name)
			continue
		}
		near(t, c.name+" level", lvl, c.want, tol)
		if c.wantAF >= 0 {
			near(t, c.name+" activity", af, c.wantAF, c.afTol)
		}
	}
}

// Silence between the bursts does not change the level, only the activity.
func TestP56SilenceDoesNotMatter(t *testing.T) {
	a, afA, _ := P56Of(toneBursts(40, 1.0, 1.0, 0.25))
	b, afB, _ := P56Of(toneBursts(40, 1.0, 4.0, 0.25))
	near(t, "level", b, a, 0.4)
	if afB >= afA/1.5 {
		t.Errorf("activity %.2f with long gaps, %.2f with short", afB, afA)
	}
}

func TestP56ReportAndSummary(t *testing.T) {
	r := Analyze(time.Time{}, toneBursts(10, 0.5, 1.0, 0.25))
	near(t, "report p56", r.P56Db, -15.05+10*math.Log10(0.5/0.785), 0.4)
	if r.P56Activity <= 0.4 || r.P56Activity > 0.6 {
		t.Errorf("activity %v", r.P56Activity)
	}
	if q := Analyze(time.Time{}, make([]Frame, 10)); q.P56Db != FloorDb || q.P56Activity != 0 {
		t.Errorf("silence report %+v", q)
	}
	// The summary measures the input as the AGC is given it.
	acc := NewRxAccum()
	for _, f := range sineFrames(100, 0.1) {
		in := f
		acc.Add(&in, &f, 0, 18, false)
	}
	s, ok := acc.Summary(time.Time{})
	if !ok {
		t.Fatal("no summary")
	}
	near(t, "summary p56", s.P56Db, -23.01, 0.4)
	near(t, "summary vs speech", s.P56Db, s.SpeechDb, 0.4)
	acc.Reset()
	for i := 0; i < 100; i++ {
		var z Frame
		acc.Add(&z, &z, 0, 18, false)
	}
	if _, ok := acc.Summary(time.Time{}); ok {
		t.Error("silence made a summary")
	}
}

// Logs how the AGC's own voiced-RMS measures compare with P.56 on a speech-like
// signal.
func TestP56VersusVoicedRMS(t *testing.T) {
	frames := speechLike(30, 0.1)
	p56, af, ok := P56Of(frames)
	if !ok {
		t.Fatal("no P.56 level")
	}
	rep := Analyze(time.Time{}, frames)
	acc := NewRxAccum()
	for i := range frames {
		in := frames[i]
		acc.Add(&in, &in, 0, 18, false)
	}
	sum, ok := acc.Summary(time.Time{})
	if !ok {
		t.Fatal("no summary")
	}
	t.Logf("P.56 %.2f dBov (activity %.2f); Report voiced RMS %.2f (%d of %d frames voiced); RxSummary gate-open RMS %.2f; P.56 minus Report %.2f dB, minus gate-open RMS %.2f dB",
		p56, af, rep.RMSDb, rep.VoicedFrames, rep.Frames, sum.SpeechDb, p56-rep.RMSDb, p56-sum.SpeechDb)
	if af < 0.3 || af > 0.9 {
		t.Errorf("activity %.2f is not speech-like", af)
	}
	// Both are speech-only measures: within a few dB of each other.
	if math.Abs(p56-sum.SpeechDb) > 4 {
		t.Errorf("P.56 %.2f and gate RMS %.2f differ by more than 4 dB", p56, sum.SpeechDb)
	}
}
