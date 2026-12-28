package rf

import (
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// Well-known parrot targets, by mode: YSF reflector 22022, and talkgroup 10
// on NXDN and P25. Any target whose name contains "parrot" counts too, and on Beacon "echo".
const (
	ysfParrotRef = "22022"
	parrotTG     = "10"
)

// ParrotTG is parrotTG as a number: where the Parrot plays the browser's audio
// back on an NXDN or P25 hat until the radio has used a talkgroup.
const ParrotTG = 10

// IsParrotTarget reports whether target t of the mode called modeName is a
// parrot: a target named like one, or a well-known parrot number. A parrot
// plays your own call back by design.
func IsParrotTarget(modeName string, t *mode.Target) bool {
	if t == nil {
		return false
	}
	name := strings.ToLower(t.Name)
	if strings.Contains(name, "parrot") {
		return true
	}
	// Beacon (QSO One) has echo rooms, named so.
	if strings.Contains(name, "echo") && mode.BaseOf(strings.ToLower(modeName)) == mode.Beacon {
		return true
	}
	id := strings.TrimLeft(strings.TrimSpace(t.ID), "0")
	switch strings.ToLower(modeName) {
	case mode.YSF:
		id, _ = mode.SplitDGID(id)
		return id == ysfParrotRef
	case mode.NXDN, mode.P25:
		return id == parrotTG
	}
	return false
}

// LoopGuardExempt is true while the linked reflector is a parrot: its reply
// carries the radio's own callsign, which is no loop.
func (r *Reflector) LoopGuardExempt() bool {
	return r.c.Mode != nil && IsParrotTarget(r.c.Mode.Name(), r.c.Mode.Status().Target)
}

// LoopGuardExempt is true while the linked target is a parrot.
func (b *Bridge) LoopGuardExempt() bool {
	return b.c.Mode != nil && IsParrotTarget(b.c.Mode.Name(), b.c.Mode.Status().Target)
}
