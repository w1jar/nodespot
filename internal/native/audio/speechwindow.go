package audio

import (
	"math"
	"slices"
	"time"
)

// SpeechWindowMin is how much active speech a SpeechWindow needs before it
// reports a level (0.5 s).
const SpeechWindowMin = 500 * time.Millisecond

// SpeechClipDb is how far above the window's median frame level a frame counts
// in the level: a louder frame counts as that much louder only. It is the
// limiter's threshold (rf.LimitThreshDb), so the level a call is followed at is
// what the limiter lets through, and one loud word moves it by a fraction of
// its excess.
const SpeechClipDb = 6.0

// SpeechWindow measures the level of a call's recent active speech: the last N
// frames the speech gate found open (the gate of the AGC and of RxAccum), so
// silence and pauses do not count and the level holds still between words.
// The level is the power mean of those frames' RMS, in dBov, each frame
// counted at most SpeechClipDb above the window's median frame. Use
// NewSpeechWindow; it is not safe for concurrent use.
type SpeechWindow struct {
	g      gate
	ring   []float64 // mean square of each frame in the window, full scale 32768
	head   int
	n      int // frames in the window
	speech int // gate-open frames since the start
}

// NewSpeechWindow returns a window of the last frames active frames (at least 1).
func NewSpeechWindow(frames int) *SpeechWindow {
	w := &SpeechWindow{ring: make([]float64, max(frames, 1))}
	w.g.reset()
	return w
}

// Add counts one decoded frame and reports whether the gate had it as speech.
func (w *SpeechWindow) Add(f *Frame) bool {
	var sq float64
	for _, s := range f {
		sq += float64(s) * float64(s)
	}
	ms := sq / FrameSamples
	if w.g.update(linToDb(math.Sqrt(ms)/32768)) != gateOpen {
		return false
	}
	w.speech++
	w.ring[w.head] = ms
	if w.head++; w.head == len(w.ring) {
		w.head = 0
	}
	w.n = min(w.n+1, len(w.ring))
	return true
}

// Speech is how much active speech has been counted in all.
func (w *SpeechWindow) Speech() time.Duration { return time.Duration(w.speech) * FrameDuration }

// Frames is how many active frames the window holds now.
func (w *SpeechWindow) Frames() int { return w.n }

// LevelDb is the window's level in dBov, false until it holds SpeechWindowMin
// of active speech.
func (w *SpeechWindow) LevelDb() (float64, bool) {
	if time.Duration(w.n)*FrameDuration < SpeechWindowMin {
		return 0, false
	}
	ms := w.ring[:w.n]
	sorted := slices.Clone(ms)
	slices.Sort(sorted)
	med := sorted[w.n/2]
	if w.n%2 == 0 {
		med = (sorted[w.n/2-1] + sorted[w.n/2]) / 2
	}
	cap := med * math.Pow(10, SpeechClipDb/10)
	var sum float64
	for _, v := range ms {
		sum += min(v, cap)
	}
	return linToDb(math.Sqrt(sum/float64(w.n)) / 32768), true
}
