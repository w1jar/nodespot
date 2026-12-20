package placename

import "testing"

// radioIDNames is every country name of radioid.net's user list (user.csv, December 2026).
var radioIDNames = []string{
	"Aaland Islands", "Aland Islands", "Albania", "Algeria", "American Samoa", "Andorra", "Anguilla", "Antigua and Barbuda",
	"Argentina Republic", "Armenia", "Aruba", "Ascension Island", "Australia", "Austria", "Azerbaijan", "Bahamas", "Bahrain",
	"Bangladesh", "Barbados", "Belarus", "Belgium", "Belize", "Bermuda", "Bolivia", "Bonaire", "Bosnia and Hercegovina",
	"Botswana", "Brazil", "British Virgin Islands", "Brunei Darussalam", "Bulgaria", "Burkina Faso", "Cameroon", "Canada",
	"Cape Verde", "Cayman Islands", "Central African Republic", "Chad", "Chile", "China", "Colombia", "Cook Islands", "Corsica",
	"Costa Rica", "Croatia", "Cuba", "Curacao", "Cyprus", "Czech Republic", "Denmark", "Djibouti", "Dominica",
	"Dominican Republic", "Ecuador", "Egypt", "El Salvador", "Equatorial Guinea", "Estonia", "Falkland Islands", "Faroe Islands",
	"Finland", "France", "French Guiana", "Georgia", "Germany", "Ghana", "Gibraltar", "Greece", "Greenland", "Grenada",
	"Guadeloupe", "Guam", "Guatemala", "Guinea", "Guyana", "Haiti", "Honduras", "Hong Kong", "Hungary", "Iceland", "India",
	"Indonesia", "Iran", "Iraq", "Ireland", "Israel", "Italy", "Ivory Coast", "Jamaica", "Japan", "Jordan", "Kazakhstan", "Kenya",
	"Kiribati", "Korea Republic of", "Kosovo", "Kuwait", "Kyrgyzstan", "Laos", "Latvia", "Lebanon", "Lesotho", "Liberia",
	"Liechtenstein", "Lithuania", "Luxemburg", "Macao", "Macedonia", "Madagascar", "Malawi", "Malaysia", "Maldives", "Malta",
	"Martinique", "Mauretania", "Mauritius", "Mexico", "Micronesia", "Moldova", "Monaco", "Mongolia", "Montenegro", "Montserrat",
	"Morocco", "Mozambique", "México", "Namibia", "Nepal", "Netherlands", "New Caledonia", "New Zealand", "Nicaragua", "Nigeria",
	"Norway", "Oman", "Pakistan", "Palau", "Panama", "Papua New Guinea", "Paraguay", "Peru", "Philippines", "Poland", "Portugal",
	"Puerto Rico", "Qatar", "Reunion", "Romania", "Russia", "Saint Kitts and Nevis", "Saint Lucia",
	"Saint Vincent and the Grenadines", "Samoa", "San Marino", "Saudi Arabia", "Senegal", "Serbia", "Seychelles", "Singapore",
	"Slovakia", "Slovenia", "South Africa", "Spain", "Sri Lanka", "Sudan", "Suriname", "Swasiland", "Sweden", "Switzerland",
	"Taiwan", "Tanzania", "Thailand", "Togo", "Tonga", "Trinidad and Tobago", "Turkiye", "Türkiye", "U.S. Virgin Islands",
	"Ukraine", "United Arab Emirates", "United Kingdom", "United States", "Uruguay", "Uzbekistan", "Vanuatu", "Venezuela",
	"Vietnam", "Yemen", "Zambia", "Zimbabwe",
}

func TestCodeRadioIDNames(t *testing.T) {
	seen := map[string]string{}
	for _, n := range radioIDNames {
		c := Code(n, "")
		if c == "" {
			t.Errorf("Code(%q) is empty", n)
		}
		seen[n] = c
	}
	// One country, one flag, however a list spells it.
	for _, p := range [][2]string{{"Korea Republic of", "South Korea"}, {"Turkiye", "Türkiye"}, {"México", "Mexico"}, {"Aaland Islands", "Aland Islands"}, {"Luxemburg", "Luxembourg"}, {"Swasiland", "Eswatini"}} {
		if Code(p[0], "") != Code(p[1], "") {
			t.Errorf("Code(%q) = %q, Code(%q) = %q", p[0], Code(p[0], ""), p[1], Code(p[1], ""))
		}
	}
}

func TestCode(t *testing.T) {
	for _, c := range []struct{ country, state, want string }{
		{"United States", "CT", "US"}, {"united states ", "", "US"}, {"Canada", "ON", "CA"}, {"Germany", "", "DE"},
		{"Korea Republic of", "", "KR"}, {"Argentina Republic", "", "AR"}, {"Macedonia", "", "MK"}, {"Corsica", "", "FR"},
		{"Kosovo", "", "XK"}, {"Ascension Island", "", "AC"}, {"United Kingdom", "", "GB"}, {"Czechia", "", "CZ"},
		// hamdb.org: a US territory is the country "United States" with the territory as the state; radioid.net names the territory.
		{"United States", "PR", "PR"}, {"Puerto Rico", "", "PR"}, {"United States", "vi", "VI"}, {"U.S. Virgin Islands", "", "VI"}, {"United States", "GU", "GU"},
		{"Puerto Rico", "PR", "PR"}, {"Atlantis", "", ""}, {"", "", ""},
	} {
		if got := Code(c.country, c.state); got != c.want {
			t.Errorf("Code(%q, %q) = %q, want %q", c.country, c.state, got, c.want)
		}
	}
}

func TestCode3(t *testing.T) {
	// Every code Code gives has an alpha-3 code.
	for _, c := range codes {
		if len(alpha3[c]) != 3 {
			t.Errorf("no alpha-3 code for %s", c)
		}
	}
	for _, c := range usTerritory {
		if len(alpha3[c]) != 3 {
			t.Errorf("no alpha-3 code for %s", c)
		}
	}
	for _, n := range radioIDNames {
		if len(Code3(n, "")) != 3 {
			t.Errorf("Code3(%q) = %q", n, Code3(n, ""))
		}
	}
	for _, x := range [][3]string{
		{"United States", "", "USA"}, {"United States", "PR", "PRI"}, {"Germany", "", "DEU"},
		{"United Kingdom", "", "GBR"}, {"Kosovo", "", "XKX"}, {"Nowhere", "", ""}, {"", "", ""},
	} {
		if got := Code3(x[0], x[1]); got != x[2] {
			t.Errorf("Code3(%q, %q) = %q, want %q", x[0], x[1], got, x[2])
		}
	}
}
