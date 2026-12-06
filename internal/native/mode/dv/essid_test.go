package dv

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestLoginID(t *testing.T) {
	if got := loginID(1234567, 0); got != 1234567 {
		t.Errorf("no ESSID: %d", got)
	}
	if got := loginID(1234567, 1); got != 123456701 {
		t.Errorf("ESSID 1: %d", got)
	}
	if got := loginID(1234567, 99); got != 123456799 {
		t.Errorf("ESSID 99: %d", got)
	}
}

func TestParseESSID(t *testing.T) {
	for in, want := range map[string]uint32{"": 0, "1": 1, "01": 1, "07": 7, "99": 99} {
		if n, err := ParseESSID(in); err != nil || n != want {
			t.Errorf("ParseESSID(%q) = %d, %v; want %d", in, n, err, want)
		}
	}
	for _, in := range []string{"0", "00", "100", "123", "abc", "-1", "+5", "1.5"} {
		if _, err := ParseESSID(in); err == nil || !strings.Contains(err.Error(), "ESSID") {
			t.Errorf("ParseESSID(%q) accepted or unclear: %v", in, err)
		}
	}
}

func homebrewSettings(kv ...string) mode.Settings {
	v := map[string]string{"dmr_id": "1234567", "address": "master.example.net", "password": "x"}
	for i := 0; i < len(kv); i += 2 {
		v[kv[i]] = kv[i+1]
	}
	return mode.Settings{Values: v}
}

func TestNetConfigRepeaterID(t *testing.T) {
	d, _ := lookupDef(mode.DMR)
	for _, tc := range []struct {
		name  string
		essid string
		s     mode.Settings
		want  uint32
	}{
		{"plain DMR ID", "", homebrewSettings(), 0},
		{"ESSID 02", "02", homebrewSettings(), 123456702},
		{"ESSID wins over old key", "5", homebrewSettings("repeater_id", "999"), 123456705},
		{"old key fallback", "", homebrewSettings("repeater_id", "7654321"), 7654321},
		{"a stale per-mode essid is ignored", "", homebrewSettings("essid", "09"), 0},
	} {
		_, id, err := d.netConfig(mode.Env{Callsign: "N0CALL", ESSID: tc.essid}, tc.s)
		if err != nil || id.RepeaterID != tc.want {
			t.Errorf("%s: RepeaterID %d, %v; want %d", tc.name, id.RepeaterID, err, tc.want)
		}
	}
	if _, _, err := d.netConfig(mode.Env{ESSID: "0"}, homebrewSettings()); err == nil {
		t.Error("ESSID 0 accepted by netConfig")
	}
	if _, _, err := d.netConfig(mode.Env{ESSID: "100"}, homebrewSettings()); err == nil {
		t.Error("ESSID 100 accepted by netConfig")
	}
}

// The ESSID is a station setting: no DMR mode has an ESSID field, and a settings save drops the old key.
func TestNoPerModeESSIDField(t *testing.T) {
	for _, n := range []string{mode.BM, mode.TGIF, mode.DMR} {
		sp, _ := mode.Lookup(n)
		if _, ok := sp.Field(KeyESSID); ok {
			t.Errorf("%s still has an ESSID field", n)
		}
		if err := sp.Check(homebrewSettings("essid", "03")); err != nil && strings.Contains(err.Error(), "essid") {
			t.Errorf("%s: the old key is refused: %v", n, err)
		}
		if kept := sp.Merge(mode.Settings{}, homebrewSettings("essid", "03")); kept.Values["essid"] != "" {
			t.Errorf("%s: a save kept the old essid", n)
		}
	}
}

