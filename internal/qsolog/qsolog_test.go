package qsolog

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func TestADIFMode(t *testing.T) {
	for _, c := range []struct {
		mode, adif, sub string
		internet        bool
	}{
		{"bm", "DIGITALVOICE", "DMR", true},
		{"tgif", "DIGITALVOICE", "DMR", true},
		{"beacon", "DIGITALVOICE", "DMR", true},
		{"dmr", "DIGITALVOICE", "DMR", true},
		{"dmr:k3x9a2", "DIGITALVOICE", "DMR", true},
		{"ysf", "DIGITALVOICE", "C4FM", true},
		{"dstar", "DIGITALVOICE", "DSTAR", true},
		{"M17", "DIGITALVOICE", "M17", true},
		{"p25", "DIGITALVOICE", "", true},
		{"nxdn", "DIGITALVOICE", "", true},
		{"allstar", "FM", "", true},
		{"echolink", "FM", "", true},
		{"fm", "FM", "", false},
		{"", "FM", "", false},
	} {
		m := ADIFMode(c.mode)
		if m.Mode != c.adif || m.Submode != c.sub || m.Internet != c.internet {
			t.Errorf("%q: got %+v", c.mode, m)
		}
	}
}

func TestBandFor(t *testing.T) {
	for _, c := range []struct {
		mhz  float64
		band string
	}{
		{0, ""}, {1.9, "160m"}, {3.7, "80m"}, {7.1, "40m"}, {14.2, "20m"}, {21.3, "15m"}, {28.4, "10m"}, {50.1, "6m"},
		{144.0, "2m"}, {146.52, "2m"}, {148, "2m"}, {148.1, ""}, {223.5, "1.25m"}, {430.0, "70cm"}, {438.8, "70cm"}, {450, "70cm"}, {450.1, ""},
		{915, "33cm"}, {1296, "23cm"}, {2400, "13cm"}, {100, ""},
	} {
		if got := BandFor(c.mhz); got != c.band {
			t.Errorf("BandFor(%v) = %q, want %q", c.mhz, got, c.band)
		}
	}
	if !KnownBand("70cm") || KnownBand("71cm") {
		t.Error("KnownBand")
	}
}

