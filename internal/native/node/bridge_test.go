package node

import (
	"context"
	"errors"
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
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now,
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
			if len(slots) == 2 && rfl.at(1) != rfl.at(2) {
				t.Errorf("%s: slot 1 is %T", name, rfl.at(1))
			}
			if n := e.rfNoteText(); n != "" {
				t.Errorf("%s: RF note %q", name, n)
			}
			mi := modeInfoOf(t, e, name)
			wantRadio, wantWarn := "DMR, via vocoder", false
			if name == mode.P25 || name == mode.M17 {
				wantRadio, wantWarn = "DMR, transcoded", true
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
			if mi.Radio != "DMR, via vocoder" || mi.RadioWarning != "" {
				t.Errorf("%s: %q %q", mi.Name, mi.Radio, mi.RadioWarning)
			}
		case mode.P25, mode.M17:
			if mi.Radio != "DMR, transcoded" || mi.RadioWarning == "" {
				t.Errorf("%s: %q %q", mi.Name, mi.Radio, mi.RadioWarning)
			}
		case mode.YSF, mode.NXDN:
			if mi.Radio != "DMR, repacked" || mi.RadioWarning != "" || mi.HatVocoder {
				t.Errorf("%s: %q %q %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder)
			}
		case mode.EchoTest:
			if mi.Radio != "DMR" || mi.RadioWarning != "" || mi.HatVocoder || mi.NeedsAmbe {
				t.Errorf("%s: %q %q %v %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder, mi.NeedsAmbe)
			}
		case mode.DStar: // the hat never plays it: a warning, no way to the radio
			if mi.Radio != "" || mi.RadioWarning != "D-Star plays in the browser only. The hat in DMR mode does not transmit it." || mi.HatVocoder {
				t.Errorf("%s: %q %q %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder)
			}
		default:
			if mi.Radio != "" || mi.RadioWarning != "" || mi.HatVocoder {
				t.Errorf("%s: %q %q %v", mi.Name, mi.Radio, mi.RadioWarning, mi.HatVocoder)
			}
		}
	}
	if w := TranscodeWarning("DMR", mode.P25); !strings.Contains(w, "P25 radio") {
		t.Errorf("p25 warning %q", w)
	}
	if w := TranscodeWarning("DMR", mode.M17); !strings.Contains(w, "M17 radio") {
		t.Errorf("m17 warning %q", w)
	}
	if TranscodeWarning("DMR", mode.AllStar) != "" {
		t.Error("warning for ASL")
	}
}

// Every hat but D-Star's reaches every mode but D-Star: through rf.Bridge
// where the mode has no voice frames or not the radio's. A P25 hat needs the
// AMBE vocoder only for a mode with AMBE frames.
func TestBridgeOnOtherHats(t *testing.T) {
	const direct = "" // not through rf.Bridge
	ambe := map[string]string{mode.AllStar: "via vocoder", mode.EchoLink: "via vocoder", mode.P25: "transcoded", mode.M17: "transcoded",
		mode.YSF: direct, mode.NXDN: direct, mode.TGIF: direct}
	want := map[string]map[string]string{HatYSF: ambe, HatNXDN: ambe, HatP25: {
		mode.AllStar: "via vocoder", mode.EchoLink: "via vocoder", mode.P25: direct, mode.M17: "transcoded",
		mode.YSF: "transcoded", mode.NXDN: "transcoded", mode.TGIF: "transcoded"}}
	for hat, modes := range want {
		e, rfl, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: hat, ExperimentalModes: true}, nil)
		if e.bridgedRadio(mode.DStar) {
			t.Errorf("%s hat: D-Star bridged", hat)
		}
		if w := modeInfoOf(t, e, mode.DStar).RadioWarning; w != "D-Star plays in the browser only. The hat in "+e.hatName()+" mode does not transmit it." {
			t.Errorf("%s hat: D-Star warning %q", hat, w)
		}
		for name, how := range modes {
			mi := modeInfoOf(t, e, name)
			vocoder := how != direct && (hat != HatP25 || ambeMode(name))
			if e.bridgedRadio(name) != (how != direct) || mi.HatVocoder != vocoder || (mi.RadioWarning != "") != (how == "transcoded") {
				t.Errorf("%s hat, %s: bridged %v hatVocoder %v warning %q", hat, name, e.bridgedRadio(name), mi.HatVocoder, mi.RadioWarning)
			}
			if how == direct {
				continue
			}
			if want := e.hatName() + ", " + how; mi.Radio != want {
				t.Errorf("%s hat, %s: Radio %q, want %q", hat, name, mi.Radio, want)
			}
			if err := e.Select(context.Background(), name, &mode.Target{ID: "2000"}); err != nil {
				t.Fatal(err)
			}
			b, ok := rfl.at(2).(*rf.Bridge)
			if !ok {
				t.Errorf("%s hat, %s: slot 2 is %T", hat, name, rfl.at(2))
				continue
			}
			if c, _ := b.FrameCodec(); c != e.airCodec() {
				t.Errorf("%s hat, %s: codec %v", hat, name, c)
			}
			if n := e.rfNoteText(); n != "" {
				t.Errorf("%s hat, %s: RF note %q", hat, name, n)
			}
		}
	}
	if w := TranscodeWarning("NXDN", mode.TGIF); w != "An NXDN radio reaches DMR through two vocoders, which loses audio quality. Use a DMR radio for the best audio." {
		t.Errorf("warning %q", w)
	}
}

