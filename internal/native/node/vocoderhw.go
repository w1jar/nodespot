package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// An AMBE-3000 chip (a USB stick or an AMBEserver) replaces the software
// vocoder: Advanced.Vocoder. The chip used here has one channel, one encoder
// and one decoder, and each keeps the state of the call it codes. In Split
// and on a duplex hat the two timeslots would each want their own (the
// software vocoder runs a second copy for TS1), so the one channel is pinned
// to the timeslot of the conversation that uses it, like the call hang: the
// other timeslot's calls get no vocoder until the pin is released by the
// hold (vocoderPinHold after the last frame coded on the pinned timeslot) or
// by Release in the web.

// vocoderPinHold is how long the pin lasts after the last frame coded on
// the pinned timeslot: the tune hold's default.
const vocoderPinHold = 15 * time.Minute

// VocoderStatus is the AMBE vocoder in Status.
type VocoderStatus struct {
	// Kind is the configured vocoder: "" the software one, "usb" or
	// "server" an AMBE-3000 chip.
	Kind string `json:"kind,omitempty"`
	// Where is the chip's device or server; Chip and Version are what it
	// said at its last reset (empty until then).
	Where   string `json:"where,omitempty"`
	Chip    string `json:"chip,omitempty"`
	Version string `json:"version,omitempty"`
	// Down is set while the chip does not answer or cannot be opened.
	Down bool `json:"down,omitempty"`
	// PinnedSlot is the timeslot the chip's one channel is pinned to (0:
	// none), until PinnedUntil unless used again.
	PinnedSlot  int       `json:"pinnedSlot,omitempty"`
	PinnedUntil time.Time `json:"pinnedUntil,omitzero"`
	// NoVocoder is Advanced.NoVocoder: the web suggests no vocoder.
	NoVocoder bool `json:"noVocoder,omitempty"`
}

// vocPin is the timeslot the chip's channel is pinned to. Guarded by
// Engine.ambeMu.
type vocPin struct {
	slot int
	last time.Time // the last frame coded on slot
	// mslot is the timeslot the leveler (and Listen) last decoded on, at
	// mlast: it decodes one call at a time on the chip's one decoder.
	mslot int
	mlast time.Time
}

// chipShareGap is how long the leveler's decoding stays with one timeslot
// after its last frame: longer than a call's frame gaps, shorter than the
// pause between two calls.
const chipShareGap = time.Second

// checkVocoder checks the vocoder settings.
func (a *Advanced) checkVocoder() []error {
	switch a.Vocoder {
	case VocoderSoftware:
		return nil
	case VocoderUSB:
		var errs []error
		if err := checkAMBEDevice(a.AMBEDevice); err != nil {
			errs = append(errs, err)
		}
		if a.AMBEBaud != 0 && !slices.Contains(AMBEBauds, a.AMBEBaud) {
			errs = append(errs, fmt.Errorf("AMBE vocoder: the speed must be one of %v", AMBEBauds))
		}
		return errs
	case VocoderServer:
		if err := checkAMBEServer(a.AMBEServer); err != nil {
			return []error{err}
		}
		return nil
	}
	return []error{fmt.Errorf("AMBE vocoder: unknown kind %q", a.Vocoder)}
}

// checkAMBEDevice refuses a device that is not a serial port under /dev, and
// the Pi's header UART, where the hat is.
func checkAMBEDevice(d string) error {
	if d == "" {
		return errors.New("AMBE vocoder: set the stick's device (such as /dev/ttyUSB0)")
	}
	if !strings.HasPrefix(d, "/dev/") || filepath.Clean(d) != d {
		return fmt.Errorf("AMBE vocoder: %q is not a device under /dev", d)
	}
	base := filepath.Base(d)
	if base == "serial0" || base == "serial1" || strings.HasPrefix(base, "ttyAMA") || strings.HasPrefix(base, "ttyS") {
		return fmt.Errorf("AMBE vocoder: %s is the Pi's own serial port (the hat's), not a USB stick", d)
	}
	return nil
}

