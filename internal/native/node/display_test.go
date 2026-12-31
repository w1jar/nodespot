package node

import (
	"context"
	"errors"
	"github.com/w1jar/nodespot/internal/radioid"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/nodelist"
)

func TestDisplayConfigDefaults(t *testing.T) {
	var nilCfg *DisplayConfig
	want := display.Config{Type: "oled", Controller: "ssd1306", Bus: 1, Address: 0x3c, Contrast: display.ContrastMedium,
		Nextion: display.NextionConfig{Baud: 9600, Layout: "standard", Brightness: 50, IdleBrightness: 20, Clock: true, Hang: 20 * time.Second}}
	if got := nilCfg.Resolved(); !reflect.DeepEqual(got, want) {
		t.Errorf("nil: %+v", got)
	}
	if got := (&DisplayConfig{}).Resolved(); !reflect.DeepEqual(got, want) {
		t.Errorf("empty: %+v", got)
	}
	got := (&DisplayConfig{Enabled: true, Controller: "sh1106", Bus: ip(0), Address: "0x3d", Rotate180: true,
		Brightness: "high", Invert: true, IdleMinutes: 10, IdleAction: "blank"}).Resolved()
	w := display.Config{Enabled: true, Type: "oled", Nextion: want.Nextion, Controller: "sh1106", Bus: 0, Address: 0x3d, Rotate180: true, Invert: true,
		Contrast: display.ContrastHigh, IdleAfter: 10 * time.Minute, IdleBlank: true}
	if !reflect.DeepEqual(got, w) {
		t.Errorf("set: %+v", got)
	}
	// A bad value never reaches the hardware.
	bad := (&DisplayConfig{Controller: "x", Bus: ip(99), Address: "0x10", Brightness: "z", IdleMinutes: -3}).Resolved()
	if !reflect.DeepEqual(bad, want) {
		t.Errorf("bad values: %+v", bad)
	}
}

