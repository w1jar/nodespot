package dv

import "testing"

// Every address of an IPSC3 server, whatever the port or case, is that
// server; other masters are none.
func TestIPSC3Master(t *testing.T) {
	for _, tc := range []struct{ addr, want string }{
		{"uk.ipsc3.net", PresetIPSC3UK},
		{"UK.ipsc3.net.:55555", PresetIPSC3UK},
		{"uk.ipsc3.net:62031", PresetIPSC3UK},
		{" zl.ipsc3.net ", PresetIPSC3ZL},
		{"44.136.160.146:55555", PresetVKDMR},
		{"44.136.160.146", PresetVKDMR},
		{"ipsc3.freedmr.uk:55555", PresetIPSC3FreeDMR},
		{"us.ipsc3.net:55555", PresetIPSC3US},
		{"ipsc3.net", ""},
		{"m.example.net", ""},
		{"", ""},
	} {
		p, ok := IPSC3Master(tc.addr)
		if ok != (tc.want != "") || p.ID != tc.want {
			t.Errorf("%q: %q %v, want %q", tc.addr, p.ID, ok, tc.want)
		}
	}
	for _, p := range Presets() {
		if p.Kind == "" {
			t.Errorf("%s has no kind", p.ID)
		}
		if p.Kind == KindIPSC3 {
			if m, ok := IPSC3Master(p.PresetAddress()); !ok || m.ID != p.ID {
				t.Errorf("%s starts on %q, the master of %q", p.ID, p.PresetAddress(), m.ID)
			}
		}
	}
}
