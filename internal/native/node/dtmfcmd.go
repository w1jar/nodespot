package node

import (
	"fmt"
	"strconv"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/dtmf"
)

// Switching modes by DTMF from a sound-chip radio. While the radio's carrier
// is on, the audio step listens for keypad tones. A command is `*`, a mode's
// code from the dial plan and `#` (or the end of the transmission): `*9004#`.
// A new `*` starts over. Anything else is ignored. Once the `*` is heard the
// radio's audio is not sent to the network until the command ends, so the
// tones and whatever is said meanwhile do not reach the mode or the linked
// node. The first 20 to 40 ms of the `*` tone have already gone out by then.
//
// The setting is the dial plan's: ModeSwitch turns it on and off, and the
// codes are its codes. The analog link carries no ID, so anyone who can key
// the receiver can switch modes.

// dtmfMaxDigits bounds a command (a code is at most 8 digits).
const dtmfMaxDigits = 8

// dtmfState is what the step keeps of a command in progress. Guarded by
// Engine.mu, used from the audio step.
type dtmfState struct {
	det *dtmf.Detector
	// on: a command is being entered, and the audio is held back.
	on  bool
	buf []byte // the digits after the '*'
}

// dtmfFrame looks at one received frame and reports whether it is held back
// from the network. Called with mu held, on a frame of a local transmission.
func (e *Engine) dtmfFrame(f *audio.Frame) (mute bool) {
	s := &e.sx.dtmf
	if !e.cfg.DialPlan.SwitchOn() {
		s.on, s.buf = false, s.buf[:0]
		return false
	}
	if s.det == nil {
		s.det = dtmf.New()
	}
	switch k := s.det.Feed(f); {
	case k == '*':
		s.on, s.buf = true, s.buf[:0]
	case !s.on || k == 0:
	case k == '#':
		e.dtmfRun()
		s.on, s.buf = false, s.buf[:0]
		// The frame that completed the tone still carries it.
		return true
	case k >= '0' && k <= '9' && len(s.buf) < dtmfMaxDigits:
		s.buf = append(s.buf, k)
	default: // A to D, or too many digits: not a command
		s.on, s.buf = false, s.buf[:0]
	}
	return s.on
}

// dtmfEnd ends the command at the end of a transmission: what was entered is
// run, and the next transmission starts clean. Called with mu held.
func (e *Engine) dtmfEnd() {
	s := &e.sx.dtmf
	if s.on {
		e.dtmfRun()
	}
	s.on, s.buf = false, s.buf[:0]
	if s.det != nil {
		s.det.Reset()
	}
}

// dtmfRun switches modes if the digits entered are the code of a mode. It
// does not block: the switch is made on another goroutine.
func (e *Engine) dtmfRun() {
	s := &e.sx.dtmf
	if len(s.buf) == 0 {
		return
	}
	code, err := strconv.ParseUint(string(s.buf), 10, 32)
	if err != nil {
		return
	}
	p := e.cfg.DialPlan
	if !p.SwitchOn() {
		return
	}
	name, ok := p.ModeOfCode(uint32(code))
	if !ok {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.switchFromDTMF(name)
	}()
}

// switchFromDTMF makes mode name the active mode, as a switch from a DMR radio
// does, and says its name on the air. A mode that is already active is left
// as it is.
func (e *Engine) switchFromDTMF(name string) {
	e.opMu.Lock()
	cur := ""
	if a := e.activeInstance(); a != nil {
		cur = a.name
	}
	var err error
	if cur != name {
		err = e.selectLocked(e.ctx, name, nil, true)
	}
	e.opMu.Unlock()
	if err != nil {
		e.log.Warn(fmt.Sprintf("audio: mode switch to %s by DTMF failed: %v", name, err))
		return
	}
	e.log.Info(fmt.Sprintf("audio: mode switch to %s by DTMF", name))
	if cur != name && e.activeModeName() == name {
		e.announceSwitch(name, nil)
	}
}
