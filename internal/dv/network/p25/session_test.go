package p25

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
// to the new reflector. Every session number is new, also across Nets.
func TestSessionTX(t *testing.T) {
	n, ref, s := start(t, nil)
	other, err := New(ctl.NetConfig{Mode: ctl.ModeP25}, ctl.Identity{Callsign: "N0CALL"})
	if err != nil {
		t.Fatal(err)
	}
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
	a := fresh("linked")
	if err := n.StartTXIn(a, network.CallHeader{Call: 1}); err != nil {
		t.Fatal(err)
	}
	n.EndTX(1)
	ref.next(typ(TypeEnd), waitLong) // A's call is over before the retune

	b := newFakeRef(t)
	if err := n.Tune(context.Background(), ctl.Target{Room: "2002", Host: "127.0.0.1", Port: b.port()}); err != nil {
		t.Fatal(err)
	}
	s.wait(t, loginIs(ctl.LoginOK, "TG 2002"), waitLong)
	fresh("tuned")
	if err := n.StartTXIn(a, network.CallHeader{Call: 2}); !errors.Is(err, network.ErrSessionEnded) {
		t.Fatalf("StartTXIn in the old session: %v", err)
	}
	ref.drain()
	b.drain()
	var f [IMBELen]byte
	n.WriteVoice(network.VoiceFrame{Call: 2, Data: f[:]})
	n.EndTX(2)
	for _, r := range []*fakeRef{ref, b} {
		select {
		case p := <-r.got:
			if voiceRec(p) {
				t.Fatalf("a call refused sent % x", p)
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	cur := n.Session()
	if err := n.StartTXIn(cur, network.CallHeader{Call: 3}); err != nil {
		t.Fatal(err)
	}
	if n.Session() != cur {
		t.Fatal("a call changed the session")
	}
	n.Unlink(context.Background())
	fresh("unlinked")
}
