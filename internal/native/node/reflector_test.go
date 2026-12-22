package node

import (
	"context"
	"errors"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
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
		if _, ok := rfl.at(2).(*rf.Reflector); !ok || rfl.at(1) != rfl.at(2) {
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

// A YSF hat carries YSF natively: nothing is wrapped and Radio is empty (but
// for the Parrot, which names the hat).
func TestReflectorNotOnNativeHat(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{HatMode: HatYSF, ExperimentalModes: true}, nil)
	if e.reflectorRadio(mode.YSF) {
		t.Fatal("reflectorRadio on a YSF hat")
	}
	_ = rfl
	for _, mi := range e.Modes() {
		if mi.Radio != "" && mi.Name != mode.EchoTest {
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
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 54321}); err != nil {
		t.Fatalf("dial: %v", err)
	}
	cs := fakes[mode.YSF].Connects()
	if len(cs) == 0 || cs[len(cs)-1].ID != "54321" {
		t.Fatalf("connects %+v", cs)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 99999}); err == nil {
		t.Fatal("unknown reflector linked")
	}
	// A group call to 4000 is a reflector number (not in this list, so
	// refused); only a private call unlinks.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000}); err == nil {
		t.Fatal("group call to 4000 passed for an unlisted reflector")
	}
	if _, _, d, _ := fakes[mode.YSF].Counts(); d != 0 {
		t.Error("a group call unlinked")
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if _, _, d, _ := fakes[mode.YSF].Counts(); d == 0 {
		t.Error("not disconnected")
	}
}

// The reflector's unlink talkgroup comes from the dial plan.
func TestReflectorConfiguredNumbers(t *testing.T) {
	if rf.EchoTG != 9990 || rf.DefaultUnlinkTG != mode.DefaultUnlinkTG {
		t.Error("rf defaults differ from mode")
	}
	e, rfl, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
	e.cfg.DialPlan = mode.DialPlan{UnlinkTG: 5000}
	e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		return mode.Target{ID: ref, Name: "Example"}, true
	}
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	m := rfl.at(2)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 54321}); err != nil {
		t.Fatalf("dial: %v", err)
	}
	cs := fakes[mode.YSF].Connects()
	if len(cs) == 0 || cs[len(cs)-1].ID != "54321" {
		t.Fatalf("connects %+v", cs)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 5000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if _, _, d, _ := fakes[mode.YSF].Counts(); d == 0 {
		t.Error("not disconnected")
	}
}

// A group call to the talk-through talkgroup talks on the reflector linked
// now (in the web app or from the radio) and never relinks; with nothing
// linked it is not passed on.
func TestReflectorTalkThrough(t *testing.T) {
	for _, name := range []string{mode.YSF, mode.NXDN} {
		e, rfl, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil)
		if err := e.Select(context.Background(), name, nil); err != nil {
			t.Fatal(err)
		}
		m := rfl.at(2)
		if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 7}); !errors.Is(err, mode.ErrCallConsumed) || len(fakes[name].Connects()) != 0 {
			t.Fatalf("%s: unlinked: %v %v", name, err, fakes[name].Connects())
		}
		if err := e.Select(context.Background(), name, &mode.Target{ID: "12345"}); err != nil {
			t.Fatal(err)
		}
		n := len(fakes[name].Connects())
		if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 7}); err != nil {
			t.Fatalf("%s: talk-through: %v", name, err)
		}
		if got := fakes[name].Connects(); len(got) != n || fakes[name].Status().Target.ID != "12345" {
			t.Fatalf("%s: relinked: %v", name, got)
		}
	}
}