func TestTakeLegacyESSID(t *testing.T) {
	for _, tc := range []struct {
		name        string
		s           mode.Settings
		station     uint32
		wantChanged bool
		essid, rid  string
	}{
		{"essid", homebrewSettings("essid", "3"), 0, true, "03", ""},
		{"essid wins over repeater_id", homebrewSettings("essid", "5", "repeater_id", "123456703"), 0, true, "05", ""},
		{"DMR ID plus NN", homebrewSettings("repeater_id", "123456703"), 0, true, "03", ""},
		{"plain DMR ID", homebrewSettings("repeater_id", "1234567"), 0, true, "", ""},
		{"station DMR ID", mode.Settings{Values: map[string]string{"repeater_id": "123456799"}}, 1234567, true, "99", ""},
		{"other value kept", homebrewSettings("repeater_id", "7654321"), 0, false, "", "7654321"},
		{"out of range kept", homebrewSettings("repeater_id", "123456800"), 0, false, "", "123456800"},
		{"NN 00 kept", homebrewSettings("repeater_id", "123456700"), 0, false, "", "123456700"},
		{"no DMR ID kept", mode.Settings{Values: map[string]string{"repeater_id": "123456703"}}, 0, false, "", "123456703"},
		{"nothing saved", homebrewSettings(), 0, false, "", ""},
	} {
		got, essid, bad, changed := TakeLegacyESSID(tc.s, tc.station)
		if bad != nil || changed != tc.wantChanged || essid != tc.essid || got.Values["repeater_id"] != tc.rid || got.Values["essid"] != "" {
			t.Errorf("%s: changed=%v essid=%q repeater_id=%q bad=%v", tc.name, changed, essid, got.Values["repeater_id"], bad)
		}
	}
	if _, essid, bad, changed := TakeLegacyESSID(homebrewSettings("essid", "100"), 0); bad == nil || essid != "" || !changed {
		t.Errorf("a bad ESSID: essid=%q bad=%v changed=%v", essid, bad, changed)
	}
	// The input is not modified.
	in := homebrewSettings("repeater_id", "123456703", "essid", "4")
	TakeLegacyESSID(in, 0)
	if in.Values["repeater_id"] != "123456703" || in.Values["essid"] != "4" {
		t.Error("input modified")
	}
	// The spec accepts and keeps a repeater_id of another value; BrandMeister has no such wiring.
	sp, _ := mode.Lookup(mode.TGIF)
	if err := sp.Check(homebrewSettings("repeater_id", "7654321")); err != nil {
		t.Errorf("old key rejected: %v", err)
	}
	if kept := sp.Merge(homebrewSettings("repeater_id", "7654321"), homebrewSettings()); kept.Values["repeater_id"] != "7654321" {
		t.Error("save dropped the old key")
	}
	if bm, _ := mode.Lookup(mode.BM); len(bm.Compat) != 0 {
		t.Error("BrandMeister has repeater_id wiring")
	}
}

func TestSameLoginNetwork(t *testing.T) {
	isBM := func(h string) bool { return h == "bm.example.net" }
	env := mode.Env{Hat: mode.Hat{Set: true}, IsBMMaster: isBM}
	bm := homebrewSettings("address", "bm.example.net", "connection", "homebrew")
	rewind := homebrewSettings("address", "bm.example.net", "connection", "rewind")
	dmrBM := homebrewSettings("address", "bm.example.net:62031")
	dmrOther := homebrewSettings("address", "master.example.net")
	tgif := mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "x"}}
	tgifHost := homebrewSettings("address", "master.example.net")
	for _, tc := range []struct {
		name    string
		a       string
		sa      mode.Settings
		b       string
		sb      mode.Settings
		network string
	}{
		{"BrandMeister and DMR+ on a BrandMeister master", mode.BM, bm, mode.DMR, dmrBM, "BrandMeister"},
		{"two modes on one master host", mode.TGIF, tgifHost, mode.DMR, dmrOther, "master.example.net"},
		{"TGIF and DMR+ pointed at tgif.network", mode.TGIF, tgif, mode.DMR, homebrewSettings("address", "TGIF.network"), "tgif.network"},
		{"BrandMeister Rewind logs in with the plain ID", mode.BM, rewind, mode.DMR, dmrBM, ""},
		{"BrandMeister and TGIF", mode.BM, bm, mode.TGIF, tgif, ""},
		{"DMR+ elsewhere and BrandMeister", mode.DMR, dmrOther, mode.BM, bm, ""},
		{"YSF is no DMR login", mode.YSF, mode.Settings{}, mode.DMR, dmrBM, ""},
	} {
		got, same := SameLoginNetwork(env, tc.a, tc.sa, tc.b, tc.sb)
		if same != (tc.network != "") || got != tc.network {
			t.Errorf("%s: %q, %v; want %q", tc.name, got, same, tc.network)
		}
		if got2, same2 := SameLoginNetwork(env, tc.b, tc.sb, tc.a, tc.sa); got2 != got || same2 != same {
			t.Errorf("%s: not symmetric", tc.name)
		}
	}
	msg := SameLoginNetworkMessage(mode.BM, 1, mode.DMR, "BrandMeister", nil)
	if !strings.Contains(msg, "BrandMeister already uses this hotspot ID on TS1") || !strings.Contains(msg, "DMR+ to a BrandMeister master can't log in") {
		t.Errorf("message %q", msg)
	}
}
