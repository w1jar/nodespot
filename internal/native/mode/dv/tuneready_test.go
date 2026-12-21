package dv

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	dstarnet "github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// gatedNet is the D-Star network with a Tune that waits for gate while
// hold is set: the mode's target is published, the network not yet tuned.
type gatedNet struct {
	*dstarnet.Net
	hold atomic.Bool
	gate chan struct{}
}

func (g *gatedNet) Tune(ctx context.Context, t ctl.Target) error {
	if g.hold.Load() {
		<-g.gate
	}
	return g.Net.Tune(ctx, t)
}

// startGated is startDStarXRF on a gatedNet.
func startGated(t *testing.T) (*Mode, *fakeXRF, *gatedNet) {
	t.Helper()
	_, c := startChip(t, 0)
	r := newFakeXRF(t)
	d, _ := lookupDef(mode.DStar)
	refl := []mode.Target{{ID: "XRF757", Name: "XRF757", Host: "127.0.0.1", Port: r.port()}}
	s := mode.Settings{Values: map[string]string{"node_module": "c"}, Reflectors: refl}
	g := &gatedNet{gate: make(chan struct{})}
	m, err := New(d.name, mode.Env{Callsign: "n0call", AMBE: c}, s, Options{
		NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
			cfg.Options = map[string]string{dstarnet.OptDiscWaitMS: "50", dstarnet.OptTickMS: "10"}
			n, err := dstarnet.New(cfg, id)
			if err != nil {
				return nil, err
			}
			g.Net = n
			return g, nil
		},
		RxSilence: 80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop() })
	if err := m.Connect(context.Background(), mode.Target{ID: "xrf757 a"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked to A", func() bool { return r.linked('A') && m.Status().State == mode.StateConnected })
	if !m.TuneReady(0) {
		t.Fatal("not ready on A")
	}
	return m, r, g
}

// noTX checks that nothing can be transmitted: the browser's key-up is
// refused (TuneReady), a radio's header gets ErrNotLinked, and a frame of
// a browser transmission keyed now is dropped.
func noTX(t *testing.T, m *Mode, why string) {
	t.Helper()
	if m.TuneReady(0) {
		t.Fatalf("%s: TuneReady", why)
	}
	if err := m.SendHeader(network.CallHeader{Src: "N0CALL"}); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("%s: radio header: %v, want ErrNotLinked", why, err)
	}
	sess, _ := m.LinkSession()
	if m.SendSlotInTo(0, sess, *m.Status().Target, speech()) {
		t.Fatalf("%s: browser frame accepted", why)
	}
	m.EndSlotTx()
}

// Review 8 on 141f0d1: Connect publishes its target before the network is
// tuned, and a Tune that fails leaves the network on the old link. A
// transmission started in either state (the browser's or a radio's) went
// to the old reflector while the node showed the new one. Nothing is sent
// until the network has taken the target; a later good tune lifts it.
func TestTuneReadyFailedAndUnderWay(t *testing.T) {
	m, r, g := startGated(t)

	// A tune that fails: the node shows B with an error, the network is
	// still on A.
	bad := mode.Target{ID: "xrf757 b", Host: "127.0.0.1", Port: 65536}
	if err := m.Connect(context.Background(), bad); err == nil {
		t.Fatal("the bad tune worked")
	}
	if st := m.Status(); st.State != mode.StateError || st.Target == nil || st.Target.ID != "XRF757 B" {
		t.Fatalf("after the bad tune: %s %+v", st.State, st.Target)
	}
	noTX(t, m, "failed tune")

	// A tune under way: the target is published, the network not tuned.
	g.hold.Store(true)
	done := make(chan error, 1)
	go func() { done <- m.Connect(context.Background(), mode.Target{ID: "xrf757 b"}) }()
	waitFor(t, "B published", func() bool {
		st := m.Status()
		return st.State == mode.StateConnecting && st.Target != nil && st.Target.ID == "XRF757 B"
	})
	noTX(t, m, "tune under way")
	g.hold.Store(false)
	close(g.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked to B", func() bool { return r.linked('B') && m.Status().State == mode.StateConnected })
	if !m.TuneReady(0) {
		t.Fatal("not ready once B is linked")
	}
	time.Sleep(100 * time.Millisecond)
	if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A got %d headers, %d frames, %d ends", len(h), len(fr), e)
	}

	// B takes a browser call.
	sess, _ := m.LinkSession()
	for i := 0; i < 3; i++ {
		if !m.SendSlotInTo(0, sess, *m.Status().Target, speech()) {
			t.Fatalf("frame %d refused on B", i)
		}
	}
	m.EndSlotTx()
	waitFor(t, "B's call", func() bool { _, _, e := r.sent('B'); return e == 1 })
}

// A tune that finishes after a later one does not mark the later one's
// target (tuneGen): the later tune's state stands.
func TestTuneStateOfLaterTune(t *testing.T) {
	m, _, _ := startGated(t)
	m.mu.Lock()
	old := m.tuneGen
	m.mu.Unlock()
	if err := m.Connect(context.Background(), mode.Target{ID: "xrf757 b", Host: "127.0.0.1", Port: 65536}); err == nil {
		t.Fatal("the bad tune worked")
	}
	m.setTuneState(old, tuneOK) // A's tune reporting late
	if m.TuneReady(0) {
		t.Fatal("an earlier tune's answer cleared the failed tune " + strconv.FormatUint(old, 10))
	}
}