func TestDisplayValidate(t *testing.T) {
	cfg := func(d *DisplayConfig) error {
		c := quietConfig()
		c.Station.Display = d
		c.Normalize()
		// The other settings of the test config have their own problems;
		// only the display's count here.
		err := c.Validate()
		if err != nil && !strings.Contains(err.Error(), "display:") {
			return nil
		}
		return err
	}
	if err := cfg(&DisplayConfig{Enabled: true, Controller: " SH1106 ", Address: "0X3D", Brightness: "Low"}); err != nil {
		t.Errorf("valid: %v", err)
	}
	for name, d := range map[string]*DisplayConfig{
		"controller": {Controller: "ssd1309"},
		"bus":        {Bus: ip(32)},
		"address":    {Address: "0x3e"},
		"address2":   {Address: "nope"},
		"brightness": {Brightness: "max"},
		"idle":       {IdleMinutes: 1441},
		"idleneg":    {IdleMinutes: -1},
		"action":     {IdleAction: "off"},
	} {
		err := cfg(d)
		if err == nil || !strings.Contains(err.Error(), "display:") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	c := quietConfig()
	c.Station.Display = &DisplayConfig{Address: " 0x3D "}
	c.Normalize()
	if c.Station.Display.Address != "0x3d" {
		t.Errorf("address %q", c.Station.Display.Address)
	}
}

func TestDisplayConfigJSONOmitsUnset(t *testing.T) {
	c := quietConfig()
	c.Station.Display = &DisplayConfig{Enabled: true}
	b := mustJSON(t, c.Station.Display)
	if string(b) != `{"enabled":true}` {
		t.Errorf("json %s", b)
	}
	if got := c.Clone().Station.Display; got == nil || !got.Enabled {
		t.Error("Clone dropped the display")
	}
}

func TestDisplaySourceSnapshot(t *testing.T) {
	g := newRig(t, quietConfig())
	src := g.e.DisplaySource(func() string { return "192.0.2.7" })
	s := src.Snapshot()
	if s.Callsign != "N0CALL" || s.Status != "No mode" || s.IP != "192.0.2.7" || s.Call != nil {
		t.Errorf("idle %+v", s)
	}
	g.sel(mode.BM, &mode.Target{ID: "91", Slot: 2})
	s = src.Snapshot()
	if s.TG != 91 || s.Mode == "" || s.Status == "" || s.Status == "No mode" {
		t.Errorf("dmr %+v", s)
	}
	g.fake(mode.BM).KeyTalker(mode.Talker{Callsign: "N1CALL", Name: "Test", Target: "91", Since: g.clock()})
	s = src.Snapshot()
	if s.Call == nil || s.Call.Callsign != "N1CALL" || !s.Call.TX || s.Call.TG != 91 || s.Call.Slot != 0 { // no hat: one slot, none named
		t.Errorf("network call %+v", s.Call)
	}
	// With no network the call still shows, and idle says so.
	g.fake(mode.BM).Unkey()
	none := g.e.DisplaySource(func() string { return "" }).Snapshot()
	if none.Status != "No network" || none.Call != nil {
		t.Errorf("no network %+v", none)
	}
}

func TestDisplayCallDirection(t *testing.T) {
	rf := callFrom(mode.BM, "BrandMeister", mode.Talker{Callsign: "N1CALL", Via: "rf", Slot: 1, Target: "9"}, nil, nil)
	if rf.TX || rf.TG != 9 || rf.Slot != 1 {
		t.Errorf("rf %+v", rf)
	}
	id := callFrom(mode.AllStar, "AllStar", mode.Talker{ID: 1234567, Target: "5"}, nil, nil)
	if !id.TX || id.Callsign != "1234567" || id.TG != 0 {
		t.Errorf("network %+v", id)
	}
}

func TestDisplayControl(t *testing.T) {
	g := newRig(t, quietConfig())
	s := NewServer(g.e, ServerOptions{})
	r := do(t, s, OpDisplayStatus, nil)
	if !r.OK || !strings.Contains(string(mustJSON(t, r.Data)), `"address":"0x3c"`) {
		t.Errorf("status %+v", r)
	}
	if r := do(t, s, OpDisplayTest, nil); r.OK {
		t.Error("test without a display runner succeeded")
	}
	fc := &fakeDisplay{}
	s = NewServer(g.e, ServerOptions{Display: fc})
	if r := do(t, s, OpDisplayTest, nil); !r.OK || !fc.tested {
		t.Errorf("test %+v", r)
	}
	fc.err = display.ErrDisabled
	if r := do(t, s, OpDisplayTest, nil); r.OK || !strings.Contains(r.Error, "switched off") {
		t.Errorf("disabled %+v", r)
	}
}

type fakeDisplay struct {
	tested bool
	err    error
}

func (f *fakeDisplay) Status() display.Status { return display.Status{Enabled: true, Found: true} }
func (f *fakeDisplay) Test() error {
	if f.err != nil {
		return f.err
	}
	f.tested = true
	return nil
}

func TestCachedIP(t *testing.T) {
	n := 0
	f := CachedIP(func() string { n++; return "192.0.2.1" }, time.Hour)
	f()
	f()
	if n != 1 {
		t.Errorf("asked %d times", n)
	}
	_ = LocalIP() // must not panic or block
}

func TestNextionResolved(t *testing.T) {
	d := &DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{
		Port: " /dev/ttyUSB0 ", Baud: 115200, Layout: "L2", Brightness: ip(70), IdleBrightness: ip(0), Clock: bp(false), HangSeconds: ip(45)}}
	got := d.Resolved()
	w := display.NextionConfig{Port: "/dev/ttyUSB0", Baud: 115200, Layout: "l2", Brightness: 70, IdleBrightness: 0, Clock: false, Hang: 45 * time.Second}
	if got.Type != "nextion" || !reflect.DeepEqual(got.Nextion, w) || !got.Enabled {
		t.Errorf("got %+v", got)
	}
	bad := (&NextionConfig{Baud: 5, Layout: "x", Brightness: ip(101), IdleBrightness: ip(-1), HangSeconds: ip(0),
		Pages: map[string]display.NextionPage{"ysf": {Page: "YSF"}, "fm": {Page: "FM", Caller: "t0"}}}).Resolved()
	if !reflect.DeepEqual(bad, (&NextionConfig{}).Resolved()) {
		t.Errorf("bad values reach the screen: %+v", bad)
	}
	// L3 HS is L3 at 115200 baud, whatever the speed set.
	for _, b := range []int{0, 9600, 115200} {
		if hs := (&NextionConfig{Baud: b, Layout: "l3hs"}).Resolved(); hs.Layout != display.LayoutL3HS || hs.Baud != 115200 {
			t.Errorf("L3 HS at %d: %+v", b, hs)
		}
	}
	if n := (&NextionConfig{Layout: "N5NZZ"}).Resolved(); n.Layout != display.LayoutN5NZZ || n.Baud != 9600 {
		t.Errorf("N5NZZ: %+v", n)
	}
}

