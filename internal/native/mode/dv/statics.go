package dv

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// DMR+ has no API: its static talkgroups are set through the OPTIONS string of
// the Homebrew login (the RPTO packet), "TS1_1=11;TS1_2=12;TS2_1=21". The node
// keeps them in the mode's settings under KeyStatics and writes the string at
// every login.

// KeyStatics holds the static talkgroups of the DMR+ mode as "slot:tg"
// entries, "1:11,1:12,2:21". It is edited by the locks of the Talkgroups list
// on the Modes page, not by the settings form (Managed).
const KeyStatics = "statics"

// MaxStaticTG is the highest talkgroup number.
const MaxStaticTG = 16777215

// Static is one static talkgroup on a timeslot (1 or 2).
type Static struct {
	Slot int `json:"slot"`
	TG   int `json:"group"`
}

// Values of KeyOptionsFormat: how the login OPTIONS write the static talkgroups.
const (
	// OptionsDMRPlus is the DMR+ format: TS1_1=11;TS1_2=12;TS2_1=21 (the default).
	OptionsDMRPlus = "dmrplus"
	// OptionsFreeDMR is the FreeDMR / SystemX format used by FreeSTAR: one key per slot,
	// TS1=91,3100;TS2=23426,2350; a slot with no statics is left out.
	OptionsFreeDMR = "freedmr"
)

var optionsFormatField = mode.Field{Key: KeyOptionsFormat, Label: "Options format", Kind: mode.FieldSelect,
	Options: []string{OptionsDMRPlus, OptionsFreeDMR}, Default: OptionsDMRPlus, Advanced: true,
	OptionLabels: map[string]string{OptionsDMRPlus: "DMR+ (TS1_1=...)", OptionsFreeDMR: "FreeDMR / SystemX (TS1=...)"},
	Help:         "How static talkgroups are written in the login options. DMR+ masters read TS1_1=11;TS2_1=21. FreeDMR and SystemX masters (FreeSTAR) read TS1=11,12;TS2=21, and RelinkTime becomes TIMER."}

// selfcarePassField is shown only in the FreeDMR format (ShowIf).
var selfcarePassField = mode.Field{Key: KeySelfcarePass, Label: "Selfcare password", Kind: mode.FieldPassword, Secret: true, Advanced: true,
	ShowIf: KeyOptionsFormat + "=" + OptionsFreeDMR,
	Help: "Optional, FreeDMR / SystemX format only, e.g. FreeSTAR. The password you sign in to FreeSTAR Selfcare with. It is not the hotspot (master) password. " +
		"FreeSTAR reads it from the login options only when they are exactly PASS=<password>, so a normal login never sends it: when you save a new password, " +
		"the connection logs out, logs in with only PASS=<password> for one minute, then logs out and logs in again as usual. " +
		"It is done once per change (not at every start); if the connection is not running, at its next start."}

// MaxSelfcarePassLen is the longest Selfcare password.
const MaxSelfcarePassLen = 64

// MinSelfcarePassLen is the shortest Selfcare password: FreeSTAR does not store a shorter one.
const MinSelfcarePassLen = 6

// CheckSelfcarePass validates a Selfcare password: it is written into the OPTIONS string as PASS=<value>
// (alone), so it has no ';', '=', white space or control characters.
func CheckSelfcarePass(v string) error {
	if v == "" {
		return nil
	}
	if n := utf8.RuneCountInString(v); n < MinSelfcarePassLen {
		return fmt.Errorf("the Selfcare password needs at least %d characters (FreeSTAR does not store a shorter one)", MinSelfcarePassLen)
	}
	if len(v) > MaxSelfcarePassLen {
		return fmt.Errorf("the Selfcare password is longer than %d characters", MaxSelfcarePassLen)
	}
	for _, r := range v {
		if r == ';' || r == '=' || unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("the Selfcare password cannot hold ';', '=', spaces or control characters")
		}
	}
	return nil
}