// checkAMBEPorts refuses an AMBE stick on a serial port the node already
// uses: the MMDVM modem's (a USB MMDVM stick is a ttyACM or ttyUSB too), the
// radio module's or the Nextion screen's. Two users of one port would send
// the chip's packets to the radio and the radio's to the chip.
func (c *Config) checkAMBEPorts() []error {
	a := c.Station.Advanced
	if a.Vocoder != VocoderUSB || checkAMBEDevice(a.AMBEDevice) != nil {
		return nil
	}
	r := c.Station.Radio
	preset := radio.Canonical(radio.Preset(r.Preset))
	type use struct{ what, port string }
	var uses []use
	if preset == radio.PresetMMDVM {
		uses = append(uses, use{"the MMDVM modem", r.MMDVM.Resolved().Device})
	}
	if (preset == "" || radio.IsSA818Board(preset)) && strings.HasPrefix(r.SA818Port, "/dev/") {
		uses = append(uses, use{"the SA818", r.SA818Port})
	}
	if radio.IsK4H818Board(preset) && r.K4H818 != nil && strings.HasPrefix(r.K4H818.Port, "/dev/") {
		uses = append(uses, use{"the K4H818", r.K4H818.Port})
	}
	if d := c.Station.Display; d != nil && d.Enabled && d.Type == display.TypeNextion && d.Nextion != nil && strings.HasPrefix(d.Nextion.Port, "/dev/") {
		uses = append(uses, use{"the Nextion screen", d.Nextion.Port})
	}
	var errs []error
	for _, u := range uses {
		if sameSerial(a.AMBEDevice, u.port) {
			errs = append(errs, fmt.Errorf("AMBE vocoder: %s is the port of %s; choose the stick's own port", a.AMBEDevice, u.what))
		}
	}
	return errs
}

// checkAMBEServer checks an AMBEserver's host or host:port.
func checkAMBEServer(s string) error {
	if s == "" {
		return errors.New("AMBE vocoder: set the AMBEserver's address")
	}
	host, port := s, ""
	if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	} else if strings.Count(s, ":") == 1 {
		return fmt.Errorf("AMBE vocoder: %q is not host:port", s)
	}
	if host == "" || strings.ContainsAny(host, " /") {
		return fmt.Errorf("AMBE vocoder: %q is not a host", s)
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("AMBE vocoder: the port of %q must be 1 to 65535", s)
		}
	}
	return nil
}

// ambeConfig is the chip's client config of a, ok false for the software
// vocoder.
func ambeConfig(a Advanced) (ambe3000.Config, bool) {
	switch a.Vocoder {
	case VocoderUSB:
		return ambe3000.Config{Device: a.AMBEDevice, Baud: a.AMBEBaud}, true
	case VocoderServer:
		return ambe3000.Config{Server: a.AMBEServer}, true
	}
	return ambe3000.Config{}, false
}

// hwVocoder is the chip's client for a, made on first use and reconfigured
// after, nil for the software vocoder (the client is then closed). Options.AMBE
// (tests) wins over both.
func (e *Engine) hwVocoder(a Advanced) *ambe3000.Client {
	cfg, ok := ambeConfig(a)
	e.ambeMu.Lock()
	if !ok {
		hw := e.ambeHW
		e.ambeHW, e.pin = nil, vocPin{}
		e.ambeMu.Unlock()
		if hw != nil {
			_ = hw.Close()
		}
		return nil
	}
	defer e.ambeMu.Unlock()
	if e.ambeHW == nil {
		c := ambe3000.New(cfg)
		c.Log = func(msg string, args ...any) { e.log.Info(msg, args...) }
		c.Debug = func(msg string, args ...any) { e.log.Debug(msg, args...) }
		c.OnChange = func(down bool) {
			if down {
				e.log.Warn("AMBE vocoder down", "at", c.Config().Where())
			} else if e.hatLvl != nil {
				e.hatLvl.reprobe() // the leveler, and a hat's PTT, wait for its probe
			}
			e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
		}
		e.ambeHW = c
		c.Start() // a call does not wait for the reset; a missing chip shows as down at once
	} else if e.ambeHW.Config().Where() != cfg.Normalized().Where() || e.ambeHW.Config().Baud != cfg.Normalized().Baud {
		e.ambeHW.Reconfigure(cfg)
		e.pin = vocPin{}
		e.ambeHW.Start()
	}
	return e.ambeHW
}

