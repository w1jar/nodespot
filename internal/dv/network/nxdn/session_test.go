package nxdn

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// A transmission keyed in one link session (network.SessionTX) starts in
// that session only: after a Tune or an Unlink, StartTXIn sends nothing
// to the new reflector. Every session number is new, also across Nets and
// when Run ends.
func TestSessionTX(t *testing.T) {
	ra, rb := newReflector(t, true), newReflector(t, true)
	n, _, cancel, done := start(t, opts(nil))
	other, _, cancelOther, doneOther := start(t, opts(nil))
	defer func() { cancelOther(); <-doneOther }()
	seen := map[uint64]bool{other.Session(): true}
	fresh := func(what string) uint64 {
		t.Helper()
		x := n.Session()
		if seen[x] {
			t.Fatalf("%s: session %d used before", what, x)
		}
		seen[x] = true
		return x
	}
	fresh("running")
	tune(t, n, ra, 1999)
	eventually(t, "ok", func() bool { return n.Status().Login == ctl.LoginOK })
	a := fresh("linked")
	if err := n.StartTXIn(a, network.CallHeader{Call: 1}); err != nil {
		t.Fatal(err)
	}
	n.EndTX(1)
	eventually(t, "A's call", func() bool { return ra.count("NXDND") == 2 })

	tune(t, n, rb, 2002)
	eventually(t, "ok", func() bool { return n.Status().Login == ctl.LoginOK })
	fresh("tuned")
	if err := n.StartTXIn(a, network.CallHeader{Call: 2}); !errors.Is(err, network.ErrSessionEnded) {
		t.Fatalf("StartTXIn in the old session: %v", err)
	}
	for i := 0; i < 4; i++ {
		n.WriteVoice(network.VoiceFrame{Call: 2, Data: make([]byte, 7)})
	}
	n.EndTX(2)
	time.Sleep(50 * time.Millisecond)
	if c := rb.count("NXDND"); c != 0 {
		t.Fatalf("B got %d data packets of a call refused", c)
	}
	if c := ra.count("NXDND"); c != 2 {
		t.Fatalf("A got %d data packets, want its own 2", c)
	}
	n.Unlink(context.Background())
	fresh("unlinked")
	cancel()
	<-done
	fresh("stopped")
}
