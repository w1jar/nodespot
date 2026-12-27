package radio

import (
	"reflect"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/radio/cm108"
)

func ptr[T any](v T) *T { return &v }

func TestPresetDefaults(t *testing.T) {
	tests := []struct {
		preset Preset
		want   Interface
	}{
		{PresetSHARIUSB, Interface{Preset: PresetSHARIUSB, Audio: true, PTTPin: 3, COS: "gpio2", CTCSS: "none", COSLED: 4, DefaultRxBoostOff: true, SA818: true, SA818Port: "usb"}},
		{PresetSHARIPiHat, Interface{Preset: PresetSHARIPiHat, Audio: true, PTTPin: 3, COS: "gpio2", CTCSS: "none", COSLED: 4, DefaultRxBoostOff: true, SA818: true, SA818Port: "uart"}},
		{PresetSA818, Interface{Preset: PresetSA818, Audio: true, PTTPin: 3, COS: "gpio2", CTCSS: "none", DefaultRxBoostOff: true, SA818: true, SA818Port: "auto"}},
		// The legacy name is the SHARI USB, unchanged.
		{PresetLegacySHARI, Interface{Preset: PresetSHARIUSB, Audio: true, PTTPin: 3, COS: "gpio2", CTCSS: "none", COSLED: 4, DefaultRxBoostOff: true, SA818: true, SA818Port: "usb"}},
		{PresetURI, Interface{Preset: PresetURI, Audio: true, PTTPin: 3, COS: "gpio2", COSActiveLow: true, CTCSS: "none"}},
		{PresetNone, Interface{Preset: PresetNone, COS: "none", CTCSS: "none"}},
	}
	for _, tc := range tests {
		got, err := Resolve(tc.preset, Overrides{}, false)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %+v, %v; want %+v", tc.preset, got, err, tc.want)
		}
	}
}

func TestResolveAuto(t *testing.T) {
	got, err := Resolve(PresetAuto, Overrides{}, true)
	if err != nil || got.Preset != PresetSHARI || !got.SA818 {
		t.Errorf("auto with a SHARI: %+v, %v", got, err)
	}
	got, err = Resolve(PresetAuto, Overrides{}, false)
	if err != nil || got.Preset != PresetNone || got.Audio || got.SA818 {
		t.Errorf("auto without one: %+v, %v", got, err)
	}
}

