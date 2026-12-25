package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// PreparePi makes a hat on the Pi's pins work without a visit to the settings:
// what "Prepare the Pi" (sys_rf.go, which covers the SHARI PiHat's serial port
// too) and the display's button (sys_i2c.go) do. The first run of an SD card
// image and the installer use it. It returns what it changed and whether that
// needs a restart; what could be done is done even when there is an error.
func (o *Ops) PreparePi(ctx context.Context) (changes []string, restart bool, err error) {
	hat, err1 := o.RFPrepare(ctx)
	if err1 != nil {
		err1 = fmt.Errorf("prepare the serial port: %w", err1)
	}
	i2c, err2 := o.I2CPrepare(ctx, nil)
	if err2 != nil {
		err2 = fmt.Errorf("prepare the display port: %w", err2)
	}
	return append(hat.Changes, i2c.Changes...), hat.RebootNeeded || i2c.RebootNeeded, errors.Join(err1, err2)
}

// Exit codes of "nodespot-helper prepare-pi", which install.sh reads.
const (
	PreparePiFailed  = 1
	PreparePiNeeded  = 3 // --check: the serial port is not set up for a hat
	PreparePiRestart = 4 // set up, but it works only after a restart
)

// RunPreparePi is "nodespot-helper prepare-pi [--check]". --check changes
// nothing: 0 means the serial port is usable already, or this is not a Pi.
func (o *Ops) RunPreparePi(ctx context.Context, check bool, w io.Writer) int {
	if check {
		c, err := o.RFDeviceCheck(ctx)
		switch {
		case err != nil:
			fmt.Fprintln(w, "error:", err)
			return PreparePiFailed
		case c.Pi && (!c.UARTEnabled || !c.BTDisabled || c.ConsoleOnUART):
			return PreparePiNeeded
		case c.RebootNeeded:
			return PreparePiRestart
		}
		return 0
	}
	changes, restart, err := o.PreparePi(ctx)
	for _, c := range changes {
		fmt.Fprintln(w, "  "+c)
	}
	switch {
	case err != nil:
		fmt.Fprintln(w, "error:", err)
		return PreparePiFailed
	case restart:
		return PreparePiRestart
	}
	return 0
}
