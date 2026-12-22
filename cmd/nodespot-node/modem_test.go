package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// A station that may transmit (placeholder data).
var stn = node.Station{Callsign: "N0CALL", DMRID: 1234567}

// With a receive frequency and transmit off (no callsign here) the driver receives in
// simplex with power 0 and the M3 levels, the offsets are applied, and
// nothing transmits.
func TestModemSettingsReceive(t *testing.T) {
	pw := 80
	m := (&node.MMDVMConfig{RXFreqHz: 441000000, TXFreqHz: 446000000,
		RXOffsetHz: -100, TXOffsetHz: 200, RFPower: &pw}).Resolved() // duplex by default; Resolved has no callsign, so no transmit
	s := modemSettings(m, slog.New(slog.DiscardHandler))
	if !s.RXOnly || s.DetectOnly || s.AllowTX {
		t.Errorf("rx only %v, detect only %v, allow TX %v", s.RXOnly, s.DetectOnly, s.AllowTX)
	}
	if s.Port != "/dev/serial0" || s.Baud != 115200 || s.Modem.Duplex || s.Modem.ColorCode != 1 {
		t.Errorf("settings %+v", s)
	}
	if s.Modem.TXInvert || s.Modem.RXLevel != 0 || s.Modem.DMRLevel != 0 || s.Modem.TXDelay != 0 {
		t.Errorf("receive-only config changed from M3: %+v", s.Modem)
	}
	if s.Freq.RX != 440999900 || s.Freq.TX != 446000200 || s.Freq.Power != 0 {
		t.Errorf("freq %+v (offsets on rx and tx, power 0)", s.Freq)
	}
}

// With transmit on (callsign and DMR ID set), the settings and the usual hotspot defaults reach
// the driver: duplex, TX invert, levels 50, RF power 100, TX delay 100 ms.
func TestModemSettingsTransmit(t *testing.T) {
	m := (&node.MMDVMConfig{RXFreqHz: 441000000}).ResolvedFor(stn)
	s := modemSettings(m, nil)
	if s.RXOnly || s.DetectOnly || !s.AllowTX {
		t.Fatalf("rx only %v, detect only %v, allow TX %v", s.RXOnly, s.DetectOnly, s.AllowTX)
	}
	c := s.Modem
	if !c.Duplex || !c.TXInvert || c.RXLevel != 50 || c.DMRLevel != 50 || c.CWIDLevel != 50 || c.TXDelay != 100*time.Millisecond || c.ColorCode != 1 {
		t.Errorf("modem config %+v", c)
	}
	if s.Freq.Power != 100 || s.Freq.RX != 441000000 || s.Freq.TX != 441000000 || s.Baud != 115200 {
		t.Errorf("freq %+v", s.Freq)
	}
	// The owner's values win over the defaults.
	off, pw, lv := false, 5, 70
	m = (&node.MMDVMConfig{RXFreqHz: 441000000, Duplex: &off, TXInvert: &off, RFPower: &pw,
		TXLevel: &lv, RXLevel: &pw, CWIDLevel: &lv}).ResolvedFor(stn)
	s = modemSettings(m, nil)
	if s.Modem.Duplex || s.Modem.TXInvert || s.Freq.Power != 5 || s.Modem.DMRLevel != 70 || s.Modem.RXLevel != 5 || s.Modem.CWIDLevel != 70 {
		t.Errorf("owner's values: %+v %+v", s.Modem, s.Freq)
	}
	// A transmit frequency without a receive frequency does nothing: detect only.
	s = modemSettings((&node.MMDVMConfig{TXFreqHz: 446000000}).ResolvedFor(stn), nil)
	if !s.DetectOnly || s.AllowTX {
		t.Errorf("no receive frequency: %+v", s)
	}
}

// The transmit frequency defaults to the receive one, each with its own offset.
func TestModemSettingsTXDefaultsToRX(t *testing.T) {
	m := (&node.MMDVMConfig{RXFreqHz: 441000000, RXOffsetHz: 100, TXOffsetHz: -300}).Resolved()
	s := modemSettings(m, nil)
	if s.Freq.RX != 441000100 || s.Freq.TX != 440999700 {
		t.Errorf("freq %+v", s.Freq)
	}
}