// SelfcarePassOf is the Selfcare password that counts under s: the saved one in the FreeDMR format, "" in the
// DMR+ format (where the field is hidden and ignored).
func SelfcarePassOf(s mode.Settings) string {
	if !strings.EqualFold(s.Get(KeyOptionsFormat, OptionsDMRPlus), OptionsFreeDMR) {
		return ""
	}
	return s.Get(KeySelfcarePass, "")
}

var staticsField = mode.Field{Key: KeyStatics, Label: "Static talkgroups", Kind: mode.FieldText, Managed: true,
	Help: `Static talkgroups as "slot:talkgroup" entries, such as "1:11,2:21". Managed by the Talkgroups list on the Modes page.`}

// tsKey matches a master OPTIONS key of a static talkgroup: TS1_1, TS2_3.
var tsKey = regexp.MustCompile(`^TS([12])_[0-9]+$`)

// ParseStatics parses "1:11,1:12,2:21". A bare talkgroup number is on slot 2.
// The result is sorted by slot and talkgroup, with no duplicates.
func ParseStatics(v string) ([]Static, error) {
	var out []Static
	for _, e := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		slot, tg := 2, e
		if a, b, ok := strings.Cut(e, ":"); ok {
			n, err := strconv.Atoi(a)
			if err != nil || (n != 1 && n != 2) {
				return nil, fmt.Errorf("static talkgroup %q: the timeslot is 1 or 2", e)
			}
			slot, tg = n, b
		}
		n, err := strconv.Atoi(tg)
		if err != nil || n < 1 || n > MaxStaticTG {
			return nil, fmt.Errorf("static talkgroup %q: a talkgroup is a number from 1 to %d", e, MaxStaticTG)
		}
		out = append(out, Static{Slot: slot, TG: n})
	}
	return SortStatics(out), nil
}

// SortStatics sorts by slot, then talkgroup, and drops duplicates.
func SortStatics(in []Static) []Static {
	out := append([]Static(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slot != out[j].Slot {
			return out[i].Slot < out[j].Slot
		}
		return out[i].TG < out[j].TG
	})
	w := 0
	for i, s := range out {
		if i > 0 && s == out[w-1] {
			continue
		}
		out[w] = s
		w++
	}
	return out[:w]
}

// FormatStatics is the saved form of a list: "1:11,2:21".
func FormatStatics(in []Static) string {
	var b strings.Builder
	for i, s := range SortStatics(in) {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d:%d", s.Slot, s.TG)
	}
	return b.String()
}

// StaticsOf returns the saved static talkgroups of the DMR+ settings (an
// unreadable value is an empty list; validation reports it).
func StaticsOf(s mode.Settings) []Static {
	l, _ := ParseStatics(s.Get(KeyStatics, ""))
	return l
}

// SetStatics returns s with its static talkgroups replaced.
func SetStatics(s mode.Settings, l []Static) mode.Settings {
	out := s.Clone()
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	if v := FormatStatics(l); v != "" {
		out.Values[KeyStatics] = v
	} else {
		delete(out.Values, KeyStatics)
	}
	return out
}

// OnSlot is the slot a static is sent on: its own on a duplex hat, TS2 on a
// simplex hat or without a hat (the master sorts it to the right slot).
func OnSlot(duplex bool, slot int) int {
	if duplex && slot == 1 {
		return 1
	}
	return 2
}

// SendSlot is the slot a static of slot is sent on. only is the Timeslots
// setting of a duplex hat (1 or 2: one slot only, 0: both): every static then
// goes on that slot.
func SendSlot(duplex bool, only, slot int) int {
	if duplex && (only == 1 || only == 2) {
		return only
	}
	return OnSlot(duplex, slot)
}

// OnSlots puts every static of l on the slot it is sent on (all on TS2 for a
// simplex hat), without duplicates.
func OnSlots(l []Static, duplex bool) []Static {
	return OnSlotsOnly(l, duplex, 0)
}

