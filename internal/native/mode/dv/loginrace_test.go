package dv

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// A Connect that lands while the login completes is tuned, by the login or by
// itself: the target must not be left waiting for a login that has been.
func TestConnectWhileLoginCompletes(t *testing.T) {
	ctx := context.Background()
	n := newChanNet(network.CodecAMBE)
	m, err := New(mode.TGIF, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: base[mode.TGIF]}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	recvT(t, n.ran, "network run")
	// Others read the mode all the time (the status, the node's timers): that
	// makes the login and the Connect cross at every point of each other.
	stop := make(chan struct{})
	defer close(stop)
	for range 4 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
					m.TuneReady(0)
				}
			}
		}()
	}
	for i := range 3000 {
		m.onLogin(ctx, ctl.LoginPending, "")
		m.mu.Lock()
		m.target, m.pending = nil, false // nothing tuned, as after a start
		m.mu.Unlock()
		connected, loggedIn := make(chan error, 1), make(chan struct{})
		go func() { connected <- m.Connect(ctx, mode.Target{ID: "91"}) }()
		go func() { m.onLogin(ctx, ctl.LoginOK, ""); close(loggedIn) }()
		if err := recvT(t, connected, "Connect"); err != nil {
			t.Fatal(err)
		}
		recvT(t, loggedIn, "the login")
		if st := m.Status(); !m.TuneReady(0) || st.State != mode.StateConnected {
			t.Fatalf("round %d: %s %q, ready %v, want TG 91 linked", i, st.State, st.Detail, m.TuneReady(0))
		}
		for len(n.tunes) > 0 {
			<-n.tunes
		}
	}
}

// loginGateNet is an IPSC3 client whose Tune waits until the test lets it go.
type loginGateNet struct {
	*campNet
	in, out chan struct{}
}

func (n *loginGateNet) Tune(ctx context.Context, t ctl.Target) error {
	n.in <- struct{}{}
	<-n.out
	return n.campNet.Tune(ctx, t)
}

// A login that completes while Connect still hands its tune to the client is
// not covered up by "waiting for login".
func TestConnectKeepsStateOfLogin(t *testing.T) {
	n := &loginGateNet{campNet: &campNet{chanNet: newChanNet(network.CodecAMBE), camp: map[int]uint32{}, live: true},
		in: make(chan struct{}), out: make(chan struct{})}
	m, err := New(mode.DMR, ipsc3Env(testIPSC3), mode.Settings{Values: ipsc3Vals(nil)}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	done := make(chan error, 1)
	go func() { done <- m.Connect(context.Background(), mode.Target{ID: "3120"}) }()
	recvT(t, n.in, "tune")
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	close(n.out)
	if err := recvT(t, done, "Connect"); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.State != mode.StateConnected {
		t.Errorf("after Connect: %s %q, want connected", st.State, st.Detail)
	}
}
