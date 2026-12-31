package mode

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// LegacyKeyDMRDialPrefix and LegacyKeyDMRUnlinkTG are the per-mode settings
// of the DMR dial prefix and unlink talkgroup that earlier builds kept in the
// dialing modes. They are now node-wide (see DialPlan); a config that still
// has them is migrated when it is loaded (see DialPlan.MigrateLegacy; the prefix is dropped).
const (
	LegacyKeyDMRDialPrefix = "dmr_dial_prefix"
	LegacyKeyDMRUnlinkTG   = "dmr_unlink_tg"
)

// The defaults and limits of the DMR radio numbers.
const (
	DefaultUnlinkTG = 4000
	// DefaultTalkTG is the talk-through talkgroup: a group call to it talks
	// on whatever is linked, with no relink (see DialPlan.TalkTG).
	DefaultTalkTG = 7
	// EchoTG is the echo test of a DMR network: never dialed or an unlink.
	EchoTG = 9990
	// DialTGMax is the largest DMR talkgroup (24 bits).
	DialTGMax = 0xFFFFFF
	// FallbackTG is the talkgroup network audio reaches a DMR radio on when
	// the linked target has no number that fits one (see ReceiveTG).
	FallbackTG = 99
)

// DialDigits is the most digits of the number a DMR radio dials in mode name:
// a group call to talkgroup N links the target numbered N (no prefix). 0 for
// a mode a DMR radio does not dial.
//
//	YSF, NXDN  reflector number, up to 5 digits
//	ASL        node number, up to 6 digits
//	EchoLink   node number, up to 6 digits
//	P25        talkgroup, up to 5 digits (at most 65535)
//	M17        reflector code (3 digits) and module (2 digits: 01 is A), 5 digits
func DialDigits(name string) int {
	switch name {
	case YSF, NXDN, P25, M17:
		return 5
	case AllStar, EchoLink:
		return 6
	}
	return 0
}

func pow10(n int) uint64 {
	p := uint64(1)
	for ; n > 0; n-- {
		p *= 10
	}
	return p
}

// ParseUnlinkTG parses a DMR unlink talkgroup: 1 to 16777215 and not the echo
// test. "" is 0, nil.
func ParseUnlinkTG(v string) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n < 1 || n > DialTGMax {
		return 0, fmt.Errorf("DMR unlink talkgroup %q is not valid: use a number from 1 to %d", v, DialTGMax)
	}
	if n == EchoTG {
		return 0, fmt.Errorf("DMR unlink talkgroup %d is the echo test: use another number", n)
	}
	return uint32(n), nil
}

// SplitDGID splits a YSF target into the reflector and the DG-ID, the room on
// a reflector that has several: "12345#22" is reflector 12345, DG-ID 22. The
// DG-ID is 1 to 99, and 0 when the target has none.
func SplitDGID(id string) (reflector string, dgid int) {
	id = strings.TrimSpace(id)
	i := strings.LastIndexByte(id, '#')
	if i < 1 || len(id)-i-1 > 2 {
		return id, 0
	}
	n, err := strconv.ParseUint(id[i+1:], 10, 8)
	if err != nil {
		return id, 0
	}
	return strings.TrimSpace(id[:i]), int(n)
}

// JoinDGID is the target of a YSF reflector with a DG-ID (see SplitDGID).
func JoinDGID(reflector string, dgid int) string {
	if dgid < 1 {
		return reflector
	}
	return reflector + "#" + strconv.Itoa(dgid)
}

// TargetTG is the talkgroup a DMR radio hears the target id of mode name on:
// the number a group call dials to link it (see DialTarget). ok is false when
// the target has no such number (it is not numeric, or its number does not
// fit in 24 bits).
//
//	YSF, NXDN, P25, ASL, EchoLink  the number id as it is (YSF: without the DG-ID)
//	M17                            "M17-123 B" is 12302; a reflector with
//	                               letters is its keypad digits ("M17-XOR C"
//	                               is 96703, see KeypadCode)
func TargetTG(name, id string) (tg uint32, ok bool) {
	id = strings.TrimSpace(id)
	if name == M17 {
		f := strings.Fields(id)
		if len(f) != 2 || len(f[1]) != 1 {
			return 0, false
		}
		ref := strings.TrimPrefix(strings.ToUpper(f[0]), "M17-")
		code := KeypadCode(ref)
		mod := strings.ToUpper(f[1])[0]
		if len(ref) != 3 || code == "" || mod < 'A' || mod > 'Z' {
			return 0, false
		}
		n, err := strconv.ParseUint(code, 10, 32)
		if err != nil {
			return 0, false
		}
		return uint32(n*100) + uint32(mod-'A'+1), true
	}
	if DialDigits(name) == 0 {
		return 0, false
	}
	if name == YSF {
		id, _ = SplitDGID(id)
	}
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil || n == 0 || n > DialTGMax {
		return 0, false
	}
	return uint32(n), true
}

