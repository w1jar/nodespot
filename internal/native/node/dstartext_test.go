package node

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

func TestCallerText(t *testing.T) {
	for want, p := range map[string]Person{
		"Sam, Ohio":            {First: "Sam", State: "Ohio", Country: "United States", CountryCode: "USA"},
		"Christopher, NC":      {First: "Christopher", State: "North Carolina", Country: "United States", CountryCode: "USA"},
		"Sam, Puerto Rico":     {First: "Sam", State: "Puerto Rico", Country: "United States", CountryCode: "PRI"},
		"Zoe, Ontario":         {First: "Zoë", State: "ON", Country: "Canada", CountryCode: "CAN"},
		"Sam, BC":              {First: "Sam", State: "British Columbia", Country: "Canada", CountryCode: "CAN"},
		"Juergen, Germany":     {First: "Juergen", State: "Hessen", Country: "Germany", CountryCode: "DEU"},
		"Sam, United Kingdom":  {First: "Sam", Country: "United Kingdom", CountryCode: "GBR"},
		"Samuel, GBR":          {First: "Samuel", Country: "United Kingdom", CountryCode: "GBR"},
		"Sam, Turkiye":         {First: "Sam", Country: "Türkiye", CountryCode: "TUR"},
		"Japan":                {First: "太郎", Country: "Japan", CountryCode: "JPN"},
		"Sam, Canada":          {First: "Sam", Country: "Canada", CountryCode: "CAN"},
		"Sam":                  {First: "Sam"},
		"Abcdefghijklmnopqrst": {First: "Abcdefghijklmnopqrstuvw", Country: "Germany", CountryCode: "DEU"},
		"":                     {},
	} {
		if got := callerText(p); got != want {
			t.Errorf("%+v: %q, want %q", p, got, want)
		}
	}
}

func TestDStarCallText(t *testing.T) {
	every := callTextEvery
	callTextEvery = 5 * time.Millisecond
	t.Cleanup(func() { callTextEvery = every })
	e, rfl, _ := dstarHatEngine(t, HatDStar, []int{2}, false, true)
	if rfl.text == nil {
		t.Fatal("no hook set on a D-Star hat")
	}
	var asked atomic.Int32
	e.o.CallerNames = func(_ uint32, call string) (Person, bool) {
		// Known from the third time on, as after an answer of hamdb.org.
		if n := asked.Add(1); call != "N1CALL" || n < 3 {
			return Person{}, false
		}
		return Person{First: "Sam", Country: "Germany", CountryCode: "DEU"}, true
	}
	got := make(chan string, 100)
	rfl.text("N1CALL", func(s string) bool { got <- s; return true })
	for _, want := range []string{"", "", "Sam, Germany"} {
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("%q, want %q", s, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no text")
		}
	}
	// A call that is over is not asked about again.
	asked.Store(0)
	rfl.text("N2CALL", func(string) bool { return false })
	time.Sleep(50 * time.Millisecond)
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times for a call that is over", n)
	}
	// Turned off in the D-Star settings.
	c := e.Config()
	c.Modes[mode.DStar] = mode.Settings{Values: map[string]string{dv.KeyCallerText: "false"}}
	e.publishDial(c)
	asked.Store(10)
	rfl.text("N1CALL", func(s string) bool { t.Errorf("text %q while turned off", s); return true })
	time.Sleep(50 * time.Millisecond)
	if asked.Load() != 10 {
		t.Error("looked up while turned off")
	}
}
