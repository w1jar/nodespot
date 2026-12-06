package dv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestTGIFDeviceID(t *testing.T) {
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat}
	for _, c := range []struct {
		name string
		env  mode.Env
		set  map[string]string
		want uint32
	}{
		{"no essid", env, map[string]string{KeyDMRID: "1234567"}, 1234567},
		{"essid", mode.Env{Callsign: "N0CALL", Hat: duplexHat, ESSID: "01"}, map[string]string{KeyDMRID: "1234567"}, 123456701},
		{"station ID", mode.Env{Callsign: "N0CALL", DMRID: 1234567, Hat: duplexHat, ESSID: "7"}, map[string]string{}, 123456707},
	} {
		got, err := TGIFDeviceID(c.env, mode.Settings{Values: c.set})
		if err != nil || got != c.want {
			t.Errorf("%s: %d, %v; want %d", c.name, got, err, c.want)
		}
	}
	if _, err := TGIFDeviceID(mode.Env{Hat: duplexHat}, mode.Settings{Values: map[string]string{}}); err == nil {
		t.Error("missing DMR ID accepted")
	}
}

func TestTGIFTokenField(t *testing.T) {
	d, ok := lookupDef(mode.TGIF)
	if !ok {
		t.Fatal("no TGIF def")
	}
	found := false
	for _, f := range d.fields {
		if f.Key == KeyTGIFToken {
			found = true
			if !f.Secret || f.Managed || f.Required {
				t.Errorf("token field: secret=%v managed=%v required=%v", f.Secret, f.Managed, f.Required)
			}
		}
	}
	if !found {
		t.Fatal("no tgif_token field")
	}
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat}
	s := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyPassword: "pw-secret", KeyAddress: "tgif.example.net", KeyTGIFToken: "tok-example-123"}}
	cfg, _, err := d.netConfig(env, s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%+v", cfg), "tok-example-123") {
		t.Error("token leaked into the network config")
	}
	s.Values[KeyTGIFToken] = "bad token"
	if err := d.validate(s); err == nil {
		t.Error("token with a space accepted")
	}
}
