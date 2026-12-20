package node

import (
	"errors"
	"github.com/w1jar/nodespot/internal/radioid"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestDisplayConfigDefaults(t *testing.T) {
	var nilCfg *DisplayConfig
	want := display.Config{Type: "oled", Controller: "ssd1306", Bus: 1, Address: 0x3c, Contrast: display.ContrastMedium,
		Nextion: display.NextionConfig{Baud: 9600, Layout: "standard", Brightness: 50, IdleBrightness: 20, Clock: true}}
	if got := nilCfg.Resolved(); got != want {
		t.Errorf("nil: %+v", got)
	}
	if got := (&DisplayConfig{}).Resolved(); got != want {
		t.Errorf("empty: %+v", got)
	}
	got := (&DisplayConfig{Enabled: true, Controller: "sh1106", Bus: ip(0), Address: "0x3d", Rotate180: true,
		Brightness: "high", Invert: true, IdleMinutes: 10, IdleAction: "blank"}).Resolved()
	w := display.Config{Enabled: true, Type: "oled", Nextion: want.Nextion, Controller: "sh1106", Bus: 0, Address: 0x3d, Rotate180: true, Invert: true,
		Contrast: display.ContrastHigh, IdleAfter: 10 * time.Minute, IdleBlank: true}
	if got != w {
		t.Errorf("set: %+v", got)
	}
	// A bad value never reaches the hardware.
	bad := (&DisplayConfig{Controller: "x", Bus: ip(99), Address: "0x10", Brightness: "z", IdleMinutes: -3}).Resolved()
	if bad != want {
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
		Port: " /dev/ttyUSB0 ", Baud: 115200, Layout: "L2", Brightness: ip(70), IdleBrightness: ip(0), Clock: bp(false)}}
	got := d.Resolved()
	w := display.NextionConfig{Port: "/dev/ttyUSB0", Baud: 115200, Layout: "l2", Brightness: 70, IdleBrightness: 0, Clock: false}
	if got.Type != "nextion" || got.Nextion != w || !got.Enabled {
		t.Errorf("got %+v", got)
	}
	bad := (&NextionConfig{Baud: 5, Layout: "x", Brightness: ip(101), IdleBrightness: ip(-1)}).Resolved()
	if bad != (&NextionConfig{}).Resolved() {
		t.Errorf("bad values reach the screen: %+v", bad)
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
	src := g.e.DisplaySourceWith(func() string { return "192.0.2.7" }, RadioIDLookup(fakeList{}))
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
	src := g.e.DisplaySourceWith(func() string { return "192.0.2.7" }, RadioIDLookup(fakeList{}))
	g.sel(mode.BM, &mode.Target{ID: "91", Slot: 1})
	g.fake(mode.BM).KeyTalker(mode.Talker{ID: 1234567, Target: "91", Since: g.clock()})
	s := src.Snapshot()
	// No DMR hat with both timeslots here: the call is not on both slots.
	if s.Call == nil || s.Call.TGName != "Example TG" || s.Call.BothSlots || s.Call.First != "Pat" || s.Call.CountryCode != "USA" {
		t.Errorf("call %+v", s.Call)
	}
}

// TestDisplayBothSlots: a DMR call is on both slots (BothSlots) only on a
// duplex hat; a simplex hat's calls are on TS2 and the Nextion shows them
// in the TS2 boxes.
func TestDisplayBothSlots(t *testing.T) {
	for _, duplex := range []bool{true, false} {
		r := newDropRig(t, duplex, "")
		src := r.e.DisplaySourceWith(func() string { return "192.0.2.7" }, nil)
		r.fake.KeyTalker(mode.Talker{Callsign: "N0CALL", Target: "91", Slot: 1, Since: time.Now()})
		s := src.Snapshot()
		if s.Call == nil || s.Call.BothSlots != duplex {
			t.Errorf("duplex %v: call %+v", duplex, s.Call)
		}
	}
}
