package ambe3000

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

var _ vocoder.AMBE = (*Client)(nil)

func TestPacketParity(t *testing.T) {
	if got, want := controlPacket(fieldReset), []byte{0x61, 0x00, 0x03, 0x00, 0x33, 0x2F, 0x1F}; !bytes.Equal(got, want) {
		t.Fatalf("reset %x, want %x", got, want)
	}
	b, err := payload([]byte{0x61, 0x00, 0x03, 0x00, 0x39, 0x2F, 0x15})
	if err != nil || !bytes.Equal(b, []byte{0x39}) {
		t.Fatalf("ready with parity: %x %v", b, err)
	}
	b, err = payload([]byte{0x61, 0x00, 0x01, 0x00, 0x39})
	if err != nil || !bytes.Equal(b, []byte{0x39}) {
		t.Fatalf("ready without parity: %x %v", b, err)
	}
}

func TestSplitter(t *testing.T) {
	var s splitter
	a := controlPacket(fieldReady)
	b := controlPacket(fieldProdID, 'X', 0)
	stream := append([]byte{0x00, 0x13}, a...)
	stream = append(stream, b...)
	var got [][]byte
	for i := range stream { // one byte at a time
		got = append(got, s.feed(stream[i:i+1])...)
	}
	if len(got) != 2 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], b) {
		t.Fatalf("got %x", got)
	}
}

func startUDP(t *testing.T) (*emu.Chip, string) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	return chip, pc.LocalAddr().String()
}

func pcmOf(seed int) *[vocoder.PCMSamples]int16 {
	var pcm [vocoder.PCMSamples]int16
	for i := range pcm {
		pcm[i] = int16(seed*31 + i*7 - 500)
	}
	return &pcm
}

func frameOf(seed int) [vocoder.AMBEBytes]byte {
	return [vocoder.AMBEBytes]byte(emu.FrameFor(pcmOf(seed)[:]))
}

// checkFrames encodes and decodes on c and checks the emulator's answers.
func checkFrames(t *testing.T, c *Client, seed int) {
	t.Helper()
	ctx := context.Background()
	wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := c.WaitReady(wctx); err != nil {
		t.Fatal("not ready:", err)
	}
	pcm := pcmOf(seed)
	f, err := c.Encode(ctx, pcm)
	if err != nil || f != frameOf(seed) {
		t.Fatalf("encode %d: %x %v, want %x", seed, f, err, frameOf(seed))
	}
	got, err := c.Decode(ctx, f)
	if err != nil || got != emu.PCMFor(dmr.AMBE(f)) {
		t.Fatalf("decode %d: %v", seed, err)
	}
}

func TestServer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	for i := 0; i < 5; i++ {
		checkFrames(t, c, i)
	}
	if info := c.Info(); info.ProdID != "AMBE3000R" || info.Version == "" {
		t.Errorf("info %+v", info)
	}
	if chip.Resets.Load() != 1 {
		t.Errorf("%d resets", chip.Resets.Load())
	}
	if s := c.Stats(); s.Frames != 10 || s.Timeouts != 0 || s.Down {
		t.Errorf("stats %+v", s)
	}
	chip.NoParity.Store(true)
	checkFrames(t, c, 9)
}

