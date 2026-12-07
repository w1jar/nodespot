package dv

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The BrandMeister device ID is the ID the Homebrew login sends.
func TestBMDeviceID(t *testing.T) {
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat}
	for _, c := range []struct {
		name string
		env  mode.Env
		set  map[string]string
		want uint32
	}{
		{"no essid", env, map[string]string{KeyDMRID: "1234567"}, 1234567},
		{"essid", mode.Env{Callsign: "N0CALL", Hat: duplexHat, ESSID: "01"}, map[string]string{KeyDMRID: "1234567"}, 123456701},
		{"essid 99", mode.Env{Callsign: "N0CALL", Hat: duplexHat, ESSID: "99"}, map[string]string{KeyDMRID: "1234567"}, 123456799},
		{"duplex essid in effect", mode.Env{Callsign: "N0CALL", Hat: duplexHat, ESSID: "02"}, map[string]string{KeyDMRID: "1234567"}, 123456702},
		{"station ID", mode.Env{Callsign: "N0CALL", DMRID: 1234567, Hat: duplexHat, ESSID: "7"}, map[string]string{}, 123456707},
		{"old repeater id", env, map[string]string{KeyDMRID: "1234567", KeyRepeater: "123456742"}, 123456742},
	} {
		s := mode.Settings{Values: c.set}
		got, err := BMDeviceID(c.env, s)
		if err != nil || got != c.want {
			t.Errorf("%s: %d, %v; want %d", c.name, got, err, c.want)
			continue
		}
		// The same ID as the login's.
		s.Values[KeyPassword] = "pw-secret"
		s.Values[KeyAddress] = "bm.example.net"
		d, _ := lookupDef(mode.BM)
		_, id, err := d.netConfig(c.env, s)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		login := id.RepeaterID
		if login == 0 {
			login = id.DMRID
		}
		if login != got {
			t.Errorf("%s: login ID %d, device ID %d", c.name, login, got)
		}
	}
	badESSID := mode.Env{Hat: duplexHat, ESSID: "100"}
	for name, c := range map[string]struct {
		env mode.Env
		set map[string]string
	}{
		"none":       {env, map[string]string{}},
		"bad essid":  {badESSID, map[string]string{KeyDMRID: "1234567"}},
		"bad dmr id": {env, map[string]string{KeyDMRID: "abc"}},
	} {
		if id, err := BMDeviceID(c.env, mode.Settings{Values: c.set}); err == nil || id != 0 {
			t.Errorf("%s: %d, %v", name, id, err)
		}
	}
}

// The API key is a secret of the mode, is never sent to the network as an option.
func TestBMAPIKeyField(t *testing.T) {
	sp, _ := mode.Lookup(mode.BM)
	f, ok := sp.Field(KeyBMAPIKey)
	if !ok || !f.Secret || !f.Managed || f.Required {
		t.Fatalf("field %+v", f)
	}
	s := bmSettings("homebrew")
	s.Values[KeyBMAPIKey] = "eyJ0ZXN0IjoxfQ.e30.c2ln"
	red, set := sp.Redact(s)
	if red.Values[KeyBMAPIKey] != "" || !set[KeyBMAPIKey] {
		t.Errorf("redact %v %v", red.Values, set)
	}
	d, _ := lookupDef(mode.BM)
	cfg, _, err := d.netConfig(mode.Env{Hat: duplexHat}, s)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != ctl.ModeDMR {
		t.Errorf("mode %s", cfg.Mode)
	}
	for k, v := range cfg.Options {
		if k == KeyBMAPIKey || v == s.Values[KeyBMAPIKey] {
			t.Errorf("the API key reached the network options: %s", k)
		}
	}
}
