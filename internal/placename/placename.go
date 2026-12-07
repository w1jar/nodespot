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
