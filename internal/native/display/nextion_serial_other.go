//go:build !linux

package display

import "errors"

func openNextionSerial(path string, baud int) (nxPort, error) {
	return nil, errors.New("serial ports are only supported on Linux")
}
