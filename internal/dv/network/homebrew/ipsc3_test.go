package homebrew

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// testClock is the clock of the IPSC3 links (Net.now), moved by hand.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setClock(n *Net) *testClock {
	c := &testClock{t: time.Now()}
	n.mu.Lock()
	n.now = c.now
	n.mu.Unlock()
	return c
}

// startIPSC3 starts a DMR+ client with the ipsc3 option and a test clock.
func startIPSC3(t *testing.T, m *fakeMaster, extra map[string]string) (*Net, *recSink, *testClock) {
	t.Helper()
	o := map[string]string{"ipsc3": "true"}
	for k, v := range extra {
		o[k] = v
	}
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, o)
	c := setClock(n)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	return n, s, c
}

// keyUpDone waits for a whole key-up to tg after index base and checks it.
func keyUpDone(t *testing.T, m *fakeMaster, base int, tg uint32) {
	t.Helper()
	waitFor(t, "key-up", func() bool {
		ds := keyUpTo(m, base, tg)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, tg), tg)
}

// streams counts the streams sent to tg after index base.
func streams(m *fakeMaster, base int, tg uint32) int {
	seen := map[uint32]bool{}
	for _, d := range keyUpTo(m, base, tg) {
		seen[d.Stream] = true
	}
	return len(seen)
}

// A tune links its talkgroup with a key-up of silence, once: tuning it again
// while linked sends nothing, and another talkgroup replaces the link with
// its own key-up, without logging in again (as DMR+ does). TG 400 is the
// unlink; the parrot is not keyed.
func TestIPSC3TuneLinksOnce(t *testing.T) {
	m := newMaster(t)
	n, _, _ := startIPSC3(t, m, nil)
	ctx := context.Background()
	logins := m.count("RPTL")

	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)
	if tg, live := n.Camp(2); tg != 3120 || !live {
		t.Fatalf("camp %d live %t", tg, live)
	}
	base := len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	if err := n.Tune(ctx, ctl.Target{TG: 3121}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, base, 3121)
	if len(keyUpTo(m, base, 3120)) != 0 {
		t.Fatal("a linked talkgroup was linked again")
	}
	if tg, _ := n.Camp(2); tg != 3121 {
		t.Fatalf("camp %d, want 3121", tg)
	}
	time.Sleep(50 * time.Millisecond)
	if c := m.count("RPTL"); c != logins {
		t.Fatalf("%d logins, want %d: a retune logged in again", c, logins)
	}

	base = len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 9990}); err != nil {
		t.Fatal(err)
	}
	if err := n.Unlink(ctx); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, base, 400)
	if len(keyUpTo(m, base, 9990)) != 0 {
		t.Fatal("the parrot was keyed")
	}
	if tg, _ := n.Camp(2); tg != 0 {
		t.Fatalf("camp %d after the unlink", tg)
	}
}

// A call to the linked talkgroup goes straight out; once the link has lapsed
// (the default 30 s timeout less the margin), the call is preceded by a link
// key-up of its own, at least LinkGap before it. A private call ends the
// link.
func TestIPSC3CallLinksLapsedTalkgroup(t *testing.T) {
	m := newMaster(t)
	n, _, clk := startIPSC3(t, m, nil)
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)

	call := func(id uint64) {
		t.Helper()
		if err := n.StartTX(network.CallHeader{Call: id, SrcID: 1234567}); err != nil {
			t.Fatal(err)
		}
		if err := n.EndTX(id); err != nil {
			t.Fatal(err)
		}
	}
	base := len(dmrdTo(m, 0))
	clk.add(20 * time.Second)
	call(1)
	waitFor(t, "call", func() bool { return streams(m, base, 3120) == 1 })
	time.Sleep(30 * time.Millisecond)
	if s := streams(m, base, 3120); s != 1 {
		t.Fatalf("%d streams for a call on a live link, want 1", s)
	}

	// The call kept the link: 20 s later it is still up.
	clk.add(20 * time.Second)
	if _, live := n.Camp(2); !live {
		t.Fatal("the call did not keep the link")
	}
	clk.add(time.Duration(DefaultCampTimeout - campMargin))
	if _, live := n.Camp(2); live {
		t.Fatal("the link did not lapse")
	}

	base = len(dmrdTo(m, 0))
	t0 := time.Now()
	call(2)
	if d := time.Since(t0); d < LinkGap {
		t.Fatalf("StartTX returned after %v, before the link gap", d)
	}
	waitFor(t, "link and call", func() bool { return streams(m, base, 3120) == 2 })
	ds := keyUpTo(m, base, 3120)
	first := ds[0].Stream
	var linkEnd int
	for i, d := range ds {
		if d.Stream != first {
			if linkEnd == 0 || ds[linkEnd].DType != dtTerminator {
				t.Fatalf("the call started before the link key-up ended: %+v", ds[:i+1])
			}
			break
		}
		linkEnd = i
	}
	if _, live := n.Camp(2); !live {
		t.Fatal("not linked after the call")
	}

	if err := n.StartTX(network.CallHeader{Call: 3, SrcID: 1234567, TG: 2345678, Private: true}); err != nil {
		t.Fatal(err)
	}
	_ = n.EndTX(3)
	if tg, _ := n.Camp(2); tg != 0 {
		t.Fatalf("camp %d after a private call", tg)
	}
}

