package node

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// DefaultConfigPath is where the daemon keeps its config.
const DefaultConfigPath = "/etc/nodespot/node.json"

// ConfigVersion is the version written to new files. Version 2 added
// Connections; an older build refuses such a file (back up before going
// back), and Normalize turns a version 1 config into version 2 (see
// migrateConnections).
const ConfigVersion = 2

// Config is the node config file: the station and each mode's settings.
type Config struct {
	Version int                      `json:"version"`
	Station Station                  `json:"station"`
	Modes   map[string]mode.Settings `json:"modes,omitempty"`
	// Connections are the user-defined DMR+ connections, in display order.
	// Each is a mode of its own whose settings are Modes[ID]; the first one
	// of a node that ran before connections existed has the ID "dmr".
	Connections []mode.Connection `json:"connections,omitempty"`
	// DialPlan is what a DMR radio on an MMDVM hat dials: private-call codes
	// that switch modes and the unlink talkgroup. Empty is the default plan.
	// Saved unlink talkgroups of the older per-mode settings are moved here
	// when the config is loaded; dial prefixes are dropped.
	DialPlan mode.DialPlan `json:"dialPlan,omitzero"`
}

// Station is everything about the station that is not a mode.
type Station struct {
	// Callsign is the station callsign, sent in the ID and to the modes.
	Callsign string `json:"callsign,omitempty"`
	// DMRID and NXDNID are the optional station digital IDs (0 = unset).
	// A DMR, BM, TGIF or P25 mode uses DMRID, and NXDN uses NXDNID, when
	// its own ID setting is empty.
	DMRID  uint32 `json:"dmrId,omitempty"`
	NXDNID uint32 `json:"nxdnId,omitempty"`
	// ESSID is the station's ESSID, shared by every DMR network (BrandMeister
	// on its Homebrew connection, TGIF, DMR+) whatever the Timeslots: "" or
	// two digits, 01 to 99. The login (repeater) ID is the DMR ID * 100 +
	// ESSID, the plain DMR ID when it is empty. Per-mode ESSIDs of older
	// configs are moved here when the config is loaded (see migrateESSID); a
	// config with this can't be loaded by an older version.
	ESSID string `json:"essid,omitempty"`
	// ESSIDDuplexLegacy is the Duplex ESSID that dev builds saved. It is only
	// read: migrateESSID folds it into ESSID and clears it, so it is never
	// written.
	ESSIDDuplexLegacy string `json:"essidDuplex,omitempty"`
	// FallbackID is the source ID a bridged or cross-mode caller with no DMR
	// ID of their own carries to a DMR radio: "" or "station" (the node's
	// DMRID) or "zero" (0).
	FallbackID string `json:"fallbackId,omitempty"`
	// SingleMode turns background modes off: a mode switched away from
	// stops, as before 1.6.0. False keeps it running in the background (see
	// background.go). Unset is the board's default: off on a 32-bit board
	// (Is32Bit: single core, little memory), on elsewhere; see OneMode.
	SingleMode *bool       `json:"singleMode,omitempty"`
	Radio      RadioConfig `json:"radio"`
	ID         IDConfig    `json:"id"`
	// Active is the mode restored at boot. Its target is read from older
	// configs only (it seeds the mode's remembered tune); see Tune.
	Active *Selection `json:"active,omitempty"`
	// ActiveTS1 is the mode restored at boot on TS1 when the hat runs Split
	// (MMDVMConfig.Split); Active is then the mode on TS2. Unused otherwise.
	ActiveTS1 *Selection `json:"activeTs1,omitempty"`
	Advanced  Advanced   `json:"advanced"`
	// AudioTuned records that the receive audio was tuned (or the reminder
	// dismissed) for one radio interface. The node sets it; see AudioTuned.
	AudioTuned *AudioTuned `json:"audioTuned,omitempty"`
	// Display is the optional I2C OLED; see DisplayConfig.
	Display *DisplayConfig `json:"display,omitempty"`
}

// AudioTuned remembers that the node's receive audio has been tuned: by
// Auto-set, by setting the receive level by hand, by an admin dismissing the
// "tune your audio" reminder, or (for a config that predates this record) by
// an audio level already being stored. It belongs to one radio interface: when
// the detected interface or sound chip is another one, the node is untuned
// again, a dismissal included.
type AudioTuned struct {
	// At is when it was recorded (RFC 3339).
	At time.Time `json:"at"`
	// Interface identifies the hardware it was recorded for: the interface
	// preset in use and the sound chip's USB id, "shari-usb:0d8c:0012" (see
	// HardwareID). A record from before 1.0.6 says "shari:" and counts for
	// the SHARI USB.
	Interface string `json:"interface"`
	// Dismissed is true when an admin dismissed the reminder instead of tuning.
	Dismissed bool `json:"dismissed,omitempty"`
}

// HardwareID is the identity a tuning record is kept for: the interface
// preset in use and the USB id of the detected sound chip.
func HardwareID(i radio.Info) string {
	return string(i.Interface.Preset) + ":" + i.USBID
}

// Tuned reports whether the audio counts as tuned (or dismissed) for the
// hardware hw.
func (s Station) Tuned(hw string) bool {
	return s.AudioTuned != nil && canonicalHardwareID(s.AudioTuned.Interface) == canonicalHardwareID(hw)
}

// canonicalHardwareID reads the preset of a hardware id by its current name,
// so a record made with the legacy "shari" preset matches the SHARI USB.
func canonicalHardwareID(hw string) string {
	p, id, ok := strings.Cut(hw, ":")
	if !ok {
		return hw
	}
	return string(radio.Canonical(radio.Preset(p))) + ":" + id
}

