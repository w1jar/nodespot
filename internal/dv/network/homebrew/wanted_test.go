package homebrew

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// With the statics known, a group call plays only when its talkgroup is the
// one tuned on its slot or a static of that slot, and while a talkgroup is
// tuned, only it plays (docs/DMR_STATICS.md). A talkgroup unlinked and
// then made static plays (the regression of the unlinked-talkgroup list); a
// dynamic still arriving after its unlink stays quiet, on any stream; a
// slot with nothing tuned plays its statics only; the drop is logged once
// per talkgroup until the slot is tuned again, and told to OnUnwanted once
// per call.
func TestWantedTalkgroups(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"rf_slots": "3", "tune_kerchunk": "false"})
	lb := &logBuf{}
	n.SetLogger(slog.New(slog.NewTextHandler(lb, nil)))
	var mu sync.Mutex
	var told []uint32
	n.OnUnwanted(func(_ int, tg uint32) {
		mu.Lock()
		told = append(told, tg)
		mu.Unlock()
	})
	nTold := func() int { mu.Lock(); defer mu.Unlock(); return len(told) }
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	var st network.Statics
	st.Known = true
	st.Slot[1] = []uint32{91}
	n.SetStatics(st)

	// TS1: 91 static, 3125 tuned (dynamic).
	if err := n.Tune(ctx, ctl.Target{TG: 3125, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 1, 10, 3125, 3, true)
	waitFor(t, "tuned", func() bool { return s.nHdr() == 1 && s.nEnd() == 1 })
	sendCall(m, 1, 11, 91, 3, true)   // the static is muted while 3125 is tuned
	sendCall(m, 1, 12, 3100, 3, true) // neither
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("a talkgroup other than the tuned one played")
	}

	// X 3125: it stays quiet on every later call, logged once.
	if err := n.ForgetSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 1, 13, 3125, 3, true)
	sendCall(m, 1, 14, 3125, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("the unlinked dynamic played")
	}
	if c := strings.Count(lb.String(), "TG 3125 not tuned or static on TS1, not played"); c != 1 {
		t.Fatalf("logged %d times:\n%s", c, lb.String())
	}
	if nTold() != 3 { // 3100, and 3125 twice (one per call)
		t.Fatalf("OnUnwanted told %d times, want 3", nTold())
	}
	sendCall(m, 1, 15, 91, 3, true) // the static still plays with nothing tuned
	waitFor(t, "static untuned", func() bool { return s.nHdr() == 2 })

	// TS2, untuned, does not take TS1's talkgroup or statics.
	sendCall(m, 2, 16, 91, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 2 {
		t.Fatal("TS1's static played on TS2")
	}

	// 3125 is made static on TS1 (the profile is read again): it plays.
	st.Slot[1] = []uint32{91, 3125}
	n.SetStatics(st)
	sendCall(m, 1, 17, 3125, 3, true)
	waitFor(t, "made static", func() bool { return s.nHdr() == 3 })

	// A private call always plays.
	sendCallTo(m, 2, 18, 1234567, true, 3)
	waitFor(t, "private", func() bool { return s.nHdr() == 4 })

	// A tune logs again what is then not played.
	if err := n.Tune(ctx, ctl.Target{TG: 3100, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if err := n.Tune(ctx, ctl.Target{TG: 3100, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if err := n.ForgetSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 1, 19, 3100, 3, true)
	time.Sleep(100 * time.Millisecond)
	if c := strings.Count(lb.String(), "TG 3100 not tuned or static on TS1, not played"); c != 2 {
		t.Fatalf("logged %d times after a tune:\n%s", c, lb.String())
	}
}

// A static without a slot (simplex login, auto-static) counts on both slots;
// a single-slot network takes the statics of any slot.
func TestWantedSlotless(t *testing.T) {
	for _, dual := range []bool{true, false} {
		m := newMaster(t)
		extra := map[string]string{"tune_kerchunk": "false"}
		if dual {
			extra["rf_slots"] = "3"
		}
		n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, extra)
		waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
		var st network.Statics
		st.Known = true
		st.Slot[0] = []uint32{91}
		st.Slot[1] = []uint32{3100}
		n.SetStatics(st)
		sendCall(m, 2, 20, 91, 3, true)
		waitFor(t, "slotless", func() bool { return s.nHdr() == 1 })
		sendCall(m, 2, 21, 3100, 3, true)
		time.Sleep(100 * time.Millisecond)
		want := 1
		if !dual {
			want = 2
		}
		if s.nHdr() != want {
			t.Fatalf("dual=%t: TS1's static on TS2: %d headers, want %d", dual, s.nHdr(), want)
		}
	}
}

// Statics not known: the older filter stays (an untuned network plays all).
func TestWantedUnknownKeepsOldFilter(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	n.SetStatics(network.Statics{})
	sendCall(m, 2, 30, 3100, 3, true)
	waitFor(t, "untuned plays", func() bool { return s.nHdr() == 1 })
	if err := n.Tune(context.Background(), ctl.Target{TG: 91}); err != nil {
		t.Fatal(err)
	}
	sendCall(m, 2, 31, 3100, 3, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("tuned filter lost")
	}
}
