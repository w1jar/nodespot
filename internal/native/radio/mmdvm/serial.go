package mmdvm

import (
	"errors"
	"sync"
	"time"
)

// Serial passthrough. A hat can carry a serial port of its own (the header a
// Nextion screen plugs into), and the SERIAL_DATA command (0x80) is how the
// host reaches it: bytes the host sends go out of that port, and bytes that
// arrive on it come back in SERIAL_DATA frames.
//
// It is low priority and best effort. Voice and the status poll never wait
// for it: the bytes sit in a bounded queue, one small frame leaves per
// [serialGap] at most, and nothing is sent while the modem has no room for
// another voice burst. When the queue is full, or the modem is not open, the
// write is refused and the caller drops the update.
const (
	// serialChunk is the most payload bytes in one SERIAL_DATA frame.
	serialChunk = 48
	// serialGap is the least time between two SERIAL_DATA frames.
	serialGap = 40 * time.Millisecond
	// serialQueueMax bounds the bytes waiting to go out, and those waiting to be read.
	serialQueueMax = 4096
)

// Serial passthrough errors.
var (
	// ErrSerialNotReady is returned while the modem is not open.
	ErrSerialNotReady = errors.New("mmdvm: the modem is not open")
	// ErrSerialFull is returned when the queue has no room; nothing was queued.
	ErrSerialFull = errors.New("mmdvm: the serial passthrough queue is full")
)

type serialPass struct {
	mu   sync.Mutex
	out  []byte    // bytes waiting to go to the hat's port
	in   []byte    // bytes received from it, not read yet
	last time.Time // when the last SERIAL_DATA frame was written
}

// SerialReady reports whether the modem is open, so bytes written now are
// accepted.
func (d *Driver) SerialReady() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.open
}

// SerialWrite queues p for the hat's serial port. It never blocks. The whole
// of p is queued or none of it (ErrSerialFull), so an instruction is never
// cut in two.
func (d *Driver) SerialWrite(p []byte) error {
	if !d.SerialReady() {
		return ErrSerialNotReady
	}
	d.ser.mu.Lock()
	defer d.ser.mu.Unlock()
	if len(d.ser.out)+len(p) > serialQueueMax {
		return ErrSerialFull
	}
	d.ser.out = append(d.ser.out, p...)
	return nil
}

// SerialRead copies bytes the hat's port sent into p and returns how many. It
// never blocks (0 when there are none).
func (d *Driver) SerialRead(p []byte) int {
	d.ser.mu.Lock()
	defer d.ser.mu.Unlock()
	n := copy(p, d.ser.in)
	d.ser.in = d.ser.in[n:]
	if len(d.ser.in) == 0 {
		d.ser.in = nil
	}
	return n
}

// serialIn keeps bytes from a SERIAL_DATA frame, dropping the oldest when
// nobody reads them.
func (d *Driver) serialIn(p []byte) {
	d.ser.mu.Lock()
	defer d.ser.mu.Unlock()
	d.ser.in = append(d.ser.in, p...)
	if over := len(d.ser.in) - serialQueueMax; over > 0 {
		d.ser.in = d.ser.in[over:]
	}
}

// serialFrameLocked returns the next SERIAL_DATA frame to write, or nil. It
// holds back while the modem has no room for a voice burst (a transmission
// is running and its FIFO is nearly full), and keeps [serialGap] between
// frames. Called from the session with d.mu held.
func (d *Driver) serialFrameLocked(now time.Time) []byte {
	d.ser.mu.Lock()
	defer d.ser.mu.Unlock()
	if len(d.ser.out) == 0 || now.Sub(d.ser.last) < serialGap {
		return nil
	}
	for i := range d.tx {
		if len(d.tx[i].queue) > 0 && d.space[i] <= 1 {
			return nil
		}
	}
	n := min(len(d.ser.out), serialChunk)
	f, err := Encode(CmdSerialData, d.ser.out[:n])
	if err != nil {
		return nil
	}
	d.ser.out = d.ser.out[n:]
	if len(d.ser.out) == 0 {
		d.ser.out = nil
	}
	d.ser.last = now
	return f
}

// serialClear drops what is queued when the modem closes: a screen update
// that old is no use after the modem comes back.
func (d *Driver) serialClear() {
	d.ser.mu.Lock()
	d.ser.out = nil
	d.ser.mu.Unlock()
}
