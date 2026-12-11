package radio

import (
	"errors"
	"fmt"

	"github.com/w1jar/nodespot/internal/native/radio/alsa"
	"github.com/w1jar/nodespot/internal/native/radio/cm108"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// Detect looks for a supported interface chip and says whether it looks like
// an SA818 radio board, and which. It never opens anything, so it does not
// probe the Pi's UART.
func Detect(cfg Config) (Info, error) { return detect(cfg, false) }

// detect is Detect; with probeUART, on a Raspberry Pi with a sound chip and
// no USB serial bridge, it sends one AT+DMOCONNECT to the Pi's UART (unless
// the console is on it) to tell a SHARI PiHat from a plain interface.
func detect(cfg Config, probeUART bool) (Info, error) {
	var info Info
	found, err := cm108.Discover(cfg.SysRoot, cfg.DevRoot, cfg.BusPath)
	if err != nil {
		if errors.Is(err, cm108.ErrNotFound) {
			return info, fmt.Errorf("%w: %v", ErrNoRadio, err)
		}
		return info, fmt.Errorf("radio: detect: %w", err)
	}
	info.Detected = true
	info.Chip, info.USBID, info.Product, info.BusPath = found.Chip, found.ID.String(), found.Product, found.BusPath
	_, serialErr := sa818.FindPort(cfg.SysRoot, cfg.DevRoot)
	info.SerialBridge = serialErr == nil
	if !info.SerialBridge {
		info.UART = cfg.inspectUART(probeUART)
	}
	info.Guess = guessPreset(info.Chip, info.SerialBridge, info.UART)
	info.SHARI = info.Guess != PresetNone
	return info, nil
}

func probeSA818(path string) error { return sa818.Probe(path, sa818.ProbeTimeout) }

// SA818Port resolves a port choice (see Config.SA818Port) to a device. It
// refuses a UART that carries the kernel console, so nothing is ever written
// to a login console.
func SA818Port(cfg Config, choice string) (sa818.ResolvedPort, error) {
	env := sa818.PortEnv{DevRoot: cfg.devRoot(), Exists: fileExists, Pi5: IsPi5(cfg.procRoot()),
		FindUSB: func() (string, error) { return sa818.FindPort(cfg.SysRoot, cfg.DevRoot) }}
	res, err := sa818.SelectPort(choice, env)
	if err != nil {
		return res, err
	}
	if res.Kind == sa818.KindUART {
		if c := cfg.uartConsole(res.Path); c != "" {
			return res, errors.New("Something else is using the serial port (a login screen). Press Prepare serial port to switch it over, then restart the Pi.")
		}
	}
	return res, nil
}

// Open detects the interface (USB sound chip, hidraw node, ALSA card), picks
// the settings of the preset and opens it. For the none preset (or no preset
// and no SHARI) it returns a [Fake] and Info.Present false. When the preset
// needs a sound chip and none is found, the error wraps [ErrNoRadio]; the Info
// is filled in either way. It does not program the SA818; see
// [ProgramSA818].
func Open(cfg Config) (Radio, Info, error) {
	info, derr := detect(cfg, cfg.Preset == PresetAuto)
	if derr != nil && !errors.Is(derr, ErrNoRadio) && cfg.Preset != PresetAuto && cfg.Preset != PresetNone && cfg.Preset != PresetMMDVM {
		return nil, info, derr
	}
	iface, err := ResolveAuto(cfg.Preset, cfg.Overrides, info.AutoPreset())
	if err != nil {
		return nil, info, fmt.Errorf("radio: %w", err)
	}
	info.Interface = iface
	if iface.SA818 {
		if res, err := SA818Port(cfg, iface.SA818Port); err != nil {
			info.SA818DeviceError = err.Error()
		} else {
			info.SA818Device = res.Path
		}
	}
	if iface.K4H818 {
		if res, err := SA818Port(cfg, iface.K4H818Port); err != nil {
			info.K4H818DeviceError = err.Error()
		} else {
			info.K4H818Device = res.Path
		}
	}
	if !iface.Audio {
		return NewFake(), info, nil
	}
	if !info.Detected {
		if derr == nil {
			derr = ErrNoRadio
		}
		return nil, info, derr
	}
	if !alsa.Supported {
		// 32-bit board: the node runs without a radio (see alsa.Supported).
		return nil, info, fmt.Errorf("%w: %v", ErrNoRadio, alsa.ErrUnsupported)
	}
	keyer, err := cm108.Open(cm108.Config{
		SysRoot: cfg.SysRoot, DevRoot: cfg.DevRoot, BusPath: info.BusPath,
		PTTGPIO: iface.PTTPin, PTTActiveLow: iface.PTTActiveLow, LEDGPIO: iface.COSLED,
		COS: iface.COS, COSActiveLow: iface.COSActiveLow,
		CTCSS: iface.CTCSS, CTCSSActiveLow: iface.CTCSSActiveLow,
	})
	if err != nil {
		return nil, info, fmt.Errorf("radio: open HID: %w", err)
	}
	found, err := cm108.Discover(cfg.SysRoot, cfg.DevRoot, info.BusPath)
	if err != nil {
		keyer.Close()
		return nil, info, fmt.Errorf("radio: detect: %w", err)
	}
	mix, err := alsa.OpenMixer(found.Card)
	if err != nil {
		keyer.Close()
		return nil, info, fmt.Errorf("radio: %w", err)
	}
	// A missing switch is fine; a failure to unmute is not worth failing for.
	_ = mix.Unmute()
	if v := cfg.InitialVolumes; v != nil {
		if err := mix.SetCaptureVolume(v.Capture); err != nil {
			keyer.Close()
			mix.Close()
			return nil, info, fmt.Errorf("radio: capture volume: %w", err)
		}
		if err := mix.SetPlaybackVolume(v.Playback); err != nil {
			keyer.Close()
			mix.Close()
			return nil, info, fmt.Errorf("radio: playback volume: %w", err)
		}
	}
	capt, err := alsa.OpenCapture(found.Card, 0, alsa.Params{})
	if err != nil {
		keyer.Close()
		mix.Close()
		return nil, info, fmt.Errorf("radio: %w", err)
	}
	play, err := alsa.OpenPlayback(found.Card, 0, alsa.Params{})
	if err != nil {
		capt.Close()
		keyer.Close()
		mix.Close()
		return nil, info, fmt.Errorf("radio: %w", err)
	}
	info.Present = true
	return New(Parts{Capture: capt, Playback: play, PTT: keyer, Mixer: mix}), info, nil
}

// ProgramSA818 finds the module's serial port (cfg.SA818Port: the USB bridge,
// the Pi's UART or a path; see [SA818Port]), programs it with s and saves the
// applied settings to cfg.SA818StatePath (default /etc/nodespot/sa818.json).
// It opens and closes the port itself, so it can run while the radio is open.
func ProgramSA818(cfg Config, s sa818.Settings) error {
	res, err := SA818Port(cfg, cfg.SA818Port)
	if err != nil {
		return err
	}
	port, err := sa818.OpenSerial(res.Path)
	if err != nil {
		return err
	}
	defer port.Close()
	return sa818.NewProgrammer(port, cfg.statePath()).Apply(s)
}

// SavedSA818 returns the settings last programmed, from the state file.
func SavedSA818(cfg Config) (sa818.State, error) {
	return sa818.LoadState(cfg.statePath())
}

// RunK4H818 runs one K4H818 session (untested on hardware): it finds the
// serial port (cfg.K4H818Port, resolved like the SA818's, so a UART with a
// login console is refused), opens it, resets the module by cfg.K4H818Reset
// (see k4h818.ResolveReset), reads the configuration and firmware, programs
// s when s is not nil, reads back, and resets the module back into service.
// The result is recorded in cfg.K4H818StatePath. It opens and closes the
// port itself; the caller keeps PTT off for the whole call.
func RunK4H818(cfg Config, s *k4h818.Settings) (k4h818.Result, error) {
	res, err := SA818Port(cfg, cfg.K4H818Port)
	if err != nil {
		return k4h818.Result{}, fmt.Errorf("K4H818 serial port: %w", err)
	}
	method := k4h818.ResolveReset(cfg.K4H818Reset, res.Path)
	if err := k4h818.CheckResetForPort(method, res.Path); err != nil {
		return k4h818.Result{}, fmt.Errorf("K4H818 reset: %w", err)
	}
	var reset k4h818.Resetter
	if method == k4h818.ResetGPIO19 {
		chip, err := k4h818.FindGPIOChip(cfg.DevRoot)
		if err != nil {
			return k4h818.Result{}, fmt.Errorf("K4H818 reset: %w", err)
		}
		reset = k4h818.GPIOReset(chip, k4h818.ResetGPIO, nil)
	}
	port, err := k4h818.OpenSerial(res.Path)
	if err != nil {
		return k4h818.Result{}, fmt.Errorf("K4H818 serial port: %w", err)
	}
	defer port.Close()
	kc := k4h818.Config{Port: port, Reset: reset}
	if method == k4h818.ResetDTR {
		// Opening the port raised DTR: that was the first reset (P L264-L266).
		kc.Reset, kc.ResetOnOpen = port.DTRReset(nil), true
	}
	return k4h818.Apply(kc, s, cfg.k4h818StatePath(), nil)
}

// SavedK4H818 returns what the node last did with the K4H818, from the state
// file. It sends nothing to the module.
func SavedK4H818(cfg Config) (k4h818.State, error) {
	return k4h818.LoadState(cfg.k4h818StatePath())
}
