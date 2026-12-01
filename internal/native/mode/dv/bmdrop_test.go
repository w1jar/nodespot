package dv

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// dropNet is a fake network that logs, in order, the kerchunks a tune makes:
// "drop TS2" (a kerchunk to TG 4000) and "tune 93 TS2".
type dropNet struct {
	*chanNet
	mu  sync.Mutex
	seq []string
}

func (n *dropNet) DropDynamics(_ context.Context, slot int) error {
	n.mu.Lock()
	n.seq = append(n.seq, fmt.Sprintf("drop TS%d", slot))
	n.mu.Unlock()
	return nil
}

func (n *dropNet) Tune(ctx context.Context, t ctl.Target) error {
	n.mu.Lock()
	n.seq = append(n.seq, fmt.Sprintf("tune %d TS%d", t.TG, t.Slot))
	n.mu.Unlock()
	return n.chanNet.Tune(ctx, t)
}

// take returns what was sent since the last call.
func (n *dropNet) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.seq
	n.seq = nil
	return s
}

type dropRig struct {
	m   *Mode
	n   *dropNet
	log *syncBuf
	now func() time.Time
}

// newDropRig is a logged-in Homebrew BrandMeister mode on both slots with
// nothing sent yet, on a fake clock. conn and opts are the connection and
// options settings.
func newDropRig(t *testing.T, name, conn, opts string) *dropRig {
	t.Helper()
	r := &dropRig{n: &dropNet{chanNet: newChanNet(network.CodecAMBE)}, log: &syncBuf{}}
	var mu sync.Mutex
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	r.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, RFBothSlots: true, Now: r.now,
		IsBMMaster: func(string) bool { return true }, Log: slog.New(slog.NewTextHandler(r.log, nil))}
	s := bmSettings(conn)
	if name != mode.BM {
		s = mode.Settings{Values: base[name], Reflectors: reflectors}
	}
	if opts != "" {
		s = s.Clone()
		s.Values[KeyOptions] = opts
	}
	m, err := New(name, env, s, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return r.n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour, DropGap: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.m = m
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	recvT(t, r.n.ran, "network run").Login(ctl.LoginOK, "")
	waitFor(t, "login", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.loggedIn })
	return r
}

func (r *dropRig) tune(t *testing.T, tg string, slot int) {
	t.Helper()
	if err := r.m.Connect(context.Background(), mode.Target{ID: tg, Slot: slot}); err != nil {
		t.Fatal(err)
	}
}

func dyn(tg, slot int) bmapi.Subscription {
	return bmapi.Subscription{Slot: slot, Talkgroup: tg, Kind: bmapi.KindDynamic}
}

