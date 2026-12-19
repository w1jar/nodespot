//go:build !linux

package ambe3000

import (
	"errors"
	"syscall"
)

func openSerial(string, int) (link, error) {
	return nil, errors.New("an AMBE USB stick is supported on Linux only")
}

func isRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }
