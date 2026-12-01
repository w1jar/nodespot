package node

import (
	"context"
	"errors"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// On a DMR hat, YSF and NXDN take the radio through rf.Reflector on the one
// slot (TS2 of a duplex hat), and the Modes card says the radio is repacked.
func TestReflectorModesOnDMRHat(t *testing.T) {
	for _, name := range []string{mode.YSF, mode.NXDN} {
		e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
		if err := e.Select(context.Background(), name, &mode.Target{ID: "12345"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, ok := rfl.at(2).(*rf.Reflector); !ok || rfl.at(1) != nil {
			t.Fatalf("%s: slots %T %T", name, rfl.at(1), rfl.at(2))
		}
		if n := e.rfNoteText(); n != "" {
			t.Errorf("%s: RF note %q", name, n)
		}
		found := false
		for _, mi := range e.Modes() {
			if mi.Name == name {
				found = true
				if mi.Radio != RadioDMRRepacked {
					t.Errorf("%s: Radio %q", name, mi.Radio)
				}
			}
			if mi.Name != name && mi.Radio != "" && mi.Name != mode.YSF && mi.Name != mode.NXDN && mi.Name != mode.EchoTest && !IsBridgeMode(mi.Name) {
				t.Errorf("%s: Radio %q", mi.Name, mi.Radio)
			}
		}
		if !found {
			t.Fatalf("%s not in Modes", name)
		}
	}
}

// Simplex hat: the one slot.
func TestReflectorSimplexSlot(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rfl.at(2).(*rf.Reflector); !ok {
		t.Fatalf("slot 2 %T", rfl.at(2))
	}
}

// A YSF hat carries YSF natively: nothing is wrapped and Radio is empty.
func TestReflectorNotOnNativeHat(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{HatMode: HatYSF, ExperimentalModes: true}, nil)
	if e.reflectorRadio(mode.YSF) {
		t.Fatal("reflectorRadio on a YSF hat")
	}
	_ = rfl
	for _, mi := range e.Modes() {
		if mi.Radio != "" {
			t.Errorf("%s: Radio %q", mi.Name, mi.Radio)
		}
	}
}

// A call dialed on the radio links the reflector found in the host lists
// and a TG 4000 call unlinks it.
func TestReflectorDialFromRadio(t *testing.T) {
	e, rfl, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
	e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		if m == mode.YSF && ref == "54321" {
			return mode.Target{ID: "54321", Name: "Example"}, true
		}
		return mode.Target{}, false
	}
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	m := rfl.at(2)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 754321}); err != nil {
		t.Fatalf("dial: %v", err)
	}
	cs := fakes[mode.YSF].Connects()
	if len(cs) == 0 || cs[len(cs)-1].ID != "54321" {
		t.Fatalf("connects %+v", cs)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 799999}); err == nil {
		t.Fatal("unknown reflector linked")
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if _, _, d, _ := fakes[mode.YSF].Counts(); d == 0 {
		t.Error("not disconnected")
	}
}

// The reflector's dial prefix and unlink talkgroup are the mode's settings.
func TestReflectorConfiguredNumbers(t *testing.T) {
	if p, u := dv.ReflectorRadio(mode.Settings{}); p != rf.DefaultDialPrefix || rf.MaxDialPrefix != 166 || rf.EchoTG != 9990 || u != rf.DefaultUnlinkTG {
		t.Errorf("dv defaults %d %d differ from rf", p, u)
	}
	for _, c := range []struct {
		set          map[string]string
		prefix, unlk uint32
	}{
		{nil, 7, 4000},
		{map[string]string{"dmr_dial_prefix": "9", "dmr_unlink_tg": "5000"}, 9, 5000},
		{map[string]string{"dmr_dial_prefix": "bad", "dmr_unlink_tg": "9990"}, 7, 4000},
	} {
		p, u := dv.ReflectorRadio(mode.Settings{Values: c.set})
		if p != c.prefix || u != c.unlk {
			t.Errorf("%v: %d %d", c.set, p, u)
		}
	}
	e, rfl, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
	e.cfg.Modes[mode.YSF] = mode.Settings{Values: map[string]string{"dmr_dial_prefix": "9", "dmr_unlink_tg": "5000"}}
	e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		return mode.Target{ID: ref, Name: "Example"}, true
	}
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	m := rfl.at(2)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 954321}); err != nil {
		t.Fatalf("dial: %v", err)
	}
	cs := fakes[mode.YSF].Connects()
	if len(cs) == 0 || cs[len(cs)-1].ID != "54321" {
		t.Fatalf("connects %+v", cs)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 5000}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if _, _, d, _ := fakes[mode.YSF].Counts(); d == 0 {
		t.Error("not disconnected")
	}
}
