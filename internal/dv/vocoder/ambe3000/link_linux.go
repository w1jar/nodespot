//go:build linux

package ambe3000

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

var speeds = map[int]uint32{
	115200: unix.B115200, 230400: unix.B230400, 460800: unix.B460800, 921600: unix.B921600,
}

// serialLink is a tty in raw mode, 8N1, no flow control. Reads wait at most
// 0.1 s (VMIN 0, VTIME 1) so the reader sees a close.
//
// Only the reader closes the descriptor (after close() asked it to, or on a
// read error), so it is never closed under a read in progress and reused.
type serialLink struct {
	fd     int
	path   string
	closed atomic.Bool
	once   sync.Once
	hups   int // instant empty reads in a row on a hung-up tty; reader only
}

func openSerial(path string, baud int) (link, error) {
	speed, ok := speeds[baud]
	if !ok {
		return nil, fmt.Errorf("unsupported baud rate %d (use 230400, 460800 or 921600)", baud)
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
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
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 0, 1
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("configure %s: %w", path, err)
	}
	lowLatency(fd)
	_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIOFLUSH)
	return &serialLink{fd: fd, path: path}, nil
}

// lowLatency asks the port's driver to pass on what it reads at once. The
// FTDI chip in most sticks otherwise holds the end of an answer for up to
// 16 ms: on a real stick a decode took 25.6 ms in place of 9.8, longer than
// the 20 ms frame. A driver without the setting is left as it is.
func lowLatency(fd int) {
	const asyncLowLatency = 1 << 13 // ASYNC_LOW_LATENCY, linux/tty_flags.h
	// struct serial_struct starts with five 32-bit fields, the fifth of
	// which is the flags; the buffer is larger than all of it.
	var ss [64]int32
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCGSERIAL, uintptr(unsafe.Pointer(&ss))); e != 0 {
		return
	}
	ss[4] |= asyncLowLatency
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCSSERIAL, uintptr(unsafe.Pointer(&ss)))
}

func (s *serialLink) write(p []byte) error {
	if s.closed.Load() {
		return errClosed
	}
	for len(p) > 0 {
		n, err := unix.Write(s.fd, p)
		if n > 0 {
			p = p[n:]
		}
		if err != nil && err != unix.EINTR {
			return fmt.Errorf("write %s: %w", s.path, err)
		}
	}
	return nil
}

func (s *serialLink) read(buf []byte) (int, error) {
	if s.closed.Load() {
		s.release()
		return 0, errClosed
	}
	start := time.Now()
	n, err := unix.Read(s.fd, buf)
	if err == unix.EINTR || err == unix.EAGAIN {
		return 0, nil
	}
	// A stick pulled out hangs the tty up: every read then returns 0 at
	// once, which must not be taken for the end of the 0.1 s poll (an empty
	// read of a live port waits that long). Many in a row, with the tty
	// reported hung up, end the link.
	if err == nil && n == 0 && time.Since(start) < 20*time.Millisecond && s.hungUp() {
		if s.hups++; s.hups >= hupReads {
			err = errHungUp
		}
	} else {
		s.hups = 0
	}
	if err != nil {
		s.closed.Store(true)
		s.release()
		return 0, fmt.Errorf("read %s: %w", s.path, err)
	}
	return n, nil
}

var errHungUp = errors.New("hung up (unplugged?)")

// hupReads is how many instant empty reads of a hung-up tty end the link.
const hupReads = 20

// hungUp reports whether the tty was hung up (the device went away).
func (s *serialLink) hungUp() bool {
	fds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 0)
	return err == nil && n > 0 && fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0
}

// close asks the reader to close the port; it does within 0.1 s.
func (s *serialLink) close() error {
	s.closed.Store(true)
	return nil
}

func (s *serialLink) release() { s.once.Do(func() { unix.Close(s.fd) }) }

func isRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }
