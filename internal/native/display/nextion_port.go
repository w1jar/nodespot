package display

import (
	"errors"
	"fmt"
)

// ModemSerial is the MMDVM driver's passthrough to the hat's serial port (see
// the mmdvm package's serial.go). Nothing here blocks.
type ModemSerial interface {
	// SerialReady is true while the modem is open.
	SerialReady() bool
	// SerialWrite queues bytes for the hat's port, all or none.
	SerialWrite(p []byte) error
	// SerialRead copies what the port sent into p and returns how many bytes.
	SerialRead(p []byte) int
}

// nxPort is a way to a screen. Poll never blocks: it returns 0 when nothing
// has come.
type nxPort interface {
	Write(p []byte) error
	Poll(p []byte) int
	Close() error
}

// NextionOpenFunc opens the way to a screen.
type NextionOpenFunc func(c NextionConfig, modem ModemSerial) (nxPort, error)

// errBusy means the queue to the screen is full: the update is tried again on
// the next turn, it is not a failure.
var errBusy = errors.New("the screen's queue is full")

// OpenNextion opens a serial port, or the modem's passthrough for PortModem.
func OpenNextion(c NextionConfig, modem ModemSerial) (nxPort, error) {
	if c.Port == "" {
		return nil, errors.New("no port is chosen for the Nextion screen")
	}
	if c.Port == PortModem {
		if modem == nil {
			return nil, errors.New("the modem port needs the MMDVM radio")
		}
		if !modem.SerialReady() {
			return nil, errors.New("the MMDVM modem is not open (no hat found)")
		}
		return &modemPort{m: modem}, nil
	}
	return openNextionSerial(c.Port, c.Baud)
}

// modemPort sends through the MMDVM driver.
type modemPort struct{ m ModemSerial }

func (p *modemPort) Write(b []byte) error {
	if !p.m.SerialReady() {
		return errors.New("the MMDVM modem closed")
	}
	if err := p.m.SerialWrite(b); err != nil {
		return fmt.Errorf("%w: %v", errBusy, err)
	}
	return nil
}

func (p *modemPort) Poll(b []byte) int { return p.m.SerialRead(b) }
func (p *modemPort) Close() error      { return nil }
