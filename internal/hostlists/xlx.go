package hostlists

import (
	"bytes"
	"html"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The public XLX directory: the names of the D-Star reflectors. Pi-Star's
// lists hold only number and address; the directory adds a country and a
// comment for the XLX reflectors, which also answer as XRF and DCS under the
// same number. It is optional like the talkgroup lists.
const (
	ModeXLX = "xlxnames"

	// XLXDirectoryURL is the directory (XML). The server has no certificate
	// for this name, so there is no https. That is why the file is used for
	// display text only, never for an address.
	XLXDirectoryURL = "http://xlxapi.rlx.lu/api.php?do=GetReflectorList"

	// maxDStarName is the longest name shown, in characters.
	maxDStarName = 60
)

// ParseXLX reads the directory: Value is the reflector (XLX038), Name its
// country and comment ("USA, Ohio - XRF038 replacement"), Address where it
// last registered from. Detail is the full text when Name was shortened.
// Entries with neither country nor comment are left out.
func ParseXLX(data []byte) []Item {
	var out []Item
	for {
		_, rest, ok := bytes.Cut(data, []byte("<reflector>"))
		if !ok {
			return out
		}
		r, rest, ok := bytes.Cut(rest, []byte("</reflector>"))
		if !ok {
			return out
		}
		data = rest
		id, addr := strings.ToUpper(xmlText(r, "name")), xmlText(r, "lastip")
		if !strings.HasPrefix(id, "XLX") || !reDStar.MatchString(id) || !reHost.MatchString(addr) {
			continue
		}
		country, comment := xmlText(r, "country"), xmlText(r, "comment")
		full := country
		switch {
		case country == "" || strings.HasPrefix(strings.ToLower(comment), strings.ToLower(country)):
			full = comment // "Germany" and "Germany, Celle": once is enough
		case comment != "":
			full += ", " + comment
		}
		if full = cleanText(full, 300); full == "" {
			continue
		}
		it := Item{Value: id, Name: shorten(full, maxDStarName), Address: strings.ToLower(addr)}
		if it.Name != full {
			it.Detail = full
		}
		out = append(out, it)
	}
}

// xmlText is the text of the first <tag> in b on one line: printable
// characters only (no control, direction or other invisible ones).
func xmlText(b []byte, tag string) string {
	_, rest, ok := bytes.Cut(b, []byte("<"+tag+">"))
	if !ok {
		return ""
	}
	v, _, ok := bytes.Cut(rest, []byte("</"+tag+">"))
	if !ok {
		return ""
	}
	s := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError || !unicode.IsPrint(r):
			return -1
		}
		return r
	}, html.UnescapeString(string(v)))
	return strings.Join(strings.Fields(s), " ")
}

// shorten cuts s to at most n characters, at a word when one ends in the
// last third, and marks the cut with an ellipsis.
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := n - 1
	for i := cut; i > n*2/3; i-- {
		if r[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(r[:cut]), " ,;:-|/") + "…"
}

// dstarKey is what names a D-Star reflector: its number and its address. The
// number alone is not enough: REF001 and XLX001 are different reflectors.
func dstarKey(it Item) string {
	return it.Value[3:] + " " + strings.ToLower(it.Address)
}

// nameDStar returns items (a D-Star list) with the names and details of the
// directory entries that have the same number and the same address. The others
// stay without a name.
func nameDStar(items, dir []Item) []Item {
	out := append([]Item(nil), items...)
	if len(dir) == 0 {
		return out
	}
	names := make(map[string]Item, len(dir))
	for _, d := range dir {
		names[dstarKey(d)] = d
	}
	for i := range out {
		if d, ok := names[dstarKey(out[i])]; ok {
			out[i].Name, out[i].Detail = d.Name, d.Detail
		}
	}
	return out
}

func isDStarList(mode string) bool {
	return mode == ModeDPlus || mode == ModeDExtra || mode == ModeDCS
}

// nameFile is it with its name from the directory file in dir, if any.
func nameFile(dir string, it Item) Item {
	data, err := readFile(filepath.Join(dir, files[ModeXLX]))
	if err != nil {
		return it
	}
	return nameDStar([]Item{it}, ParseXLX(data))[0]
}
