package serial

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const (
	// Flags of the DCB: the bits of its bit field.
	dcbBinary       = 1 << 0
	dcbCTS          = 1 << 2 // send only while CTS allows it
	dcbDTROn        = 1 << 4
	dcbRTSOn        = 1 << 12
	dcbRTSHandshake = 2 << 12 // RTS off while the buffer is nearly full

	bufferSize = 4096

	// readWait is how often a Read that gets nothing looks whether the port is
	// still there: not every driver ends it when a stick is unplugged.
	readWait = 500 * time.Millisecond
	// writeWait is how long a Write may take.
	writeWait = time.Second
)

// Port is an open port. Read, Write and Close may be used from different
// goroutines. An os.File would not do: its Read keeps a Write waiting.
type Port struct {
	name    string
	handle  windows.Handle
	closing windows.Handle // an event, set by Close
	once    sync.Once

	read, write half
}

// half is one direction.
type half struct {
	sync.Mutex
	done   windows.Handle // the event of its overlapped operation
	closed bool
}

// Open opens the port called path, such as COM3, at baud bits per second: 8
// data bits, no parity, one stop bit. With flow, the device can hold the data
// back (RTS and CTS); a device without those lines must not have it. Nobody
// else can open the port meanwhile, and what was waiting in its buffers is
// dropped. Close ends a Read, and a Write that takes longer than a second
// ends with os.ErrDeadlineExceeded.
func Open(path string, baud int, flow bool) (*Port, error) {
	if baud <= 0 {
		return nil, fmt.Errorf("open %s: bad speed %d", path, baud)
	}
	name, err := windows.UTF16PtrFromString(`\\.\` + path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	switch {
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND):
		return nil, fmt.Errorf("open %s: there is no such port", path)
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return nil, fmt.Errorf("open %s: another program uses the port", path)
	case err != nil:
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	p := &Port{name: path, handle: h}
	if err := p.setUp(uint32(baud), flow); err != nil {
		p.free()
		return nil, fmt.Errorf("set up %s: %w", path, err)
	}
	return p, nil
}

func (p *Port) setUp(baud uint32, flow bool) error {
	for _, e := range []*windows.Handle{&p.closing, &p.read.done, &p.write.done} {
		var err error
		if *e, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
			return err
		}
	}
	var dcb windows.DCB
	if err := windows.GetCommState(p.handle, &dcb); err != nil {
		return err // not a serial port
	}
	// Without the flag for it, an error on the line does not stop the port.
	dcb.BaudRate, dcb.ByteSize, dcb.Parity, dcb.StopBits = baud, 8, 0, 0
	dcb.Flags = dcbBinary | dcbDTROn | dcbRTSOn
	if flow {
		dcb.Flags = dcbBinary | dcbDTROn | dcbRTSHandshake | dcbCTS
		dcb.XonLim, dcb.XoffLim = bufferSize/4, bufferSize/4
	}
	// This is a wish; the driver has buffers of its own.
	_ = windows.SetupComm(p.handle, bufferSize, bufferSize)
	if err := windows.SetCommState(p.handle, &dcb); err != nil {
		return err
	}
	if err := windows.SetCommTimeouts(p.handle, &windows.CommTimeouts{
		ReadTotalTimeoutConstant:  uint32(readWait.Milliseconds()),
		WriteTotalTimeoutConstant: uint32(writeWait.Milliseconds()),
	}); err != nil {
		return err
	}
	return windows.PurgeComm(p.handle, windows.PURGE_RXCLEAR|windows.PURGE_TXCLEAR)
}

// Name is the name the port was opened by.
func (p *Port) Name() string { return p.name }

// Read waits for the first byte, and takes with it what else is there.
//
// The system would wait until b is full. There is a mode in which it does not,
// but not every driver has it.
func (p *Port) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	p.read.Lock()
	defer p.read.Unlock()
	for {
		start := time.Now()
		n, err := p.readFull(b[:1])
		if err != nil {
			return n, err
		}
		var errs uint32
		var stat windows.ComStat
		if err := windows.ClearCommError(p.handle, &errs, &stat); err != nil {
			return n, p.failed(err)
		}
		if n > 0 {
			rest := b[1:min(len(b), 1+int(stat.CBInQue))]
			more, err := p.readFull(rest)
			return n + more, err
		}
		if time.Since(start) < readWait/10 { // a driver that does not wait
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// readFull fills b, or as much of it as comes within readWait.
func (p *Port) readFull(b []byte) (int, error) {
	return p.do(&p.read, b, func(o *windows.Overlapped) error { return windows.ReadFile(p.handle, b, nil, o) })
}

// Write writes all of b.
func (p *Port) Write(b []byte) (int, error) {
	p.write.Lock()
	defer p.write.Unlock()
	n, err := p.do(&p.write, b, func(o *windows.Overlapped) error { return windows.WriteFile(p.handle, b, nil, o) })
	if err == nil && n < len(b) {
		err = p.failed(os.ErrDeadlineExceeded)
	}
	return n, err
}

// do starts an operation on b and waits for its end, or for Close.
func (p *Port) do(h *half, b []byte, start func(*windows.Overlapped) error) (int, error) {
	if h.closed {
		return 0, p.failed(os.ErrClosed)
	}
	if len(b) == 0 {
		return 0, nil
	}
	// The system uses these until the operation has ended.
	o := &windows.Overlapped{HEvent: h.done}
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(o)
	pin.Pin(&b[0])
	if err := start(o); err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, p.failed(err)
	}
	event, err := windows.WaitForMultipleObjects([]windows.Handle{p.closing, h.done}, false, windows.INFINITE)
	closed := err != nil || event == windows.WAIT_OBJECT_0
	if closed {
		_ = windows.CancelIoEx(p.handle, o)
	}
	var n uint32
	err = windows.GetOverlappedResult(p.handle, o, &n, true)
	switch {
	case closed:
		err = os.ErrClosed
	case errors.Is(err, windows.WAIT_TIMEOUT), errors.Is(err, windows.ERROR_TIMEOUT):
		err = nil // the time ran out, which n shows; Windows gives no error then
	}
	if err != nil {
		return int(n), p.failed(err)
	}
	return int(n), nil
}

func (p *Port) failed(err error) error { return fmt.Errorf("%s: %w", p.name, err) }

// Close closes the port.
func (p *Port) Close() error {
	err := os.ErrClosed
	p.once.Do(func() {
		_ = windows.SetEvent(p.closing)
		p.read.Lock()
		defer p.read.Unlock()
		p.write.Lock()
		defer p.write.Unlock()
		p.read.closed, p.write.closed = true, true
		err = p.free()
	})
	return err
}

func (p *Port) free() error {
	for _, e := range []windows.Handle{p.closing, p.read.done, p.write.done} {
		if e != 0 {
			_ = windows.CloseHandle(e)
		}
	}
	return windows.CloseHandle(p.handle)
}
