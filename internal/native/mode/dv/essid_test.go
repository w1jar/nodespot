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
		if n, err := parseESSID(in); err != nil || n != want {
			t.Errorf("parseESSID(%q) = %d, %v; want %d", in, n, err, want)
		}
	}
	for _, in := range []string{"0", "00", "100", "123", "abc", "-1", "+5", "1.5"} {
		if _, err := parseESSID(in); err == nil || !strings.Contains(err.Error(), "ESSID") {
			t.Errorf("parseESSID(%q) accepted or unclear: %v", in, err)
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
	env := mode.Env{Callsign: "N0CALL"}
	for _, tc := range []struct {
		name string
		s    mode.Settings
		want uint32
	}{
		{"plain DMR ID", homebrewSettings(), 0},
		{"ESSID 02", homebrewSettings("essid", "02"), 123456702},
		{"ESSID wins over old key", homebrewSettings("essid", "5", "repeater_id", "999"), 123456705},
		{"old key fallback", homebrewSettings("repeater_id", "7654321"), 7654321},
	} {
		_, id, err := d.netConfig(env, tc.s)
		if err != nil || id.RepeaterID != tc.want {
			t.Errorf("%s: RepeaterID %d, %v; want %d", tc.name, id.RepeaterID, err, tc.want)
		}
	}
	if err := d.validate(homebrewSettings("essid", "100")); err == nil {
		t.Error("ESSID 100 accepted")
	}
	if err := d.validate(homebrewSettings("essid", "03")); err != nil {
		t.Errorf("ESSID 03: %v", err)
	}
	if _, _, err := d.netConfig(env, homebrewSettings("essid", "0")); err == nil {
		t.Error("ESSID 0 accepted by netConfig")
	}
}

func TestMigrateRepeaterID(t *testing.T) {
	for _, tc := range []struct {
		name        string
		s           mode.Settings
		station     uint32
		wantChanged bool
		essid, rid  string
	}{
		{"DMR ID plus NN", homebrewSettings("repeater_id", "123456703"), 0, true, "03", ""},
		{"plain DMR ID", homebrewSettings("repeater_id", "1234567"), 0, true, "", ""},
		{"station DMR ID", mode.Settings{Values: map[string]string{"repeater_id": "123456799"}}, 1234567, true, "99", ""},
		{"other value kept", homebrewSettings("repeater_id", "7654321"), 0, false, "", "7654321"},
		{"out of range kept", homebrewSettings("repeater_id", "123456800"), 0, false, "", "123456800"},
		{"NN 00 kept", homebrewSettings("repeater_id", "123456700"), 0, false, "", "123456700"},
		{"no DMR ID kept", mode.Settings{Values: map[string]string{"repeater_id": "123456703"}}, 0, false, "", "123456703"},
		{"nothing saved", homebrewSettings(), 0, false, "", ""},
	} {
		got, changed := migrateRepeaterID(tc.s, tc.station)
		if changed != tc.wantChanged || got.Values["essid"] != tc.essid || got.Values["repeater_id"] != tc.rid {
			t.Errorf("%s: changed=%v essid=%q repeater_id=%q", tc.name, changed, got.Values["essid"], got.Values["repeater_id"])
		}
	}
	// The input is not modified.
	in := homebrewSettings("repeater_id", "123456703")
	migrateRepeaterID(in, 0)
	if in.Values["repeater_id"] != "123456703" {
		t.Error("input modified")
	}
	// The spec accepts and keeps the old key; BrandMeister has no ESSID.
	sp, _ := mode.Lookup(mode.TGIF)
	if err := sp.Check(homebrewSettings("repeater_id", "7654321")); err != nil {
		t.Errorf("old key rejected: %v", err)
	}
	if kept := sp.Merge(homebrewSettings("repeater_id", "7654321"), homebrewSettings()); kept.Values["repeater_id"] != "7654321" {
		t.Error("save dropped the old key")
	}
	if bm, _ := mode.Lookup(mode.BM); bm.Migrate != nil || len(bm.Compat) != 0 {
		t.Error("BrandMeister has ESSID wiring")
	}
	order := []string{}
	for _, f := range sp.Fields {
		order = append(order, f.Key)
	}
	if order[0] != "dmr_id" || order[1] != "essid" || sp.Fields[1].Advanced {
		t.Errorf("field order %v", order)
	}
}