// TestNextionPages: the owner's rows reach the screen whole; a bad row is
// refused by Validate and left out by Resolved.
func TestNextionPages(t *testing.T) {
	row := display.NextionPage{Page: "Link", Caller: "t5", Dest: "t6"}
	got := (&NextionConfig{Pages: map[string]display.NextionPage{"echolink": row, "m17": {Page: "M 17", Caller: "t0"}}}).Resolved()
	if !reflect.DeepEqual(got.Pages, map[string]display.NextionPage{"echolink": row}) {
		t.Errorf("pages: %+v", got.Pages)
	}
	for _, c := range []struct {
		pages map[string]display.NextionPage
		want  string
	}{
		{map[string]display.NextionPage{"echolink": row}, ""},
		{map[string]display.NextionPage{"m17": {Page: "M17", Caller: `t0.txt`}}, "m17: caller box"},
		{map[string]display.NextionPage{"fm": row}, `unknown mode "fm"`},
	} {
		d := &DisplayConfig{Nextion: &NextionConfig{Pages: c.pages}}
		errs := d.Nextion.validate(d, nil)
		switch {
		case c.want == "" && len(errs) > 0:
			t.Errorf("%v: %v", c.pages, errs)
		case c.want != "" && (len(errs) != 1 || !strings.Contains(errs[0].Error(), c.want)):
			t.Errorf("%v: %v, want %q", c.pages, errs, c.want)
		}
	}
}

// TestNextionKind: a call carries its mode's key and destination.
func TestNextionKind(t *testing.T) {
	for m, want := range map[string]string{mode.BM: "dmr", mode.TGIF: "dmr", "dmr:abc": "dmr", mode.AllStar: "allstar",
		mode.EchoLink: "echolink", mode.M17: "m17", mode.EchoTest: "other", mode.RFOnly: ""} {
		if got := nextionKind(m); got != want {
			t.Errorf("%s: %q, want %q", m, got, want)
		}
	}
	c := callFrom(mode.AllStar, "AllStar", mode.Talker{Callsign: "2000"}, &mode.Target{ID: "2001"}, nil)
	if c.Kind != "allstar" || c.Dest != "2001" {
		t.Errorf("allstar: %+v", c)
	}
	c = callFrom(mode.P25, "P25", mode.Talker{Callsign: "N0CALL", Target: "Club net"}, &mode.Target{ID: "10200", Name: "Club net"}, nil)
	if c.Kind != "p25" || c.Dest != "10200" {
		t.Errorf("p25: %+v", c)
	}
}

