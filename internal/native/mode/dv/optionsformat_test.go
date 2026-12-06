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

func passSettings(format, statics, opts, pass string) mode.Settings {
	s := fmtSettings(format, statics, opts)
	if pass != "" {
		s.Values[KeySelfcarePass] = pass
	}
	return s
}

func TestSelfcarePassOptions(t *testing.T) {
	cases := []struct {
		name string
		s    mode.Settings
		want string
	}{
		{"freedmr, statics and pass", passSettings(OptionsFreeDMR, "1:91,2:23426", "", "example1"), "TS1=91;TS2=23426;PASS=example1;"},
		{"freedmr, pass only", passSettings(OptionsFreeDMR, "", "", "example1"), "PASS=example1;"},
		{"freedmr, no pass", passSettings(OptionsFreeDMR, "2:9", "", ""), "TS2=9;"},
		{"freedmr, pass and other options", passSettings(OptionsFreeDMR, "2:9", "options=RelinkTime=30", "example1"), "TS2=9;PASS=example1;TIMER=30;"},
		{"typed PASS is replaced", passSettings(OptionsFreeDMR, "2:9", "options=PASS=typed", "example1"), "TS2=9;PASS=example1;"},
		{"typed PASS stays without the field", passSettings(OptionsFreeDMR, "2:9", "options=PASS=typed", ""), "TS2=9;PASS=typed;"},
		{"dmrplus ignores it", passSettings(OptionsDMRPlus, "2:9", "", "example1"), "TS2_1=9"},
		{"default format ignores it", passSettings("", "", "", "example1"), ""},
	}
	for _, tc := range cases {
		got, err := MasterOptions(true, 0, tc.s)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q (%v), want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestSelfcarePassValidation(t *testing.T) {
	for _, v := range []string{"", "example1", "Pa$$w0rd!", strings.Repeat("a", MaxSelfcarePassLen)} {
		if err := CheckSelfcarePass(v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{"a;b", "a=b", "a b", "a\tb", "a\nb", "a\x00b", "a\u00a0b", strings.Repeat("a", MaxSelfcarePassLen+1)} {
		if err := CheckSelfcarePass(v); err == nil {
			t.Errorf("%q: no error", v)
		}
	}
	sp, ok := mode.Lookup(mode.DMR)
	if !ok {
		t.Fatal("no DMR+ spec")
	}
	if err := sp.Validate(passSettings(OptionsFreeDMR, "", "", "bad;pass")); err == nil {
		t.Error("freedmr: a bad Selfcare password is accepted")
	}
	if err := sp.Validate(passSettings(OptionsDMRPlus, "", "", "bad;pass")); err != nil {
		t.Errorf("dmrplus ignores the hidden field: %v", err)
	}
	if err := sp.Validate(passSettings(OptionsFreeDMR, "2:9", "", "example1")); err != nil {
		t.Error(err)
	}
}

func TestSelfcarePassField(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	f, ok := sp.Field(KeySelfcarePass)
	if !ok || !f.Secret || f.Kind != mode.FieldPassword || f.ShowIf != "options_format=freedmr" {
		t.Fatalf("field %+v", f)
	}
	s := passSettings(OptionsFreeDMR, "2:9", "", "example1")
	red, set := sp.Redact(s)
	if _, ok := red.Values[KeySelfcarePass]; ok || !set[KeySelfcarePass] {
		t.Fatalf("Redact: %+v %v", red.Values, set)
	}
	if got := sp.Merge(s, mode.Settings{Values: map[string]string{KeyOptionsFormat: OptionsFreeDMR}}); got.Values[KeySelfcarePass] != "example1" {
		t.Fatalf("a blank save drops the password: %+v", got.Values)
	}
	found := false
	for _, v := range sp.Secrets(s) {
		found = found || v == "example1"
	}
	if !found {
		t.Fatal("Secrets does not list the Selfcare password")
	}
}
