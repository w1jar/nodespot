package homebrew

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// setHang sets the call hang of n (the call_hang option is whole seconds,
// too long for a test).
func setHang(n *Net, d time.Duration) {
	n.mu.Lock()
	n.hangFor = d
	n.mu.Unlock()
}

// Two statics on one slot at once: the first call plays to its end and the
// other stream is not heard meanwhile (it used to replace the first, and
// the two took turns). Once the first has ended, the next call plays.
func TestFirstCallWins(t *testing.T) {
	for _, mode := range []string{ctl.ModeDMR, ctl.ModeTGIF} {
		t.Run(mode, func(t *testing.T) {
			m := newMaster(t)
			_, s, _, _ := start(t, mode, m, testPW, map[string]string{"tune_kerchunk": "false"})
			waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
			sendCall(m, 2, 1, 91, 3, false)  // its end is lost
			sendCall(m, 2, 2, 3100, 3, true) // arrives meanwhile
			waitFor(t, "first ended", func() bool { return s.nEnd() == 1 })
			s.mu.Lock()
			hdrs, nv := append([]network.CallHeader(nil), s.hdrs...), len(s.voice)
			s.mu.Unlock()
			if len(hdrs) != 1 || hdrs[0].TG != 91 || nv != 3 {
				t.Fatalf("headers %+v, %d voice frames: want only TG 91's", hdrs, nv)
			}
			sendCall(m, 2, 3, 3100, 3, true)
			waitFor(t, "next", func() bool { return s.nHdr() == 2 && s.nEnd() == 2 })
		})
	}
}

// After a group call ends, only its talkgroup plays on the slot for the
// call hang; a new call on it starts the hang again; private calls pass;
// once the hang is over every talkgroup plays again.
func TestCallHang(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	const hang = 600 * time.Millisecond
	setHang(n, hang)

	sendCall(m, 2, 1, 91, 3, true)
	waitFor(t, "91", func() bool { return s.nEnd() == 1 })
	if tg, slot, left := n.HangTG(2); tg != 91 || slot != 2 || left <= 0 || left > hang {
		t.Fatalf("HangTG = %d, TS%d, %s", tg, slot, left)
	}
	sendCall(m, 2, 2, 3100, 3, true)
	sendCall(m, 1, 3, 91, 3, true) // the same number on the other slot is another talkgroup
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("another talkgroup played during the call hang")
	}
	sendCallTo(m, 2, 4, 1234, true, 3)
	waitFor(t, "private", func() bool { return s.nEnd() == 2 })

	// 91 again, late in the hang: it plays and the hang starts again
	time.Sleep(hang - 250*time.Millisecond)
	sendCall(m, 2, 5, 91, 3, true)
	waitFor(t, "91 again", func() bool { return s.nEnd() == 3 })
	time.Sleep(300 * time.Millisecond) // past the first hang
	sendCall(m, 2, 6, 3100, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 3 {
		t.Fatal("the hang did not start again with the new call on its talkgroup")
	}

	waitFor(t, "hang over", func() bool { tg, _, _ := n.HangTG(2); return tg == 0 })
	sendCall(m, 2, 7, 3100, 3, true)
	waitFor(t, "3100", func() bool { return s.nEnd() == 4 })
}

// A call whose end is lost starts the hang at the rx timeout.
func TestCallHangAfterTimeout(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	setHang(n, 2*time.Second)
	sendCall(m, 2, 1, 91, 3, false)
	waitFor(t, "timeout", func() bool { return s.nEnd() == 1 })
	if tg, _, _ := n.HangTG(2); tg != 91 {
		t.Fatalf("HangTG = %d after a lost end", tg)
	}
}

// A tune and an unlink end the hang; a tuned slot plays only its talkgroup;
// a release sends nothing to the master and leaves the hang running, and
// the talkgroup it was tuned to still plays (it is not gone).
func TestTuneReleaseAndHang(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	setHang(n, 5*time.Second)

	sendCall(m, 2, 1, 91, 3, true)
	waitFor(t, "91", func() bool { return s.nEnd() == 1 })
	if err := n.Tune(ctx, ctl.Target{TG: 3100}); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatal("a tune left the hang running")
	}
	sendCall(m, 2, 2, 91, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("a static played while another talkgroup is tuned")
	}
	sendCall(m, 2, 3, 3100, 3, true)
	waitFor(t, "tuned", func() bool { return s.nEnd() == 2 })

	before := len(m.tags())
	if err := n.ReleaseSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 3100 {
		t.Fatalf("hang %d after a release, want 3100's to run on", tg)
	}
	sendCall(m, 2, 4, 91, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 2 {
		t.Fatal("a static played during the hang of the released talkgroup")
	}
	sendCall(m, 2, 5, 3100, 3, true) // not gone: it plays
	waitFor(t, "released talkgroup plays", func() bool { return s.nEnd() == 3 })
	if after := len(m.tags()); after != before {
		t.Fatalf("ReleaseSlot sent %v", m.tags()[before:])
	}

	setHang(n, 5*time.Second)
	if err := n.Unlink(ctx); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatal("an unlink left the hang running")
	}
}

// With dualSlot each slot has its own hang and its own first call.
func TestCallHangDualSlot(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"rf_slots": "3", "tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	setHang(n, 5*time.Second)
	sendCall(m, 1, 1, 91, 3, true)
	waitFor(t, "TS1", func() bool { return s.nEnd() == 1 })
	sendCall(m, 2, 2, 3100, 3, true) // TS2 has no hang
	waitFor(t, "TS2", func() bool { return s.nEnd() == 2 })
	if tg, _, _ := n.HangTG(1); tg != 91 {
		t.Fatalf("TS1 hang %d", tg)
	}
	if tg, _, _ := n.HangTG(2); tg != 3100 {
		t.Fatalf("TS2 hang %d", tg)
	}
	if err := n.Tune(context.Background(), ctl.Target{TG: 92, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 3100 {
		t.Fatal("tuning TS1 ended TS2's hang")
	}
	if tg, _, _ := n.HangTG(1); tg != 0 {
		t.Fatal("tuning TS1 left its hang running")
	}
}

func TestCallHangOption(t *testing.T) {
	for _, c := range []struct {
		mode, v string
		want    time.Duration
	}{
		{ctl.ModeDMR, "", DefaultCallHang * time.Second},
		{ctl.ModeTGIF, "", DefaultCallHang * time.Second},
		{ctl.ModeDMR, "0", 0},
		{ctl.ModeDMR, "25", 25 * time.Second},
		{ctl.ModeDMR, "-3", 0},
		{ctl.ModeDMR, "9999", MaxCallHang * time.Second},
	} {
		o := map[string]string{}
		if c.v != "" {
			o["call_hang"] = c.v
		}
		n, err := New(ctl.NetConfig{Mode: c.mode, Address: "192.0.2.1", Port: 62031, Password: "x", Options: o}, testID)
		if err != nil {
			t.Fatal(err)
		}
		if !n.arb || n.hangFor != c.want {
			t.Errorf("%s call_hang=%q: arb %t hang %s, want %s", c.mode, c.v, n.arb, n.hangFor, c.want)
		}
	}
}
