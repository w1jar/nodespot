package homebrew

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
)

// After a slot's talkgroup is unlinked, the call on it that was on air ends
// at once and the rest of it is not heard; a later call to that talkgroup
// on that slot is not heard either and is logged once; other talkgroups
// (statics) still play; a new tune of the slot hears it again.
func TestUnlinkedTalkgroupNotHeard(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"rf_slots": "3", "tune_kerchunk": "false"})
	lb := &logBuf{}
	n.SetLogger(slog.New(slog.NewTextHandler(lb, nil)))
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 91, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 1, 50, 91, 3, false) // on air, no end yet
	waitFor(t, "call on 91", func() bool { return s.nHdr() == 1 })
	if err := n.ForgetSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if s.nEnd() != 1 {
		t.Fatalf("the call on air did not end at the unlink: %d ends", s.nEnd())
	}
	sendCall(m, 1, 50, 91, 3, true) // the rest of it
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 || s.nEnd() != 1 {
		t.Fatalf("rest of the call heard: %d headers %d ends", s.nHdr(), s.nEnd())
	}
	if strings.Contains(lb.String(), "still arriving") {
		t.Fatalf("the call on air was logged as a failed unlink:\n%s", lb.String())
	}
	sendCall(m, 1, 51, 91, 3, true) // a new call: the master still has 91
	sendCall(m, 1, 52, 91, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatalf("a later call on 91 was heard")
	}
	if c := strings.Count(lb.String(), "TG 91 still arriving on TS1"); c != 1 {
		t.Fatalf("logged %d times:\n%s", c, lb.String())
	}
	sendCall(m, 1, 53, 9, 3, true) // a static on the slot still plays
	waitFor(t, "static", func() bool { return s.nHdr() == 2 && s.nEnd() == 2 })
	sendCall(m, 2, 54, 91, 3, true) // 91 on the other slot is not affected
	waitFor(t, "TS2", func() bool { return s.nHdr() == 3 && s.nEnd() == 3 })
	if err := n.Tune(ctx, ctl.Target{TG: 91, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 1, 55, 91, 3, true)
	waitFor(t, "retuned", func() bool { return s.nHdr() == 4 })
}

// Unlink (the TG 4000 way) and a single-slot Forget drop the talkgroup too.
func TestUnlinkedTalkgroupSingleSlot(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	for i, unlink := range []func(context.Context) error{n.Unlink, n.Forget} {
		if err := n.Tune(ctx, ctl.Target{TG: 91}); err != nil {
			t.Fatal(err)
		}
		if err := unlink(ctx); err != nil {
			t.Fatal(err)
		}
		before := s.nHdr()
		sendCall(m, 2, uint32(60+i), 91, 3, true)
		time.Sleep(100 * time.Millisecond)
		if s.nHdr() != before {
			t.Fatalf("unlink %d: 91 still heard", i)
		}
	}
}

// TGIF is not filtered (as with the tuned-talkgroup filter).
func TestUnlinkedTalkgroupTGIFUnchanged(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 91}); err != nil {
		t.Fatal(err)
	}
	if err := n.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 2, 70, 91, 3, true)
	waitFor(t, "heard", func() bool { return s.nHdr() == 1 })
}
