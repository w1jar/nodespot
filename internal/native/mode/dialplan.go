package mode

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// DialPlan is the node-wide DMR dial plan: what a DMR radio on an MMDVM hat
// dials to switch modes (a private call to a mode's code), to link a target
// (a prefix and the target's number) and to unlink (one talkgroup for every
// mode). Every zero or empty value is the default, so an empty plan is the
// default plan.
type DialPlan struct {
	// ModeSwitch turns switching modes by private call on (nil: on).
	ModeSwitch *bool `json:"modeSwitch,omitempty"`
	// Announce turns the spoken mode name after a switch on (nil: on). It
	// applies to every radio kind, not only DMR.
	Announce *bool `json:"announce,omitempty"`
	// SwitchIDs are DMR IDs that may switch modes besides the station's own.
	SwitchIDs []uint32 `json:"switchIds,omitempty"`
	// UnlinkTG is the talkgroup that unlinks, for every mode (default 4000).
	UnlinkTG uint32 `json:"unlinkTg,omitempty"`
	// Codes are the private-call codes by mode name (see PlanModes).
	Codes map[string]uint32 `json:"codes,omitempty"`
	// Prefixes are the dial prefixes by mode name, of the dialing modes only
	// (default 7).
	Prefixes map[string]uint32 `json:"prefixes,omitempty"`
}

// PlanMode is one row of the dial plan: a mode with a switch code.
type PlanMode struct {
	Name        string
	Title       string
	DefaultCode uint32
}

// PlanModes are the modes a DMR radio can switch to, in the order of the
// dial plan table, with the default codes.
var PlanModes = []PlanMode{
	{BM, "BrandMeister", 9001},
	{TGIF, "TGIF", 9002},
	{DMR, "DMR+", 9003},
	{YSF, "YSF", 9004},
	{NXDN, "NXDN", 9005},
	{P25, "P25", 9006},
	{M17, "M17", 9007},
	{AllStar, "ASL", 9008},
	{EchoLink, "EchoLink", 9009},
	{EchoTest, "Parrot", 9010},
}

// PlanModeOf finds a dial plan mode by name.
func PlanModeOf(name string) (PlanMode, bool) {
	for _, m := range PlanModes {
		if m.Name == name {
			return m, true
		}
	}
	return PlanMode{}, false
}

// DialPlanError is one problem of a dial plan, on one field: "unlinkTg",
// "switchIds", "codes.<mode>" or "prefixes.<mode>".
type DialPlanError struct {
	Field string `json:"field"`
	Msg   string `json:"error"`
}

func (e DialPlanError) Error() string { return e.Msg }

// IsZero reports whether the plan is empty (the default plan).
func (p DialPlan) IsZero() bool {
	return p.ModeSwitch == nil && p.Announce == nil && len(p.SwitchIDs) == 0 && p.UnlinkTG == 0 && len(p.Codes) == 0 && len(p.Prefixes) == 0
}

// SwitchOn reports whether a private call to a code switches modes.
func (p DialPlan) SwitchOn() bool { return p.ModeSwitch == nil || *p.ModeSwitch }

// AnnounceOn reports whether the node says a mode's name on the air after
// switching to it.
func (p DialPlan) AnnounceOn() bool { return p.Announce == nil || *p.Announce }

// Unlink is the unlink talkgroup.
func (p DialPlan) Unlink() uint32 {
	if p.UnlinkTG == 0 {
		return DefaultUnlinkTG
	}
	return p.UnlinkTG
}

// Code is the switch code of mode name, 0 for a mode with none.
func (p DialPlan) Code(name string) uint32 {
	if v := p.Codes[name]; v != 0 {
		return v
	}
	if m, ok := PlanModeOf(name); ok {
		return m.DefaultCode
	}
	return 0
}

// Prefix is the dial prefix of mode name, 0 for a mode that is not dialed.
func (p DialPlan) Prefix(name string) uint32 {
	if DialDigits(name) == 0 {
		return 0
	}
	if v := p.Prefixes[name]; v != 0 {
		return v
	}
	return DefaultDialPrefix
}

// Radio is the dial prefix and the unlink talkgroup a DMR radio uses on mode
// name.
func (p DialPlan) Radio(name string) (prefix, unlink uint32) {
	prefix = p.Prefix(name)
	if prefix == 0 {
		prefix = DefaultDialPrefix
	}
	return prefix, p.Unlink()
}

// ModeOfCode is the mode a private call to code switches to.
func (p DialPlan) ModeOfCode(code uint32) (string, bool) {
	if code == 0 {
		return "", false
	}
	for _, m := range PlanModes {
		if p.Code(m.Name) == code {
			return m.Name, true
		}
	}
	return "", false
}