// A P25 radio dials a DMR network's talkgroup and a YSF reflector by number.
func TestBridgeDialFromP25(t *testing.T) {
	for name, id := range map[string]string{mode.TGIF: "91", mode.YSF: "00091"} {
		e, rfl, fakes := bridgeEngine(t, []int{2}, &MMDVMConfig{HatMode: HatP25, ExperimentalModes: true}, nil)
		e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
			return mode.Target{ID: ref, Host: "192.0.2.1:42000"}, m == mode.YSF && ref == "00091"
		}
		if err := e.Select(context.Background(), name, nil); err != nil {
			t.Fatal(err)
		}
		for range 2 { // the second call finds it linked
			if err := rfl.at(2).SendHeader(network.CallHeader{TG: 91}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if got := fakes[name].Connects(); len(got) != 1 || got[0].ID != id {
			t.Errorf("%s: connects %v", name, got)
		}
		// A P25 radio unlinks with a group call too.
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG}); err != mode.ErrCallConsumed {
			t.Errorf("%s: unlink: %v", name, err)
		}
		if fakes[name].Status().Target != nil {
			t.Errorf("%s: still linked", name)
		}
	}
}

// A DMR radio dials each mode by a group call to the target's number: no
// prefix. A private call to the unlink talkgroup drops the link; a group call
// to it links that number.
func TestBridgeDialMapping(t *testing.T) {
	cases := []struct {
		name string
		tg   uint32
		id   string
	}{
		{mode.AllStar, 1999, "1999"},
		{mode.AllStar, 4000, "4000"},
		{mode.EchoLink, 123456, "123456"},
		{mode.P25, 10100, "10100"},
		{mode.M17, 12302, "M17-123 B"},
	}
	for _, c := range cases {
		e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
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
		// A group call to the unlink talkgroup does not unlink.
		err := rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG, Slot: 2})
		if c.tg != mode.DefaultUnlinkTG && c.name != mode.M17 && err != nil {
			t.Errorf("%s: group call to the unlink TG: %v", c.name, err)
		}
		if c.name == mode.M17 && err == nil {
			t.Errorf("%s: group call to 4000 has no module and must be refused", c.name)
		}
		if c.tg != mode.DefaultUnlinkTG && fakes[c.name].Status().Target == nil {
			t.Errorf("%s: a group call unlinked", c.name)
		}
		// A private call to it does.
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG, Private: true, Slot: 2}); err != mode.ErrCallConsumed {
			t.Errorf("%s: unlink: %v", c.name, err)
		}
		if fakes[c.name].Status().Target != nil {
			t.Errorf("%s: still linked", c.name)
		}
	}
}

