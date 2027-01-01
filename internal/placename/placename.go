// Package placename turns the country names of the caller lists into the names people say.
package placename

import "strings"

// alias maps a list's spelling (lower case) to the display name. radioid.net's user list uses
// ISO-style or outdated names ("Korea Republic of", "Luxemburg"); only clearly awkward ones are here.
var alias = map[string]string{
	"korea republic of":      "South Korea",
	"argentina republic":     "Argentina",
	"macedonia":              "North Macedonia",
	"bosnia and hercegovina": "Bosnia and Herzegovina",
	"luxemburg":              "Luxembourg",
	"swasiland":              "Eswatini",
	"mauretania":             "Mauritania",
	"brunei darussalam":      "Brunei",
	"turkiye":                "Türkiye",
	"méxico":                 "Mexico",
	"aaland islands":         "Åland Islands",
	"aland islands":          "Åland Islands",
}

// Country is the display name of a country as a list spells it; unknown names come back trimmed.
func Country(s string) string {
	s = strings.TrimSpace(s)
	if a, ok := alias[strings.ToLower(s)]; ok {
		return a
	}
	return s
}

var usStates = map[string]string{
	"AL": "Alabama", "AK": "Alaska", "AZ": "Arizona", "AR": "Arkansas", "CA": "California", "CO": "Colorado", "CT": "Connecticut", "DE": "Delaware",
	"DC": "District of Columbia", "FL": "Florida", "GA": "Georgia", "HI": "Hawaii", "ID": "Idaho", "IL": "Illinois", "IN": "Indiana", "IA": "Iowa",
	"KS": "Kansas", "KY": "Kentucky", "LA": "Louisiana", "ME": "Maine", "MD": "Maryland", "MA": "Massachusetts", "MI": "Michigan", "MN": "Minnesota",
	"MS": "Mississippi", "MO": "Missouri", "MT": "Montana", "NE": "Nebraska", "NV": "Nevada", "NH": "New Hampshire", "NJ": "New Jersey",
	"NM": "New Mexico", "NY": "New York", "NC": "North Carolina", "ND": "North Dakota", "OH": "Ohio", "OK": "Oklahoma", "OR": "Oregon",
	"PA": "Pennsylvania", "RI": "Rhode Island", "SC": "South Carolina", "SD": "South Dakota", "TN": "Tennessee", "TX": "Texas", "UT": "Utah",
	"VT": "Vermont", "VA": "Virginia", "WA": "Washington", "WV": "West Virginia", "WI": "Wisconsin", "WY": "Wyoming", "PR": "Puerto Rico",
	"VI": "U.S. Virgin Islands", "GU": "Guam", "AS": "American Samoa", "MP": "Northern Mariana Islands",
}

// StateName is the full name of a US state from its two-letter code ("TX" ->
// "Texas", case-insensitive; the 50 states, the District of Columbia and the
// territories); anything else, a full name included, comes back trimmed, as
// it is.
func StateName(state string) string {
	s := strings.TrimSpace(state)
	if n, ok := usStates[strings.ToUpper(s)]; ok {
		return n
	}
	return s
}

var caProvinces = map[string]string{
	"AB": "Alberta", "BC": "British Columbia", "MB": "Manitoba", "NB": "New Brunswick", "NL": "Newfoundland and Labrador", "NS": "Nova Scotia",
	"NT": "Northwest Territories", "NU": "Nunavut", "ON": "Ontario", "PE": "Prince Edward Island", "QC": "Quebec", "SK": "Saskatchewan", "YT": "Yukon",
}

// Region is the full name and the two-letter code of a US state or a Canadian
// province, given as either one, for country code "USA" or "CAN" (Code3).
// The code is "" when it is not known, the name then comes back trimmed as it is.
func Region(code3, state string) (name, code string) {
	name = strings.TrimSpace(state)
	m := usStates
	if code3 == "CAN" {
		m = caProvinces
	} else if code3 != "USA" {
		return name, ""
	}
	for c, n := range m {
		if strings.EqualFold(c, name) || strings.EqualFold(n, name) {
			return n, c
		}
	}
	return name, ""
}
