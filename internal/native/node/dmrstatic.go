package node

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// DMR+ has no API. Its static talkgroups are the TS1_n/TS2_n entries of the
// OPTIONS string of the Homebrew login, which the node keeps in the DMR+
// settings (dv.KeyStatics). Changing one saves the settings and logs in
// again, so the master gets the new string; the link drops for a moment.

// Actions of DMRStatic.
const (
	DMRAddStatic    = "add_static"
	DMRRemoveStatic = "remove_static"
)

// DMRStatics is the static talkgroups of a DMR+ connection.
type DMRStatics struct {
	// Duplex is true when the hat's two slots go to DMR+: a static then has
	// its own slot. Otherwise every static is on TS2.
	// Duplex is false too when Timeslots limits the mode to one slot: there
	// is a single list then.
	Duplex  bool        `json:"duplex"`
	Statics []dv.Static `json:"statics"`
}

// dmrStatics reads the list of settings s, as the login sends it.
func dmrStatics(duplex bool, s mode.Settings) DMRStatics {
	only := dv.OnlySlot(s)
	return DMRStatics{Duplex: duplex && only == 0, Statics: dv.OnSlotsOnly(dv.StaticsOf(s), duplex, only)}
}

// DMRStatic makes talkgroup group static on slot of the DMR+ mode
// (DMRAddStatic) or removes it (DMRRemoveStatic), saves the settings and, so
// the master hears of it, restarts the mode on its target. On a simplex hat
// the slot is ignored: every static is sent as TS2.
func (e *Engine) DMRStatic(ctx context.Context, action string, slot, group int) (DMRStatics, error) {
	return e.DMRStaticOn(ctx, mode.DMR, action, slot, group)
}

// DMRStaticOn is DMRStatic for the DMR+ connection id.
func (e *Engine) DMRStaticOn(ctx context.Context, id, action string, slot, group int) (DMRStatics, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !mode.IsDMRPlus(id) {
		return DMRStatics{}, fmt.Errorf("mode %q has no static talkgroups", id)
	}
	if action != DMRAddStatic && action != DMRRemoveStatic {
		return DMRStatics{}, fmt.Errorf("unknown DMR+ action %q", action)
	}
	if slot != 1 && slot != 2 {
		return DMRStatics{}, errors.New("the timeslot is 1 or 2")
	}
	if group < 1 || group > dv.MaxStaticTG {
		return DMRStatics{}, fmt.Errorf("a talkgroup is a number from 1 to %d", dv.MaxStaticTG)
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	sp, known := c.Spec(id)
	if !known {
		return DMRStatics{}, fmt.Errorf("mode %q is not a known mode", id)
	}
	s, saved := c.Modes[id]
	if !saved {
		return DMRStatics{}, fmt.Errorf("save the %s settings first", sp.Title)
	}
	env := e.envFor(c, id)
	// A talkgroup typed in the extra options counts as saved already.
	s = dv.FoldStatics(s)
	// Toggle the saved list as it is; slots collapse only when it is shown or
	// sent. Without two independent slots (simplex, or Timeslots limits the
	// mode to one) a talkgroup counts on whichever slot it is saved.
	list := dv.ToggleStatic(dv.StaticsOf(s), env.RFBothSlots && env.RFSlot == 0, slot, group, action == DMRAddStatic)
	s = dv.SetStatics(s, list)
	if err := sp.CheckEnv(env, s); err != nil {
		return DMRStatics{}, err
	}
	c.Modes[id] = s
	if err := e.commit(c, true); err != nil {
		return DMRStatics{}, err
	}
	return dmrStatics(env.RFBothSlots, s), nil
}