// MaySwitch reports whether DMR ID id may switch modes: the station's own ID
// (station, when set) or one of SwitchIDs.
func (p DialPlan) MaySwitch(id, station uint32) bool {
	if id == 0 {
		return false
	}
	return id == station || slices.Contains(p.SwitchIDs, id)
}

// Compact is the plan as it is saved: names lower case, switch IDs sorted
// without duplicates, and every value that is the default left out.
func (p DialPlan) Compact() DialPlan {
	out := DialPlan{}
	if p.ModeSwitch != nil && !*p.ModeSwitch {
		off := false
		out.ModeSwitch = &off
	}
	if !p.AnnounceOn() {
		off := false
		out.Announce = &off
	}
	ids := slices.Clone(p.SwitchIDs)
	slices.Sort(ids)
	out.SwitchIDs = slices.Compact(ids)
	if len(out.SwitchIDs) == 0 {
		out.SwitchIDs = nil
	}
	if p.UnlinkTG != DefaultUnlinkTG {
		out.UnlinkTG = p.UnlinkTG
	}
	for k, v := range p.Codes {
		k = strings.ToLower(strings.TrimSpace(k))
		if m, ok := PlanModeOf(k); v == 0 || ok && v == m.DefaultCode {
			continue
		}
		if out.Codes == nil {
			out.Codes = map[string]uint32{}
		}
		out.Codes[k] = v
	}
	for k, v := range p.Prefixes {
		k = strings.ToLower(strings.TrimSpace(k))
		if v == 0 || v == DefaultDialPrefix && DialDigits(k) > 0 {
			continue
		}
		if out.Prefixes == nil {
			out.Prefixes = map[string]uint32{}
		}
		out.Prefixes[k] = v
	}
	return out
}

// dialRange is the talkgroups prefix p dials with d digits.
func dialRange(p uint32, d int) (lo, hi uint64) {
	base := pow10(d)
	lo = uint64(p) * base
	return lo, lo + base - 1
}

// Validate checks the plan and returns every problem, each on its field, in
// the order of the dial plan table. The values are the effective ones: a
// default counts like one that was typed.
func (p DialPlan) Validate() []DialPlanError {
	var errs []DialPlanError
	add := func(field, format string, a ...any) {
		errs = append(errs, DialPlanError{Field: field, Msg: fmt.Sprintf(format, a...)})
	}
	known := map[string]bool{}
	for _, m := range PlanModes {
		known[m.Name] = true
	}
	for _, k := range sortedKeys(p.Codes) {
		if !known[k] {
			add("codes."+k, "%q is not a mode a DMR radio can switch to", k)
		}
	}
	for _, k := range sortedKeys(p.Prefixes) {
		switch {
		case !known[k]:
			add("prefixes."+k, "%q is not a mode", k)
		case DialDigits(k) == 0:
			add("prefixes."+k, "a DMR radio does not dial %s with a prefix", titleOf(k))
		}
	}
	for _, id := range p.SwitchIDs {
		if id < 1 || id > DialTGMax {
			add("switchIds", "DMR ID %d is not valid: use a number from 1 to %d", id, DialTGMax)
			break
		}
	}

	// Prefixes: each within its limits.
	prefix := map[string]uint32{}
	for _, m := range PlanModes {
		d := DialDigits(m.Name)
		if d == 0 {
			continue
		}
		pv := p.Prefix(m.Name)
		if _, err := ParseDialPrefix(strconv.FormatUint(uint64(pv), 10), d); err != nil {
			add("prefixes."+m.Name, "%s: use a number from 1 to %d", titleOf(m.Name), MaxDialPrefix(d))
			continue
		}
		prefix[m.Name] = pv
	}
	// The ranges the prefixes dial, which no code or unlink may be in.
	inRange := func(n uint32) (string, uint32, bool) {
		for _, m := range PlanModes {
			pv, ok := prefix[m.Name]
			if !ok {
				continue
			}
			if lo, hi := dialRange(pv, DialDigits(m.Name)); uint64(n) >= lo && uint64(n) <= hi {
				return m.Name, pv, true
			}
		}
		return "", 0, false
	}

	// The unlink talkgroup.
	unlink := p.Unlink()
	switch {
	case unlink < 1 || unlink > DialTGMax:
		add("unlinkTg", "Unlink talkgroup %d is not valid: use a number from 1 to %d", unlink, DialTGMax)
	case unlink == EchoTG:
		add("unlinkTg", "Unlink talkgroup %d is the echo test: use another number", unlink)
	default:
		if name, pv, ok := inRange(unlink); ok {
			lo, hi := dialRange(pv, DialDigits(name))
			add("unlinkTg", "Unlink talkgroup %d is in the dial range of %s (prefix %d, %d to %d): use another number", unlink, titleOf(name), pv, lo, hi)
		}
	}

	// The codes: valid, not the echo test, not the unlink talkgroup, not in a
	// dial range, and each once.
	byCode := map[uint32][]string{}
	for _, m := range PlanModes {
		c := p.Code(m.Name)
		switch {
		case c < 1 || c > DialTGMax:
			add("codes."+m.Name, "%s: code %d is not valid: use a number from 1 to %d", m.Title, c, DialTGMax)
			continue
		case c == EchoTG:
			add("codes."+m.Name, "%s: code %d is the echo test: use another number", m.Title, c)
		case c == unlink:
			add("codes."+m.Name, "%s: code %d is the unlink talkgroup: use another number", m.Title, c)
		default:
			if name, pv, ok := inRange(c); ok {
				add("codes."+m.Name, "%s: code %d is in the dial range of %s (prefix %d): use another number", m.Title, c, titleOf(name), pv)
			}
		}
		byCode[c] = append(byCode[c], m.Name)
	}
	for _, m := range PlanModes {
		c := p.Code(m.Name)
		if names := byCode[c]; len(names) > 1 {
			var others []string
			for _, n := range names {
				if n != m.Name {
					others = append(others, titleOf(n))
				}
			}
			add("codes."+m.Name, "%s: code %d is also the code of %s: each mode needs its own", m.Title, c, strings.Join(others, ", "))
		}
	}
	if c := p.Unlink(); unlink >= 1 && unlink <= DialTGMax {
		if name, ok := p.ModeOfCode(c); ok {
			add("unlinkTg", "Unlink talkgroup %d is the code of %s: use another number", c, titleOf(name))
		}
	}
	// Report in the order of the table: unlink first, then rows.
	sort.SliceStable(errs, func(i, j int) bool { return fieldRank(errs[i].Field) < fieldRank(errs[j].Field) })
	return errs
}

