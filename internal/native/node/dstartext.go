package node

import (
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/placename"
)

// A caller heard for the first time may not be in the lists yet: the web app
// asks hamdb.org about them, and the answer is looked for again for a while.
var (
	callTextEvery = 500 * time.Millisecond
	callTextTries = 20
)

// dstarNames is the D-Star setting "Show caller names on the radio".
func dstarNames(c *Config) bool {
	on, err := c.Modes[mode.DStar].Bool(dv.KeyCallerText, true)
	return on && err == nil
}

// dstarCallText is the RF endpoint's hook (see rf.Endpoint.SetCallText): it
// looks the caller up and has the radio shown who is calling.
func (e *Engine) dstarCallText(src string, set func(text string) bool) {
	d := e.dial.Load()
	if d == nil || !d.names || e.o.CallerNames == nil || strings.TrimSpace(src) == "" {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for range callTextTries {
			if p, ok := e.o.CallerNames(0, src); ok {
				set(callerText(p))
				return
			}
			if !set("") {
				return // the call is over
			}
			select {
			case <-e.ctx.Done():
				return
			case <-time.After(callTextEvery):
			}
		}
	}()
}

// callerText is who p is in the 20 characters of a D-Star message: "Sam, Ohio",
// "Sam, Ontario" or "Sam, Germany". A place that does not fit is shortened to
// its code ("Christopher, NC"). What a radio cannot show (it has ASCII only)
// is left out.
func callerText(p Person) string {
	who := asciiText(p.First)
	place, code := p.Country, p.CountryCode
	in := p.CountryCode
	if p.Country == "United States" {
		in = "USA" // a territory has a code of its own
	}
	if in == "USA" || in == "CAN" {
		if name, short := placename.Region(in, p.State); name != "" {
			place, code = name, short
		}
	}
	place = asciiText(place)
	if place == "" {
		place = code
	}
	if who == "" || place == "" {
		return cutText(who + place)
	}
	for _, s := range []string{place, code} {
		if t := who + ", " + s; s != "" && len(t) <= dstar.TextLen {
			return t
		}
	}
	return cutText(who)
}

func cutText(s string) string {
	return strings.TrimSpace(s[:min(len(s), dstar.TextLen)])
}

var asciiFold = strings.NewReplacer(
	"À", "A", "Á", "A", "Â", "A", "Ã", "A", "Ä", "A", "Å", "A", "Æ", "AE", "Ç", "C", "È", "E", "É", "E", "Ê", "E", "Ë", "E",
	"Ì", "I", "Í", "I", "Î", "I", "Ï", "I", "Ð", "D", "Ñ", "N", "Ò", "O", "Ó", "O", "Ô", "O", "Õ", "O", "Ö", "O", "Ø", "O",
	"Ù", "U", "Ú", "U", "Û", "U", "Ü", "U", "Ý", "Y", "Þ", "Th", "ß", "ss", "à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a",
	"å", "a", "æ", "ae", "ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e", "ì", "i", "í", "i", "î", "i", "ï", "i", "ð", "d",
	"ñ", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y",
	"þ", "th", "ÿ", "y", "Ā", "A", "ā", "a", "Ă", "A", "ă", "a", "Ą", "A", "ą", "a", "Ć", "C", "ć", "c", "Č", "C", "č", "c",
	"Ď", "D", "ď", "d", "Đ", "D", "đ", "d", "Ē", "E", "ē", "e", "Ę", "E", "ę", "e", "Ě", "E", "ě", "e", "Ğ", "G", "ğ", "g",
	"Ī", "I", "ī", "i", "İ", "I", "ı", "i", "Ķ", "K", "ķ", "k", "Ľ", "L", "ľ", "l", "Ł", "L", "ł", "l", "Ń", "N", "ń", "n",
	"Ň", "N", "ň", "n", "Ő", "O", "ő", "o", "Œ", "OE", "œ", "oe", "Ř", "R", "ř", "r", "Ś", "S", "ś", "s", "Ş", "S", "ş", "s",
	"Š", "S", "š", "s", "Ș", "S", "ș", "s", "Ţ", "T", "ţ", "t", "Ť", "T", "ť", "t", "Ț", "T", "ț", "t", "Ū", "U", "ū", "u",
	"Ů", "U", "ů", "u", "Ű", "U", "ű", "u", "Ź", "Z", "ź", "z", "Ż", "Z", "ż", "z", "Ž", "Z", "ž", "z", "’", "'")

// asciiText is s without accents, "" when it is in another script.
func asciiText(s string) string {
	s = asciiFold.Replace(strings.TrimSpace(s))
	for _, r := range s {
		if r < ' ' || r > '~' {
			return ""
		}
	}
	return s
}
