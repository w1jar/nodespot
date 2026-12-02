//go:build !linux

package display

import "errors"

var errNoI2C = errors.New("i2c is only available on Linux")

// OpenI2C is not supported off Linux.
func OpenI2C(bus int, addr uint8) (Bus, error) { return nil, errNoI2C }

// Probe is not supported off Linux.
func Probe(dev string, addr uint8) (bool, error) { return false, errNoI2C }
