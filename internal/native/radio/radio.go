package radio

import (
	"errors"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// Frame is one 20 ms frame of 8 kHz mono PCM, the shared audio contract.
type Frame = audio.Frame

// ErrNoRadio is returned by Open when no supported interface is plugged in.
// A caller that wants a radioless node falls back to [NewFake].
var ErrNoRadio = errors.New("radio: no supported radio interface found")

// Levels is a snapshot of the audio levels and device health.
type Levels struct {
	// CaptureVolume and PlaybackVolume are the sound chip's mixer positions,
	// 0 to 1. They are -1 when the chip has no such control.
	CaptureVolume  float64
	PlaybackVolume float64
	// CaptureSteps and PlaybackSteps are the number of hardware steps of
	// each control above its lowest, so it has Steps+1 positions; 0 when the
	// chip has no such control. CaptureStep and PlaybackStep are the
	// position, 0..Steps, and CaptureDb and PlaybackDb the gain there in dB
	// (nil when the control has no dB information). The volumes above are
	// Step/Steps, so a slider on the steps never moves by itself.
	CaptureSteps, CaptureStep   int
	CaptureDb                   *float64
	PlaybackSteps, PlaybackStep int
	PlaybackDb                  *float64
	// CaptureDbs is the gain of every capture step (NaN where unknown),
	// nil without dB information. The node uses it to pick a step; it is
	// not part of the API.
	CaptureDbs []float64 `json:"-"`
	// BoostAvailable says the sound chip has a microphone boost control, and
	// Boost whether it is on.
	BoostAvailable, Boost bool
	// BoostAGC is true when that control is the CM108 family's "Auto Gain
	// Control" switch. The versions before 1.7.28 and 1.8.6 did not know it as
	// the boost and left it as it was, so a node set up with one of them may
	// have its levels tuned with the boost on. Not part of the API.
	BoostAGC bool `json:"-"`
	// Rx and Tx meter the audio from and to the radio.
	Rx, Tx audio.Reading
	// DroppedRx counts captured frames the consumer was too slow to take;
	// DroppedTx counts frames Play discarded because the device queue was full.
	DroppedRx, DroppedTx uint64
	// Xruns counts device overruns and underruns that were recovered.
	Xruns uint64
}

// PlayXrunner is implemented by a [Radio] that counts how often its sound chip
// ran out of audio to play (a part of Levels.Xruns, cheap to read).
type PlayXrunner interface{ PlayXruns() uint64 }

// ErrNoBoost is returned by SetBoost when the sound chip has no boost control.
var ErrNoBoost = errors.New("radio: the sound chip has no microphone boost control")

// Booster is implemented by a [Radio] that can switch the receive (microphone)
// boost of its sound chip. Levels says whether the chip has the control.
type Booster interface {
	SetBoost(on bool) error
}

// COSLEDer is implemented by a [Radio] that can light a carrier LED (a GPIO
// of the sound chip, see Interface.COSLED). SetCOSLED does nothing when the
// interface has no LED.
type COSLEDer interface {
	SetCOSLED(on bool) error
}

// Radio is the interface to a radio, real or fake.
type Radio interface {
	// Capture returns the received audio, one frame per 20 ms. The channel is
	// closed by Close. A consumer that falls behind loses the newest frames.
	Capture() <-chan audio.Sound
	// Play queues a frame for transmit audio. It never blocks; frames are
	// dropped (and counted) if the device cannot keep up.
	Play(audio.Sound)
	// SetPTT keys or unkeys the transmitter. Unkeying also discards queued
	// audio.
	SetPTT(on bool) error
	// PTT reports the last state set.
	PTT() bool
	// COS delivers every debounced change of the carrier-operated squelch:
	// true when a signal opens the squelch. The channel is closed by Close.
	COS() <-chan bool
	// Carrier reports the current debounced COS state.
	Carrier() bool
	// Levels returns the current levels.
	Levels() Levels
	// SetVolumes sets the sound chip's capture and playback mixer, 0 to 1.
	SetVolumes(capture, playback float64) error
	// Close unkeys, stops the audio and releases the hardware.
	Close() error
}

// WideRadio is implemented by a [Radio] whose sound chip can also hand over
// and take audio at the 48 kHz it runs at.
type WideRadio interface {
	// SetWide gives Capture's audio a 48 kHz side (rx) and makes Play use the
	// one it gets (tx). Until then there is only 8 kHz.
	SetWide(rx, tx bool)
}

// Config tells Open what to use. The zero value detects everything: a SHARI
// is used with the SHARI preset, and without one the node has no radio.
type Config struct {
	// SysRoot and DevRoot default to /sys and /dev; tests point them at a
	// fake tree.
	SysRoot, DevRoot string
	// BusPath selects one USB sound chip when several are plugged in.
	BusPath string

	// Preset picks the interface settings; the empty preset means the SHARI
	// when one is detected, otherwise none. Overrides change single
	// settings of the preset.
	Preset    Preset
	Overrides Overrides

	// InitialVolumes, when not nil, sets the sound chip mixer at Open.
	InitialVolumes *Volumes

	// SA818Port is the SA818's serial port: "usb", "uart", "auto", a /dev
	// path, or empty for the USB bridge. Open takes the port from the
	// resolved interface instead (Overrides.SA818Port picks it there);
	// ProgramSA818 uses this field. SA818StatePath is the file the applied
	// settings are saved to (default sa818.DefaultStatePath).
	SA818Port      string
	SA818StatePath string

	// K4H818Port and K4H818Reset are the K4H818's serial port (the same
	// choices as SA818Port) and reset method ("auto", "dtr", "gpio19"), for
	// RunK4H818. K4H818StatePath is its state file (default
	// k4h818.DefaultStatePath).
	K4H818Port      string
	K4H818Reset     string
	K4H818StatePath string

	// ProcRoot defaults to /proc (the kernel command line and the board
	// model); tests point it at a fake tree.
	ProcRoot string
	// ProbeSA818 replaces the UART probe (default sa818.Probe), for tests.
	ProbeSA818 func(path string) error
}

// Info says what Open found and how it set the interface up.
type Info struct {
	// Present is true when a real radio interface was opened. It is false
	// for the none preset, which runs the [Fake].
	Present bool `json:"present"`
	// Interface is the settings in use (the resolved preset and overrides).
	Interface Interface `json:"interface"`
	// Detected is true when a supported USB sound chip is plugged in,
	// whether or not the preset uses it. Chip, USBID, Product and BusPath
	// describe it.
	Detected bool   `json:"detected"`
	Chip     string `json:"chip,omitempty"`
	USBID    string `json:"usbId,omitempty"`
	Product  string `json:"product,omitempty"`
	BusPath  string `json:"busPath,omitempty"`
	// SHARI is true when the detected hardware looks like an SA818 radio
	// board: a CM108B chip, any supported chip beside the SA818's serial
	// bridge, or one with an SA818 answering on the Pi's UART. The name is
	// kept for API compatibility.
	SHARI bool `json:"shari"`
	// SerialBridge is true when the SA818's CH340 USB serial bridge is
	// plugged in.
	SerialBridge bool `json:"serialBridge,omitempty"`
	// Guess is the preset detection suggests (shari-usb, shari-pihat or
	// none); the automatic preset resolves to it. See AutoPreset.
	Guess Preset `json:"guess,omitempty"`
	// UART describes the Pi's serial port, when detection looked at it (a
	// Raspberry Pi with no USB serial bridge).
	UART *UARTInfo `json:"uart,omitempty"`
	// SA818Device is the serial device the SA818 is reached on with the
	// interface in use, and SA818DeviceError why none was found. Both are
	// empty without an SA818.
	SA818Device      string `json:"sa818Device,omitempty"`
	SA818DeviceError string `json:"sa818DeviceError,omitempty"`
	// K4H818Device is the serial device of the K4H818 and K4H818DeviceError
	// why none was found. Both are empty without a K4H818.
	K4H818Device      string `json:"k4h818Device,omitempty"`
	K4H818DeviceError string `json:"k4h818DeviceError,omitempty"`
}

// UARTInfo is what detection found on the Pi's serial port.
type UARTInfo struct {
	// Device is the device looked at (/dev/serial0, else ttyAMA0 or ttyS0)
	// and Target the UART serial0 points to ("ttyAMA0"), when known.
	Device string `json:"device"`
	Target string `json:"target,omitempty"`
	// Exists is false when the UART is not enabled (no device node).
	Exists bool `json:"exists"`
	// Console is the console= argument of the kernel command line that puts
	// a login console on the UART; empty when there is none.
	Console string `json:"console,omitempty"`
	// Probed is true when an AT+DMOCONNECT was sent, and Answered when an
	// SA818 replied. Reason says why it was not probed, or what went wrong.
	Probed   bool   `json:"probed"`
	Answered bool   `json:"answered"`
	Reason   string `json:"reason,omitempty"`
}

// AutoPreset is what the automatic preset stands for with this hardware: the
// guess, else the SHARI USB when the hardware looks like a SHARI, else none.
func (i Info) AutoPreset() Preset {
	switch {
	case i.Guess != "":
		return i.Guess
	case i.SHARI:
		return PresetSHARIUSB
	}
	return PresetNone
}

// Volumes is a pair of mixer positions, 0 to 1.
type Volumes struct{ Capture, Playback float64 }

func (c Config) statePath() string {
	if c.SA818StatePath != "" {
		return c.SA818StatePath
	}
	return sa818.DefaultStatePath
}

func (c Config) k4h818StatePath() string {
	if c.K4H818StatePath != "" {
		return c.K4H818StatePath
	}
	return k4h818.DefaultStatePath
}