// legacyTuned reports whether a config without an AudioTuned record shows the
// audio was set up already: any stored audio level (receive or transmit
// volume, receive boost on, a static gain or an AGC target). The boost off is
// not one: the first setup saves it (see newStationBoost).
func (s Station) legacyTuned() bool {
	r, a := s.Radio, s.Advanced
	return r.RxVolume != nil || r.TxVolume != nil || r.RxBoost != nil && *r.RxBoost ||
		a.RxGainDB != 0 || a.TxGainDB != 0 || a.RxAGCTarget != 0 || a.TxAGCTarget != 0 || a.AGCMax != 0
}

// Largest station digital IDs: DMR IDs are 24 bits, NXDN unit IDs 16 bits.
const (
	// FallbackIDStation and FallbackIDZero are the values of Station.FallbackID.
	FallbackIDStation = "station"
	FallbackIDZero    = "zero"

	MaxDMRID  = 0xFFFFFF
	MaxNXDNID = 0xFFFF
)

// Selection is a mode and, optionally, its target.
type Selection struct {
	Mode   string       `json:"mode"`
	Target *mode.Target `json:"target,omitempty"`
}

// RadioConfig is the radio: which USB interface preset it is, the pins of
// the sound chip and, when the interface has an SA818 module, its channel.
type RadioConfig struct {
	// Preset is "shari-usb", "shari-pihat", "sa818", "k4h818-usb", "k4h818-pihat", "uri", "mmdvm" or "none"; the
	// old "shari" is read as "shari-usb". Missing means the SA818 radio
	// board detection guesses, otherwise none (the behavior before presets
	// existed).
	Preset string `json:"preset,omitempty"`
	// FrequencyMHz is the simplex channel. 0 leaves the module as it is.
	// The channel settings (frequency, tone, squelch, bandwidth) apply
	// only to an interface with an SA818; otherwise they are set on the
	// radio itself.
	FrequencyMHz float64 `json:"frequencyMHz,omitempty"`
	// Tone is the CTCSS or DCS tone both ways: "" (none), "100.0", "D023N"
	// or "D023I".
	Tone string `json:"tone,omitempty"`
	// Squelch is the SA818 squelch level, 0 to 8 (default 4).
	Squelch *int `json:"squelch,omitempty"`
	// Narrow selects 12.5 kHz channels.
	Narrow bool `json:"narrow,omitempty"`
	// FMAudioHz is the highest sound of an Opus call an SA818 or K4H818
	// transmits: one of FMAudioLimits, or 0 for the usual telephone bandwidth
	// (docs/OPUS.md). Setting it turns the module's own (voice) low-pass off.
	// It is not used with Narrow on an SA818, nor with any other radio.
	// Versions before 1.9.12 refuse it, so it is only there when it is set.
	FMAudioHz int `json:"fmAudioHz,omitempty"`
	// RxVolume and TxVolume are the sound chip mixer positions, 0 to 1.
	RxVolume *float64 `json:"rxVolume,omitempty"`
	TxVolume *float64 `json:"txVolume,omitempty"`
	// The rest override single settings of the preset. PTTGPIO is the CM108
	// pin (1 to 4) that keys the radio. The active-low settings drive the
	// PTT pin low to transmit, or read the carrier or tone input as present
	// when its pin is low. COSSource is "none", "always" or "gpio1" to
	// "gpio4" (gpio2 is the volume-down input); CTCSSSource is "none" or
	// "gpio1" to "gpio4". SA818Enabled forces SA818 programming on or off.
	PTTGPIO        int    `json:"pttGpio,omitempty"`
	PTTActiveLow   *bool  `json:"pttActiveLow,omitempty"`
	COSSource      string `json:"cosSource,omitempty"`
	COSActiveLow   *bool  `json:"cosActiveLow,omitempty"`
	CTCSSSource    string `json:"ctcssSource,omitempty"`
	CTCSSActiveLow *bool  `json:"ctcssActiveLow,omitempty"`
	SA818Enabled   *bool  `json:"sa818,omitempty"`
	// SA818Port is the SA818's serial port: empty or "auto" lets the preset
	// decide, "usb" is the CH340 USB serial bridge, "uart" the Pi's serial
	// port (/dev/serial0, then ttyAMA0, then ttyS0), and a /dev path is used
	// as given.
	SA818Port string `json:"sa818Port,omitempty"`
	// RxBoost switches the sound chip's microphone boost on or off, when the
	// chip has the control (unset leaves it as it is).
	RxBoost *bool `json:"rxBoost,omitempty"`
	// SA818Filter is what the SA818's three audio filters are set to the next
	// time the module is programmed (the Program button, or a changed
	// channel). Unset is sa818.DefaultFilters: emphasis off, high-pass and
	// low-pass on. Saving it sends nothing.
	SA818Filter *SA818Filter `json:"sa818Filter,omitempty"`
	// SA818Volume is the SA818's volume, 1 to 8, sent when the module is
	// programmed. Unset is 8.
	SA818Volume *int `json:"sa818Volume,omitempty"`
	// SA818Tail is the SA818's tail tone: true opens it, false closes it.
	// Unset sends nothing and leaves the module's own setting.
	SA818Tail *bool `json:"sa818Tail,omitempty"`
	// MMDVM is the MMDVM modem, used with the mmdvm preset.
	MMDVM *MMDVMConfig `json:"mmdvm,omitempty"`
	// K4H818 is the K4H818 module of the K4H818 radio board presets.
	K4H818 *K4H818Config `json:"k4h818,omitempty"`
}

// SA818Filter is the SA818's three audio filters (AT+SETFILTER=emphasis,
// highPass,lowPass). true is "on" (the wire value 0; 1 bypasses the filter,
// see sa818.Filters). A nil flag is the default: emphasis off (flat audio),
// high-pass and low-pass on.
type SA818Filter struct {
	Emphasis *bool `json:"emphasis,omitempty"` // pre- and de-emphasis
	HighPass *bool `json:"highPass,omitempty"` // high-pass (removes sub-audible tones)
	LowPass  *bool `json:"lowPass,omitempty"`  // low-pass
}

