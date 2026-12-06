package dv

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// puNet is a network that records, in order, its private calls to TG 4000,
// its tunes and its logout (the end of Run).
type puNet struct {
	*chanNet
	mu  sync.Mutex
	log []string
}

func (n *puNet) note(s string) { n.mu.Lock(); n.log = append(n.log, s); n.mu.Unlock() }
func (n *puNet) events() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.log)
}
func (n *puNet) UnlinkPrivate(_ context.Context, slot int) error {
	n.note(fmt.Sprintf("4000 private TS%d", slot))
	return nil
}
func (n *puNet) Tune(_ context.Context, t ctl.Target) error {
	n.note(fmt.Sprintf("tune %d TS%d", t.TG, t.Slot))
	return n.chanNet.Tune(context.Background(), t)
}
func (n *puNet) Run(ctx context.Context, s network.Sink) error {
	n.ran <- s
	<-ctx.Done()
	n.note("logout")
	return nil
}

func startPrivate(t *testing.T, name string, env mode.Env) (*Mode, *puNet, network.Sink) {
	t.Helper()
	n := &puNet{chanNet: newChanNet(network.CodecAMBE)}
	env.Callsign, env.DMRID = "N0CALL", 1234567
	m, err := New(name, env, mode.Settings{Values: base[name]}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m, n, recvT(t, n.ran, "network run")
}

// loggedIn logs in and waits until the mode has handled it.
func loggedIn(t *testing.T, m *Mode, sink network.Sink, want int, n *puNet) {
	t.Helper()
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "login handled", func() bool { return len(n.events()) >= want })
}

func eqs(a, b []string) bool { return slices.Equal(a, b) }

// TGIF: a duplex login sends the private call on both slots when nothing is
// tuned, and again on both before the logout.
func TestTGIFPrivateUnlinkDuplexIdle(t *testing.T) {
	m, n, sink := startPrivate(t, mode.TGIF, mode.Env{RFBothSlots: true})
	loggedIn(t, m, sink, 2, n)
	if got := n.events(); !eqs(got, []string{"4000 private TS1", "4000 private TS2"}) {
		t.Fatalf("at login: %v", got)
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	want := []string{"4000 private TS1", "4000 private TS2", "4000 private TS1", "4000 private TS2", "logout"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

// A slot with a tune pending gets no call at login; the other slot does.
func TestTGIFPrivateUnlinkSkipsTunedSlot(t *testing.T) {
	m, n, sink := startPrivate(t, mode.TGIF, mode.Env{RFBothSlots: true})
	if err := m.Connect(context.Background(), mode.Target{ID: "1997", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	loggedIn(t, m, sink, 2, n)
	want := []string{"4000 private TS2", "tune 1997 TS1"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("at login: %v, want %v", got, want)
	}
	// Both slots tuned: nothing at all at the next login.
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	want = append(want, "4000 private TS1", "4000 private TS2", "logout")
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("after stop: %v, want %v", got, want)
	}
}

// Simplex (and Split, which is a simplex login on the network's TS2): the
// single slot, TS2, only when nothing is tuned.
func TestTGIFPrivateUnlinkSimplexAndSplit(t *testing.T) {
	for name, env := range map[string]mode.Env{"simplex": {}, "split": {RFSplit: true}} {
		m, n, sink := startPrivate(t, mode.TGIF, env)
		loggedIn(t, m, sink, 1, n)
		if got := n.events(); !eqs(got, []string{"4000 private TS2"}) {
			t.Fatalf("%s at login: %v", name, got)
		}
		_ = m.Stop()
		want := []string{"4000 private TS2", "4000 private TS2", "logout"}
		if got := n.events(); !eqs(got, want) {
			t.Fatalf("%s events %v, want %v", name, got, want)
		}

		// With a tune waiting for the login: none at login, one before logout.
		m, n, sink = startPrivate(t, mode.TGIF, env)
		if err := m.Connect(context.Background(), mode.Target{ID: "1997"}); err != nil {
			t.Fatal(err)
		}
		loggedIn(t, m, sink, 1, n)
		waitFor(t, "tune", func() bool { return len(n.events()) >= 1 })
		_ = m.Stop()
		want = []string{"tune 1997 TS0", "4000 private TS2", "logout"}
		if got := n.events(); !eqs(got, want) {
			t.Fatalf("%s tuned: events %v, want %v", name, got, want)
		}
	}
}

// DMR+ and BrandMeister send no private call to TG 4000.
func TestOtherModesSendNoPrivateUnlink(t *testing.T) {
	for _, name := range []string{mode.DMR, mode.BM} {
		for _, env := range []mode.Env{{}, {RFBothSlots: true}} {
			m, n, sink := startPrivate(t, name, env)
			sink.Login(ctl.LoginOK, "")
			time.Sleep(50 * time.Millisecond)
			_ = m.Stop()
			if got := n.events(); !eqs(got, []string{"logout"}) {
				t.Errorf("%s %+v: events %v", name, env, got)
			}
		}
	}
}
