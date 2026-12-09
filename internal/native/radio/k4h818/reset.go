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
	// ResetDTR is the USB serial adapter's DTR line (SHARI RevK PiXX,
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
	if strings.Contains(path, "ttyAMA") || strings.Contains(path, "ttyS0") || strings.HasSuffix(path, "/serial0") {
		return ResetGPIO19
	}
	return ResetDTR
}
