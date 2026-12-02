package mode

import (
	"fmt"
	"strconv"
	"strings"
)

// Setting keys of the numbers a DMR radio on an MMDVM hat dials. The modes
// that a DMR radio reaches by dialing (YSF, NXDN, ASL, EchoLink, P25, M17)
// have both as advanced, hat-only settings.
const (
	KeyDMRDialPrefix = "dmr_dial_prefix"
	KeyDMRUnlinkTG   = "dmr_unlink_tg"
)

// The defaults and limits of the DMR radio numbers. The same for every mode:
// only one mode is active at a time, so one prefix serves them all.
const (
	DefaultDialPrefix = 7
	DefaultUnlinkTG   = 4000
	// EchoTG is the echo test of a DMR network: never dialed or an unlink.
	EchoTG = 9990
	// DialTGMax is the largest DMR talkgroup (24 bits).
	DialTGMax = 0xFFFFFF
)

// DialDigits is how many digits of a dialed talkgroup are the target number
// when a DMR radio dials mode name: prefix 7 and number 12345 dial TG 712345
// with 5 digits, and prefix 7 and node 123456 dial TG 7123456 with 6. The
// number of digits is fixed per mode, so the prefix and the number cannot be
// confused. 0 for a mode a DMR radio does not dial.
//
//	YSF, NXDN  reflector number, 5 digits
//	ASL        node number, 6 digits (a node of 7 digits cannot be dialed)
//	EchoLink   node number, 6 digits
//	P25        talkgroup, 5 digits
//	M17        reflector number (3 digits) and module (2 digits: 01 is A), 5 digits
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

// MaxDialPrefix is the largest dial prefix whose every number
// (prefix*10^digits + 10^digits-1) fits in 24 bits: 166 for 5 digits, 15
// for 6.
func MaxDialPrefix(digits int) uint32 {
	base := pow10(digits)
	return uint32((DialTGMax - (base - 1)) / base)
}

// DialTG is the talkgroup that dials number n with prefix: prefix 7 and
// number 12345 give 712345 with 5 digits. ok is false when n is 0 or has
// more digits than the mode dials, or the talkgroup would not fit in 24 bits.
func DialTG(prefix uint32, digits int, n uint64) (tg uint32, ok bool) {
	base := pow10(digits)
	if prefix == 0 || digits <= 0 || n == 0 || n >= base {
		return 0, false
	}
	v := uint64(prefix)*base + n
	return uint32(v), v <= DialTGMax
}

// DialedNumber is the number a talkgroup dials with prefix, or 0 when tg is
// not in the prefix's dial range.
func DialedNumber(prefix uint32, digits int, tg uint32) uint32 {
	base := pow10(digits)
	if prefix == 0 || digits <= 0 || uint64(tg)/base != uint64(prefix) {
		return 0
	}
	return uint32(uint64(tg) % base)
}

// ParseDialPrefix parses a DMR dial prefix: 1 to MaxDialPrefix(digits), so
// that prefix and the number's digits stay within 24 bits. "" is 0, nil (the
// default).
func ParseDialPrefix(v string, digits int) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	hi := MaxDialPrefix(digits)
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n < 1 || n > uint64(hi) {
		return 0, fmt.Errorf("DMR dial prefix %q is not valid: use a number from 1 to %d", v, hi)
	}
	return uint32(n), nil
}

// ParseUnlinkTG parses a DMR unlink talkgroup: 1 to 16777215, not the echo
// test and not a talkgroup that the dial prefix uses. "" is 0, nil.
func ParseUnlinkTG(v string, prefix uint32, digits int) (uint32, error) {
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
	base := pow10(digits)
	if lo := uint64(prefix) * base; prefix != 0 && n >= lo && n <= lo+base-1 {
		return 0, fmt.Errorf("DMR unlink talkgroup %d is in the dial range of prefix %d (%d to %d): use another number", n, prefix, lo, lo+base-1)
	}
	return uint32(n), nil
}

// DMRRadio is the dial prefix and the unlink talkgroup the settings of mode
// name give a DMR radio (the defaults when unset or not valid).
func DMRRadio(name string, s Settings) (prefix, unlink uint32) {
	d := DialDigits(name)
	prefix, unlink = DefaultDialPrefix, DefaultUnlinkTG
	if p, err := ParseDialPrefix(s.Get(KeyDMRDialPrefix, ""), d); err == nil && p != 0 {
		prefix = p
	}
	if u, err := ParseUnlinkTG(s.Get(KeyDMRUnlinkTG, ""), prefix, d); err == nil && u != 0 {
		unlink = u
	}
	return prefix, unlink
}

// CheckDMRRadio validates the two settings of mode name, for its Validate.
func CheckDMRRadio(name string, s Settings) []error {
	var errs []error
	d := DialDigits(name)
	p, err := ParseDialPrefix(s.Get(KeyDMRDialPrefix, ""), d)
	if err != nil {
		errs = append(errs, err)
		p = 0
	}
	if p == 0 {
		p = DefaultDialPrefix
	}
	if _, err := ParseUnlinkTG(s.Get(KeyDMRUnlinkTG, ""), p, d); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// dialHelp is what a DMR radio dials, per mode, for the settings help.
func dialHelp(name string) string {
	const lead = "On a DMR radio, this prefix and "
	switch name {
	case YSF, NXDN:
		return lead + "a five-digit reflector number link that reflector (7 and 12345: TG 712345)."
	case AllStar:
		return lead + "an ASL node number of up to six digits link that node (7 and 1997: TG 7001997)."
	case EchoLink:
		return lead + "an EchoLink node number of up to six digits link that node (7 and 123456: TG 7123456)."
	case P25:
		return lead + "a P25 talkgroup of up to five digits link that talkgroup (7 and 10100: TG 710100)."
	case M17:
		return lead + "a five-digit number link an M17 reflector and module: the reflector's three digits, then the module as 01 to 26 for A to Z (7 and 12302: TG 712302, reflector M17-123 module B)."
	}
	return lead + "a number link a target."
}

// DialPrefixField is the "DMR dial prefix" setting of mode name.
func DialPrefixField(name string) Field {
	return Field{Key: KeyDMRDialPrefix, Label: "DMR dial prefix", Kind: FieldNumber,
		Default: strconv.Itoa(DefaultDialPrefix), HatOnly: true, Advanced: true, Help: dialHelp(name)}
}

// UnlinkTGField is the "DMR unlink talkgroup" setting of mode name.
func UnlinkTGField(name string) Field {
	what := "the reflector"
	switch name {
	case AllStar, EchoLink:
		what = "the node"
	case P25:
		what = "the talkgroup"
	}
	return Field{Key: KeyDMRUnlinkTG, Label: "DMR unlink talkgroup", Kind: FieldNumber,
		Default: strconv.Itoa(DefaultUnlinkTG), HatOnly: true, Advanced: true,
		Help: "On a DMR radio, a call to this talkgroup unlinks " + what + "."}
}

// DialTarget is the target a DMR radio links by dialing number n (the digits
// after the prefix, see DialDigits) on mode name. The error says why n is not
// a target of the mode.
//
//	ASL, EchoLink  the node number, as dialed (ASL nodes have 4 or more digits)
//	P25            the talkgroup
//	M17            "M17-123 B" for 12302: reflector 123, module 02 = B
func DialTarget(name string, n uint32) (Target, error) {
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
