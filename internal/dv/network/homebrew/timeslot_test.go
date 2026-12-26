package homebrew

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// setHang sets the call hang of n (the call_hang option is whole seconds,
// too long for a test).
func setHang(n *Net, d time.Duration) {
	n.mu.Lock()
	n.hangFor = d
	n.mu.Unlock()
}

// speechAMBE is a steady voice frame well above dmr.SpeechFloorDb: pitch
// index 40 and a mid-scale gain index.
func speechAMBE() dmr.AMBE {
	var f dmr.AMBE
	for _, p := range []int{8, 11, 2, 4} {
		f[p>>3] |= 0x80 >> (p & 7)
	}
	return f
}

// sendFrames plays a group call of n frames of f from the master.
func sendFrames(m *fakeMaster, slot int, stream, tg uint32, f dmr.AMBE, n int, terminate bool) {
	tx := dmr.NewTX(dmr.TXConfig{Src: 1234567, Dst: tg, CC: 1})
	fs := tx.Start()
	for range n {
		fs = append(fs, tx.Write(f)...)
	}
	if terminate {
		fs = append(fs, tx.End()...)
	}
	for i, b := range fs {
		d := dmrd{Seq: byte(i), Src: 1234567, Dst: tg, Repeater: testRID, Slot: slot, FrameTyp: int(b.FrameType),
			DType: int(b.DTypeVSeq), Stream: stream, Payload: b.Burst}
		m.reply(d.marshal())
	}
}

// sendSpeech plays a group call with speech enough for the call hang.
func sendSpeech(m *fakeMaster, slot int, stream, tg uint32, terminate bool) {
	sendFrames(m, slot, stream, tg, speechAMBE(), 2*hangMinSpeech, terminate)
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

	sendSpeech(m, 2, 1, 91, true)
	waitFor(t, "91", func() bool { return s.nEnd() == 1 })
	if tg, slot, left := n.HangTG(2); tg != 91 || slot != 2 || left <= 0 || left > hang {
		t.Fatalf("HangTG = %d, TS%d, %s", tg, slot, left)
	}
	sendSpeech(m, 2, 2, 3100, true)
	sendSpeech(m, 1, 3, 91, true) // the same number on the other slot is another talkgroup
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("another talkgroup played during the call hang")
	}
	sendCallTo(m, 2, 4, 1234, true, 3)
	waitFor(t, "private", func() bool { return s.nEnd() == 2 })

	// 91 again, late in the hang: it plays and the hang starts again
	time.Sleep(hang - 250*time.Millisecond)
	sendSpeech(m, 2, 5, 91, true)
	waitFor(t, "91 again", func() bool { return s.nEnd() == 3 })
	time.Sleep(300 * time.Millisecond) // past the first hang
	sendSpeech(m, 2, 6, 3100, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 3 {
		t.Fatal("the hang did not start again with the new call on its talkgroup")
	}

	waitFor(t, "hang over", func() bool { tg, _, _ := n.HangTG(2); return tg == 0 })
	sendSpeech(m, 2, 7, 3100, true)
	waitFor(t, "3100", func() bool { return s.nEnd() == 4 })
}

// A call whose end is lost starts the hang at the rx timeout.
func TestCallHangAfterTimeout(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	setHang(n, 2*time.Second)
	sendSpeech(m, 2, 1, 91, false)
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

	sendSpeech(m, 2, 1, 91, true)
	waitFor(t, "91", func() bool { return s.nEnd() == 1 })
	if err := n.Tune(ctx, ctl.Target{TG: 3100}); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatal("a tune left the hang running")
	}
	sendSpeech(m, 2, 2, 91, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 1 {
		t.Fatal("a static played while another talkgroup is tuned")
	}
	sendSpeech(m, 2, 3, 3100, true)
	waitFor(t, "tuned", func() bool { return s.nEnd() == 2 })

	before := len(m.tags())
	if err := n.ReleaseSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if tg, _, _ := n.HangTG(2); tg != 3100 {
		t.Fatalf("hang %d after a release, want 3100's to run on", tg)
	}
	sendSpeech(m, 2, 4, 91, true)
	time.Sleep(100 * time.Millisecond)
	if s.nHdr() != 2 {
		t.Fatal("a static played during the hang of the released talkgroup")
	}
	sendSpeech(m, 2, 5, 3100, true) // not gone: it plays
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
	sendSpeech(m, 1, 1, 91, true)
	waitFor(t, "TS1", func() bool { return s.nEnd() == 1 })
	sendSpeech(m, 2, 2, 3100, true) // TS2 has no hang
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

// A call without speech (a kerchunk, silence or noise) starts no call hang,
// and leaves one that runs as it is.
func TestNoHangWithoutSpeech(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	setHang(n, 5*time.Second)
	sendFrames(m, 2, 1, 91, dmr.SilenceAMBE, 30, true)
	waitFor(t, "silence", func() bool { return s.nEnd() == 1 })
	sendFrames(m, 2, 2, 92, speechAMBE(), hangMinSpeech/2, true) // a kerchunk
	waitFor(t, "kerchunk", func() bool { return s.nEnd() == 2 })
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatalf("hang %d after calls without speech", tg)
	}
	sendSpeech(m, 2, 3, 3100, true)
	waitFor(t, "speech", func() bool { return s.nEnd() == 3 })
	_, _, left := n.HangTG(2)
	sendFrames(m, 2, 4, 3100, dmr.SilenceAMBE, 30, true)
	waitFor(t, "silence on the hang talkgroup", func() bool { return s.nEnd() == 4 })
	if tg, _, l := n.HangTG(2); tg != 3100 || l > left {
		t.Fatalf("hang %d %s after a silent call, want 3100's, not restarted (%s)", tg, l, left)
	}
}