// Filters returns the filter settings to program.
func (r RadioConfig) Filters() sa818.Filters {
	f := r.SA818Filter
	d := sa818.DefaultFilters()
	if f != nil {
		d = sa818.Filters{Emphasis: on(f.Emphasis, d.Emphasis), HighPass: on(f.HighPass, d.HighPass), LowPass: on(f.LowPass, d.LowPass)}
	}
	if r.FMAudioHz != 0 && !r.Narrow {
		d.LowPass = false // the node has one of its own, at FMAudioHz
	}
	return d
}

// FMAudioLimits are the choices of RadioConfig.FMAudioHz.
var FMAudioLimits = []int{5000, 5500, 6000}

// fmAudio is the FMAudioHz in effect on the interface in: 0 is the usual
// audio. Only for a module the node sets to a 25 kHz channel itself (the
// K4H818 has no other): of any other radio it knows neither the channel width
// nor the filters. An SA818 with no frequency set is not programmed, so its
// channel is not known either.
func (r RadioConfig) fmAudio(in radio.Interface) int {
	if in.K4H818 || in.SA818 && !r.Narrow && r.FrequencyMHz != 0 {
		return r.FMAudioHz
	}
	return 0
}

// Overrides are the preset overrides of r.
func (r RadioConfig) Overrides() radio.Overrides {
	return radio.Overrides{
		PTTPin: r.PTTGPIO, PTTActiveLow: r.PTTActiveLow,
		COS: radio.Source(r.COSSource), COSActiveLow: r.COSActiveLow,
		CTCSS: radio.Source(r.CTCSSSource), CTCSSActiveLow: r.CTCSSActiveLow,
		SA818: r.SA818Enabled, SA818Port: r.SA818Port,
		K4H818Port: r.K4H818.port(), K4H818Reset: r.K4H818.reset(),
	}
}

// Wiring is how the radio is opened: the parts of r that take effect only
// when the radio is opened again.
func (r RadioConfig) Wiring() radio.Config {
	return radio.Config{Preset: radio.Preset(r.Preset), Overrides: r.Overrides(), SA818Port: r.SA818Port,
		K4H818Port: r.K4H818.port(), K4H818Reset: r.K4H818.reset()}
}

// Interface resolves the preset and overrides. shari says whether a SHARI is
// detected, for a config with no preset (the SHARI USB).
func (r RadioConfig) Interface(shari bool) (radio.Interface, error) {
	return radio.Resolve(radio.Preset(r.Preset), r.Overrides(), shari)
}

// InterfaceFor resolves the preset and overrides, with auto the preset a
// config with no preset stands for (radio.Info.AutoPreset).
func (r RadioConfig) InterfaceFor(auto radio.Preset) (radio.Interface, error) {
	return radio.ResolveAuto(radio.Preset(r.Preset), r.Overrides(), auto)
}

// IDConfig is the station ID sent on the radio. It is never sent to a mode.
type IDConfig struct {
	// Enabled turns the ID on (the default) or off.
	Enabled *bool `json:"enabled,omitempty"`
	// IntervalS is the longest time from the first transmission to the ID,
	// at most 600 (the default).
	IntervalS int `json:"intervalS,omitempty"`
	// TailWindowS: within this long before the deadline, the ID rides the
	// tail of a transmission (default 60).
	TailWindowS int `json:"tailWindowS,omitempty"`
	// EndQuietS: the final ID plays after this long without transmitting
	// (default 60).
	EndQuietS int     `json:"endQuietS,omitempty"`
	WPM       int     `json:"wpm,omitempty"`     // CW speed (default 25)
	PitchHz   float64 `json:"pitchHz,omitempty"` // CW pitch (default 800)
	LevelDb   float64 `json:"levelDb,omitempty"` // CW level, dBFS (default -24)
	// VoiceFile is an optional 8 kHz mono WAV played instead of CW.
	VoiceFile string `json:"voiceFile,omitempty"`
}

