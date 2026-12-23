package node

import (
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// modeTap is the browser's Listen of a mode that decodes its calls for the
// listeners only (mode.ListenTapper: D-Star, docs/MMDVM-DSTAR.md), on a hat of
// any mode or with no radio: its audio is never the radio's. (An analog radio
// plays D-Star, and Listen hears that. On a D-Star hat the hat's leveler, which
// decodes DMR, YSF, NXDN and P25 calls for Listen, does not run.) The audio never
// goes through Step: there it would be audio for an analog radio to transmit.
// It is paced like the leveler's (listenpace.go), on the clock: the
// reflector's frames come in bursts and with jitter.
type modeTap struct {
	pace *listenPacer // made in New, run from Start
}

const (
	// tapLoudDb is how loud the loudest sounds of a normal caller are (RMS
	// dBFS of a frame). Such a call is only turned down; a quieter one may be
	// raised by what it lacks, up to listenMaxGainDb. The full gain for all
	// would pull up the breath and the hiss between a normal caller's words.
	tapLoudDb = -16
	tapFallDb = 0.02 // per frame of speech: how fast the loudest is forgotten
)

// tapSound makes a mode's own decode fit to hear. Each call is leveled with
// the hat's leveler (listenAGC). With the pre-emphasis of the hub on, its hissy sounds
// are also held down (audio.DeEsser): D-Star's "s" sounds carry so much treble
// that the lift makes them louder than the vowels. It is not safe for
// concurrent use.
type tapSound struct {
	agc  *listenAGC
	ess  *audio.DeEsser
	call uint64
	loud float64 // dBFS: the loudest of the call
}

func newTapSound() *tapSound {
	s := &tapSound{agc: newListenAGC(), ess: audio.NewDeEsser(), loud: listenGateDb}
	s.agc.headroom = mode.ListenHeadroomDb
	return s
}

// Process works on f in place. emph is whether the pre-emphasis follows.
func (s *tapSound) Process(call uint64, f *audio.Frame, emph bool) {
	if call != s.call {
		s.call = call
		s.agc.Reset()
		s.ess.Reset()
		s.loud = listenGateDb
	}
	if db := s.agc.levelDb(f); db >= listenGateDb {
		s.loud = max(db, s.loud-tapFallDb)
	}
	s.agc.maxGain = min(max(tapLoudDb-s.loud, 0), listenMaxGainDb)
	s.agc.Process(f)
	if emph {
		s.ess.Process(f)
	}
}

// setListenTap gives in's mode, if it can decode for the listeners, the
// engine's listen tap, except on a node with an analog radio, which plays the
// mode's calls (Step) and Listen with it. The audio is tagged with the slot
// the mode is selected on (listenTagOf: the TS1 or TS2 tile in Split, else the one
// tile, tag 0), read at each frame, as the mode can move between slots.
// Called from build.
func (e *Engine) setListenTap(in *instance) {
	t, ok := in.m.(mode.ListenTapper)
	if !ok || e.analogRadio() {
		return
	}
	p, snd := e.tap.pace, newTapSound()
	// Only the mode's decoder calls it, one frame at a time.
	t.SetListenTap(func(call uint64, f *audio.Frame) {
		snd.Process(call, f, e.listen.Emphasised())
		p.push(e.listenTagOf(int(in.slot.Load())), call, f, false, time.Now())
	}, e.listen.Active)
}

// startTap starts the tap's pacer. Called from Start.
func (e *Engine) startTap() {
	e.wg.Add(1)
	go func() { defer e.wg.Done(); e.tap.pace.run(e.ctx) }()
}

// flushTap drops the tapped audio still queued, after a mode or target
// change (see flushListen).
func (e *Engine) flushTap() {
	e.tap.pace.flush()
}
