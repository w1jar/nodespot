package display

import "fmt"

// Bus is the I2C connection to one display: Write sends one transfer (a
// control byte followed by commands or data) to the display's address. The
// real bus is /dev/i2c-N; tests use a fake.
type Bus interface {
	Write(p []byte) error
	Close() error
}

// OpenFunc opens the bus for a device number and 7-bit address.
type OpenFunc func(bus int, addr uint8) (Bus, error)

// DevicePath is the Linux device file of an I2C bus.
func DevicePath(bus int) string { return fmt.Sprintf("/dev/i2c-%d", bus) }
