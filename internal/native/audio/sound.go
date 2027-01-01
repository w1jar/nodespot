package audio

// Sound is 20 ms of audio on its way through the node: the 8 kHz frame, which
// is always there, which every radio gets and from which everything is decided,
// and the same at 48 kHz when it came that way (an AllStar link with Opus,
// docs/OPUS.md). Both travel as one value through the same queues and the same
// calls, so what is done to one is done to the other.
//
// Who takes a Sound off a queue owns its Wide and may change it in place.
type Sound struct {
	PCM  Frame
	Wide *Wide // nil: it came at 8 kHz
}

// Gain is ApplyGain on both sides.
func (s *Sound) Gain(db float64) {
	applyGain(s.PCM[:], db)
	if s.Wide != nil {
		applyGain(s.Wide[:], db)
	}
}

// Mix adds the 8 kHz frame f to s with saturation, to the 48 kHz side through
// up. That side is a new one afterwards: others may still have the old.
func (s *Sound) Mix(f *Frame, up *Up) {
	Mix(s.PCM[:], f[:])
	if s.Wide != nil {
		w := up.Frame(f)
		Mix(w[:], s.Wide[:])
		s.Wide = &w
	}
}

// Mix adds b to a with saturation.
func Mix(a, b []int16) {
	for i := range a {
		a[i] = int16(min(max(int32(a[i])+int32(b[i]), -32768), 32767))
	}
}

// Sound is the Sound of audio that came at 48 kHz.
func (d *Down) Sound(w *Wide) Sound { return Sound{PCM: d.Frame(w), Wide: w} }

// Wide is s at 48 kHz, raised from 8 kHz when it did not come that way.
func (u *Up) Wide(s Sound) *Wide {
	if s.Wide != nil {
		return s.Wide
	}
	w := u.Frame(&s.PCM)
	return &w
}

// SoundAGC is an AGC for both sides of a Sound. Each keeps its own level: the
// 8 kHz side may have been through filters for the radio that the other has not.
type SoundAGC struct{ pcm, wide AGC }

// NewSoundAGC returns an AGC at 0 dB.
func NewSoundAGC() *SoundAGC { a := &SoundAGC{}; a.Reset(); return a }

// Reset starts a new transmission, as AGC.Reset.
func (a *SoundAGC) Reset() { a.pcm.Reset(); a.wide.Reset() }

// GainDb is the gain of the 8 kHz side at the end of the last frame.
func (a *SoundAGC) GainDb() float64 { return a.pcm.GainDb() }

// Process applies the AGC to s in place.
func (a *SoundAGC) Process(s *Sound, p AGCParams) {
	a.pcm.run(s.PCM[:], p)
	if s.Wide != nil {
		a.wide.run(s.Wide[:], p)
	}
}
