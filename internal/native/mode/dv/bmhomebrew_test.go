package dv

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

var (
	duplexHat  = mode.Hat{Set: true, RXHz: 438800000, TXHz: 431200000, ColorCode: 3, PowerPct: 50}
	simplexHat = mode.Hat{Set: true, RXHz: 438800000, TXHz: 438800000, ColorCode: 1, PowerPct: -1}
)

func bmSettings(conn string) mode.Settings {
	v := map[string]string{KeyDMRID: "1234567", KeyPassword: "pw-secret", KeyAddress: "bm.example.net"}
	if conn != "" {
		v[KeyConnection] = conn
	}
	return mode.Settings{Values: v}
}

// The connection is chosen by the setting; unset, any hat (simplex or duplex)
// uses Homebrew, and with no hat it is always Rewind, whatever is saved.
func TestBMConnectionDefaults(t *testing.T) {
	for _, c := range []struct {
		name string
		hat  mode.Hat
		set  string
		want string
	}{
		{"duplex default", duplexHat, "", mode.ConnHomebrew},
		{"simplex default", simplexHat, "", mode.ConnHomebrew},
		{"duplex rewind", duplexHat, "rewind", mode.ConnRewind},
		{"simplex homebrew", simplexHat, "homebrew", mode.ConnHomebrew},
		{"case ignored", simplexHat, "Homebrew", mode.ConnHomebrew},
		{"no hat default", mode.Hat{}, "", mode.ConnRewind},
		{"no hat ignores homebrew", mode.Hat{}, "homebrew", mode.ConnRewind},
	} {
		if got := mode.BMConnection(mode.Env{Hat: c.hat}, bmSettings(c.set)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	sp, _ := mode.Lookup(mode.BM)
	f, ok := sp.Field(KeyConnection)
	if !ok || !f.HatOnly {
		t.Fatalf("connection field %+v", f)
	}
	for _, want := range []string{"Homebrew (hotspot):", "Rewind (terminal):", "Left on Automatic, a hat uses Homebrew."} {
		if !strings.Contains(f.Help, want) {
			t.Errorf("help lacks %q", want)
		}
	}
	// A saved choice is accepted with no hat; it is just ignored.
	if err := sp.CheckEnv(mode.Env{Callsign: "N0CALL"}, bmSettings("homebrew")); err != nil {
		t.Errorf("no hat: %v", err)
	}
	if err := sp.CheckEnv(mode.Env{Hat: duplexHat}, bmSettings("sideways")); err == nil {
		t.Error("a bad connection was accepted")
	}
}

// With Homebrew, BrandMeister is a Homebrew client on the master's port
// 62031 with the hat's details; with Rewind (or no hat) nothing changes.
func TestBMHomebrewNetConfig(t *testing.T) {
	d, _ := lookupDef(mode.BM)
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, RFBothSlots: true}
	s := bmSettings("")
	s.Values[KeyESSID] = "07"
	cfg, id, err := d.netConfig(env, s)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != ctl.ModeDMR || cfg.Address != "bm.example.net" || cfg.Port != 62031 || cfg.Password != "pw-secret" {
		t.Errorf("config %+v", cfg)
	}
	for k, want := range map[string]string{"rx_freq": "438800000", "tx_freq": "431200000", "colour_code": "3", "power": "50", "rptc_slots": "3", "rf_slots": "3"} {
		if got := cfg.Options[k]; got != want {
			t.Errorf("option %s = %q, want %q", k, got, want)
		}
	}
	if _, ok := cfg.Options[KeyConnection]; ok {
		t.Error("the connection setting leaked into the network options")
	}
	if id.DMRID != 1234567 || id.RepeaterID != 123456707 {
		t.Errorf("identity %+v", id)
	}
	if _, err := network.New(cfg, id); err != nil {
		t.Errorf("no homebrew network for it: %v", err)
	}
	// The list's Rewind port becomes the Homebrew port; another port stays.
	for addr, port := range map[string]int{"bm.example.net:54006": 62031, "bm.example.net:62031": 62031, "bm.example.net:62040": 62040} {
		s.Values[KeyAddress] = addr
		if cfg, _, err := d.netConfig(env, s); err != nil || cfg.Port != port {
			t.Errorf("%s: port %d, %v", addr, cfg.Port, err)
		}
	}
	// No password: no fallback.
	delete(s.Values, KeyPassword)
	if _, _, err := d.netConfig(env, s); err == nil || !strings.Contains(err.Error(), BMPasswordNeed) {
		t.Errorf("no password: %v", err)
	}
	sp, _ := mode.Lookup(mode.BM)
	if err := sp.CheckEnv(env, s); err == nil || !strings.Contains(err.Error(), BMPasswordNeed) {
		t.Errorf("check without password: %v", err)
	}
	if m := sp.Missing(env, s); len(m) != 1 || m[0].Key != KeyPassword {
		t.Errorf("missing %+v", m)
	}

	// Rewind, with a hat or without: the Rewind network, no hat options.
	for _, e := range []mode.Env{{Callsign: "N0CALL", Hat: duplexHat}, {Callsign: "N0CALL", Hat: simplexHat}, {Callsign: "N0CALL"}} {
		s := bmSettings("rewind")
		s.Values[KeyESSID] = "07"
		cfg, id, err := d.netConfig(e, s)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Mode != ctl.ModeBM || cfg.Port != 0 || id.RepeaterID != 0 {
			t.Errorf("rewind config %+v %+v", cfg, id)
		}
		for _, k := range []string{"rx_freq", "tx_freq", "rptc_slots", "rf_slots", "power", KeyConnection} {
			if v, ok := cfg.Options[k]; ok {
				t.Errorf("rewind option %s = %q", k, v)
			}
		}
	}
	// No hat: Homebrew saved, Rewind used.
	if cfg, _, _ := d.netConfig(mode.Env{Callsign: "N0CALL"}, bmSettings("homebrew")); cfg.Mode != ctl.ModeBM {
		t.Errorf("no hat built %s", cfg.Mode)
	}
}

// The DMR mode on a BrandMeister master with no hat warns, without blocking.
func TestDMRBrandMeisterNoHatWarning(t *testing.T) {
	sp, _ := mode.Lookup(mode.DMR)
	isBM := func(h string) bool { return h == "bm.example.net" }
	bm := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyPassword: "pw", KeyAddress: "bm.example.net"}}
	other := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyAddress: "other.example.net"}}
	want := "BrandMeister limits Homebrew logins from nodes without an MMDVM hat: audio can stop after the first transmission. Use the BrandMeister mode instead."
	if w := sp.Warnings(mode.Env{IsBMMaster: isBM}, bm); len(w) != 1 || w[0] != want {
		t.Errorf("warnings %v", w)
	}
	if err := sp.CheckEnv(mode.Env{Callsign: "N0CALL", IsBMMaster: isBM}, bm); err != nil {
		t.Errorf("the warning blocks: %v", err)
	}
	if w := sp.Warnings(mode.Env{IsBMMaster: isBM, Hat: duplexHat}, bm); len(w) != 0 {
		t.Errorf("with a hat: %v", w)
	}
	if w := sp.Warnings(mode.Env{IsBMMaster: isBM}, other); len(w) != 0 {
		t.Errorf("other master: %v", w)
	}
	if w := sp.Warnings(mode.Env{}, bm); len(w) != 0 {
		t.Errorf("unknown masters: %v", w)
	}
	bmSp, _ := mode.Lookup(mode.BM)
	if w := bmSp.Warnings(mode.Env{IsBMMaster: isBM}, bm); len(w) != 0 {
		t.Errorf("BrandMeister mode: %v", w)
	}
}