// OnSlotsOnly is OnSlots for a hat limited to one slot (see SendSlot).
func OnSlotsOnly(l []Static, duplex bool, only int) []Static {
	out := make([]Static, 0, len(l))
	for _, s := range l {
		out = append(out, Static{Slot: SendSlot(duplex, only, s.Slot), TG: s.TG})
	}
	return SortStatics(out)
}

// ToggleStatic adds or removes tg on slot in l. On a simplex hat (duplex
// false) the slots do not matter: a talkgroup saved on any slot counts as
// present, an add is a no-op then (else it is saved on TS2), and a removal
// takes it off every slot.
func ToggleStatic(l []Static, duplex bool, slot, tg int, on bool) []Static {
	if !duplex {
		var out []Static
		had := false
		for _, s := range l {
			if s.TG == tg {
				had = true
				if on {
					out = append(out, s)
				}
				continue
			}
			out = append(out, s)
		}
		if on && !had {
			out = append(out, Static{Slot: 2, TG: tg})
		}
		return SortStatics(out)
	}
	var out []Static
	for _, s := range l {
		if s.TG == tg && s.Slot == slot {
			continue
		}
		out = append(out, s)
	}
	if on {
		out = append(out, Static{Slot: slot, TG: tg})
	}
	return SortStatics(out)
}

// HasStatic tells whether tg is a static on slot.
func HasStatic(l []Static, duplex bool, slot, tg int) bool {
	slot = OnSlot(duplex, slot)
	for _, s := range l {
		if s.TG == tg && OnSlot(duplex, s.Slot) == slot {
			return true
		}
	}
	return false
}

// extras is the "Extra network options" text of the DMR+ mode, taken apart.
type extras struct {
	client []string // key=value options of the network client, in order
	master []string // key=value fragments of the master OPTIONS string, in order
	ts     []Static // TS1_n and TS2_n entries typed by hand
}

// parseExtras reads the field: comma-separated key=value options of the
// client, where "options=a=1;b=2" (and a bare "TS1_1=11;TS2_1=21") carry
// master OPTIONS entries.
func parseExtras(s string) (extras, error) {
	var x extras
	for _, tok := range strings.Split(s, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		k, v, ok := strings.Cut(tok, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return x, fmt.Errorf("network option %q is not key=value", tok)
		}
		if strings.EqualFold(strings.TrimSpace(k), KeyOptions) {
			for _, f := range strings.Split(v, ";") {
				if err := x.fragment(f, true); err != nil {
					return x, err
				}
			}
			continue
		}
		for _, f := range strings.Split(tok, ";") {
			if err := x.fragment(f, false); err != nil {
				return x, err
			}
		}
	}
	return x, nil
}

// fragment sorts one key=value fragment: a static talkgroup, else a master
// option (inMaster) or a client option.
func (x *extras) fragment(f string, inMaster bool) error {
	f = strings.TrimSpace(f)
	if f == "" {
		return nil
	}
	k, v, ok := strings.Cut(f, "=")
	k, v = strings.TrimSpace(k), strings.TrimSpace(v)
	if !ok || k == "" {
		return fmt.Errorf("network option %q is not key=value", f)
	}
	if strings.EqualFold(k, "pass") {
		return fmt.Errorf("network option %q: PASS= is not allowed here, use the Selfcare password setting (it is sent once, alone, never with the other options)", k+"=...")
	}
	if m := tsKey.FindStringSubmatch(strings.ToUpper(k)); m != nil {
		tg, err := strconv.Atoi(v)
		if err != nil || tg < 1 || tg > MaxStaticTG {
			return fmt.Errorf("network option %q: a talkgroup is a number from 1 to %d", f, MaxStaticTG)
		}
		slot, _ := strconv.Atoi(m[1])
		x.ts = append(x.ts, Static{Slot: slot, TG: tg})
		return nil
	}
	if inMaster {
		x.master = append(x.master, k+"="+v)
	} else {
		x.client = append(x.client, k+"="+v)
	}
	return nil
}