// HangAired restarts the hang of the call that started it from when the
// radio played it out; another call's id, a later hang or a call to
// another talkgroup arriving leave it.
func TestHangAired(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeDMR, m, testPW, map[string]string{"tune_kerchunk": "false"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	const hang = 2 * time.Second
	setHang(n, hang)
	sendSpeech(m, 2, 1, 91, true)
	waitFor(t, "91", func() bool { return s.nEnd() == 1 })
	s.mu.Lock()
	call := s.hdrs[0].Call
	s.mu.Unlock()

	n.HangAired(call+1, time.Now().Add(time.Second)) // not this hang's call
	if _, _, left := n.HangTG(2); left > hang {
		t.Fatalf("another call moved the hang: %s left", left)
	}
	n.HangAired(call, time.Now().Add(-time.Second)) // never earlier
	if _, _, left := n.HangTG(2); left < hang-500*time.Millisecond {
		t.Fatalf("an earlier air end shortened the hang: %s left", left)
	}
	n.HangAired(call, time.Now().Add(time.Second))
	if tg, _, left := n.HangTG(2); tg != 91 || left <= hang || left > hang+time.Second {
		t.Fatalf("HangTG = %d, %s left: want 91 for about %s", tg, left, hang+time.Second)
	}

	// a call to another talkgroup arriving (the hang had run out): no revival
	setHang(n, 50*time.Millisecond)
	sendSpeech(m, 2, 2, 91, true)
	waitFor(t, "91 again", func() bool { return s.nEnd() == 2 })
	waitFor(t, "hang over", func() bool { tg, _, _ := n.HangTG(2); return tg == 0 })
	s.mu.Lock()
	call = s.hdrs[1].Call
	s.mu.Unlock()
	sendSpeech(m, 2, 3, 3100, false)
	waitFor(t, "3100", func() bool { return s.nHdr() == 3 })
	n.HangAired(call, time.Now())
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatal("HangAired revived a hang while another talkgroup plays")
	}
}

// OnSpeechCall is told of a group call with speech when it ends (by its
// terminator or the rx timeout), with its slot and talkgroup, also with no
// call hang; a kerchunk, a silent call and a private call are not told.
func TestOnSpeechCall(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, map[string]string{"call_hang": "0"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	type heard struct {
		slot int
		tg   uint32
	}
	got := make(chan heard, 8)
	n.OnSpeechCall(func(slot int, tg uint32) { got <- heard{slot, tg} })
	sendFrames(m, 2, 1, 92, speechAMBE(), hangMinSpeech/2, true) // a kerchunk
	sendFrames(m, 2, 2, 91, dmr.SilenceAMBE, 30, true)
	sendCallTo(m, 2, 3, 1234, true, 3)
	waitFor(t, "three calls", func() bool { return s.nEnd() == 3 })
	sendSpeech(m, 2, 4, 3100, true)
	waitFor(t, "speech", func() bool { return s.nEnd() == 4 })
	select {
	case h := <-got:
		if h != (heard{2, 3100}) {
			t.Fatalf("told %+v, want TS2 TG 3100", h)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not told of the call with speech")
	}
	sendSpeech(m, 2, 5, 91, false) // its end is lost
	waitFor(t, "rx timeout", func() bool { return s.nEnd() == 5 })
	select {
	case h := <-got:
		if h != (heard{2, 91}) {
			t.Fatalf("told %+v, want TS2 TG 91", h)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not told after the rx timeout")
	}
	select {
	case h := <-got:
		t.Fatalf("told %+v as well", h)
	default:
	}
}

// StartHang starts the hang as an ended call does: only its talkgroup plays,
// and not over a call, a hang or a tune, nor with the hang off.
func TestStartHang(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, map[string]string{"call_hang": "10"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	if n.StartHang(2, 0) || !n.StartHang(2, 3100) {
		t.Fatal("StartHang")
	}
	if tg, slot, left := n.HangTG(2); tg != 3100 || slot != 2 || left < 9*time.Second {
		t.Fatalf("hang TG %d slot %d %s", tg, slot, left)
	}
	if n.StartHang(2, 91) {
		t.Fatal("took a running hang")
	}
	sendSpeech(m, 2, 1, 91, true)
	sendSpeech(m, 2, 2, 3100, false)
	waitFor(t, "3100", func() bool { return s.nHdr() == 1 })
	if n.StartHang(2, 3100) {
		t.Fatal("started during a call")
	}

	m2 := newMaster(t)
	off, s2, _, _ := start(t, ctl.ModeTGIF, m2, testPW, map[string]string{"call_hang": "0"})
	waitFor(t, "ok", func() bool { return s2.hasLogin(ctl.LoginOK) })
	if off.StartHang(2, 3100) {
		t.Fatal("started with the hang off")
	}
}
