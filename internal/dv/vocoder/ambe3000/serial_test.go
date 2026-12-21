//go:build linux

package ambe3000

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

// openPTY opens a pseudo-terminal: the master for the emulator, the path of
// the slave for the client, as a stick's serial port.
func openPTY(t *testing.T) (*os.File, string) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no pty:", err)
	}
	t.Cleanup(func() { m.Close() })
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Skip(err)
	}
	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Skip(err)
	}
	return m, "/dev/pts/" + strconv.Itoa(n)
}

// A stick on a serial port, here a pseudo-terminal with the emulator on its
// other end.
func TestSerial(t *testing.T) {
	m, path := openPTY(t)
	chip := &emu.Chip{}
	go chip.ServeStream(m)
	c := New(Config{Device: path})
	defer c.Close()
	for i := 0; i < 20; i++ {
		checkFrames(t, c, i)
	}
	if c.Info().ProdID != "AMBE3000R" {
		t.Errorf("info %+v", c.Info())
	}
}

// noisyStream puts noise (a stray start byte and a false header among
// others) before each of the chip's answers, as a serial line can.
type noisyStream struct {
	rw io.ReadWriter
	mu sync.Mutex
}

func (n *noisyStream) Read(p []byte) (int, error) { return n.rw.Read(p) }
func (n *noisyStream) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, err := n.rw.Write([]byte{0xFF, 0x61, 0x00, 0x05, 0x09, 0x00, 0x61, 0x7F}); err != nil {
		return 0, err
	}
	return n.rw.Write(p)
}

// Both directions busy at once on a noisy line: every answer goes to its own
// request, none is lost.
func TestSerialConcurrentNoisy(t *testing.T) {
	m, path := openPTY(t)
	chip := &emu.Chip{}
	go chip.ServeStream(&noisyStream{rw: m})
	c := New(Config{Device: path, Timeout: 500 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 0)
	var wg sync.WaitGroup
	for dir := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			for i := range 200 {
				seed := dir*1000 + i
				if dir == 0 {
					if f, err := c.Encode(ctx, pcmOf(seed)); err != nil || f != frameOf(seed) {
						t.Errorf("encode %d: %x %v", seed, f, err)
						return
					}
				} else {
					fr := frameOf(seed)
					if got, err := c.Decode(ctx, fr); err != nil || got != emu.PCMFor(dmr.AMBE(fr)) {
						t.Errorf("decode %d: %v", seed, err)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	if st := c.Stats(); st.Timeouts != 0 || chip.Resets.Load() != 1 {
		t.Errorf("stats %+v, resets %d", st, chip.Resets.Load())
	}
}

// TestSerialHangUp: a stick pulled out hangs its tty up. The reader stops
// (it does not spin on the hung-up tty's empty reads), the vocoder goes down
// at once with no frame coded, and comes back when the device is there again.
func TestSerialHangUp(t *testing.T) {
	m, path := openPTY(t)
	chip := &emu.Chip{}
	go func() {
		// A hang-up makes the master's reads fail for a moment: serve on.
		for i := 0; i < 1000; i++ {
			chip.ServeStream(m)
			time.Sleep(5 * time.Millisecond)
		}
	}()
	c := New(Config{Device: path})
	var downs atomic.Int32
	c.OnChange = func(down bool) {
		if down {
			downs.Add(1)
		}
	}
	defer c.Close()
	checkFrames(t, c, 1)
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	err = unix.IoctlSetInt(fd, unix.TIOCVHANGUP, 0)
	unix.Close(fd)
	if err != nil {
		t.Skip("cannot hang the tty up:", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !c.Stats().Down && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !c.Stats().Down || downs.Load() != 1 {
		t.Fatalf("after the hang-up: down %v, %d down events", c.Stats().Down, downs.Load())
	}
	c.mu.Lock()
	why := c.lastErr
	c.mu.Unlock()
	if !errors.Is(why, errHungUp) {
		t.Errorf("down because %v, want the hang-up", why)
	}
	// The tty opens again: the next frames reopen and reset the chip.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := c.Encode(context.Background(), pcmOf(2)); err == nil && !c.Stats().Down {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	checkFrames(t, c, 3)
	if n := chip.Resets.Load(); n != 2 {
		t.Fatalf("resets = %d, want 2", n)
	}
}
