package qsolog

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Mapping is a node mode in ADIF terms.
type Mapping struct {
	Mode    string // ADIF MODE
	Submode string // ADIF SUBMODE, "" for none
	// Internet: the contact ran over the Internet (PROP_MODE=INTERNET).
	Internet bool
}

// ADIFMode maps a node mode name to ADIF. An unknown mode is plain FM.
func ADIFMode(mode string) Mapping {
	switch BaseMode(mode) {
	case "bm", "dmr", "tgif", "beacon":
		return Mapping{Mode: "DIGITALVOICE", Submode: "DMR", Internet: true}
	case "ysf":
		return Mapping{Mode: "DIGITALVOICE", Submode: "C4FM", Internet: true}
	case "dstar":
		return Mapping{Mode: "DIGITALVOICE", Submode: "DSTAR", Internet: true}
	case "m17":
		return Mapping{Mode: "DIGITALVOICE", Submode: "M17", Internet: true}
	case "p25", "nxdn":
		return Mapping{Mode: "DIGITALVOICE", Internet: true}
	case "allstar", "echolink":
		return Mapping{Mode: "FM", Internet: true}
	}
	return Mapping{Mode: "FM"}
}

// networkNames are the names of the networks as the web UI shows them.
var networkNames = map[string]string{"allstar": "AllStar", "echolink": "EchoLink", "bm": "BrandMeister", "tgif": "TGIF", "dmr": "DMR+", "beacon": "Beacon",
	"ysf": "YSF", "p25": "P25", "nxdn": "NXDN", "m17": "M17", "dstar": "D-STAR"}

// tgModes carry a talkgroup (the others a reflector, room or node, the link).
var tgModes = map[string]bool{"bm": true, "tgif": true, "dmr": true, "beacon": true, "p25": true, "nxdn": true}

// Comment is the one-line text of ADIF COMMENT and the CSV comment column, built from how the QSO went: the network and where
// ("BrandMeister TG 91", "YSF YSF-TEST", "AllStar 52879 (*FIRESIDE*)"), then " - " and the user's notes. A mode with no network name
// (RF only, the parrot) gives just the notes. The web UI shows the same text as it is typed: qsoComment() in web/src/lib/qso.ts must match
// this function (both are tested with the same cases).
func Comment(q QSO) string {
	mode := BaseMode(q.Mode)
	where := oneLine(q.TG)
	if where == "" {
		where = oneLine(q.Link)
	}
	if where != "" && tgModes[mode] {
		where = "TG " + where
	}
	net := strings.TrimSpace(networkNames[mode] + " " + where)
	if networkNames[mode] == "" {
		net = ""
	}
	notes := oneLine(q.Notes)
	switch {
	case net == "":
		return notes
	case notes == "":
		return net
	}
	return net + " - " + notes
}

type band struct {
	name   string
	lo, hi float64 // MHz
}

// bands is the ADIF band table (lower and upper edge in MHz, both inclusive).
var bands = []band{
	{"2190m", 0.1357, 0.1378}, {"630m", 0.472, 0.479}, {"560m", 0.501, 0.504},
	{"160m", 1.8, 2.0}, {"80m", 3.5, 4.0}, {"60m", 5.06, 5.45}, {"40m", 7.0, 7.3},
	{"30m", 10.1, 10.15}, {"20m", 14.0, 14.35}, {"17m", 18.068, 18.168}, {"15m", 21.0, 21.45},
	{"12m", 24.89, 24.99}, {"10m", 28.0, 29.7}, {"8m", 40, 45}, {"6m", 50, 54},
	{"5m", 54.000001, 69.9}, {"4m", 70, 71}, {"2m", 144, 148}, {"1.25m", 222, 225},
	{"70cm", 420, 450}, {"33cm", 902, 928}, {"23cm", 1240, 1300}, {"13cm", 2300, 2450},
	{"9cm", 3300, 3500}, {"6cm", 5650, 5925}, {"3cm", 10000, 10500},
}

// BandFor returns the ADIF band of a frequency in MHz, "" when there is none (or f is 0).
func BandFor(mhz float64) string {
	if mhz <= 0 {
		return ""
	}
	for _, b := range bands {
		if mhz >= b.lo && mhz <= b.hi {
			return b.name
		}
	}
	return ""
}

// KnownBand says whether name is a band of the table.
func KnownBand(name string) bool {
	for _, b := range bands {
		if b.name == name {
			return true
		}
	}
	return false
}

// ADIFOptions are the header values of an export.
type ADIFOptions struct {
	// Version is the nodespot version for PROGRAMVERSION.
	Version string
	// Created is the CREATED_TIMESTAMP (UTC).
	Created time.Time
}

