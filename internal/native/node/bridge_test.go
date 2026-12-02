package node

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// numberAMBE is a vocoder whose frames carry one number: Decode fills the
// audio with f[0] and Encode returns a frame of the first sample.
type numberAMBE struct{}

func (numberAMBE) Encode(_ context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return [vocoder.AMBEBytes]byte{byte(pcm[0])}, nil
}

func (numberAMBE) Decode(_ context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	var pcm [vocoder.PCMSamples]int16
	for i := range pcm {
		pcm[i] = int16(b[0])
	}
	return pcm, nil
}

var bridgeModes = []string{mode.AllStar, mode.EchoLink, mode.P25, mode.M17}

// bridgeEngine is an engine on an MMDVM hat of hat mode with the given RF
// slots, whose modes are all plain audio fakes and whose vocoder is
// numberAMBE. set changes the config before the engine is built.
func bridgeEngine(t *testing.T, slots []int, mc *MMDVMConfig, set func(*Config)) (*Engine, *slotRF, map[string]*modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	if set != nil {
		set(cfg)
	}
	mc.RXFreqHz = 441000000
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &slotRF{slots: slots}
	var mu sync.Mutex
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: rfl, Now: time.Now,
		AMBE: numberAMBE{},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			mu.Lock()
			defer mu.Unlock()
			f := modetest.New(n)
			fakes[n] = f
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl, fakes
}

func modeInfoOf(t *testing.T, e *Engine, name string) ModeInfo {
	t.Helper()
	for _, mi := range e.Modes() {
		if mi.Name == name {
			return mi
		}
	}
	t.Fatalf("%s not in Modes", name)
	return ModeInfo{}
}

