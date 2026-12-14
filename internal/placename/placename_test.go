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

func TestStateAbbrev(t *testing.T) {
	for in, want := range map[string]string{
		"Massachusetts": "MA", " texas ": "TX", "DISTRICT OF COLUMBIA": "DC", "New York": "NY",
		"MA": "MA", "XX": "XX", " Bavaria ": "Bavaria", "": "",
	} {
		if got := StateAbbrev(in); got != want {
			t.Errorf("StateAbbrev(%q) = %q, want %q", in, got, want)
		}
	}
	if len(usStates) != 51 {
		t.Errorf("%d states, want 51", len(usStates))
	}
}
