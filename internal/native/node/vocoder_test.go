package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	ambecfg "github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// chipEngine is a Split hat engine whose vocoder is an emulated AMBEserver.
func chipEngine(t *testing.T) (*Engine, *emu.Chip) {
	t.Helper()
	return chipEngineOn(t, true)
}

// chipEngineOn is chipEngine in Split (split) or in Duplex on a duplex hat.
func chipEngineOn(t *testing.T, split bool) (*Engine, *emu.Chip) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	e := serverEngineOn(t, split, pc.LocalAddr().String())
	hw := e.hwOf()
	if hw == nil {
		t.Fatal("no chip client")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := hw.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	return e, chip
}

func chipDecode(e *Engine, slot int) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := e.vocoderFor(slot).Decode(ctx, [vocoder.AMBEBytes]byte{1, 2, 3})
	return err
}

// In Split the chip follows the conversation: the timeslot that codes first
// holds it, the other gets ErrPinned until Release or the hold runs out.
func TestAMBEChipPinnedToTimeslot(t *testing.T) {
	e, chip := chipEngine(t)
	if err := chipDecode(e, 2); err != nil {
		t.Fatal(err)
	}
	if vs := e.Status().Vocoder; vs.Kind != VocoderServer || vs.PinnedSlot != 2 || vs.Chip != "AMBE3000R" || vs.Down {
		t.Fatalf("status %+v", vs)
	}
	before := chip.Decodes.Load()
	if err := chipDecode(e, 1); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("TS1 while pinned to TS2: %v", err)
	}
	if chip.Decodes.Load() != before {
		t.Fatal("a pinned-out frame reached the chip")
	}
	// The leveler only looks: it never takes the pin.
	if e.pinTake(1, false) {
		t.Fatal("TS1 free for the leveler while pinned to TS2")
	}
	if voc, key := e.vocoderAt(1); voc != vocoder.AMBE(e.hwOf()) || key != "" {
		t.Fatalf("leveler's vocoder %T %q", voc, key)
	}
	e.ReleaseVocoder()
	if e.Status().Vocoder.PinnedSlot != 0 {
		t.Fatal("still pinned after Release")
	}
	if err := chipDecode(e, 1); err != nil {
		t.Fatal(err)
	}
	if e.Status().Vocoder.PinnedSlot != 1 {
		t.Fatal("TS1 did not take the pin")
	}
	// The hold runs out after the last frame.
	e.ambeMu.Lock()
	e.pin.last = time.Now().Add(-vocoderPinHold)
	e.ambeMu.Unlock()
	if e.Status().Vocoder.PinnedSlot != 0 {
		t.Fatal("pinned after the hold")
	}
	if err := chipDecode(e, 2); err != nil {
		t.Fatal(err)
	}
}

// In Split a mode's own coding (its network audio) takes the pin of the
// timeslot it is selected on, as the radio's bridges do; a mode on no slot
// is not held back.
func TestAMBEChipModesTakePin(t *testing.T) {
	e, chip := chipEngine(t)
	e.mu.Lock()
	c := e.cfg
	e.active1, e.active = &instance{name: "ts1mode"}, &instance{name: "ts2mode"}
	e.mu.Unlock()
	t.Cleanup(func() { e.mu.Lock(); e.active, e.active1 = nil, nil; e.mu.Unlock() })
	ts1, ts2, bg := e.envFor(c, "ts1mode").AMBE, e.envFor(c, "ts2mode").AMBE, e.envFor(c, "bgmode").AMBE
	if !sameEnv(e.envFor(c, "ts1mode"), e.envFor(c, "ts1mode")) {
		t.Fatal("the env of a mode with the chip is not stable")
	}
	pinned := func() int { e.ambeMu.Lock(); defer e.ambeMu.Unlock(); return e.pin.slot }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := ts2.Decode(ctx, [vocoder.AMBEBytes]byte{1}); err != nil {
		t.Fatal(err)
	}
	if pinned() != 2 {
		t.Fatal("the TS2 mode did not take the pin")
	}
	before := chip.Decodes.Load()
	if _, err := ts1.Decode(ctx, [vocoder.AMBEBytes]byte{1}); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("TS1 mode decode while pinned to TS2: %v", err)
	}
	if f, err := ts1.Encode(ctx, &[vocoder.PCMSamples]int16{}); !errors.Is(err, vocoder.ErrPinned) || f != vocoder.SilenceAMBE {
		t.Fatalf("TS1 mode encode while pinned to TS2: %v", err)
	}
	if chip.Decodes.Load() != before {
		t.Fatal("a pinned-out frame reached the chip")
	}
	if _, err := bg.Decode(ctx, [vocoder.AMBEBytes]byte{1}); err != nil {
		t.Fatalf("mode on no slot: %v", err)
	}
	if pinned() != 2 {
		t.Fatal("a mode on no slot moved the pin")
	}
	e.ReleaseVocoder()
	if _, err := ts1.Encode(ctx, &[vocoder.PCMSamples]int16{}); err != nil {
		t.Fatal(err)
	}
	if pinned() != 1 {
		t.Fatal("the TS1 mode did not take the pin after Release")
	}
}

