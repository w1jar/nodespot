package k4h818

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// Port is a serial port at 9600 8N1, raw, whose reads return after 100 ms
// when nothing arrives (P L886-L892 opens 9600 8N1 with a 1 s timeout; the
// session keeps its own deadlines, see ReplyTimeout).
type Port struct{ fd int }

// OpenSerial opens path for the module. Opening raises DTR, which on the
// SHARI RevK PiXX resets the module (P L242-L266); [Config.ResetOnOpen]
// says so to [Connect].
func OpenSerial(path string) (*Port, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("%s is not a serial port: %w", path, err)
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF | unix.IXANY
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.PARODD | unix.CSTOPB | unix.CRTSCTS | unix.CBAUD
	// HUPCL drops DTR on close, so the next open raises it again: the edge
	// that resets the module (pyserial leaves HUPCL set too).
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL | unix.HUPCL | unix.B9600
	t.Ispeed, t.Ospeed = unix.B9600, unix.B9600
	t.Cc[unix.VMIN] = 0
	t.Cc[unix.VTIME] = 1
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("configuring %s: %w", path, err)
	}
	p := &Port{fd: fd}
	_ = p.FlushInput()
	return p, nil
}

// Read returns what arrived within 100 ms, or ErrReadTimeout.
func (p *Port) Read(b []byte) (int, error) {
	n, err := unix.Read(p.fd, b)
	if err != nil {
		if err == unix.EINTR || err == unix.EAGAIN {
			return 0, ErrReadTimeout
		}
		return 0, err
	}
	if n == 0 {
		return 0, ErrReadTimeout
	}
	return n, nil
}

// Write sends b.
func (p *Port) Write(b []byte) (int, error) {
	total := 0
	for total < len(b) {
		n, err := unix.Write(p.fd, b[total:])
		if err != nil {
			if err == unix.EINTR || err == unix.EAGAIN {
				continue
			}
			return total, err
		}
		total += n
	}
	return total, nil
}

// FlushInput discards what was received and not read (P L273).
func (p *Port) FlushInput() error { return unix.IoctlSetInt(p.fd, unix.TCFLSH, unix.TCIFLUSH) }

// Close releases the port.
func (p *Port) Close() error { return unix.Close(p.fd) }

// SetDTR asserts (true) or clears the DTR line (pyserial setDTR).
func (p *Port) SetDTR(on bool) error {
	req := uint(unix.TIOCMBIC)
	if on {
		req = unix.TIOCMBIS
	}
	return unix.IoctlSetPointerInt(p.fd, req, unix.TIOCM_DTR)
}

// DTRReset is the PiXX reset: DTR asserted, 500 ms, cleared, 100 ms,
// asserted (P L213-L226).
func (p *Port) DTRReset(sleep func(time.Duration)) Resetter {
	if sleep == nil {
		sleep = time.Sleep
	}
	return ResetFunc(func() error {
		if err := p.SetDTR(true); err != nil {
			return fmt.Errorf("DTR: %w", err)
		}
		sleep(ResetSettle)
		if err := p.SetDTR(false); err != nil {
			return fmt.Errorf("DTR: %w", err)
		}
		sleep(ResetPulse)
		if err := p.SetDTR(true); err != nil {
			return fmt.Errorf("DTR: %w", err)
		}
		return nil
	})
}