func TestNextionValidate(t *testing.T) {
	check := func(d *DisplayConfig, preset, dev string) error {
		c := quietConfig()
		c.Station.Display = d
		c.Station.Radio.Preset = preset
		if dev != "" {
			c.Station.Radio.MMDVM = &MMDVMConfig{Device: dev}
		}
		c.Normalize()
		var out []string
		if err := c.Validate(); err != nil {
			for _, line := range strings.Split(err.Error(), "\n") {
				if strings.Contains(line, "display:") {
					out = append(out, line)
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return errors.New(strings.Join(out, "; "))
	}
	nx := func(port string) *DisplayConfig {
		return &DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: port}}
	}
	for _, ok := range []struct {
		d      *DisplayConfig
		preset string
	}{
		{nx("/dev/ttyUSB0"), ""}, {nx("/dev/ttyAMA0"), "shari"}, {nx("modem"), "mmdvm"},
		{&DisplayConfig{Type: "nextion"}, ""}, // off: nothing to check yet
		{&DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB0", HangSeconds: ip(1)}}, ""},
		{&DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB0", HangSeconds: ip(600)}}, ""},
	} {
		if err := check(ok.d, ok.preset, ""); err != nil {
			t.Errorf("%+v: %v", ok.d.Nextion, err)
		}
	}
	for name, c := range map[string]struct {
		d          *DisplayConfig
		preset, dv string
		want       string
	}{
		"no port":    {&DisplayConfig{Enabled: true, Type: "nextion"}, "", "", "choose the port"},
		"empty":      {nx(""), "", "", "choose the port"},
		"modem":      {nx("modem"), "shari", "", "needs the MMDVM radio"},
		"clash":      {nx("/dev/serial0"), "mmdvm", "", "MMDVM modem's port"},
		"clash2":     {nx("/dev/ttyAMA0"), "mmdvm", "/dev/ttyAMA0", "MMDVM modem's port"},
		"path":       {nx("/tmp/x"), "", "", "must be"},
		"baud":       {&DisplayConfig{Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyS0", Baud: 1234}}, "", "", "baud"},
		"layout":     {&DisplayConfig{Type: "nextion", Nextion: &NextionConfig{Layout: "zz"}}, "", "", "layout"},
		"brightness": {&DisplayConfig{Type: "nextion", Nextion: &NextionConfig{Brightness: ip(101)}}, "", "", "0 to 100"},
		"type":       {&DisplayConfig{Type: "lcd"}, "", "", "type"},
		"hang 0":     {&DisplayConfig{Type: "nextion", Nextion: &NextionConfig{HangSeconds: ip(0)}}, "", "", "1 to 600 seconds"},
		"hang 601":   {&DisplayConfig{Type: "nextion", Nextion: &NextionConfig{HangSeconds: ip(601)}}, "", "", "1 to 600 seconds"},
	} {
		err := check(c.d, c.preset, c.dv)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
	// A screen on another port than the modem's is fine on an MMDVM node.
	if err := check(nx("/dev/ttyUSB0"), "mmdvm", "/dev/serial0"); err != nil {
		t.Errorf("another port: %v", err)
	}
}

// fakeList is a radioid list of two people (made-up data).
type fakeList struct{}

func (fakeList) ByID(id uint32) (radioid.User, bool) {
	if id == 1234567 {
		return radioid.User{ID: id, Callsign: "N1CALL", First: "Pat", Last: "Lee", City: "Springfield", State: "IL", Country: "United States"}, true
	}
	return radioid.User{}, false
}

func (fakeList) ByCallsign(c string) (radioid.User, bool) {
	if c == "N2CALL" {
		return radioid.User{ID: 7654321, Callsign: "N2CALL", First: "Sam", City: "Springfield", State: "IL", Country: "United States"}, true
	}
	return radioid.User{}, false
}

func TestDisplayCallResolvesCaller(t *testing.T) {
	look := RadioIDLookup(fakeList{})
	// A DMR ID that is in the list: callsign, name and place.
	c := callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 1234567, Target: "91"}, nil, look)
	if c.Callsign != "N1CALL" || c.Name != "Pat Lee" || c.Place != "Springfield, IL" || c.TG != 91 {
		t.Errorf("by id %+v", c)
	}
	// An ID that is not in the list falls back to the number.
	c = callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 7000001, Target: "91"}, nil, look)
	if c.Callsign != "7000001" || c.Name != "" || c.Place != "" {
		t.Errorf("unknown id %+v", c)
	}
	// A callsign-only talker is looked up by name, with a portable suffix cut.
	c = callFrom(mode.TGIF, "TGIF", mode.Talker{Callsign: "N2CALL/P"}, nil, look)
	if c.Callsign != "N2CALL/P" || c.Name != "Sam" || c.Place != "Springfield, IL" {
		t.Errorf("by callsign %+v", c)
	}
	// What the network sent is kept; only empty fields are filled.
	c = callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 1234567, Callsign: "N3CALL", Name: "Kit"}, nil, look)
	if c.Callsign != "N3CALL" || c.Name != "Kit" || c.Place != "Springfield, IL" {
		t.Errorf("sent fields %+v", c)
	}
	// AllStar is not looked up; no lookup shows the number.
	c = callFrom(mode.AllStar, "AllStar", mode.Talker{ID: 1234567}, nil, look)
	if c.Callsign != "1234567" || c.Name != "" {
		t.Errorf("allstar %+v", c)
	}
	c = callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 1234567}, nil, nil)
	if c.Callsign != "1234567" {
		t.Errorf("no lookup %+v", c)
	}
}

// fakeHamDB is a hamdb.org cache of one person (made-up data).
type fakeHamDB struct{ asked *[]string }

func (f fakeHamDB) Lookup(call string) (hamdb.Info, bool) {
	if f.asked != nil {
		*f.asked = append(*f.asked, call)
	}
	if call == "N4CALL" {
		return hamdb.Info{First: "Kim", Name: "Kim Example", City: "Shelbyville", State: "IL", Country: "United States"}, true
	}
	return hamdb.Info{}, false
}