// A D-Star mode codes on the chip under the same pin as the DMR modes.
func TestAMBEChipDStarTakesPin(t *testing.T) {
	e, chip := chipEngine(t)
	e.mu.Lock()
	c := e.cfg
	e.active1, e.active = &instance{name: "dmrmode"}, &instance{name: "dstarmode"}
	e.mu.Unlock()
	t.Cleanup(func() { e.mu.Lock(); e.active, e.active1 = nil, nil; e.mu.Unlock() })
	ds, ok := e.envFor(c, "dstarmode").AMBE.(vocoder.DStar)
	if !ok {
		t.Fatalf("a mode's chip codes no D-Star: %T", e.envFor(c, "dstarmode").AMBE)
	}
	dm := e.envFor(c, "dmrmode").AMBE
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := ds.DecodeDStar(ctx, [vocoder.DStarBytes]byte{1}); err != nil {
		t.Fatal(err)
	}
	e.ambeMu.Lock()
	slot := e.pin.slot
	e.ambeMu.Unlock()
	if slot != 2 || chip.Rate() != "dstar" {
		t.Fatalf("pin %d, chip rate %q", slot, chip.Rate())
	}
	if _, err := dm.Decode(ctx, [vocoder.AMBEBytes]byte{1}); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("DMR mode decode while D-Star holds the pin: %v", err)
	}
	e.ReleaseVocoder()
	if _, err := dm.Decode(ctx, [vocoder.AMBEBytes]byte{1}); err != nil || chip.Rate() != "dmr" {
		t.Fatalf("DMR after Release: %v, rate %q", err, chip.Rate())
	}
	if _, err := ds.EncodeDStar(ctx, &[vocoder.PCMSamples]int16{}); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("D-Star encode while DMR holds the pin: %v", err)
	}
}

// With one port both timeslots share the one client; the settings of this
// machine's own server count again when the node goes back to it.
func TestAMBEBackToThisMachine(t *testing.T) {
	e, _ := chipEngine(t)
	if e.vocoderKey(1) != "" {
		t.Fatal("a second encoder is in use")
	}
	remote := e.hwOf()
	if st := e.Status().Vocoder; st.Kind != VocoderServer || st.Second != nil {
		t.Fatalf("status %+v", st)
	}
	e.mu.Lock()
	e.cfg.Station.Advanced.Vocoder = VocoderSoftware
	e.mu.Unlock()
	main, second := e.encoders()
	if main != remote || second == nil {
		t.Fatal("not a client for each of this machine's encoders")
	}
	if a, b := second.Config().Where(), main.Config().Where(); a != "127.0.0.1:2460" || b != "127.0.0.1:2461" {
		t.Fatalf("TS1 %s, TS2 %s", a, b)
	}
}

