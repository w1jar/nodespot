package dv

// Regression tests of the review of the first IPSC3 version (try/ipsc3 at
// eabcb0d), adapted.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func linkedIPSC3Mode(t *testing.T, id string) (*Mode, *campNet, network.Sink) {
	m, n, s := startIPSC3Mode(t, ipsc3Env(testIPSC3), ipsc3Vals(nil))
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	if err := m.Connect(context.Background(), mode.Target{ID: id}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tuned")
	return m, n, s
}

// A call from the radio to TG 4000 unlinks on IPSC3 too, though 4000 is not
// on the server's list (the server's own unlink is 400).
func TestIPSC3RadioUnlink4000(t *testing.T) {
	m, _, _ := linkedIPSC3Mode(t, "3120")
	err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000})
	if id := targetID(m); id != "" {
		t.Errorf("target still %s, err=%v, note=%s", id, err, m.Status().Note)
	}
}

// After a new login the mode does not link again a talkgroup whose link has
// lapsed: the node never relinks by itself.
func TestIPSC3NoRelinkAfterLogin(t *testing.T) {
	m, n, s := linkedIPSC3Mode(t, "3120")
	n.setLive(false)
	s.Login(ctl.LoginPending, "")
	waitFor(t, "pending", func() bool { return m.Status().State == mode.StateStarting })
	s.Login(ctl.LoginOK, "")
	select {
	case tu := <-n.tunes:
		t.Errorf("mode sent Tune on lapsed TG %d at reconnect", tu.TG)
	case <-time.After(300 * time.Millisecond):
	}
}

// An IPSC3 tune never lapses, the call channel's included.
func TestIPSC3TuneNeverLapses(t *testing.T) {
	m, _, _ := linkedIPSC3Mode(t, "505")
	m.mu.Lock()
	defer m.mu.Unlock()
	if h := m.holdForLocked(m.nt); h > 0 {
		t.Errorf("call channel tune expires after %v", h)
	}
}

// On a duplex hat the call channel is a static of its own slot only: an
// untuned key-up on TS1 does not pick it.
func TestIPSC3CallChannelSlot(t *testing.T) {
	env := ipsc3Env(testIPSC3)
	env.RFBothSlots = true
	m, _, _ := startIPSC3Mode(t, env, ipsc3Vals(nil))
	m.mu.Lock()
	defer m.mu.Unlock()
	if tg, slot := m.onlyStaticLocked(0); tg != 505 || slot != 2 {
		t.Errorf("untuned default: tg %d slot %d, want the call channel on TS2", tg, slot)
	}
	if tg, _ := m.onlyStaticLocked(1); tg != 0 {
		t.Errorf("untuned TS1 got static %v", tg)
	}
}

// LinkDown: the tuned talkgroup's link is down when it lapsed, not while it
// is up, and only for the tuned target.
func TestIPSC3LinkDown(t *testing.T) {
	m, n, _ := linkedIPSC3Mode(t, "3120")
	tgt := mode.Target{ID: "3120"}
	if m.LinkDown(tgt) {
		t.Error("link down while up")
	}
	n.setLive(false)
	if !m.LinkDown(tgt) {
		t.Error("lapsed link not down")
	}
	if m.LinkDown(mode.Target{ID: "505"}) {
		t.Error("down for a target that is not tuned")
	}
}

// Regression tests of the second review (try/ipsc3 at 14744fb), adapted.

// A radio's TG 4000 while a network call is still being prebuffered unlinks
// and is not passed on.
func TestIPSC3UnlinkWhileReceiving(t *testing.T) {
	m, n, s := linkedIPSC3Mode(t, "3120")
	m.SetFrames(true)
	s.Header(network.CallHeader{Call: 1, TG: 3120, Slot: 2, SrcID: 1234567})
	recvT(t, m.RecvFrames(), "pending RX")
	err := m.SendHeader(network.CallHeader{TG: 4000, Slot: 2, SrcID: 2345678})
	if err == nil {
		h := recvT(t, n.starts, "outgoing header")
		t.Fatalf("forwarded TG %d, still tuned to %s", h.TG, targetID(m))
	}
	if !errors.Is(err, mode.ErrCallConsumed) || targetID(m) != "" {
		t.Fatalf("unlink failed: %v, tune %s", err, targetID(m))
	}
}

// A key-up with no talkgroup on a slot with nothing tuned is refused: it does
// not go out with the other slot's talkgroup.
func TestIPSC3UntunedSlot(t *testing.T) {
	env := ipsc3Env(testIPSC3)
	env.RFBothSlots = true
	m, n, _ := startIPSC3Mode(t, env, ipsc3Vals(nil))
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	if err := m.Connect(context.Background(), mode.Target{ID: "505", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tuned TS2")
	if err := m.SendHeader(network.CallHeader{Slot: 1, SrcID: 2345678}); err == nil {
		h := recvT(t, n.starts, "outgoing header")
		t.Fatalf("untuned TS1 sent TG %d on TS%d", h.TG, h.Slot)
	}
	// The tuned slot still talks on its own talkgroup.
	if err := m.SendHeader(network.CallHeader{Slot: 2, SrcID: 2345678}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "TS2 header"); h.TG != 505 || h.Slot != 2 {
		t.Fatalf("TS2 sent TG %d on TS%d", h.TG, h.Slot)
	}
}

func TestMigrateDashboardToken(t *testing.T) {
	for _, c := range []struct {
		opts, had, wantOpts, wantToken string
		changed                        bool
	}{
		{"ForceDMO=1", "", "ForceDMO=1", "", false},
		{"options=ForceDMO=1;DashboardToken=abc", "", "options=ForceDMO=1", "abc", true},
		{"ForceDMO=1, DashboardToken=abc", "", "ForceDMO=1", "abc", true},
		{"options=DashboardToken=a=b", "", "", "a=b", true},
		{"dashboardtoken = abc ;TS1_1=9, StartRef=4000", "", "TS1_1=9, StartRef=4000", "abc", true},
		{"options=TalkerAlias=1;DashboardToken=new", "kept", "options=TalkerAlias=1", "kept", true},
	} {
		s := mode.Settings{Values: map[string]string{KeyOptions: c.opts}}
		if c.had != "" {
			s.Values[KeyDashboardToken] = c.had
		}
		out, changed := MigrateDashboardToken(s)
		if changed != c.changed || out.Values[KeyOptions] != c.wantOpts || out.Values[KeyDashboardToken] != c.wantToken {
			t.Errorf("%q: changed %v, options %q, token %q; want %v, %q, %q", c.opts, changed,
				out.Values[KeyOptions], out.Values[KeyDashboardToken], c.changed, c.wantOpts, c.wantToken)
		}
		if _, has := out.Values[KeyOptions]; c.wantOpts == "" && has {
			t.Errorf("%q: empty options kept", c.opts)
		}
		if changed && s.Values[KeyOptions] != c.opts {
			t.Errorf("%q: the settings passed in were changed", c.opts)
		}
		if changed {
			d, _ := lookupDef(mode.DMR)
			if err := d.spec().CheckEnv(ipsc3Env(testIPSC3), mode.Settings{Values: ipsc3Vals(out.Values)}); err != nil {
				t.Errorf("%q: migrated settings refused: %v", c.opts, err)
			}
		}
	}
}
