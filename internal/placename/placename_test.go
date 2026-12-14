package placename

import "testing"

func TestCountry(t *testing.T) {
	for in, want := range map[string]string{
		"Korea Republic of": "South Korea", "korea republic of ": "South Korea", "Luxemburg": "Luxembourg",
		"Macedonia": "North Macedonia", "Argentina Republic": "Argentina", "Turkiye": "Türkiye",
		"Aaland Islands": "Åland Islands", "Aland Islands": "Åland Islands", "Bosnia and Hercegovina": "Bosnia and Herzegovina", "Brunei Darussalam": "Brunei", "Swasiland": "Eswatini", "Mauretania": "Mauritania", "México": "Mexico",
		"United States": "United States", "Germany": "Germany", "Czech Republic": "Czech Republic", "": "",
	} {
		if got := Country(in); got != want {
			t.Errorf("Country(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStateName(t *testing.T) {
	for in, want := range map[string]string{
		"MA": "Massachusetts", " tx ": "Texas", "dc": "District of Columbia", "NC": "North Carolina",
		"PR": "Puerto Rico", "vi": "U.S. Virgin Islands", "GU": "Guam", "AS": "American Samoa", "MP": "Northern Mariana Islands",
		"Massachusetts": "Massachusetts", "XX": "XX", " Bavaria ": "Bavaria", "": "",
	} {
		if got := StateName(in); got != want {
			t.Errorf("StateName(%q) = %q, want %q", in, got, want)
		}
	}
	if len(usStates) != 56 {
		t.Errorf("%d states and territories, want 56", len(usStates))
	}
}
