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
		if mi.Radio != RadioDMRReplay || mi.HatVocoder || mi.NeedsAmbe {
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
	// On the other hats the text names the hat, and what needs the vocoder
	// follows its codec: P25's IMBE is coded without it, D-Star's not at all.
	for _, c := range []struct {
		hat, codec, radio string
		voc               bool
	}{
		{HatYSF, echotest.CodecGSM, "YSF, via vocoder", true},
		{HatNXDN, echotest.CodecAMBE, "NXDN, via vocoder", true},
		{HatP25, echotest.CodecIMBE, "P25, transcoded", false},
		{HatP25, echotest.CodecAMBE, "P25, via vocoder", true},
		{HatDStar, echotest.CodecGSM, "D-Star", false},
	} {
		e, _, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: c.hat, ExperimentalModes: true}, parrotCodecCfg(c.codec))
		if mi := modeInfoOf(t, e, mode.EchoTest); mi.Radio != c.radio || mi.HatVocoder != c.voc || mi.NeedsAmbe != c.voc {
			t.Errorf("%s hat, %s: Radio %q hatVocoder %v needsAmbe %v", c.hat, c.codec, mi.Radio, mi.HatVocoder, mi.NeedsAmbe)
		}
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
