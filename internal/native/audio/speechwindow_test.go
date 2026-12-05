package audio

import (
	"math"
	"testing"
)

// tone is a frame of a sine at the given dBov (RMS) level.
func tone(db float64) *Frame {
	var f Frame
	amp := math.Pow(10, db/20) * 32768 * math.Sqrt2
	for i := range f {
		f[i] = int16(amp * math.Sin(2*math.Pi*500*float64(i)/8000))
	}
	return &f
}

// The window needs 0.5 s of active speech, then reports the level of it.
func TestSpeechWindowLevel(t *testing.T) {
	w := NewSpeechWindow(100)
	for i := 0; i < 24; i++ {
		w.Add(tone(-30))
	}
	if _, ok := w.LevelDb(); ok {
		t.Fatal("level before 0.5 s of speech")
	}
	for i := 0; i < 20; i++ {
		w.Add(tone(-30))
	}
	db, ok := w.LevelDb()
	if !ok || math.Abs(db+30) > 0.5 {
		t.Errorf("level %v %v, want -30", db, ok)
	}
}

// Silence and pauses are not counted: the level holds between words.
func TestSpeechWindowExcludesSilence(t *testing.T) {
	w := NewSpeechWindow(100)
	for i := 0; i < 60; i++ {
		w.Add(tone(-30))
	}
	before, _ := w.LevelDb()
	n := w.Frames()
	for i := 0; i < 200; i++ {
		w.Add(tone(-90))
	}
	after, ok := w.LevelDb()
	if !ok || w.Frames() > n+12 || math.Abs(after-before) > 0.5 {
		t.Errorf("level %v -> %v, frames %d -> %d after 4 s of silence", before, after, n, w.Frames())
	}
}

// One loud word in a window of speech moves the level by a fraction of its
// excess; a sustained louder level is followed.
func TestSpeechWindowLoudWordAndSlide(t *testing.T) {
	w := NewSpeechWindow(100)
	for i := 0; i < 90; i++ {
		w.Add(tone(-40))
	}
	for i := 0; i < 6; i++ {
		w.Add(tone(-10))
	}
	db, _ := w.LevelDb()
	if db > -37 {
		t.Errorf("one loud word moved the level to %v", db)
	}
	for i := 0; i < 150; i++ {
		w.Add(tone(-25))
	}
	db, _ = w.LevelDb()
	if math.Abs(db+25) > 0.5 {
		t.Errorf("sustained level %v, want -25", db)
	}
}