// ReceiveTG is the talkgroup network audio reaches a DMR radio on while mode
// name is linked to target id: TargetTG, or FallbackTG for a target with no
// number of its own.
func ReceiveTG(name, id string) uint32 {
	if tg, ok := TargetTG(name, id); ok {
		return tg
	}
	return FallbackTG
}

// LinkedTG is ReceiveTG of the linked target t (nil: none), by the number the
// mode learned when it linked (Target.Number) if it has one.
func LinkedTG(name string, t *Target) uint32 {
	if t == nil {
		return FallbackTG
	}
	if t.Number > 0 && t.Number <= DialTGMax {
		return t.Number
	}
	return ReceiveTG(name, t.ID)
}

// TalksOnLinked reports whether a group call to tg answers the calls of the
// linked target t, and so talks on it, though tg does not dial t.ID: tg is the
// number the mode learned for it (Target.Number), or it is FallbackTG and the
// target's calls reach the radio on that (airTG).
func TalksOnLinked(t *Target, tg, airTG uint32) bool {
	if t == nil || t.ID == "" || tg == 0 {
		return false
	}
	return tg == t.Number || tg == FallbackTG && airTG == FallbackTG
}

// DialTarget is the target a DMR radio links by a group call to talkgroup n
// (see DialDigits) on mode name. The error says why n is not
// a target of the mode.
//
//	ASL, EchoLink  the node number, as dialed (ASL nodes have 4 or more digits)
//	P25            the talkgroup
//	M17            "M17-123 B" for 12302: reflector 123, module 02 = B (a
//	               reflector with letters in its name: see DialM17)
func DialTarget(name string, n uint32) (Target, error) {
	if d := DialDigits(name); d > 0 && (n == 0 || uint64(n) >= pow10(d)) {
		return Target{}, fmt.Errorf("%d is not a number to dial in %s (1 to %d)", n, name, pow10(d)-1)
	}
	switch name {
	case AllStar:
		if n < 1000 {
			return Target{}, fmt.Errorf("%d is not an ASL node number (4 or more digits)", n)
		}
		return Target{ID: strconv.FormatUint(uint64(n), 10)}, nil
	case EchoLink, P25:
		if n == 0 {
			return Target{}, fmt.Errorf("%d is not a number to link", n)
		}
		if name == P25 && n > 65535 {
			return Target{}, fmt.Errorf("%d is not a P25 talkgroup (1 to 65535)", n)
		}
		return Target{ID: strconv.FormatUint(uint64(n), 10)}, nil
	case M17:
		ref, mod := n/100, n%100
		if mod < 1 || mod > 26 {
			return Target{}, fmt.Errorf("%05d has module %02d: the last two digits must be 01 (A) to 26 (Z)", n, mod)
		}
		return Target{ID: fmt.Sprintf("M17-%03d %c", ref, 'A'+rune(mod-1))}, nil
	}
	return Target{}, fmt.Errorf("a DMR radio cannot dial %s this way", name)
}

// KeypadCode is the digits that dial a reflector designator on a phone
// keypad: digits stay, ABC is 2, DEF 3, GHI 4, JKL 5, MNO 6, PQRS 7, TUV 8
// and WXYZ 9 (case does not matter). "XOR" is "967". "" when the designator
// has any other character.
func KeypadCode(designator string) string {
	const keys = "22233344455566677778889999" // A..Z
	var b strings.Builder
	for _, r := range strings.ToUpper(designator) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteByte(keys[r-'A'])
		default:
			return ""
		}
	}
	return b.String()
}

// DialM17 is the M17 target a DMR radio links by dialing n (5 digits: a
// 3-digit reflector code and a 2-digit module, see DialTarget). The code is
// matched against the known reflector designators ("M17-XOR", with or
// without a module) by their keypad digits (see KeypadCode): one match links
// it, several are an error that names them, and with none the code is the
// reflector M17-ddd as dialed (a dialed code is only digits, so a numeric
// reflector works with no list; one that is not known fails when linked).
func DialM17(n uint32, known []string) (Target, error) {
	t, err := DialTarget(M17, n)
	if err != nil {
		return t, err
	}
	code := fmt.Sprintf("%03d", n/100)
	modLetter := t.ID[len(t.ID)-1:]
	var found []string
	seen := map[string]bool{}
	for _, k := range known {
		f := strings.Fields(k)
		if len(f) == 0 {
			continue
		}
		name := strings.ToUpper(f[0])
		rest := strings.TrimPrefix(name, "M17-")
		if len(rest) != 3 || seen[name] || KeypadCode(rest) != code {
			continue
		}
		seen[name] = true
		found = append(found, name)
	}
	switch len(found) {
	case 1:
		return Target{ID: found[0] + " " + modLetter}, nil
	case 0:
		return t, nil // M17-ddd as dialed: a numeric reflector needs no list
	}
	sort.Strings(found)
	return Target{}, fmt.Errorf("M17 code %s matches %s: dial plan cannot pick one", code, joinAnd(found))
}

func joinAnd(s []string) string {
	if len(s) == 1 {
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}
