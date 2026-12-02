package node

import (
	"context"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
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

func parrotCodecCfg(codec string) func(*Config) {
	return func(c *Config) {
		c.Modes[mode.EchoTest] = mode.Settings{Values: map[string]string{echotest.KeyCodec: codec}}
	}
}

// Plain passes the radio's frames through ("DMR", no vocoder); any other
// codec is a transcoding test that needs the software AMBE vocoder.
func TestParrotModeInfoPerCodec(t *testing.T) {
	for _, codec := range echotest.Codecs {
		e, _, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{}, parrotCodecCfg(codec))
		mi := modeInfoOf(t, e, mode.EchoTest)
		plain := codec == echotest.CodecPlain
		wantRadio := RadioDMRVocoder
		if plain {
			wantRadio = RadioDMRReplay
		}
		if mi.Radio != wantRadio || mi.HatVocoder == plain || mi.NeedsAmbe == plain {
			t.Errorf("%s: Radio %q hatVocoder %v needsAmbe %v", codec, mi.Radio, mi.HatVocoder, mi.NeedsAmbe)
		}
		if mi.RadioWarning != "" {
			t.Errorf("%s: warning %q", codec, mi.RadioWarning)
		}
	}
	if RadioDMRReplay != "DMR" || RadioDMRVocoder != "DMR, via vocoder" {
		t.Errorf("radio texts %q, %q", RadioDMRReplay, RadioDMRVocoder)
	}
	// Not a DMR hat: the setting alone decides (ambe only), as before.
	e, _, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: HatYSF, ExperimentalModes: true}, parrotCodecCfg(echotest.CodecGSM))
	if mi := modeInfoOf(t, e, mode.EchoTest); mi.HatVocoder || mi.NeedsAmbe || mi.Radio != "" {
		t.Errorf("YSF hat: %+v", mi)
	}
}

// The Parrot is built with the mode's codec, and a changed codec reaches it.
func TestParrotCodecReachesTheParrot(t *testing.T) {
	e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{}, parrotCodecCfg(echotest.CodecULaw))
	if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
		t.Fatal(err)
	}
	pr, ok := rfl.at(2).(*rf.Parrot)
	if !ok || pr.Codec() != echotest.CodecULaw {
		t.Fatalf("slot 2 is %T, codec %v", rfl.at(2), ok && pr.Codec() == echotest.CodecULaw)
	}
	if err := e.SaveMode(mode.EchoTest, mode.Settings{Values: map[string]string{echotest.KeyCodec: echotest.CodecPlain}}); err != nil {
		t.Fatal(err)
	}
	pr, ok = rfl.at(2).(*rf.Parrot)
	if !ok || pr.Codec() != echotest.CodecPlain {
		t.Fatalf("after the change: %T", rfl.at(2))
	}
	if mi := modeInfoOf(t, e, mode.EchoTest); mi.Radio != RadioDMRReplay || mi.NeedsAmbe {
		t.Errorf("after the change: Radio %q needsAmbe %v", mi.Radio, mi.NeedsAmbe)
	}
	if err := e.SaveMode(mode.EchoTest, mode.Settings{Values: map[string]string{echotest.KeyCodec: echotest.CodecGSM}}); err != nil {
		t.Fatal(err)
	}
	if pr, ok = rfl.at(2).(*rf.Parrot); !ok || pr.Codec() != echotest.CodecGSM {
		t.Fatalf("after the second change: %T", rfl.at(2))
	}
}
