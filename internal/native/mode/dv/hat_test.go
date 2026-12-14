package dv

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// The hat's details reach the Homebrew login options of TGIF and DMR; with no
// hat nothing is added.
func TestHatToNetworkOptions(t *testing.T) {
	hat := mode.Hat{Set: true, RXHz: 438800000, TXHz: 431200000, ColorCode: 3, PowerPct: 50}
	for _, name := range []string{mode.TGIF, mode.DMR} {
		d, _ := lookupDef(name)
		s := mode.Settings{Values: base[name]}
		cfg, _, err := d.netConfig(mode.Env{Callsign: "N0CALL", Hat: hat}, s)
		if err != nil {
			t.Fatal(err)
		}
		for k, want := range map[string]string{"rx_freq": "438800000", "tx_freq": "431200000", "colour_code": "3", "power": "50", "rptc_slots": "3"} {
			if got := cfg.Options[k]; got != want {
				t.Errorf("%s: option %s = %q, want %q", name, k, got, want)
			}
		}
		// the hat's hardware name is asked at login, only with a hat
		cfg, _, _ = d.netConfig(mode.Env{Callsign: "N0CALL", Hat: hat, HatPackage: func() string { return "MMDVM_MMDVM_HS" }}, s)
		if cfg.Package == nil || cfg.Package() != "MMDVM_MMDVM_HS" {
			t.Errorf("%s: hat package not passed on", name)
		}
		cfg, _, err = d.netConfig(mode.Env{Callsign: "N0CALL", HatPackage: func() string { return "MMDVM_MMDVM_HS" }}, s)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Package != nil {
			t.Errorf("%s: no hat but a package lookup", name)
		}
		for _, k := range []string{"rx_freq", "tx_freq", "power"} {
			if v, ok := cfg.Options[k]; ok {
				t.Errorf("%s: no hat but option %s = %q", name, k, v)
			}
		}
		// a hat without a power setting leaves the power alone
		hat.PowerPct = -1
		cfg, _, _ = d.netConfig(mode.Env{Callsign: "N0CALL", Hat: hat}, s)
		if v, ok := cfg.Options["power"]; ok {
			t.Errorf("%s: power %q without a setting", name, v)
		}
		hat.PowerPct = 50
		// a simplex hat keeps the simplex slots byte
		simplex := hat
		simplex.TXHz = simplex.RXHz
		cfg, _, _ = d.netConfig(mode.Env{Callsign: "N0CALL", Hat: simplex}, s)
		if v, ok := cfg.Options["rptc_slots"]; ok {
			t.Errorf("%s: simplex hat rptc_slots %q", name, v)
		}
	}
}

// BrandMeister has no shared password: with a BrandMeister master and no
// password, the DMR mode is not set up; other masters keep the fallback.
func TestDMRBrandMeisterNeedsPassword(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	isBM := func(h string) bool { return h == "bm.example.net" }
	env := mode.Env{Callsign: "N0CALL", IsBMMaster: isBM}
	bm := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyAddress: "bm.example.net:62031"}}
	err := sp.CheckEnv(env, bm)
	if err == nil || !strings.Contains(err.Error(), "Set the hotspot security password from BrandMeister SelfCare") {
		t.Fatalf("BM without password: %v", err)
	}
	if m := sp.Missing(env, bm); len(m) != 1 || m[0].Key != KeyPassword {
		t.Errorf("missing %+v", m)
	}
	if txt := sp.MissingText(env, bm); len(txt) != 1 || txt[0] != BMPasswordNeed {
		t.Errorf("missing text %v", txt)
	}
	if _, e := mode.Build(mode.DMR, env, bm); e == nil {
		t.Error("built without a password")
	}
	bm.Values[KeyPassword] = "pw-secret"
	if err := sp.CheckEnv(env, bm); err != nil {
		t.Errorf("BM with password: %v", err)
	}
	other := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyAddress: "other.example.net"}}
	if err := sp.CheckEnv(env, other); err != nil || len(sp.Missing(env, other)) != 0 {
		t.Errorf("other master: %v %v", err, sp.Missing(env, other))
	}
	if err := sp.CheckEnv(mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyAddress: "bm.example.net"}}); err != nil {
		t.Errorf("unknown masters: %v", err)
	}
}
