package mode

import (
	"encoding/json"
	"strings"
	"testing"
)

func boolp(b bool) *bool { return &b }

func u32p(n uint32) *uint32 { return &n }

func fieldErrs(p DialPlan) map[string]string {
	m := map[string]string{}
	for _, e := range p.Validate() {
		m[e.Field] = e.Msg
	}
	return m
}

func TestDialPlanDefaults(t *testing.T) {
	var p DialPlan
	if !p.IsZero() || !p.SwitchOn() || p.Unlink() != 4000 {
		t.Fatalf("zero plan: %+v", p)
	}
	want := map[string]uint32{BM: 9001, TGIF: 9002, YSF: 9004, NXDN: 9005, P25: 9006, M17: 9007, AllStar: 9008, EchoLink: 9009, Beacon: 9010, EchoTest: 9999}
	for n, c := range want {
		if got := p.Code(n); got != c {
			t.Errorf("%s code %d, want %d", n, got, c)
		}
		if name, ok := p.ModeOfCode(c); !ok || name != n {
			t.Errorf("code %d -> %q %v", c, name, ok)
		}
	}
	if errs := p.Validate(); len(errs) != 0 {
		t.Errorf("defaults invalid: %v", errs)
	}
	if !p.MaySwitch(1234567, 1234567) || p.MaySwitch(7654321, 1234567) {
		t.Error("only the station ID may switch by default")
	}
	p.SwitchIDs = []uint32{7654321}
	if !p.MaySwitch(7654321, 1234567) {
		t.Error("listed ID refused")
	}
	p.ModeSwitch = boolp(false)
	if p.SwitchOn() {
		t.Error("switch should be off")
	}
}

func TestDialPlanCompact(t *testing.T) {
	p := DialPlan{ModeSwitch: boolp(true), SwitchIDs: []uint32{5, 3, 5}, UnlinkTG: 4000,
		Codes: map[string]uint32{"ysf": 9004, BM: 9100}}
	c := p.Compact()
	if c.ModeSwitch != nil || len(c.SwitchIDs) != 2 || c.SwitchIDs[0] != 3 || c.UnlinkTG != 0 {
		t.Errorf("compact: %+v", c)
	}
	if len(c.Codes) != 1 || c.Codes[BM] != 9100 {
		t.Errorf("compact maps: %+v", c)
	}
	if !(DialPlan{}).Compact().IsZero() {
		t.Error("empty plan not zero")
	}
}

func TestDialPlanValidate(t *testing.T) {
	cases := []struct {
		name  string
		p     DialPlan
		field string
	}{
		{"code 0 is default", DialPlan{Codes: map[string]uint32{BM: 0}}, ""},
		{"code too big", DialPlan{Codes: map[string]uint32{BM: 16777216}}, "codes." + BM},
		{"duplicate", DialPlan{Codes: map[string]uint32{BM: 9002}}, "codes." + BM},
		{"echo", DialPlan{Codes: map[string]uint32{BM: 9990}}, "codes." + BM},
		{"equals unlink", DialPlan{Codes: map[string]uint32{BM: 4000}}, "codes." + BM},
		{"code in the old dial range", DialPlan{Codes: map[string]uint32{BM: 712345}}, ""},
		{"unknown mode", DialPlan{Codes: map[string]uint32{"nope": 5}}, "codes.nope"},
		{"unlink echo", DialPlan{UnlinkTG: 9990}, "unlinkTg"},
		{"unlink in the old dial range", DialPlan{UnlinkTG: 712345}, ""},
		{"unlink too big", DialPlan{UnlinkTG: 16777216}, "unlinkTg"},
		{"unlink is a code", DialPlan{UnlinkTG: 9004}, "unlinkTg"},
		{"switch id 0", DialPlan{SwitchIDs: []uint32{0}}, "switchIds"},
		{"switch id big", DialPlan{SwitchIDs: []uint32{16777216}}, "switchIds"},
		{"talk equals unlink", DialPlan{TalkTG: u32p(4000)}, "talkTg"},
		{"talk equals a custom unlink", DialPlan{UnlinkTG: 4100, TalkTG: u32p(4100)}, "talkTg"},
		{"unlink equals the default talk", DialPlan{UnlinkTG: 7}, "talkTg"},
		{"talk too big", DialPlan{TalkTG: u32p(16777216)}, "talkTg"},
		{"talk echo", DialPlan{TalkTG: u32p(9990)}, "talkTg"},
		{"talk off", DialPlan{TalkTG: u32p(0)}, ""},
		{"talk custom", DialPlan{TalkTG: u32p(8)}, ""},
		{"ok", DialPlan{SwitchIDs: []uint32{7654321}, UnlinkTG: 4100}, ""},
	}
	for _, c := range cases {
		m := fieldErrs(c.p)
		if c.field == "" {
			if len(m) != 0 {
				t.Errorf("%s: unexpected %v", c.name, m)
			}
			continue
		}
		if m[c.field] == "" {
			t.Errorf("%s: no error on %s, got %v", c.name, c.field, m)
		}
	}
	// Both rows of a duplicate are flagged.
	m := fieldErrs(DialPlan{Codes: map[string]uint32{BM: 9002}})
	if m["codes."+BM] == "" || m["codes."+TGIF] == "" {
		t.Errorf("duplicate rows: %v", m)
	}
}