func TestDynamicText(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{
		{0, "TG 91 (dynamic, drops in 15 min unless you key up or it is static in SelfCare)"},
		{3*time.Minute + 10*time.Second, "TG 91 (dynamic, drops in 12 min unless you key up or it is static in SelfCare)"},
		{14*time.Minute + 59*time.Second, "TG 91 (dynamic, drops in 1 min unless you key up or it is static in SelfCare)"},
		{15 * time.Minute, "TG 91 (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)"},
		{time.Hour, "TG 91 (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)"},
	} {
		if got := DynamicText(91, t0, t0.Add(c.ago)); got != c.want {
			t.Errorf("%v: %q", c.ago, got)
		}
	}
}

// The status shows the connection and the dynamic timer, counted from the
// tune and from each RF key-up, on a fake clock.
func TestBMHomebrewStatusTimer(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

	n := newChanNet(network.CodecAMBE)
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, Now: clock, IsBMMaster: func(string) bool { return true }}
	m, err := New(mode.BM, env, bmSettings(""), Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	if err := m.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	sink.Login(ctl.LoginOK, "")
	recvT(t, n.tunes, "tune")
	wait := func(want string) {
		t.Helper()
		var got string
		for i := 0; i < 200; i++ {
			if got = m.Status().Detail; got == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("detail %q, want %q", got, want)
	}
	const tail = " unless you key up or it is static in SelfCare)"
	wait("Homebrew · TG 91 (dynamic, drops in 15 min" + tail)
	advance(3 * time.Minute)
	wait("Homebrew · TG 91 (dynamic, drops in 12 min" + tail)
	advance(13 * time.Minute)
	wait("Homebrew · TG 91 (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)")
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.starts, "StartTX")
	wait("Homebrew · TG 91 (dynamic, drops in 15 min" + tail)

	// Rewind shows its name and no timer; with no hat the detail is the plain one.
	d, _ := lookupDef(mode.BM)
	rm := &Mode{d: d, env: mode.Env{Hat: duplexHat}, s: bmSettings("rewind")}
	if got := rm.statusDetail(mode.Status{State: mode.StateConnected, Detail: "TG 91"}); got != "Rewind · TG 91" {
		t.Errorf("rewind detail %q", got)
	}
	rm.env.Hat = mode.Hat{}
	if got := rm.statusDetail(mode.Status{State: mode.StateConnected, Detail: "TG 91"}); got != "TG 91" {
		t.Errorf("no hat detail %q", got)
	}
}

// The DMR mode on a BrandMeister master has the timer too; on another master it
// keeps the plain detail.
func TestDMRMasterTimer(t *testing.T) {
	isBM := func(h string) bool { return h == "bm.example.net" }
	for addr, wantDyn := range map[string]bool{"bm.example.net": true, "other.example.net": false} {
		s := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyPassword: "pw", KeyAddress: addr}}
		m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL", IsBMMaster: isBM}, s, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if m.dynamic != wantDyn {
			t.Errorf("%s: dynamic %v", addr, m.dynamic)
		}
	}
}

// With both slots of the hat in use the status names the target's slot, and the
// dynamic timer is the one of that slot.
func TestBMHomebrewStatusNamesSlot(t *testing.T) {
	n := newChanNet(network.CodecAMBE)
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, RFBothSlots: true, IsBMMaster: func(string) bool { return true }}
	m, err := New(mode.BM, env, bmSettings(""), Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	sink.Login(ctl.LoginOK, "")
	if tn := recvT(t, n.tunes, "tune"); tn.Slot != 1 {
		t.Errorf("tuned slot %d, want 1", tn.Slot)
	}
	var got string
	for i := 0; i < 200; i++ {
		if got = m.Status().Detail; strings.Contains(got, "TG 91 · TS1 (dynamic") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("detail %q", got)
}
