package server_test

import (
	"context"
	"io"
	"log"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/emu"
	"github.com/w1jar/nodespot/internal/ambeserver/server"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
)

// TestNodeComesBackInACall: the node opens its link again in the middle of a
// call, which it does from another UDP port, right after its last frame. The
// server must not keep the encoder for the port that the node has left.
func TestNodeComesBackInACall(t *testing.T) {
	t.Parallel()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := c.LocalAddr().(*net.UDPAddr).Port
	c.Close()
	var chip emu.Chip
	s := &server.Server{Retry: 20 * time.Millisecond, Log: log.New(io.Discard, "", 0)}
	s.Apply([]server.Spec{{Name: "A", Key: "A", Port: port, Bind: netip.MustParseAddr("127.0.0.1"), Open: func(int) (io.ReadWriteCloser, error) {
		ours, theirs := net.Pipe()
		go func() { _ = chip.Serve(theirs) }()
		return ours, nil
	}}}, 10*time.Second)
	defer s.Apply(nil, 0)

	node := ambe3000.New(ambe3000.Config{Server: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)).String()})
	defer node.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := node.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	// frames decodes one each 20 ms for d; it returns when one last worked.
	frames := func(d time.Duration) (worked time.Time) {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for end := time.Now().Add(d); time.Now().Before(end); <-tick.C {
			if _, err := node.Decode(ctx, vocoder.SilenceAMBE); err == nil {
				worked = time.Now()
			}
		}
		return worked
	}
	frames(400 * time.Millisecond)
	chip.Mute(true) // the answers do not come, for longer than the node waits
	frames(700 * time.Millisecond)
	chip.Mute(false)
	back := time.Now()
	for time.Since(back) < 6*time.Second {
		if w := frames(100 * time.Millisecond); !w.IsZero() {
			t.Logf("back after %s", w.Sub(back).Round(10*time.Millisecond))
			if w.Sub(back) > time.Second {
				t.Errorf("no voice for %s after the encoder worked again", w.Sub(back).Round(10*time.Millisecond))
			}
			return
		}
	}
	t.Error("the node did not come back")
}