func TestDisplayCallFromHamDB(t *testing.T) {
	var asked []string
	look := Lookups(RadioIDLookup(fakeList{}), nil, HamDBLookup(fakeHamDB{&asked}))
	// The radioid.net list first.
	c := callFrom(mode.TGIF, "TGIF", mode.Talker{Callsign: "N2CALL"}, nil, look)
	if c.Name != "Sam" {
		t.Errorf("radioid first %+v", c)
	}
	// A callsign it does not know comes from the hamdb.org cache, with the
	// portable part cut.
	c = callFrom(mode.YSF, "YSF", mode.Talker{Callsign: "n4call/p"}, nil, look)
	if c.Callsign != "n4call/p" || c.Name != "Kim Example" || c.First != "Kim" || c.Place != "Shelbyville, IL" ||
		c.City != "Shelbyville" || c.State != "Illinois" || c.Country != "United States" || c.CountryCode != "USA" {
		t.Errorf("hamdb %+v", c)
	}
	// A plain EchoLink callsign is one person and is named.
	c = callFrom(mode.EchoLink, "EchoLink", mode.Talker{Callsign: "N4CALL"}, nil, look)
	if c.Name != "Kim Example" {
		t.Errorf("echolink user %+v", c)
	}
	// An EchoLink link, repeater or conference and an AllStar node are not
	// the person speaking: nothing is looked up.
	asked = nil
	for _, tk := range []struct{ m, call string }{
		{mode.EchoLink, "N4CALL-L"}, {mode.EchoLink, "N4CALL-R"}, {mode.EchoLink, "*EXAMPLE*"}, {mode.AllStar, "N4CALL"},
	} {
		c = callFrom(tk.m, "", mode.Talker{Callsign: tk.call}, nil, look)
		if c.Name != "" || c.Place != "" || c.City != "" || c.Callsign != tk.call {
			t.Errorf("%s %s named %+v", tk.m, tk.call, c)
		}
	}
	if len(asked) != 0 {
		t.Errorf("asked %v", asked)
	}
	// A DMR ID alone is not a callsign: hamdb.org is not asked.
	if _, ok := HamDBLookup(fakeHamDB{&asked})(1234567, ""); ok || len(asked) != 0 {
		t.Errorf("an ID was asked: %v", asked)
	}
	if Lookups(nil, nil) != nil {
		t.Error("Lookups of nothing is not nil")
	}
}

func TestDisplaySourceResolvesTalker(t *testing.T) {
	g := newRig(t, quietConfig())
	src := g.e.DisplaySourceWith(func() string { return "192.0.2.7" }, RadioIDLookup(fakeList{}), nil, nil)
	g.sel(mode.BM, &mode.Target{ID: "91", Slot: 2})
	g.fake(mode.BM).KeyTalker(mode.Talker{ID: 1234567, Target: "91", Since: g.clock()})
	s := src.Snapshot()
	if s.Call == nil || s.Call.Callsign != "N1CALL" || s.Call.Name != "Pat Lee" || s.Call.Place != "Springfield, IL" {
		t.Errorf("call %+v", s.Call)
	}
}

func TestDisplayCallDetails(t *testing.T) {
	look := RadioIDLookup(fakeList{})
	// From the list: the first name, the city, the state in full for a US
	// caller, the country and its alpha-3 code.
	c := callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 1234567, Target: "91"}, nil, look)
	if c.First != "Pat" || c.City != "Springfield" || c.State != "Illinois" || c.Country != "United States" || c.CountryCode != "USA" {
		t.Errorf("details %+v", c)
	}
	// A name or place the network sent is not mixed with the list's.
	c = callFrom(mode.BM, "BrandMeister", mode.Talker{ID: 1234567, Name: "Kit", Place: "Elsewhere"}, nil, look)
	if c.First != "" || c.City != "" || c.Country != "" || c.Name != "Kit" || c.Place != "Elsewhere" {
		t.Errorf("sent name and place %+v", c)
	}
}

func TestDisplaySourceTGNameAndSlots(t *testing.T) {
	g := newRig(t, quietConfig())
	g.e.o.TGName = func(network, tg string) string {
		if network == mode.BM && tg == "91" {
			return "Example TG"
		}
		return ""
	}
	src := g.e.DisplaySourceWith(func() string { return "192.0.2.7" }, RadioIDLookup(fakeList{}), nil, nil)
	g.sel(mode.BM, &mode.Target{ID: "91", Slot: 1})
	g.fake(mode.BM).KeyTalker(mode.Talker{ID: 1234567, Target: "91", Since: g.clock()})
	s := src.Snapshot()
	// No DMR hat with both timeslots here: the call is not on both slots.
	if s.Call == nil || s.Call.TGName != "Example TG" || s.Call.BothSlots || s.Call.First != "Pat" || s.Call.CountryCode != "USA" {
		t.Errorf("call %+v", s.Call)
	}
}

