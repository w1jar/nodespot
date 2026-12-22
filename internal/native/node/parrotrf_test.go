package node

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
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
		if mi.Radio != "DMR" || mi.HatVocoder || mi.NeedsAmbe {
			t.Errorf("%v: Radio %q hatVocoder %v needsAmbe %v", slots, mi.Radio, mi.HatVocoder, mi.NeedsAmbe)
		}
	}
}

// On every other hat the Parrot takes the hat's own frames the same way, as a
// call the hat can send: from the node's callsign on YSF and D-Star, from the
// NXDN ID on NXDN and from the DMR ID on P25.
func TestParrotOnOtherHats(t *testing.T) {
	for _, c := range []struct {
		hat   string
		codec network.Codec
		size  int
		src   string
		id    uint32
		text  string
	}{
		{HatYSF, network.CodecAMBE, 7, "N0CALL", 0, "YSF"},
		{HatNXDN, network.CodecAMBE, 7, "", 1997, "NXDN"},
		{HatP25, network.CodecIMBE, 11, "", 1234567, "P25"},
		{HatDStar, network.CodecDStar, 12, "N0CALL", 0, "D-Star"},
	} {
		e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: c.hat, ExperimentalModes: true}, func(cfg *Config) {
			cfg.Station.Callsign, cfg.Station.DMRID, cfg.Station.NXDNID = "N0CALL", 1234567, 1997
			cfg.Modes[mode.EchoTest] = mode.Settings{Values: map[string]string{echotest.KeyDelay: "0"}}
		})
		if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
			t.Fatal(err)
		}
		p, ok := rfl.at(2).(*rf.Parrot)
		if !ok {
			t.Fatalf("%s: slot 2 is %T", c.hat, rfl.at(2))
		}
		if got, _ := p.FrameCodec(); got != c.codec {
			t.Errorf("%s: codec %v", c.hat, got)
		}
		if n := e.rfNoteText(); n != "" {
			t.Errorf("%s: note %q", c.hat, n)
		}
		if mi := modeInfoOf(t, e, mode.EchoTest); mi.Radio != c.text || mi.HatVocoder || mi.NeedsAmbe {
			t.Errorf("%s: Radio %q hatVocoder %v needsAmbe %v", c.hat, mi.Radio, mi.HatVocoder, mi.NeedsAmbe)
		}
		p.SetFrames(true)
		if err := p.SendHeader(network.CallHeader{Call: 1, Src: "N1CALL", SrcID: 55, TG: 2002, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		want := bytes.Repeat([]byte{0x42}, c.size)
		if err := p.SendFrame(network.VoiceFrame{Codec: c.codec, Data: want}); err != nil {
			t.Fatal(err)
		}
		if err := p.EndFrames(); err != nil {
			t.Fatal(err)
		}
		for _, k := range []mode.FrameKind{mode.FrameHeader, mode.FrameVoice, mode.FrameEnd} {
			select {
			case ev := <-p.RecvFrames():
				h := ev.Header
				if ev.Kind != k || k == mode.FrameVoice && !bytes.Equal(ev.Frame.Data, want) {
					t.Errorf("%s: event %+v, want kind %v", c.hat, ev, k)
				}
				if k == mode.FrameHeader && (c.src != "" && h.Src != c.src || c.id != 0 && h.SrcID != c.id || h.TG != 2002) {
					t.Errorf("%s: header %+v", c.hat, h)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: no playback", c.hat)
			}
		}
		p.SetFrames(false)
	}
}

// Only the Parrot is the Parrot, and a node with no hat has none for a radio.
func TestParrotNotElsewhere(t *testing.T) {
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

// A codec saved for an analog radio changes nothing on a hat: the radio's
// frames go through as they came, in every hat mode, and no vocoder is needed.
func TestParrotOnHatHasNoCodec(t *testing.T) {
	for hat, name := range map[string]string{HatDMR: "DMR", HatYSF: "YSF", HatNXDN: "NXDN", HatP25: "P25", HatDStar: "D-Star"} {
		for _, codec := range echotest.Codecs {
			e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: hat, ExperimentalModes: true}, parrotCodecCfg(codec))
			mi := modeInfoOf(t, e, mode.EchoTest)
			if mi.Radio != name || mi.RadioWarning != "" || mi.HatVocoder || mi.NeedsAmbe {
				t.Errorf("%s hat, %s: Radio %q warning %q hatVocoder %v needsAmbe %v", hat, codec, mi.Radio, mi.RadioWarning, mi.HatVocoder, mi.NeedsAmbe)
			}
			if got := e.parrotCodecOf(mode.EchoTest); got != echotest.CodecPlain {
				t.Errorf("%s hat, %s: levels for codec %q", hat, codec, got)
			}
			if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
				t.Fatal(err)
			}
			if _, ok := rfl.at(2).(*rf.Parrot); !ok {
				t.Errorf("%s hat, %s: slot 2 is %T", hat, codec, rfl.at(2))
			}
		}
	}
}