// On a DMR hat, ASL, EchoLink, P25 and M17 take the radio through rf.Bridge
// on the one slot (TS2 of a duplex hat), and the Modes card says how.
func TestBridgeModesOnDMRHat(t *testing.T) {
	for _, slots := range [][]int{{1, 2}, {2}} {
		for _, name := range bridgeModes {
			e, rfl, _ := bridgeEngine(t, slots, &MMDVMConfig{}, nil)
			if err := e.Select(context.Background(), name, &mode.Target{ID: "2000"}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if _, ok := rfl.at(2).(*rf.Bridge); !ok {
				t.Fatalf("%s %v: slot 2 is %T", name, slots, rfl.at(2))
			}
			if len(slots) == 2 && rfl.at(1) != nil {
				t.Errorf("%s: slot 1 is %T", name, rfl.at(1))
			}
			if n := e.rfNoteText(); n != "" {
				t.Errorf("%s: RF note %q", name, n)
			}
			mi := modeInfoOf(t, e, name)
			wantRadio, wantWarn := RadioDMRVocoder, false
			if name == mode.P25 || name == mode.M17 {
				wantRadio, wantWarn = RadioDMRTranscoded, true
			}
			if mi.Radio != wantRadio || (mi.RadioWarning != "") != wantWarn || !mi.HatVocoder || !mi.NeedsAmbe {
				t.Errorf("%s: Radio %q warning %q hatVocoder %v needsAmbe %v", name, mi.Radio, mi.RadioWarning, mi.HatVocoder, mi.NeedsAmbe)
			}
			if wantWarn && !strings.Contains(mi.RadioWarning, "two vocoders") {
				t.Errorf("%s: warning %q", name, mi.RadioWarning)
			}
		}
	}
}

// No other mode gets a bridge, and the warning is only for P25 and M17.
func TestBridgeRadioTextOnlyWhereBridged(t *testing.T) {
	e, _, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	for _, mi := range e.Modes() {
		switch mi.Name {
		case mode.AllStar, mode.EchoLink:
			if mi.Radio != RadioDMRVocoder || mi.RadioWarning != "" {
				t.Errorf("%s: %q %q", mi.Name, mi.Radio, mi.RadioWarning)
			}
		case mode.P25, mode.M17:
			if mi.Radio != RadioDMRTranscoded || mi.RadioWarning == "" {
				t.Errorf("%s: %q %q", mi.Name, mi.Radio, mi.RadioWarning)
			}
		case mode.YSF, mode.NXDN:
			if mi.Radio != RadioDMRRepacked || mi.RadioWarning != "" || mi.HatVocoder {
				t.Errorf("%s: %q %q %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder)
			}
		case mode.EchoTest:
			if mi.Radio != RadioDMRReplay || mi.RadioWarning != "" || mi.HatVocoder || mi.NeedsAmbe {
				t.Errorf("%s: %q %q %v %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder, mi.NeedsAmbe)
			}
		default:
			if mi.Radio != "" || mi.RadioWarning != "" || mi.HatVocoder {
				t.Errorf("%s: %q %q %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder)
			}
		}
	}
	if w := TranscodeWarning(mode.P25); !strings.Contains(w, "P25 radio") {
		t.Errorf("p25 warning %q", w)
	}
	if w := TranscodeWarning(mode.M17); !strings.Contains(w, "M17 radio") {
		t.Errorf("m17 warning %q", w)
	}
	if TranscodeWarning(mode.AllStar) != "" {
		t.Error("warning for ASL")
	}
}

// On a hat that speaks YSF, NXDN or P25, nothing is bridged: the mode gets
// no radio and the note says why.
func TestBridgeNotOnNativeHats(t *testing.T) {
	for _, hat := range []string{HatYSF, HatNXDN, HatP25} {
		e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: hat, ExperimentalModes: true}, nil)
		for _, name := range bridgeModes {
			if e.bridgedRadio(name) {
				t.Errorf("%s: %s bridged", hat, name)
			}
		}
		if err := e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
			t.Fatal(err)
		}
		if rfl.at(2) != nil {
			t.Errorf("%s: slot 2 is %T", hat, rfl.at(2))
		}
		if mi := modeInfoOf(t, e, mode.AllStar); mi.Radio != "" || mi.HatVocoder {
			t.Errorf("%s: Radio %q", hat, mi.Radio)
		}
	}
}

// A DMR radio dials each mode: the prefix and the number, per mode. A
// setting changes the prefix.
func TestBridgeDialMapping(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		tg     uint32
		id     string
	}{
		{mode.AllStar, "", 7001999, "1999"},
		{mode.AllStar, "9", 9001999, "1999"},
		{mode.EchoLink, "", 7123456, "123456"},
		{mode.P25, "", 710100, "10100"},
		{mode.M17, "", 712302, "M17-123 B"},
		{mode.M17, "12", 1212302, "M17-123 B"},
	}
	for _, c := range cases {
		e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, func(cfg *Config) {
			if c.prefix != "" {
				cfg.Modes[c.name] = mode.Settings{Values: map[string]string{mode.KeyDMRDialPrefix: c.prefix}}
			}
		})
		if err := e.Select(context.Background(), c.name, nil); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: c.tg, Slot: 2}); err != nil {
			t.Fatalf("%s TG %d: %v", c.name, c.tg, err)
		}
		got := fakes[c.name].Connects()
		if len(got) == 0 || got[len(got)-1].ID != c.id {
			t.Errorf("%s TG %d: connects %v, want %q", c.name, c.tg, got, c.id)
		}
		// The unlink talkgroup drops the link.
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG, Slot: 2}); err != mode.ErrCallConsumed {
			t.Errorf("%s: unlink: %v", c.name, err)
		}
		if fakes[c.name].Status().Target != nil {
			t.Errorf("%s: still linked", c.name)
		}
	}
}