// With no receive frequency the node only detects the modem.
func TestModemSettingsDetectOnly(t *testing.T) {
	m := (&node.MMDVMConfig{TXFreqHz: 446000000, RXOffsetHz: 5}).ResolvedFor(stn)
	s := modemSettings(m, nil)
	if !s.DetectOnly || s.RXOnly || s.AllowTX || s.Freq.RX != 0 || s.Freq.TX != 0 {
		t.Errorf("settings %+v", s)
	}
}

// Each condition that keeps the hat from transmitting gives the receive-only
// setup; with all of them met it transmits. An old node.json with allowTx
// false still loads (see node's TestMMDVMConfigLoads) and transmits.
func TestModemSettingsTransmitConditions(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		name string
		m    node.MMDVMConfig
		st   node.Station
		why  string
	}{
		{"all set", node.MMDVMConfig{RXFreqHz: 441000000}, stn, ""},
		{"no callsign", node.MMDVMConfig{RXFreqHz: 441000000}, node.Station{DMRID: 1234567}, node.TXOffCallsign},
		{"no DMR ID", node.MMDVMConfig{RXFreqHz: 441000000}, node.Station{Callsign: "N0CALL"}, node.TXOffDMRID},
		{"RF power 0", node.MMDVMConfig{RXFreqHz: 441000000, RFPower: &zero}, stn, node.TXOffPower0},
		{"restore hold", node.MMDVMConfig{RXFreqHz: 441000000, TXHold: true}, stn, node.TXOffHold},
		{"hat mode", node.MMDVMConfig{RXFreqHz: 441000000, HatMode: node.HatYSF, ExperimentalModes: true}, stn, ""},
		{"hat mode, RF power 0", node.MMDVMConfig{RXFreqHz: 441000000, HatMode: node.HatYSF, ExperimentalModes: true, RFPower: &zero}, stn, node.TXOffPower0},
		{"hat mode, restore hold", node.MMDVMConfig{RXFreqHz: 441000000, HatMode: node.HatYSF, ExperimentalModes: true, TXHold: true}, stn, node.TXOffHold},
		{"no frequency", node.MMDVMConfig{TXFreqHz: 446000000}, stn, node.TXOffNoFreq},
	} {
		m := tc.m.ResolvedFor(tc.st)
		s := modemSettings(m, nil)
		if m.TXOff != tc.why || s.AllowTX != (tc.why == "") {
			t.Errorf("%s: why %q, allow TX %v", tc.name, m.TXOff, s.AllowTX)
		}
		if tc.why != "" && tc.why != node.TXOffNoFreq && (!s.RXOnly || s.Freq.Power != 0 || s.Modem.Duplex) {
			t.Errorf("%s: not receive only: %+v", tc.name, s)
		}
	}
}

// A D-Star, YSF, NXDN or P25 hat transmits in simplex, whatever the duplex
// setting, with the transmit level as the deviation of its own mode only.
func TestModemSettingsHatModesTransmit(t *testing.T) {
	pw, lv := 7, 60
	for _, tc := range []struct {
		mode string
		hat  byte
	}{
		{node.HatDStar, mmdvm.ModeDStar}, {node.HatYSF, mmdvm.ModeYSF},
		{node.HatNXDN, mmdvm.ModeNXDN}, {node.HatP25, mmdvm.ModeP25},
	} {
		s := modemSettings((&node.MMDVMConfig{RXFreqHz: 441000000, TXFreqHz: 446000000, HatMode: tc.mode,
			ExperimentalModes: true, RFPower: &pw, TXLevel: &lv}).ResolvedFor(stn), nil)
		if !s.AllowTX || s.RXOnly || s.Hat != tc.hat || s.Modem.Duplex || s.Freq.Power != 7 || s.Freq.TX != 446000000 {
			t.Errorf("%s: %+v", tc.mode, s)
		}
		c := s.Modem
		got := map[byte]float64{mmdvm.ModeDMR: c.DMRLevel, mmdvm.ModeDStar: c.DStarLevel,
			mmdvm.ModeYSF: c.YSFLevel, mmdvm.ModeNXDN: c.NXDNLevel, mmdvm.ModeP25: c.P25Level}
		for m, l := range got {
			if want := map[bool]float64{true: 60}[m == tc.hat]; l != want {
				t.Errorf("%s: %s level %v, want %v", tc.mode, mmdvm.ModeName(m), l, want)
			}
		}
	}
}
