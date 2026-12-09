package qsolog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Limits of an ADIF import.
const (
	MaxADIFBytes   = 10 << 20
	MaxADIFRecords = 50000
	// maxTagLen is the longest "<NAME:len:type>" the reader accepts; anything longer is not a tag.
	maxTagLen = 80
)

var (
	// ErrADIFTooLarge: the input is longer than MaxADIFBytes.
	ErrADIFTooLarge = errors.New("ADIF file is larger than 10 MB")
	// ErrADIFTooManyRecords: more than MaxADIFRecords records.
	ErrADIFTooManyRecords = fmt.Errorf("ADIF file has more than %d records", MaxADIFRecords)
	// ErrADIFEmpty: no record in the input.
	ErrADIFEmpty = errors.New("no ADIF records found")
)

// ImportError is a record the import left out, with the reason. Record counts from 1 in file order.
type ImportError struct {
	Record int    `json:"record"`
	Reason string `json:"reason"`
}

// ADIFImport is what ParseADIF read: the valid QSOs (normalized, all finished) and the records it skipped.
type ADIFImport struct {
	// Records is the number of records in the file (QSOs plus Errors).
	Records int
	QSOs    []QSO
	Errors  []ImportError
}

type adifRecord struct {
	fields map[string]string
	bad    string
}

// readADIFRecords splits ADIF text into records of upper-cased field names. Lengths count UTF-8 bytes. Text outside tags is
// ignored, as are unknown fields and tags without a length. header holds the fields before <eoh>.
func readADIFRecords(data []byte) (header map[string]string, recs []adifRecord, err error) {
	cur := map[string]string{}
	bad := ""
	i := 0
	for i < len(data) {
		j := bytes.IndexByte(data[i:], '<')
		if j < 0 {
			break
		}
		i += j
		end := min(len(data), i+1+maxTagLen)
		k := bytes.IndexByte(data[i+1:end], '>')
		if k < 0 {
			i++
			continue
		}
		parts := strings.Split(string(data[i+1:i+1+k]), ":")
		name := strings.ToUpper(strings.TrimSpace(parts[0]))
		if !validFieldName(name) {
			i++ // a stray "<" in text
			continue
		}
		next := i + 1 + k + 1
		switch name {
		case "EOR":
			if len(cur) > 0 || bad != "" {
				if len(recs) >= MaxADIFRecords {
					return nil, nil, ErrADIFTooManyRecords
				}
				recs = append(recs, adifRecord{cur, bad})
			}
			cur, bad, i = map[string]string{}, "", next
			continue
		case "EOH":
			if len(recs) == 0 && header == nil {
				header = cur
			}
			cur, bad, i = map[string]string{}, "", next
			continue
		}
		if len(parts) < 2 {
			i = next
			continue
		}
		n, e := strconv.Atoi(strings.TrimSpace(parts[1]))
		if e != nil || n < 0 {
			if bad == "" {
				bad = "invalid length in <" + name + ">"
			}
			i = next
			continue
		}
		if n > len(data)-next {
			if bad == "" {
				bad = "field " + name + " is cut off (file ends inside it)"
			}
			i = len(data)
			break
		}
		cur[name] = strings.ToValidUTF8(string(data[next:next+n]), "")
		i = next + n
	}
	if len(cur) > 0 || bad != "" {
		if len(recs) >= MaxADIFRecords {
			return nil, nil, ErrADIFTooManyRecords
		}
		if bad == "" {
			bad = "record is not ended by <eor>"
		}
		recs = append(recs, adifRecord{cur, bad})
	}
	return header, recs, nil
}

func validFieldName(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// ParseADIF reads an ADIF (.adi) file: at most MaxADIFBytes bytes and MaxADIFRecords records (else ErrADIFTooLarge or
// ErrADIFTooManyRecords). It never panics on bad input; a record that cannot be a QSO is listed in Errors with the reason.
// See mapADIF for how the fields map.
func ParseADIF(r io.Reader) (*ADIFImport, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxADIFBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxADIFBytes {
		return nil, ErrADIFTooLarge
	}
	header, recs, err := readADIFRecords(data)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, ErrADIFEmpty
	}
	out := &ADIFImport{Records: len(recs)}
	ours := strings.EqualFold(strings.TrimSpace(header["PROGRAMID"]), "nodespot")
	for i, rec := range recs {
		var q QSO
		var err error
		if rec.bad != "" {
			err = errors.New(rec.bad)
		} else {
			q, err = mapADIF(rec.fields, ours)
		}
		if err != nil {
			reason := err.Error()
			if errors.Is(err, ErrInvalid) {
				reason = trimInvalid(err)
			}
			out.Errors = append(out.Errors, ImportError{Record: i + 1, Reason: reason})
			continue
		}
		out.QSOs = append(out.QSOs, q)
	}
	return out, nil
}

