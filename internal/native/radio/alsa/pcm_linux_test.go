package alsa

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// pipePCM is a PCM whose device is one end of a pipe, for the waiting only.
func pipePCM(t *testing.T, dir Direction) (p *PCM, other int) {
	t.Helper()
	var fds [2]int
	if err := unix.Pipe2(fds[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	mine, other := fds[0], fds[1]
	if dir == DirPlayback {
		mine, other = fds[1], fds[0]
	}
	t.Cleanup(func() { unix.Close(other) })
	p = newPCM(mine, "pipe", dir, Params{})
	t.Cleanup(func() { p.Close() })
	return p, other
}

// waits starts p.wait and returns where its result comes.
func waits(p *PCM) <-chan error {
	c := make(chan error, 1)
	go func() { c <- p.wait() }()
	return c
}

func returns(t *testing.T, c <-chan error, within time.Duration) error {
	t.Helper()
	select {
	case err := <-c:
		return err
	case <-time.After(within):
		t.Fatal("wait does not return")
		return nil
	}
}

func TestWaitCapture(t *testing.T) {
	p, other := pipePCM(t, DirCapture)
	for i := range 3 {
		c := waits(p)
		select {
		case err := <-c:
			t.Fatalf("round %d: wait returned with nothing to read: %v", i, err)
		case <-time.After(3 * waitMax / 2): // it also looks again by itself
		}
		if _, err := unix.Write(other, []byte{1, 2}); err != nil {
			t.Fatal(err)
		}
		if err := returns(t, c, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		// What was there before the wait counts too, also when it is the rest
		// of something that was read in part.
		var b [1]byte
		unix.Read(p.fd, b[:])
		if err := returns(t, waits(p), 5*time.Second); err != nil {
			t.Fatal(err)
		}
		unix.Read(p.fd, b[:])
	}
	if p.conn == nil {
		t.Error("it fell back to polling")
	}
}

func TestWaitPlayback(t *testing.T) {
	p, other := pipePCM(t, DirPlayback)
	if err := returns(t, waits(p), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	var b [4096]byte
	for { // fill it
		if _, err := unix.Write(p.fd, b[:]); err != nil {
			break
		}
	}
	c := waits(p)
	select {
	case err := <-c:
		t.Fatalf("wait returned with no room: %v", err)
	case <-time.After(waitMax / 2):
	}
	for range 4 {
		unix.Read(other, b[:])
	}
	if err := returns(t, c, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if p.conn == nil {
		t.Error("it fell back to polling")
	}
}

func TestCloseEndsWait(t *testing.T) {
	for _, poll := range []bool{false, true} {
		p, _ := pipePCM(t, DirCapture)
		if poll {
			p.conn = nil
		}
		c := make(chan error, 1)
		go func() { // as Read does
			p.mu.RLock()
			defer p.mu.RUnlock()
			c <- p.wait()
		}()
		time.Sleep(20 * time.Millisecond)
		start := time.Now()
		p.Close()
		if err := returns(t, c, 5*time.Second); !errors.Is(err, ErrClosed) {
			t.Errorf("poll %v: wait returned %v, want ErrClosed", poll, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("poll %v: Close took %v", poll, d)
		}
	}
}

// A file cannot be waited for the way a device can: it is polled then.
func TestWaitFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := newPCM(fd, path, DirCapture, Params{})
	defer p.Close()
	if err := returns(t, waits(p), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if p.conn != nil {
		t.Error("it did not fall back")
	}
}
