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
	"alabama": "AL", "alaska": "AK", "arizona": "AZ", "arkansas": "AR", "california": "CA", "colorado": "CO", "connecticut": "CT", "delaware": "DE",
	"district of columbia": "DC", "florida": "FL", "georgia": "GA", "hawaii": "HI", "idaho": "ID", "illinois": "IL", "indiana": "IN", "iowa": "IA",
	"kansas": "KS", "kentucky": "KY", "louisiana": "LA", "maine": "ME", "maryland": "MD", "massachusetts": "MA", "michigan": "MI", "minnesota": "MN",
	"mississippi": "MS", "missouri": "MO", "montana": "MT", "nebraska": "NE", "nevada": "NV", "new hampshire": "NH", "new jersey": "NJ",
	"new mexico": "NM", "new york": "NY", "north carolina": "NC", "north dakota": "ND", "ohio": "OH", "oklahoma": "OK", "oregon": "OR",
	"pennsylvania": "PA", "rhode island": "RI", "south carolina": "SC", "south dakota": "SD", "tennessee": "TN", "texas": "TX", "utah": "UT",
	"vermont": "VT", "virginia": "VA", "washington": "WA", "west virginia": "WV", "wisconsin": "WI", "wyoming": "WY",
}

// StateAbbrev is the two-letter code of a US state name ("Texas" -> "TX",
// case-insensitive, the 50 states and the District of Columbia); anything
// else comes back trimmed, as it is.
func StateAbbrev(state string) string {
	s := strings.TrimSpace(state)
	if a, ok := usStates[strings.ToLower(s)]; ok {
		return a
	}
	return s
}
