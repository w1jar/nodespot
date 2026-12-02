//go:build linux

package display

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

var nxSpeeds = map[int]uint32{
	2400: unix.B2400, 4800: unix.B4800, 9600: unix.B9600, 19200: unix.B19200,
	38400: unix.B38400, 57600: unix.B57600, 115200: unix.B115200,
}

// serialPort is a tty in raw mode, 8N1, no flow control, used without
// blocking.
type serialPort struct {
	fd   int
	path string
}

func openNextionSerial(path string, baud int) (nxPort, error) {
	if baud == 0 {
		baud = DefaultNextionBaud
	}
	speed, ok := nxSpeeds[baud]
	if !ok {
		return nil, fmt.Errorf("unsupported baud rate %d", baud)
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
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
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL | speed
	t.Ispeed, t.Ospeed = speed, speed
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 0, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("configure %s: %w", path, err)
	}
	_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIOFLUSH)
	return &serialPort{fd: fd, path: path}, nil
}

// Write sends all of p, waiting a little when the port's buffer is full.
func (s *serialPort) Write(p []byte) error {
	deadline := time.Now().Add(2 * time.Second)
	for len(p) > 0 {
		n, err := unix.Write(s.fd, p)
		if n > 0 {
			p = p[n:]
		}
		switch {
		case err == nil, err == unix.EINTR:
		case err == unix.EAGAIN:
			if time.Now().After(deadline) {
				return fmt.Errorf("write %s: the port is not taking data", s.path)
			}
			time.Sleep(5 * time.Millisecond)
		default:
			return fmt.Errorf("write %s: %w", s.path, err)
		}
	}
	return nil
}

func (s *serialPort) Poll(p []byte) int {
	n, err := unix.Read(s.fd, p)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *serialPort) Close() error { return unix.Close(s.fd) }
