package node

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/dtmf"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Switching modes by DTMF from a sound-chip radio. While the radio's carrier
// is on, the audio step listens for keypad tones. A command is `*`, a mode's
// code from the dial plan and `#` (or the end of the transmission): `*9004#`.
// A new `*` starts over. Anything else is ignored. Once the `*` is heard the
// radio's audio is not sent to the network until the command ends, so the
// tones and whatever is said meanwhile do not reach the mode or the linked
// node. The step (stepRF) holds the audio 40 ms before it sends it, so the
// frames of the `*` are still held when it is recognized and are dropped, and
// it sends nothing before the first frame with sound: a transmission that is
// only a command sends nothing. With the setting off no tones are read, and
// the hold and the leading-silence skip still apply (they do no harm).
//
// The digits are read in this order (dtmfParse): a mode's code switches to it;
// the unlink code unlinks the active mode; the dial prefix and a number tune
// the active mode, with the numbers of the DMR radio's dial plan (ASL and
// EchoLink nodes 6 digits, YSF, NXDN and P25 5, M17 3 and a 2-digit module),
// and on a DMR network the prefix and a talkgroup (`*791#` is TG 91). Anything
// else is logged and does nothing.
//
// The setting is the dial plan's: ModeSwitch turns it all on and off, and the
// codes are its codes. The analog link carries no ID, so anyone who can key
// the receiver can switch modes.

// dtmfMaxDigits bounds a command (a 2-digit prefix and a 8-digit talkgroup).
const dtmfMaxDigits = 10

