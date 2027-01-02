package node

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	ambecfg "github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// AMBE is coded by an AMBE server: the one on this machine (nodespot-ambe,
// which has the software encoders and the sticks) or another machine's
// (Advanced.Vocoder). Each UDP port of a server is an encoder with one
// channel: one coder and one decoder, and each keeps the state of the call it
// codes. In Split and on a duplex hat the two timeslots each want their own,
// so TS1 uses the first port and TS2 the second, unless the settings say
// otherwise (Advanced.AMBELocal, Vocoder2). With one port for both, it is
// pinned to the timeslot of the conversation that uses it, like the call
// hang: the other timeslot's calls get no vocoder until the pin is released
// by the hold (vocoderPinHold after the last frame coded on the pinned
// timeslot) or by Release in the web.

// vocoderPinHold is how long the pin lasts after the last frame coded on
// the pinned timeslot: the tune hold's default.
const vocoderPinHold = 15 * time.Minute

// VocoderStatus is the AMBE vocoder in Status.
type VocoderStatus struct {
	EncoderStatus
	// TwoSlots is set while calls on both timeslots are coded at the same
	// time (Split, a duplex hat), so that a second encoder is of use.
	TwoSlots bool `json:"twoSlots,omitempty"`
	// None is set if there is no encoder for the node (TS1's): this machine's
	// server does not have the one to use, as a rule because it has none, or
	// the settings want none.
	None bool `json:"none,omitempty"`
	// Second is TS2's encoder when each timeslot has its own (the fields
	// above are then TS1's).
	Second *EncoderStatus `json:"second,omitempty"`
	// PinnedSlot is the timeslot the one encoder is pinned to (0:
	// none), until PinnedUntil unless used again.
	PinnedSlot  int       `json:"pinnedSlot,omitempty"`
	PinnedUntil time.Time `json:"pinnedUntil,omitzero"`
	// ChipOn is the timeslots whose calls a chip codes right now, 0 for what is
	// on none: a stick's, here or on another machine, and not software.
	ChipOn []int `json:"chipOn,omitempty"`
	// NoVocoder is Advanced.NoVocoder, or VocoderNone for the whole node: the web suggests no
	// vocoder.
	NoVocoder bool `json:"noVocoder,omitempty"`
}

// EncoderStatus is one encoder in Status.
type EncoderStatus struct {
	// Kind is "" for a software encoder of this machine, "usb" for a stick of
	// this machine, "server" for one of another machine's AMBE server, "none"
	// if the settings give this timeslot none and the other one has one.
	Kind string `json:"kind,omitempty"`
	// Where is the encoder's host and port; Chip and Version are what it said
	// at its last reset (empty until then).
	Where   string `json:"where,omitempty"`
	Chip    string `json:"chip,omitempty"`
	Version string `json:"version,omitempty"`
	// Down is set while the encoder does not answer.
	Down bool `json:"down,omitempty"`
}

// vocPin is the timeslot the one encoder is pinned to. Guarded by
// Engine.ambeMu.
type vocPin struct {
	slot int
	last time.Time // the last frame coded on slot
	// mslot is the timeslot the leveler (and Listen) last decoded on, at
	// mlast: it decodes one call at a time on the chip's one decoder.
	mslot int
	mlast time.Time
}

// chipUse is what a chip coded, for VocoderStatus.ChipOn. Guarded by
// Engine.ambeMu.
type chipUse struct {
	last [3]time.Time // by timeslot, 0 for none
	on   [3]bool
}

// chipOnHold is how long a timeslot stays in ChipOn after its last frame:
// longer than the gaps in a call.
const chipOnHold = 2 * time.Second

// coded notes that c coded a frame of slot.
func (e *Engine) coded(slot int, c *ambe3000.Client) {
	e.vocUsed.Store(time.Now().UnixNano())
	if id := c.Info().ProdID; id == "" || id == ambe3000.SoftwareChip || slot < 0 || slot > 2 {
		return
	}
	e.ambeMu.Lock()
	u := &e.chipUse
	was := u.on[slot]
	u.last[slot], u.on[slot] = time.Now(), true
	e.ambeMu.Unlock()
	if !was {
		time.AfterFunc(chipOnHold, func() { e.chipOff(slot) })
		e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
	}
}

