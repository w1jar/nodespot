package ambe3000

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

// An AMBE server that restarts between two calls has a chip at the rate it was
// built with, which answers every frame, at the wrong rate. The next call sets
// the rate again; its first frame is good already, and does not wait.
func TestServerRestartsBetweenCalls(t *testing.T) {
	for _, r := range []rate{rateIsDMR, rateIsDStar} {
		t.Run(r.String(), func(t *testing.T) {
			pc, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			go new(emu.Chip).ServeUDP(pc)
			addr := pc.LocalAddr().String()
			c := New(Config{Server: addr})
			defer c.Close()
			ctx := context.Background()
			if err := c.WaitReady(ctx); err != nil {
				t.Fatal(err)
			}
			call := func() {
				t.Helper()
				for i := range 10 {
					if r == rateIsDStar {
						f := dstarFrameOf(i)
						if p, err := c.DecodeDStar(ctx, f); err != nil || p != emu.PCMForDStar(f) {
							t.Fatalf("frame %d: wrong sound (%v)", i, err)
						}
						continue
					}
					f := frameOf(i)
					if p, err := c.Decode(ctx, f); err != nil || p != emu.PCMFor(dmr.AMBE(f)) {
						t.Fatalf("frame %d: wrong sound (%v)", i, err)
					}
				}
			}
			call()
			pc.Close()
			if pc, err = net.ListenPacket("udp", addr); err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			chip, other := new(emu.Chip), rateIsDStar
			if r == rateIsDStar {
				other = rateIsDMR
			}
			chip.Handle(controlPacket(append([]byte{fieldRateP}, other.payload()...)...))
			go chip.ServeUDP(pc)
			time.Sleep(rateAgain + 50*time.Millisecond)
			call()
			if s := c.Stats(); s.Timeouts != 0 || chip.Resets.Load() != 0 {
				t.Errorf("%d timeouts, %d resets", s.Timeouts, chip.Resets.Load())
			}
		})
	}
}

// The rate is set again once per pause, not during a call, and its answer is
// not taken for the one to a rate change right after it.
func TestRateAgainOncePerPause(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkDMR(t, c, 1)
	time.Sleep(rateAgain + 50*time.Millisecond)
	for i := range 20 {
		checkDMR(t, c, i)
		time.Sleep(20 * time.Millisecond)
	}
	if n := chip.RateDMR.Load(); n != 2 {
		t.Fatalf("the DMR rate was set %d times, want 2", n)
	}
	time.Sleep(rateAgain + 50*time.Millisecond)
	checkDMR(t, c, 1)
	checkDStar(t, c, 2)
	if chip.Rate() != "dstar" || chip.Resets.Load() != 1 {
		t.Fatalf("rate %q, %d resets", chip.Rate(), chip.Resets.Load())
	}
}