// Advanced holds tuning most stations leave alone.
type Advanced struct {
	HangMS     int `json:"hangMs,omitempty"`     // transmitter hang (default 500)
	TxTimeoutS int `json:"txTimeoutS,omitempty"` // longest transmission either way (default 180)
	// AGC on the mode's audio for the radio (network to radio) and on the
	// radio's audio for the mode (radio to network), both on by default,
	// each with its own target level. AGCMax is shared.
	ModeAGC     *bool   `json:"modeAgc,omitempty"`
	RadioAGC    *bool   `json:"radioAgc,omitempty"`
	RxAGCTarget float64 `json:"rxAgcTargetDb,omitempty"` // radio to network, dBFS (default -22)
	TxAGCTarget float64 `json:"txAgcTargetDb,omitempty"` // network to radio, dBFS (default -22)
	AGCMax      float64 `json:"agcMaxDb,omitempty"`      // dB (default 18)
	// RxLevelDB (your radio on the network) and TxLevelDB (the network on
	// your radio) move the AGC target the node picks by mode (see
	// LevelPath), -6 to 6 dB. A set rxAgcTargetDb or txAgcTargetDb
	// overrides the pick and its offset.
	RxLevelDB float64 `json:"rxLevelDb,omitempty"`
	TxLevelDB float64 `json:"txLevelDb,omitempty"`
	// LevelTrimDB is the per-codec correction the guided audio test finds
	// (Audio Tuning): dB added to the radio to network AGC target of the
	// paths that use the codec (ambe, imbe, codec2, gsm, ulaw), -6 to 6, so
	// that what is sent after the codec reaches the path's target. Not set
	// by hand; empty when the test was not run. Ignored in a direction whose
	// target is set on the Audio tab (rxAgcTargetDb).
	LevelTrimDB map[string]float64 `json:"levelTrimDb,omitempty"`
	// LevelTunedAt is when the guided audio test last applied its levels
	// (RFC 3339); empty when it never did, or after the levels were reset.
	LevelTunedAt string `json:"levelTunedAt,omitempty"`
	// RxGainDB (radio to network) and TxGainDB (network to radio) are static
	// gains, -20 to 20 dB, applied before the AGC.
	RxGainDB float64 `json:"rxGainDb,omitempty"`
	TxGainDB float64 `json:"txGainDb,omitempty"`
	// FlatAudio says the radio's audio is flat (a data port or the
	// discriminator): the node then applies software two-way radio
	// pre-emphasis (6 dB per octave, as in simpleusb) to the audio to the radio
	// and the matching de-emphasis to the audio from it. Unset is automatic:
	// on for an SA818 whose own emphasis is off (the SHARI manual's setup),
	// off for any other radio, which has its own emphasis. See Flat. Not used
	// with a K4H818 (K4H818Config.softwareAudio).
	FlatAudio *bool `json:"flatAudio,omitempty"`
	// ListenEmphasis brightens what the browser hears with Listen on an
	// MMDVM hat or on a node with no radio: the two-way radio pre-emphasis (as
	// FlatAudio's) over their flat audio, so it sounds like an analog radio's
	// Listen. It never touches what goes on the air or to the network. Unset
	// is on; an analog radio ignores it.
	ListenEmphasis *bool `json:"listenEmphasis,omitempty"`
	// PLFilter is the ~300 Hz high-pass on the received audio that removes
	// sub-audible tones. Unset is automatic: on, unless the interface has an
	// SA818, whose own high-pass does the job. Not used with a K4H818, where it
	// is always on.
	PLFilter *bool `json:"plFilter,omitempty"`
	// WideAudio says there is no radio behind the USB sound device (uri
	// preset), so it runs at 48 kHz, both ways, on an AllStar link with Opus
	// (docs/OPUS.md). The node then never keys the device's PTT line and leaves
	// out FlatAudio and PLFilter. A radio always gets the 8 kHz audio.
	WideAudio bool `json:"wideAudio,omitempty"`
	// RxOnDelayMS is how long the carrier must stay present before a
	// received transmission counts (debounce); TxOffDelayMS is added to the
	// hang time.
	RxOnDelayMS  int `json:"rxOnDelayMs,omitempty"`
	TxOffDelayMS int `json:"txOffDelayMs,omitempty"`
	// TxOnDelayMS is the key-up delay: when the network keys the
	// transmitter, its audio waits this long after PTT so the transmitter
	// (and the squelch of the radios listening) is up before the first
	// word. Unset is DefaultTxOnDelay; 0 turns it off.
	TxOnDelayMS *int `json:"txOnDelayMs,omitempty"`
	// MD380 and MD380TimeoutMS were the place of the software vocoder before
	// 1.9. They are kept for going back to such a version.
	MD380          string `json:"md380,omitempty"`
	MD380TimeoutMS int    `json:"md380TimeoutMs,omitempty"`
	// Vocoder says whose encoders code AMBE: VocoderServer those of another
	// machine's AMBE server, at AMBEServer (host or host:port, port 2460 by
	// default), with AMBEServer2 or AMBEPort2 for timeslot 2 (neither: both
	// timeslots share the one); "" those of this machine's own AMBE server. VocoderUSB, a stick on
	// AMBEDevice at AMBEBaud, is from before 1.9 and now the same as "": this
	// machine's server took the stick over (ambeserver's config.Import).
	// VocoderNone, new in 1.9, is no encoder at all, or with a Vocoder2 that is
	// VocoderLocal or VocoderServer none for timeslot 1 only.
	Vocoder    string `json:"vocoder,omitempty"`
	AMBEDevice string `json:"ambeDevice,omitempty"`
	AMBEBaud   int    `json:"ambeBaud,omitempty"`
	AMBEServer string `json:"ambeServer,omitempty"`
	AMBEPort2  int    `json:"ambePort2,omitempty"`
	// AMBEServer2, new in 1.9.7, is another AMBE server for timeslot 2, as
	// AMBEServer. AMBEPort2 is not used with it.
	AMBEServer2 string `json:"ambeServer2,omitempty"`
	// AMBELocal is which of this machine's encoders codes, by its UDP port,
	// when Vocoder is ""; 0 is the first one.
	AMBELocal int `json:"ambeLocal,omitempty"`
	// Vocoder2 is what codes timeslot 2 when both timeslots are in use:
	// VocoderServer the encoder at AMBEServer2, or if that is not set the one
	// at AMBEServer with AMBEPort2 (0: its own port), VocoderLocal this
	// machine's at AMBELocal2, VocoderSame the one of timeslot 1, VocoderNone
	// (new in 1.9.7) none. "" is VocoderServer if Vocoder is, and else the first of
	// this machine's encoders that timeslot 1 does not have. Versions before
	// 1.9 refuse these, so they are only there when they are needed.
	Vocoder2   string `json:"vocoder2,omitempty"`
	AMBELocal2 int    `json:"ambeLocal2,omitempty"`
	// NoVocoder is the owner's word that no vocoder will be installed: the
	// web stops suggesting one. What needs a vocoder still does not work.
	NoVocoder bool `json:"noVocoder,omitempty"`
}

// Vocoder kinds (Advanced.Vocoder).
const (
	VocoderSoftware = ""
	VocoderUSB      = "usb"
	VocoderServer   = "server"
	VocoderNone     = "none"
	// For Advanced.Vocoder2 only:
	VocoderLocal = "local"
	VocoderSame  = "same"
)

// AMBEBauds are the serial speeds an AMBE-3000 stick may be set to.
var AMBEBauds = []int{230400, 460800, 921600}