func TestCheckVocoder(t *testing.T) {
	for _, c := range []struct {
		a  Advanced
		ok bool
	}{
		{Advanced{}, true},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyUSB0"}, true}, // from before 1.9
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEPort2: 2461}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEPort2: 65536}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "ambe.example.org:2460"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "2001:db8::5"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "[2001:db8::5]:2460"}, true},
		{Advanced{Vocoder: VocoderServer}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5:0"}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5:x"}, false},
		{Advanced{Vocoder: "dongle"}, false},
		{Advanced{AMBELocal: 2461, Vocoder2: VocoderLocal, AMBELocal2: 2460}, true},
		{Advanced{Vocoder2: VocoderSame}, true},
		{Advanced{Vocoder2: VocoderServer, AMBEServer: "192.0.2.5"}, true},
		{Advanced{Vocoder2: VocoderServer}, false},
		{Advanced{Vocoder2: "dongle"}, false},
		{Advanced{AMBELocal2: 65536}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEServer2: "192.0.2.6:2461"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer2: "192.0.2.6"}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEServer2: "192.0.2.6:x"}, false},
		{Advanced{Vocoder2: VocoderServer, AMBEServer2: "192.0.2.6"}, true},
		{Advanced{Vocoder2: VocoderNone}, true},
		{Advanced{Vocoder: VocoderNone, Vocoder2: VocoderServer, AMBEServer: "192.0.2.6"}, true},
	} {
		if errs := c.a.checkVocoder(); (len(errs) == 0) != c.ok {
			t.Errorf("%+v: %v", c.a, errs)
		}
	}
}