func trimInvalid(err error) string {
	return err.Error()[len(ErrInvalid.Error())+2:]
}

// foreignModes maps ADIF MODE and SUBMODE values (upper case) of other programs to a node mode.
var foreignModes = map[string]string{"DMR": "dmr", "MOTOTRBO": "dmr", "C4FM": "ysf", "DSTAR": "dstar", "M17": "m17", "P25": "p25", "NXDN": "nxdn",
	"FM": "fm", "ECHOLINK": "echolink", "ALLSTAR": "allstar"}

// networkPrefixes are the network names Comment() writes (longest first where one is a prefix of another).
var networkPrefixes = func() map[string]string {
	m := map[string]string{}
	for mode, n := range networkNames {
		m[n] = mode
	}
	return m
}()

// ModeFamily is the ADIF side of a node mode ("DIGITALVOICE/DMR"): modes of one family are the same mode for the duplicate check.
func ModeFamily(mode string) string {
	m := ADIFMode(mode)
	return m.Mode + "/" + m.Submode
}

// SameContact says whether a and b are the same contact for the import: the same call, the same start minute, the same mode family,
// and the same band when both have one.
func SameContact(a, b QSO) bool {
	return strings.EqualFold(a.Call, b.Call) && a.TimeOn.Unix()/60 == b.TimeOn.Unix()/60 && ModeFamily(a.Mode) == ModeFamily(b.Mode) &&
		(a.Band == "" || b.Band == "" || a.Band == b.Band)
}

// importMode finds the node mode of a record: APP_NODESPOT_MODE (our export since 1.4.8), else for a file of nodespot the network
// name the COMMENT starts with (1.4.7), else the ADIF MODE and SUBMODE of any program. "" when none fits.
func importMode(f map[string]string, ours bool) string {
	if m := BaseMode(f["APP_NODESPOT_MODE"]); modeBases[m] {
		return m
	}
	mode, sub := strings.ToUpper(strings.TrimSpace(f["MODE"])), strings.ToUpper(strings.TrimSpace(f["SUBMODE"]))
	generic := foreignModes[sub]
	if generic == "" {
		generic = foreignModes[mode]
	}
	if ours {
		c := f["COMMENT"]
		for n, m := range networkPrefixes {
			if (c == n || strings.HasPrefix(c, n+" ")) && generic != "" && ModeFamily(m) == ModeFamily(generic) {
				return m
			}
		}
		if generic == "" && mode == "DIGITALVOICE" && sub == "" { // P25 and NXDN have no submode
			for n, m := range networkPrefixes {
				if (m == "p25" || m == "nxdn") && (c == n || strings.HasPrefix(c, n+" ")) {
					return m
				}
			}
		}
	}
	return generic
}

func adifTimes(f map[string]string) (on time.Time, off time.Time, err error) {
	parse := func(date, tm string) (time.Time, error) {
		d, err := time.ParseInLocation("20060102", date, time.UTC)
		if err != nil {
			return d, fmt.Errorf("invalid date %q", date)
		}
		var h, m, s int
		switch len(tm) {
		case 4:
			h, m = atoi2(tm[0:2]), atoi2(tm[2:4])
		case 6:
			h, m, s = atoi2(tm[0:2]), atoi2(tm[2:4]), atoi2(tm[4:6])
		default:
			return d, fmt.Errorf("invalid time %q", tm)
		}
		if h < 0 || m < 0 || s < 0 || h > 23 || m > 59 || s > 59 {
			return d, fmt.Errorf("invalid time %q", tm)
		}
		return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second), nil
	}
	date, tm := strings.TrimSpace(f["QSO_DATE"]), strings.TrimSpace(f["TIME_ON"])
	if date == "" {
		return on, off, errors.New("QSO_DATE is missing")
	}
	if tm == "" {
		return on, off, errors.New("TIME_ON is missing")
	}
	if on, err = parse(date, tm); err != nil {
		return on, off, err
	}
	off = on
	toff, doff := strings.TrimSpace(f["TIME_OFF"]), strings.TrimSpace(f["QSO_DATE_OFF"])
	switch {
	case toff != "":
		d := doff
		if d == "" {
			d = date
		}
		t, e := parse(d, toff)
		if e != nil {
			break // an unusable end time: the QSO ends when it starts
		}
		if doff == "" && t.Before(on) {
			t = t.AddDate(0, 0, 1) // past midnight
		}
		off = t
	}
	return on, off, nil
}