func TestDialPlanDropsPrefixes(t *testing.T) {
	// A plan saved by an earlier build has "prefixes": it loads, the prefixes
	// are dropped, and saving it again leaves them out.
	in := `{"unlinkTg":4100,"codes":{"ysf":9100},"prefixes":{"ysf":9,"allstar":8}}`
	var p DialPlan
	if err := json.Unmarshal([]byte(in), &p); err != nil {
		t.Fatal(err)
	}
	if p.UnlinkTG != 4100 || p.Codes[YSF] != 9100 {
		t.Errorf("plan %+v", p)
	}
	out, err := json.Marshal(p.Compact())
	if err != nil || strings.Contains(string(out), "prefix") {
		t.Errorf("saved %s %v", out, err)
	}
	// The strict decoder of the node's config accepts it too, but not other unknown fields.
	dec := json.NewDecoder(strings.NewReader(`{"dialPlan":` + in + `}`))
	dec.DisallowUnknownFields()
	var w struct {
		DialPlan DialPlan `json:"dialPlan"`
	}
	if err := dec.Decode(&w); err != nil || w.DialPlan.UnlinkTG != 4100 {
		t.Errorf("strict decode: %+v %v", w, err)
	}
	if err := json.Unmarshal([]byte(`{"nope":1}`), &p); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestMigrateLegacy(t *testing.T) {
	set := func(kv ...string) Settings {
		s := Settings{Values: map[string]string{"callsign": "N0CALL"}}
		for i := 0; i < len(kv); i += 2 {
			s.Values[kv[i]] = kv[i+1]
		}
		return s
	}
	modes := map[string]Settings{
		YSF:     set(LegacyKeyDMRDialPrefix, "9", LegacyKeyDMRUnlinkTG, "5000"),
		NXDN:    set(LegacyKeyDMRDialPrefix, "7", LegacyKeyDMRUnlinkTG, "4100"),
		AllStar: set(LegacyKeyDMRUnlinkTG, "bad"),
		BM:      set("address", "bm.example.net"),
	}
	var p DialPlan
	if !p.MigrateLegacy(modes) {
		t.Fatal("nothing migrated")
	}
	// Mode names go in sorted order: "nxdn" < "ysf", so NXDN's 4100 wins.
	if p.Unlink() != 4100 {
		t.Errorf("unlink %d", p.Unlink())
	}
	for n, s := range modes {
		for _, k := range []string{LegacyKeyDMRDialPrefix, LegacyKeyDMRUnlinkTG} {
			if _, ok := s.Values[k]; ok {
				t.Errorf("%s still has %s", n, k)
			}
		}
	}
	if modes[YSF].Values["callsign"] != "N0CALL" {
		t.Error("other settings lost")
	}
	if errs := p.Validate(); len(errs) != 0 {
		t.Errorf("migrated plan invalid: %v", errs)
	}
	// Second run: nothing to do.
	if p.MigrateLegacy(modes) {
		t.Error("second migration changed something")
	}
	// An existing plan value wins over a legacy one.
	q := DialPlan{UnlinkTG: 4200}
	q.MigrateLegacy(map[string]Settings{YSF: set(LegacyKeyDMRUnlinkTG, "5000")})
	if q.UnlinkTG != 4200 {
		t.Errorf("existing unlink overwritten: %d", q.UnlinkTG)
	}
}

func TestDialPlanTalkTG(t *testing.T) {
	// A saved plan without the key loads with 7; 0 is off and is kept.
	var p DialPlan
	if err := json.Unmarshal([]byte(`{"unlinkTg":4100}`), &p); err != nil || p.Talk() != 7 {
		t.Fatalf("default: %+v %v", p, err)
	}
	for in, want := range map[string]uint32{`{"talkTg":0}`: 0, `{"talkTg":8}`: 8, `{"talkTg":7}`: 7} {
		var q DialPlan
		if err := json.Unmarshal([]byte(in), &q); err != nil || q.Talk() != want {
			t.Errorf("%s: %d %v", in, q.Talk(), err)
		}
		out, _ := json.Marshal(q.Compact())
		var back DialPlan
		if err := json.Unmarshal(out, &back); err != nil || back.Talk() != want {
			t.Errorf("%s saved as %s: %d %v", in, out, back.Talk(), err)
		}
	}
	// The default is left out when saved; off and a custom value are not.
	if c := (DialPlan{TalkTG: u32p(7)}).Compact(); c.TalkTG != nil || !c.IsZero() {
		t.Errorf("default kept: %+v", c)
	}
	if c := (DialPlan{TalkTG: u32p(0)}).Compact(); c.TalkTG == nil || c.Talk() != 0 || c.IsZero() {
		t.Errorf("off lost: %+v", c)
	}
	// A saved plan with the unlink talkgroup at 7 and no talkTg conflicts.
	if m := fieldErrs(DialPlan{UnlinkTG: 7}); m["talkTg"] == "" {
		t.Errorf("unlink 7 with the default talk-through: %v", m)
	}
	if m := fieldErrs(DialPlan{UnlinkTG: 7, TalkTG: u32p(0)}); len(m) != 0 {
		t.Errorf("unlink 7 with talk-through off: %v", m)
	}
}

// The Parrot's code is 9999. A private call to 9990 (BrandMeister's echo test)
// is no mode code.
// A plan saved when the Parrot's code was 9010 (now Beacon's) loads as the
// default.
func TestParrotCode9999AndOldPlan(t *testing.T) {
	var p DialPlan
	if errs := p.Validate(); len(errs) != 0 {
		t.Fatalf("defaults: %v", errs)
	}
	if n, ok := p.ModeOfCode(9999); !ok || n != EchoTest {
		t.Errorf("9999 -> %q %v", n, ok)
	}
	if n, ok := p.ModeOfCode(9990); ok {
		t.Errorf("9990 -> %q", n)
	}
	if n, ok := p.ModeOfCode(9010); !ok || n != Beacon {
		t.Errorf("9010 -> %q %v", n, ok)
	}
	if c := p.NextConnectionCode(); c != 9011 {
		t.Errorf("next connection code %d", c)
	}
	var old DialPlan
	if err := json.Unmarshal([]byte(`{"codes":{"echotest":9010,"ysf":9100}}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Code(EchoTest) != 9999 || old.Code(YSF) != 9100 {
		t.Errorf("old plan codes: %v", old.Codes)
	}
	if errs := old.Validate(); len(errs) != 0 {
		t.Errorf("old plan: %v", errs)
	}
}
