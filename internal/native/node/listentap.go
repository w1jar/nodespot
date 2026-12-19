package node

import (
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// modeTap is the browser's Listen of a call a mode hands to the hat as coded
// frames and decodes only for the listeners (mode.ListenTapper: D-Star on an
// AMBE-3000 chip, docs/MMDVM-DSTAR.md). The hat's leveler, which does this for
// DMR, YSF and NXDN, does not run on a D-Star hat. The audio never goes
// through Step: there it would be audio for an analog radio to transmit.
// It is paced like the leveler's (listenpace.go), on the clock: the
// reflector's frames come in bursts and with jitter.
type modeTap struct {
	pace *listenPacer // made in New, run from Start
}

// listenTapTag is the Listen tag of a mode's tapped calls: a D-Star hat has
// one slot, the tile's tag 0.
const listenTapTag = 0

// setListenTap gives m, if it can decode for the listeners, the engine's
// listen tap. Called from build.
func (e *Engine) setListenTap(m mode.Mode) {
	t, ok := m.(mode.ListenTapper)
	if !ok {
		return
	}
	p := e.tap.pace
	t.SetListenTap(func(call uint64, f *audio.Frame) {
		p.push(listenTapTag, call, f, false, time.Now())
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
