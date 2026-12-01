package node

import (
	"context"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// On a DMR hat Parrot takes the radio through rf.Parrot, with no vocoder: on
// the slot of a simplex hat, and on both slots of a duplex one.
func TestParrotOnDMRHat(t *testing.T) {
	for _, slots := range [][]int{{1, 2}, {2}} {
		e, rfl, _ := bridgeEngine(t, slots, &MMDVMConfig{}, nil)
		if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
			t.Fatal(err)
		}
		for _, n := range slots {
			fm := rfl.at(n)
			if fm == nil {
				t.Fatalf("%v: slot %d is not linked", slots, n)
			}
			if _, ok := fm.(*rf.Bridge); ok {
				t.Errorf("%v: slot %d is a Bridge", slots, n)
			}
			if _, ok := fm.(*rf.Reflector); ok {
				t.Errorf("%v: slot %d is a Reflector", slots, n)
			}
		}
		if n := e.rfNoteText(); n != "" {
			t.Errorf("%v: RF note %q", slots, n)
		}
		mi := modeInfoOf(t, e, mode.EchoTest)
		if mi.Radio != RadioDMRReplay || mi.HatVocoder || mi.NeedsAmbe {
			t.Errorf("%v: Radio %q hatVocoder %v needsAmbe %v", slots, mi.Radio, mi.HatVocoder, mi.NeedsAmbe)
		}
	}
}

// The other hat modes and a node with no hat do not get the Parrot wrapper.
func TestParrotNotElsewhere(t *testing.T) {
	for _, hat := range []string{HatYSF, HatNXDN, HatP25} {
		e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: hat, ExperimentalModes: true}, nil)
		if e.parrotRadio(mode.EchoTest) {
			t.Errorf("%s: parrotRadio", hat)
		}
		if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
			t.Fatal(err)
		}
		if rfl.at(2) != nil {
			t.Errorf("%s: slot 2 is %T", hat, rfl.at(2))
		}
		if mi := modeInfoOf(t, e, mode.EchoTest); mi.Radio != "" {
			t.Errorf("%s: Radio %q", hat, mi.Radio)
		}
		if n := e.rfNoteText(); !strings.Contains(n, "RF calls are not passed to echotest") {
			t.Errorf("%s: note %q", hat, n)
		}
	}
	// Other modes on a DMR hat are not the Parrot.
	e, _, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	for _, n := range []string{mode.AllStar, mode.BM, mode.YSF, mode.P25} {
		if e.parrotRadio(n) {
			t.Errorf("%s: parrotRadio", n)
		}
	}
	// No hat: no RF endpoint.
	plain, err := New(quietConfig(), Options{Radio: radio.NewFake(), Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
		return nil, nil
	}})
	if err == nil && plain.parrotRadio(mode.EchoTest) {
		t.Error("parrotRadio without a hat")
	}
}
