package sa818

import (
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/diag"
)

// Serial port choices for the SA818 (the sa818Port radio setting). An absolute
// /dev path is a choice as well, used as given.
const (
	// PortAuto tries the USB serial bridge first and the Pi's UART next.
	PortAuto = "auto"
	// PortUSB is the CH340 USB serial bridge (the SHARI USB).
	PortUSB = "usb"
	// PortUART is the Raspberry Pi's own UART on the GPIO header (the SHARI
	// PiHat and Pi Zero boards): /dev/serial0, else /dev/ttyAMA0, else
	// /dev/ttyS0. On a Pi 5 it is /dev/ttyAMA0 only (see UARTNamesPi5).
	PortUART = "uart"
)

// UARTNames are the device names of the Pi's UART, in the order they are
// tried: the serial0 link Raspberry Pi OS keeps on the GPIO header's UART,
// then the PL011 and the mini UART themselves.
var UARTNames = []string{"serial0", "ttyAMA0", "ttyS0"}

// UARTNamesPi5 is the Pi 5's header UART. On a Pi 5, serial0 is the dedicated
// debug UART (ttyAMA10, the three-pin UART connector), not GPIO 14 and 15, so
// it is never tried: the header's UART0 is /dev/ttyAMA0, which exists only
// after dtparam=uart0 is set in config.txt.
var UARTNamesPi5 = []string{"ttyAMA0"}

// UARTNamesFor returns the UART device names to try, in order.
func UARTNamesFor(pi5 bool) []string {
	if pi5 {
		return UARTNamesPi5
	}
	return UARTNames
}

// IsPi5Model reports whether a device-tree model names a Raspberry Pi 5 (the
// Pi 5, 500, 500+ and Compute Module 5 share its UART layout).
func IsPi5Model(model string) bool {
	return diag.HardwareChoice(model, "") == diag.HWPi5
}

// ErrNoUART is returned when none of the Pi's UART devices exists.
var ErrNoUART = errors.New("The Pi's serial port is not turned on yet. Press Prepare serial port, then restart the Pi.")

// Port kinds, as reported by [ResolvedPort].
const (
	KindUSB  = "usb"
	KindUART = "uart"
	KindPath = "path"
)

// ResolvedPort is the device a port choice names.
type ResolvedPort struct {
	// Path is the device node, such as /dev/ttyUSB0 or /dev/serial0.
	Path string
	// Kind is KindUSB, KindUART or KindPath.
	Kind string
}

// NormalizePortChoice trims a choice and lowercases the keywords; a path keeps
// its case. "auto" stays "auto" (the caller decides what empty means).
func NormalizePortChoice(s string) string {
	s = strings.TrimSpace(s)
	switch k := strings.ToLower(s); k {
	case PortAuto, PortUSB, PortUART:
		return k
	}
	return s
}

// CheckPortChoice reports whether s is empty, a keyword or a clean absolute
// path under /dev.
func CheckPortChoice(s string) error {
	switch s {
	case "", PortAuto, PortUSB, PortUART:
		return nil
	}
	if !strings.HasPrefix(s, "/dev/") || path.Clean(s) != s || len(s) > 64 {
		return fmt.Errorf("SA818 serial port %q must be auto, usb, uart or a device path such as /dev/ttyUSB0", s)
	}
	return nil
}

// PortEnv is what [SelectPort] looks at: the USB bridge search and whether a
// device node exists. DevRoot is the /dev directory (default /dev).
type PortEnv struct {
	DevRoot string
	// Pi5 is true on a Raspberry Pi 5, where the header UART is ttyAMA0.
	Pi5     bool
	FindUSB func() (string, error)
	Exists  func(path string) bool
}

func (e PortEnv) devRoot() string {
	if e.DevRoot == "" {
		return "/dev"
	}
	return e.DevRoot
}

// FindUART returns the first of the Pi's UART devices that exists.
func (e PortEnv) FindUART() (string, error) {
	for _, n := range UARTNamesFor(e.Pi5) {
		p := filepath.Join(e.devRoot(), n)
		if e.Exists != nil && e.Exists(p) {
			return p, nil
		}
	}
	return "", ErrNoUART
}

// SelectPort turns a port choice into a device. Empty is the USB bridge (what
// the node did before the choice existed); auto is the USB bridge when one is
// plugged in, else the Pi's UART.
func SelectPort(choice string, env PortEnv) (ResolvedPort, error) {
	switch choice {
	case "", PortUSB:
		p, err := env.FindUSB()
		return ResolvedPort{Path: p, Kind: KindUSB}, err
	case PortUART:
		p, err := env.FindUART()
		return ResolvedPort{Path: p, Kind: KindUART}, err
	case PortAuto:
		if p, err := env.FindUSB(); err == nil {
			return ResolvedPort{Path: p, Kind: KindUSB}, nil
		}
		if p, err := env.FindUART(); err == nil {
			return ResolvedPort{Path: p, Kind: KindUART}, nil
		}
		return ResolvedPort{}, errors.New("The radio module's serial port was not found. Check the USB cable, or on a Raspberry Pi press Prepare serial port.")
	}
	if err := CheckPortChoice(choice); err != nil {
		return ResolvedPort{}, err
	}
	kind := KindPath
	if IsUARTName(filepath.Base(choice)) {
		kind = KindUART
	}
	return ResolvedPort{Path: choice, Kind: kind}, nil
}

// IsUARTName reports whether a device name is one of the Pi's UARTs (serial0,
// serial1, ttyAMA0 and the like, ttyS0 and the like).
func IsUARTName(name string) bool {
	for _, p := range []string{"serial", "ttyAMA", "ttyS"} {
		if rest, ok := strings.CutPrefix(name, p); ok && rest != "" && strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}

// ConsoleOnUART reports whether a kernel command line (/proc/cmdline or
// cmdline.txt) puts a console on the Pi's UART: console=serial0, ttyAMA0 or
// ttyS0 or ttyAMA10, the Pi 5's debug UART (with or without a baud rate).
// target is the device serial0 points to ("ttyAMA0"); when it is known, a
// console on the other UART does not count. With no target every UART counts;
// that is what a Pi 5 uses, since there the console on serial0 or ttyAMA10 can
// be routed to the GPIO 14 and 15 pins as well.
// arg is the console argument found.
func ConsoleOnUART(cmdline, target string) (arg string, on bool) {
	target = filepath.Base(target)
	for _, f := range strings.Fields(cmdline) {
		v, ok := strings.CutPrefix(f, "console=")
		if !ok {
			continue
		}
		dev, _, _ := strings.Cut(v, ",")
		switch {
		case dev == "serial0":
		case target != "" && target != "." && IsUARTName(target):
			if dev != target {
				continue
			}
		case IsUARTName(dev): // target unknown: a console on any of the Pi's UARTs counts
		default:
			continue
		}
		return f, true
	}
	return "", false
}

// probe sends one AT+DMOCONNECT on rw and waits up to timeout for the answer.
// Unlike Connect it does not retry: it only asks whether a module is there.
func probe(rw io.ReadWriter, timeout time.Duration, clock Clock) error {
	c := NewClient(rw)
	c.Timeout = timeout
	if clock != nil {
		c.Clock = clock
	}
	r, err := c.Exec("AT+DMOCONNECT")
	if err != nil {
		return fmt.Errorf("no SA818 answered: %w", err)
	}
	if r.Name != "DMOCONNECT" || !r.OK() {
		return fmt.Errorf("no SA818 answered: the reply was %+v", r)
	}
	return nil
}
