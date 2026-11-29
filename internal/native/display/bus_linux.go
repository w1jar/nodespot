//go:build linux

package display

import (
	"fmt"
	"os"
	"syscall"
)

// i2cSlave is the ioctl that selects the target address on an open
// /dev/i2c-N file (linux/i2c-dev.h, I2C_SLAVE).
const i2cSlave = 0x0703

type i2cBus struct{ f *os.File }

// OpenI2C opens /dev/i2c-<bus> and selects the 7-bit address.
func OpenI2C(bus int, addr uint8) (Bus, error) {
	f, err := openSlave(DevicePath(bus), addr)
	if err != nil {
		return nil, err
	}
	return &i2cBus{f: f}, nil
}

func openSlave(dev string, addr uint8) (*os.File, error) {
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), i2cSlave, uintptr(addr)); e != 0 {
		f.Close()
		return nil, fmt.Errorf("select address 0x%02x on %s: %w", addr, dev, e)
	}
	return f, nil
}

func (b *i2cBus) Write(p []byte) error {
	n, err := b.f.Write(p)
	if err != nil {
		return err
	}
	if n != len(p) {
		return fmt.Errorf("short i2c write: %d of %d bytes", n, len(p))
	}
	return nil
}

func (b *i2cBus) Close() error { return b.f.Close() }

// Probe reports whether something at addr on dev answers: it reads one byte,
// and a device that is not there fails with a NACK (an I/O error). The error
// of a missing or unopenable device file is returned as it is.
func Probe(dev string, addr uint8) (bool, error) {
	f, err := openSlave(dev, addr)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var one [1]byte
	if _, err := f.Read(one[:]); err != nil {
		return false, nil
	}
	return true, nil
}