func TestResolveOverrides(t *testing.T) {
	got, err := Resolve(PresetURI, Overrides{
		PTTPin: 4, PTTActiveLow: ptr(true), COS: "gpio1", COSActiveLow: ptr(false),
		CTCSS: "gpio2", CTCSSActiveLow: ptr(true), SA818: ptr(true),
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := Interface{Preset: PresetURI, Audio: true, PTTPin: 4, PTTActiveLow: true, COS: "gpio1",
		CTCSS: "gpio2", CTCSSActiveLow: true, SA818: true}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// An explicit false overrides a preset's true, and unset keeps it.
	got, _ = Resolve(PresetURI, Overrides{COSActiveLow: ptr(false)}, false)
	if got.COSActiveLow {
		t.Error("explicit false did not override the URI preset")
	}
	got, _ = Resolve(PresetSHARI, Overrides{SA818: ptr(false)}, false)
	if got.SA818 {
		t.Error("SA818 override ignored")
	}
	// The mmdvm and none presets ignore overrides.
	if got, err := Resolve(PresetMMDVM, Overrides{PTTPin: 9, COS: "bogus"}, false); err != nil ||
		got.Preset != PresetMMDVM || got.Audio || got.PTTPin != 0 {
		t.Errorf("mmdvm with overrides: %+v, %v", got, err)
	}
	got, err = Resolve(PresetNone, Overrides{PTTPin: 9, COS: "bogus"}, false)
	if err != nil || got.Audio || got.PTTPin != 0 {
		t.Errorf("none: %+v, %v", got, err)
	}
}

func TestResolveErrors(t *testing.T) {
	tests := []struct {
		name string
		p    Preset
		ov   Overrides
		want string
	}{
		{"unknown preset", "pi", Overrides{}, "unknown radio preset"},
		{"pin too high", PresetURI, Overrides{PTTPin: 5}, "PTT pin"},
		{"bad cos", PresetURI, Overrides{COS: "gpio9"}, "COS source"},
		{"bad ctcss", PresetURI, Overrides{CTCSS: "always"}, "CTCSS source"},
		{"ptt on cos pin", PresetURI, Overrides{PTTPin: 2}, "cannot be both"},
		{"cos on ptt pin", PresetSHARI, Overrides{COS: "gpio3"}, "cannot be both"},
		{"ctcss on ptt pin", PresetSHARI, Overrides{CTCSS: "gpio3"}, "cannot be both"},
		{"cos and ctcss share", PresetSHARI, Overrides{CTCSS: "gpio2"}, "cannot both use"},
	}
	for _, tc := range tests {
		_, err := Resolve(tc.p, tc.ov, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestOverridesEqual(t *testing.T) {
	a := Overrides{PTTPin: 3, COSActiveLow: ptr(true)}
	if !a.Equal(Overrides{PTTPin: 3, COSActiveLow: ptr(true)}) {
		t.Error("equal sets differ")
	}
	for _, b := range []Overrides{{}, {PTTPin: 3}, {PTTPin: 3, COSActiveLow: ptr(false)}, {PTTPin: 4, COSActiveLow: ptr(true)}, {PTTPin: 3, COSActiveLow: ptr(true), COS: "gpio1"}} {
		if a.Equal(b) {
			t.Errorf("%+v equals %+v", a, b)
		}
	}
}

func TestPresetList(t *testing.T) {
	var names []Preset
	for _, p := range Presets() {
		names = append(names, p.Name)
		if p.Title == "" || p.Description == "" {
			t.Errorf("%s has no title or description", p.Name)
		}
		if _, err := Resolve(p.Name, Overrides{}, false); err != nil {
			t.Errorf("%s does not resolve: %v", p.Name, err)
		}
	}
	if !reflect.DeepEqual(names, []Preset{PresetSHARIUSB, PresetSHARIPiHat, PresetSA818, PresetK4H818USB, PresetK4H818PiHat, PresetURI, PresetMMDVM, PresetNone}) {
		t.Errorf("names = %v", names)
	}
	if _, ok := LookupPreset("x"); ok {
		t.Error("found a preset that does not exist")
	}
	for _, p := range Presets() {
		if (p.Group == SA818Group) != IsSA818Board(p.Name) || (p.Group == K4H818Group) != IsK4H818Board(p.Name) {
			t.Errorf("%s: group %q", p.Name, p.Group)
		}
		if p.Defaults.K4H818 != IsK4H818Board(p.Name) || (p.Defaults.K4H818 && p.Defaults.SA818) {
			t.Errorf("%s: K4H818 %v, SA818 %v", p.Name, p.Defaults.K4H818, p.Defaults.SA818)
		}
	}
	if p, ok := LookupPreset(PresetLegacySHARI); !ok || p.Name != PresetSHARIUSB {
		t.Errorf("legacy shari: %+v, %v", p, ok)
	}
}

func TestLegacyAlias(t *testing.T) {
	if Canonical("shari") != PresetSHARIUSB || Canonical(PresetURI) != PresetURI || Canonical("") != "" {
		t.Error("Canonical")
	}
	if !IsSA818Board("shari") || IsSA818Board(PresetURI) || IsSA818Board(PresetNone) {
		t.Error("IsSA818Board")
	}
	// An old config with overrides resolves exactly as the SHARI USB does.
	ov := Overrides{PTTActiveLow: ptr(true), COSActiveLow: ptr(true)}
	a, err1 := Resolve("shari", ov, false)
	b, err2 := Resolve(PresetSHARIUSB, ov, false)
	if err1 != nil || err2 != nil || a != b || a.Preset != PresetSHARIUSB {
		t.Errorf("legacy %+v %v, current %+v %v", a, err1, b, err2)
	}
}

func TestResolveAutoGuess(t *testing.T) {
	for _, auto := range []Preset{PresetSHARIUSB, PresetSHARIPiHat, PresetNone} {
		got, err := ResolveAuto(PresetAuto, Overrides{}, auto)
		if err != nil || got.Preset != auto {
			t.Errorf("auto as %s: %+v, %v", auto, got, err)
		}
	}
	if got, _ := ResolveAuto(PresetAuto, Overrides{}, ""); got.Preset != PresetNone {
		t.Errorf("auto with no guess: %+v", got)
	}
	// A chosen preset ignores the guess.
	if got, _ := ResolveAuto(PresetURI, Overrides{}, PresetSHARIPiHat); got.Preset != PresetURI {
		t.Errorf("chosen preset: %+v", got)
	}
}

func TestResolvePort(t *testing.T) {
	tests := []struct {
		p    Preset
		port string
		want string
	}{
		{PresetSHARIUSB, "", "usb"},
		{PresetSHARIUSB, "auto", "usb"},
		{PresetSHARIUSB, "/dev/ttyUSB1", "/dev/ttyUSB1"},
		{PresetSHARIPiHat, "", "uart"},
		{PresetSHARIPiHat, "/dev/ttyAMA0", "/dev/ttyAMA0"},
		{PresetSA818, "", "auto"},
		{PresetSA818, "uart", "uart"},
		{PresetSA818, "usb", "usb"},
		{PresetNone, "uart", ""},
	}
	for _, tc := range tests {
		got, err := Resolve(tc.p, Overrides{SA818Port: tc.port}, false)
		if err != nil || got.SA818Port != tc.want {
			t.Errorf("%s with %q: %q, %v; want %q", tc.p, tc.port, got.SA818Port, err, tc.want)
		}
	}
	if (Overrides{SA818Port: "usb"}).Equal(Overrides{SA818Port: "uart"}) {
		t.Error("Equal ignores the port")
	}
}

func TestInterfaceSquelch(t *testing.T) {
	// The generic SA818 board starts from the SHARI's polarity, and its
	// polarity choice is carrierfrom=usb (cosActiveLow) or usbinvert.
	gen, _ := Resolve(PresetSA818, Overrides{}, false)
	if !gen.Squelch().Carrier(0x02) || gen.Squelch().Carrier(0x00) {
		t.Error("generic SA818 default squelch")
	}
	gen, _ = Resolve(PresetSA818, Overrides{COSActiveLow: ptr(true)}, false)
	if gen.Squelch().Carrier(0x02) || !gen.Squelch().Carrier(0x00) {
		t.Error("generic SA818 with carrierfrom=usb")
	}
	in, _ := Resolve(PresetSHARI, Overrides{}, false)
	// SHARI: carrier present when GPIO2 is high.
	if !in.Squelch().Carrier(0x02) || in.Squelch().Carrier(0x00) {
		t.Error("SHARI squelch")
	}
	uri, _ := Resolve(PresetURI, Overrides{}, false)
	// URI: present when GPIO2 is low.
	if uri.Squelch().Carrier(0x02) || !uri.Squelch().Carrier(0x00) {
		t.Error("URI squelch")
	}
	if uri.Squelch().COS != cm108.SourceGPIO2 {
		t.Error("COS source")
	}
}

func TestSHARILEDAndBoostDefaults(t *testing.T) {
	for _, tc := range []struct {
		p   Preset
		led int
		off bool
	}{
		{PresetSHARIUSB, 4, true}, {PresetSHARIPiHat, 4, true}, {PresetSA818, 0, true}, {PresetURI, 0, false}, {PresetNone, 0, false},
	} {
		in, err := Resolve(tc.p, Overrides{}, false)
		if err != nil {
			t.Fatal(err)
		}
		if in.COSLED != tc.led || in.DefaultRxBoostOff != tc.off {
			t.Errorf("%s: led %d boostOff %v, want %d %v", tc.p, in.COSLED, in.DefaultRxBoostOff, tc.led, tc.off)
		}
	}
	// A pin moved onto the LED's pin wins: the LED is dropped, not an error.
	for _, ov := range []Overrides{{PTTPin: 4}, {COS: "gpio4"}, {CTCSS: "gpio4"}} {
		in, err := Resolve(PresetSHARIUSB, ov, false)
		if err != nil || in.COSLED != 0 {
			t.Errorf("%+v: led %d, err %v", ov, in.COSLED, err)
		}
	}
	if err := (Interface{Audio: true, PTTPin: 3, COS: "gpio2", CTCSS: "none", COSLED: 5}).Validate(); err == nil {
		t.Error("LED pin 5 accepted")
	}
}

func TestPiHatDescriptionsSaySHARIPiXXIsUSB(t *testing.T) {
	usb, _ := LookupPreset(PresetSHARIUSB)
	hat, _ := LookupPreset(PresetSHARIPiHat)
	if hat.Title != "SHARI PiHat" {
		t.Errorf("title %q", hat.Title)
	}
	for _, w := range []string{"Pi3U", "Pi4V", "PiXX"} {
		if !strings.Contains(usb.Description, w) || !strings.Contains(hat.Description, w) {
			t.Errorf("missing %q", w)
		}
	}
	for _, w := range []string{"PiHat Neo", "Unistorm", "52Pi"} {
		if !strings.Contains(hat.Description, w) {
			t.Errorf("PiHat description lacks %q", w)
		}
	}
}

func TestK4H818Presets(t *testing.T) {
	usb, err := Resolve(PresetK4H818USB, Overrides{}, false)
	if err != nil || !usb.K4H818 || usb.SA818 || usb.K4H818Port != "usb" || usb.K4H818Reset != "dtr" || usb.PTTPin != 3 || usb.COSLED != 0 {
		t.Fatalf("usb: %+v %v", usb, err)
	}
	pihat, _ := Resolve(PresetK4H818PiHat, Overrides{}, false)
	if usb.K4H818Untested() || !pihat.K4H818Untested() {
		t.Fatalf("untested: USB %v, PiHat %v", usb.K4H818Untested(), pihat.K4H818Untested())
	}
	for _, in := range []Interface{usb, pihat} {
		if in.COS != cm108.SourceGPIO2 || in.COSActiveLow || in.CTCSS != cm108.SourceNone || in.CTCSSActiveLow {
			t.Errorf("COS/CTCSS defaults: %+v", in)
		}
	}
	for _, id := range []Preset{PresetK4H818USB, PresetK4H818PiHat} {
		for _, p := range Presets() {
			if p.Name == id && (p.Group != "K4H818 (Experimental)" || !strings.Contains(p.Description, "xperimental") ||
				strings.Contains(p.Description, "untested") != p.Defaults.K4H818Untested()) {
				t.Errorf("%s: group %q desc %q", id, p.Group, p.Description)
			}
		}
	}
	hat, err := Resolve(PresetK4H818PiHat, Overrides{K4H818Port: "/dev/ttyS0", K4H818Reset: "auto"}, false)
	if err != nil || hat.K4H818Port != "/dev/ttyS0" || hat.K4H818Reset != "gpio19" {
		t.Fatalf("pihat: %+v %v", hat, err)
	}
	if _, err := Resolve(PresetK4H818USB, Overrides{K4H818Reset: "rts"}, false); err == nil {
		t.Fatal("accepted reset rts")
	}
	if _, err := Resolve(PresetK4H818USB, Overrides{SA818: ptr(true)}, false); err == nil {
		t.Fatal("accepted an SA818 on a K4H818 board")
	}
	// The K4H818 overrides do nothing on an SA818 board.
	sh, _ := Resolve(PresetSHARIUSB, Overrides{K4H818Port: "uart"}, false)
	if sh.K4H818 || sh.K4H818Port != "" {
		t.Fatalf("shari: %+v", sh)
	}
	if !(Overrides{K4H818Port: "usb"}).Equal(Overrides{K4H818Port: "usb"}) || (Overrides{K4H818Reset: "dtr"}).Equal(Overrides{}) {
		t.Fatal("Equal ignores the K4H818 overrides")
	}
}
