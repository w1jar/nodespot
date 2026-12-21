package node

import (
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// DefaultSlot is the DMR slot a target gets when it names none and the mode
// has not been used yet.
const DefaultSlot = 2

// defaultSlot is the slot a target of mode n gets when it names none: the
// slot last used on that mode (its remembered tune), else DefaultSlot.
func (e *Engine) defaultSlot(n string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if o := dv.OnlySlot(e.cfg.Modes[strings.ToLower(n)]); o != 0 {
		return o
	}
	if t := e.tunes[strings.ToLower(n)].Target; t != nil && (t.Slot == 1 || t.Slot == 2) {
		return t.Slot
	}
	return DefaultSlot
}

// withSlot gives target t of mode in its slot. A mode that runs on both
// slots of the radio keeps a slot of 1 or 2 and otherwise takes the default
// (see defaultSlot); every other mode (a simplex hat, BrandMeister over
// Rewind, no hat, any other network) ignores the slot, so it is cleared and
// the mode uses its own. Called before the target is connected and
// remembered.
func (e *Engine) withSlot(in *instance, t *mode.Target) *mode.Target {
	if t == nil {
		return nil
	}
	c := *t
	switch {
	case !in.env.RFBothSlots:
		c.Slot = 0
	case in.env.RFSlot == 1 || in.env.RFSlot == 2:
		c.Slot = in.env.RFSlot // Timeslots: one slot only
	case c.Slot != 1 && c.Slot != 2:
		if ts, ok := in.m.(targetSlotter); ok {
			if s := ts.TargetSlot(c.ID); s == 1 || s == 2 {
				c.Slot = s // the talkgroup's own slot (IPSC3)
				break
			}
		}
		c.Slot = e.defaultSlot(in.name)
	}
	return &c
}

// targetSlotter is a mode that knows the slot a target belongs on (dv.Mode
// on IPSC3: the server's list gives each talkgroup its slot).
type targetSlotter interface {
	TargetSlot(id string) int
}