// An encode and a decode run at once on the one chip.
func TestFullDuplex(t *testing.T) {
	_, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, enc := range []bool{true, false} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if enc {
					if f, err := c.Encode(context.Background(), pcmOf(i)); err != nil || f != frameOf(i) {
						errs <- errors.New("encode mismatch")
						return
					}
				} else {
					f := frameOf(i)
					if p, err := c.Decode(context.Background(), f); err != nil || p != emu.PCMFor(dmr.AMBE(f)) {
						errs <- errors.New("decode mismatch")
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// An answer that comes after its request gave up is not taken for the next
// request's.
func TestLateAnswer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	chip.Delay.Store(int64(80 * time.Millisecond))
	f, err := c.Encode(context.Background(), pcmOf(2))
	if err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("late encode: %x %v", f, err)
	}
	if _, err := c.Decode(context.Background(), frameOf(2)); !errors.Is(err, vocoder.ErrTimeout) {
		t.Fatalf("late decode: %v", err)
	}
	chip.Delay.Store(0)
	time.Sleep(120 * time.Millisecond) // the late answers arrive
	checkFrames(t, c, 3)
}

// A chip that stops answering is reopened (reset) after a few frames, is down
// when the reset is not answered, and is up again when it answers.
func TestDownAndBack(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 5 * time.Millisecond})
	var downs, ups atomic.Int32
	c.OnChange = func(d bool) {
		if d {
			downs.Add(1)
		} else {
			ups.Add(1)
		}
	}
	defer c.Close()
	checkFrames(t, c, 1)
	chip.Silent.Store(true)
	for i := 0; i < reopenAfter+1; i++ {
		_, _ = c.Decode(context.Background(), frameOf(i))
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, ErrDown) {
		t.Fatalf("ready while silent: %v", err)
	}
	if !c.Stats().Down || downs.Load() != 1 {
		t.Fatalf("not down: %+v, %d", c.Stats(), downs.Load())
	}
	start := time.Now()
	if _, err := c.Decode(context.Background(), frameOf(1)); err == nil || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("while down: %v after %v", err, time.Since(start))
	}
	chip.Silent.Store(false)
	time.Sleep(downBackoff + 50*time.Millisecond)
	c.Reconfigure(Config{Server: addr, Timeout: time.Second})
	checkFrames(t, c, 4)
	if c.Stats().Down || ups.Load() != 1 {
		t.Fatalf("not up: %+v, %d", c.Stats(), ups.Load())
	}
	if chip.Resets.Load() < 2 {
		t.Errorf("not reset again: %d", chip.Resets.Load())
	}
}

// With nothing answering, frames fail at once (silence) and the vocoder
// goes down when the setup fails.
func TestNoServer(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	addr := pc.LocalAddr().String()
	pc.Close()
	c := New(Config{Server: addr, Timeout: 10 * time.Millisecond})
	var downs atomic.Int32
	c.OnChange = func(d bool) {
		if d {
			downs.Add(1)
		}
	}
	defer c.Close()
	start := time.Now()
	f, err := c.Encode(context.Background(), pcmOf(1))
	if !errors.Is(err, ErrStarting) || f != vocoder.SilenceAMBE || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("first frame: %x %v after %v", f, err, time.Since(start))
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, ErrDown) {
		t.Fatal("ready without a server:", err)
	}
	if !c.Stats().Down || downs.Load() != 1 {
		t.Fatalf("not down: %+v", c.Stats())
	}
}

// A closed client opens nothing again.
func TestClosed(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	checkFrames(t, c, 1)
	c.Close()
	if _, err := c.Encode(context.Background(), pcmOf(2)); !errors.Is(err, errClosed) {
		t.Fatalf("encode after Close: %v", err)
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, errClosed) {
		t.Fatalf("WaitReady after Close: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if chip.Resets.Load() != 1 {
		t.Fatalf("%d resets", chip.Resets.Load())
	}
}

// TestLostAnswer: an answer lost on the way (a dropped datagram) costs its
// own frame only; the frames after it are answered, with no reset.
func TestLostAnswer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	chip.Drop.Store(2) // one encode's answer and one decode's
	if f, err := c.Encode(context.Background(), pcmOf(2)); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("lost encode: %x %v", f, err)
	}
	if _, err := c.Decode(context.Background(), frameOf(2)); !errors.Is(err, vocoder.ErrTimeout) {
		t.Fatalf("lost decode: %v", err)
	}
	time.Sleep(lateFor + 20*time.Millisecond) // nothing comes: the late marks lapse
	checkFrames(t, c, 3)
	if n := chip.Resets.Load(); n != 1 {
		t.Fatalf("resets = %d, want 1", n)
	}
}
