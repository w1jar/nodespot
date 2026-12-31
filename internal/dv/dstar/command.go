// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

// Command is what a radio asks its node for with the UR field of a call:
// to link to a reflector module, or to unlink.
type Command struct {
	Unlink bool
	Target Target // the module to link to, unset with Unlink
}

// ParseCommand reads the UR field of a radio header, 8 characters:
// "REF001CL" links to module C of REF001, a U in the last place alone
// unlinks. ok is false for anything else (CQCQCQ, a callsign, the echo and
// info commands).
func ParseCommand(ur string) (c Command, ok bool) {
	if len(ur) != CallsignLen {
		return c, false
	}
	if ur == "       U" {
		return Command{Unlink: true}, true
	}
	if ur[CallsignLen-1] != 'L' || !ValidModule(ur[CallsignLen-2]) {
		return c, false
	}
	t, err := ParseTarget(ur[:CallsignLen-1])
	if err != nil || t.Reflector != ur[:CallsignLen-2] { // ParseTarget takes any case
		return c, false
	}
	return Command{Target: t}, true
}

// String is the command for the log: "link to REF001 C" or "unlink".
func (c Command) String() string {
	if c.Unlink {
		return "unlink"
	}
	return "link to " + c.Target.String()
}
