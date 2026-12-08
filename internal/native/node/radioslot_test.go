package node

import (
	"context"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	_ "github.com/w1jar/nodespot/internal/native/mode/all"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// markModem is a modem that records the mark slot the engine pushes.
type markModem struct {
	testModem
	mmu  sync.Mutex
	mark int
}

func (m *markModem) SetMarkSlot(s int) {
	m.mmu.Lock()
	m.mark = s
	m.mmu.Unlock()
}

func (m *markModem) slot() int {
	m.mmu.Lock()
	defer m.mmu.Unlock()
	return m.mark
}

func slotSetting(name, slot string) func(*Config) {
	return func(c *Config) {
		s := c.Modes[name]
		v := map[string]string{mode.KeySlot: slot}
		for k, x := range s.Values {
			v[k] = x
		}
		c.Modes[name] = mode.Settings{Values: v}
	}
}

// Every mode a DMR radio on the hat reaches without being a DMR network has
// the advanced, hat-only Timeslot setting, default 2; the DMR networks keep
// theirs.
func TestRadioSlotField(t *testing.T) {
	for _, name := range []string{mode.YSF, mode.NXDN, mode.AllStar, mode.EchoLink, mode.P25, mode.M17, mode.EchoTest, mode.TGIF, mode.DMR} {
		sp, ok := mode.Lookup(name)
		if !ok {
			t.Fatalf("%s: no spec", name)
		}
		f, ok := sp.Field(mode.KeySlot)
		if !ok || f.Default != "2" || !f.Advanced || len(f.Options) != 2 {
			t.Errorf("%s: slot field %+v", name, f)
		}
		if name != mode.TGIF && name != mode.DMR && !f.HatOnly {
			t.Errorf("%s: slot field is not hat-only", name)
		}
		if mode.RadioSlot(mode.Settings{}) != 2 {
			t.Fatal("default slot is not 2")
		}
	}
	if mode.RadioSlot(mode.Settings{Values: map[string]string{mode.KeySlot: "1"}}) != 1 {
		t.Error("slot 1 not read")
	}
}

// A duplex hat links the reflector and the bridge to the mode's Timeslot,
// slot 2 when unset.
func TestDuplexLinksModeToItsTimeslot(t *testing.T) {
	for _, c := range []struct {
		name string
		slot string // "": unset
		want int
	}{
		{mode.YSF, "", 2}, {mode.YSF, "2", 2}, {mode.YSF, "1", 1},
		{mode.NXDN, "1", 1},
	} {
		var set []func(*Config)
		if c.slot != "" {
			set = append(set, slotSetting(c.name, c.slot))
		}
		e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, set...)
		if err := e.Select(context.Background(), c.name, &mode.Target{ID: "12345"}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		other := 3 - c.want
		if _, ok := rfl.at(c.want).(*rf.Reflector); !ok || rfl.at(other) != rfl.at(c.want) {
			t.Errorf("%s slot %q: slots %T %T, want a reflector on %d only", c.name, c.slot, rfl.at(1), rfl.at(2), c.want)
		}
	}
	for _, c := range []struct {
		name string
		slot string
		want int
	}{
		{mode.AllStar, "", 2}, {mode.AllStar, "1", 1}, {mode.EchoLink, "1", 1}, {mode.P25, "1", 1}, {mode.M17, "2", 2},
	} {
		var set func(*Config)
		if c.slot != "" {
			set = slotSetting(c.name, c.slot)
		}
		e, rfl, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, set)
		if err := e.Select(context.Background(), c.name, nil); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		other := 3 - c.want
		if _, ok := rfl.at(c.want).(*rf.Bridge); !ok || rfl.at(other) != rfl.at(c.want) {
			t.Errorf("%s slot %q: slots %T %T, want a bridge on %d only", c.name, c.slot, rfl.at(1), rfl.at(2), c.want)
		}
	}
}

// A simplex hat keeps its one slot and tells the modem which slot to mark
// calls with: the active mode's Timeslot, 2 when unset, and 2 again with no
// mode.
func TestSimplexMarkSlotFollowsMode(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{}, nil, slotSetting(mode.YSF, "1"), slotSetting(mode.TGIF, "1"))
	mm := &markModem{}
	e.o.Modem = mm
	for _, c := range []struct {
		name string
		want int
	}{{mode.YSF, 1}, {mode.NXDN, 2}, {mode.TGIF, 1}} {
		if err := e.Select(context.Background(), c.name, &mode.Target{ID: "12345"}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := mm.slot(); got != c.want {
			t.Errorf("%s: mark slot %d, want %d", c.name, got, c.want)
		}
		if rfl.at(2) == nil || rfl.at(1) != nil {
			t.Errorf("%s: slots %T %T, want the one slot 2", c.name, rfl.at(1), rfl.at(2))
		}
	}
	e.syncRF(nil)
	if mm.slot() != 2 {
		t.Errorf("no mode: mark slot %d, want 2", mm.slot())
	}
}
