package homebrew

import (
	"context"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
)

// rf_slots=3: each slot keeps its own target. A tune on one slot leaves
// the other, UnlinkSlot sends the unlink kerchunk on its slot only, and
// ForgetSlot sends nothing.
func TestDualSlotTargets(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"rf_slots": "3"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 91, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if err := n.Tune(ctx, ctl.Target{TG: 3100, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	t1, t2 := n.slotT[1], n.slotT[2]
	n.mu.Unlock()
	if t1 == nil || t1.TG != 3100 || t2 == nil || t2.TG != 91 {
		t.Fatalf("slot targets %+v %+v", t1, t2)
	}
	base := len(dmrdTo(m, 0))
	if err := n.UnlinkSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "unlink kerchunk", func() bool { return len(dmrdTo(m, 0)) > base+1 })
	for _, d := range dmrdTo(m, 0)[base:] {
		if d.Dst != 4000 || d.Slot != 1 {
			t.Fatalf("unlink frame to %d on TS%d", d.Dst, d.Slot)
		}
	}
	n.mu.Lock()
	t1, t2, cur := n.slotT[1], n.slotT[2], n.target
	n.mu.Unlock()
	if t1 != nil || t2 == nil || t2.TG != 91 || cur == nil || cur.TG != 91 {
		t.Fatalf("after unlink: %+v %+v current %+v", t1, t2, cur)
	}
	base = len(dmrdTo(m, 0))
	if err := n.ForgetSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	cur = n.target
	n.mu.Unlock()
	if cur != nil || len(dmrdTo(m, 0)) != base {
		t.Fatalf("forget: target %+v, %d frames sent", cur, len(dmrdTo(m, 0))-base)
	}
}

// rf_slots=3: calls on the two slots are received at the same time, each
// with its own call id.
func TestDualSlotSimultaneousRX(t *testing.T) {
	m := newMaster(t)
	_, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, map[string]string{"rf_slots": "3", "tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	sendCall(m, 1, 71, 3100, 3, false)
	sendCall(m, 2, 72, 91, 3, false)
	waitFor(t, "two headers", func() bool { return s.nHdr() == 2 })
	if s.nEnd() != 0 {
		t.Fatalf("a call ended the other: %d ends", s.nEnd())
	}
	s.mu.Lock()
	h1, h2 := s.hdrs[0], s.hdrs[1]
	s.mu.Unlock()
	if h1.Slot != 1 || h2.Slot != 2 || h1.Call == h2.Call {
		t.Fatalf("headers %+v %+v", h1, h2)
	}
	sendCall(m, 1, 71, 3100, 0, true)
	waitFor(t, "slot 1 end", func() bool { return s.nEnd() == 1 })
	s.mu.Lock()
	end := s.ends[0]
	s.mu.Unlock()
	if end != h1.Call {
		t.Fatalf("ended %d, want %d", end, h1.Call)
	}
}