// kickChip has the AMBE-3000 client try the chip now if it is down (a PTT
// refused for it: the chip may have been plugged back in). It does not wait;
// the client tries at most once per second.
func (e *Engine) kickChip() {
	e.ambeMu.Lock()
	hw := e.ambeHW
	e.ambeMu.Unlock()
	if hw != nil {
		hw.Start()
	}
}

// hwOf is hwVocoder of the engine's config.
func (e *Engine) hwOf() *ambe3000.Client {
	if e.o.AMBE != nil {
		return nil
	}
	e.mu.Lock()
	a := e.cfg.Station.Advanced
	e.mu.Unlock()
	return e.hwVocoder(a)
}

// pinTake reports whether slot may use the chip now, and takes the pin for
// it (or refreshes it) when take is set. A pin that was not used for
// vocoderPinHold is free.
func (e *Engine) pinTake(slot int, take bool) bool {
	_, _, free := e.pinTakeFrom(slot, take)
	return free
}

// pinTakeFrom is pinTake that also returns the pin as it was and the time
// it put on it (pinGiveBack).
func (e *Engine) pinTakeFrom(slot int, take bool) (prev vocPin, now time.Time, free bool) {
	now = e.now()
	e.ambeMu.Lock()
	p := &e.pin
	prev = *p
	free = p.slot == 0 || p.slot == slot || now.Sub(p.last) >= vocoderPinHold
	var moved bool
	if free && take {
		moved = p.slot != slot
		p.slot, p.last = slot, now
	}
	e.ambeMu.Unlock()
	if moved {
		e.log.Info("AMBE vocoder pinned", "slot", slot)
		e.hub.publish(Event{Kind: EventVocoder, At: now})
	}
	return prev, now, free
}

// pinGiveBack undoes pinTakeFrom(slot, true), which put the time at on the
// pin: the pin goes back to its owner and last use in prev, unless it
// changed meanwhile (a release, another claim, another frame's use), which
// then stands.
func (e *Engine) pinGiveBack(slot int, prev vocPin, at time.Time) {
	e.ambeMu.Lock()
	p := &e.pin
	back := p.slot == slot && p.last.Equal(at)
	if back {
		p.slot, p.last = prev.slot, prev.last
	}
	e.ambeMu.Unlock()
	if back && prev.slot != slot {
		e.log.Info("AMBE vocoder pin given back", "slot", slot)
		e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
	}
}

// chipShare reports whether the leveler may decode a frame of slot on the
// chip now (Split or a duplex hat): not while the pin is on the other
// timeslot, nor while it decodes the other timeslot's call. With the
// software vocoder (no chip) it always may.
func (e *Engine) chipShare(slot int, now time.Time) bool {
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.ambeHW == nil {
		return true
	}
	p := &e.pin
	if p.slot != 0 && p.slot != slot && now.Sub(p.last) < vocoderPinHold {
		return false
	}
	if p.mslot != 0 && p.mslot != slot && now.Sub(p.mlast) < chipShareGap {
		return false
	}
	p.mslot, p.mlast = slot, now
	return true
}

// ReleaseVocoder frees the chip's pin (the web's Release): the next call on
// either timeslot takes it.
func (e *Engine) ReleaseVocoder() {
	e.ambeMu.Lock()
	was := e.pin.slot
	e.pin = vocPin{}
	e.ambeMu.Unlock()
	if was != 0 {
		e.log.Info("AMBE vocoder released", "slot", was)
		e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
	}
}

