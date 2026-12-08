package mode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// DialPlan is the node-wide DMR dial plan: what a DMR radio on an MMDVM hat
// dials to switch modes (a private call to a mode's code), to link a target
// (a group call to the target's number) and to unlink (a call to one
// talkgroup). Every zero or empty value is the default, so an empty plan is
// the default plan.
//
// Earlier builds also had a dial prefix per mode ("prefixes"): a saved plan
// that still has it loads, and the prefixes are dropped (see UnmarshalJSON).
type DialPlan struct {
	// ModeSwitch turns switching modes by private call on (nil: on).
	ModeSwitch *bool `json:"modeSwitch,omitempty"`
	// Announce turns the spoken mode name after a switch on (nil: on). It
	// applies to every radio kind, not only DMR.
	Announce *bool `json:"announce,omitempty"`
	// SwitchIDs are DMR IDs that may switch modes besides the station's own.
	SwitchIDs []uint32 `json:"switchIds,omitempty"`
	// UnlinkTG is the talkgroup that unlinks (default 4000): a group or
	// private call to it on a DMR network, a private call to it in the
	// dialing modes (see DialDigits).
	UnlinkTG uint32 `json:"unlinkTg,omitempty"`
	// TalkTG is the talk-through talkgroup (nil: DefaultTalkTG, 0: off). In
	// the dialing modes a DMR group call to it talks on whatever is linked
	// now and never relinks (see DialPlan.Talk). On BrandMeister, TGIF and
	// DMR+ it has no special meaning.
	TalkTG *uint32 `json:"talkTg,omitempty"`
	// Codes are the private-call codes by mode name (see PlanModes). A DMR+
	// connection (see Connection) has no built-in code: its code is always
	// stored here, under its ID, and removed with the connection.
	Codes map[string]uint32 `json:"codes,omitempty"`
}

// Talk is the talk-through talkgroup: the one a DMR group call talks on
// whatever is linked with, without relinking (default 7, 0 is off).
func (p DialPlan) Talk() uint32 {
	if p.TalkTG == nil {
		return DefaultTalkTG
	}
	return *p.TalkTG
}

// UnmarshalJSON reads a plan as it is saved, and accepts (and drops) the
// "prefixes" field of earlier builds. Any other unknown field is still an
// error.
func (p *DialPlan) UnmarshalJSON(b []byte) error {
	type plain DialPlan
	var in struct {
		plain
		Prefixes json.RawMessage `json:"prefixes"` // removed: ignored
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return err
	}
	*p = DialPlan(in.plain)
	// Before Beacon the Parrot's default code was 9010. A plan that still
	// holds it (an older save) gets the new default, 9999, so it does not
	// clash with Beacon.
	if p.Codes[EchoTest] == 9010 {
		delete(p.Codes, EchoTest)
		if len(p.Codes) == 0 {
			p.Codes = nil
		}
	}
	return nil
}

// PlanMode is one row of the dial plan: a mode with a switch code.
type PlanMode struct {
	Name        string
	Title       string
	DefaultCode uint32
}

// DefaultDMRCode is the code the first DMR+ connection ("dmr") had before
// connections were user-defined; the config migration stores it.
const DefaultDMRCode = 9003

// FirstConnectionCode is the lowest code a new DMR+ connection can get (the
// built-in modes use 9001 to 9010, and the Parrot 9999; 9003 stays reserved for the first DMR+ connection of older configs).
const FirstConnectionCode = 9011

// PlanModes are the fixed modes a DMR radio can switch to, in the order of
// the dial plan table, with the default codes. The DMR+ connections come
// after TGIF (see PlanModesFor) and have no default code.
var PlanModes = []PlanMode{
	{BM, "BrandMeister", 9001},
	{TGIF, "TGIF", 9002},
	{YSF, "YSF", 9004},
	{NXDN, "NXDN", 9005},
	{P25, "P25", 9006},
	{M17, "M17", 9007},
	{AllStar, "ASL", 9008},
	{EchoLink, "EchoLink", 9009},
	{Beacon, "Beacon", 9010},
	{EchoTest, "Parrot", 9999},
}

// PlanModesFor is the dial plan table for the connections conns: PlanModes
// with a row for each connection after TGIF.
func PlanModesFor(conns []Connection) []PlanMode {
	out := make([]PlanMode, 0, len(PlanModes)+len(conns))
	for _, m := range PlanModes {
		out = append(out, m)
		if m.Name == TGIF {
			for _, c := range conns {
				out = append(out, PlanMode{Name: c.ID, Title: c.Name})
			}
		}
	}
	return out
}

// codeConnections are the connections a plan with no config at hand knows of:
// the DMR+ IDs that have a code, "dmr" first, titled by ID.
func (p DialPlan) codeConnections() []Connection {
	var ids []string
	for k := range p.Codes {
		if IsDMRPlus(k) {
			ids = append(ids, k)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		if (ids[i] == DMR) != (ids[j] == DMR) {
			return ids[i] == DMR
		}
		return ids[i] < ids[j]
	})
	out := make([]Connection, len(ids))
	for i, id := range ids {
		out[i] = Connection{ID: id, Name: id}
		if id == DMR {
			out[i].Name = "DMR+"
		}
	}
	return out
}

// NextConnectionCode is the lowest code from FirstConnectionCode up that no
// mode of the plan uses and that is not the unlink or echo talkgroup.
func (p DialPlan) NextConnectionCode() uint32 {
	used := map[uint32]bool{p.Unlink(): true, EchoTG: true}
	for _, m := range PlanModes {
		used[p.Code(m.Name)] = true
	}
	for _, v := range p.Codes {
		used[v] = true
	}
	for c := uint32(FirstConnectionCode); c <= DialTGMax; c++ {
		if !used[c] {
			return c
		}
	}
	return 0
}

