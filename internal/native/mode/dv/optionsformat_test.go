package dv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func fmtSettings(format string, statics string, opts string) mode.Settings {
	v := map[string]string{}
	if format != "" {
		v[KeyOptionsFormat] = format
	}
	if statics != "" {
		v[KeyStatics] = statics
	}
	if opts != "" {
		v[KeyOptions] = opts
	}
	return mode.Settings{Values: v}
}

func TestMasterOptionsFormats(t *testing.T) {
	nine := ""
	wantNine := "TS1="
	for i := 1; i <= 9; i++ {
		if i > 1 {
			nine += ","
			wantNine += ","
		}
		nine += fmt.Sprintf("1:%d", 100+i)
		wantNine += fmt.Sprint(100 + i)
	}
	cases := []struct {
		name         string
		duplex       bool
		s            mode.Settings
		plus, freedm string
	}{
		{"none", true, fmtSettings("", "", ""), "", ""},
		{"one slot only", true, fmtSettings("", "2:23426,2:2350", ""), "TS2_1=2350;TS2_2=23426", "TS2=2350,23426;"},
		{"both slots", true, fmtSettings("", "1:91,1:3100,2:23426", ""), "TS1_1=91;TS1_2=3100;TS2_1=23426", "TS1=91,3100;TS2=23426;"},
		{"simplex all on TS2", false, fmtSettings("", "1:91,2:23426", ""), "TS2_1=91;TS2_2=23426", "TS2=91,23426;"},
		{"nine", true, fmtSettings("", nine, ""), "", wantNine + ";"},
		{"relink and userlink", true, fmtSettings("", "2:9", "options=RelinkTime=30;UserLink=1;Foo=bar"),
			"TS2_1=9;RelinkTime=30;UserLink=1;Foo=bar", "TS2=9;TIMER=30;Foo=bar;"},
		{"no statics, relink only", true, fmtSettings("", "", "options=RelinkTime=15"), "RelinkTime=15", "TIMER=15;"},
	}
	for _, tc := range cases {
		plus, err := MasterOptions(tc.duplex, 0, tc.s)
		if err != nil {
			t.Fatal(err)
		}
		if tc.name != "nine" && plus != tc.plus {
			t.Errorf("%s dmrplus: got %q, want %q", tc.name, plus, tc.plus)
		}
		fs := tc.s.Clone()
		if fs.Values == nil {
			fs.Values = map[string]string{}
		}
		fs.Values[KeyOptionsFormat] = OptionsFreeDMR
		got, err := MasterOptions(tc.duplex, 0, fs)
		if err != nil || got != tc.freedm && tc.name != "nine" {
			t.Errorf("%s freedmr: got %q (%v), want %q", tc.name, got, err, tc.freedm)
		}
		if tc.name == "nine" && got != wantNine+";" {
			t.Errorf("nine freedmr: got %q", got)
		}
	}
}

func TestFreeSTARPresetUsesFreeDMR(t *testing.T) {
	p, _ := PresetByID(PresetFreeSTAR)
	if p.Settings().Get(KeyOptionsFormat, "") != OptionsFreeDMR {
		t.Fatal("the FreeSTAR preset must use the FreeDMR format")
	}
	if q, _ := PresetByID(PresetIPSC2); q.Settings().Get(KeyOptionsFormat, OptionsDMRPlus) != OptionsDMRPlus {
		t.Fatal("IPSC2 keeps the DMR+ format")
	}
}

// PASS= typed into the extra options is refused: FreeSTAR Selfcare passwords are not supported.
func TestPassInExtraOptionsRejected(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	for _, opts := range []string{"options=PASS=typed", "pass=typed", "PASS=typed;TS2=9", "options=TS2=9;pass=x", "timer=5, options=Pass=x"} {
		s := fmtSettings(OptionsFreeDMR, "2:9", opts)
		err := sp.Validate(s)
		if err == nil || !strings.Contains(err.Error(), "FreeSTAR Selfcare passwords") {
			t.Errorf("%q: %v", opts, err)
		}
		if _, err := MasterOptions(true, 0, s); err == nil {
			t.Errorf("%q: MasterOptions accepts it", opts)
		}
	}
}

// A retired selfcare_pass setting is not a field any more: it never reaches the login options.
func TestNoSelfcarePassField(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	if _, ok := sp.Field("selfcare_pass"); ok {
		t.Fatal("the Selfcare password field is back")
	}
	got, err := MasterOptions(true, 0, fmtSettings(OptionsFreeDMR, "2:9", ""))
	if err != nil || got != "TS2=9;" {
		t.Errorf("got %q (%v)", got, err)
	}
}