// vocoderStatus is the vocoder part of Status. Called with mu (it reads cfg).
func (e *Engine) vocoderStatusLocked() VocoderStatus {
	a := e.cfg.Station.Advanced
	vs := VocoderStatus{Kind: a.Vocoder, NoVocoder: a.NoVocoder}
	cfg, ok := ambeConfig(a)
	if !ok {
		return vs
	}
	vs.Where = cfg.Normalized().Where()
	e.ambeMu.Lock()
	hw, p := e.ambeHW, e.pin
	e.ambeMu.Unlock()
	if hw != nil {
		info := hw.Info()
		vs.Chip, vs.Version, vs.Down = info.ProdID, info.Version, hw.Stats().Down
	}
	if p.slot != 0 && e.o.Now().Sub(p.last) < vocoderPinHold {
		vs.PinnedSlot, vs.PinnedUntil = p.slot, p.last.Add(vocoderPinHold)
	}
	return vs
}

// pinnedAMBE is the chip for the calls of one timeslot in Split or on a
// duplex hat: each frame takes (or refreshes) the pin, and a frame while the
// other timeslot holds it gets vocoder.ErrPinned.
type pinnedAMBE struct {
	e    *Engine
	c    *ambe3000.Client
	slot int
}

func (p pinnedAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	if !p.e.pinTake(p.slot, true) {
		return vocoder.SilenceAMBE, vocoder.ErrPinned
	}
	return p.c.Encode(ctx, pcm)
}

// EncodeChecked is Encode that tells a frame the chip coded from the silence
// put in place of one it did not (vocoder.CheckedAMBE).
func (p pinnedAMBE) EncodeChecked(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, bool, error) {
	if !p.e.pinTake(p.slot, true) {
		return vocoder.SilenceAMBE, false, vocoder.ErrPinned
	}
	return p.c.EncodeChecked(ctx, pcm)
}

func (p pinnedAMBE) Decode(ctx context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if !p.e.pinTake(p.slot, true) {
		return [vocoder.PCMSamples]int16{}, vocoder.ErrPinned
	}
	return p.c.Decode(ctx, f)
}

func (p pinnedAMBE) Stats() vocoder.Stats { return p.c.Stats() }

// RecoversItself implements vocoder.SelfRecovering, as the chip's client
// does: nothing needs to try it with frames (which would take the pin).
func (p pinnedAMBE) RecoversItself() {}

// modeAMBE is the chip for a mode's own coding (the browser's transmit,
// Listen, the echo test): in Split it takes the pin for the timeslot the mode
// is selected on, like the calls of that timeslot, and gets
// vocoder.ErrPinned while the other timeslot holds it. A mode with a call on
// each slot of a duplex hat (dv.Mode.PerSlot) says which slot a transmission
// is on (vocoder.WithSlot), and it takes the pin for that slot the same way.
// Otherwise (one timeslot, or a duplex hat with one mode) it codes on the
// chip as it is, as the software vocoder's main copy does.
type modeAMBE struct {
	e    *Engine
	c    *ambe3000.Client
	name string
}

// slot is the timeslot whose pin the mode's frame coded under ctx takes, 0
// for none.
func (m modeAMBE) slot(ctx context.Context) int {
	m.e.mu.Lock()
	slot := m.e.hostSlotLocked(m.name)
	m.e.mu.Unlock()
	if slot == 0 {
		slot = vocoder.SlotOf(ctx) // a per-slot mode in Duplex: the call's own slot
	}
	return slot
}

// take reports whether the mode may code on the chip now, for a frame
// coded under ctx.
func (m modeAMBE) take(ctx context.Context) bool {
	slot := m.slot(ctx)
	return slot == 0 || m.e.pinTake(slot, true)
}

