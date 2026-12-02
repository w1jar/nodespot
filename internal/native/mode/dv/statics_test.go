package dv

import (
	"reflect"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func dmrSettings(statics, extra string) mode.Settings {
	v := map[string]string{KeyDMRID: "1234567", KeyAddress: "192.0.2.4"}
	if statics != "" {
		v[KeyStatics] = statics
	}
	if extra != "" {
		v[KeyOptions] = extra
	}
	return mode.Settings{Values: v}
}

func TestMasterOptions(t *testing.T) {
	cases := []struct {
		name           string
		duplex         bool
		statics, extra string
		want           string
	}{
		{"none", true, "", "", ""},
		{"duplex numbers each slot from 1", true, "1:11,1:12,2:21", "", "TS1_1=11;TS1_2=12;TS2_1=21"},
		{"simplex sends every static as TS2", false, "1:11,1:12,2:21", "", "TS2_1=11;TS2_2=12;TS2_3=21"},
		{"simplex does not repeat a talkgroup on both slots", false, "1:11,2:11", "", "TS2_1=11"},
		{"merge with other master options", true, "2:91", "options=Foo=1;Bar=2", "TS2_1=91;Foo=1;Bar=2"},
		{"client options are not master options", true, "2:91", "slot=1, options=Foo=1", "TS2_1=91;Foo=1"},
		{"hand-typed entries are merged without duplicates", true, "1:11", "options=TS1_1=11;TS1_2=12;TS2_1=21", "TS1_1=11;TS1_2=12;TS2_1=21"},
		{"bare hand-typed list", true, "", "TS1_1=11;TS2_1=21", "TS1_1=11;TS2_1=21"},
		{"hand-typed on simplex", false, "", "TS1_1=11, TS2_1=21", "TS2_1=11;TS2_2=21"},
	}
	for _, c := range cases {
		got, err := MasterOptions(c.duplex, 0, dmrSettings(c.statics, c.extra))
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, err := MasterOptions(true, 0, dmrSettings("", "TS1_1=abc")); err == nil {
		t.Error("a bad talkgroup in the extra options was accepted")
	}
}

func TestFoldStaticsMovesHandTypedEntries(t *testing.T) {
	s := FoldStatics(dmrSettings("2:91", "slot=1, options=Foo=1;TS1_1=11;TS2_1=21"))
	if got := s.Get(KeyStatics, ""); got != "1:11,2:21,2:91" {
		t.Errorf("statics %q", got)
	}
	if got := s.Get(KeyOptions, ""); got != "slot=1, options=Foo=1" {
		t.Errorf("options %q", got)
	}
	// Only static entries typed: the field is emptied.
	s = FoldStatics(dmrSettings("", "TS1_1=11;TS1_2=12"))
	if _, has := s.Values[KeyOptions]; has || s.Get(KeyStatics, "") != "1:11,1:12" {
		t.Errorf("after fold: %+v", s.Values)
	}
	// Folding twice changes nothing, and a talkgroup saved twice stays one.
	again := FoldStatics(FoldStatics(dmrSettings("1:11", "TS1_1=11")))
	if again.Get(KeyStatics, "") != "1:11" {
		t.Errorf("duplicate kept: %q", again.Get(KeyStatics, ""))
	}
	// An unreadable value is left for validation to report.
	bad := dmrSettings("", "TS1_1=x")
	if !reflect.DeepEqual(FoldStatics(bad), bad) {
		t.Error("a bad value was rewritten")
	}
}

func TestSpecMergeFoldsAndKeepsStatics(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	old := dmrSettings("2:91", "")
	// A form loaded before the card changed the list must not undo it.
	upd := dmrSettings("2:5", "options=TS1_1=11")
	got := sp.Merge(old, upd)
	if got.Get(KeyStatics, "") != "1:11,2:91" {
		t.Errorf("statics %q", got.Get(KeyStatics, ""))
	}
	if got.Get(KeyOptions, "") != "" {
		t.Errorf("options %q", got.Get(KeyOptions, ""))
	}
	if err := sp.Check(got); err != nil {
		t.Error(err)
	}
	if err := sp.Check(dmrSettings("3:11", "")); err == nil {
		t.Error("slot 3 was accepted")
	}
}

func TestToggleStatic(t *testing.T) {
	l := ToggleStatic(nil, true, 1, 11, true)
	l = ToggleStatic(l, true, 2, 11, true)
	if FormatStatics(l) != "1:11,2:11" {
		t.Errorf("duplex: %q", FormatStatics(l))
	}
	l = ToggleStatic(l, true, 1, 11, false)
	if FormatStatics(l) != "2:11" || HasStatic(l, true, 1, 11) || !HasStatic(l, true, 2, 11) {
		t.Errorf("after remove: %q", FormatStatics(l))
	}
	// Simplex: the slot does not matter.
	l = ToggleStatic(nil, false, 1, 11, true)
	if FormatStatics(l) != "2:11" || !HasStatic(l, false, 1, 11) {
		t.Errorf("simplex: %q", FormatStatics(l))
	}
	if l = ToggleStatic(l, false, 1, 11, false); len(l) != 0 {
		t.Errorf("simplex remove: %q", FormatStatics(l))
	}
}

func TestNetConfigSendsStatics(t *testing.T) {
	d, _ := lookupDef(mode.DMR)
	for _, duplex := range []bool{true, false} {
		cfg, _, err := d.netConfig(mode.Env{RFBothSlots: duplex}, dmrSettings("1:11,2:21", "slot=1, options=Foo=1"))
		if err != nil {
			t.Fatal(err)
		}
		want := "TS2_1=11;TS2_2=21;Foo=1"
		if duplex {
			want = "TS1_1=11;TS2_1=21;Foo=1"
		}
		if got := cfg.Options["options"]; got != want {
			t.Errorf("duplex=%v: options %q, want %q", duplex, got, want)
		}
		if _, has := cfg.Options[KeyStatics]; has {
			t.Error("the statics key reached the network client")
		}
	}
	// No statics, no extras: no RPTO.
	cfg, _, err := d.netConfig(mode.Env{}, dmrSettings("", ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, has := cfg.Options["options"]; has {
		t.Errorf("options %q", cfg.Options["options"])
	}
}

func TestMasterOptionsOneSlot(t *testing.T) {
	s := dmrSettings("1:11,2:21", "")
	for _, c := range []struct {
		only int
		want string
	}{{0, "TS1_1=11;TS2_1=21"}, {1, "TS1_1=11;TS1_2=21"}, {2, "TS2_1=11;TS2_2=21"}} {
		if got, err := MasterOptions(true, c.only, s); err != nil || got != c.want {
			t.Errorf("only %d: got %q, %v; want %q", c.only, got, err, c.want)
		}
	}
	// A simplex hat ignores the setting.
	if got, _ := MasterOptions(false, 1, s); got != "TS2_1=11;TS2_2=21" {
		t.Errorf("simplex: %q", got)
	}
}

func TestToggleStaticSimplexAnySlot(t *testing.T) {
	l := []Static{{1, 11}, {2, 21}}
	if got := FormatStatics(ToggleStatic(l, false, 2, 11, true)); got != "1:11,2:21" {
		t.Errorf("add of a TS1 talkgroup: %q", got)
	}
	if got := FormatStatics(ToggleStatic(l, false, 2, 31, true)); got != "1:11,2:21,2:31" {
		t.Errorf("add: %q", got)
	}
	l = []Static{{1, 11}, {2, 11}, {2, 21}}
	if got := FormatStatics(ToggleStatic(l, false, 2, 11, false)); got != "2:21" {
		t.Errorf("remove: %q", got)
	}
}
