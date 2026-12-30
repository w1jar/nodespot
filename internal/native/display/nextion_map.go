package display

import (
	"fmt"
	"regexp"
	"strings"
)

// The Nextion map: which page each mode's calls go to and which text boxes
// get the caller, the destination, the name and the mode's title. Layouts
// differ in their pages (one has M17, ASL and ECL pages, the MMDVMHost
// layouts do not), so the owner can change each mode's row. A row is taken
// whole; an empty box name means the page has no box for that field.

// Mode keys of the Nextion map.
const (
	NxDStar    = "dstar"
	NxDMR      = "dmr"
	NxYSF      = "ysf"
	NxP25      = "p25"
	NxNXDN     = "nxdn"
	NxM17      = "m17"
	NxAllStar  = "allstar"
	NxEchoLink = "echolink"
	// NxOther is any other mode (the echo test, a call heard with no mode).
	NxOther = "other"
)

// NextionMapModes are the keys of the Nextion map, in the order shown.
var NextionMapModes = []string{NxDStar, NxDMR, NxYSF, NxP25, NxNXDN, NxM17, NxAllStar, NxEchoLink, NxOther}

// NextionPage is where one mode's calls go on a Nextion screen: the page,
// and the box for each field of the call. An empty box name means the page
// has no box for that field.
type NextionPage struct {
	// Page is the layout's page name, such as YSF.
	Page string `json:"page"`
	// Caller is the box for the caller's line, "R N0CALL" (DMR's on TS2:
	// "2 R N0CALL").
	Caller string `json:"caller"`
	// Callsign is the box for the caller's bare callsign.
	Callsign string `json:"callsign,omitempty"`
	// Name is the box for the caller's name, and First for the first name
	// (DMR's on TS2).
	Name  string `json:"name,omitempty"`
	First string `json:"first,omitempty"`
	// Place is the box for the caller's address on one line, "City, ST".
	Place string `json:"place,omitempty"`
	// City, State, Country and CountryCode (ISO alpha-3, such as USA) are
	// the address apart. With no city, state or country known, the city box
	// gets the address as the network sent it (when there is no Place box).
	City        string `json:"city,omitempty"`
	State       string `json:"state,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	// Dest is the box for the destination: the talk group (DMR's on TS2),
	// the node, the reflector. TGName is the box for its name: the owner's
	// favorite's, or the talkgroup or host lists'.
	Dest   string `json:"dest,omitempty"`
	TGName string `json:"tgName,omitempty"`
	// Mode is the box for the mode's name ("EchoLink" on a shared page).
	Mode string `json:"mode,omitempty"`
	// Alias is the box for the talker alias, "R N0CALL Pat": DMR's on TS2,
	// and any other mode's page that has one (none by default).
	Alias string `json:"alias,omitempty"`
	// The fields ending in 1 are DMR's boxes for TS1. With no Caller1 a TS1
	// call takes the TS2 boxes. With it, a TS1 call has only the TS1 boxes
	// for the first name, destination and alias; any other TS1 field left
	// empty shares the TS2 box (rows saved before those fields existed have
	// one set of boxes for both slots). See slot.
	Caller1      string `json:"caller1,omitempty"`
	Callsign1    string `json:"callsign1,omitempty"`
	Name1        string `json:"name1,omitempty"`
	First1       string `json:"first1,omitempty"`
	Place1       string `json:"place1,omitempty"`
	City1        string `json:"city1,omitempty"`
	State1       string `json:"state1,omitempty"`
	Country1     string `json:"country1,omitempty"`
	CountryCode1 string `json:"countryCode1,omitempty"`
	Dest1        string `json:"dest1,omitempty"`
	TGName1      string `json:"tgName1,omitempty"`
	Alias1       string `json:"alias1,omitempty"`
}

// slot is the row with the boxes a call on timeslot n takes in the fields
// without a number.
func (p NextionPage) slot(n int) NextionPage {
	if n != 1 {
		return p
	}
	p.Caller, p.First, p.Dest, p.Alias = p.Caller1, p.First1, p.Dest1, p.Alias1
	for _, f := range []struct {
		box *string
		ts1 string
	}{
		{&p.Callsign, p.Callsign1}, {&p.Name, p.Name1}, {&p.Place, p.Place1}, {&p.City, p.City1}, {&p.State, p.State1},
		{&p.Country, p.Country1}, {&p.CountryCode, p.CountryCode1}, {&p.TGName, p.TGName1},
	} {
		if f.ts1 != "" {
			*f.box = f.ts1
		}
	}
	return p
}

// DefaultNextionPages is the map of the MMDVMHost layouts, and the M17, ASL
// and ECL pages of the layouts that have them: t0 the caller, t1 the
// destination. The L2 and L3 layouts have more boxes: see
// DefaultNextionPagesFor.
var DefaultNextionPages = map[string]NextionPage{
	NxDStar:    {Page: "DStar", Caller: "t0"},
	NxDMR:      {Page: "DMR", Caller: "t2", Dest: "t3", Caller1: "t0", Dest1: "t1"},
	NxYSF:      {Page: "YSF", Caller: "t0"},
	NxP25:      {Page: "P25", Caller: "t0", Dest: "t1"},
	NxNXDN:     {Page: "NXDN", Caller: "t0", Dest: "t1"},
	NxM17:      {Page: "M17", Caller: "t0", Dest: "t1"},
	NxAllStar:  {Page: "ASL", Caller: "t0", Dest: "t1"},
	NxEchoLink: {Page: "ECL", Caller: "t0", Dest: "t1"},
	NxOther:    {Page: "YSF", Caller: "t0", Mode: "t1"},
}

// DefaultNextionPagesFor is the default map of layout. The L2 layout has
// DMR boxes for the talker alias (t9, t8 on TS1); the L3 layouts also have
// DMR boxes for the caller's details, on TS2 and TS1: first name t14 and t19,
// city t15 and t20, state t16 and t21, country t17 and t22, the country's
// code t202 and t200, the talk group's name t11 and t10; the callsign has t13
// for both. They have NXDN boxes for the callsign (t18) and name (t19).
// N5NZZ's layout has the L3 boxes but no callsign box (the caller lines, t2
// and t0, show it); its D-Star,
// YSF, P25, NXDN and M17 pages all have the same boxes: t0 the caller, t1
// the destination, t2 the first name, t3 city, t4 state, t5 country.
func DefaultNextionPagesFor(layout string) map[string]NextionPage {
	out := make(map[string]NextionPage, len(DefaultNextionPages))
	for k, p := range DefaultNextionPages {
		out[k] = p
	}
	if layout != LayoutL2 && !IsL3(layout) {
		return out
	}
	dmr := out[NxDMR]
	dmr.Alias, dmr.Alias1 = "t9", "t8"
	if IsL3(layout) {
		dmr.Callsign, dmr.First, dmr.First1 = "t13", "t14", "t19"
		dmr.City, dmr.State, dmr.Country, dmr.CountryCode, dmr.TGName = "t15", "t16", "t17", "t202", "t11"
		dmr.City1, dmr.State1, dmr.Country1, dmr.CountryCode1, dmr.TGName1 = "t20", "t21", "t22", "t200", "t10"
		nxdn := out[NxNXDN]
		nxdn.Callsign, nxdn.Name = "t18", "t19"
		out[NxNXDN] = nxdn
	}
	if layout == LayoutN5NZZ {
		dmr.Callsign = ""
		for _, k := range []string{NxDStar, NxYSF, NxP25, NxNXDN, NxM17} {
			out[k] = NextionPage{Page: out[k].Page, Caller: "t0", Dest: "t1", First: "t2", City: "t3", State: "t4", Country: "t5"}
		}
	}
	out[NxDMR] = dmr
	return out
}

// nxField is one field of a row: its key in the settings, its name in
// messages and its box.
type nxField struct{ key, what, box string }

// ts1 tells whether the field is one of DMR's TS1 boxes.
func (f nxField) ts1() bool { return strings.HasSuffix(f.key, "1") }

// fields are the row's fields, caller first. Only DMR has the TS1
// fields.
func (p NextionPage) fields() []nxField {
	return []nxField{
		{"caller", "caller", p.Caller}, {"callsign", "callsign", p.Callsign}, {"name", "name", p.Name},
		{"first", "first name", p.First}, {"place", "address", p.Place}, {"city", "city", p.City},
		{"state", "state", p.State}, {"country", "country", p.Country}, {"countryCode", "country code", p.CountryCode},
		{"dest", "destination", p.Dest}, {"tgName", "talk group name", p.TGName}, {"mode", "mode name", p.Mode},
		{"alias", "talker alias", p.Alias}, {"caller1", "TS1 caller", p.Caller1}, {"callsign1", "TS1 callsign", p.Callsign1},
		{"name1", "TS1 name", p.Name1}, {"first1", "TS1 first name", p.First1}, {"place1", "TS1 address", p.Place1},
		{"city1", "TS1 city", p.City1}, {"state1", "TS1 state", p.State1}, {"country1", "TS1 country", p.Country1},
		{"countryCode1", "TS1 country code", p.CountryCode1}, {"dest1", "TS1 destination", p.Dest1},
		{"tgName1", "TS1 talk group name", p.TGName1}, {"alias1", "TS1 talker alias", p.Alias1},
	}
}

// nxMaxName is the longest page or box name taken.
const nxMaxName = 29

var (
	nxPageName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	nxBoxName  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Check reports what is wrong with the row of mode key, nil when nothing.
// The names go into the screen's instructions as they are, so only letters,
// digits and _ are taken.
func (p NextionPage) Check(key string) error {
	if _, ok := DefaultNextionPages[key]; !ok {
		return fmt.Errorf("unknown mode %q (one of %s)", key, strings.Join(NextionMapModes, ", "))
	}
	if p.Page == "" {
		return fmt.Errorf("%s: the page is missing", key)
	}
	if len(p.Page) > nxMaxName || !nxPageName.MatchString(p.Page) {
		return fmt.Errorf("%s: page %q must be up to %d letters, digits or _", key, p.Page, nxMaxName)
	}
	if p.Caller == "" {
		return fmt.Errorf("%s: the caller box is missing", key)
	}
	seen := map[string]string{}
	for _, f := range p.fields() {
		if f.box == "" {
			continue
		}
		if f.ts1() && key != NxDMR {
			return fmt.Errorf("%s: only DMR has the TS1 boxes", key)
		}
		if f.ts1() && p.Caller1 == "" {
			return fmt.Errorf("%s: the TS1 boxes need a TS1 caller box", key)
		}
		if len(f.box) > nxMaxName || !nxBoxName.MatchString(f.box) {
			return fmt.Errorf("%s: %s box %q must be up to %d letters, digits or _, starting with a letter", key, f.what, f.box, nxMaxName)
		}
		if other, ok := seen[f.box]; ok {
			return fmt.Errorf("%s: box %s is both the %s and the %s box", key, f.box, other, f.what)
		}
		seen[f.box] = f.what
	}
	return nil
}

// page is the row of mode key: the owner's, or the layout's default.
func (c NextionConfig) page(key string) NextionPage {
	if p, ok := c.Pages[key]; ok {
		return p
	}
	return DefaultNextionPagesFor(c.Layout)[key]
}

// nxKind is the map key of a call: its mode's, or one found in the mode's
// title. DMR is the mode with slots or talk groups.
func nxKind(call Call) string {
	if _, ok := DefaultNextionPages[call.Kind]; ok {
		return call.Kind
	}
	t := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(call.Mode))
	switch {
	case strings.Contains(t, "dstar"):
		return NxDStar
	case strings.Contains(t, "ysf") || strings.Contains(t, "fusion"):
		return NxYSF
	case strings.Contains(t, "p25"):
		return NxP25
	case strings.Contains(t, "nxdn"):
		return NxNXDN
	case strings.Contains(t, "m17"):
		return NxM17
	case strings.Contains(t, "allstar"):
		return NxAllStar
	case strings.Contains(t, "echolink"):
		return NxEchoLink
	case call.TG != 0 || call.Slot != 0:
		return NxDMR
	}
	return NxOther
}

// nxRow is the key of the row a call is shown by: its mode's, or DMR's for
// any mode in Split on the N5NZZ layout (Call.OnDMRPage).
func nxRow(call Call) string {
	if call.OnDMRPage {
		return NxDMR
	}
	return nxKind(call)
}

// nxModePage is the page a call is shown on.
func nxModePage(c NextionConfig, call Call) string {
	return c.page(nxRow(call)).Page
}

// nxStock is what the L3 layout wants on the MMDVMHost layouts' own pages:
// the page's status number, the one for the end of its call (also sent with
// "Listening"), the status after each box, and the boxes the page clears.
// Another page gets no status numbers.
type nxStock struct {
	Act, End int
	Boxes    map[string]int
	Clear    []string
}

var nxStockPages = map[string]nxStock{
	"DStar": {Act: 2, End: 41, Boxes: map[string]int{"t0": 42, "t1": 45, "t2": 46}, Clear: []string{"t1", "t2"}},
	"YSF":   {Act: 4, End: 81, Boxes: map[string]int{"t0": 82, "t1": 83, "t2": 84}, Clear: []string{"t1", "t2"}},
	"P25":   {Act: 5, End: 101, Boxes: map[string]int{"t0": 102, "t1": 103}},
	"NXDN":  {Act: 6, End: 121, Boxes: map[string]int{"t0": 122, "t1": 123, "t19": 68}},
}