// dstar runs code, a D-Star frame on the chip, under the pin. A chip that
// refuses the D-Star rate codes no D-Star, so such a frame leaves the pin as
// it found it, and the other timeslot's DMR keeps the chip: a refusal
// already known on the link is answered without taking the pin, and the pin
// taken for the frame the chip refuses is given back. A frame while the
// other timeslot holds the pin gets vocoder.ErrPinned, before the chip.
func (m modeAMBE) dstar(ctx context.Context, code func() error) error {
	slot := m.slot(ctx)
	if slot != 0 && !m.e.pinTake(slot, false) {
		return vocoder.ErrPinned
	}
	if err := m.c.DStarRefused(); err != nil {
		return err
	}
	if slot == 0 {
		return code()
	}
	prev, at, ok := m.e.pinTakeFrom(slot, true)
	if !ok {
		return vocoder.ErrPinned
	}
	err := code()
	if errors.Is(err, vocoder.ErrUnsupported) {
		m.e.pinGiveBack(slot, prev, at)
	}
	return err
}

func (m modeAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	if !m.take(ctx) {
		return vocoder.SilenceAMBE, vocoder.ErrPinned
	}
	return m.c.Encode(ctx, pcm)
}

// EncodeChecked is Encode that tells a frame the chip coded from the silence
// put in place of one it did not (vocoder.CheckedAMBE).
func (m modeAMBE) EncodeChecked(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, bool, error) {
	if !m.take(ctx) {
		return vocoder.SilenceAMBE, false, vocoder.ErrPinned
	}
	return m.c.EncodeChecked(ctx, pcm)
}

func (m modeAMBE) Decode(ctx context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if !m.take(ctx) {
		return [vocoder.PCMSamples]int16{}, vocoder.ErrPinned
	}
	return m.c.Decode(ctx, f)
}

// chipPinnedAwayLocked reports whether mode in's own coding on the chip
// (modeAMBE) would get vocoder.ErrPinned now for a transmission on timeslot
// on: in Split, while the chip is pinned to the other timeslot than the one
// in is selected on; on a mode with a call per slot in Duplex (on, 1 or 2,
// the browser's timeslot), while it is pinned to the other one than on. The
// browser's push-to-talk is refused then, rather than sending silence. It
// only looks: it takes no pin. Called with mu.
func (e *Engine) chipPinnedAwayLocked(in *instance, on int) bool {
	if _, ok := in.env.AMBE.(modeAMBE); !ok || !(ambeMode(in.name) || in.name == mode.DStar) {
		return false
	}
	slot := e.hostSlotLocked(in.name)
	if slot == 0 {
		slot = on
	}
	if slot != 1 && slot != 2 {
		return false
	}
	now := e.now()
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	p := e.pin
	return p.slot != 0 && p.slot != slot && now.Sub(p.last) < vocoderPinHold
}

// EncodeDStar and DecodeDStar are the D-Star mode's coding (vocoder.DStar),
// under the same pin as the DMR modes' coding.
func (m modeAMBE) EncodeDStar(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.DStarBytes]byte, error) {
	var f [vocoder.DStarBytes]byte
	err := m.dstar(ctx, func() (err error) {
		f, err = m.c.EncodeDStar(ctx, pcm)
		return err
	})
	return f, err
}

func (m modeAMBE) DecodeDStar(ctx context.Context, f [vocoder.DStarBytes]byte) ([vocoder.PCMSamples]int16, error) {
	var pcm [vocoder.PCMSamples]int16
	err := m.dstar(ctx, func() (err error) {
		pcm, err = m.c.DecodeDStar(ctx, f)
		return err
	})
	return pcm, err
}

func (m modeAMBE) Stats() vocoder.Stats { return m.c.Stats() }

// RecoversItself implements vocoder.SelfRecovering, as the chip's client
// does: nothing needs to try it with frames (which would take the pin).
func (m modeAMBE) RecoversItself() {}

var (
	_ vocoder.CheckedAMBE    = pinnedAMBE{}
	_ vocoder.CheckedAMBE    = modeAMBE{}
	_ vocoder.SelfRecovering = pinnedAMBE{}
	_ vocoder.SelfRecovering = modeAMBE{}
)
