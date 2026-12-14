package placename

import "strings"

// codes maps a country name (lower case), as Country returns it, to its ISO 3166-1 alpha-2 code, for the caller's flag. It holds the
// English short names and the spellings radioid.net's user list and hamdb.org use (each name of the radioid.net list is in it;
// TestCodeRadioIDNames), so one country gets one flag whichever list named it. A few places that are not countries but have a
// flag or a list entry of their own are here too (Ascension Island, Kosovo; Corsica is France).
var codes = map[string]string{
	"afghanistan": "AF", "åland islands": "AX", "albania": "AL", "algeria": "DZ", "american samoa": "AS", "andorra": "AD", "angola": "AO",
	"anguilla": "AI", "antarctica": "AQ", "antigua and barbuda": "AG", "argentina": "AR", "armenia": "AM", "aruba": "AW",
	"ascension island": "AC", "australia": "AU", "austria": "AT", "azerbaijan": "AZ",
	"bahamas": "BS", "the bahamas": "BS", "bahrain": "BH", "bangladesh": "BD", "barbados": "BB", "belarus": "BY", "belgium": "BE",
	"belize": "BZ", "benin": "BJ", "bermuda": "BM", "bhutan": "BT", "bolivia": "BO", "bonaire": "BQ", "bonaire, sint eustatius and saba": "BQ",
	"bosnia and herzegovina": "BA", "botswana": "BW", "brazil": "BR", "british indian ocean territory": "IO",
	"british virgin islands": "VG", "virgin islands, british": "VG", "brunei": "BN", "bulgaria": "BG", "burkina faso": "BF", "burundi": "BI",
	"cambodia": "KH", "cameroon": "CM", "canada": "CA", "cape verde": "CV", "cabo verde": "CV", "cayman islands": "KY",
	"central african republic": "CF", "chad": "TD", "chile": "CL", "china": "CN", "christmas island": "CX", "cocos (keeling) islands": "CC",
	"colombia": "CO", "comoros": "KM", "congo": "CG", "republic of the congo": "CG", "democratic republic of the congo": "CD",
	"congo, democratic republic of the": "CD", "cook islands": "CK", "corsica": "FR", "costa rica": "CR", "ivory coast": "CI",
	"côte d'ivoire": "CI", "cote d'ivoire": "CI", "croatia": "HR", "cuba": "CU", "curacao": "CW", "curaçao": "CW", "cyprus": "CY",
	"czech republic": "CZ", "czechia": "CZ",
	"denmark": "DK", "djibouti": "DJ", "dominica": "DM", "dominican republic": "DO",
	"ecuador": "EC", "egypt": "EG", "el salvador": "SV", "equatorial guinea": "GQ", "eritrea": "ER", "estonia": "EE", "eswatini": "SZ",
	"swaziland": "SZ", "ethiopia": "ET",
	"falkland islands": "FK", "falkland islands (malvinas)": "FK", "faroe islands": "FO", "fiji": "FJ", "finland": "FI", "france": "FR",
	"french guiana": "GF", "french polynesia": "PF",
	"gabon": "GA", "gambia": "GM", "the gambia": "GM", "georgia": "GE", "germany": "DE", "ghana": "GH", "gibraltar": "GI", "greece": "GR",
	"greenland": "GL", "grenada": "GD", "guadeloupe": "GP", "guam": "GU", "guatemala": "GT", "guernsey": "GG", "guinea": "GN",
	"guinea-bissau": "GW", "guyana": "GY",
	"haiti": "HT", "honduras": "HN", "hong kong": "HK", "hungary": "HU",
	"iceland": "IS", "india": "IN", "indonesia": "ID", "iran": "IR", "iran, islamic republic of": "IR", "iraq": "IQ", "ireland": "IE",
	"isle of man": "IM", "israel": "IL", "italy": "IT",
	"jamaica": "JM", "japan": "JP", "jersey": "JE", "jordan": "JO",
	"kazakhstan": "KZ", "kenya": "KE", "kiribati": "KI", "south korea": "KR", "korea": "KR", "republic of korea": "KR",
	"north korea": "KP", "kosovo": "XK", "kuwait": "KW", "kyrgyzstan": "KG",
	"laos": "LA", "lao people's democratic republic": "LA", "latvia": "LV", "lebanon": "LB", "lesotho": "LS", "liberia": "LR", "libya": "LY",
	"liechtenstein": "LI", "lithuania": "LT", "luxembourg": "LU",
	"macao": "MO", "macau": "MO", "madagascar": "MG", "malawi": "MW", "malaysia": "MY", "maldives": "MV", "mali": "ML", "malta": "MT",
	"marshall islands": "MH", "martinique": "MQ", "mauritania": "MR", "mauritius": "MU", "mayotte": "YT", "mexico": "MX",
	"micronesia": "FM", "micronesia, federated states of": "FM", "moldova": "MD", "moldova, republic of": "MD", "monaco": "MC",
	"mongolia": "MN", "montenegro": "ME", "montserrat": "MS", "morocco": "MA", "mozambique": "MZ", "myanmar": "MM", "burma": "MM",
	"namibia": "NA", "nauru": "NR", "nepal": "NP", "netherlands": "NL", "the netherlands": "NL", "new caledonia": "NC", "new zealand": "NZ",
	"nicaragua": "NI", "niger": "NE", "nigeria": "NG", "niue": "NU", "norfolk island": "NF", "north macedonia": "MK",
	"northern mariana islands": "MP", "norway": "NO",
	"oman":     "OM",
	"pakistan": "PK", "palau": "PW", "palestine": "PS", "panama": "PA", "papua new guinea": "PG", "paraguay": "PY", "peru": "PE",
	"philippines": "PH", "pitcairn": "PN", "poland": "PL", "portugal": "PT", "puerto rico": "PR",
	"qatar":   "QA",
	"reunion": "RE", "réunion": "RE", "romania": "RO", "russia": "RU", "russian federation": "RU", "rwanda": "RW",
	"saint barthelemy": "BL", "saint barthélemy": "BL", "saint helena": "SH", "saint kitts and nevis": "KN", "saint lucia": "LC",
	"saint martin": "MF", "saint pierre and miquelon": "PM", "saint vincent and the grenadines": "VC", "samoa": "WS", "san marino": "SM",
	"sao tome and principe": "ST", "são tomé and príncipe": "ST", "saudi arabia": "SA", "senegal": "SN", "serbia": "RS", "seychelles": "SC",
	"sierra leone": "SL", "singapore": "SG", "sint maarten": "SX", "slovakia": "SK", "slovak republic": "SK", "slovenia": "SI",
	"solomon islands": "SB", "somalia": "SO", "south africa": "ZA", "south sudan": "SS", "spain": "ES", "sri lanka": "LK", "sudan": "SD",
	"suriname": "SR", "svalbard and jan mayen": "SJ", "sweden": "SE", "switzerland": "CH", "syria": "SY", "syrian arab republic": "SY",
	"taiwan": "TW", "tajikistan": "TJ", "tanzania": "TZ", "tanzania, united republic of": "TZ", "thailand": "TH", "timor-leste": "TL",
	"east timor": "TL", "togo": "TG", "tokelau": "TK", "tonga": "TO", "trinidad and tobago": "TT", "tunisia": "TN", "türkiye": "TR",
	"turkey": "TR", "turkmenistan": "TM", "turks and caicos islands": "TC", "tuvalu": "TV",
	"u.s. virgin islands": "VI", "us virgin islands": "VI", "virgin islands, u.s.": "VI", "uganda": "UG", "ukraine": "UA",
	"united arab emirates": "AE", "united kingdom": "GB", "great britain": "GB", "united states": "US", "united states of america": "US",
	"usa": "US", "uruguay": "UY", "uzbekistan": "UZ",
	"vanuatu": "VU", "vatican city": "VA", "holy see": "VA", "venezuela": "VE", "vietnam": "VN", "viet nam": "VN",
	"wallis and futuna": "WF", "western sahara": "EH",
	"yemen":  "YE",
	"zambia": "ZM", "zimbabwe": "ZW",
}

// usTerritory is the code of a US territory by its state abbreviation: hamdb.org gives the FCC's country ("United States") with the
// territory as the state, radioid.net the territory as the country, so both lists end on the territory's flag.
var usTerritory = map[string]string{"PR": "PR", "VI": "VI", "GU": "GU", "AS": "AS", "MP": "MP"}

// Code is the ISO 3166-1 alpha-2 code ("DE") of a country as a list spells it (the name goes through Country first), or "" when the
// name is not known. state picks a US territory's own code when the list gives "United States" with the territory as the state.
func Code(country, state string) string {
	c := codes[strings.ToLower(Country(country))]
	if c == "US" {
		if t, ok := usTerritory[strings.ToUpper(strings.TrimSpace(state))]; ok {
			return t
		}
	}
	return c
}
