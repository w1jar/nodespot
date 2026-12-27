package radio

import (
	"errors"
	"fmt"

	"github.com/w1jar/nodespot/internal/native/radio/cm108"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// Preset names a ready-made set of interface settings.
type Preset string

const (
	// PresetAuto (the empty string) is what a config with no preset means:
	// the SA818 radio board that detection guesses (see [Info.AutoPreset]),
	// otherwise no radio.
	PresetAuto Preset = ""
	// PresetSHARIUSB is the SHARI USB (for a Pi 3 or Pi 4): a CM108-family
	// sound chip wired to an SA818 module, programmed over the board's CH340
	// USB serial bridge (carrierfrom=usbinvert, ctcssfrom=no, PTT not
	// inverted).
	PresetSHARIUSB Preset = "shari-usb"
	// PresetSHARIPiHat is the SHARI PiHat and the Pi Zero board: the same
	// sound chip wiring as the SHARI USB, with the SA818 on the Pi's own UART
	// (/dev/serial0) instead of a USB serial bridge.
	PresetSHARIPiHat Preset = "shari-pihat"
	// PresetSA818 is a generic SA818 radio board: the SHARI's defaults, with
	// the serial port and the carrier polarity left as explicit choices.
	PresetSA818 Preset = "sa818"
	// PresetURI is a generic CM108 or CM119 board wired to an external
	// radio, such as a URI-style or RA-style interface. The radio's
	// frequency and tones are set on the radio itself.
	PresetURI Preset = "uri"
	// PresetNone is a radioless node: no audio, no PTT.
	PresetNone Preset = "none"
	// PresetMMDVM is an MMDVM modem (an MMDVM_HS hat on the Pi's UART):
	// a digital radio, with no sound chip. Its settings are under
	// station.radio.mmdvm.
	PresetMMDVM Preset = "mmdvm"
	// PresetK4H818USB is the SHARI RevK PiX: the SHARI USB with a Kits 4
	// Hams K4H818 module in place of the SA818, programmed over the USB
	// serial adapter and reset by its DTR line.
	// Experimental.
	PresetK4H818USB Preset = "k4h818-usb"
	// PresetK4H818PiHat is the SHARI RevK PiHat: a K4H818 on the Pi's own
	// UART, reset by GPIO 19. Untested on hardware.
	PresetK4H818PiHat Preset = "k4h818-pihat"

	// PresetLegacySHARI is the name the SHARI USB preset had before 1.0.6.
	// Configs that still say it keep working: it is read as PresetSHARIUSB.
	PresetLegacySHARI Preset = "shari"
	// PresetSHARI is PresetSHARIUSB, under the name older code used.
	PresetSHARI = PresetSHARIUSB
)

// SA818Group is the picker group of the SA818 radio board presets.
const SA818Group = "SA818 radio board"

// K4H818Group is the picker group of the K4H818 radio board presets.
const K4H818Group = "K4H818 (Experimental)"

// IsK4H818Board reports whether p is one of the K4H818 radio board presets.
func IsK4H818Board(p Preset) bool { return p == PresetK4H818USB || p == PresetK4H818PiHat }

// Canonical returns the current name of a preset: the legacy "shari" is the
// SHARI USB. Other names, known or not, are returned as they are.
func Canonical(p Preset) Preset {
	if p == PresetLegacySHARI {
		return PresetSHARIUSB
	}
	return p
}

// IsSA818Board reports whether p is one of the SA818 radio board presets.
func IsSA818Board(p Preset) bool {
	switch Canonical(p) {
	case PresetSHARIUSB, PresetSHARIPiHat, PresetSA818:
		return true
	}
	return false
}

// Source and pin names, shared with the HID layer.
type Source = cm108.Source

// Interface is the resolved set of settings the driver runs with.
//
// The active-low settings are read at the sound chip's pin, as the HID report
// gives it. PTTActiveLow drives the PTT pin low to transmit (simpleusb's
// invertptt=1). COSActiveLow reads the carrier as present when the COS pin is
// low, which is simpleusb's carrierfrom=usb; COSActiveLow false reads it as
// present when the pin is high, which is carrierfrom=usbinvert, the SHARI's
// setting. chan_simpleusb.c computes its carrier the same way: the pin bit
// set reads as no signal for usb, and as a signal for usbinvert. The ASL
// documentation's "usb is active high" describes the COS line as the radio
// drives it, ahead of the interface's input stage, not the pin itself.
type Interface struct {
	// Preset is the preset it came from (never PresetAuto).
	Preset Preset `json:"preset"`
	// Audio is true when there is a sound chip to open at all.
	Audio bool `json:"audio"`
	// PTTPin is the GPIO (1 to 4) that keys the radio; 0 for none.
	PTTPin int `json:"pttPin"`
	// PTTActiveLow drives the pin low to transmit.
	PTTActiveLow bool `json:"pttActiveLow"`
	// COS is the carrier source: none, always, or gpio1 to gpio4.
	COS Source `json:"cos"`
	// COSActiveLow reads the carrier as present when the pin is low
	// (carrierfrom=usb); false is present when high (usbinvert).
	COSActiveLow bool `json:"cosActiveLow"`
	// CTCSS is the tone-detect source: none or gpio1 to gpio4. With a pin,
	// the carrier needs both COS and CTCSS present.
	CTCSS          Source `json:"ctcss"`
	CTCSSActiveLow bool   `json:"ctcssActiveLow"`
	// COSLED is the GPIO (1 to 4) of a carrier LED the node lights while the
	// receiver hears a carrier (the SHARI's yellow LED, GPIO4); 0 for none.
	COSLED int `json:"cosLed,omitempty"`
	// DefaultRxBoostOff is true when a new station on the preset starts with
	// the sound chip's receive boost off (the SA818 boards: the vendor manuals
	// all set RX Boost to disabled).
	DefaultRxBoostOff bool `json:"defaultRxBoostOff,omitempty"`
	// SA818 is true when the interface has an SA818 module the node
	// programs. Otherwise the frequency and tones are set on the radio.
	SA818 bool `json:"sa818"`
	// SA818Port is how the node reaches the SA818: "usb" (the CH340 USB
	// serial bridge), "uart" (the Pi's own serial port), "auto" (the bridge
	// when one is plugged in, else the UART) or a /dev path. Empty means usb.
	SA818Port string `json:"sa818Port,omitempty"`
	// K4H818 is true when the interface has a K4H818 module the node
	// programs. K4H818Port is its serial port, the
	// same choices as SA818Port, and K4H818Reset how the node resets it:
	// "dtr" (the USB adapter), "gpio19" (the PiHat) or "auto" (dtr on a USB
	// port, gpio19 on the Pi's UART).
	K4H818      bool   `json:"k4h818,omitempty"`
	K4H818Port  string `json:"k4h818Port,omitempty"`
	K4H818Reset string `json:"k4h818Reset,omitempty"`
}

// PresetInfo describes one preset for the pickers.
type PresetInfo struct {
	Name        Preset `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Group is the picker group the preset is listed under ("SA818 radio
	// board"); empty for the others.
	Group string `json:"group,omitempty"`
	// Defaults are the settings the preset fills in.
	Defaults Interface `json:"defaults"`
}

// shariDefaults are the SHARI's settings, which the SA818 board presets share:
// PTT on GPIO3 (not inverted), the carrier from GPIO2 (volume down) present
// when the pin is high (usbinvert), no CTCSS input, the SA818 programmed, the
// receive boost off unless the station says otherwise.
func shariDefaults(p Preset, port string) Interface {
	return Interface{Preset: p, Audio: true, PTTPin: 3, COS: cm108.SourceGPIO2, CTCSS: cm108.SourceNone, SA818: true, SA818Port: port, DefaultRxBoostOff: true}
}

// k4h818Defaults are the K4H818 boards' sound chip settings (the vendor's
// answer, docs/K4H818.md section 8, question 14): PTT on GPIO3, the carrier
// (COS) from the CM108's volume-down input (GPIO2); the tone detect (CSS)
// is on its volume-up input (GPIO1). The module's pins go low on a signal,
// as the SA818's squelch output does, and the SHARI wires that output
// straight to volume-down and reads it as carrierfrom=usbinvert (COSActiveLow
// false here: the HID bit is set while the pin is pulled low). The RevK
// boards are SHARI boards with the K4H818 in the SA818's place, so the
// presets read COS the same way; the vendor has not confirmed the wiring. A
// carrier read the wrong way round keys the network until the timeout, the
// worst way to be wrong. The tone detect is not read by default: ANDed with the carrier, a
// tone detect of unknown level (with no receive tone set, say) could make
// the node deaf. The operator can set it to GPIO1 and flip either one. There
// is no carrier LED: the module lights its own COS and CSS LEDs (ASL3 setup
// outline, pp. 4-6).
func k4h818Defaults(p Preset, port, reset string) Interface {
	in := shariDefaults(p, "")
	in.SA818, in.SA818Port = false, ""
	in.COS, in.COSActiveLow = cm108.SourceGPIO2, false
	in.CTCSS, in.CTCSSActiveLow = cm108.SourceNone, false
	in.K4H818, in.K4H818Port, in.K4H818Reset = true, port, reset
	return in
}

// K4H818Untested reports whether in is a K4H818 board nobody has tried: the
// PiHat, which resets the module by GPIO 19 and talks to it over the Pi's own
// UART. The USB board (SHARI RevK PiX) works (docs/K4H818.md).
func (in Interface) K4H818Untested() bool { return in.Preset == PresetK4H818PiHat }

// shariLED is the SHARI boards' yellow COS LED: the sound chip's GPIO4.
const shariLED = 4

// withLED returns in with the carrier LED on GPIO n.
func withLED(in Interface, n int) Interface { in.COSLED = n; return in }

var presets = []PresetInfo{
	{
		Name:  PresetSHARIUSB,
		Title: "SHARI USB (Pi3/Pi4)",
		Group: SA818Group,
		Description: "The SHARI USB boards: the SHARI PiXX (Pi3U, Pi3V, Pi4U and Pi4V) and the SHARI USB. A CM108-family sound chip and an SA818 radio module, programmed over the board's USB serial bridge. " +
			"PTT on GPIO3, carrier from GPIO2 (volume down) present when high, no CTCSS input, yellow carrier light on GPIO4.",
		Defaults: withLED(shariDefaults(PresetSHARIUSB, sa818.PortUSB), shariLED),
	},
	{
		Name:  PresetSHARIPiHat,
		Title: "SHARI PiHat",
		Group: SA818Group,
		Description: "The SHARI PiHat, the SHARI PiHat Neo and the Unistorm and 52Pi case versions: the same sound chip wiring, with the radio module on the Raspberry Pi's own serial port. " +
			"The SHARI PiXX boards (Pi3U, Pi3V, Pi4U and Pi4V) are USB boards: pick SHARI USB for them. " +
			"The Pi's serial port must be switched over once (Prepare serial port, then a restart).",
		Defaults: withLED(shariDefaults(PresetSHARIPiHat, sa818.PortUART), shariLED),
	},
	{
		Name:  PresetSA818,
		Title: "Generic SA818 board",
		Group: SA818Group,
		Description: "Another CM108-family board with an SA818 module. It starts from the SHARI's settings; " +
			"choose the SA818's serial port and the carrier polarity to match the board.",
		Defaults: shariDefaults(PresetSA818, sa818.PortAuto),
	},
	{
		Name:  PresetK4H818USB,
		Title: "USB (SHARI RevK PiX)",
		Group: K4H818Group,
		Description: "Experimental. The SHARI RevK PiX USB boards (RevK Pi4, RevK Pi3/5) with a Kits 4 Hams K4H818 radio module instead of the SA818. The module is programmed over the board's USB serial adapter and reset by its DTR line. " +
			"PTT on GPIO3, carrier (COS) from GPIO2 (volume down), read the same way as on the SHARI boards. The module's tone detect is on GPIO1 (volume up) and is not read by default.",
		Defaults: k4h818Defaults(PresetK4H818USB, sa818.PortUSB, k4h818.ResetDTR),
	},
	{
		Name:  PresetK4H818PiHat,
		Title: "PiHat (SHARI RevK PiHat)",
		Group: K4H818Group,
		Description: "Experimental, untested on hardware. The SHARI RevK PiHat with a Kits 4 Hams K4H818 radio module on the Raspberry Pi's own serial port, reset by GPIO 19. " +
			"Pins and polarity as for the USB board (PTT GPIO3, COS GPIO2 read as on the SHARI, tone detect on GPIO1 not read by default). The Pi's serial port must be switched over once (Prepare serial port, then a restart).",
		Defaults: k4h818Defaults(PresetK4H818PiHat, sa818.PortUART, k4h818.ResetGPIO19),
	},
	{
		Name:  PresetURI,
		Title: "USB interface (URI-style)",
		Description: "A CM108 or CM119 USB interface wired to an external radio, such as a URI-style or RA-style board. " +
			"PTT on GPIO3, carrier from GPIO2 (volume down) present when low, no CTCSS input. " +
			"Set the frequency and tones on the radio.",
		Defaults: Interface{Preset: PresetURI, Audio: true, PTTPin: 3, COS: cm108.SourceGPIO2, COSActiveLow: true, CTCSS: cm108.SourceNone},
	},
	{
		Name:  PresetMMDVM,
		Title: "MMDVM hat",
		Description: "An MMDVM_HS hotspot hat on the Pi's serial port. " +
			"It passes calls between a DMR, YSF, NXDN or P25 radio and the active mode, and transmits once the callsign, DMR ID and frequencies are set.",
		Defaults: Interface{Preset: PresetMMDVM, COS: cm108.SourceNone, CTCSS: cm108.SourceNone},
	},
	{
		Name:        PresetNone,
		Title:       "None (radioless)",
		Description: "No radio. The node links modes with no audio to or from a radio.",
		Defaults:    Interface{Preset: PresetNone, COS: cm108.SourceNone, CTCSS: cm108.SourceNone},
	},
}

// Presets returns the presets in the order the pickers show them.
func Presets() []PresetInfo { return append([]PresetInfo(nil), presets...) }

// LookupPreset returns the preset called name.
// The legacy name "shari" finds the SHARI USB.
func LookupPreset(name Preset) (PresetInfo, bool) {
	name = Canonical(name)
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return PresetInfo{}, false
}

// Overrides are the settings an operator changed from the preset. A zero
// value (0, "", nil) keeps the preset's setting.
type Overrides struct {
	PTTPin         int
	PTTActiveLow   *bool
	COS            Source
	COSActiveLow   *bool
	CTCSS          Source
	CTCSSActiveLow *bool
	// SA818 forces SA818 programming on or off.
	SA818 *bool
	// SA818Port picks the SA818's serial port ("usb", "uart" or a /dev
	// path); empty and "auto" keep the preset's.
	SA818Port string
	// K4H818Port and K4H818Reset pick the K4H818's serial port and reset
	// method; empty and "auto" keep the preset's.
	K4H818Port  string
	K4H818Reset string
}

// Equal reports whether two override sets are the same.
func (o Overrides) Equal(p Overrides) bool {
	eq := func(a, b *bool) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	return o.PTTPin == p.PTTPin && o.COS == p.COS && o.CTCSS == p.CTCSS &&
		eq(o.PTTActiveLow, p.PTTActiveLow) && eq(o.COSActiveLow, p.COSActiveLow) &&
		eq(o.CTCSSActiveLow, p.CTCSSActiveLow) && eq(o.SA818, p.SA818) && o.SA818Port == p.SA818Port &&
		o.K4H818Port == p.K4H818Port && o.K4H818Reset == p.K4H818Reset
}

// Resolve applies overrides to a preset. PresetAuto resolves to the SHARI USB
// when shari is true (a SHARI was detected) and to none otherwise; see
// [ResolveAuto] for the other guesses. The legacy name "shari" is the SHARI
// USB. The none and mmdvm presets ignore overrides: there is no
// sound-chip interface to apply them to.
func Resolve(p Preset, ov Overrides, shari bool) (Interface, error) {
	auto := PresetNone
	if shari {
		auto = PresetSHARIUSB
	}
	return ResolveAuto(p, ov, auto)
}

// ResolveAuto applies overrides to a preset, with PresetAuto standing for
// auto (the detected guess; empty is none). An unknown preset or an
// impossible pin combination is an error. The none preset ignores
// overrides: there is no interface to apply them to.
func ResolveAuto(p Preset, ov Overrides, auto Preset) (Interface, error) {
	if p == PresetAuto {
		p = auto
		if p == PresetAuto {
			p = PresetNone
		}
	}
	p = Canonical(p)
	info, ok := LookupPreset(p)
	if !ok {
		return Interface{}, fmt.Errorf("unknown radio preset %q (use shari-usb, shari-pihat, sa818, k4h818-usb, k4h818-pihat, uri, mmdvm or none)", p)
	}
	in := info.Defaults
	if p == PresetNone || p == PresetMMDVM {
		return in, nil
	}
	if ov.PTTPin != 0 {
		in.PTTPin = ov.PTTPin
	}
	if ov.PTTActiveLow != nil {
		in.PTTActiveLow = *ov.PTTActiveLow
	}
	if ov.COS != "" {
		in.COS = ov.COS
	}
	if ov.COSActiveLow != nil {
		in.COSActiveLow = *ov.COSActiveLow
	}
	if ov.CTCSS != "" {
		in.CTCSS = ov.CTCSS
	}
	if ov.CTCSSActiveLow != nil {
		in.CTCSSActiveLow = *ov.CTCSSActiveLow
	}
	if ov.SA818 != nil {
		in.SA818 = *ov.SA818
	}
	if ov.SA818Port != "" && ov.SA818Port != sa818.PortAuto {
		in.SA818Port = ov.SA818Port
	}
	if in.K4H818 {
		if ov.K4H818Port != "" && ov.K4H818Port != sa818.PortAuto {
			in.K4H818Port = ov.K4H818Port
		}
		if ov.K4H818Reset != "" && ov.K4H818Reset != k4h818.ResetAuto {
			in.K4H818Reset = ov.K4H818Reset
		}
	}
	// The LED pin is the preset's; a pin the operator moved onto it wins.
	if in.COSLED != 0 && (in.COSLED == in.PTTPin || in.COSLED == in.COS.Pin() || in.COSLED == in.CTCSS.Pin()) {
		in.COSLED = 0
	}
	return in, in.Validate()
}

// Validate checks the pins.
func (in Interface) Validate() error {
	if !in.Audio {
		return nil
	}
	var errs []error
	if in.K4H818 && in.SA818 {
		errs = append(errs, errors.New("an interface cannot have both an SA818 and a K4H818 module"))
	}
	if in.K4H818 {
		if err := k4h818.CheckResetMethod(in.K4H818Reset); err != nil {
			errs = append(errs, err)
		}
	}
	if in.COSLED < 0 || in.COSLED > 4 {
		errs = append(errs, errors.New("COS LED pin must be GPIO1 to GPIO4"))
	}
	if in.PTTPin < 1 || in.PTTPin > 4 {
		errs = append(errs, errors.New("PTT pin must be GPIO1 to GPIO4"))
	}
	if !in.COS.Valid() {
		errs = append(errs, fmt.Errorf("COS source %q is not one of none, always, gpio1 to gpio4", in.COS))
	}
	if !in.CTCSS.Valid() || in.CTCSS == cm108.SourceAlways {
		errs = append(errs, fmt.Errorf("CTCSS source %q is not one of none, gpio1 to gpio4", in.CTCSS))
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	for _, s := range []struct {
		name string
		src  Source
	}{{"COS", in.COS}, {"CTCSS", in.CTCSS}} {
		if s.src.Pin() == in.PTTPin {
			errs = append(errs, fmt.Errorf("GPIO%d cannot be both the PTT output and the %s input", in.PTTPin, s.name))
		}
	}
	if in.COS.Pin() != 0 && in.COS == in.CTCSS {
		errs = append(errs, fmt.Errorf("COS and CTCSS cannot both use GPIO%d", in.COS.Pin()))
	}
	return errors.Join(errs...)
}

// Squelch returns the HID carrier decoding for the interface.
func (in Interface) Squelch() cm108.Squelch {
	return cm108.Squelch{COS: in.COS, COSActiveLow: in.COSActiveLow, CTCSS: in.CTCSS, CTCSSActiveLow: in.CTCSSActiveLow}
}