// The audio path, both ways: the radio's AMBE frames reach the mode as
// audio, and the mode's audio reaches the radio as AMBE frames, while the
// node's analog radio path leaves the mode's audio alone.
func TestBridgeAudioPath(t *testing.T) {
	for _, name := range bridgeModes {
		e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
		if err := e.Select(context.Background(), name, &mode.Target{ID: "2000"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fm := rfl.at(2)
		fm.SetFrames(true)
		fake := fakes[name]

		// Radio to mode.
		if err := fm.SendHeader(network.CallHeader{Call: 1, SrcID: 1234567, TG: 91, Slot: 2}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i := 0; i < 3; i++ {
			_ = fm.SendFrame(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: []byte{6, 0, 0, 0, 0, 0, 0}})
		}
		_ = fm.EndFrames()
		deadline := time.Now().Add(3 * time.Second)
		for len(fake.Sent()) < 3 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if sent := fake.Sent(); len(sent) != 3 || sent[0][0] != 6 {
			t.Fatalf("%s: mode got %d frames", name, len(sent))
		}

		// Mode to radio, with the engine stepping: it must not take the
		// bridged mode's audio for the analog radio.
		var fr audio.Frame
		for i := range fr {
			fr[i] = 8
		}
		fake.Key("N0CALL", fr, fr, fr)
		var got []mode.FrameEvent
		deadline = time.Now().Add(3 * time.Second)
		for len(got) < 4 && time.Now().Before(deadline) {
			e.Step(time.Now())
			select {
			case ev := <-fm.RecvFrames():
				got = append(got, ev)
			case <-time.After(5 * time.Millisecond):
			}
		}
		fake.Unkey()
		if len(got) < 4 || got[0].Kind != mode.FrameHeader || got[1].Kind != mode.FrameVoice || got[1].Frame.Data[0] != 8 {
			t.Fatalf("%s: radio got %+v", name, got)
		}
		fm.SetFrames(false)
	}
}

// With no mode, or one that is not bridged, the bridge is gone.
func TestBridgeUnlinkedWhenModeChanges(t *testing.T) {
	e, rfl, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	ctx := context.Background()
	if err := e.Select(ctx, mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rfl.at(2).(*rf.Bridge); !ok {
		t.Fatalf("slot 2 %T", rfl.at(2))
	}
	if err := e.Select(ctx, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rfl.at(2).(*rf.Bridge); ok {
		t.Error("bridge kept with TGIF")
	}
	if e.bridged.Load() {
		t.Error("bridged flag kept")
	}
	if e.bridgeRF.Load() != nil {
		t.Error("stale bridge pointer kept with TGIF")
	}
	if err := e.Select(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	if rfl.at(1) != nil || rfl.at(2) != nil {
		t.Error("slots linked with no mode")
	}
	if err := e.Select(ctx, mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	if e.bridgeRF.Load() == nil {
		t.Error("no bridge pointer with ASL")
	}
	if err := e.Select(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	if e.bridgeRF.Load() != nil {
		t.Error("stale bridge pointer kept with no mode")
	}
}

// ASL, EchoLink, P25 and M17 have the DMR dial settings (hat-only,
// advanced), checked on save with the width of their own number.
func TestBridgeModeDialSettings(t *testing.T) {
	for _, name := range append([]string{mode.YSF, mode.NXDN}, bridgeModes...) {
		sp, ok := mode.Lookup(name)
		if !ok {
			t.Fatalf("%s: no spec", name)
		}
		for _, k := range []string{mode.KeyDMRDialPrefix, mode.KeyDMRUnlinkTG} {
			f, ok := sp.Field(k)
			if !ok || !f.HatOnly || !f.Advanced {
				t.Errorf("%s %s: %+v", name, k, f)
			}
		}
		env := mode.Env{Callsign: "N0CALL", DMRID: 1234567, NXDNID: 12345}
		with := func(k, v string) mode.Settings {
			vals := map[string]string{k: v}
			for bk, bv := range map[string]string{"node": "1999", "callsign": "N0CALL", "password": "secret"} {
				if _, ok := sp.Field(bk); ok {
					vals[bk] = bv
				}
			}
			return mode.Settings{Values: vals}
		}
		// 100 is a valid prefix for five digits and not for six.
		err := sp.CheckEnv(env, with(mode.KeyDMRDialPrefix, "100"))
		bad := err != nil && strings.Contains(err.Error(), "dial prefix")
		if want := mode.DialDigits(name) == 6; bad != want {
			t.Errorf("%s: prefix 100 error %v", name, err)
		}
		err = sp.CheckEnv(env, with(mode.KeyDMRUnlinkTG, "9990"))
		if err == nil || !strings.Contains(err.Error(), "echo test") {
			t.Errorf("%s: unlink 9990 error %v", name, err)
		}
	}
}