// The unlink talkgroup is the dial plan's: changing it moves the private call
// that unlinks, and the bridge is rebuilt with it.
func TestBridgeUnlinkFollowsDialPlan(t *testing.T) {
	e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, func(cfg *Config) { cfg.DialPlan.UnlinkTG = 4100 })
	if err := e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	_ = rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG, Private: true, Slot: 2})
	if fakes[mode.AllStar].Status().Target == nil {
		t.Fatal("4000 unlinked with a plan of 4100")
	}
	if err := rfl.at(2).SendHeader(network.CallHeader{TG: 4100, Private: true, Slot: 2}); err != mode.ErrCallConsumed {
		t.Fatalf("unlink: %v", err)
	}
	if fakes[mode.AllStar].Status().Target != nil {
		t.Error("still linked")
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
		dial := map[string]uint32{mode.AllStar: 2000, mode.EchoLink: 2000, mode.P25: 2000, mode.M17: 12302}[name]
		if err := fm.SendHeader(network.CallHeader{Call: 1, SrcID: 1234567, TG: dial, Slot: 2}); err != nil {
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
		// The audio reaches the radio on the number that links what is linked.
		if got[0].Header.TG != dial || got[0].Header.Private {
			t.Errorf("%s: heard on TG %d, want %d", name, got[0].Header.TG, dial)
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

// The per-mode dial settings are gone from the mode specs: the node's dial
// plan holds them.
func TestBridgeModeHasNoDialSettings(t *testing.T) {
	for _, name := range append([]string{mode.YSF, mode.NXDN}, bridgeModes...) {
		sp, ok := mode.Lookup(name)
		if !ok {
			t.Fatalf("%s: no spec", name)
		}
		for _, k := range []string{mode.LegacyKeyDMRDialPrefix, mode.LegacyKeyDMRUnlinkTG} {
			if _, ok := sp.Field(k); ok {
				t.Errorf("%s still has field %s", name, k)
			}
		}
	}
}

// A group call to the talk-through talkgroup (7 by default, from the dial
// plan) talks on whatever is linked, from the web app or the radio, and never
// relinks. With nothing linked it is not passed on. 0 turns it off, and a
// custom value moves it.
func TestBridgeTalkThrough(t *testing.T) {
	targets := map[string]string{mode.AllStar: "2001", mode.EchoLink: "2001", mode.P25: "10100", mode.M17: "M17-123 B"}
	for _, name := range bridgeModes {
		e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
		if err := e.Select(context.Background(), name, nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		call := func(tg uint32) error { return rfl.at(2).SendHeader(network.CallHeader{TG: tg, Slot: 2}) }
		// Nothing linked: not passed on, nothing linked.
		if err := call(7); !errors.Is(err, mode.ErrCallConsumed) || len(fakes[name].Connects()) != 0 {
			t.Fatalf("%s: unlinked: %v %v", name, err, fakes[name].Connects())
		}
		// Linked in the web app: talks on it.
		if err := e.Select(context.Background(), name, &mode.Target{ID: targets[name]}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		n := len(fakes[name].Connects())
		if err := call(7); err != nil || len(fakes[name].Connects()) != n {
			t.Fatalf("%s: web-linked: %v connects %v", name, err, fakes[name].Connects())
		}
		// Dialed on the radio, then talk-through keeps that one.
		if name == mode.AllStar || name == mode.EchoLink {
			if err := call(2002); err != nil {
				t.Fatal(err)
			}
			n = len(fakes[name].Connects())
			if err := call(7); err != nil || len(fakes[name].Connects()) != n || fakes[name].Status().Target.ID != "2002" {
				t.Fatalf("%s: radio-linked: %v %v", name, err, fakes[name].Connects())
			}
		}
	}
	// Off: 7 is an ordinary number. Custom: 8 talks and 7 dials.
	zero := uint32(0)
	eight := uint32(8)
	for _, tc := range []struct {
		tp         *uint32
		talk, dial uint32
	}{{&zero, 0, 7}, {&eight, 8, 7}} {
		e, rfl, fakes := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, func(c *Config) { c.DialPlan.TalkTG = tc.tp })
		if err := e.Select(context.Background(), mode.EchoLink, &mode.Target{ID: "2001"}); err != nil {
			t.Fatal(err)
		}
		if tc.talk != 0 {
			if err := rfl.at(2).SendHeader(network.CallHeader{TG: tc.talk, Slot: 2}); err != nil || fakes[mode.EchoLink].Status().Target.ID != "2001" {
				t.Fatalf("talk %d: %v", tc.talk, err)
			}
		}
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: tc.dial, Slot: 2}); err != nil || fakes[mode.EchoLink].Status().Target.ID != "7" {
			t.Fatalf("dial %d: %v %+v", tc.dial, err, fakes[mode.EchoLink].Status().Target)
		}
	}
}
