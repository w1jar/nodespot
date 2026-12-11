// Package qsolog is the QSO log: the record, its validation, the mapping of
// node modes and frequencies to ADIF, and the ADIF and CSV writers. The
// database side is in package store; docs/MANUAL.md has the user's view.
package qsolog

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid QSO")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// QSO is one logged contact. All times are UTC.
type QSO struct {
	ID int64 `json:"id"`
	// UID is the QSO's id across nodes (32 lower-case hex characters), the same on every node that syncs the log.
	UID  string `json:"uid,omitempty"`
	Call string `json:"call"`
	// TimeOn is the start of the contact (the transmission), to the second.
	TimeOn time.Time `json:"timeOn"`
	// TimeOff is the end; nil while the QSO is open (in progress). An open QSO may have no call yet.
	TimeOff *time.Time `json:"timeOff,omitempty"`
	// Mode is the node's mode name (bm, ysf, allstar, ...) or "dstar" or "fm".
	Mode string `json:"mode"`
	// TG is the talkgroup of a DMR mode; Link is the reflector, room or node.
	TG   string `json:"tg,omitempty"`
	Link string `json:"link,omitempty"`
	// DMRID is the other station's radio ID (DMR, also P25 and NXDN IDs).
	DMRID string `json:"dmrId,omitempty"`
	// FreqMHz is the station's own frequency; 0 when not known.
	FreqMHz float64 `json:"freqMHz,omitempty"`
	// Band is the ADIF band ("70cm"); filled from FreqMHz when empty.
	Band    string `json:"band,omitempty"`
	RSTSent string `json:"rstSent,omitempty"`
	RSTRcvd string `json:"rstRcvd,omitempty"`
	Name    string `json:"name,omitempty"`
	// Grid is the other station's Maidenhead locator (filled from HamDB when the lookup is on).
	Grid            string `json:"grid,omitempty"`
	Notes           string `json:"notes,omitempty"`
	StationCallsign string `json:"stationCallsign,omitempty"`
	// MyGrid is the station's own Maidenhead locator.
	MyGrid string `json:"myGrid,omitempty"`
	// CreatedAt, UpdatedAt and ExportedAt are set by the store (ExportedAt nil: never exported).
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ExportedAt *time.Time `json:"exportedAt,omitempty"`
}

