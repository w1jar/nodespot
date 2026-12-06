package dv

import (
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// In Split a DMR network is a simplex hotspot on its own TS2, whatever the
// Timeslot setting says: the node carries the calls to the radio slot.
func TestSplitNetworkSlot(t *testing.T) {
	d, _ := lookupDef(mode.TGIF)
	s := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", mode.KeySlot: "1"}}
	hat := mode.Hat{Set: true, RXHz: 441000000, TXHz: 441000000, ColorCode: 1, PowerPct: -1}
	cfg, _, err := d.netConfig(mode.Env{RFSplit: true, Hat: hat}, s)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Options["slot"] != "2" {
		t.Errorf("slot %q, want 2", cfg.Options["slot"])
	}
	if _, ok := cfg.Options["rf_slots"]; ok {
		t.Errorf("rf_slots set in Split: %v", cfg.Options)
	}
	if cfg.Options["rx_freq"] != cfg.Options["tx_freq"] {
		t.Errorf("not a simplex login: %v", cfg.Options)
	}
}
