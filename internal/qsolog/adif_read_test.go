package qsolog

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, s string) *ADIFImport {
	t.Helper()
	r, err := ParseADIF(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Every mode survives WriteADIF then ParseADIF.
func TestADIFRoundTrip(t *testing.T) {
	var qs []QSO
	for i, m := range []string{"allstar", "echolink", "bm", "dmr", "tgif", "beacon", "ysf", "p25", "nxdn", "m17", "dstar", "fm", "rf", "echotest"} {
		on := t0.Add(time.Duration(i) * time.Hour)
		off := on.Add(95 * time.Second)
		q := QSO{Call: "K1ABC", TimeOn: on, TimeOff: &off, Mode: m, TG: "91", Link: "L-" + m, DMRID: "3100001", FreqMHz: 438.8, RSTSent: "59", RSTRcvd: "57",
			Name: "Zoë <x>", Grid: "AA00aa", Notes: "line one\nline two <73>", StationCallsign: "N0CALL", MyGrid: "JO31lm"}
		if err := q.Normalize(); err != nil {
			t.Fatal(err)
		}
		qs = append(qs, q)
	}
	var b bytes.Buffer
	if err := WriteADIF(&b, qs, ADIFOptions{Version: "1.4.8", Created: t0}); err != nil {
		t.Fatal(err)
	}
	got := parse(t, b.String())
	if len(got.Errors) != 0 || !reflect.DeepEqual(got.QSOs, qs) {
		t.Fatalf("errors %v\n got %+v\nwant %+v", got.Errors, got.QSOs, qs)
	}
}

func TestADIFGoldenImport(t *testing.T) {
	f, err := os.Open("testdata/export.adi")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := ParseADIF(f)
	if err != nil || len(got.Errors) != 0 || len(got.QSOs) != 4 {
		t.Fatalf("%v %+v", err, got)
	}
	for i, q := range sample() {
		if q.Mode != got.QSOs[i].Mode || q.Call != got.QSOs[i].Call || !q.TimeOn.Equal(got.QSOs[i].TimeOn) {
			t.Errorf("%d: %+v", i, got.QSOs[i])
		}
		if got.QSOs[i].TimeOff == nil {
			t.Errorf("%d: no end", i)
		}
	}
}

// An export of 1.4.7 has no APP_NODESPOT_MODE: the network name of COMMENT gives the mode back.
func TestADIFImportOldExport(t *testing.T) {
	const s = "x\n<ADIF_VER:5>3.1.5\n<PROGRAMID:8>nodespot\n<eoh>\n" +
		"<CALL:5>K1ABC <QSO_DATE:8>20261209 <TIME_ON:6>140321 <MODE:12>DIGITALVOICE <SUBMODE:3>DMR <COMMENT:18>BrandMeister TG 91 <APP_NODESPOT_TG:2>91 <eor>\n" +
		"<CALL:5>K2ABC <QSO_DATE:8>20261209 <TIME_ON:6>140421 <MODE:12>DIGITALVOICE <COMMENT:25>NXDN TG 65000 - hello hi <NOTES:8>hello hi <eor>\n" +
		"<CALL:5>K3ABC <QSO_DATE:8>20261209 <TIME_ON:6>140521 <MODE:2>FM <COMMENT:11>AllStar 1999 <eor>\n"
	r := parse(t, s)
	if len(r.Errors) != 0 || r.QSOs[0].Mode != "bm" || r.QSOs[0].Notes != "" || r.QSOs[1].Mode != "nxdn" || r.QSOs[1].Notes != "hello hi" || r.QSOs[2].Mode != "allstar" {
		t.Fatalf("%+v %v", r.QSOs, r.Errors)
	}
}

func TestADIFImportForeign(t *testing.T) {
	// Lowercase tags, a header with text, HHMM times, no TIME_OFF, unknown fields, a multibyte name (length in bytes), COMMENT as notes.
	s := "Exported by SomeLog\r\n<adif_ver:5>3.1.4\r\n<programid:7>SomeLog\r\n<eoh>\r\n\r\n" +
		"<call:6>dl1abc <qso_date:8>20261208\n<time_on:4>2358 <mode:12>DIGITALVOICE\n<submode:4>C4FM <band:4>70CM <freq:7:N>438.800\n" +
		"<name:7>Jürgen <comment:8>good <&> <app_x_foo:3>bar <gridsquare:4>jo31 <eor>\r\n" +
		"<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:6>235900 <TIME_OFF:4>0004 <MODE:2>FM <RST_SENT:3>5 9 <GRIDSQUARE:2>ZZ <eor>"
	r := parse(t, s)
	if len(r.Errors) != 0 || len(r.QSOs) != 2 {
		t.Fatalf("%+v", r)
	}
	a, b := r.QSOs[0], r.QSOs[1]
	on := time.Date(2026, 12, 8, 23, 58, 0, 0, time.UTC)
	if a.Call != "DL1ABC" || !a.TimeOn.Equal(on) || !a.TimeOff.Equal(on) || a.Mode != "ysf" || a.Band != "70cm" || a.FreqMHz != 438.8 || a.Name != "Jürgen" || a.Notes != "good <&>" || a.Grid != "JO31" {
		t.Errorf("%+v", a)
	}
	if !b.TimeOff.Equal(time.Date(2026, 12, 9, 0, 4, 0, 0, time.UTC)) || b.Mode != "fm" || b.RSTSent != "" || b.Grid != "" {
		t.Errorf("%+v %v", b, b.TimeOff)
	}
}

func TestADIFImportTimeOffDate(t *testing.T) {
	r := parse(t, "<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:6>235900 <QSO_DATE_OFF:8>20261209 <TIME_OFF:6>000130 <MODE:2>FM <eor>"+
		"<CALL:3>N1X <QSO_DATE:8>20261208 <TIME_ON:6>235900 <QSO_DATE_OFF:8>20261208 <MODE:2>FM <eor>")
	if len(r.Errors) != 0 || !r.QSOs[0].TimeOff.Equal(time.Date(2026, 12, 9, 0, 1, 30, 0, time.UTC)) || !r.QSOs[1].TimeOff.Equal(r.QSOs[1].TimeOn) {
		t.Fatalf("%+v %v", r.QSOs, r.Errors)
	}
}

func TestADIFImportSkips(t *testing.T) {
	ok := "<QSO_DATE:8>20261208 <TIME_ON:4>1200 <MODE:2>FM "
	s := "<TIME_ON:4>1200 <eor>" + // no call
		"<CALL:3>N0X <QSO_DATE:8>20261308 <TIME_ON:4>1200 <MODE:2>FM <eor>" + // bad date
		"<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:4>2560 <MODE:2>FM <eor>" + // bad time
		"<CALL:3>N0X <QSO_DATE:8>20261208 <MODE:2>FM <eor>" + // no time
		"<CALL:3>N0X " + ok[:0] + "<QSO_DATE:8>20261208 <TIME_ON:4>1200 <MODE:3>SSB <eor>" + // unsupported
		"<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:4>1200 <eor>" + // no mode
		"<CALL:4>N 0X <QSO_DATE:8>20261208 <TIME_ON:4>1200 <MODE:2>FM <eor>" + // bad call
		"<CALL:x>N0X <eor>" + // bad length
		"<CALL:3>N0X " + ok + "<eor>" // good
	r := parse(t, s)
	if len(r.QSOs) != 1 || len(r.Errors) != 8 || r.Records != 9 {
		t.Fatalf("%+v", r)
	}
	for i, e := range r.Errors {
		if e.Record != i+1 || e.Reason == "" {
			t.Errorf("%+v", e)
		}
	}
	if r.Errors[4].Reason != `unsupported mode SSB` {
		t.Error(r.Errors[4].Reason)
	}
}

func TestADIFMalformed(t *testing.T) {
	for name, s := range map[string]string{
		"empty":        "",
		"text only":    "hello world",
		"stray lt":     "a < b > c <<<<>>>> <:> <> <:5>",
		"cut field":    "<CALL:99>N0X",
		"huge length":  "<CALL:99999999999999999999>N0X <eor>",
		"negative":     "<CALL:-5>N0X <eor>",
		"no gt":        "<CALL:3",
		"long tag":     "<" + strings.Repeat("A", 500) + ":3>abc <eor>",
		"only eor":     "<eor><eor><EOR>",
		"only header":  "<ADIF_VER:5>3.1.5 <eoh>",
		"binary":       "\x00\xff\xfe<CALL:2>\xff\xfe <eor>",
		"unterminated": "<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:4>1200 <MODE:2>FM",
		"nested":       "<CALL:10><CALL:3>N0X <eor>",
		"type only":    "<CALL:3:S:X:Y>N0X <eor>",
	} {
		r, err := ParseADIF(strings.NewReader(s)) // must not panic
		if err == nil && r.Records != len(r.QSOs)+len(r.Errors) {
			t.Errorf("%s: %+v", name, r)
		}
		if err != nil && !errors.Is(err, ErrADIFEmpty) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Invalid UTF-8 in a value is dropped, not stored.
	r := parse(t, "<CALL:3>N0X <QSO_DATE:8>20261208 <TIME_ON:4>1200 <MODE:2>FM <NAME:3>a\xffb <eor>")
	if len(r.QSOs) != 1 || r.QSOs[0].Name != "ab" {
		t.Fatalf("%+v", r)
	}
}

func TestADIFLimits(t *testing.T) {
	if _, err := ParseADIF(strings.NewReader(strings.Repeat(" ", MaxADIFBytes+1))); !errors.Is(err, ErrADIFTooLarge) {
		t.Error(err)
	}
	if _, err := ParseADIF(strings.NewReader(strings.Repeat("<CALL:3>N0X <eor>", MaxADIFRecords+1))); !errors.Is(err, ErrADIFTooManyRecords) {
		t.Error(err)
	}
	if r, err := ParseADIF(strings.NewReader(strings.Repeat("<CALL:3>N0X <eor>", MaxADIFRecords))); err != nil || r.Records != MaxADIFRecords {
		t.Error(err)
	}
}

func TestSameContact(t *testing.T) {
	a := QSO{Call: "K1ABC", TimeOn: t0, Mode: "bm", Band: "70cm"}
	same := a
	same.TimeOn = t0.Add(30 * time.Second)
	same.Mode, same.Band = "tgif", ""
	if !SameContact(a, same) {
		t.Error("same minute, same family, band unknown")
	}
	for name, f := range map[string]func(*QSO){
		"minute": func(q *QSO) { q.TimeOn = t0.Add(time.Minute) }, "call": func(q *QSO) { q.Call = "K1ABD" },
		"family": func(q *QSO) { q.Mode = "ysf" }, "band": func(q *QSO) { q.Band = "2m" },
	} {
		b := a
		f(&b)
		if SameContact(a, b) {
			t.Errorf("%s", name)
		}
	}
}