func TestNormalizeGrid(t *testing.T) {
	for in, want := range map[string]string{"": "", "jo31": "JO31", " jo31LM ": "JO31lm", "FN31pr25": "FN31pr25", "AA00": "AA00"} {
		got, ok := NormalizeGrid(in)
		if !ok || got != want {
			t.Errorf("NormalizeGrid(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"JO3", "ZZ99", "JO31l", "JO31yy", "12AB"} {
		if _, ok := NormalizeGrid(bad); ok {
			t.Errorf("NormalizeGrid(%q) accepted", bad)
		}
	}
}

var t0 = time.Date(2026, 12, 9, 14, 3, 21, 0, time.UTC)

func TestNormalize(t *testing.T) {
	ok := QSO{Call: " n0call ", TimeOn: t0.In(time.FixedZone("x", 3600)), Mode: "DMR:abc", MyGrid: "jo31lm", Grid: "aa00AA", FreqMHz: 438.8}
	if err := ok.Normalize(); err != nil {
		t.Fatal(err)
	}
	if ok.Call != "N0CALL" || ok.TimeOn != t0 || ok.TimeOn.Location() != time.UTC || ok.Mode != "dmr" || ok.MyGrid != "JO31lm" || ok.Grid != "AA00aa" || ok.Band != "70cm" {
		t.Fatalf("%+v", ok)
	}
	off := t0.Add(-time.Second)
	if q := (QSO{TimeOn: t0, Mode: "bm"}); q.Normalize() != nil {
		t.Error("an open QSO may have no call")
	}
	for name, q := range map[string]QSO{
		"no call ended":  {TimeOn: t0, TimeOff: &t0, Mode: "bm"},
		"bad call":       {Call: "N0 CALL", TimeOn: t0, Mode: "bm"},
		"no time":        {Call: "N0CALL", Mode: "bm"},
		"off before":     {Call: "N0CALL", TimeOn: t0, TimeOff: &off, Mode: "bm"},
		"bad mode":       {Call: "N0CALL", TimeOn: t0, Mode: "morse"},
		"bad grid":       {Call: "N0CALL", TimeOn: t0, Mode: "bm", MyGrid: "XX"},
		"bad other grid": {Call: "N0CALL", TimeOn: t0, Mode: "bm", Grid: "ZZ99"},
		"bad dmr id":     {Call: "N0CALL", TimeOn: t0, Mode: "bm", DMRID: "12a"},
		"bad rst":        {Call: "N0CALL", TimeOn: t0, Mode: "bm", RSTSent: "5 9"},
		"bad band":       {Call: "N0CALL", TimeOn: t0, Mode: "bm", Band: "5cm"},
		"control char":   {Call: "N0CALL", TimeOn: t0, Mode: "bm", Name: "a\nb"},
		"long notes":     {Call: "N0CALL", TimeOn: t0, Mode: "bm", Notes: strings.Repeat("x", 1001)},
		"neg freq":       {Call: "N0CALL", TimeOn: t0, Mode: "bm", FreqMHz: -1},
	} {
		if err := q.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestParseRange(t *testing.T) {
	r, err := ParseRange("2026-12-01", "2026-12-09")
	if err != nil || !r.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !r.To.Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = ParseRange("2026-12-01T10:00", "2026-12-01T11:30:15")
	if err != nil || !r.To.Equal(time.Date(2026, 12, 1, 11, 30, 16, 0, time.UTC)) {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = ParseRange("", ""); err != nil || !r.From.IsZero() || !r.To.IsZero() {
		t.Fatal("open range")
	}
	for _, bad := range [][2]string{{"x", ""}, {"", "12/09/2026"}, {"2026-12-09", "2026-12-01"}} {
		if _, err := ParseRange(bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func sample() []QSO {
	off := t0.Add(95 * time.Second)
	return []QSO{
		{Call: "K1ABC", TimeOn: t0, TimeOff: &off, Mode: "bm", TG: "91", DMRID: "3100001", FreqMHz: 438.8, Band: "70cm", RSTSent: "59", RSTRcvd: "57",
			Name: "Pat", Grid: "AA00aa", Notes: "Nice chat\nsecond line <73>", StationCallsign: "N0CALL", MyGrid: "JO31lm"},
		{Call: "N0DEMO", TimeOn: t0.Add(time.Hour), Mode: "p25", Link: "10100", Name: "Zoë", StationCallsign: "N0CALL", Notes: "heard on P25"},
		{Call: "N1CALL", TimeOn: t0.Add(2 * time.Hour), Mode: "allstar", Link: "1999", FreqMHz: 146.52, Notes: "=1+1"},
		{Call: "N2CALL", TimeOn: t0.Add(3 * time.Hour), Mode: "fm"},
	}
}

func TestWriteADIFGolden(t *testing.T) {
	var b bytes.Buffer
	if err := WriteADIF(&b, sample(), ADIFOptions{Version: "1.4.7", Created: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	const golden = "testdata/export.adi"
	if *update {
		if err := os.WriteFile(golden, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		t.Fatalf("ADIF differs from %s (run go test ./internal/qsolog -update):\n%s", golden, b.String())
	}
}

func TestADIFFieldLengths(t *testing.T) {
	// The length counts UTF-8 bytes: "Zoë" is 4.
	r := Record(QSO{Call: "N0DEMO", TimeOn: t0, Mode: "bm", Name: "Zoë"})
	if !strings.Contains(r, "<NAME:4>Zoë") {
		t.Fatal(r)
	}
	// A single-line field never holds a line break; NOTES keeps them as CR LF.
	r = Record(QSO{Call: "N0DEMO", TimeOn: t0, Mode: "bm", Name: "a\nb", Notes: "x\ny"})
	if !strings.Contains(r, "<NAME:3>a b") || !strings.Contains(r, "<COMMENT:18>BrandMeister - x y") || !strings.Contains(r, "<NOTES:4>x\r\ny") {
		t.Fatal(r)
	}
	if !strings.HasSuffix(r, " <eor>") {
		t.Fatal(r)
	}
}

func TestWriteCSV(t *testing.T) {
	var b bytes.Buffer
	if err := WriteCSV(&b, sample()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	if len(lines) != 6 { // header, 4 rows, one row spans two lines (quoted newline)
		t.Fatalf("%d lines:\n%s", len(lines), b.String())
	}
	if !strings.HasPrefix(lines[1], "2026-12-09,14:03:21,2026-12-09,14:04:56,K1ABC,DIGITALVOICE,DMR,bm,70cm,438.8,91,,3100001,59,57,Pat,") {
		t.Error(lines[1])
	}
	if !strings.HasSuffix(lines[0], ",my_gridsquare,gridsquare,comment") || !strings.Contains(b.String(), ",JO31lm,AA00aa,BrandMeister TG 91 - Nice chat") {
		t.Error("gridsquare column missing")
	}
	if !strings.Contains(b.String(), "'=1+1") {
		t.Error("a formula-like note is not defused")
	}
}

// The same cases are in web/src/lib/qso.test.ts (qsoComment): keep both in step.
func TestComment(t *testing.T) {
	for _, c := range []struct {
		name string
		q    QSO
		want string
	}{
		{"bm", QSO{Mode: "bm", TG: "91"}, "BrandMeister TG 91"},
		{"tgif notes", QSO{Mode: "tgif", TG: "31665", Notes: "nice\nsignal"}, "TGIF TG 31665 - nice signal"},
		{"dmr connection", QSO{Mode: "dmr:k3x9a2", TG: "9"}, "DMR+ TG 9"},
		{"beacon", QSO{Mode: "beacon", TG: "38306"}, "Beacon TG 38306"},
		{"ysf", QSO{Mode: "ysf", Link: "YSF-TEST"}, "YSF YSF-TEST"},
		{"p25", QSO{Mode: "p25", Link: "10200", Notes: "nice signal"}, "P25 TG 10200 - nice signal"},
		{"nxdn", QSO{Mode: "nxdn", TG: "65000"}, "NXDN TG 65000"},
		{"m17", QSO{Mode: "m17", Link: "M17-XXX C"}, "M17 M17-XXX C"},
		{"dstar", QSO{Mode: "dstar", Link: "REF001 C"}, "D-STAR REF001 C"},
		{"allstar", QSO{Mode: "allstar", Link: "52879 (*FIRESIDE*)"}, "AllStar 52879 (*FIRESIDE*)"},
		{"echolink", QSO{Mode: "echolink", Link: "123456"}, "EchoLink 123456"},
		{"no where", QSO{Mode: "ysf", Notes: "hi"}, "YSF - hi"},
		{"network only", QSO{Mode: "ysf"}, "YSF"},
		{"rf only keeps the notes", QSO{Mode: "fm", Link: "x", Notes: "simplex"}, "simplex"},
		{"parrot", QSO{Mode: "echotest"}, ""},
	} {
		if got := Comment(c.q); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
