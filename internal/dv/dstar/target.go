// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Proto is a reflector protocol.
type Proto int

const (
	DExtra Proto = iota // XRF reflectors, and XLX reflectors through DExtra
	DCS
	DPlus // REF reflectors
)

// Default UDP ports.
const (
	DExtraPort = 30001
	DCSPort    = 30051
	DPlusPort  = 20001
)

func (p Proto) String() string {
	switch p {
	case DExtra:
		return "DExtra"
	case DCS:
		return "DCS"
	case DPlus:
		return "DPlus"
	}
	return fmt.Sprintf("Proto(%d)", int(p))
}

// Port is the protocol's default port.
func (p Proto) Port() int {
	switch p {
	case DCS:
		return DCSPort
	case DPlus:
		return DPlusPort
	}
	return DExtraPort
}

// Target is a reflector module to link to.
type Target struct {
	Proto     Proto
	Reflector string // "XRF757", "XLX307", "DCS001"
	Module    byte
}

// String is the target as ParseTarget reads it: "XRF757 A".
func (t Target) String() string { return t.Reflector + " " + string(t.Module) }

// Callsign is the reflector with its module in the last place, as packets
// carry it: "XRF757 A".
func (t Target) Callsign() string { return Pad(t.Reflector, CallsignLen-1) + string(t.Module) }

// Target errors.
var (
	ErrTarget = errors.New("dstar: target must be a reflector and a module, as \"XRF757 A\", \"DCS001 C\" or \"REF001 C\"")
	// ErrNoModule: the target is a reflector with no module ("REF001"). It
	// is an ErrTarget too.
	ErrNoModule = fmt.Errorf("%w: the module letter is missing", ErrTarget)
)

var (
	reTarget    = regexp.MustCompile(`^((XRF|XLX|DCS|REF)[A-Z0-9]{3}) ?([A-Z])$`)
	reReflector = regexp.MustCompile(`^(XRF|XLX|DCS|REF)[A-Z0-9]{3}$`)
)

// ParseTarget reads a tune target: XRF or XLX (DExtra), DCS or REF
// (DPlus), three letters or digits, a space and the module. Case and outer
// spaces do not matter; the space may be left out ("XRF757A"). A reflector
// with no module gives ErrNoModule.
func ParseTarget(s string) (Target, error) {
	u := strings.ToUpper(strings.TrimSpace(s))
	m := reTarget.FindStringSubmatch(u)
	if m == nil {
		if reReflector.MatchString(u) {
			return Target{}, fmt.Errorf("%w: %q (add one, as \"%s C\")", ErrNoModule, s, u)
		}
		return Target{}, fmt.Errorf("%w: %q", ErrTarget, s)
	}
	t := Target{Reflector: m[1], Module: m[3][0]}
	switch m[2] {
	case "DCS":
		t.Proto = DCS
	case "REF":
		t.Proto = DPlus
	default:
		t.Proto = DExtra
	}
	return t, nil
}

// ReflectorProto is the protocol of a reflector name ("XRF757", "DCS001"),
// false when the name is not one.
func ReflectorProto(name string) (Proto, bool) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if len(name) != 6 {
		return 0, false
	}
	switch name[:3] {
	case "XRF", "XLX":
		return DExtra, true
	case "DCS":
		return DCS, true
	case "REF":
		return DPlus, true
	}
	return 0, false
}
