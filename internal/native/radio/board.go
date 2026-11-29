package radio

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

func (c Config) procRoot() string {
	if c.ProcRoot == "" {
		return "/proc"
	}
	return c.ProcRoot
}

func (c Config) devRoot() string {
	if c.DevRoot == "" {
		return "/dev"
	}
	return c.DevRoot
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IsRaspberryPi reports whether the device tree model under procRoot (default
// /proc) names a Raspberry Pi.
func IsRaspberryPi(procRoot string) bool {
	if procRoot == "" {
		procRoot = "/proc"
	}
	b, err := os.ReadFile(filepath.Join(procRoot, "device-tree", "model"))
	return err == nil && strings.HasPrefix(string(b), "Raspberry Pi")
}

// IsPi5 reports whether the device tree model under procRoot (default /proc)
// is a Raspberry Pi 5 (or a 500 or Compute Module 5), where the header UART is
// ttyAMA0 and serial0 is the debug UART.
func IsPi5(procRoot string) bool {
	if procRoot == "" {
		procRoot = "/proc"
	}
	b, err := os.ReadFile(filepath.Join(procRoot, "device-tree", "model"))
	return err == nil && sa818.IsPi5Model(strings.TrimSpace(strings.Trim(string(b), "\x00")))
}

// uartTarget returns the UART a device is: the link target of serial0, or the
// device's own name.
func uartTarget(dev string) string {
	if t, err := os.Readlink(dev); err == nil {
		return filepath.Base(t)
	}
	if n := filepath.Base(dev); n != "serial0" && n != "serial1" {
		return n
	}
	return ""
}

// uartConsole returns the console= argument of the running kernel's command
// line that is on the UART dev, if any.
func (c Config) uartConsole(dev string) string {
	b, err := os.ReadFile(filepath.Join(c.procRoot(), "cmdline"))
	if err != nil {
		return ""
	}
	target := uartTarget(dev)
	if IsPi5(c.procRoot()) {
		target = "" // a console on any UART, the debug UART included, counts
	}
	arg, _ := sa818.ConsoleOnUART(string(b), target)
	return arg
}

// inspectUART looks at the Pi's serial port. It sends AT+DMOCONNECT (and
// nothing else) only when probe is true, and never when the kernel console
// is on the port. It returns nil off a Raspberry Pi.
func (c Config) inspectUART(probe bool) *UARTInfo {
	if !IsRaspberryPi(c.procRoot()) {
		return nil
	}
	env := sa818.PortEnv{DevRoot: c.devRoot(), Exists: fileExists, Pi5: IsPi5(c.procRoot())}
	dev, err := env.FindUART()
	if err != nil {
		return &UARTInfo{Device: filepath.Join(c.devRoot(), sa818.UARTNamesFor(env.Pi5)[0]),
			Reason: "The Pi's serial port is not enabled yet. Press Prepare serial port to turn it on."}
	}
	u := &UARTInfo{Device: dev, Target: uartTarget(dev), Exists: true}
	if u.Console = c.uartConsole(dev); u.Console != "" {
		u.Reason = "Something else is using the serial port (a login screen), so nothing was sent to it. Press Prepare serial port to switch it over."
		return u
	}
	if !probe {
		u.Reason = "Not checked, because a radio board is chosen by hand."
		return u
	}
	p := c.ProbeSA818
	if p == nil {
		p = probeSA818
	}
	u.Probed = true
	if err := p(dev); err != nil {
		u.Reason = "The radio module did not answer. Check that the PiHat is seated firmly on the Pi's pins, then press Check again."
		return u
	}
	u.Answered = true
	return u
}

// guessPreset is the preset the hardware suggests: the SHARI USB beside a
// CH340 bridge, the SHARI PiHat when an SA818 answers on the Pi's UART, the
// SHARI USB for a lone CM108B (as before 1.0.6), else none.
func guessPreset(chip string, bridge bool, u *UARTInfo) Preset {
	switch {
	case bridge:
		return PresetSHARIUSB
	case u != nil && u.Answered:
		return PresetSHARIPiHat
	case chip == "CM108B":
		return PresetSHARIUSB
	}
	return PresetNone
}
