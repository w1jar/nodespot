package ambe3000

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

var _ vocoder.DStar = (*Client)(nil)

// RATEP for D-Star: 0x0130 0x0763 0x4000 0x0000 0x0000 0x0048, as DV3000
// programs send it, plus the parity field.
func TestGoldenRatePDStar(t *testing.T) {
	got := controlPacket(append([]byte{fieldRateP}, rateDStar...)...)
	want := []byte{0x61, 0x00, 0x0F, 0x00, 0x0A, 0x01, 0x30, 0x07, 0x63, 0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x48, 0x2F}
	if !bytes.Equal(got[:len(want)], want) || len(got) != len(want)+1 {
		t.Fatalf("ratep %x\nwant %x + parity", got, want)
	}
}

// A D-Star frame's 9 bytes go into CHAND as they are, 72 bits.
func TestGoldenChannelDStar(t *testing.T) {
	f := [9]byte{0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8}
	got := channelPacket(&f)
	want := []byte{0x61, 0x00, 0x0D, 0x01, 0x01, 0x48, 0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8, 0x2F}
	if !bytes.Equal(got[:len(want)], want) {
		t.Fatalf("chand %x\nwant %x + parity", got, want)
	}
}

func dstarFrameOf(seed int) [9]byte { return emu.DStarFrameFor(pcmOf(seed)[:]) }

func checkDStar(t *testing.T, c *Client, seed int) {
	t.Helper()
	ctx := context.Background()
	if f, err := c.EncodeDStar(ctx, pcmOf(seed)); err != nil || f != dstarFrameOf(seed) {
		t.Fatalf("encode D-Star: %x %v, want %x", f, err, dstarFrameOf(seed))
	}
	f := dstarFrameOf(seed)
	if p, err := c.DecodeDStar(ctx, f); err != nil || p != emu.PCMForDStar(f) {
		t.Fatalf("decode D-Star: %v %v", p[:4], err)
	}
}

func checkDMR(t *testing.T, c *Client, seed int) {
	t.Helper()
	ctx := context.Background()
	if f, err := c.Encode(ctx, pcmOf(seed)); err != nil || f != frameOf(seed) {
		t.Fatalf("encode DMR: %x %v", f, err)
	}
	f := frameOf(seed)
	if p, err := c.Decode(ctx, f); err != nil || p != emu.PCMFor(dmr.AMBE(f)) {
		t.Fatalf("decode DMR: %v %v", p[:4], err)
	}
}

// D-Star frames switch the chip to the D-Star rate, once; a DMR frame after
// them switches it back.
func TestDStarRateSwitch(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		checkDStar(t, c, i)
	}
	if chip.Rate() != "dstar" || chip.RateDStar.Load() != 1 || chip.RateDMR.Load() != 1 {
		t.Fatalf("rate %q, %d D-Star and %d DMR rate changes", chip.Rate(), chip.RateDStar.Load(), chip.RateDMR.Load())
	}
	checkDMR(t, c, 7)
	checkDMR(t, c, 8)
	if chip.Rate() != "dmr" || chip.RateDMR.Load() != 2 || chip.RateDStar.Load() != 1 {
		t.Fatalf("rate %q, %d D-Star and %d DMR rate changes", chip.Rate(), chip.RateDStar.Load(), chip.RateDMR.Load())
	}
	if s := c.Stats(); s.Timeouts != 0 || s.Down {
		t.Errorf("stats %+v", s)
	}
}

// D-Star and DMR frames at once never go to the chip at the other's rate:
// each answer is the one of its own rate.
func TestDStarAndDMRAtOnce(t *testing.T) {
	_, addr := startUDP(t)
	c := New(Config{Server: addr})
	c.testGap = func() { time.Sleep(200 * time.Microsecond) } // widens the window a missing rate lock would leave
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	run := func(fn func(i int) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				if err := fn(i); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	run(func(i int) error {
		if f, err := c.EncodeDStar(ctx, pcmOf(i)); err != nil || f != dstarFrameOf(i) {
			return errors.New("D-Star encode mismatch")
		}
		return nil
	})
	run(func(i int) error {
		f := frameOf(i)
		if p, err := c.Decode(ctx, f); err != nil || p != emu.PCMFor(dmr.AMBE(f)) {
			return errors.New("DMR decode mismatch")
		}
		return nil
	})
	run(func(i int) error {
		f := dstarFrameOf(i)
		if p, err := c.DecodeDStar(ctx, f); err != nil || p != emu.PCMForDStar(f) {
			return errors.New("D-Star decode mismatch")
		}
		return nil
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// A chip that refuses the D-Star rate fails the D-Star frames; DMR frames
// after them still work.
func TestDStarRateRefused(t *testing.T) {
	chip, addr := startUDP(t)
	chip.RefuseDStar.Store(true)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DecodeDStar(context.Background(), dstarFrameOf(1)); err == nil {
		t.Fatal("a D-Star frame worked on a chip without the D-Star rate")
	}
	checkDMR(t, c, 3)
	if chip.Rate() != "dmr" {
		t.Fatalf("rate %q", chip.Rate())
	}
}

// A link opened again (the chip reset) is at the DMR rate: a D-Star frame
// after it sets the D-Star rate again.
func TestDStarAfterReopen(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkDStar(t, c, 1)
	c.mu.Lock()
	s := c.cur
	c.cur = nil
	c.mu.Unlock()
	s.close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if chip.Rate() != "dmr" {
		t.Fatalf("rate after the reset %q", chip.Rate())
	}
	checkDStar(t, c, 2)
	if chip.RateDStar.Load() != 2 {
		t.Fatalf("%d D-Star rate changes", chip.RateDStar.Load())
	}
}
