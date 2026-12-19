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
	if _, err := c.DecodeDStar(context.Background(), dstarFrameOf(1)); !errors.Is(err, vocoder.ErrUnsupported) {
		t.Fatalf("a D-Star frame on a chip without the D-Star rate: %v", err)
	}
	checkDMR(t, c, 3)
	if chip.Rate() != "dmr" {
		t.Fatalf("rate %q", chip.Rate())
	}
	// A D-Star call on it: every frame fails at once, the chip is asked for
	// the rate no more, and the refusals are no failure of the link (no
	// reset, no down), while DMR frames go on working in between.
	var pcm [vocoder.PCMSamples]int16
	for i := range 60 {
		start := time.Now()
		_, err := c.EncodeDStar(context.Background(), &pcm)
		if !errors.Is(err, vocoder.ErrUnsupported) {
			t.Fatalf("D-Star frame %d: %v", i, err)
		}
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Fatalf("D-Star frame %d took %s", i, d)
		}
		if _, err := c.DecodeDStar(context.Background(), dstarFrameOf(i)); !errors.Is(err, vocoder.ErrUnsupported) {
			t.Fatalf("D-Star decode %d: %v", i, err)
		}
		if i%10 == 0 {
			checkDMR(t, c, 4+i/10)
		}
	}
	st := c.Stats()
	if st.Down || st.Timeouts != 0 || chip.Resets.Load() != 1 || chip.Refused.Load() != 1 {
		t.Fatalf("after a D-Star call: %+v, %d resets, %d refused rate changes", st, chip.Resets.Load(), chip.Refused.Load())
	}
	// A new link (a reset) asks once more.
	c.mu.Lock()
	s := c.cur
	c.cur = nil
	c.mu.Unlock()
	s.close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	chip.RefuseDStar.Store(false)
	checkDStar(t, c, 1)
	if chip.Refused.Load() != 1 {
		t.Fatalf("%d refused rate changes", chip.Refused.Load())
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

// lateRateAck makes the next rate change's answer come after the client gave
// up on it, and loses the rate change after it on the way to the chip: the
// late answer then comes while the client waits for the lost one's, and both
// answers read the same (field 0x0A, status 0).
func lateRateAck(chip *emu.Chip) (restore func()) {
	chip.RateDelay.Store(int64(controlWait + 200*time.Millisecond))
	chip.RateLost.Store(0)
	return func() { chip.RateDelay.Store(0) }
}

// A rate change answered too late leaves the chip's rate unknown, and its
// answer must not confirm the next change: the link is opened again (a reset
// puts the chip back to a rate the client knows). Before the fix the late
// D-Star answer confirmed the lost DMR change and DMR frames went to a chip
// at the D-Star rate.
func TestLateRateAckReopens(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: time.Second})
	defer c.Close()
	ctx := context.Background()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	checkDMR(t, c, 1)

	restore := lateRateAck(chip)
	if _, err := c.DecodeDStar(ctx, dstarFrameOf(2)); err == nil {
		t.Fatal("a D-Star frame passed with its rate change unanswered")
	}
	restore()
	if chip.Rate() != "dstar" {
		t.Fatalf("chip rate %q: the delayed change was not taken", chip.Rate())
	}
	chip.RateLost.Store(1) // the next rate change never reaches the chip

	// The next DMR frame must not be coded at the D-Star rate.
	ok := 0
	for i := 0; i < 50 && ok < 3; i++ {
		f, err := c.Encode(ctx, pcmOf(10+i))
		if err == nil && f != vocoder.SilenceAMBE {
			if f != frameOf(10+i) {
				t.Fatalf("frame %d coded at the wrong rate: %x, want %x (chip at %q)", i, f, frameOf(10+i), chip.Rate())
			}
			ok++
			continue
		}
		time.Sleep(50 * time.Millisecond)
	}
	if ok < 3 {
		t.Fatalf("DMR did not recover: %d good frames", ok)
	}
	if chip.Resets.Load() < 2 {
		t.Fatalf("%d resets: the link was not opened again", chip.Resets.Load())
	}
	// Recovered: both rates work again.
	checkDMR(t, c, 30)
	checkDStar(t, c, 31)
	checkDMR(t, c, 32)
	if chip.Rate() != "dmr" {
		t.Fatalf("chip rate %q", chip.Rate())
	}
}

// DMR and D-Star frames at once, through a late rate answer and a lost rate
// change: a frame either fails or is right for its own rate, never coded at
// the other one, and both rates work again afterwards.
func TestLateRateAckConcurrent(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: time.Second})
	defer c.Close()
	ctx := context.Background()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var bad []string
	report := func(s string) { mu.Lock(); bad = append(bad, s); mu.Unlock() }
	stop := make(chan struct{})
	var wg sync.WaitGroup
	run := func(f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				f(i)
				time.Sleep(2 * time.Millisecond)
			}
		}()
	}
	run(func(i int) { // DMR encode
		if f, err := c.Encode(ctx, pcmOf(i)); err == nil && f != vocoder.SilenceAMBE && f != frameOf(i) {
			report("DMR encode at the wrong rate")
		}
	})
	run(func(i int) { // D-Star decode
		f := dstarFrameOf(i + 100)
		if p, err := c.DecodeDStar(ctx, f); err == nil && p != emu.PCMForDStar(f) {
			report("D-Star decode at the wrong rate")
		}
	})
	run(func(i int) { // DMR decode
		f := frameOf(i + 200)
		if p, err := c.Decode(ctx, f); err == nil && p != emu.PCMFor(dmr.AMBE(f)) {
			report("DMR decode at the wrong rate")
		}
	})
	run(func(i int) { // D-Star encode
		if f, err := c.EncodeDStar(ctx, pcmOf(i+300)); err == nil && f != dstarFrameOf(i+300) {
			report("D-Star encode at the wrong rate")
		}
	})
	time.Sleep(100 * time.Millisecond)
	for k := 0; k < 3; k++ {
		restore := lateRateAck(chip)
		time.Sleep(controlWait + 50*time.Millisecond) // a rate change times out
		restore()
		chip.RateLost.Store(1)
		time.Sleep(controlWait + 300*time.Millisecond)
	}
	close(stop)
	wg.Wait()
	if len(bad) > 0 {
		t.Fatalf("%d frames at the wrong rate, first: %s", len(bad), bad[0])
	}
	chip.RateLost.Store(0)
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		checkDMR(t, c, 400+i)
		checkDStar(t, c, 500+i)
	}
}
