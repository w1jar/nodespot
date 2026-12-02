package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
)

// With a receive frequency and Allow transmit off the driver receives in
// simplex with power 0 and the M3 levels, the offsets are applied, and
// nothing transmits.
func TestModemSettingsReceive(t *testing.T) {
	pw := 80
	m := (&node.MMDVMConfig{RXFreqHz: 441000000, TXFreqHz: 446000000,
		RXOffsetHz: -100, TXOffsetHz: 200, RFPower: &pw}).Resolved() // duplex by default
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

// With Allow transmit on, the settings and the usual hotspot defaults reach
// the driver: duplex, TX invert, levels 50, RF power 100, TX delay 100 ms.
func TestModemSettingsTransmit(t *testing.T) {
	m := (&node.MMDVMConfig{AllowTX: true, RXFreqHz: 441000000}).Resolved()
	s := modemSettings(m, nil)
	if s.RXOnly || s.DetectOnly || !s.AllowTX {
		t.Fatalf("rx only %v, detect only %v, allow TX %v", s.RXOnly, s.DetectOnly, s.AllowTX)
	}
	c := s.Modem
	if !c.Duplex || !c.TXInvert || c.RXLevel != 50 || c.DMRLevel != 50 || c.TXDelay != 100*time.Millisecond || c.ColorCode != 1 {
		t.Errorf("modem config %+v", c)
	}
	if s.Freq.Power != 100 || s.Freq.RX != 441000000 || s.Freq.TX != 441000000 || s.Baud != 115200 {
		t.Errorf("freq %+v", s.Freq)
	}
	// The owner's values win over the defaults.
	off, pw, lv := false, 5, 70
	m = (&node.MMDVMConfig{AllowTX: true, RXFreqHz: 441000000, Duplex: &off, TXInvert: &off, RFPower: &pw,
		TXLevel: &lv, RXLevel: &pw}).Resolved()
	s = modemSettings(m, nil)
	if s.Modem.Duplex || s.Modem.TXInvert || s.Freq.Power != 5 || s.Modem.DMRLevel != 70 || s.Modem.RXLevel != 5 {
		t.Errorf("owner's values: %+v %+v", s.Modem, s.Freq)
	}
	// Allow transmit without a receive frequency does nothing: detect only.
	s = modemSettings((&node.MMDVMConfig{AllowTX: true, TXFreqHz: 446000000}).Resolved(), nil)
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
	m := (&node.MMDVMConfig{AllowTX: true, TXFreqHz: 446000000, RXOffsetHz: 5}).Resolved()
	s := modemSettings(m, nil)
	if !s.DetectOnly || s.RXOnly || s.AllowTX || s.Freq.RX != 0 || s.Freq.TX != 0 {
		t.Errorf("settings %+v", s)
	}
}