// PlanModeOf finds a fixed dial plan mode by name.
func PlanModeOf(name string) (PlanMode, bool) {
	for _, m := range PlanModes {
		if m.Name == name {
			return m, true
		}
	}
	return PlanMode{}, false
}

// DialPlanError is one problem of a dial plan, on one field: "unlinkTg",
// "talkTg", "switchIds", or "codes.<mode>".
type DialPlanError struct {
	Field string `json:"field"`
	Msg   string `json:"error"`
}

func (e DialPlanError) Error() string { return e.Msg }

// IsZero reports whether the plan is empty (the default plan).
func (p DialPlan) IsZero() bool {
	return p.ModeSwitch == nil && p.Announce == nil && len(p.SwitchIDs) == 0 && p.UnlinkTG == 0 && p.TalkTG == nil && len(p.Codes) == 0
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
	for _, c := range p.codeConnections() {
		if p.Codes[c.ID] == code {
			return c.ID, true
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
	if t := p.Talk(); t != DefaultTalkTG {
		out.TalkTG = &t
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
	return out
}

// Validate checks the plan and returns every problem, each on its field, in
// the order of the dial plan table. The values are the effective ones: a
// default counts like one that was typed.
func (p DialPlan) Validate() []DialPlanError { return p.ValidateFor(p.codeConnections()) }

// ValidateFor is Validate for a node that has the DMR+ connections conns:
// each is a row of the table with its name, and a code kept for another
// connection ID is a problem.
func (p DialPlan) ValidateFor(conns []Connection) []DialPlanError {
	rows := PlanModesFor(conns)
	var errs []DialPlanError
	add := func(field, format string, a ...any) {
		errs = append(errs, DialPlanError{Field: field, Msg: fmt.Sprintf(format, a...)})
	}
	known := map[string]bool{}
	for _, m := range rows {
		known[m.Name] = true
	}
	for _, k := range sortedKeys(p.Codes) {
		if !known[k] {
			add("codes."+k, "%q is not a mode a DMR radio can switch to", k)
		}
	}
	for _, id := range p.SwitchIDs {
		if id < 1 || id > DialTGMax {
			add("switchIds", "DMR ID %d is not valid: use a number from 1 to %d", id, DialTGMax)
			break
		}
	}

	// The unlink talkgroup.
	unlink := p.Unlink()
	switch {
	case unlink < 1 || unlink > DialTGMax:
		add("unlinkTg", "Unlink talkgroup %d is not valid: use a number from 1 to %d", unlink, DialTGMax)
	case unlink == EchoTG:
		add("unlinkTg", "Unlink talkgroup %d is the echo test: use another number", unlink)
	}

	// The talk-through talkgroup: off (0), or a talkgroup of its own.
	if talk := p.Talk(); talk != 0 {
		switch {
		case talk > DialTGMax:
			add("talkTg", "Talk-through talkgroup %d is not valid: use a number from 1 to %d, or 0 to turn it off", talk, DialTGMax)
		case talk == unlink:
			add("talkTg", "Talk-through talkgroup %d is the unlink talkgroup: use another number", talk)
		case talk == EchoTG:
			add("talkTg", "Talk-through talkgroup %d is the echo test: use another number", talk)
		}
	}

	// The codes: valid, not the echo test, not the unlink talkgroup, and each
	// once.
	byCode := map[uint32][]string{}
	for _, m := range rows {
		c := p.Code(m.Name)
		switch {
		case c < 1 || c > DialTGMax:
			add("codes."+m.Name, "%s: code %d is not valid: use a number from 1 to %d", m.Title, c, DialTGMax)
			continue
		case c == EchoTG:
			add("codes."+m.Name, "%s: code %d is the echo test: use another number", m.Title, c)
		case c == unlink:
			add("codes."+m.Name, "%s: code %d is the unlink talkgroup: use another number", m.Title, c)
		}
		byCode[c] = append(byCode[c], m.Name)
	}
	titleOf := func(name string) string {
		for _, m := range rows {
			if m.Name == name {
				return m.Title
			}
		}
		return name
	}
	for _, m := range rows {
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
	sort.SliceStable(errs, func(i, j int) bool { return fieldRank(rows, errs[i].Field) < fieldRank(rows, errs[j].Field) })
	return errs
}

func fieldRank(rows []PlanMode, f string) int {
	switch {
	case f == "switchIds":
		return 0
	case f == "unlinkTg":
		return 1
	case f == "talkTg":
		return 2
	}
	name := f[strings.IndexByte(f, '.')+1:]
	for i, m := range rows {
		if m.Name == name {
			return 10 + i
		}
	}
	return 1000
}

func sortedKeys(m map[string]uint32) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// MigrateLegacy moves the per-mode DMR unlink talkgroup that earlier builds
// saved in the settings of the dialing modes into the plan, and removes the
// old keys (that and the dial prefix, which no longer exists) from the
// settings (modes is changed in place). The unlink talkgroup is the first
// value that differs from the default, in mode name order, that the plan
// accepts, unless the plan has one. Values that were not valid were ignored
// by the old code and are dropped. It reports whether it changed anything.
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
		_, hasP := s.Values[LegacyKeyDMRDialPrefix]
		uv, hasU := s.Values[LegacyKeyDMRUnlinkTG]
		if !hasP && !hasU {
			continue
		}
		changed = true
		if hasU && p.UnlinkTG == 0 {
			if v, err := ParseUnlinkTG(uv); err == nil && v != 0 && v != DefaultUnlinkTG {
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