func atoi2(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// lineText turns line breaks and control characters into spaces, trims, and cuts the text to max characters.
func lineText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return cut(strings.TrimSpace(s), max)
}

func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:max]))
}

// mapADIF turns the fields of one record into a normalized, finished QSO. ours: the file is from nodespot (PROGRAMID in the
// header), so its COMMENT is only the generated line and NOTES is the notes; in a foreign file COMMENT is the notes when NOTES is missing.
// Optional fields that do not fit the log (a grid that is not a locator, a signal report with spaces, ...) are left out; the
// record is skipped only when it has no valid call, no date and time, or no mode the log has.
func mapADIF(f map[string]string, ours bool) (QSO, error) {
	var q QSO
	q.Call = strings.ToUpper(strings.TrimSpace(f["CALL"]))
	if q.Call == "" {
		return q, errors.New("CALL is missing")
	}
	var err error
	var off time.Time
	if q.TimeOn, off, err = adifTimes(f); err != nil {
		return q, err
	}
	q.TimeOff = &off
	_, hasMode := f["APP_NODESPOT_MODE"]
	q.Mode = importMode(f, ours || hasMode)
	if q.Mode == "" {
		m := strings.TrimSpace(f["MODE"])
		if s := strings.TrimSpace(f["SUBMODE"]); s != "" {
			m += "/" + s
		}
		if m == "" {
			return q, errors.New("MODE is missing")
		}
		return q, fmt.Errorf("unsupported mode %s", lineText(m, 32))
	}
	q.TG = lineText(f["APP_NODESPOT_TG"], 32)
	q.Link = lineText(f["APP_NODESPOT_LINK"], 64)
	if id := strings.TrimSpace(f["APP_NODESPOT_DMRID"]); digitsRE.MatchString(id) {
		q.DMRID = id
	}
	if v, e := strconv.ParseFloat(strings.TrimSpace(f["FREQ"]), 64); e == nil && !math.IsNaN(v) && v > 0 && v <= 100000 {
		q.FreqMHz = v
	}
	if b := strings.ToLower(strings.TrimSpace(f["BAND"])); KnownBand(b) {
		q.Band = b
	}
	for dst, src := range map[*string]string{&q.RSTSent: "RST_SENT", &q.RSTRcvd: "RST_RCVD"} {
		if v := strings.TrimSpace(f[src]); rstRE.MatchString(v) {
			*dst = v
		}
	}
	q.Name = lineText(f["NAME"], 64)
	if g, ok := NormalizeGrid(f["GRIDSQUARE"]); ok {
		q.Grid = g
	}
	if g, ok := NormalizeGrid(f["MY_GRIDSQUARE"]); ok {
		q.MyGrid = g
	}
	if c := strings.ToUpper(strings.TrimSpace(f["STATION_CALLSIGN"])); callRE.MatchString(c) {
		q.StationCallsign = c
	}
	notes, hasNotes := f["NOTES"]
	if !hasNotes && !ours && !hasMode {
		notes = f["COMMENT"]
	}
	notes = strings.ReplaceAll(strings.ReplaceAll(notes, "\r\n", "\n"), "\r", "\n")
	notes = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return ' '
		}
		return r
	}, notes)
	q.Notes = cut(strings.TrimSpace(notes), 1000)
	if err := q.Normalize(); err != nil {
		return q, err
	}
	return q, nil
}