// FoldStatics moves the TS1_n and TS2_n entries typed in Extra network options
// into the static talkgroup list, so a talkgroup is not saved twice. Other
// options stay as they were. It is the DMR+ mode's step of a settings save.
func FoldStatics(s mode.Settings) mode.Settings {
	x, err := parseExtras(s.Get(KeyOptions, ""))
	if err != nil || len(x.ts) == 0 {
		return s
	}
	out := SetStatics(s, append(StaticsOf(s), x.ts...))
	parts := append([]string(nil), x.client...)
	if len(x.master) > 0 {
		parts = append(parts, "options="+strings.Join(x.master, ";"))
	}
	if len(parts) > 0 {
		out.Values[KeyOptions] = strings.Join(parts, ", ")
	} else {
		delete(out.Values, KeyOptions)
	}
	return out
}

// MasterOptions builds the OPTIONS string of the Homebrew login: the static
// talkgroups first, then the other master options. On a duplex hat each slot
// is numbered from 1 (TS1_1, TS1_2, TS2_1); on a simplex hat or without one
// every static is TS2_n. Talkgroups typed by hand in the extra options are
// merged in without duplicates. It is "" when there is nothing to send.
//
// only is the Timeslots setting (Env.RFSlot): 1 or 2 on a duplex hat sends
// every static on that slot; 0 keeps each on its own.
func MasterOptions(duplex bool, only int, s mode.Settings) (string, error) {
	x, err := parseExtras(s.Get(KeyOptions, ""))
	if err != nil {
		return "", err
	}
	all := append(StaticsOf(s), x.ts...)
	var seen = map[Static]bool{}
	var count = map[int]int{}
	var parts []string
	if strings.EqualFold(s.Get(KeyOptionsFormat, OptionsDMRPlus), OptionsFreeDMR) {
		return freeDMROptions(all, duplex, only, x.master), nil
	}
	for _, st := range SortStatics(all) {
		st.Slot = SendSlot(duplex, only, st.Slot)
		if seen[st] {
			continue
		}
		seen[st] = true
	}
	list := make([]Static, 0, len(seen))
	for st := range seen {
		list = append(list, st)
	}
	for _, st := range SortStatics(list) {
		count[st.Slot]++
		parts = append(parts, fmt.Sprintf("TS%d_%d=%d", st.Slot, count[st.Slot], st.TG))
	}
	parts = append(parts, x.master...)
	return strings.Join(parts, ";"), nil
}

// freeDMROptions is MasterOptions in the FreeDMR / SystemX format: "TS1=91,3100;TS2=23426;", a slot with
// no statics left out. RelinkTime=n becomes TIMER=n, UserLink is dropped (SystemX ignores it), the other
// master options follow as they are. It never holds PASS: a FreeDMR master reads the Selfcare password only from
// options that are exactly PASS=<password>, which the node sends once on its own (KeySelfcarePass).
func freeDMROptions(all []Static, duplex bool, only int, master []string) string {
	var slots [3][]string
	for _, st := range OnSlotsOnly(all, duplex, only) {
		slots[st.Slot] = append(slots[st.Slot], strconv.Itoa(st.TG))
	}
	var parts []string
	for slot := 1; slot <= 2; slot++ {
		if len(slots[slot]) > 0 {
			parts = append(parts, fmt.Sprintf("TS%d=%s", slot, strings.Join(slots[slot], ",")))
		}
	}
	for _, f := range master {
		k, v, _ := strings.Cut(f, "=")
		switch strings.ToLower(k) {
		case "userlink":
			continue
		case "relinktime":
			f = "TIMER=" + v
		}
		parts = append(parts, f)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ";") + ";"
}
