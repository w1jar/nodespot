package node

import (
	"context"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

func timeslots(name, v string) func(*Config) {
	return func(c *Config) {
		vals := map[string]string{"timeslots": v}
		for k, x := range c.Modes[name].Values {
			vals[k] = x
		}
		c.Modes[name] = mode.Settings{Values: vals}
	}
}

// A mode on one slot of a duplex hat hears the radio on either slot: a call on
// the other slot reaches it with the header's slot rewritten to the mode's,
// and the mode's calls go back on the slot the radio last used.
func TestSingleSlotModeHearsEitherSlot(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*Config)
		slot int
	}{
		{mode.TGIF, timeslots(mode.TGIF, "2"), 2},
		{mode.TGIF, timeslots(mode.TGIF, "1"), 1},
		{mode.Beacon, func(cfg *Config) {
			cfg.Modes[mode.Beacon] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
		}, 2},
	} {
		e, rfl, fakes := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, c.set)
		if err := e.Select(context.Background(), c.name, &mode.Target{ID: "91"}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		fm := fakes[c.name]
		_ = fm
		for _, from := range []int{1, 2} {
			if err := rfl.rawAt(from).SendHeader(network.CallHeader{Call: uint64(from), SrcID: 1234567, TG: 91, Slot: from}); err != nil {
				t.Fatalf("%s: RF on TS%d: %v", c.name, from, err)
			}
			_ = rfl.rawAt(from).EndFrames()
		}
		ff, ok := rfl.at(c.slot).(*frameFake)
		if !ok {
			t.Fatalf("%s: slot %d is %T", c.name, c.slot, rfl.at(c.slot))
		}
		ff.mu.Lock()
		hdrs := append([]network.CallHeader(nil), ff.hdrs...)
		ff.mu.Unlock()
		if len(hdrs) != 2 || hdrs[0].Slot != c.slot || hdrs[1].Slot != c.slot {
			t.Errorf("%s: headers %+v, want both on slot %d", c.name, hdrs, c.slot)
		}
		if got := rfl.at(1) != rfl.at(2); got {
			t.Errorf("%s: the two slots link different modes", c.name)
		}
		// The announcement goes out on the slot the radio last used (TS2).
		if in := e.activeInstance(); in != nil {
			a, _ := e.hatCallFor(in, 1234567, mode.DialPlan{}, false)
			if a.Slot != 2 {
				t.Errorf("%s: announcement on TS%d, want TS2 (the radio last used it)", c.name, a.Slot)
			}
		}
	}
}

// A mode on both slots keeps one view per slot.
func TestBothSlotsModeKeepsSlotViews(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if rfl.at(1) == rfl.at(2) {
		t.Error("TGIF on both slots shares one view")
	}
	if e.radioLast.Load() != nil {
		t.Error("a both-slots mode follows the radio's slot")
	}
}

// The Beacon "ID for app callers" and "Show calls on" settings, and the DMR ID
// the Beacon mode logs in with (its own, else the station's), reach the RF
// endpoint when the settings are applied.
func TestBeaconAirReachesTheEndpoint(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	for _, c := range []struct {
		name string
		vals map[string]string
		st   uint32
		want rf.BeaconAir
	}{
		{"defaults", nil, 3100001, rf.BeaconAir{OwnID: 3100001}},
		{"both on, mode ID", map[string]string{"app_caller_id": "zero", "show_tg": "room", "dmr_id": "3100002"}, 3100001,
			rf.BeaconAir{OwnID: 3100002, ZeroAppID: true, ShowRoom: true}},
		{"zero, station ID", map[string]string{"app_caller_id": "zero"}, 3100001, rf.BeaconAir{OwnID: 3100001, ZeroAppID: true}},
		{"explicit defaults", map[string]string{"app_caller_id": "station", "show_tg": "9"}, 0, rf.BeaconAir{}},
	} {
		cfg := e.Config()
		cfg.Station.DMRID = c.st
		cfg.Modes[mode.Beacon] = mode.Settings{Values: c.vals}
		e.applyModemTimers(cfg)
		r.mu.Lock()
		got := r.air
		r.mu.Unlock()
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
