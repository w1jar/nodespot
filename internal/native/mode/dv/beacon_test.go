package dv

import (
	"errors"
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

// Beacon is timeslot 2 only: the settings page has no Timeslots or Timeslot field, and a slot or timeslots value
// saved before they went away, or both slots on a duplex hat, never reaches the network options.
func TestBeaconTimeslot2Only(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	for _, f := range d.fields {
		if f.Key == KeyTimeslots || f.Key == mode.KeySlot {
			t.Errorf("Beacon has a %q field", f.Key)
		}
	}
	vals := map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net",
		"slot": "1", KeyTimeslots: slotsOne}
	s := mode.Settings{Values: vals}
	for _, env := range []mode.Env{
		{Callsign: "K1ABC"},
		{Callsign: "K1ABC", RFBothSlots: true},
		{Callsign: "K1ABC", RFBothSlots: true, RFSlot: 1},
		{Callsign: "K1ABC", RFSplit: true},
	} {
		if err := d.spec().CheckEnv(env, s); err != nil {
			t.Errorf("stale values fail the check: %v", err)
		}
		cfg, _, err := d.netConfig(env, s)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Options["slot"] != "2" {
			t.Errorf("env %+v: slot %q, want 2", env, cfg.Options["slot"])
		}
		if _, ok := cfg.Options["rf_slots"]; ok {
			t.Errorf("env %+v: rf_slots set", env)
		}
	}
}

// "Talk on" is an Advanced choice of two: TG 9 (also when missing) maps to talk_tg=9, the room number to 0;
// anything else is refused.
func TestBeaconTalkOn(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	f, ok := d.field(KeyTalkTG)
	if !ok || f.Kind != mode.FieldSelect || !f.Advanced || f.Default != TalkOnTG9 || len(f.Options) != 2 {
		t.Fatalf("Talk on field: %+v", f)
	}
	env := mode.Env{Callsign: "K1ABC"}
	for _, c := range []struct{ v, want string }{{"", "9"}, {TalkOnTG9, "9"}, {TalkOnRoom, "0"}} {
		s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net"}}
		if c.v != "" {
			s.Values[KeyTalkTG] = c.v
		}
		if err := d.spec().CheckEnv(env, s); err != nil {
			t.Fatalf("%q: %v", c.v, err)
		}
		cfg, _, err := d.netConfig(env, s)
		if err != nil || cfg.Options["talk_tg"] != c.want {
			t.Errorf("%q: talk_tg=%q err %v, want %q", c.v, cfg.Options["talk_tg"], err, c.want)
		}
	}
	s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net", KeyTalkTG: "8"}}
	if d.spec().CheckEnv(env, s) == nil {
		t.Error("Talk on 8 accepted")
	}
}

// A radio's key-up on another room's number dials that room (the tune, with its key-up, comes before the call's
// StartTX), also while a call of the room is being received; the call to the current room, 4000 and a private
// call behave as on the other DMR networks.
func TestBeaconRFDialsRoom(t *testing.T) {
	m, n, sink := startFrames(t, mode.Beacon, mode.Target{ID: "38306"}, network.CodecAMBE)
	sink.Header(network.CallHeader{Call: 50, SrcID: 7654321, TG: ctl.BeaconTalkTG, Slot: 2})
	waitFor(t, "rx", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.rx[m.rxKey(2)].on })
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 38301, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "retune"); tu.TG != 38301 {
		t.Errorf("retune %+v", tu)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 38301 || h.Private {
		t.Errorf("StartTX %+v", h)
	}
	if got := targetID(m); got != "38301" || m.Status().Detail != "Room 38301" {
		t.Errorf("target %q, status %+v", got, m.Status())
	}
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")

	// The room now tuned: no key-up.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 38301, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.starts, "StartTX")
	quiet(t, n.tunes, "tune")
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")

	// A private call to a room number stays private and tunes nothing.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 38305, Private: true, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 38305 || !h.Private {
		t.Errorf("private StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
	if got := targetID(m); got != "38301" {
		t.Errorf("target %q after a private call", got)
	}
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")

	// 4000 unlinks and is not passed on.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Slot: 2}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Errorf("4000: %v", err)
	}
	if got := targetID(m); got != "" {
		t.Errorf("target %q after 4000", got)
	}
}

// A QSO One echo room answers with the radio's own DMR ID: Beacon is exempt
// from the RF loop guard, other DMR networks are not.
func TestBeaconLoopGuardExempt(t *testing.T) {
	for name, want := range map[string]bool{mode.Beacon: true, mode.TGIF: false, mode.DMR: false} {
		d, ok := lookupDef(name)
		if !ok {
			t.Fatalf("no %s def", name)
		}
		if got := (&Mode{d: d}).LoopGuardExempt(); got != want {
			t.Errorf("%s: LoopGuardExempt = %v, want %v", name, got, want)
		}
	}
}