// TestDisplayDestination: the destination is the reflector, talk group or
// node itself on every mode, never a name, whatever the call says it is on.
func TestDisplayDestination(t *testing.T) {
	for _, c := range []struct {
		mode   string
		talker mode.Talker
		target mode.Target
		want   string
	}{
		{mode.M17, mode.Talker{Target: "@ALL"}, mode.Target{ID: "M17-XXX C", Name: "Club"}, "M17-XXX C"},
		{mode.M17, mode.Talker{Target: "N1CALL"}, mode.Target{ID: "M17-XXX C"}, "M17-XXX C"},
		{mode.P25, mode.Talker{Target: "Club"}, mode.Target{ID: "10200", Name: "Club"}, "10200"},
		{mode.YSF, mode.Talker{Target: "Club"}, mode.Target{ID: "192.0.2.1:42000", Name: "Club"}, "192.0.2.1:42000"},
		{mode.YSF, mode.Talker{Target: "12345"}, mode.Target{ID: "12345", Name: "Club"}, "12345"},
		{mode.NXDN, mode.Talker{Target: "9", Via: "rf"}, mode.Target{ID: "65000", Name: "Club"}, "65000"}, // the radio's own talk group
		{mode.DStar, mode.Talker{Target: "REF050 C"}, mode.Target{ID: "REF050 C", Name: "Club"}, "REF050 C"},
		{mode.EchoLink, mode.Talker{Target: "9999"}, mode.Target{ID: "9999", Name: "Club"}, "9999"},
		{mode.AllStar, mode.Talker{Target: "2001"}, mode.Target{ID: "2000", Name: "Club"}, "2001"}, // the node that keyed up
		{mode.AllStar, mode.Talker{Target: "9", Via: "rf"}, mode.Target{ID: "2000"}, "2000"},
		{mode.EchoLink, mode.Talker{Target: "9", Via: "rf"}, mode.Target{ID: "9999"}, "9999"},
	} {
		tg := c.target
		c.talker.Callsign = "N0CALL"
		if got := callFrom(c.mode, "", c.talker, &tg, nil).Dest; got != c.want {
			t.Errorf("%s call on %q: %q, want %q", c.mode, c.talker.Target, got, c.want)
		}
	}
	if got := callFrom(mode.M17, "", mode.Talker{Target: "M17-XXX C"}, nil, nil).Dest; got != "M17-XXX C" {
		t.Errorf("no link: %q", got)
	}
}

// TestDisplayDestName: the name is the favorite's first, then the lists',
// then the one the link came with.
func TestDisplayDestName(t *testing.T) {
	g := newRig(t, quietConfig())
	favs := map[string]string{"bm 91": "My net", "m17 M17-XXX C": "Club", "allstar 2000": "My hub"}
	asked := 0
	g.e.o.FavoriteName = func(m, id string) string { return favs[m+" "+id] }
	g.e.o.TGName = func(_, tg string) string { return map[string]string{"91": "World-wide", "93": "North America"}[tg] }
	g.e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		asked++
		switch m + " " + ref {
		case "ysf 12345":
			return mode.Target{ID: ref, Name: "Test Link"}, true
		case "dstar REF050 C":
			return mode.Target{ID: ref, Name: "Test City"}, true
		case "m17 M17-XXX C", "m17 M17-XXX D":
			return mode.Target{ID: ref, Name: "M17-XXX"}, true
		}
		return mode.Target{}, false
	}
	s := &displaySource{e: g.e, nodes: func(n string) (Person, bool) {
		return Person{Callsign: "N1CALL", Name: "Test hub"}, n == "2000" || n == "2001"
	}}
	for _, c := range []struct{ mode, id, link, want string }{
		{mode.BM, "91", "World-wide", "My net"}, {mode.BM, "93", "", "North America"}, {mode.BM, "94", "", ""},
		{"dmr:abc", "94", "From the link", "From the link"},
		{mode.M17, "M17-XXX C", "", "Club"}, {mode.M17, "M17-XXX D", "M17-XXX", ""},
		{mode.YSF, "12345", "Old name", "Test Link"}, {mode.P25, "10200", "From the link", "From the link"}, {mode.P25, "10200", "10200", ""},
		{mode.DStar, "REF050 C", "", "Test City"},
		{mode.AllStar, "2000", "", "My hub"}, {mode.AllStar, "2001", "", "Test hub"},
		{mode.EchoLink, "9999", "*ECHOTEST*", "*ECHOTEST*"},
	} {
		if got := s.call(c.mode, "", mode.Talker{Callsign: "N0CALL", Target: c.id}, &mode.Target{ID: c.id, Name: c.link}); got.TGName != c.want {
			t.Errorf("%s %s: %q, want %q", c.mode, c.id, got.TGName, c.want)
		}
	}
	// The host lists are files: not read again for every status update.
	n := asked
	for range 3 {
		s.call(mode.YSF, "", mode.Talker{Callsign: "N0CALL"}, &mode.Target{ID: "12345"})
	}
	if asked != n {
		t.Errorf("the list was read %d times more", asked-n)
	}
}

// TestDisplayBothSlots: a DMR call is on both slots (BothSlots) only on a
// duplex hat; a simplex hat's calls are on TS2 and the Nextion shows them
// in the TS2 boxes.
func TestDisplayBothSlots(t *testing.T) {
	for _, duplex := range []bool{true, false} {
		r := newDropRig(t, duplex, "")
		src := r.e.DisplaySourceWith(func() string { return "192.0.2.7" }, nil, nil, nil)
		r.fake.KeyTalker(mode.Talker{Callsign: "N0CALL", Target: "91", Slot: 1, Since: time.Now()})
		s := src.Snapshot()
		if s.Call == nil || s.Call.BothSlots != duplex {
			t.Errorf("duplex %v: call %+v", duplex, s.Call)
		}
	}
}