func wantSeq(t *testing.T, r *dropRig, want ...string) {
	t.Helper()
	if got := r.n.take(); !reflect.DeepEqual(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
}

// A tune to a new talkgroup sends TG 4000 on the slot, then the talkgroup,
// when the node cannot tell what the slot holds.
func TestDropBeforeTuneUnknown(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	changed := make(chan struct{}, 4)
	r.m.OnBMChange(func() { changed <- struct{}{} })
	r.tune(t, "93", 2)
	wantSeq(t, r, "drop TS2", "tune 93 TS2")
	recvT(t, changed, "profile refetch request")
	if l := r.log.String(); !strings.Contains(l, "BrandMeister: dropping dynamics on TS2 before tuning TG 93") {
		t.Errorf("log %q", l)
	}
	// The slot is now known to hold TG 93 only: the same talkgroup again,
	// and the same talkgroup on a slot nobody used, differ.
	r.tune(t, "93", 2)
	wantSeq(t, r, "tune 93 TS2")
	quiet(t, changed, "profile refetch request")
	r.tune(t, "3100", 2)
	wantSeq(t, r, "drop TS2", "tune 3100 TS2")
}

// Three favorites in a row leave one dynamic on the slot: every tune drops
// the old one first.
func TestDropBeforeTuneEachTune(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.tune(t, "91", 2)
	r.n.take()
	r.tune(t, "93", 2)
	wantSeq(t, r, "drop TS2", "tune 93 TS2")
	r.tune(t, "3100", 2)
	wantSeq(t, r, "drop TS2", "tune 3100 TS2")
}

// The profile says the talkgroup is the slot's only dynamic: no 4000.
func TestDropSkippedWhenOnlyDynamic(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.m.BMFacts([]bmapi.Subscription{dyn(93, 2), dyn(94, 1)}, r.now())
	r.tune(t, "93", 2)
	wantSeq(t, r, "tune 93 TS2")
	// Another dynamic on the slot: dropped.
	r.m.BMFacts([]bmapi.Subscription{dyn(93, 2), dyn(91, 2)}, r.now())
	r.tune(t, "93", 2)
	wantSeq(t, r, "drop TS2", "tune 93 TS2")
	// A profile with no dynamics on the slot (and a static there): no 4000.
	r.m.BMFacts(statics(92, 2), r.now())
	r.tune(t, "93", 2)
	wantSeq(t, r, "tune 93 TS2")
}

// A talkgroup that is dynamic on the other slot is dropped there first: it
// moves instead of doubling.
func TestDropMovesFromOtherSlot(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.m.BMFacts([]bmapi.Subscription{dyn(91, 2)}, r.now())
	r.tune(t, "91", 1)
	wantSeq(t, r, "drop TS2", "tune 91 TS1")
	if l := r.log.String(); !strings.Contains(l, "BrandMeister: TG 91 moved from TS2 to TS1") {
		t.Errorf("log %q", l)
	}
	// The dropped slot's dynamics are gone from the status line facts.
	for _, f := range r.m.dyn.facts {
		if f.Slot == 2 {
			t.Errorf("fact %+v kept", f)
		}
	}
	if d := detail(r.m); !strings.Contains(d, "TS1") || strings.Contains(d, "TS2") {
		t.Errorf("detail %q", d)
	}
	// From the local tracking alone (no profile): TG 92 tuned on TS2, then on
	// TS1, with TS1 known empty.
	r2 := newDropRig(t, mode.BM, "", "")
	r2.m.BMFacts(nil, r2.now())
	r2.tune(t, "92", 2)
	wantSeq(t, r2, "tune 92 TS2")
	r2.tune(t, "92", 1)
	wantSeq(t, r2, "drop TS2", "tune 92 TS1")
}

// The other slot's dynamics other than the talkgroup, and both drops.
func TestDropMoveAndOwn(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.m.BMFacts([]bmapi.Subscription{dyn(91, 2), dyn(93, 1)}, r.now())
	r.tune(t, "91", 1)
	wantSeq(t, r, "drop TS2", "drop TS1", "tune 91 TS1")
}

// A static on the other slot still refuses the tune and sends nothing; a
// talkgroup static on the slot is only linked.
func TestDropStatics(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.m.BMFacts(statics(92, 1), r.now())
	err := r.m.Connect(context.Background(), mode.Target{ID: "92", Slot: 2})
	if _, ok := err.(*mode.SlotBlockedError); !ok {
		t.Fatalf("Connect: %v", err)
	}
	wantSeq(t, r)
	r.tune(t, "92", 1)
	wantSeq(t, r, "tune 92 TS1")
}

// With the kerchunk off, the tune only changes the target.
func TestDropKerchunkOff(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "tune_kerchunk=false")
	r.m.BMFacts([]bmapi.Subscription{dyn(91, 2)}, r.now())
	r.tune(t, "91", 1)
	wantSeq(t, r, "tune 91 TS1")
}

// A login forgets what the node knew of the slots.
func TestDropAfterLogin(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.tune(t, "93", 2)
	r.n.take()
	r.m.mu.Lock()
	r.m.loggedIn = false
	r.m.mu.Unlock()
	r.m.onLogin(context.Background(), ctl.LoginOK, "")
	r.tune(t, "93", 2)
	wantSeq(t, r, "drop TS2", "tune 93 TS2")
}

// An RF call's retune, Rewind and TGIF are unchanged.
func TestDropNotForRFRewindTGIF(t *testing.T) {
	r := newDropRig(t, mode.BM, "", "")
	r.tune(t, "91", 1)
	r.n.take()
	if err := r.m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 93, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	wantSeq(t, r, "tune 93 TS2")

	rw := newDropRig(t, mode.BM, "rewind", "")
	rw.tune(t, "93", 2)
	wantSeq(t, rw, "tune 93 TS2")

	tg := newDropRig(t, mode.TGIF, "", "")
	tg.tune(t, "93", 2)
	wantSeq(t, tg, "tune 93 TS2")
}
