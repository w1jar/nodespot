package node

import (
	"fmt"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// dmrHat is true when the modem runs DMR.
func (e *Engine) dmrHat() bool {
	return e.o.ModemConfig.HatMode == "" || e.o.ModemConfig.HatMode == HatDMR
}

// envFor is the environment of mode name under c: env, plus RFBothSlots
// when the mode is a DMR network on a duplex hat: the selected mode owns the
// radio and gets both of its slots.
func (e *Engine) envFor(c *Config, name string) mode.Env {
	env := e.env(c)
	env.RFBothSlots = e.bothSlots(c, name, env)
	return env
}

// hatFor is the MMDVM hat's details for the Homebrew login: set when the
// radio preset is mmdvm and a receive frequency is configured. The
// frequencies are the configured ones, without the board offsets; a simplex
// hat (or no transmit frequency) transmits on the receive frequency.
func (e *Engine) hatFor(c *Config) mode.Hat {
	r := c.Station.Radio
	if radio.Canonical(radio.Preset(r.Preset)) != radio.PresetMMDVM {
		return mode.Hat{}
	}
	s := r.MMDVM.Resolved()
	if s.RXFreqHz == 0 {
		return mode.Hat{}
	}
	h := mode.Hat{Set: true, RXHz: s.RXFreqHz, TXHz: s.TXFreqHz, ColorCode: s.ColorCode, PowerPct: -1}
	if !s.Duplex || h.TXHz == 0 {
		h.TXHz = h.RXHz
	}
	if r.MMDVM != nil && r.MMDVM.RFPower != nil {
		h.PowerPct = min(max(s.RFPower, 0), 99)
	}
	return h
}

func (e *Engine) bothSlots(c *Config, name string, env mode.Env) bool {
	if name == mode.BM && mode.BMConnection(env, c.Modes[name]) != mode.ConnHomebrew {
		return false // Rewind carries one talkgroup on one slot
	}
	if e.o.RF == nil || !IsDMRNet(name) || !e.dmrHat() || len(e.o.RF.Slots()) != 2 {
		return false
	}
	return true
}

// IsDMRNet reports whether a mode is a DMR network (one that carries a
// DMR radio's AMBE frames as they are).
func IsDMRNet(d string) bool { return d == mode.BM || d == mode.TGIF || d == mode.DMR }

// syncRF links the RF endpoint's slots to the active mode in (nil: none).
// The selected mode owns the radio: a mode that carries the modem's frames
// (the DMR networks on a DMR hat) gets RF calls, on both slots of a duplex
// hat when it runs on both (Env.RFBothSlots; one connection, calls split by
// slot) and on the one slot of a simplex hat. Any other mode (AllStar,
// EchoLink, YSF, the parrot, M17) cannot take them: RF calls are dropped,
// and the note says why. Called with opMu (Close calls it with nil).
func (e *Engine) syncRF(in *instance) {
	if e.o.RF == nil {
		return
	}
	slots := e.o.RF.Slots()
	if len(slots) == 0 {
		return
	}
	note := ""
	var fm mode.FrameMode
	frames := e.o.ModemConfig.RFFrames()
	pick := "select a mode that carries the same voice frames"
	if e.dmrHat() {
		pick = "select BrandMeister, TGIF or another DMR network"
	}
	hint := " " + strings.ToUpper(pick[:1]) + pick[1:] + "."
	if in != nil {
		var ok bool
		if fm, ok = in.m.(mode.FrameMode); !ok {
			note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames." + hint
			fm = nil
		}
	}
	// One mode on every slot of the endpoint. A mode that runs on both
	// slots is split into one view per slot; any other gets the last slot
	// (slot 2; the only slot of a simplex modem) and the rest stay unlinked.
	both := fm != nil && len(slots) == 2 && in != nil && in.env.RFBothSlots
	key := ""
	if fm != nil {
		key = fmt.Sprintf("%p|%t", in, both)
	}
	if key == "" || key != e.rfKey {
		for _, n := range slots {
			_ = e.o.RF.Link(n, nil)
		}
		views := map[int]mode.FrameMode{slots[len(slots)-1]: fm}
		if both {
			views = map[int]mode.FrameMode{}
			for i, v := range rf.Share(fm, slots) {
				views[slots[i]] = v
			}
		}
		linkErr := error(nil)
		for _, n := range slots {
			if v, ok := views[n]; ok && v != nil {
				if err := e.o.RF.Link(n, v); err != nil && linkErr == nil {
					linkErr = err
				}
			}
		}
		e.rfKey = key
		if linkErr != nil {
			e.rfKey = ""
			if in != nil && note == "" {
				note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames (" + linkErr.Error() + ")." + hint
			}
		}
	}
	// With no mode selected the endpoint still shows an RF call as a
	// talker (nothing is sent); with a mode that cannot carry it, it only
	// drops the call.
	blocked := ""
	if in != nil && fm == nil {
		blocked = in.name
	}
	if u, ok := e.o.RF.(interface{ SetUnlinked(blocked, hint string) }); ok {
		u.SetUnlinked(blocked, pick)
	}
	e.setRFNote(note)
}

func (e *Engine) setRFNote(note string) {
	e.mu.Lock()
	changed := e.rfNote != note
	e.rfNote = note
	e.mu.Unlock()
	if note != "" && changed {
		e.log.Info("rf: " + note)
	}
}

// rfNoteText is why RF calls are dropped now, or "".
func (e *Engine) rfNoteText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rfNote
}