// TestDisplaySplit: in Split the call that started last on either timeslot
// shows, on the radio's slot, on every display. Only the Nextion's N5NZZ
// layout has the calls of every mode on the DMR page.
func TestDisplaySplit(t *testing.T) {
	for _, d := range []DisplayConfig{
		{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB9", Layout: "n5nzz"}},
		{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB9", Layout: "l3"}},
		{Enabled: true, Type: "oled"},
		{Enabled: true, Type: "oled", Nextion: &NextionConfig{Layout: "n5nzz"}}, // the layout of a screen not in use
	} {
		e, _, f := splitEngine(t, nil, func(c *Config) { c.Station.Display = &d })
		ctx := context.Background()
		if err := e.SelectSlot(ctx, 1, mode.M17, &mode.Target{ID: "M17-XXX C"}); err != nil {
			t.Fatal(err)
		}
		if err := e.SelectSlot(ctx, 2, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
			t.Fatal(err)
		}
		src := e.DisplaySourceWith(func() string { return "192.0.2.7" }, nil, nil, nil)
		if s := src.Snapshot(); s.Call != nil {
			t.Fatalf("%+v: idle %+v", d, s.Call)
		}
		onDMR, at := d.Type == "nextion" && d.Nextion.Layout == "n5nzz", time.Now()
		ts1 := func(when string) {
			t.Helper()
			c := src.Snapshot().Call
			if c == nil || c.Callsign != "N0CALL" || c.Slot != 1 || c.OnDMRPage != onDMR || c.Kind != display.NxM17 || c.Dest != "M17-XXX C" {
				t.Errorf("%+v: %s: %+v", d, when, c)
			}
		}
		f[mode.M17].KeyTalker(mode.Talker{Callsign: "N0CALL", Since: at})
		ts1("TS1 call")
		// The network carries this one on its TS1; the radio has it on TS2.
		f[mode.TGIF].KeyTalker(mode.Talker{Callsign: "N1CALL", Target: "91", Slot: 1, Since: at.Add(time.Second)})
		c := src.Snapshot().Call
		if c == nil || c.Callsign != "N1CALL" || c.TG != 91 || c.Slot != 2 || !c.BothSlots || c.OnDMRPage != onDMR {
			t.Errorf("%+v: TS2 call %+v", d, c)
		}
		f[mode.TGIF].Unkey() // TS1's call, still on, shows again
		ts1("after TS2's call")
	}
}

// TestNextionNotOnModulePort: a Nextion port that is the radio module's
// hand-set serial port is refused; the module's automatic choices and other
// radios are not checked.
func TestNextionNotOnModulePort(t *testing.T) {
	check := func(preset, sa818Port, k4Port string) error {
		c := quietConfig()
		c.Station.Display = &DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB1"}}
		c.Station.Radio.Preset = preset
		c.Station.Radio.SA818Port = sa818Port
		if k4Port != "" {
			c.Station.Radio.K4H818 = &K4H818Config{Port: k4Port}
		}
		c.Normalize()
		return c.Validate()
	}
	for _, p := range []string{"", "shari", "shari-usb", "shari-pihat", "sa818"} {
		if err := check(p, "/dev/ttyUSB1", ""); err == nil || !strings.Contains(err.Error(), "radio module's serial port") {
			t.Errorf("%q: error %v", p, err)
		}
	}
	if err := check("k4h818-usb", "", "/dev/ttyUSB1"); err == nil || !strings.Contains(err.Error(), "radio module's serial port") {
		t.Errorf("k4h818-usb: error %v", err)
	}
	for _, c := range []struct{ preset, sa, k4 string }{
		{"shari-usb", "/dev/ttyUSB0", ""}, {"shari-usb", "usb", ""}, {"shari-pihat", "uart", ""}, {"", "auto", ""},
		{"uri", "/dev/ttyUSB1", ""}, {"none", "/dev/ttyUSB1", ""}, {"k4h818-usb", "/dev/ttyUSB1", "usb"},
	} {
		if err := check(c.preset, c.sa, c.k4); err != nil && strings.Contains(err.Error(), "radio module's serial port") {
			t.Errorf("%+v: refused: %v", c, err)
		}
	}
}

// fakeNodes is an AllStar node list of one hub (made-up data).
type fakeNodes struct{}

func (fakeNodes) Lookup(node string) (nodelist.Info, bool) {
	if node == "2000" {
		return nodelist.Info{Node: node, Callsign: "N0CALL Pat", Description: "Example Hub", Location: "Springfield, IL"}, true
	}
	return nodelist.Info{}, false
}

func TestDisplayAllStarNode(t *testing.T) {
	s := &displaySource{look: RadioIDLookup(fakeList{}), nodes: AllStarLookup(fakeNodes{})}
	// The node only knows which node keyed up: the caller line gets the
	// node's callsign, the name and place its description and location.
	c := s.call(mode.AllStar, "AllStar", mode.Talker{Callsign: "2000", Name: "2000", Target: "2000"}, nil)
	if c.Callsign != "N0CALL" || c.Name != "Example Hub" || c.Place != "Springfield, IL" || c.First != "" || c.City != "" {
		t.Errorf("known node %+v", c)
	}
	// A name the target already had (a favorite's label) is kept.
	c = s.call(mode.AllStar, "AllStar", mode.Talker{Callsign: "2000", Name: "Net hub", Target: "2000"}, nil)
	if c.Callsign != "N0CALL" || c.Name != "Net hub" {
		t.Errorf("labelled node %+v", c)
	}
	// A node the list does not have, or no list: the number, as before.
	c = s.call(mode.AllStar, "AllStar", mode.Talker{Callsign: "29999", Target: "29999"}, nil)
	if c.Callsign != "29999" || c.Name != "" {
		t.Errorf("unknown node %+v", c)
	}
	s.nodes = nil
	c = s.call(mode.AllStar, "AllStar", mode.Talker{Callsign: "2000", Target: "2000"}, nil)
	if c.Callsign != "2000" || c.Name != "" {
		t.Errorf("no list %+v", c)
	}
	// Other modes are not looked up in the node list.
	s.nodes = AllStarLookup(fakeNodes{})
	c = s.call(mode.EchoLink, "EchoLink", mode.Talker{Callsign: "2000", Target: "2000"}, nil)
	if c.Callsign != "2000" {
		t.Errorf("echolink %+v", c)
	}
	// A station's name gives the screen no first name: an AllStar node and
	// an EchoLink link or conference are stations, a plain callsign is not.
	for _, tc := range []struct {
		mode, call string
		station    bool
	}{
		{mode.AllStar, "2000", true}, {mode.EchoLink, "N0CALL-L", true}, {mode.EchoLink, "*EXAMPLE*", true},
		{mode.EchoLink, "N0CALL", false}, {mode.YSF, "N0CALL", false},
	} {
		if c = s.call(tc.mode, tc.mode, mode.Talker{Callsign: tc.call, Target: "1"}, nil); c.Station != tc.station {
			t.Errorf("%s %s: station %v", tc.mode, tc.call, c.Station)
		}
	}
}

type fakeNXDNList struct{}

func (fakeNXDNList) ByID(id uint32) (radioid.User, bool) {
	if id == 1234567 || id == 4321 {
		return radioid.User{ID: id, Callsign: "N5NXDN", First: "Kim", Last: "Lee", City: "Anytown", State: "OH", Country: "United States"}, true
	}
	return radioid.User{}, false
}

func (fakeNXDNList) ByCallsign(string) (radioid.User, bool) { return radioid.User{}, false }

// The NXDN mode names an ID from the NXDN list, never from the DMR list, and
// a caller with a callsign by that callsign alone.
func TestDisplayCallNXDN(t *testing.T) {
	look := NXDNLookups(RadioIDLookup(fakeList{}), RadioIDLookup(fakeNXDNList{}))
	if c := callFrom(mode.NXDN, "NXDN", mode.Talker{ID: 4321, Target: "65000"}, nil, look); c.Callsign != "N5NXDN" || c.Name != "Kim Lee" {
		t.Errorf("NXDN ID: %+v", c)
	}
	// 1234567 is N1CALL in the DMR list: on NXDN it is the NXDN list's.
	if c := callFrom(mode.NXDN, "NXDN", mode.Talker{ID: 1234567}, nil, look); c.Callsign != "N5NXDN" {
		t.Errorf("NXDN ID also a DMR ID: %+v", c)
	}
	// A DMR radio on the NXDN mode: its callsign, with the node's DMR ID.
	if c := callFrom(mode.NXDN, "NXDN", mode.Talker{ID: 4321, Callsign: "N2CALL"}, nil, look); c.Callsign != "N2CALL" || c.Name != "Sam" {
		t.Errorf("NXDN callsign: %+v", c)
	}
	// No NXDN list: the number.
	look = NXDNLookups(RadioIDLookup(fakeList{}), nil)
	if c := callFrom(mode.NXDN, "NXDN", mode.Talker{ID: 1234567}, nil, look); c.Callsign != "1234567" || c.Name != "" {
		t.Errorf("no NXDN list: %+v", c)
	}
}
