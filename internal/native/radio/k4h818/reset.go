package k4h818

import (
	"fmt"
	"strings"
)

// Reset methods.
const (
	// ResetAuto picks ResetDTR on a USB serial port and ResetGPIO19 on the
	// Pi's UART, as P does by port name (P L143).
	ResetAuto = "auto"
	// ResetDTR is the USB serial adapter's DTR line (SHARI RevK PiX,
	// P L213-L226).
	ResetDTR = "dtr"
	// ResetGPIO19 is the Pi's BCM GPIO 19 (SHARI RevK PiHat, P L143-L211).
	ResetGPIO19 = "gpio19"
)

// CheckResetMethod checks a reset method setting ("" is auto).
func CheckResetMethod(m string) error {
	switch m {
	case "", ResetAuto, ResetDTR, ResetGPIO19:
		return nil
	}
	return fmt.Errorf("K4H818 reset %q must be auto, dtr or gpio19", m)
}

// ResolveReset picks the reset method for a port: an explicit method wins;
// auto is GPIO 19 for the Pi's UARTs (ttyAMA*, ttyS0, serial0) and DTR for
// anything else, the rule of P L143 ('ttyAMA' in port or 'ttyS0' in port),
// with /dev/serial0 added since it links to one of those.
func ResolveReset(method, path string) string {
	if method == ResetDTR || method == ResetGPIO19 {
		return method
	}
	if isPiUART(path) {
		return ResetGPIO19
	}
	return ResetDTR
}

// isPiUART reports whether path is one of the Pi's own UARTs.
func isPiUART(path string) bool {
	return strings.Contains(path, "ttyAMA") || strings.Contains(path, "ttyS0") || strings.HasSuffix(path, "/serial0")
}

// CheckResetForPort refuses a reset method that does not match the port, so
// that a session has exactly one reset per attempt: opening a USB serial
// adapter pulses DTR and resets the module by itself, so a GPIO 19 pulse on
// top would be a second reset (the vendor: "do not do both", section 8,
// question 2), and the Pi's UART has no DTR to reset anything with.
func CheckResetForPort(method, path string) error {
	switch {
	case method == ResetGPIO19 && !isPiUART(path):
		return fmt.Errorf("the GPIO 19 reset is for the Pi's own serial port, not %s: opening a USB serial adapter already resets the K4H818, and a second reset spoils the session; use the DTR reset", path)
	case method == ResetDTR && isPiUART(path):
		return fmt.Errorf("the DTR reset is for a USB serial adapter, not %s: use the GPIO 19 reset", path)
	}
	return nil
}
