package serial

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

// loop opens the port in AMBE_LOOP_PORT, which must send back what it gets.
func loop(t *testing.T) *Port {
	name := os.Getenv("AMBE_LOOP_PORT")
	if name == "" {
		t.Skip("AMBE_LOOP_PORT is not set")
	}
	p, err := Open(name, 460800, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func TestLoop(t *testing.T) {
	p := loop(t)
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	// A waiting Read must not hold up a Write.
	got := make([]byte, len(all))
	done := make(chan error, 1)
	go func() { _, err := io.ReadFull(p, got); done <- err }()
	time.Sleep(2*readWait + 50*time.Millisecond) // and it goes on after readWait
	if n, err := p.Write(all); err != nil || n != len(all) {
		t.Fatal(n, err)
	}
	select {
	case err := <-done:
		if err != nil || !bytes.Equal(got, all) {
			t.Fatalf("%v, % x", err, got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing came back")
	}
	// Answers must come at once, though there is room for more.
	const times = 100
	arrived := make(chan int, times)
	go func() {
		b := make([]byte, 1024)
		for {
			n, err := p.Read(b)
			if err != nil {
				return
			}
			arrived <- n
		}
	}()
	start := time.Now()
	for range times {
		if _, err := p.Write(all[:50]); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 50; {
			select {
			case more := <-arrived:
				n += more
			case <-time.After(readWait / 2):
				t.Fatalf("%d of 50 bytes came back", n)
			}
		}
	}
	each := time.Since(start) / times
	t.Logf("50 bytes there and back: %v", each)
	if each > 100*time.Millisecond {
		t.Error("that is too slow")
	}
}

func TestCloseEndsRead(t *testing.T) {
	p := loop(t)
	done := make(chan error, 1)
	go func() { _, err := p.Read(make([]byte, 1)); done <- err }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if err := p.Close(); err != nil {
		t.Error(err)
	}
	if err := <-done; !errors.Is(err, os.ErrClosed) {
		t.Error(err)
	}
	if d := time.Since(start); d > readWait/2 {
		t.Errorf("Close took %v", d)
	}
	if _, err := p.Write([]byte{0}); !errors.Is(err, os.ErrClosed) {
		t.Error(err)
	}
	if err := p.Close(); !errors.Is(err, os.ErrClosed) {
		t.Error(err)
	}
}

func TestOpenRefuses(t *testing.T) {
	for _, name := range []string{"COM250", "NUL"} {
		if p, err := Open(name, 460800, false); err == nil {
			p.Close()
			t.Errorf("%s opened", name)
		}
	}
}
