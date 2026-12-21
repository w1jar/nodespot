package node

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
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
	e, _ := vocEngine(t, split, "127.0.0.1:1", filepath.Join(t.TempDir(), "vocoder2"))
	e.mu.Lock()
	e.cfg.Station.Advanced.Vocoder = VocoderServer
	e.cfg.Station.Advanced.AMBEServer = pc.LocalAddr().String()
	e.mu.Unlock()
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

// With the chip the second software copy is never used, and the modes share
// the one client.
func TestAMBEChipReplacesSoftware(t *testing.T) {
	e, _ := chipEngine(t)
	if e.vocoderKey(1) != "" {
		t.Fatal("second copy in use")
	}
	e.mu.Lock()
	c := e.cfg
	e.mu.Unlock()
	if env := e.env(c); env.AMBE != vocoder.AMBE(e.hwOf()) {
		t.Fatalf("env AMBE %T", env.AMBE)
	}
	// Back to the software vocoder: the chip's client is closed.
	e.mu.Lock()
	e.cfg.Station.Advanced.Vocoder = VocoderSoftware
	e.mu.Unlock()
	e.mu.Lock()
	c = e.cfg
	e.mu.Unlock()
	if env := e.env(c); env.AMBE != nil {
		t.Fatalf("env AMBE %T with the software vocoder", env.AMBE)
	}
	if _, ok := e.vocoderFor(1).(*vocoder.MD380); !ok {
		t.Fatalf("vocoder %T with the software vocoder", e.vocoderFor(1))
	}
}

func TestCheckVocoder(t *testing.T) {
	for _, c := range []struct {
		a  Advanced
		ok bool
	}{
		{Advanced{}, true},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyUSB0"}, true},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/serial/by-id/usb-ftdi-if00", AMBEBaud: 230400}, true},
		{Advanced{Vocoder: VocoderUSB}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "ttyUSB0"}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/../etc/passwd"}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyAMA0"}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/serial0"}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyUSB0", AMBEBaud: 9600}, false},
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyUSB0", AMBEBaud: 115200}, false}, // too slow for a frame
		{Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyACM0", AMBEBaud: 921600}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "ambe.example.org:2460"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "2001:db8::5"}, true},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "[2001:db8::5]:2460"}, true},
		{Advanced{Vocoder: VocoderServer}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5:0"}, false},
		{Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5:x"}, false},
		{Advanced{Vocoder: "dongle"}, false},
	} {
		if errs := c.a.checkVocoder(); (len(errs) == 0) != c.ok {
			t.Errorf("%+v: %v", c.a, errs)
		}
	}
	for in, want := range map[string]string{"2001:db8::5": "[2001:db8::5]:2460", "[2001:db8::5]": "[2001:db8::5]:2460",
		"192.0.2.5": "192.0.2.5:2460", "192.0.2.5:2461": "192.0.2.5:2461"} {
		if cfg, _ := ambeConfig(Advanced{Vocoder: VocoderServer, AMBEServer: in}); cfg.Normalized().Server != want {
			t.Errorf("server %q: %q", in, cfg.Normalized().Server)
		}
	}
	if cfg, _ := ambeConfig(Advanced{Vocoder: VocoderUSB, AMBEDevice: "/dev/ttyUSB0"}); cfg.Normalized().Baud != ambe3000.DefaultBaud {
		t.Errorf("baud %d", cfg.Normalized().Baud)
	}
}

// An AMBE stick is refused on a port the radio or the screen uses.
func TestCheckAMBEPorts(t *testing.T) {
	usb := func(dev string) Advanced { return Advanced{Vocoder: VocoderUSB, AMBEDevice: dev} }
	nextion := &DisplayConfig{Enabled: true, Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB1"}}
	for i, c := range []struct {
		r  RadioConfig
		d  *DisplayConfig
		a  Advanced
		ok bool
	}{
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, usb("/dev/ttyACM0"), false},
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, usb("/dev/ttyUSB0"), true},
		{RadioConfig{Preset: "shari-usb", MMDVM: &MMDVMConfig{Device: "/dev/ttyUSB0"}}, nil, usb("/dev/ttyUSB0"), true}, // not the mmdvm preset
		{RadioConfig{Preset: "sa818", SA818Port: "/dev/ttyUSB0"}, nil, usb("/dev/ttyUSB0"), false},
		{RadioConfig{SA818Port: "/dev/ttyUSB0"}, nil, usb("/dev/ttyUSB0"), false},
		{RadioConfig{Preset: "sa818", SA818Port: "usb"}, nil, usb("/dev/ttyUSB0"), true}, // finds the CH340 only
		{RadioConfig{Preset: "mmdvm", SA818Port: "/dev/ttyUSB0"}, nil, usb("/dev/ttyUSB0"), true},
		{RadioConfig{Preset: "k4h818-usb", K4H818: &K4H818Config{Port: "/dev/ttyUSB0"}}, nil, usb("/dev/ttyUSB0"), false},
		{RadioConfig{Preset: "none"}, nextion, usb("/dev/ttyUSB1"), false},
		{RadioConfig{Preset: "none"}, &DisplayConfig{Type: "nextion", Nextion: &NextionConfig{Port: "/dev/ttyUSB1"}}, usb("/dev/ttyUSB1"), true}, // screen off
		{RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{Device: "/dev/ttyACM0"}}, nil, Advanced{Vocoder: VocoderServer, AMBEServer: "192.0.2.5"}, true},
	} {
		cfg := &Config{Station: Station{Radio: c.r, Display: c.d, Advanced: c.a}}
		if errs := cfg.checkAMBEPorts(); (len(errs) == 0) != c.ok {
			t.Errorf("%d: %v", i, errs)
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

// serverEngine is a Split hat engine set to the AMBEserver at addr, its chip
// client made but not waited for.
func serverEngine(t *testing.T, addr string) *Engine {
	t.Helper()
	e, _ := vocEngine(t, true, "127.0.0.1:1", filepath.Join(t.TempDir(), "vocoder2"))
	e.mu.Lock()
	e.cfg.Station.Advanced.Vocoder = VocoderServer
	e.cfg.Station.Advanced.AMBEServer = addr
	e.mu.Unlock()
	return e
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