// While the tuned talkgroup is linked only it plays; once its link has lapsed
// the slot plays what the server sends (its call channel), and voice on the
// tuned talkgroup brings the link back. Tuning the call channel ends a live
// link with TG 400, and sends nothing when there is none.
func TestIPSC3LapsedLinkPlaysServer(t *testing.T) {
	m := newMaster(t)
	n, s, clk := startIPSC3(t, m, nil)
	ctx := context.Background()
	var st network.Statics
	st.Known = true
	st.Slot[0] = []uint32{505}
	n.SetStatics(st)
	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)

	sendCall(m, 2, 10, 505, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 0 {
		t.Fatal("the call channel played while linked")
	}
	clk.add(DefaultCampTimeout)
	sendCall(m, 2, 11, 505, 3, true)
	waitFor(t, "call channel after the lapse", func() bool { return s.nHdr() == 1 && s.nEnd() == 1 })

	sendCall(m, 2, 12, 3120, 3, true)
	waitFor(t, "tuned", func() bool { return s.nHdr() == 2 && s.nEnd() == 2 })
	if _, live := n.Camp(2); !live {
		t.Fatal("voice on the tuned talkgroup did not bring the link back")
	}

	base := len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 505}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, base, 400)
	base = len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, base, 3120)
	clk.add(DefaultCampTimeout)
	base = len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 505}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if ds := dmrdTo(m, 0)[base:]; len(ds) != 0 {
		t.Fatalf("tuning the call channel with no live link sent %+v", ds[0])
	}
}

// After a new login the tuned talkgroup is linked again while its link is
// still up, and not once it has lapsed (that would say "now linked" for a
// talkgroup left long ago).
func TestIPSC3RelinkAfterLogin(t *testing.T) {
	m := newMaster(t)
	n, s, clk := startIPSC3(t, m, nil)
	if err := n.Tune(context.Background(), ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)

	base := len(dmrdTo(m, 0))
	m.reply([]byte("MSTNAK\x00\x00\x00\x00"))
	keyUpDone(t, m, base, 3120)

	clk.add(DefaultCampTimeout)
	logins := s.nLogin(ctl.LoginOK)
	base = len(dmrdTo(m, 0))
	m.reply([]byte("MSTNAK\x00\x00\x00\x00"))
	waitFor(t, "login", func() bool { return s.nLogin(ctl.LoginOK) > logins })
	time.Sleep(100 * time.Millisecond)
	if len(keyUpTo(m, base, 3120)) != 0 {
		t.Fatal("a lapsed link was linked again after the login")
	}
}

// The server's own prompts come from the talkgroup's number ("3120 now
// linked", "3120 unlinked") and do not keep the link: the one it plays when
// the link times out must not restart the link's timer. A call from someone
// else on the talkgroup does.
func TestIPSC3ServerPromptKeepsNoLink(t *testing.T) {
	m := newMaster(t)
	n, s, clk := startIPSC3(t, m, nil)
	n.SetCampTimeouts(func(uint32) time.Duration { return 90 * time.Second })
	if err := n.Tune(context.Background(), ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)
	sendCallFrom(m, 2, 20, 3120, 3120, 3, true) // "now linked"
	waitFor(t, "prompt", func() bool { return s.nEnd() == 1 })
	_, until, window := n.CampUntil(2)
	if window != 88*time.Second {
		t.Errorf("window %v, want 88 s (90 s less the margin)", window)
	}
	clk.add(87 * time.Second)
	sendCallFrom(m, 2, 21, 3120, 3120, 3, true) // "unlinked"
	waitFor(t, "prompt", func() bool { return s.nEnd() == 2 })
	clk.add(2 * time.Second)
	if _, live := n.Camp(2); live {
		t.Fatal("the server's prompt kept the link")
	}
	sendCall(m, 2, 22, 3120, 3, true)
	waitFor(t, "call", func() bool { return s.nEnd() == 3 })
	if _, live := n.Camp(2); !live {
		t.Fatal("a call on the talkgroup did not bring the link back")
	}
	if tg, u, _ := n.CampUntil(2); tg != 3120 || !u.After(until) {
		t.Errorf("CampUntil %d %v: the call did not move the drop time on from %v", tg, u, until)
	}
}

// The server's link timeout of a talkgroup is used when told.
func TestIPSC3CampTimeouts(t *testing.T) {
	m := newMaster(t)
	n, _, clk := startIPSC3(t, m, nil)
	n.SetCampTimeouts(func(tg uint32) time.Duration {
		if tg == 3120 {
			return 300 * time.Second
		}
		return 0
	})
	if err := n.Tune(context.Background(), ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	keyUpDone(t, m, 0, 3120)
	clk.add(250 * time.Second)
	if _, live := n.Camp(2); !live {
		t.Fatal("lapsed before the talkgroup's own timeout")
	}
	clk.add(50 * time.Second)
	if _, live := n.Camp(2); live {
		t.Fatal("not lapsed after the talkgroup's own timeout")
	}
}

// Without the option nothing changes: a DMR+ retune logs in again, and
// unlinks with TG 4000.
func TestIPSC3OffKeepsDMRPlus(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	if tg, _ := n.Camp(2); tg != 0 {
		t.Fatal("a camp without IPSC3")
	}
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 3120}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "kerchunk", func() bool { return len(keyUpTo(m, 0, 3120)) > 0 })
	logins := s.nLogin(ctl.LoginOK)
	if err := n.Tune(ctx, ctl.Target{TG: 3121}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "relogin", func() bool { return s.nLogin(ctl.LoginOK) > logins })
	base := len(dmrdTo(m, 0))
	if err := n.Unlink(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "unlink", func() bool { return len(keyUpTo(m, base, 4000)) > 0 })
}
