package rf

import (
	"context"
	"errors"
	"testing"
	"time"
)

func annFrames(n int) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = []byte{byte(i), 1, 2, 3, 4, 5, 6}
	}
	return out
}

// An announcement is one call on the slot: the header, every frame in order,
// the end, and the slot hangs after it.
func TestAnnounce(t *testing.T) {
	h := start(t, 2, Config{})
	err := h.e.Announce(h.ctx, Announcement{Slot: 2, Src: 9004, Dst: 1234567, Private: true, Frames: annFrames(8), Interval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	st := recv(t, h.r.starts, "StartTX")
	if !st.Private || st.SrcID != 9004 || st.TG != 1234567 || st.Slot != 2 {
		t.Errorf("header %+v", st)
	}
	for i := 0; i < 8; i++ {
		w := recv(t, h.r.writes, "WriteVoice")
		if w.Call != st.Call || w.Data[0] != byte(i) {
			t.Errorf("frame %d: %+v", i, w)
		}
	}
	if s := recv(t, h.r.ends, "EndTX"); s != 2 {
		t.Errorf("ended slot %d", s)
	}
	h.sync()
	if s := h.status(2); s.State != StateHang {
		t.Errorf("status %+v", s)
	}
}

// A slot with a call refuses it and sends nothing; an RF call during it is
// refused as busy, never cut in.
func TestAnnounceBusy(t *testing.T) {
	h := start(t, 2, Config{})
	h.rfHeader(10, 2, src)
	recv(t, h.m[1].hdrs, "SendHeader")
	err := h.e.Announce(h.ctx, Announcement{Slot: 2, Src: 1, Dst: 2, Frames: annFrames(4), Interval: time.Millisecond})
	if !errors.Is(err, ErrNoticeBusy) {
		t.Fatalf("busy slot: %v", err)
	}
	none(t, h.r.starts, "StartTX")
}

func TestAnnounceBlocksRFAndStops(t *testing.T) {
	h := start(t, 2, Config{})
	ctx, cancel := context.WithCancel(h.ctx)
	done := make(chan error, 1)
	go func() {
		done <- h.e.Announce(ctx, Announcement{Slot: 2, Src: 1, Dst: 2, Frames: annFrames(100000), Interval: 5 * time.Millisecond})
	}()
	recv(t, h.r.starts, "StartTX")
	h.rfHeader(11, 2, src)
	h.sync()
	none(t, h.m[1].hdrs, "SendHeader during the announcement")
	cancel()
	if err := recv(t, done, "Announce"); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
	recv(t, h.r.cuts, "AbortSlot")
}

// During the RF hang after the radio's own call, and for NoticeGuard after it,
// an announcement or a notice waits (busy); then it starts. On an idle slot it
// starts at once.
func TestOwnCallsWaitOutTheRFHang(t *testing.T) {
	h := start(t, 2, Config{})
	h.rfCallThenEnd(10)
	h.sync()
	if s := h.status(2); s.State != StateHang {
		t.Fatalf("status %+v", s)
	}
	ann := Announcement{Slot: 2, Src: 1, Dst: 2, Frames: annFrames(2), Interval: time.Millisecond}
	try := func(when string) {
		t.Helper()
		if err := h.e.Announce(h.ctx, ann); !errors.Is(err, ErrNoticeBusy) {
			t.Errorf("announce %s: %v", when, err)
		}
		if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); !errors.Is(err, ErrNoticeBusy) {
			t.Errorf("notice %s: %v", when, err)
		}
		none(t, h.r.starts, "StartTX "+when)
	}
	try("in the hang")
	h.clk.add(DefaultHang)
	h.tick()
	try("in the guard")
	h.clk.add(NoticeGuard)
	h.tick()
	if err := h.e.PrivateNotice(h.ctx, 2, 9004, src); err != nil {
		t.Fatalf("notice after the guard: %v", err)
	}
	recv(t, h.r.starts, "StartTX of the notice")
	h.clk.add(time.Minute)
	h.tick()
	if err := h.e.Announce(h.ctx, ann); err != nil {
		t.Fatalf("announce after the guard: %v", err)
	}
	recv(t, h.r.starts, "StartTX of the announcement")
}

func TestAnnounceStats(t *testing.T) {
	h := start(t, 2, Config{})
	var st AnnounceStats
	if err := h.e.Announce(h.ctx, Announcement{Slot: 2, Src: 1, Dst: 2, Frames: annFrames(3), Interval: time.Millisecond, Stats: &st}); err != nil {
		t.Fatal(err)
	}
	if st.WriteErrors != 0 {
		t.Errorf("stats %+v", st)
	}
}