// Which encoder TS1 and TS2 get.
func TestEncoderPlaces(t *testing.T) {
	remote := func(at string, port2 int) Advanced {
		return Advanced{Vocoder: VocoderServer, AMBEServer: at, AMBEPort2: port2}
	}
	soft := func(port int) ambecfg.Encoder {
		return ambecfg.Encoder{Name: fmt.Sprint(port), Type: ambecfg.Software, Port: port}
	}
	stick := func(port int, split bool) ambecfg.Encoder {
		e := ambecfg.Encoder{Name: fmt.Sprint(port), Type: ambecfg.Stick, Device: "/dev/ttyUSB0", Port: port}
		if split {
			e.More = []int{port + 1, port + 2}
		}
		return e
	}
	three := []ambecfg.Encoder{soft(2460), soft(2461), stick(2462, false)}
	for i, c := range []struct {
		a              Advanced
		local          []ambecfg.Encoder
		kind, one, two string
	}{
		{remote("192.0.2.5", 0), nil, "server", "192.0.2.5:2460", ""},
		{remote("192.0.2.5", 2461), nil, "server", "192.0.2.5:2460", "192.0.2.5:2461"},
		{remote("192.0.2.5:2461", 2461), nil, "server", "192.0.2.5:2461", ""}, // the same one
		{remote("2001:db8::5", 2461), nil, "server", "[2001:db8::5]:2460", "[2001:db8::5]:2461"},
		{remote("[2001:db8::5]", 0), nil, "server", "[2001:db8::5]:2460", ""},
		{Advanced{}, []ambecfg.Encoder{soft(2460), soft(2461)}, "", "127.0.0.1:2460", "127.0.0.1:2461"},
		{Advanced{AMBEServer: "192.0.2.5", AMBEPort2: 2461}, []ambecfg.Encoder{soft(2460)}, "", "127.0.0.1:2460", ""},
		{Advanced{Vocoder: VocoderUSB}, []ambecfg.Encoder{stick(2460, false)}, "usb", "127.0.0.1:2460", ""},
		{Advanced{}, []ambecfg.Encoder{stick(2470, true)}, "usb", "127.0.0.1:2470", "127.0.0.1:2471"},
		{Advanced{}, []ambecfg.Encoder{stick(2460, false), soft(2461)}, "usb", "127.0.0.1:2460", "127.0.0.1:2461"},
		{Advanced{}, nil, "", "", ""},
		{Advanced{Vocoder2: VocoderServer, AMBEServer: "192.0.2.5"}, nil, "", "", "192.0.2.5:2460"},
		{Advanced{Vocoder: VocoderNone, AMBELocal: 2460}, three, "", "", ""},
		{Advanced{Vocoder: VocoderNone, Vocoder2: VocoderSame}, three, "", "", ""},
		{Advanced{Vocoder: VocoderNone, Vocoder2: VocoderNone}, three, "", "", ""},
		// None for one timeslot.
		{Advanced{Vocoder: VocoderNone, Vocoder2: VocoderLocal, AMBELocal2: 2461}, three, "none", "", "127.0.0.1:2461"},
		{Advanced{Vocoder: VocoderNone, Vocoder2: VocoderServer, AMBEServer: "192.0.2.5"}, three, "none", "", "192.0.2.5:2460"},
		{Advanced{Vocoder2: VocoderNone, AMBELocal: 2462}, three, "usb", "127.0.0.1:2462", ""},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", Vocoder2: VocoderNone}, three, "server", "192.0.2.5:2460", ""},
		// Two AMBE servers.
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEServer2: "192.0.2.6"}, nil, "server", "192.0.2.5:2460", "192.0.2.6:2460"},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5:2470", AMBEPort2: 2461, AMBEServer2: "[2001:db8::5]:2462"}, nil, "server", "192.0.2.5:2470", "[2001:db8::5]:2462"},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEServer2: "192.0.2.5:2460"}, nil, "server", "192.0.2.5:2460", ""}, // the same one
		{Advanced{Vocoder2: VocoderServer, AMBEServer2: "192.0.2.6"}, three, "", "127.0.0.1:2460", "192.0.2.6:2460"},
		// Chosen ones.
		{Advanced{AMBELocal: 2462}, three, "usb", "127.0.0.1:2462", "127.0.0.1:2460"},
		{Advanced{AMBELocal: 2461, Vocoder2: VocoderSame}, three, "", "127.0.0.1:2461", ""},
		{Advanced{Vocoder2: VocoderLocal, AMBELocal2: 2462}, three, "", "127.0.0.1:2460", "127.0.0.1:2462"},
		{Advanced{Vocoder2: VocoderLocal, AMBELocal2: 2460}, three, "", "127.0.0.1:2460", ""}, // the same one
		{Advanced{Vocoder2: VocoderServer, AMBEServer: "192.0.2.5:2470"}, three, "", "127.0.0.1:2460", "192.0.2.5:2470"},
		{Advanced{Vocoder2: VocoderServer, AMBEServer: "192.0.2.5", AMBEPort2: 2461}, three, "", "127.0.0.1:2460", "192.0.2.5:2461"},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", Vocoder2: VocoderLocal, AMBELocal2: 2461}, three, "server", "192.0.2.5:2460", "127.0.0.1:2461"},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5", AMBEPort2: 2461, Vocoder2: VocoderSame}, three, "server", "192.0.2.5:2460", ""},
		{Advanced{AMBELocal: 2470}, three, "", "127.0.0.1:2470", "127.0.0.1:2460"}, // gone: no other takes its place
	} {
		s := ambecfg.Default()
		s.Encoders = c.local
		e := &Engine{local: s, localAt: time.Now()}
		if one, two := e.encoderPlaces(c.a); one.kind != c.kind || one.at != c.one || two.at != c.two {
			t.Errorf("%d: %+v %+v", i, one, two)
		} else if none := c.one == "" || c.one == "127.0.0.1:2470" && len(c.local) == 3; one.none != none {
			t.Errorf("%d: none %v", i, one.none)
		}
	}
}