// chipOff takes slot out of ChipOn, or looks again when it may be time.
func (e *Engine) chipOff(slot int) {
	e.ambeMu.Lock()
	left := chipOnHold - time.Since(e.chipUse.last[slot])
	if left <= 0 {
		e.chipUse.on[slot] = false
	}
	e.ambeMu.Unlock()
	if left > 0 {
		time.AfterFunc(left, func() { e.chipOff(slot) })
		return
	}
	e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
}

// chipShareGap is how long the leveler's decoding stays with one timeslot
// after its last frame: longer than a call's frame gaps, shorter than the
// pause between two calls.
const chipShareGap = time.Second

// checkVocoder checks the vocoder settings.
func (a *Advanced) checkVocoder() []error {
	switch a.Vocoder {
	case VocoderSoftware, VocoderUSB, VocoderServer, VocoderNone:
	default:
		return []error{fmt.Errorf("AMBE vocoder: unknown kind %q", a.Vocoder)}
	}
	switch a.Vocoder2 {
	case "", VocoderSame, VocoderLocal, VocoderServer, VocoderNone:
	default:
		return []error{fmt.Errorf("AMBE vocoder: unknown kind %q for timeslot 2", a.Vocoder2)}
	}
	for _, p := range []int{a.AMBELocal, a.AMBELocal2} {
		if p < 0 || p > 65535 {
			return []error{fmt.Errorf("AMBE vocoder: %d is not a UDP port", p)}
		}
	}
	if a.AMBEServer2 != "" {
		if err := checkAMBEServer(a.AMBEServer2); err != nil {
			return []error{fmt.Errorf("timeslot 2: %w", err)}
		}
	}
	if a.Vocoder == VocoderServer || a.Vocoder2 == VocoderServer {
		if a.Vocoder == VocoderServer || a.AMBEServer2 == "" {
			if err := checkAMBEServer(a.AMBEServer); err != nil {
				return []error{err}
			}
		}
		if a.AMBEPort2 < 0 || a.AMBEPort2 > 65535 {
			return []error{errors.New("AMBE vocoder: the port for timeslot 2 must be 1 to 65535")}
		}
	}
	return nil
}

// SerialPort is a serial port the node uses, and what for.
type SerialPort struct{ Path, What string }

// SerialUses is the serial ports the node uses with these settings. An AMBE
// stick on one of them would get the radio's data, and the radio the stick's.
func (st Station) SerialUses() []SerialPort {
	r := st.Radio
	preset := radio.Canonical(radio.Preset(r.Preset))
	var uses []SerialPort
	if preset == radio.PresetMMDVM {
		uses = append(uses, SerialPort{r.MMDVM.Resolved().Device, "the MMDVM modem"})
	}
	if (preset == "" || radio.IsSA818Board(preset)) && strings.HasPrefix(r.SA818Port, "/dev/") {
		uses = append(uses, SerialPort{r.SA818Port, "the SA818"})
	}
	if radio.IsK4H818Board(preset) && r.K4H818 != nil && strings.HasPrefix(r.K4H818.Port, "/dev/") {
		uses = append(uses, SerialPort{r.K4H818.Port, "the K4H818"})
	}
	if d := st.Display; d != nil && d.Enabled && d.Type == display.TypeNextion && d.Nextion != nil && strings.HasPrefix(d.Nextion.Port, "/dev/") {
		uses = append(uses, SerialPort{d.Nextion.Port, "the Nextion screen"})
	}
	return uses
}

// SerialUse is what the node uses the serial port at path for, "" if it does
// not. Two paths can be the same port (/dev/serial/by-id).
func (st Station) SerialUse(path string) string {
	for _, u := range st.SerialUses() {
		if sameSerial(path, u.Path) {
			return u.What
		}
	}
	return ""
}

