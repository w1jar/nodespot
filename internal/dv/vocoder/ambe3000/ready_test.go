package ambe3000

import (
	"context"
	"testing"
	"time"
)

// An open that works between WaitReady's look at the link and its look at
// the attempt is ready, not down: the opening is made to finish there.
func TestWaitReadyOpenFinishesBetween(t *testing.T) {
	_, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	waited := false
	c.testStarting = func() {
		if waited {
			return
		}
		waited = true
		for {
			c.mu.Lock()
			done := c.tries > 0 && !c.opening
			c.mu.Unlock()
			if done || ctx.Err() != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if !waited {
		t.Fatal("the link was ready at once; the opening was not made to finish between the looks")
	}
}