func fieldRank(f string) int {
	switch {
	case f == "switchIds":
		return 0
	case f == "unlinkTg":
		return 1
	}
	name := f[strings.IndexByte(f, '.')+1:]
	for i, m := range PlanModes {
		if m.Name == name {
			return 10 + i*2 + btoi(strings.HasPrefix(f, "prefixes"))
		}
	}
	return 1000
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func titleOf(name string) string {
	if m, ok := PlanModeOf(name); ok {
		return m.Title
	}
	return name
}

func sortedKeys(m map[string]uint32) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// MigrateLegacy moves the per-mode DMR dial prefix and unlink talkgroup that
// earlier builds saved in the settings of the dialing modes into the plan,
// and removes the old keys from the settings (modes is changed in place). A
// prefix a mode saved becomes the plan's prefix of that mode, unless the plan
// has one. The unlink talkgroup is the first value that differs from the
// default, in mode name order, that the plan accepts with the prefixes, unless
// the plan has one. Values that were not valid were ignored by the old code
// and are dropped. It reports whether it changed anything.
func (p *DialPlan) MigrateLegacy(modes map[string]Settings) bool {
	names := make([]string, 0, len(modes))
	for n := range modes {
		names = append(names, n)
	}
	sort.Strings(names)
	changed := false
	var unlinks []uint32
	for _, n := range names {
		s := modes[n]
		pv, hasP := s.Values[LegacyKeyDMRDialPrefix]
		uv, hasU := s.Values[LegacyKeyDMRUnlinkTG]
		if !hasP && !hasU {
			continue
		}
		changed = true
		d := DialDigits(n)
		if hasP && p.Prefixes[n] == 0 && d > 0 {
			if v, err := ParseDialPrefix(pv, d); err == nil && v != 0 && v != DefaultDialPrefix {
				if p.Prefixes == nil {
					p.Prefixes = map[string]uint32{}
				}
				p.Prefixes[n] = v
			}
		}
		if hasU && p.UnlinkTG == 0 {
			if v, err := ParseUnlinkTG(uv, 0, 0); err == nil && v != 0 && v != DefaultUnlinkTG {
				unlinks = append(unlinks, v)
			}
		}
		delete(s.Values, LegacyKeyDMRDialPrefix)
		delete(s.Values, LegacyKeyDMRUnlinkTG)
		modes[n] = s
	}
	for _, v := range unlinks {
		q := *p
		q.UnlinkTG = v
		if len(q.Validate()) == 0 {
			p.UnlinkTG = v
			break
		}
	}
	return changed
}