var (
	uidRE     = regexp.MustCompile("^[0-9a-f]{32}$")
	callRE    = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{0,31}$`)
	gridRE    = regexp.MustCompile(`^[A-R]{2}[0-9]{2}([A-X]{2}([0-9]{2})?)?$`)
	rstRE     = regexp.MustCompile(`^[0-9A-Za-z+-]{1,8}$`)
	digitsRE  = regexp.MustCompile(`^[0-9]{1,10}$`)
	modeBases = map[string]bool{"allstar": true, "echolink": true, "bm": true, "dmr": true, "tgif": true, "beacon": true, "ysf": true,
		"p25": true, "nxdn": true, "m17": true, "dstar": true, "fm": true, "rf": true, "echotest": true}
)

// ValidUID says whether s is a QSO uid: 32 lower-case hex characters.
func ValidUID(s string) bool { return uidRE.MatchString(s) }

// BaseMode is a mode name without a DMR+ connection suffix ("dmr:k3x9a2" is "dmr").
func BaseMode(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if i := strings.IndexByte(m, ':'); i >= 0 {
		m = m[:i]
	}
	return m
}

// KnownMode says whether m (any case, with or without a suffix) is a mode the log knows.
func KnownMode(m string) bool { return modeBases[BaseMode(m)] }

// NormalizeGrid returns a Maidenhead locator in the usual case ("JO31lm"), "" for "", or false when it is not one.
func NormalizeGrid(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	if !gridRE.MatchString(s) {
		return "", false
	}
	if len(s) >= 6 {
		s = s[:4] + strings.ToLower(s[4:6]) + s[6:]
	}
	return s, true
}

func clean(s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", invalid("control characters are not allowed")
		}
	}
	if len([]rune(s)) > max {
		return "", invalid("text is longer than %d characters", max)
	}
	return s, nil
}

// Normalize validates q and puts its fields in canonical form (upper-case
// call, UTC times to the second, band from the frequency). The ID and the
// bookkeeping times are not touched.
func (q *QSO) Normalize() error {
	q.Call = strings.ToUpper(strings.TrimSpace(q.Call))
	if q.Call == "" && q.TimeOff != nil && !q.TimeOff.IsZero() {
		return invalid("call is required to end a QSO")
	}
	if q.Call != "" && !callRE.MatchString(q.Call) {
		return invalid("call %q is not a valid callsign", q.Call)
	}
	if q.TimeOn.IsZero() || q.TimeOn.Unix() <= 0 {
		return invalid("timeOn is required")
	}
	q.TimeOn = q.TimeOn.UTC().Truncate(time.Second)
	if q.TimeOff != nil {
		if q.TimeOff.IsZero() {
			q.TimeOff = nil
		} else {
			t := q.TimeOff.UTC().Truncate(time.Second)
			if t.Before(q.TimeOn) {
				return invalid("timeOff is before timeOn")
			}
			q.TimeOff = &t
		}
	}
	q.Mode = BaseMode(q.Mode)
	if !modeBases[q.Mode] {
		return invalid("unknown mode %q", q.Mode)
	}
	var err error
	if q.TG, err = clean(q.TG, 32); err != nil {
		return err
	}
	if q.Link, err = clean(q.Link, 64); err != nil {
		return err
	}
	if q.Name, err = clean(q.Name, 64); err != nil {
		return err
	}
	q.DMRID = strings.TrimSpace(q.DMRID)
	if q.DMRID != "" && !digitsRE.MatchString(q.DMRID) {
		return invalid("dmrId must be digits")
	}
	q.Notes = strings.TrimSpace(strings.ReplaceAll(q.Notes, "\r\n", "\n"))
	if len([]rune(q.Notes)) > 1000 {
		return invalid("notes are longer than 1000 characters")
	}
	for _, r := range q.Notes {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return invalid("control characters are not allowed")
		}
	}
	for _, p := range []*string{&q.RSTSent, &q.RSTRcvd} {
		*p = strings.TrimSpace(*p)
		if *p != "" && !rstRE.MatchString(*p) {
			return invalid("invalid signal report %q", *p)
		}
	}
	q.StationCallsign = strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	if q.StationCallsign != "" && !callRE.MatchString(q.StationCallsign) {
		return invalid("stationCallsign is not a valid callsign")
	}
	g, ok := NormalizeGrid(q.MyGrid)
	if !ok {
		return invalid("myGrid is not a Maidenhead locator (like JO31 or JO31lm)")
	}
	q.MyGrid = g
	if g, ok := NormalizeGrid(q.Grid); !ok {
		return invalid("grid is not a Maidenhead locator (like JO31 or JO31lm)")
	} else {
		q.Grid = g
	}
	if math.IsNaN(q.FreqMHz) || q.FreqMHz < 0 || q.FreqMHz > 100000 {
		return invalid("freqMHz is out of range")
	}
	q.FreqMHz = math.Round(q.FreqMHz*1e6) / 1e6
	q.Band = strings.ToLower(strings.TrimSpace(q.Band))
	if q.Band == "" {
		q.Band = BandFor(q.FreqMHz)
	} else if !KnownBand(q.Band) {
		return invalid("unknown band %q", q.Band)
	}
	return nil
}

// Range is a half-open time range [From, To); a zero end is open.
type Range struct{ From, To time.Time }

// Filter selects QSOs for the list and the export.
type Filter struct {
	// Q matches the call (contains, case-insensitive).
	Q string
	// Call matches the call exactly (case-insensitive, as stored: upper case; /P and the like are not stripped).
	Call string
	// Mode is a base mode name ("" for all).
	Mode string
	Range
	// Open selects the QSOs in progress (no TimeOff); Ended the finished ones.
	Open, Ended bool
	// SinceExport selects QSOs never exported or changed since their last export.
	SinceExport bool
	// NoBand selects QSOs with no band (QRZ.com drops them); SkipNoBand leaves them out (the export's skipNoBand).
	NoBand, SkipNoBand bool
}

// ParseTime reads a UTC instant: YYYY-MM-DD, YYYY-MM-DDTHH:MM[:SS] or RFC 3339. A bare date has dateOnly true.
func ParseTime(s string) (t time.Time, dateOnly bool, err error) {
	s = strings.TrimSpace(s)
	for _, l := range []string{"2006-01-02", "2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t, l == "2006-01-02", nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), false, nil
	}
	return time.Time{}, false, invalid("invalid time %q (use UTC, like 2026-12-09 or 2026-12-09T14:30)", s)
}

// ParseRange reads from and to (UTC; either may be empty). A bare date as to
// includes that whole day.
func ParseRange(from, to string) (Range, error) {
	var r Range
	if strings.TrimSpace(from) != "" {
		t, _, err := ParseTime(from)
		if err != nil {
			return r, err
		}
		r.From = t
	}
	if strings.TrimSpace(to) != "" {
		t, dateOnly, err := ParseTime(to)
		if err != nil {
			return r, err
		}
		if dateOnly {
			t = t.AddDate(0, 0, 1)
		} else {
			t = t.Add(time.Second) // an inclusive end, to the second
		}
		r.To = t
	}
	if !r.From.IsZero() && !r.To.IsZero() && !r.To.After(r.From) {
		return r, invalid("to is before from")
	}
	return r, nil
}