// checkSticks refuses a station that would put the radio or the screen on
// the serial port of a stick of this machine's AMBE server.
func (e *Engine) checkSticks(st Station) error {
	for _, enc := range e.localAMBE().Encoders {
		if enc.Type != ambecfg.Stick || enc.Device == devices.Auto {
			continue
		}
		if what := st.SerialUse(enc.Device); what != "" {
			return fmt.Errorf("%s is the port of the AMBE stick %q; %s needs another one", enc.Device, enc.Name, what)
		}
	}
	return nil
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

// localRecheck is how often the settings of this machine's AMBE server are
// read again.
var localRecheck = 3 * time.Second

// localAMBE is the settings of this machine's AMBE server.
func (e *Engine) localAMBE() ambecfg.Settings {
	e.localMu.Lock()
	defer e.localMu.Unlock()
	if now := time.Now(); e.localAt.IsZero() || now.Sub(e.localAt) >= localRecheck {
		s, err := ambecfg.Load(e.o.AMBESettings)
		if err != nil {
			s = ambecfg.Default() // as the server does
		}
		e.local, e.localAt = s, now
	}
	return e.local
}

// encoderPlace is where an encoder is, and its kind (EncoderStatus.Kind). The
// client of one that is nowhere (at is "") stays down and sends nothing. With
// the kind VocoderNone the settings give a timeslot none, but the other one has
// one.
type encoderPlace struct {
	kind, at string
	none     bool // there is none: this machine's server does not have it
}

// encoderPlaces is the encoders to use with a: the one for TS1, or for
// everything, and TS2's, the zero place if it has none of its own.
func (e *Engine) encoderPlaces(a Advanced) (first, second encoderPlace) {
	ch := e.localAMBE().Channels()
	// here is this machine's encoder on port, whether the server has it or
	// not: one that was chosen and is gone shows as down, and no other takes
	// its place.
	here := func(port int) encoderPlace {
		p := encoderPlace{at: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
		i := slices.IndexFunc(ch, func(c ambecfg.Channel) bool { return c.Port == port })
		p.none = i < 0
		if i >= 0 && ch[i].Type == ambecfg.Stick {
			p.kind = VocoderUSB
		}
		return p
	}
	// own is this machine's first encoder that is not on port, nowhere if
	// there is none.
	own := func(port int) encoderPlace {
		if i := slices.IndexFunc(ch, func(c ambecfg.Channel) bool { return c.Port != port }); i >= 0 {
			return here(ch[i].Port)
		}
		return encoderPlace{none: true}
	}
	server := func(addr string) encoderPlace {
		return encoderPlace{kind: VocoderServer, at: ambe3000.Config{Server: addr}.Normalized().Server}
	}
	there := server(a.AMBEServer)
	there2 := there
	if a.AMBEServer2 != "" {
		there2 = server(a.AMBEServer2)
	} else if host, _, err := net.SplitHostPort(there.at); err == nil && a.AMBEPort2 != 0 {
		there2.at = net.JoinHostPort(host, strconv.Itoa(a.AMBEPort2))
	}
	switch {
	case a.Vocoder == VocoderNone && a.Vocoder2 != VocoderLocal && a.Vocoder2 != VocoderServer:
		return encoderPlace{none: true}, encoderPlace{}
	case a.Vocoder == VocoderNone:
		first = encoderPlace{kind: VocoderNone, none: true}
	case a.Vocoder == VocoderServer:
		first = there
	case a.AMBELocal != 0:
		first = here(a.AMBELocal)
	default:
		first = own(0)
	}
	switch {
	case a.Vocoder2 == VocoderSame:
	case a.Vocoder2 == VocoderNone:
		return first, encoderPlace{kind: VocoderNone, none: true}
	case a.Vocoder2 == VocoderServer, a.Vocoder2 == "" && a.Vocoder == VocoderServer:
		second = there2
	case a.Vocoder2 == VocoderLocal && a.AMBELocal2 != 0:
		second = here(a.AMBELocal2)
	default:
		port := 0
		if _, p, err := net.SplitHostPort(first.at); err == nil && first.kind != VocoderServer {
			port, _ = strconv.Atoi(p)
		}
		if second = own(port); second.none {
			second = encoderPlace{}
		}
	}
	if second.at == first.at {
		second = encoderPlace{}
		if first.kind == VocoderNone {
			first.kind = "" // none at all
		}
	}
	return first, second
}

// twoSlots reports whether calls on both timeslots are coded at the same
// time: in Split or on a duplex hat.
func (e *Engine) twoSlots() bool { return e.duplexHat() || e.splitOn() }

// encoders is the clients of the encoders in use. Each timeslot has its own
// if second is not nil: TS1 has second and TS2, like all that is on no
// timeslot, main. Both are nil with Options.AMBE (tests). The clients are
// made on first use and follow the settings after.
func (e *Engine) encoders() (main, second *ambe3000.Client) {
	if e.o.AMBE != nil {
		return nil, nil
	}
	two := e.twoSlots()
	e.mu.Lock()
	a := e.cfg.Station.Advanced
	e.mu.Unlock()
	first, other := e.encoderPlaces(a)
	if two = two && other != (encoderPlace{}); two {
		first, other = other, first
	}
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.ambeEnd {
		return e.ambe1, e.ambe2
	}
	if had := e.ambe2 != nil; had != two {
		e.pin = vocPin{}
	}
	e.ambe1 = e.followLocked(e.ambe1, first.at)
	switch {
	case two:
		e.ambe2 = e.followLocked(e.ambe2, other.at)
	case e.ambe2 != nil:
		go e.ambe2.Close() // it waits for a frame in flight
		e.ambe2 = nil
	}
	return e.ambe1, e.ambe2
}

// followLocked is c as a client of the encoder at place: a new one, or the
// same one on its new place. Called with ambeMu.
func (e *Engine) followLocked(c *ambe3000.Client, place string) *ambe3000.Client {
	switch {
	case c == nil:
		c = ambe3000.New(ambe3000.Config{Server: place})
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
		c.OnReady = func() {
			if e.hatLvl != nil && e.hatLvl.vocMissing.Load() {
				e.hatLvl.reprobe() // a new client was never down: OnChange does not tell
			}
			e.hub.publish(Event{Kind: EventVocoder, At: e.now()})
		}
	case c.Config().Where() != place:
		c.Reconfigure(ambe3000.Config{Server: place})
		e.pin = vocPin{}
	default:
		return c
	}
	c.Start() // a call does not wait for the reset; a missing encoder shows as down at once
	return c
}

// closeAMBE closes the clients for good.
func (e *Engine) closeAMBE() {
	e.ambeMu.Lock()
	c1, c2 := e.ambe1, e.ambe2
	e.ambeEnd, e.pin = true, vocPin{}
	e.ambeMu.Unlock()
	for _, c := range []*ambe3000.Client{c1, c2} {
		if c != nil {
			_ = c.Close()
		}
	}
}

// kickChip has the clients try their encoders now if they are down (a PTT
// refused for it: a stick may have been plugged back in). It does not wait;
// a client tries at most once per second.
func (e *Engine) kickChip() {
	go e.encoders() // the settings may name another encoder by now; it takes mu, which the caller may hold
	e.ambeMu.Lock()
	c1, c2 := e.ambe1, e.ambe2
	e.ambeMu.Unlock()
	for _, c := range []*ambe3000.Client{c1, c2} {
		if c != nil {
			c.Start()
		}
	}
}

// noSlot is the client for what is on no timeslot: TS2's, or TS1's if the
// settings give TS2 none (its client is nowhere then).
func noSlot(main, second *ambe3000.Client) *ambe3000.Client {
	if second != nil && main.Config().Where() == "" {
		return second
	}
	return main
}

// ambeVocoder is the vocoder for what is on no timeslot.
func (e *Engine) ambeVocoder() vocoder.AMBE {
	if e.o.AMBE != nil {
		return e.o.AMBE
	}
	return noSlot(e.encoders())
}

// vocoderFor is the vocoder for the radio's calls on slot.
func (e *Engine) vocoderFor(slot int) vocoder.AMBE {
	if e.o.AMBE != nil {
		return e.o.AMBE
	}
	e.encoders() // so that it is ready for the first call
	return slotAMBE{e: e, slot: slot}
}

// vocoderAt is the client of slot's encoder (0: the one for what is on none), with its key: "" for the main
// one, else its place, and nil with noKey for a timeslot that has none while
// the other one has. The hat leveler keeps one backoff per key. It does not
// take the pin: the leveler only measures, so it asks chipShare first.
func (e *Engine) vocoderAt(slot int) (vocoder.AMBE, string) {
	if e.o.AMBE != nil {
		return e.o.AMBE, ""
	}
	main, second := e.encoders()
	if slot == 0 || second == nil {
		return noSlot(main, second), ""
	}
	c, key := main, slotKey(slot, main, second)
	if slot == 1 {
		c = second
	}
	if key == noKey {
		return nil, key
	}
	return c, key
}

// vocoderKey is the key vocoderAt last picked for slot, without reading a
// file or taking the engine's lock (the leveler asks it from the RF loop).
func (e *Engine) vocoderKey(slot int) string {
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.ambe2 == nil {
		return ""
	}
	return slotKey(slot, e.ambe1, e.ambe2)
}

// noKey is vocoderAt's key of a timeslot without an encoder.
const noKey = "none"

func slotKey(slot int, main, second *ambe3000.Client) string {
	switch {
	case slot == 1:
		return cmp.Or(second.Config().Where(), noKey)
	case slot == 2 && main.Config().Where() == "":
		return noKey
	}
	return ""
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
// encoder both share now (Split or a duplex hat): not while the pin is on the
// other timeslot, nor while it decodes the other timeslot's call. When each
// timeslot has its own encoder it always may.
func (e *Engine) chipShare(slot int, now time.Time) bool {
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.ambe1 == nil || e.ambe2 != nil {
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
	first, second := e.encoderPlaces(a)
	vs := VocoderStatus{TwoSlots: e.duplexHat() || e.splitFor(e.cfg)}
	if !vs.TwoSlots && first.kind == VocoderNone {
		first.kind = "" // the one there is to use is TS1's
	}
	vs.None = first.none && first.kind != VocoderNone
	vs.NoVocoder = a.NoVocoder || a.Vocoder == VocoderNone && vs.None
	e.ambeMu.Lock()
	c1, c2, p, on := e.ambe1, e.ambe2, e.pin, e.chipUse.on
	e.ambeMu.Unlock()
	for slot, on := range on {
		if on {
			vs.ChipOn = append(vs.ChipOn, slot)
		}
	}
	if c2 != nil {
		c1, c2 = c2, c1 // TS1 first
		st := encoderStatus(c2, second)
		vs.Second = &st
	}
	vs.EncoderStatus = encoderStatus(c1, first)
	if p.slot != 0 && e.o.Now().Sub(p.last) < vocoderPinHold {
		vs.PinnedSlot, vs.PinnedUntil = p.slot, p.last.Add(vocoderPinHold)
	}
	return vs
}

// encoderStatus is about the encoder of c. place is where it is to be, for
// the time until the client follows the settings.
func encoderStatus(c *ambe3000.Client, place encoderPlace) EncoderStatus {
	st := EncoderStatus{Kind: place.kind, Where: place.at}
	if c != nil && c.Config().Where() == place.at {
		info := c.Info()
		st.Chip, st.Version, st.Down = info.ProdID, info.Version, c.Stats().Down && place.kind != VocoderNone
	}
	return st
}

// slotAMBE is the vocoder for the calls on a timeslot, 0 for what is on none.
// In Split and on a duplex hat that is the timeslot's own encoder, or the one
// that both share: then each frame takes (or refreshes) the pin, and a frame
// while the other timeslot holds it gets vocoder.ErrPinned.
type slotAMBE struct {
	e    *Engine
	slot int
}

// client is the encoder to use, and whether it takes the pin to use it.
func (v slotAMBE) client() (c *ambe3000.Client, pinned bool) {
	main, second := v.e.encoders()
	switch {
	case second != nil && v.slot == 1:
		return second, false
	case v.slot == 0:
		return noSlot(main, second), false
	case second != nil:
		return main, false
	}
	return main, v.e.twoSlots()
}

// take is the encoder for a DMR frame, nil if the other timeslot has it.
func (v slotAMBE) take() *ambe3000.Client {
	v.e.vocUsed.Store(time.Now().UnixNano())
	c, pinned := v.client()
	if pinned && !v.e.pinTake(v.slot, true) {
		return nil
	}
	return c
}

func (v slotAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	c := v.take()
	if c == nil {
		return vocoder.SilenceAMBE, vocoder.ErrPinned
	}
	start := time.Now()
	f, err := c.Encode(ctx, pcm)
	v.e.voiceRec.coded(recEncode, v.slot, (*audio.Frame)(pcm), f, err == nil, time.Since(start))
	if err == nil {
		v.e.coded(v.slot, c)
	}
	return f, err
}

// EncodeChecked is Encode that tells a frame the encoder coded from the
// silence put in place of one it did not (vocoder.CheckedAMBE).
func (v slotAMBE) EncodeChecked(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, bool, error) {
	c := v.take()
	if c == nil {
		return vocoder.SilenceAMBE, false, vocoder.ErrPinned
	}
	start := time.Now()
	f, ok, err := c.EncodeChecked(ctx, pcm)
	v.e.voiceRec.coded(recEncode, v.slot, (*audio.Frame)(pcm), f, ok && err == nil, time.Since(start))
	if ok && err == nil {
		v.e.coded(v.slot, c)
	}
	return f, ok, err
}

func (v slotAMBE) Decode(ctx context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	c := v.take()
	if c == nil {
		return [vocoder.PCMSamples]int16{}, vocoder.ErrPinned
	}
	start := time.Now()
	pcm, err := c.Decode(ctx, f)
	v.e.voiceRec.coded(recDecode, v.slot, (*audio.Frame)(&pcm), f, err == nil, time.Since(start))
	if err == nil {
		v.e.coded(v.slot, c)
	}
	return pcm, err
}

// dstar runs code, a D-Star frame, on the encoder. One that refuses the
// D-Star rate codes no D-Star, so such a frame leaves the pin as it found it,
// and the other timeslot's DMR keeps the encoder: a refusal already known on
// the link is answered without taking the pin, and the pin taken for the
// frame the encoder refuses is given back. A frame while the other timeslot
// holds the pin gets vocoder.ErrPinned, before the encoder.
func (v slotAMBE) dstar(code func(*ambe3000.Client) error) error {
	c, pinned := v.client()
	if pinned && !v.e.pinTake(v.slot, false) {
		return vocoder.ErrPinned
	}
	if err := c.DStarRefused(); err != nil {
		return err
	}
	do := code
	code = func(c *ambe3000.Client) error {
		err := do(c)
		if err == nil {
			v.e.coded(v.slot, c)
		}
		return err
	}
	if !pinned {
		return code(c)
	}
	prev, at, ok := v.e.pinTakeFrom(v.slot, true)
	if !ok {
		return vocoder.ErrPinned
	}
	err := code(c)
	if errors.Is(err, vocoder.ErrUnsupported) {
		v.e.pinGiveBack(v.slot, prev, at)
	}
	return err
}

// Stats is that of the client in use now (none yet: not down). It must not
// take the engine's mu, as client does: the browser's push-to-talk asks
// whether the vocoder is down (dv.Mode.VocoderDown) while it holds mu.
func (v slotAMBE) Stats() vocoder.Stats {
	v.e.ambeMu.Lock()
	c := v.e.ambe1
	switch {
	case v.e.ambe2 == nil:
	case v.slot == 1:
		c = v.e.ambe2
	case v.slot == 0:
		c = noSlot(c, v.e.ambe2)
	}
	v.e.ambeMu.Unlock()
	if c == nil {
		return vocoder.Stats{}
	}
	return c.Stats()
}

// RecoversItself implements vocoder.SelfRecovering, as the client does:
// nothing needs to try it with frames (which would take the pin).
func (v slotAMBE) RecoversItself() {}

// modeAMBE is the vocoder for a mode's own coding (the browser's transmit,
// Listen, the echo test): in Split that of the timeslot the mode is selected
// on, like the calls of that timeslot. A mode with a call on each slot of a
// duplex hat (dv.Mode.PerSlot) says which slot a transmission is on
// (vocoder.WithSlot), and gets that slot's the same way. Otherwise (one
// timeslot, or a duplex hat with one mode) it is on no timeslot.
type modeAMBE struct {
	e    *Engine
	name string
}

// at is the vocoder for a frame coded under ctx.
func (m modeAMBE) at(ctx context.Context) slotAMBE {
	m.e.mu.Lock()
	slot := m.e.hostSlotLocked(m.name)
	m.e.mu.Unlock()
	if slot == 0 {
		slot = vocoder.SlotOf(ctx) // a per-slot mode in Duplex: the call's own slot
	}
	return slotAMBE{m.e, slot}
}

func (m modeAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return m.at(ctx).Encode(ctx, pcm)
}

func (m modeAMBE) EncodeChecked(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, bool, error) {
	return m.at(ctx).EncodeChecked(ctx, pcm)
}

func (m modeAMBE) Decode(ctx context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	return m.at(ctx).Decode(ctx, f)
}

// EncodeDStar and DecodeDStar are the D-Star mode's coding (vocoder.DStar).
func (m modeAMBE) EncodeDStar(ctx context.Context, pcm *[vocoder.PCMSamples]int16) (f [vocoder.DStarBytes]byte, err error) {
	err = m.at(ctx).dstar(func(c *ambe3000.Client) (err error) {
		f, err = c.EncodeDStar(ctx, pcm)
		return err
	})
	return f, err
}

func (m modeAMBE) DecodeDStar(ctx context.Context, f [vocoder.DStarBytes]byte) (pcm [vocoder.PCMSamples]int16, err error) {
	err = m.at(ctx).dstar(func(c *ambe3000.Client) (err error) {
		pcm, err = c.DecodeDStar(ctx, f)
		return err
	})
	return pcm, err
}

// DStarRefused implements vocoder.DStarRefuser.
func (m modeAMBE) DStarRefused() error {
	c, _ := m.at(context.Background()).client()
	return c.DStarRefused()
}

// Stats is that of the timeslot's encoder. Like slotAMBE's it does not take
// the engine's mu.
func (m modeAMBE) Stats() vocoder.Stats {
	// TS2 has the same encoder as no timeslot, unless the settings give it
	// none: slotWithoutLocked tells that.
	slot := 0
	if in := m.e.ts1.Load(); in != nil && in.name == m.name {
		slot = 1
	}
	return slotAMBE{m.e, slot}.Stats()
}

// RecoversItself implements vocoder.SelfRecovering (see slotAMBE).
func (m modeAMBE) RecoversItself() {}

// slotWithoutLocked reports whether the settings give the timeslot none that
// mode in would code a transmission on (as chipPinnedAwayLocked). Called with
// mu.
func (e *Engine) slotWithoutLocked(in *instance, on int) bool {
	if _, ok := in.env.AMBE.(modeAMBE); !ok || !ambeMode(in.name) || !e.duplexHat() && !e.splitFor(e.cfg) {
		return false
	}
	slot := e.hostSlotLocked(in.name)
	if slot == 0 {
		slot = on
	}
	first, second := e.encoderPlaces(e.cfg.Station.Advanced)
	return slot == 1 && first.kind == VocoderNone || slot == 2 && second.kind == VocoderNone
}

// chipPinnedAwayLocked reports whether mode in's own coding (modeAMBE) would
// get vocoder.ErrPinned now for a transmission on timeslot on: in Split,
// while the encoder that both share is pinned to the other timeslot than the
// one in is selected on; on a mode with a call per slot in Duplex (on, 1 or
// 2, the browser's timeslot), while it is pinned to the other one than on.
// The browser's push-to-talk is refused then, rather than sending silence; not
// on D-Star, which the software vocoder codes then. It only looks: it takes no
// pin. Called with mu.
func (e *Engine) chipPinnedAwayLocked(in *instance, on int) bool {
	if _, ok := in.env.AMBE.(modeAMBE); !ok || !ambeMode(in.name) {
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
	return e.ambe2 == nil && p.slot != 0 && p.slot != slot && now.Sub(p.last) < vocoderPinHold
}

var (
	_ vocoder.CheckedAMBE    = slotAMBE{}
	_ vocoder.CheckedAMBE    = modeAMBE{}
	_ vocoder.SelfRecovering = slotAMBE{}
	_ vocoder.SelfRecovering = modeAMBE{}
	_ vocoder.DStar          = modeAMBE{}
	_ vocoder.DStarRefuser   = modeAMBE{}
)
