package dv

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// puNet is a network that records, in order, its calls to TG 4000,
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
func (n *puNet) UnlinkIdle(_ context.Context, slot int) error {
	n.note(fmt.Sprintf("4000 TS%d", slot))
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

func startIdle(t *testing.T, name string, env mode.Env) (*Mode, *puNet, network.Sink) {
	t.Helper()
	return startIdleS(t, name, env, base[name])
}

func startIdleS(t *testing.T, name string, env mode.Env, vals map[string]string) (*Mode, *puNet, network.Sink) {
	t.Helper()
	n := &puNet{chanNet: newChanNet(network.CodecAMBE)}
	env.Callsign, env.DMRID = "N0CALL", 1234567
	m, err := New(name, env, mode.Settings{Values: vals}, Options{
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

// TGIF: a duplex login sends the call on both slots when nothing is
// tuned, and again on both before the logout.
func TestTGIFIdleUnlinkDuplexIdle(t *testing.T) {
	m, n, sink := startIdle(t, mode.TGIF, mode.Env{RFBothSlots: true})
	loggedIn(t, m, sink, 2, n)
	if got := n.events(); !eqs(got, []string{"4000 TS1", "4000 TS2"}) {
		t.Fatalf("at login: %v", got)
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	want := []string{"4000 TS1", "4000 TS2", "4000 TS1", "4000 TS2", "logout"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

// A slot with a tune pending gets no call at login; the other slot does.
func TestTGIFIdleUnlinkSkipsTunedSlot(t *testing.T) {
	m, n, sink := startIdle(t, mode.TGIF, mode.Env{RFBothSlots: true})
	if err := m.Connect(context.Background(), mode.Target{ID: "1997", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	loggedIn(t, m, sink, 2, n)
	want := []string{"4000 TS2", "tune 1997 TS1"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("at login: %v, want %v", got, want)
	}
	// Both slots tuned: nothing at all at the next login.
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	want = append(want, "4000 TS1", "4000 TS2", "logout")
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("after stop: %v, want %v", got, want)
	}
}

// Simplex (and Split, which is a simplex login on the network's TS2): the
// single slot, TS2, only when nothing is tuned.
func TestTGIFIdleUnlinkSimplexAndSplit(t *testing.T) {
	for name, env := range map[string]mode.Env{"simplex": {}, "split": {RFSplit: true}} {
		m, n, sink := startIdle(t, mode.TGIF, env)
		loggedIn(t, m, sink, 1, n)
		if got := n.events(); !eqs(got, []string{"4000 TS2"}) {
			t.Fatalf("%s at login: %v", name, got)
		}
		_ = m.Stop()
		want := []string{"4000 TS2", "4000 TS2", "logout"}
		if got := n.events(); !eqs(got, want) {
			t.Fatalf("%s events %v, want %v", name, got, want)
		}

		// With a tune waiting for the login: none at login, one before logout.
		m, n, sink = startIdle(t, mode.TGIF, env)
		if err := m.Connect(context.Background(), mode.Target{ID: "1997"}); err != nil {
			t.Fatal(err)
		}
		loggedIn(t, m, sink, 1, n)
		waitFor(t, "tune", func() bool { return len(n.events()) >= 1 })
		_ = m.Stop()
		want = []string{"tune 1997 TS0", "4000 TS2", "logout"}
		if got := n.events(); !eqs(got, want) {
			t.Fatalf("%s tuned: events %v, want %v", name, got, want)
		}
	}
}

// DMR+ on another master and BrandMeister over Rewind send no call to TG 4000.
func TestOtherModesSendNoIdleUnlink(t *testing.T) {
	for _, name := range []string{mode.DMR, mode.BM} {
		for _, env := range []mode.Env{{}, {RFBothSlots: true}} {
			// BM: no hat, so Rewind. DMR+: IsBMMaster says no.
			env.IsBMMaster = func(string) bool { return false }
			m, n, sink := startIdle(t, name, env)
			sink.Login(ctl.LoginOK, "")
			time.Sleep(50 * time.Millisecond)
			_ = m.Stop()
			if got := n.events(); !eqs(got, []string{"logout"}) {
				t.Errorf("%s %+v: events %v", name, env, got)
			}
		}
	}
}

func bmVals(key string) map[string]string {
	v := map[string]string{}
	for k, x := range base[mode.BM] {
		v[k] = x
	}
	v["connection"] = mode.ConnHomebrew
	if key != "" {
		v[KeyBMAPIKey] = key
	}
	return v
}

// bmDrops records the API drops the mode asks the node for at login.
type bmDrops struct {
	mu    sync.Mutex
	slots []int
}

func (d *bmDrops) fn(_ context.Context, slot int) bool {
	d.mu.Lock()
	d.slots = append(d.slots, slot)
	d.mu.Unlock()
	return true
}
func (d *bmDrops) got() []int {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := slices.Clone(d.slots)
	slices.Sort(s)
	return s
}

// BrandMeister without an API key: 4000 on both slots (duplex) at login and
// before the logout, the one slot on simplex; a tuned slot gets none at login.
func TestBMNoKeyIdleUnlink(t *testing.T) {
	env := mode.Env{Hat: duplexHat, RFBothSlots: true}
	m, n, sink := startIdleS(t, mode.BM, env, bmVals(""))
	loggedIn(t, m, sink, 2, n)
	if got := n.events(); !eqs(got, []string{"4000 TS1", "4000 TS2"}) {
		t.Fatalf("at login: %v", got)
	}
	_ = m.Stop()
	want := []string{"4000 TS1", "4000 TS2", "4000 TS1", "4000 TS2", "logout"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("duplex %v, want %v", got, want)
	}

	// A slot with a tune pending gets none at login.
	m, n, sink = startIdleS(t, mode.BM, env, bmVals(""))
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	loggedIn(t, m, sink, 2, n)
	if got := n.events(); !eqs(got, []string{"4000 TS2", "tune 91 TS1"}) {
		t.Fatalf("tuned slot at login: %v", got)
	}
	_ = m.Stop()

	m, n, sink = startIdleS(t, mode.BM, mode.Env{Hat: duplexHat}, bmVals(""))
	loggedIn(t, m, sink, 1, n)
	_ = m.Stop()
	want = []string{"4000 TS2", "4000 TS2", "logout"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("simplex %v, want %v", got, want)
	}
}

// BrandMeister with an API key: no 4000, ever; the idle slots of a login are
// dropped through the API (the node's hook), a tuned slot is not.
func TestBMWithKeyUsesAPIDrop(t *testing.T) {
	d := &bmDrops{}
	env := mode.Env{Hat: duplexHat, RFBothSlots: true, BMDropDynamics: d.fn}
	m, n, sink := startIdleS(t, mode.BM, env, bmVals("test-key"))
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "api drops", func() bool { return len(d.got()) == 2 })
	if got := d.got(); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("drops %v", got)
	}
	_ = m.Stop()
	if got := n.events(); !eqs(got, []string{"logout"}) {
		t.Fatalf("with a key: %v", got)
	}

	d = &bmDrops{}
	env.BMDropDynamics = d.fn
	m, n, sink = startIdleS(t, mode.BM, env, bmVals("test-key"))
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	loggedIn(t, m, sink, 1, n)
	waitFor(t, "api drop", func() bool { return len(d.got()) == 1 })
	time.Sleep(50 * time.Millisecond)
	if got := d.got(); !slices.Equal(got, []int{2}) {
		t.Fatalf("drops %v, want only TS2", got)
	}
	_ = m.Stop()
	if got := n.events(); !eqs(got, []string{"tune 91 TS1", "logout"}) {
		t.Fatalf("with a key: %v", got)
	}
}

// A tune of a slot whose login drop is still running cancels it and waits for
// it, so the drop never lands after the tune.
func TestBMLoginDropSettlesBeforeTune(t *testing.T) {
	var mu sync.Mutex
	var ev []string
	note := func(s string) { mu.Lock(); ev = append(ev, s); mu.Unlock() }
	started := make(chan struct{})
	env := mode.Env{Hat: duplexHat, BMDropDynamics: func(ctx context.Context, slot int) bool {
		close(started)
		<-ctx.Done()
		note("drop ended")
		return false
	}}
	m, n, sink := startIdleS(t, mode.BM, env, bmVals("test-key"))
	sink.Login(ctl.LoginOK, "")
	recvT(t, started, "drop start")
	if err := m.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	note("tuned")
	mu.Lock()
	got := slices.Clone(ev)
	mu.Unlock()
	if !eqs(got, []string{"drop ended", "tuned"}) {
		t.Fatalf("order %v", got)
	}
	_ = m.Stop()
	_ = n
}

// DMR+ pointed at a BrandMeister master logs in the same way and has no API
// key: it falls back to 4000, as the BrandMeister mode does without one.
func TestDMRPlusBMMasterIdleUnlink(t *testing.T) {
	env := mode.Env{IsBMMaster: func(string) bool { return true }}
	m, n, sink := startIdle(t, mode.DMR, env)
	loggedIn(t, m, sink, 1, n)
	_ = m.Stop()
	want := []string{"4000 TS2", "4000 TS2", "logout"}
	if got := n.events(); !eqs(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

// TGIF in Duplex with nothing tuned or restored: the login reaches the call
// on TS1 and TS2 before any tune, and each send is logged at Info with the
// mode name and the reason.
func TestTGIFDuplexLoginLogsAndReachesTS2(t *testing.T) {
	var mu sync.Mutex
	var buf strings.Builder
	h := slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), &slog.HandlerOptions{Level: slog.LevelInfo})
	m, n, sink := startIdle(t, mode.TGIF, mode.Env{RFBothSlots: true, Log: slog.New(h)})
	loggedIn(t, m, sink, 2, n)
	if got := n.events(); !eqs(got, []string{"4000 TS1", "4000 TS2"}) {
		t.Fatalf("at login: %v", got)
	}
	_ = m.Stop()
	mu.Lock()
	out := buf.String()
	mu.Unlock()
	for _, want := range []string{"tgif: unlink: 4000 on TS2 (login, nothing to tune)", "tgif: unlink: 4000 on TS1 (login, nothing to tune)", "tgif: unlink: 4000 on TS2 (stop)"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// gateNet is a puNet whose calls to TG 4000 wait until let is closed: in
// says one has started, out that it has returned.
type gateNet struct {
	*puNet
	in, out chan struct{}
	let     chan struct{}
}

func (n *gateNet) UnlinkIdle(ctx context.Context, slot int) error {
	n.in <- struct{}{}
	<-n.let
	defer func() { n.out <- struct{}{} }()
	return n.puNet.UnlinkIdle(ctx, slot)
}

// A tune made while the login is still being handled (its call to TG 4000
// is under way) keeps its status: the login does not set Ready over it.
func TestTuneDuringLoginKeepsStatus(t *testing.T) {
	n := &gateNet{puNet: &puNet{chanNet: newChanNet(network.CodecAMBE)},
		in: make(chan struct{}, 4), out: make(chan struct{}, 4), let: make(chan struct{})}
	m, err := New(mode.TGIF, mode.Env{Callsign: "N0CALL", DMRID: 1234567}, mode.Settings{Values: base[mode.TGIF]}, Options{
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
	sink.Login(ctl.LoginOK, "")
	recvT(t, n.in, "call to TG 4000")
	if err := m.Connect(context.Background(), mode.Target{ID: "3100"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	close(n.let)
	recvT(t, n.out, "call to TG 4000 done")
	time.Sleep(100 * time.Millisecond) // the rest of the login handling
	if st := m.Status(); st.State != mode.StateConnected || st.Detail != "TG 3100" {
		t.Errorf("status %s %q, want connected %q", st.State, st.Detail, "TG 3100")
	}
}