// oneLine turns every line break and control character into a space and trims the result.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// multiLine writes line breaks as CR LF, the ADIF way.
func multiLine(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// field is one ADIF data specifier; its length counts bytes (UTF-8), so a value may hold < and > too.
func field(name, value string) string {
	return "<" + name + ":" + strconv.Itoa(len(value)) + ">" + value
}

// fmtFreq writes MHz with up to six decimals and no trailing zeros.
func fmtFreq(f float64) string {
	s := strconv.FormatFloat(f, 'f', 6, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// Record returns the ADIF record of q (without the line break after <eor>).
func Record(q QSO) string {
	var f []string
	add := func(name, v string) {
		if v != "" {
			f = append(f, field(name, v))
		}
	}
	m := ADIFMode(q.Mode)
	on := q.TimeOn.UTC()
	add("CALL", oneLine(q.Call))
	add("QSO_DATE", on.Format("20060102"))
	add("TIME_ON", on.Format("150405"))
	if q.TimeOff != nil {
		off := q.TimeOff.UTC()
		add("QSO_DATE_OFF", off.Format("20060102"))
		add("TIME_OFF", off.Format("150405"))
	}
	band := q.Band
	if band == "" {
		band = BandFor(q.FreqMHz)
	}
	add("BAND", band)
	if q.FreqMHz > 0 {
		add("FREQ", fmtFreq(q.FreqMHz))
	}
	add("MODE", m.Mode)
	add("SUBMODE", m.Submode)
	add("RST_SENT", oneLine(q.RSTSent))
	add("RST_RCVD", oneLine(q.RSTRcvd))
	add("NAME", oneLine(q.Name))
	add("GRIDSQUARE", oneLine(q.Grid))
	add("COMMENT", Comment(q))
	if strings.TrimSpace(q.Notes) != "" {
		add("NOTES", multiLine(strings.TrimSpace(q.Notes)))
	}
	add("STATION_CALLSIGN", oneLine(q.StationCallsign))
	add("MY_GRIDSQUARE", oneLine(q.MyGrid))
	if m.Internet {
		add("PROP_MODE", "INTERNET")
	}
	add("APP_NODESPOT_MODE", BaseMode(q.Mode)) // the exact node mode, which MODE and SUBMODE cannot tell (bm, tgif, dmr, beacon are all DMR); the import reads it back
	add("APP_NODESPOT_TG", oneLine(q.TG))
	add("APP_NODESPOT_LINK", oneLine(q.Link))
	add("APP_NODESPOT_DMRID", oneLine(q.DMRID))
	return strings.Join(f, " ") + " <eor>"
}

// WriteADIF writes qs as an ADIF 3.1 .adi file: a header, then one record per line.
func WriteADIF(w io.Writer, qs []QSO, o ADIFOptions) error {
	bw := bufio.NewWriter(w)
	created := o.Created.UTC().Format("20060102 150405")
	fmt.Fprint(bw, "nodespot QSO log export\n")
	fmt.Fprintf(bw, "%s\n%s\n", field("ADIF_VER", "3.1.5"), field("PROGRAMID", "nodespot"))
	if o.Version != "" {
		fmt.Fprintf(bw, "%s\n", field("PROGRAMVERSION", o.Version))
	}
	fmt.Fprintf(bw, "%s\n<eoh>\n\n", field("CREATED_TIMESTAMP", created))
	for _, q := range qs {
		fmt.Fprintf(bw, "%s\n", Record(q))
	}
	return bw.Flush()
}

// CSVHeader is the first row of a CSV export.
var CSVHeader = []string{"date_utc", "time_on_utc", "date_off_utc", "time_off_utc", "call", "mode", "submode", "node_mode", "band", "freq_mhz",
	"tg", "link", "dmr_id", "rst_sent", "rst_rcvd", "name", "notes", "station_callsign", "my_gridsquare", "gridsquare", "comment"}

// csvText guards a text cell against being read as a spreadsheet formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteCSV writes qs as CSV (UTF-8, a header row, times in UTC).
func WriteCSV(w io.Writer, qs []QSO) error {
	cw := csv.NewWriter(w)
	_ = cw.Write(CSVHeader)
	for _, q := range qs {
		m := ADIFMode(q.Mode)
		dOff, tOff := "", ""
		if q.TimeOff != nil {
			dOff, tOff = q.TimeOff.UTC().Format("2006-01-02"), q.TimeOff.UTC().Format("15:04:05")
		}
		freq := ""
		if q.FreqMHz > 0 {
			freq = fmtFreq(q.FreqMHz)
		}
		band := q.Band
		if band == "" {
			band = BandFor(q.FreqMHz)
		}
		_ = cw.Write([]string{q.TimeOn.UTC().Format("2006-01-02"), q.TimeOn.UTC().Format("15:04:05"), dOff, tOff,
			csvText(q.Call), m.Mode, m.Submode, q.Mode, band, freq, csvText(q.TG), csvText(q.Link), q.DMRID, csvText(q.RSTSent), csvText(q.RSTRcvd),
			csvText(q.Name), csvText(q.Notes), csvText(q.StationCallsign), q.MyGrid, q.Grid, csvText(Comment(q))})
	}
	cw.Flush()
	return cw.Error()
}
