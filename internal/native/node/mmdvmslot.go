package node

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Slot destinations besides the mode names (bm, tgif, dmr, ysf, nxdn).
const (
	// SlotSelected follows the active mode: the calls go to whatever mode
	// is selected. The default of slot 2.
	SlotSelected = "selected"
	// SlotNone sends the slot's calls nowhere. The default of slot 1.
	SlotNone = "none"
)

// SlotDests are the accepted slot destinations.
var SlotDests = []string{SlotSelected, SlotNone, mode.BM, mode.TGIF, mode.DMR, mode.YSF, mode.NXDN}

// Slot limits.
const (
	MaxTG         = 0xFFFFFF // DMR talkgroups are 24 bits
	MaxDialPrefix = 166      // prefix 166 + 99999 still fits 24 bits
	MaxStickS     = 300
	MaxNXDNTG     = 65535
)

// MMDVMSlot is where the calls of one DMR slot go. Dest is a DMR network
// (bm, tgif, dmr), a reflector mode (ysf, nxdn), "selected" (the active
// mode) or "none". A DMR network slot can also reach reflectors of
// ReflectorMode by talkgroup:
//
//   - ReflectorTG (default 7) goes to Reflector, the reflector chosen in
//     the UI, linking it first.
//   - DialPrefix (default 7) followed by a reflector number of five digits
//     links that reflector: 7 and 12345 is TG 712345, NXDN reflector 10 is
//     TG 700010.
//   - UnlinkTG (default 4000) unlinks the reflector. With no reflector
//     linked it goes to the network, which unlinks its own talkgroup.
//
// The link stays until it is unlinked or changed. A reflector slot (Dest
// ysf or nxdn) sends every call to its reflector. Zero turns a talkgroup off.
// StickS (default 15) is how long the slot stays with the source of its last
// call: calls from the other source are dropped until then.
type MMDVMSlot struct {
	Dest          string `json:"dest,omitempty"`
	ReflectorMode string `json:"reflectorMode,omitempty"`
	Reflector     string `json:"reflector,omitempty"`
	ReflectorTG   *int   `json:"reflectorTg,omitempty"`
	DialPrefix    *int   `json:"dialPrefix,omitempty"`
	UnlinkTG      *int   `json:"unlinkTg,omitempty"`
	StickS        *int   `json:"stickS,omitempty"`
}

// SlotSettings is an MMDVMSlot with the defaults filled in. It is
// comparable.
type SlotSettings struct {
	Dest          string `json:"dest"`
	ReflectorMode string `json:"reflectorMode,omitempty"`
	Reflector     string `json:"reflector,omitempty"`
	ReflectorTG   int    `json:"reflectorTg"`
	DialPrefix    int    `json:"dialPrefix"`
	UnlinkTG      int    `json:"unlinkTg"`
	StickS        int    `json:"stickS"`
}

func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// resolved fills in the defaults of slot n (1 or 2).
func (s *MMDVMSlot) resolved(n int) SlotSettings {
	r := SlotSettings{Dest: SlotNone, ReflectorTG: rf.DefaultReflectorTG, DialPrefix: rf.DefaultDialPrefix,
		UnlinkTG: rf.DefaultUnlinkTG, StickS: int(rf.DefaultStick / time.Second)}
	if n == 2 {
		r.Dest = SlotSelected
	}
	if s == nil {
		return r
	}
	if d := strings.ToLower(strings.TrimSpace(s.Dest)); d != "" {
		r.Dest = d
	}
	r.ReflectorMode = strings.ToLower(strings.TrimSpace(s.ReflectorMode))
	r.Reflector = strings.TrimSpace(s.Reflector)
	r.ReflectorTG = intOr(s.ReflectorTG, r.ReflectorTG)
	r.DialPrefix = intOr(s.DialPrefix, r.DialPrefix)
	r.UnlinkTG = intOr(s.UnlinkTG, r.UnlinkTG)
	r.StickS = intOr(s.StickS, r.StickS)
	return r
}

// IsDMRNet reports whether a destination is a DMR network.
func IsDMRNet(d string) bool { return d == mode.BM || d == mode.TGIF || d == mode.DMR }

// IsReflectorMode reports whether a mode is a reflector mode a DMR slot
// can reach (YSF, NXDN).
func IsReflectorMode(d string) bool { return d == mode.YSF || d == mode.NXDN }

// ReflMode is the reflector mode of the slot: its destination on a
// reflector slot, else ReflectorMode ("" none). dest is the destination
// with "selected" resolved.
func (s SlotSettings) ReflMode(dest string) string {
	if IsReflectorMode(dest) {
		return dest
	}
	if IsDMRNet(dest) && IsReflectorMode(s.ReflectorMode) {
		return s.ReflectorMode
	}
	return ""
}

func validDest(d string) bool {
	for _, v := range SlotDests {
		if v == d {
			return true
		}
	}
	return false
}

// cfgReflMode is the reflector mode the slot's settings reach, with
// "selected" taken as a DMR network (whatever mode is selected then).
func (s SlotSettings) cfgReflMode() string {
	if s.Dest == SlotSelected && IsReflectorMode(s.ReflectorMode) {
		return s.ReflectorMode
	}
	return s.ReflMode(s.Dest)
}

