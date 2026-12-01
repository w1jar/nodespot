package dv

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// The DMR dial prefix and unlink talkgroup of YSF and NXDN are hat-only
// advanced fields, checked on save.
func TestReflectorRadioSettings(t *testing.T) {
	for _, name := range []string{mode.YSF, mode.NXDN} {
		sp, _ := mode.Lookup(name)
		for _, k := range []string{KeyDMRDialPrefix, KeyDMRUnlinkTG} {
			f, ok := (def{fields: sp.Fields}).field(k)
			if !ok || !f.HatOnly || !f.Advanced {
				t.Errorf("%s %s: %+v", name, k, f)
			}
		}
		base := map[string]string{KeyCallsign: "N0CALL", KeyNXDNID: "12345"}
		if name == mode.YSF {
			delete(base, KeyNXDNID)
		}
		for _, c := range []struct {
			prefix, unlink string
			bad            string // "" valid, else part of the error
		}{
			{"", "", ""},
			{"7", "4000", ""},
			{"166", "1", ""},
			{"1", "16777215", ""},
			{"9", "5000", ""},
			{"0", "", "dial prefix"},
			{"167", "", "dial prefix"},
			{"abc", "", "dial prefix"},
			{"", "0", "unlink talkgroup"},
			{"", "16777216", "unlink talkgroup"},
			{"", "9990", "echo test"},
			{"", "700000", "dial range"},
			{"", "799999", "dial range"},
			{"", "800000", ""},
			{"9", "700000", ""},
			{"9", "900001", "dial range"},
			{"", "7", ""},
		} {
			v := map[string]string{}
			for k, x := range base {
				v[k] = x
			}
			if c.prefix != "" {
				v[KeyDMRDialPrefix] = c.prefix
			}
			if c.unlink != "" {
				v[KeyDMRUnlinkTG] = c.unlink
			}
			err := sp.Check(mode.Settings{Values: v})
			switch {
			case c.bad == "" && err != nil:
				t.Errorf("%s %q %q: %v", name, c.prefix, c.unlink, err)
			case c.bad != "" && (err == nil || !strings.Contains(err.Error(), c.bad)):
				t.Errorf("%s %q %q: want %q, got %v", name, c.prefix, c.unlink, c.bad, err)
			}
		}
	}
	if refDialPrefix != 7 || refUnlinkTG != 4000 || maxDialPrefix != 166 || echoTG != 9990 {
		t.Error("constants")
	}
	if p, u := ReflectorRadio(mode.Settings{}); p != 7 || u != 4000 {
		t.Errorf("defaults %d %d", p, u)
	}
	if p, u := ReflectorRadio(mode.Settings{Values: map[string]string{KeyDMRDialPrefix: "12", KeyDMRUnlinkTG: "3000"}}); p != 12 || u != 3000 {
		t.Errorf("set %d %d", p, u)
	}
}
