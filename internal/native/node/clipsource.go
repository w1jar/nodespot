package node

import (
	"math"

	"github.com/w1jar/nodespot/internal/native/audio"
)

const (
	// clipMeasure is how much of a clip is read ahead to find its level. The
	// station ID's file is opened inside the 20 ms step, so a long one must
	// not be measured whole.
	clipMeasure = 250 // frames, 5 s
	// clipHeadroomDb keeps the pre-emphasis (up to +9.2 dB) out of its soft
	// clip while the level is measured.
	clipHeadroomDb = 12
	// clipBelowTargetDb is how far under the AGC's target the active speech
	// level (P.56) of a call through that AGC comes out: the AGC levels every
	// 20 ms frame, loud and soft, so a call at -25 measures about -29. Clips
	// aim there, to be as loud as the callers and no louder. (P56OffsetDb is
	// something else: the same signal's level in the two units.)
	clipBelowTargetDb = 4
)

// clipSource plays recorded speech (an announcement, the voice ID) to the
// radio so that it sounds like a call from the network: the software
// pre-emphasis when audio is flat, at the level network speech goes out at.
// The gain is one fixed value for the whole clip, not the AGC: the AGC starts
// at 0 dB and rises over about 0.4 s, which is most of a short clip.
type clipSource struct {
	head   []audio.Frame // read ahead for the measurement
	i      int
	rest   audio.Source
	gainDb float64
	pre    *audio.Emphasis // nil: none
}

// newClipSource reads the start of src and sets its gain from p, which must
// hold the AGC settings of the path in use (stepParamsLocked).
func newClipSource(src audio.Source, p stepParams) *clipSource {
	c := &clipSource{rest: src}
	if p.flatAudio {
		c.pre = audio.NewPreemphasisNode()
	}
	level := audio.NewP56()
	var f audio.Frame
	for len(c.head) < clipMeasure && src.Next(&f) {
		c.head = append(c.head, f)
		audio.ApplyGain(&f, -clipHeadroomDb)
		if c.pre != nil {
			c.pre.Process(&f)
		}
		level.Add(&f)
	}
	if c.pre != nil {
		c.pre.Reset()
	}
	c.gainDb = p.txGainDb
	if db, _, ok := level.Level(); ok {
		target, most := speechLevel(p)
		c.gainDb = math.Min(target-(db+clipHeadroomDb), most)
	}
	return c
}

// Next implements audio.Source.
func (c *clipSource) Next(f *audio.Frame) bool {
	if c.i < len(c.head) {
		*f = c.head[c.i]
		c.i++
	} else if !c.rest.Next(f) {
		return false
	}
	audio.ApplyGain(f, c.gainDb)
	if c.pre != nil {
		c.pre.Process(f)
	}
	return true
}

// emphasised says the clip's audio already carries the pre-emphasis.
func (c *clipSource) emphasised() bool { return c.pre != nil }

// speechLevel is the active speech level of network calls on the radio, in
// dBFS, and the most gain used to get there: the network-to-radio AGC's settings
// when that AGC is on, else the defaults with the transmit gain added.
func speechLevel(p stepParams) (targetDb, maxGainDb float64) {
	if p.modeAGC {
		return p.txAGC.TargetDb - clipBelowTargetDb, p.txAGC.MaxGainDb
	}
	return TargetToRadioDb - clipBelowTargetDb + p.txGainDb, audio.DefaultMaxGainDb + p.txGainDb
}
