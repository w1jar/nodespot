package node

import (
	"errors"
	"strings"
	"testing"
	"time"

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
	if s.Call == nil || s.Call.Callsign != "N1CALL" || !s.Call.TX || s.Call.TG != 91 || s.Call.Slot != 2 {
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
	rf := callFrom(mode.BM, "BrandMeister", mode.Talker{Callsign: "N1CALL", Via: "rf", Slot: 1, Target: "9"}, nil)
	if rf.TX || rf.TG != 9 || rf.Slot != 1 {
		t.Errorf("rf %+v", rf)
	}
	id := callFrom(mode.AllStar, "AllStar", mode.Talker{ID: 1234567, Target: "5"}, nil)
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