// dtmfState is what the step keeps of a command in progress. Guarded by
// Engine.mu, used from the audio step.
type dtmfState struct {
	det *dtmf.Detector
	// on: a command is being entered, and the audio is held back.
	on  bool
	buf []byte // the digits after the '*'
	// done: a command just ended with '#' (read and cleared by the step).
	done bool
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
		s.on, s.buf, s.done = false, s.buf[:0], true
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

// dtmfCmd is what the digits of a command ask for.
type dtmfCmd struct {
	kind dtmfKind
	mode string // dtmfSwitch: the mode to switch to
	n    uint32 // dtmfLink: the number dialed (a talkgroup on a DMR network)
}

type dtmfKind int

const (
	dtmfNone   dtmfKind = iota // not a command
	dtmfSwitch                 // a mode's code: make that mode active
	dtmfUnlink                 // the unlink code: unlink the active mode
	dtmfLink                   // the dial prefix and a number: tune the active mode
)

// dtmfParse reads the digits after the `*` against the dial plan p, with
// active the active mode ("" for none). The order is: a mode's code, the
// unlink code, then the dial prefix and a number. The numbers are the DMR
// radio's (see mode.DialDigits and mode.DialedNumber): a fixed width after the
// prefix for a mode with a numbering (ASL 6 digits, YSF 5, ...), and on a DMR
// network the talkgroup itself, as long as it is. Pure.
func dtmfParse(p mode.DialPlan, active, digits string) dtmfCmd {
	v, err := strconv.ParseUint(digits, 10, 32)
	if err != nil || digits == "" {
		return dtmfCmd{}
	}
	if name, ok := p.ModeOfCode(uint32(v)); ok {
		return dtmfCmd{kind: dtmfSwitch, mode: name}
	}
	if uint32(v) == p.Unlink() {
		return dtmfCmd{kind: dtmfUnlink}
	}
	if active == "" {
		return dtmfCmd{}
	}
	prefix, _ := p.Radio(active)
	rest, ok := strings.CutPrefix(digits, strconv.FormatUint(uint64(prefix), 10))
	if !ok || rest == "" {
		return dtmfCmd{}
	}
	if d := mode.DialDigits(active); d > 0 {
		if len(rest) != d {
			return dtmfCmd{}
		}
		n, err := strconv.ParseUint(rest, 10, 32)
		if err != nil || n == 0 {
			return dtmfCmd{}
		}
		return dtmfCmd{kind: dtmfLink, n: uint32(n)}
	}
	if IsDMRNet(active) {
		tg, err := strconv.ParseUint(rest, 10, 32)
		if err != nil || tg == 0 || tg > mode.DialTGMax {
			return dtmfCmd{}
		}
		return dtmfCmd{kind: dtmfLink, n: uint32(tg)}
	}
	return dtmfCmd{}
}

// dtmfRun runs the command entered, if it is one. It does not block: the work
// is done on another goroutine. Called with mu held.
func (e *Engine) dtmfRun() {
	s := &e.sx.dtmf
	if len(s.buf) == 0 {
		return
	}
	digits := string(s.buf)
	p := e.cfg.DialPlan
	if !p.SwitchOn() {
		return
	}
	active := ""
	if e.active != nil {
		active = e.active.name
	}
	c := dtmfParse(p, active, digits)
	if c.kind == dtmfNone {
		e.log.Info("audio: DTMF command *" + digits + " ignored: not a mode code, the unlink code or a dialable number")
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		switch c.kind {
		case dtmfSwitch:
			e.switchFromDTMF(c.mode, digits)
		case dtmfUnlink:
			e.unlinkFromDTMF(digits)
		case dtmfLink:
			e.dialFromDTMF(c.n, digits)
		}
	}()
}

// dialResolve maps a number dialed on the radio (the digits after the
// prefix) to a target of mode in: the reflector list for YSF and NXDN, else
// dialTarget. A DMR radio on the hat and a DTMF dial on an analog one use it
// alike.
func (e *Engine) dialResolve(in *instance, n uint32) (mode.Target, error) {
	if IsReflectorMode(in.name) {
		return e.reflectorFor(in, strconv.FormatUint(uint64(n), 10))
	}
	return e.dialTarget(in)(n)
}

// dialFromDTMF tunes the active mode to the number n dialed (digits are what
// was keyed), as a tune from the web app does. On a DMR network n is the
// talkgroup. The audio of the command is held back from the network by the
// step, and the confirmation ("linked to ...") is queued behind the radio's
// own transmission like any announcement.
func (e *Engine) dialFromDTMF(n uint32, digits string) {
	e.opMu.Lock()
	in := e.activeInstance()
	if in == nil {
		e.opMu.Unlock()
		return
	}
	name := in.name
	var t mode.Target
	var err error
	if IsDMRNet(name) {
		t = mode.Target{ID: strconv.FormatUint(uint64(n), 10)}
	} else {
		t, err = e.dialResolve(in, n)
	}
	if err == nil {
		err = e.selectLocked(e.ctx, name, &t, true)
	}
	e.opMu.Unlock()
	if err != nil {
		e.log.Warn(fmt.Sprintf("audio: dial *%s on %s by DTMF failed: %v", digits, name, err))
		return
	}
	e.log.Info(fmt.Sprintf("audio: %s tuned to %s by DTMF *%s", name, t.ID, digits))
	e.announceLinked(in, false, nil) // "linked to ...", once the link is up
}

// unlinkFromDTMF unlinks the active mode, as a call to the unlink talkgroup
// does from a DMR radio.
func (e *Engine) unlinkFromDTMF(digits string) {
	in := e.activeInstance()
	if in == nil || in.m.Status().Target == nil {
		e.log.Info("audio: unlink by DTMF *" + digits + ": nothing is linked")
		return
	}
	if err := e.Disconnect(e.ctx); err != nil {
		e.log.Warn(fmt.Sprintf("audio: unlink of %s by DTMF *%s failed: %v", in.name, digits, err))
		return
	}
	e.log.Info(fmt.Sprintf("audio: %s unlinked by DTMF *%s", in.name, digits))
	e.announceUnlinked(in, false, nil)
}

// switchFromDTMF makes mode name the active mode, as a switch from a DMR radio
// does, and says its name on the air. A mode that is already active is left
// as it is.
func (e *Engine) switchFromDTMF(name, digits string) {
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
		e.log.Warn(fmt.Sprintf("audio: mode switch to %s by DTMF *%s failed: %v", name, digits, err))
		return
	}
	e.log.Info(fmt.Sprintf("audio: mode switch to %s by DTMF *%s", name, digits))
	if in := e.activeInstance(); cur != name && in != nil && in.name == name {
		e.announceLinked(in, true, nil) // the mode's name, and where it linked
	}
}