func TestBeaconEchoRoomsSetting(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	f, ok := d.field(KeyEchoRooms)
	if !ok || !f.Advanced || f.Default != "" {
		t.Fatalf("Echo rooms field = %+v, %v: want an advanced field, empty by default", f, ok)
	}
	base := map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net"}
	check := func(v string) error {
		s := mode.Settings{Values: map[string]string{KeyEchoRooms: v}}
		for k, x := range base {
			s.Values[k] = x
		}
		return d.spec().CheckEnv(mode.Env{Callsign: "K1ABC"}, s)
	}
	for _, v := range []string{"", "38999", "38999, 39001 39002", "1,16777215"} {
		if err := check(v); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
	for _, v := range []string{"abc", "0", "16777216", "38999, x", "-5"} {
		if err := check(v); err == nil {
			t.Errorf("%q passed", v)
		}
	}
	// The setting is the node's own: it is not a network option.
	s := mode.Settings{Values: map[string]string{KeyEchoRooms: "38999"}}
	if l, _ := ParseEchoRooms(s.Values[KeyEchoRooms]); len(l) != 1 || l[0] != 38999 {
		t.Errorf("parsed %v", l)
	}
}

// The Beacon "ID for app callers" and "Show calls on" settings are advanced selects with the old behavior as the
// default, saved as they are, refused when unknown, and read by AppCallerZero and ShowOnRoomNumber.
func TestBeaconAirSettings(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	for _, c := range []struct {
		key, def, other string
		labels          map[string]string
	}{
		{KeyAppCaller, AppIDStation, AppIDZero, map[string]string{AppIDStation: "My station ID", AppIDZero: "0 (none)"}},
		{KeyShowTG, ShowOnTG9, ShowOnRoom, map[string]string{ShowOnTG9: "TG 9", ShowOnRoom: "The room number"}},
	} {
		f, ok := d.field(c.key)
		if !ok || f.Kind != mode.FieldSelect || !f.Advanced || f.Default != c.def || len(f.Options) != 2 || f.Options[1] != c.other {
			t.Fatalf("%s field: %+v", c.key, f)
		}
		for o, l := range c.labels {
			if f.OptionLabels[o] != l {
				t.Errorf("%s label of %q = %q, want %q", c.key, o, f.OptionLabels[o], l)
			}
		}
		s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net", c.key: c.other}}
		if err := d.spec().CheckEnv(mode.Env{Callsign: "K1ABC"}, s); err != nil {
			t.Errorf("%s=%s refused: %v", c.key, c.other, err)
		}
		s.Values[c.key] = "bogus"
		if d.spec().CheckEnv(mode.Env{Callsign: "K1ABC"}, s) == nil {
			t.Errorf("%s=bogus accepted", c.key)
		}
	}
	if AppCallerZero(mode.Settings{}) || !AppCallerZero(mode.Settings{Values: map[string]string{KeyAppCaller: AppIDZero}}) ||
		AppCallerZero(mode.Settings{Values: map[string]string{KeyAppCaller: AppIDStation}}) {
		t.Error("AppCallerZero")
	}
	if ShowOnRoomNumber(mode.Settings{}) || !ShowOnRoomNumber(mode.Settings{Values: map[string]string{KeyShowTG: ShowOnRoom}}) ||
		ShowOnRoomNumber(mode.Settings{Values: map[string]string{KeyShowTG: ShowOnTG9}}) {
		t.Error("ShowOnRoomNumber")
	}
}

// Talkback with "Show calls on: the room number": the radio keys up on the room the mode is tuned to (the number
// it now shows calls on): nothing retunes and the call reaches the network, which sends it on the talk talkgroup
// (TG 9; see homebrew TestBeaconRoomKeyUpThenTalkOnTG9).
func TestBeaconRFOnTunedRoomDoesNotRetune(t *testing.T) {
	m, n, _ := startFrames(t, mode.Beacon, mode.Target{ID: "38306"}, network.CodecAMBE)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 38306, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 38306 {
		t.Errorf("StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
	if got := targetID(m); got != "38306" {
		t.Errorf("target %q", got)
	}
}

// The node's own Beacon settings never reach the network client as options.
func TestBeaconNodeSettingsAreNotNetworkOptions(t *testing.T) {
	d, _ := lookupDef(mode.Beacon)
	s := mode.Settings{Values: map[string]string{KeyDMRID: "3100001", KeyPassword: "QB1-XXXX-XXXX", KeyAddress: "beacon.example.net",
		KeyEchoRooms: "38001", KeyAppCaller: "zero", KeyShowTG: "room"}}
	cfg, _, err := d.netConfig(mode.Env{Callsign: "K1ABC"}, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{KeyEchoRooms, KeyAppCaller, KeyShowTG} {
		if _, ok := cfg.Options[k]; ok {
			t.Errorf("%s was passed to the network client", k)
		}
	}
}