// An AMBE stick is refused on a port the radio or the screen uses.
func TestCheckSticks(t *testing.T) {
	nextion := &DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB1"}}
	for i, c := range []struct {
		r   RadioConfig
		d   *DisplayConfig
		dev string
		ok  bool
	}{
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, "/dev/ttyACM0", false},
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, "/dev/ttyUSB0", true},
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, devices.Auto, true},       // never looks beside a radio
		{RadioConfig{Preset: "shari-usb", MMDVM: &MMDVMConfig{Device: "/dev/ttyUSB0"}}, nil, "/dev/ttyUSB0", true}, // not the mmdvm preset
		{RadioConfig{Preset: "sa818", SA818Port: "/dev/ttyUSB0"}, nil, "/dev/ttyUSB0", false},
		{RadioConfig{SA818Port: "/dev/ttyUSB0"}, nil, "/dev/ttyUSB0", false},
		{RadioConfig{Preset: "sa818", SA818Port: "usb"}, nil, "/dev/ttyUSB0", true}, // finds the CH340 only
		{RadioConfig{Preset: "mmdvm", SA818Port: "/dev/ttyUSB0"}, nil, "/dev/ttyUSB0", true},
		{RadioConfig{Preset: "k4h818-usb", K4H818: &K4H818Config{Port: "/dev/ttyUSB0"}}, nil, "/dev/ttyUSB0", false},
		{RadioConfig{Preset: "none"}, nextion, "/dev/ttyUSB1", false},
		{RadioConfig{Preset: "none"}, &DisplayConfig{Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB1"}}, "/dev/ttyUSB1", true}, // screen off
	} {
		s := ambecfg.Default()
		s.Encoders[0] = ambecfg.Encoder{Name: "A", Type: ambecfg.Stick, Device: c.dev, Port: 2460}
		e := &Engine{local: s, localAt: time.Now()}
		if err := e.checkSticks(Station{Radio: c.r, Display: c.d}); (err == nil) != c.ok {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// The leveler decodes one timeslot's call at a time on the chip, and never
// the other timeslot's while the pin is there.
func TestAMBEChipShare(t *testing.T) {
	e, _ := chipEngine(t)
	t0 := time.Now()
	if !e.chipShare(2, t0) || e.chipShare(1, t0.Add(500*time.Millisecond)) {
		t.Fatal("TS1 decoded during TS2's call")
	}
	if !e.chipShare(1, t0.Add(chipShareGap+time.Millisecond)) {
		t.Fatal("TS1 not decoded after TS2's call")
	}
	if err := chipDecode(e, 2); err != nil { // a bridge on TS2 pins it
		t.Fatal(err)
	}
	if e.chipShare(1, time.Now().Add(2*chipShareGap)) {
		t.Fatal("TS1 decoded while the pin is on TS2")
	}
}

// hwOf is the client of the main encoder.
func (e *Engine) hwOf() *ambe3000.Client { c, _ := e.encoders(); return c }

// serverEngine is a Split hat engine set to the AMBE server at addr, its
// client made but not waited for.
func serverEngine(t *testing.T, addr string) *Engine {
	t.Helper()
	return serverEngineOn(t, true, addr)
}

func serverEngineOn(t *testing.T, split bool, addr string) *Engine {
	return vocEngine(t, split, "", func(a *Advanced) { a.Vocoder, a.AMBEServer = VocoderServer, addr })
}

// vocEngine is a Split (or Duplex) hat engine, with file for the settings of
// this machine's AMBE server and what set changes.
func vocEngine(t *testing.T, split bool, file string, set func(*Advanced)) *Engine {
	t.Helper()
	cfg := quietConfig()
	set(&cfg.Station.Advanced)
	mc := &MMDVMConfig{Split: split, RXFreqHz: 441000000, TXFreqHz: 446000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: &tapRF{slotRF: slotRF{slots: []int{1, 2}}},
		Now: time.Now, AMBESettings: file,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return nil, os.ErrNotExist }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

// serveChip is an emulated encoder on a port of this machine.
func serveChip(t *testing.T) (*emu.Chip, int) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	return chip, pc.LocalAddr().(*net.UDPAddr).Port
}

// localEngine is an engine on this machine's encoders at ports.
func localEngine(t *testing.T, split bool, ports ...int) (*Engine, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "settings.json")
	saveLocal(t, file, ports...)
	e := vocEngine(t, split, file, func(*Advanced) {})
	waitEncoders(t, e)
	return e, file
}

func saveLocal(t *testing.T, file string, ports ...int) {
	t.Helper()
	s := ambecfg.Default()
	s.Encoders = nil
	for _, p := range ports {
		s.Encoders = append(s.Encoders, ambecfg.Encoder{Name: fmt.Sprint(p), Type: ambecfg.Software, Port: p})
	}
	if err := s.Save(file); err != nil {
		t.Fatal(err)
	}
}

// waitEncoders waits for both timeslots' encoders, or only for that of only.
func waitEncoders(t *testing.T, e *Engine, only ...int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	main, second := e.encoders()
	if len(only) == 1 && second != nil {
		if only[0] == 1 {
			main = second
		}
		second = nil
	}
	for _, c := range []*ambe3000.Client{main, second} {
		if c != nil {
			if err := c.WaitReady(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The status says for which timeslot a chip codes, while it does.
func TestChipOn(t *testing.T) {
	_, p1 := serveChip(t)
	_, p2 := serveChip(t)
	e, _ := localEngine(t, true, p1, p2)
	if on := e.Status().Vocoder.ChipOn; on != nil {
		t.Errorf("%v before a call", on)
	}
	if err := chipDecode(e, 1); err != nil {
		t.Fatal(err)
	}
	if on := e.Status().Vocoder.ChipOn; !slices.Equal(on, []int{1}) {
		t.Errorf("%v in a call on timeslot 1", on)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*chipOnHold)
	defer cancel()
	for e.Status().Vocoder.ChipOn != nil {
		if ctx.Err() != nil {
			t.Fatal("still on")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Each timeslot has its own encoder, in Split and in Duplex: both code at
// once, and no pin is taken.
func TestEncoderPerTimeslot(t *testing.T) {
	for _, split := range []bool{true, false} {
		one, p1 := serveChip(t)
		two, p2 := serveChip(t)
		e, _ := localEngine(t, split, p1, p2)
		waitFor(t, func() bool { return two.Decodes.Load() > 0 }) // the leveler's probe
		o, w := one.Decodes.Load(), two.Decodes.Load()
		for range 3 {
			if err := errors.Join(chipDecode(e, 1), chipDecode(e, 2)); err != nil {
				t.Fatal(err)
			}
		}
		if a, b := one.Decodes.Load()-o, two.Decodes.Load()-w; a != 3 || b != 3 {
			t.Errorf("split %v: first port %d, second %d", split, a, b)
		}
		st := e.Status().Vocoder
		if st.PinnedSlot != 0 || !st.TwoSlots || st.Kind != "" || st.Second == nil || st.Where != fmt.Sprintf("127.0.0.1:%d", p1) ||
			st.Second.Where != fmt.Sprintf("127.0.0.1:%d", p2) || st.Chip == "" || st.Second.Chip == "" {
			t.Errorf("split %v: status %+v %+v", split, st, st.Second)
		}
		if e.vocoderKey(1) != st.Where || e.vocoderKey(2) != "" {
			t.Errorf("keys %q %q", e.vocoderKey(1), e.vocoderKey(2))
		}
	}
}

// The node follows the settings of this machine's server: with one port left
// the timeslots share it, and with two again each has its own.
func TestFollowsLocalSettings(t *testing.T) {
	old := localRecheck
	localRecheck = 10 * time.Millisecond
	t.Cleanup(func() { localRecheck = old })
	one, p1 := serveChip(t)
	_, p2 := serveChip(t)
	e, file := localEngine(t, true, p1, p2)
	saveLocal(t, file, p1)
	time.Sleep(20 * time.Millisecond)
	waitEncoders(t, e)
	before := one.Decodes.Load()
	if err := chipDecode(e, 2); err != nil {
		t.Fatal(err)
	}
	if err := chipDecode(e, 1); !errors.Is(err, vocoder.ErrPinned) {
		t.Fatalf("TS1 while TS2 has the only encoder: %v", err)
	}
	if one.Decodes.Load() == before || e.Status().Vocoder.Second != nil {
		t.Fatalf("not on the one encoder: %+v", e.Status().Vocoder)
	}
	saveLocal(t, file, p1, p2)
	time.Sleep(20 * time.Millisecond)
	waitEncoders(t, e)
	if err := errors.Join(chipDecode(e, 1), chipDecode(e, 2)); err != nil {
		t.Fatal(err)
	}
	if p := e.Status().Vocoder.PinnedSlot; p != 0 {
		t.Fatalf("still pinned to TS%d", p)
	}
}

// An encoder that is gone puts off the leveler on its own timeslot only.
func TestEncoderBackoffPerTimeslot(t *testing.T) {
	one, p1 := serveChip(t)
	_, p2 := serveChip(t)
	e, _ := localEngine(t, true, p1, p2)
	m := e.hatLvl
	waitFor(t, func() bool { return !m.vocMissing.Load() })
	one.Silent.Store(true)
	ctx := context.Background()
	frame := [vocoder.AMBEBytes]byte{1, 2, 3}
	now := time.Now()
	for i := 0; i < hatFailLimit; i++ {
		if _, ok := m.decode(ctx, 1, frame, now); ok {
			t.Fatalf("decode %d on the silent encoder worked", i)
		}
	}
	if m.backoffFor(e.vocoderKey(1)).downUntil.Load() == 0 {
		t.Fatal("the first encoder did not back off")
	}
	if _, ok := m.decode(ctx, 2, frame, now); !ok {
		t.Error("TS2 was backed off by TS1's encoder")
	}
	if m.downUntil.Load() != 0 {
		t.Error("the main encoder's backoff was set")
	}
}

// The chip is opened and reset as soon as it is configured, so the first
// call does not lose its start to the reset.
func TestAMBEChipOpensAtOnce(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	e := serverEngine(t, pc.LocalAddr().String())
	if e.hwOf() == nil {
		t.Fatal("no chip client")
	}
	for deadline := time.Now().Add(3 * time.Second); e.Status().Vocoder.Chip == ""; {
		if time.Now().After(deadline) {
			t.Fatalf("not set up without a frame: resets %d", chip.Resets.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The hat leveler's startup probe may see the new setting and decode one
	// silent frame on the chip; nothing else codes.
	if chip.Resets.Load() != 1 || chip.Encodes.Load() != 0 || chip.Decodes.Load() > 1 {
		t.Fatalf("resets %d, encodes %d, decodes %d", chip.Resets.Load(), chip.Encodes.Load(), chip.Decodes.Load())
	}
}

// A chip that does not answer shows as down in the status, with an event,
// and a frame for it gets an error at once rather than waiting.
func TestAMBEChipDown(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	pc.Close() // nothing answers there
	e := serverEngine(t, addr)
	ch, stop := e.Subscribe()
	defer stop()
	hw := e.hwOf()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hw.WaitReady(ctx); !errors.Is(err, ambe3000.ErrDown) {
		t.Fatalf("WaitReady %v", err)
	}
	if vs := e.Status().Vocoder; !vs.Down || vs.Kind != VocoderServer || vs.Where == "" {
		t.Fatalf("status %+v", vs)
	}
	for got := false; !got; {
		select {
		case ev := <-ch:
			got = ev.Kind == EventVocoder
		case <-ctx.Done():
			t.Fatal("no vocoder event")
		}
	}
	t0 := time.Now()
	if err := chipDecode(e, 2); err == nil {
		t.Fatal("decoded on a chip that is down")
	}
	if d := time.Since(t0); d > 200*time.Millisecond {
		t.Fatalf("a frame waited %v on a chip that is down", d)
	}
}

// setAdv changes the engine's vocoder settings as a save does.
func setAdv(e *Engine, set func(*Advanced)) {
	e.mu.Lock()
	set(&e.cfg.Station.Advanced)
	e.mu.Unlock()
}

// Two AMBE servers: each timeslot is coded on its own, without a pin, and
// one that does not answer leaves the other timeslot its vocoder.
func TestTwoAMBEServers(t *testing.T) {
	chip1, p1 := serveChip(t)
	pc, err := net.ListenPacket("udp", "127.0.0.2:0") // another host
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { pc.Close() })
	go (&emu.Chip{}).ServeUDP(pc)
	e := vocEngine(t, false, "", func(a *Advanced) {
		a.Vocoder, a.AMBEServer, a.AMBEServer2 = VocoderServer, fmt.Sprintf("127.0.0.1:%d", p1), pc.LocalAddr().String()
	})
	waitEncoders(t, e)
	d1 := chip1.Decodes.Load()
	for _, slot := range []int{1, 2, 1} {
		if err := chipDecode(e, slot); err != nil {
			t.Fatalf("TS%d: %v", slot, err)
		}
	}
	if n := chip1.Decodes.Load() - d1; n != 2 {
		t.Fatalf("%d decodes on TS1's server", n)
	}
	vs := e.Status().Vocoder
	if vs.PinnedSlot != 0 || vs.Second == nil || vs.Second.Kind != VocoderServer || vs.Second.Where != pc.LocalAddr().String() {
		t.Fatalf("status %+v, second %+v", vs, vs.Second)
	}
	pc.Close()
	for range 10 {
		_ = chipDecode(e, 2)
		if err := chipDecode(e, 1); err != nil {
			t.Fatalf("TS1 with TS2's server gone: %v", err)
		}
	}
}

// None for one timeslot: the other one has the encoder for itself, with what
// is on no timeslot, and nothing says that the vocoder is missing.
func TestVocoderNoneOnOneSlot(t *testing.T) {
	for _, split := range []bool{true, false} {
		for none := 1; none <= 2; none++ {
			_, port := serveChip(t)
			at := fmt.Sprintf("127.0.0.1:%d", port)
			e := vocEngine(t, split, "", func(a *Advanced) {
				a.AMBEServer = at
				if a.Vocoder, a.Vocoder2 = VocoderServer, VocoderNone; none == 1 {
					a.Vocoder, a.Vocoder2 = VocoderNone, VocoderServer
				}
			})
			has := 3 - none
			waitEncoders(t, e, has)
			c, second := e.encoders()
			if has == 1 {
				c = second
			}
			for range 2 {
				if err := chipDecode(e, none); err == nil {
					t.Fatalf("split %v: TS%d has a vocoder", split, none)
				}
				for _, slot := range []int{has, 0} {
					if err := chipDecode(e, slot); err != nil {
						t.Fatalf("split %v, TS%d has none: TS%d: %v", split, none, slot, err)
					}
				}
			}
			if voc, key := e.vocoderAt(none); voc != nil || key != noKey || e.vocoderKey(none) != noKey {
				t.Fatalf("the leveler's on TS%d: %v %q", none, voc, key)
			}
			for _, slot := range []int{has, 0} {
				if voc, key := e.vocoderAt(slot); voc != vocoder.AMBE(c) || key == noKey {
					t.Fatalf("the leveler's on TS%d: %v %q", slot, voc, key)
				}
			}
			if !(slotAMBE{e, none}).Stats().Down || (slotAMBE{e, has}).Stats().Down || (slotAMBE{e, 0}).Stats().Down {
				t.Fatal("down is not that of the timeslot")
			}
			vs := e.Status().Vocoder
			if vs.Second == nil || vs.None || vs.NoVocoder || vs.PinnedSlot != 0 || vs.Down || vs.Second.Down {
				t.Fatalf("status %+v, second %+v", vs, vs.Second)
			}
			one, two := vs.EncoderStatus, *vs.Second
			if none == 1 {
				one, two = two, one
			}
			if one.Where != at || one.Chip == "" || two.Kind != VocoderNone || two.Where != "" {
				t.Fatalf("TS%d %+v, TS%d %+v", has, one, none, two)
			}
			// The leveler's probe finds the one there is.
			e.hatLvl.probeVocoder(context.Background(), e.now())
			if e.hatLvl.vocMissing.Load() {
				t.Fatal("the vocoder is missing for the whole node")
			}
		}
	}
}
