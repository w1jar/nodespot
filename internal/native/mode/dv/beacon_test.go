package dv

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestBeaconSettings(t *testing.T) {
	d, ok := lookupDef(mode.Beacon)
	if !ok {
		t.Fatal("no Beacon def")
	}
	// The hotspot key is a write-only secret that no backup holds.
	found := false
	for _, f := range d.fields {
		if f.Key == KeyPassword {
			found = f.Secret && f.NeverBackup && f.Required && f.Kind == mode.FieldPassword
		}
	}
	if !found {
		t.Error("the hotspot key must be a required, secret, never-backed-up password field")
	}
	// With no server address (there is no built-in server) the mode refuses to start.
	s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX"}}
	if err := d.spec().CheckEnv(mode.Env{Callsign: "K1ABC"}, s); err == nil {
		t.Error("a Beacon mode with no server address passed the check")
	}
	s.Values[KeyAddress] = "beacon.example.net"
	if err := d.spec().CheckEnv(mode.Env{Callsign: "K1ABC"}, s); err != nil {
		t.Errorf("check: %v", err)
	}
}

// Two modes may not log in to the QSO One server with the same ID.
func TestBeaconSameNetwork(t *testing.T) {
	a := mode.Settings{Values: map[string]string{KeyAddress: "beacon.example.net"}}
	b := mode.Settings{Values: map[string]string{KeyAddress: "BEACON.example.net:62031"}}
	if name, same := SameLoginNetwork(mode.Env{}, mode.Beacon, a, mode.DMR, b); !same || name != "beacon.example.net" {
		t.Errorf("same network = %q %v", name, same)
	}
	if _, same := SameLoginNetwork(mode.Env{}, mode.Beacon, a, mode.TGIF, mode.Settings{}); same {
		t.Error("Beacon and TGIF are different networks")
	}
}

// There is no built-in server: the address is required with no default, the port starts at 62031 and can be
// changed, and a missing address is refused with a pointer to My hotspots.
func TestBeaconServerSettings(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	var addr, port mode.Field
	for _, f := range d.fields {
		switch f.Key {
		case KeyAddress:
			addr = f
		case KeyPort:
			port = f
		}
	}
	if !addr.Required || addr.Default != "" || !port.Required || port.Default != "62031" || port.Kind != mode.FieldNumber {
		t.Fatalf("address %+v port %+v", addr, port)
	}
	sp := d.spec()
	s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX"}}
	err := sp.CheckEnv(mode.Env{Callsign: "K1ABC"}, s)
	if err == nil || !strings.Contains(err.Error(), "My hotspots on qso1.net") {
		t.Fatalf("missing address: %v", err)
	}
	if m := sp.Missing(mode.Env{Callsign: "K1ABC"}, s); len(m) != 1 || m[0].Key != KeyAddress {
		t.Fatalf("missing %+v", m)
	}
	s.Values[KeyAddress] = "beacon.example.net"
	if err := sp.CheckEnv(mode.Env{Callsign: "K1ABC"}, s); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := d.netConfig(mode.Env{Callsign: "K1ABC"}, s)
	if err != nil || cfg.Address != "beacon.example.net" || cfg.Port != 62031 || cfg.Mode != ctl.ModeBeacon {
		t.Fatalf("default port: %+v %v", cfg, err)
	}
	s.Values[KeyPort] = "62099"
	if cfg, _, err = d.netConfig(mode.Env{Callsign: "K1ABC"}, s); err != nil || cfg.Port != 62099 {
		t.Fatalf("port 62099: %+v %v", cfg, err)
	}
	for _, bad := range []string{"0", "70000", "x"} {
		s.Values[KeyPort] = bad
		if sp.CheckEnv(mode.Env{Callsign: "K1ABC"}, s) == nil {
			t.Errorf("port %q accepted", bad)
		}
	}
	s.Values[KeyPort] = "62031"
	s.Values[KeyAddress] = "beacon.example.net:62031"
	if sp.CheckEnv(mode.Env{Callsign: "K1ABC"}, s) == nil {
		t.Error("an address with a port was accepted")
	}
}

// The tile shows the room that was picked (Room 38306), not the talkgroup the voice goes to.
func TestBeaconDescribesTheRoom(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	m := &Mode{d: d}
	if got := m.describe(mode.Target{ID: "38306"}); got != "Room 38306" {
		t.Errorf("describe = %q", got)
	}
	tg, _ := lookupDef(mode.TGIF)
	if got := (&Mode{d: tg}).describe(mode.Target{ID: "91"}); got != "TG 91" {
		t.Errorf("TGIF describe = %q", got)
	}
}

// A radio keyed on TG 9 (where a Beacon node talks) does not leave the room; keyed on another room's number it
// moves there, the tile saying Room <number>.
func TestBeaconRFOnTG9StaysInTheRoom(t *testing.T) {
	m, n, _ := startFrames(t, mode.Beacon, mode.Target{ID: "38306"}, network.CodecAMBE)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: ctl.BeaconTalkTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != ctl.BeaconTalkTG {
		t.Errorf("StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
	if got := targetID(m); got != "38306" {
		t.Errorf("target %q after a call on TG 9", got)
	}
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 38305, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "retune"); tu.TG != 38305 {
		t.Errorf("retune %+v", tu)
	}
	if st := m.Status(); st.Detail != "Room 38305" {
		t.Errorf("status %+v", st)
	}
}