// Defaults.
const (
	DefaultHang        = 500 * time.Millisecond
	DefaultTxTimeout   = 180 * time.Second
	DefaultTxOnDelay   = 500 * time.Millisecond
	DefaultIDInterval  = 600 * time.Second
	DefaultIDTail      = 60 * time.Second
	DefaultIDEndQuiet  = 60 * time.Second
	DefaultIDWPM       = 25
	DefaultIDPitchHz   = 800
	DefaultIDLevelDb   = -24
	DefaultAGCTargetDb = -22 // the AGC's own default; the node picks by mode (see LevelPath)
	DefaultAGCMaxDb    = 18
	DefaultSquelch     = 4

	MaxStaticGainDb = audio.MaxStaticGainDb // gain is -20 to +20 dB
	MaxRxOnDelayMS  = 1000
	MaxTxOffDelayMS = 2000
	MaxTxOnDelayMS  = 1000
)

func on(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

func secs(v int, def time.Duration) time.Duration {
	if v <= 0 {
		return def
	}
	return time.Duration(v) * time.Second
}

// IDOn reports whether the station ID is on.
func (c IDConfig) IDOn() bool { return on(c.Enabled, true) }

// Interval is the ID deadline after the first transmission.
func (c IDConfig) Interval() time.Duration { return secs(c.IntervalS, DefaultIDInterval) }

// TailWindow is how early the ID may ride a tail.
func (c IDConfig) TailWindow() time.Duration { return secs(c.TailWindowS, DefaultIDTail) }

// EndQuiet is the quiet time before the final ID.
func (c IDConfig) EndQuiet() time.Duration { return secs(c.EndQuietS, DefaultIDEndQuiet) }

// CW returns the CW options.
func (c IDConfig) CW() audio.CWOptions {
	o := audio.CWOptions{WPM: c.WPM, PitchHz: c.PitchHz, LevelDb: c.LevelDb}
	if o.WPM == 0 {
		o.WPM = DefaultIDWPM
	}
	if o.PitchHz == 0 {
		o.PitchHz = DefaultIDPitchHz
	}
	if o.LevelDb == 0 {
		o.LevelDb = DefaultIDLevelDb
	}
	return o
}

// Hang is the transmitter hang time.
func (a Advanced) Hang() time.Duration {
	if a.HangMS <= 0 {
		return DefaultHang
	}
	return time.Duration(a.HangMS) * time.Millisecond
}

// TxTimeout is the longest transmission.
func (a Advanced) TxTimeout() time.Duration { return secs(a.TxTimeoutS, DefaultTxTimeout) }

// UnmarshalJSON reads Advanced and migrates the keys of earlier builds, so
// their config files keep loading (the strict decoder would refuse them):
//   - "courtesyTone" (retired) is dropped;
//   - "agcTargetDb" (one target for both directions) sets "rxAgcTargetDb"
//     and "txAgcTargetDb" when those are absent;
//   - "preEmphasis" and "deEmphasis": either one true sets "flatAudio" true
//     (both false sets it false) when that is absent.
//
// The old keys are never written again: the next save has only the new ones.
func (a *Advanced) UnmarshalJSON(b []byte) error {
	type plain Advanced
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	migrated := false
	if _, ok := raw["courtesyTone"]; ok {
		delete(raw, "courtesyTone")
		migrated = true
	}
	if v, ok := raw["agcTargetDb"]; ok {
		delete(raw, "agcTargetDb")
		migrated = true
		for _, k := range []string{"rxAgcTargetDb", "txAgcTargetDb"} {
			if _, set := raw[k]; !set {
				raw[k] = v
			}
		}
	}
	flat, legacy := false, false
	for _, k := range []string{"preEmphasis", "deEmphasis"} {
		v, ok := raw[k]
		if !ok {
			continue
		}
		delete(raw, k)
		migrated = true
		var on bool
		if err := json.Unmarshal(v, &on); err != nil {
			return fmt.Errorf("advanced %s: %w", k, err)
		}
		flat, legacy = flat || on, true
	}
	// A retired switch was an explicit choice, off included: keep it explicit,
	// as unset is now automatic.
	if _, set := raw["flatAudio"]; legacy && !set {
		raw["flatAudio"] = json.RawMessage(strconv.FormatBool(flat))
	}
	if !migrated {
		return json.Unmarshal(b, (*plain)(a))
	}
	nb, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(nb, (*plain)(a))
}

// AGC returns the AGC parameters of each direction on path and which AGCs
// are on: rx is radio to network (RadioAGC), tx network to radio (ModeAGC).
func (a Advanced) AGC(path LevelPath) (rx, tx audio.AGCParams, modeOn, radioOn bool) {
	return a.AGCFor(path, "")
}

// AGCFor is AGC for the path of a mode that uses codec ("" for none): the
// radio to network target also takes the codec's level trim.
func (a Advanced) AGCFor(path LevelPath, codec string) (rx, tx audio.AGCParams, modeOn, radioOn bool) {
	max := a.AGCMax
	if max == 0 {
		max = DefaultAGCMaxDb
	}
	l := a.LevelsFor(path, codec)
	rx = audio.AGCParams{TargetDb: l.RxTargetDb, MaxGainDb: max}.Clamp()
	tx = audio.AGCParams{TargetDb: l.TxTargetDb, MaxGainDb: max}.Clamp()
	return rx, tx, on(a.ModeAGC, true), on(a.RadioAGC, true)
}

// PL reports whether the PL (sub-audible tone) high-pass is on. sa818 says
// the interface has an SA818, which has its own high-pass: unset is then off.
func (a Advanced) PL(sa818 bool) bool { return on(a.PLFilter, !sa818) }

// Flat reports whether the software pre- and de-emphasis is on. sa818 says
// the interface has an SA818 and sa818Emphasis that the module's own emphasis
// is on (RadioConfig.Filters().Emphasis). Unset is on only for an SA818 whose
// own emphasis is off: with it on, the audio would get emphasis twice. Any
// other radio has its own emphasis, so unset is off there.
func (a Advanced) Flat(sa818, sa818Emphasis bool) bool {
	return on(a.FlatAudio, sa818 && !sa818Emphasis)
}

// ListenEmph reports whether Listen on an MMDVM hat is brightened (unset: on).
func (a Advanced) ListenEmph() bool { return on(a.ListenEmphasis, true) }

// RxOnDelay is the carrier debounce.
func (a Advanced) RxOnDelay() time.Duration { return time.Duration(a.RxOnDelayMS) * time.Millisecond }

// TxOnDelay is the key-up delay before network audio plays.
func (a Advanced) TxOnDelay() time.Duration {
	if a.TxOnDelayMS == nil {
		return DefaultTxOnDelay
	}
	return time.Duration(*a.TxOnDelayMS) * time.Millisecond
}

// TxOffDelay is the extra transmitter tail added to the hang time.
func (a Advanced) TxOffDelay() time.Duration { return time.Duration(a.TxOffDelayMS) * time.Millisecond }

// SquelchLevel is the SA818 squelch.
func (r RadioConfig) SquelchLevel() int {
	if r.Squelch == nil {
		return DefaultSquelch
	}
	return *r.Squelch
}

var (
	callRE = regexp.MustCompile(`^[A-Z0-9]{1,3}[0-9][A-Z0-9]{0,4}[A-Z](/[A-Z0-9]{1,4})?$`)
	dcsRE  = regexp.MustCompile(`^D([0-7]{3})([NI])$`)
)

// ValidCallsign reports whether s looks like an amateur callsign.
func ValidCallsign(s string) bool { return callRE.MatchString(strings.ToUpper(s)) }

// ParseTone parses the tone setting.
func ParseTone(s string) (sa818.Tone, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || s == "NONE" {
		return sa818.Tone{}, nil
	}
	if m := dcsRE.FindStringSubmatch(s); m != nil {
		code, _ := strconv.Atoi(m[1])
		return sa818.Tone{Kind: sa818.ToneDCS, DCSCode: code, DCSInverted: m[2] == "I"}, nil
	}
	hz, err := strconv.ParseFloat(s, 64)
	if err == nil {
		for _, t := range sa818.CTCSSTones() {
			if t == hz {
				return sa818.Tone{Kind: sa818.ToneCTCSS, CTCSSHz: hz}, nil
			}
		}
	}
	return sa818.Tone{}, fmt.Errorf("tone %q is not a standard CTCSS tone (such as 100.0) or DCS code (such as D023N)", s)
}

// SA818 returns the module settings for the radio config.
func (r RadioConfig) SA818() (sa818.Settings, error) {
	s := sa818.DefaultSettings()
	if r.FrequencyMHz == 0 {
		return s, errors.New("no frequency set")
	}
	t, err := ParseTone(r.Tone)
	if err != nil {
		return s, err
	}
	s.RxMHz, s.TxMHz = r.FrequencyMHz, r.FrequencyMHz
	s.RxTone, s.TxTone = t, t
	s.Squelch = r.SquelchLevel()
	s.Filters = r.Filters()
	if r.SA818Volume != nil {
		s.Volume = *r.SA818Volume
	}
	if r.SA818Tail != nil {
		s.Tail = ptrTo(*r.SA818Tail)
	}
	if r.Narrow {
		s.Bandwidth = sa818.Narrow
	}
	return s, s.Validate()
}

// Normalize cleans up what the operator typed.
func (c *Config) Normalize() {
	c.migrateConnections()
	if c.Version == 0 {
		c.Version = ConfigVersion
	}
	c.Station.Callsign = strings.ToUpper(strings.TrimSpace(c.Station.Callsign))
	r := &c.Station.Radio
	for _, s := range []*string{&r.Preset, &r.COSSource, &r.CTCSSSource} {
		*s = strings.ToLower(strings.TrimSpace(*s))
	}
	if r.MMDVM != nil {
		r.MMDVM.Device = strings.TrimSpace(r.MMDVM.Device)
		r.MMDVM.LegacySlot1, r.MMDVM.LegacySlot2 = nil, nil
		if v := r.MMDVM.LevelerTargetDb; v != nil && *v == DefaultLevelerTargetDb {
			r.MMDVM.LevelerTargetDb = nil // the default is not written
		}
	}
	c.Station.ESSID = dv.NormalizeESSID(c.Station.ESSID)
	c.Station.ESSIDDuplexLegacy = dv.NormalizeESSID(c.Station.ESSIDDuplexLegacy)
	c.migrateESSID()
	c.Station.Display.normalize()
	c.Station.Advanced.normalizeTrim()
	// The legacy preset "shari" is kept as it is (it reads as shari-usb), so
	// an older nodespot can still load the file.
	r.SA818Port = sa818.NormalizePortChoice(r.SA818Port)
	if a := c.Station.Active; a != nil {
		a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
		if a.Mode == "" {
			c.Station.Active = nil
		}
	}
	if a := c.Station.ActiveTS1; a != nil {
		a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
		if a.Mode == "" || !r.splitSet() {
			c.Station.ActiveTS1 = nil
		}
	}
	for k, s := range c.Modes {
		// The FreeSTAR Selfcare password setting was retired: drop it from configs that have it.
		if _, ok := s.Values["selfcare_pass"]; ok {
			delete(s.Values, "selfcare_pass")
			slog.Info("config: dropped the retired Selfcare password setting (FreeSTAR Selfcare is not supported)", "mode", k)
		}
		if nk := strings.ToLower(strings.TrimSpace(k)); nk != k {
			delete(c.Modes, k)
			c.Modes[nk] = s
		}
	}
	// A DMR+ dashboard token typed in Extra network options (before it had
	// its own setting) moves to its setting, where it is kept secret.
	for k, s := range c.Modes {
		if !mode.IsDMRPlus(k) {
			continue
		}
		if ns, ok := dv.MigrateDashboardToken(s); ok {
			c.Modes[k] = ns
			slog.Info("config: moved the IPSC3 dashboard token from Extra network options to its own setting", "mode", k)
		}
	}
	// The per-mode DMR unlink talkgroup of earlier builds is (the dial prefix is dropped)
	// node-wide now: carried over once.
	c.DialPlan.MigrateLegacy(c.Modes)
	c.DialPlan = c.DialPlan.Compact()
	c.syncConnectionCodes()
}

// Validate checks the config and reports every problem in plain words.
func (c *Config) Validate() error {
	var errs []error
	st := c.Station
	if st.Callsign != "" && !ValidCallsign(st.Callsign) {
		errs = append(errs, fmt.Errorf("station callsign %q does not look like a callsign", st.Callsign))
	}
	if st.DMRID > MaxDMRID {
		errs = append(errs, fmt.Errorf("station DMR ID %d must be 1 to %d", st.DMRID, MaxDMRID))
	}
	if _, err := dv.ParseESSID(st.ESSID); err != nil {
		errs = append(errs, fmt.Errorf("station %w", err))
	}
	if st.FallbackID != "" && st.FallbackID != FallbackIDStation && st.FallbackID != FallbackIDZero {
		errs = append(errs, fmt.Errorf("station ID for callers without a DMR ID %q must be %q or %q", st.FallbackID, FallbackIDStation, FallbackIDZero))
	}
	if st.NXDNID > MaxNXDNID {
		errs = append(errs, fmt.Errorf("station NXDN ID %d must be 1 to %d", st.NXDNID, MaxNXDNID))
	}
	r := st.Radio
	if r.FrequencyMHz != 0 {
		if _, err := r.SA818(); err != nil {
			errs = append(errs, fmt.Errorf("radio: %w", err))
		}
	} else if _, err := ParseTone(r.Tone); err != nil {
		errs = append(errs, fmt.Errorf("radio: %w", err))
	}
	if r.FMAudioHz != 0 && !slices.Contains(FMAudioLimits, r.FMAudioHz) {
		errs = append(errs, errors.New("radio: FM audio bandwidth must be 5000, 5500 or 6000 Hz"))
	}
	if r.Squelch != nil && (*r.Squelch < 0 || *r.Squelch > 8) {
		errs = append(errs, errors.New("radio: squelch must be 0 to 8"))
	}
	if r.SA818Volume != nil && (*r.SA818Volume < 1 || *r.SA818Volume > 8) {
		errs = append(errs, errors.New("radio: SA818 volume must be 1 to 8"))
	}
	for name, v := range map[string]*float64{"receive volume": r.RxVolume, "transmit volume": r.TxVolume} {
		if v != nil && (*v < 0 || *v > 1) {
			errs = append(errs, fmt.Errorf("radio: %s must be 0 to 1", name))
		}
	}
	errs = append(errs, r.MMDVM.validate()...)
	errs = append(errs, r.K4H818.validate()...)
	errs = append(errs, st.Display.validate(&st.Radio)...)
	if r.PTTGPIO < 0 || r.PTTGPIO > 4 {
		errs = append(errs, errors.New("radio: PTT GPIO must be 1 to 4"))
	} else if _, err := r.Interface(true); err != nil {
		errs = append(errs, fmt.Errorf("radio: %w", err))
	}
	id := st.ID
	if id.IntervalS < 0 || id.IntervalS > 600 {
		errs = append(errs, errors.New("ID: interval must be at most 600 seconds (10 minutes)"))
	}
	if id.TailWindowS < 0 || id.TailWindowS > 600 {
		errs = append(errs, errors.New("ID: tail window must be at most 600 seconds"))
	}
	if id.EndQuietS < 0 || id.EndQuietS > 600 {
		errs = append(errs, errors.New("ID: quiet time must be at most 600 seconds"))
	}
	if id.WPM != 0 && (id.WPM < 5 || id.WPM > 60) {
		errs = append(errs, errors.New("ID: CW speed must be 5 to 60 WPM"))
	}
	if id.PitchHz != 0 && (id.PitchHz < 200 || id.PitchHz > 2000) {
		errs = append(errs, errors.New("ID: CW pitch must be 200 to 2000 Hz"))
	}
	if id.LevelDb > 0 || id.LevelDb < -60 {
		errs = append(errs, errors.New("ID: level must be -60 to 0 dBFS"))
	}
	if id.VoiceFile != "" && !filepath.IsAbs(id.VoiceFile) {
		errs = append(errs, errors.New("ID: voice file must be an absolute path"))
	}
	a := st.Advanced
	if a.HangMS < 0 || a.HangMS > 10000 {
		errs = append(errs, errors.New("hang time must be 0 to 10000 ms"))
	}
	if a.TxTimeoutS < 0 || a.TxTimeoutS > 1800 {
		errs = append(errs, errors.New("transmit timeout must be at most 1800 seconds"))
	}
	for name, v := range map[string]float64{"radio to network": a.RxAGCTarget, "network to radio": a.TxAGCTarget} {
		if v != 0 && (math.IsNaN(v) || v < audio.MinTargetDb || v > audio.MaxTargetDb) {
			errs = append(errs, fmt.Errorf("AGC: %s target must be %d to %d dBFS", name, audio.MinTargetDb, audio.MaxTargetDb))
		}
	}
	for name, v := range map[string]float64{"your radio on the network": a.RxLevelDB, "the network on your radio": a.TxLevelDB} {
		if math.IsNaN(v) || v < -MaxLevelOffsetDb || v > MaxLevelOffsetDb {
			errs = append(errs, fmt.Errorf("audio: level of %s must be -%d to %d dB", name, MaxLevelOffsetDb, MaxLevelOffsetDb))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(a.LevelTrimDB)) {
		v := a.LevelTrimDB[k]
		switch {
		case !slices.Contains(TrimCodecs, k):
			errs = append(errs, fmt.Errorf("audio: level trim for %q: the codec must be one of %s", k, strings.Join(TrimCodecs, ", ")))
		case math.IsNaN(v) || v < -MaxTrimDb || v > MaxTrimDb:
			errs = append(errs, fmt.Errorf("audio: level trim for %s must be -%d to %d dB", k, MaxTrimDb, MaxTrimDb))
		}
	}
	if a.LevelTunedAt != "" {
		if _, err := time.Parse(time.RFC3339, a.LevelTunedAt); err != nil {
			errs = append(errs, errors.New("audio: levelTunedAt must be a time in RFC 3339 format"))
		}
	}
	if a.AGCMax < 0 || a.AGCMax > audio.MaxGainLimitDb {
		errs = append(errs, fmt.Errorf("AGC: maximum gain must be 0 to %d dB", audio.MaxGainLimitDb))
	}
	for name, v := range map[string]float64{"receive gain": a.RxGainDB, "transmit gain": a.TxGainDB} {
		if math.IsNaN(v) || v < -MaxStaticGainDb || v > MaxStaticGainDb {
			errs = append(errs, fmt.Errorf("audio: %s must be -%d to %d dB", name, MaxStaticGainDb, MaxStaticGainDb))
		}
	}
	if a.RxOnDelayMS < 0 || a.RxOnDelayMS > MaxRxOnDelayMS {
		errs = append(errs, fmt.Errorf("audio: receive-on delay must be 0 to %d ms", MaxRxOnDelayMS))
	}
	if a.TxOffDelayMS < 0 || a.TxOffDelayMS > MaxTxOffDelayMS {
		errs = append(errs, fmt.Errorf("audio: transmit-off delay must be 0 to %d ms", MaxTxOffDelayMS))
	}
	if a.TxOnDelayMS != nil && (*a.TxOnDelayMS < 0 || *a.TxOnDelayMS > MaxTxOnDelayMS) {
		errs = append(errs, fmt.Errorf("audio: key-up delay must be 0 to %d ms", MaxTxOnDelayMS))
	}
	errs = append(errs, a.checkVocoder()...)
	errs = append(errs, c.checkConnections()...)
	if st.Active != nil {
		if _, ok := c.Spec(st.Active.Mode); !ok {
			errs = append(errs, fmt.Errorf("active mode %q is not a known mode", st.Active.Mode))
		}
	}
	if a := st.ActiveTS1; a != nil {
		if _, ok := c.Spec(a.Mode); !ok {
			errs = append(errs, fmt.Errorf("TS1 mode %q is not a known mode", a.Mode))
		} else if st.Active != nil && st.Active.Mode == a.Mode {
			errs = append(errs, fmt.Errorf("%s cannot run on both timeslots", a.Mode))
		}
	}
	for _, e := range c.DialPlan.ValidateFor(c.Connections) {
		errs = append(errs, fmt.Errorf("dial plan: %w", e))
	}
	names := make([]string, 0, len(c.Modes))
	for n := range c.Modes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sp, ok := c.Spec(n)
		if !ok {
			errs = append(errs, fmt.Errorf("mode %q is not a known mode", n))
			continue
		}
		if err := sp.CheckSaved(mode.Env{Callsign: st.Callsign, DMRID: st.DMRID, NXDNID: st.NXDNID}, c.Modes[n]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// OneMode reports whether the node runs one mode at a time: SingleMode when
// it is set, else true on a 32-bit board only. Background modes cost a
// network connection each and the voice they receive is still parsed, too
// much to turn on unasked on a single-core board such as the Pi Zero W.
func (s Station) OneMode() bool {
	if s.SingleMode != nil {
		return *s.SingleMode
	}
	return Is32Bit
}

// Clone returns a deep copy (through JSON, which is the file format).
func (c *Config) Clone() *Config {
	b, err := json.Marshal(c)
	if err != nil {
		panic(err) // the types always marshal
	}
	var out Config
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	if out.Modes == nil {
		out.Modes = map[string]mode.Settings{}
	}
	return &out
}

// LoadConfig reads path. A missing or empty file is a first boot: it
// returns an empty config and no error.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(strings.TrimSpace(string(b))) == 0) {
		return &Config{Version: ConfigVersion, Modes: map[string]mode.Settings{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if c.Version > ConfigVersion {
		return nil, fmt.Errorf("config %s: version %d is newer than this node (%d)", path, c.Version, ConfigVersion)
	}
	if c.Modes == nil {
		c.Modes = map[string]mode.Settings{}
	}
	if c.DialPlan.TalkTG == nil && c.DialPlan.UnlinkTG == mode.DefaultTalkTG {
		// A plan saved before talk-through existed: its unlink talkgroup
		// is the new default talk-through one, so talk-through stays off.
		c.DialPlan.TalkTG = ptrTo(uint32(0))
		slog.Info("dial plan: the unlink talkgroup is "+strconv.Itoa(mode.DefaultTalkTG)+", so talk-through is off (set a talk-through talkgroup in the dial plan to turn it on)", "unlinkTg", c.DialPlan.UnlinkTG)
	}
	if m := c.Station.Radio.MMDVM; m != nil && m.HatMode == HatDStar && !m.ExperimentalModes {
		m.HatMode = ""
		slog.Warn("config: the D-Star hat mode needs the Experimental modes setting, which is off: the hat runs DMR")
	}
	c.Normalize()
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &c, nil
}

// SaveConfig writes c to path atomically with mode 0600.
func SaveConfig(path string, c *Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	b = append(b, '\n')
	return writeFileAtomic(path, b)
}

func ptrTo[T any](v T) *T { return &v }
