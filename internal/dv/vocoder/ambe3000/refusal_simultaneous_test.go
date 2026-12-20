package ambe3000

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

func TestDStarRefusalAskedOnceSimultaneous(t *testing.T) {
	chip, addr := startUDP(t)
	chip.RefuseDStar.Store(true)
	c := New(Config{Server: addr})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	go func() { <-start; _, err := c.EncodeDStar(ctx, &[vocoder.PCMSamples]int16{}); results <- err }()
	go func() { <-start; _, err := c.DecodeDStar(ctx, [vocoder.DStarBytes]byte{1}); results <- err }()
	close(start)
	for range 2 {
		if err := <-results; !errors.Is(err, vocoder.ErrUnsupported) {
			t.Fatal(err)
		}
	}
	checkDMR(t, c, 1)
	if chip.Refused.Load() != 1 || chip.Resets.Load() != 1 {
		t.Errorf("refusals=%d resets=%d (DMR succeeded)", chip.Refused.Load(), chip.Resets.Load())
	}
}