// validate reports the problems with slot n.
func (s *MMDVMSlot) validate(n int) []error {
	if s == nil {
		return nil
	}
	r := s.resolved(n)
	p := fmt.Sprintf("MMDVM slot %d: ", n)
	var errs []error
	if !validDest(r.Dest) {
		errs = append(errs, fmt.Errorf("%sdestination %q is not one of %s", p, r.Dest, strings.Join(SlotDests, ", ")))
	}
	if r.ReflectorMode != "" && !IsReflectorMode(r.ReflectorMode) {
		errs = append(errs, fmt.Errorf("%sreflectors can be YSF or NXDN, not %q", p, r.ReflectorMode))
	}
	if r.Reflector != "" {
		v, err := strconv.Atoi(r.Reflector)
		switch rm := r.cfgReflMode(); {
		case err != nil || v <= 0 || len(r.Reflector) > rf.DialDigits:
			errs = append(errs, fmt.Errorf("%sthe reflector must be a number of up to %d digits, such as 12345", p, rf.DialDigits))
		case rm == mode.NXDN && v > MaxNXDNTG:
			errs = append(errs, fmt.Errorf("%san NXDN reflector is a talkgroup of 1 to %d", p, MaxNXDNTG))
		}
	}
	for name, v := range map[string]int{"reflector talkgroup": r.ReflectorTG, "unlink talkgroup": r.UnlinkTG} {
		if v < 0 || v > MaxTG {
			errs = append(errs, fmt.Errorf("%sthe %s must be 0 to %d", p, name, MaxTG))
		}
	}
	if r.DialPrefix < 0 || r.DialPrefix > MaxDialPrefix {
		errs = append(errs, fmt.Errorf("%sthe dial prefix must be 0 to %d, so that it and a 5-digit reflector number fit in a talkgroup", p, MaxDialPrefix))
	}
	if r.StickS < 1 || r.StickS > MaxStickS {
		errs = append(errs, fmt.Errorf("%sthe stick time must be 1 to %d seconds", p, MaxStickS))
	}
	if r.ReflectorTG != 0 && r.ReflectorTG == r.UnlinkTG {
		errs = append(errs, fmt.Errorf("%sthe reflector talkgroup and the unlink talkgroup must differ", p))
	}
	if r.ReflectorTG != 0 && rf.Dialed(uint32(r.DialPrefix), uint32(r.ReflectorTG)) != "" {
		errs = append(errs, fmt.Errorf("%sthe reflector talkgroup %d is in the dial range of prefix %d", p, r.ReflectorTG, r.DialPrefix))
	}
	if r.UnlinkTG != 0 && rf.Dialed(uint32(r.DialPrefix), uint32(r.UnlinkTG)) != "" {
		errs = append(errs, fmt.Errorf("%sthe unlink talkgroup %d is in the dial range of prefix %d", p, r.UnlinkTG, r.DialPrefix))
	}
	return errs
}

// slotConflicts reports a reflector mode used by both slots: a reflector
// mode has one link, so only one slot can use it.
func slotConflicts(s [2]SlotSettings) []error {
	a, b := s[0].cfgReflMode(), s[1].cfgReflMode()
	if a != "" && a == b {
		return []error{fmt.Errorf("MMDVM: only one slot can reach %s reflectors (each mode has one link)", strings.ToUpper(a))}
	}
	return nil
}

// SlotWarnings are remarks on slot settings that save but may not do what
// the operator expects: a reserved talkgroup that could be a real one on the
// slot's network. dest is the destination with "selected" resolved. The same
// texts are in web/src/lib/mmdvm.ts.
func (s SlotSettings) SlotWarnings(dest string) []string {
	if !IsDMRNet(dest) || s.ReflMode(dest) == "" {
		if dest == mode.BM && s.UnlinkTG == 9 {
			return []string{"The unlink talkgroup 9 is BrandMeister's local talkgroup."}
		}
		return nil
	}
	var out []string
	lo, hi := s.DialPrefix*100000+1, s.DialPrefix*100000+99999
	switch dest {
	case mode.BM:
		for _, c := range []struct {
			name string
			v    int
		}{{"reflector", s.ReflectorTG}, {"unlink", s.UnlinkTG}} {
			if c.v == 9 {
				out = append(out, "The "+c.name+" talkgroup 9 is BrandMeister's local talkgroup: calls to it no longer reach BrandMeister.")
			}
		}
		if s.DialPrefix != 0 {
			out = append(out, fmt.Sprintf("Talkgroups %d to %d link reflectors, so BrandMeister talkgroups in that range cannot be reached from this slot.", lo, hi))
		}
	case mode.TGIF:
		var nums []string
		if s.ReflectorTG != 0 {
			nums = append(nums, "TG "+strconv.Itoa(s.ReflectorTG))
		}
		if s.DialPrefix != 0 {
			nums = append(nums, fmt.Sprintf("%d to %d", lo, hi))
		}
		if len(nums) > 0 {
			out = append(out, "TGIF talkgroups have up to 7 digits: "+strings.Join(nums, " and ")+" may be real TGIF talkgroups this slot can no longer reach.")
		}
	}
	return out
}
