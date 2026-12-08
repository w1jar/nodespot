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

// keyUpTo returns the DMRD frames sent to tg since index base.
func keyUpTo(m *fakeMaster, base int, tg uint32) []dmrd {
	var out []dmrd
	for _, d := range dmrdTo(m, 0)[base:] {
		if d.Dst == tg {
			out = append(out, d)
		}
	}
	return out
}

// checkKeyUp checks one Beacon key-up: voice header first, a few frames of silence, the terminator last, all on
// timeslot 2 as one stream.
func checkKeyUp(t *testing.T, ds []dmrd, tg uint32) {
	t.Helper()
	if len(ds) < 3 {
		t.Fatalf("key-up to %d has %d frames", tg, len(ds))
	}
	if ds[0].DType != dtVoiceHeader || ds[0].FrameTyp != ftDataSync {
		t.Fatalf("first frame is not a voice header: %+v", ds[0])
	}
	last := ds[len(ds)-1]
	if last.DType != dtTerminator || last.FrameTyp != ftDataSync {
		t.Fatalf("last frame is not the terminator: %+v", last)
	}
	voice := 0
	for _, d := range ds {
		if d.Slot != 2 || d.Dst != tg || d.Stream != ds[0].Stream || d.Src != 1234567 {
			t.Fatalf("frame off the key-up: %+v", d)
		}
		if d.FrameTyp == ftVoice || d.FrameTyp == ftVoiceSync {
			voice++
		}
	}
	if voice != BeaconKeyUpFrames/3 {
		t.Fatalf("%d voice bursts in the key-up, want %d", voice, BeaconKeyUpFrames/3)
	}
}

// Picking a room sends a short key-up on the room's talkgroup; speech then goes to TG 9, never to the room's
// number; TG 4000 (quiet) is a key-up too.
func TestBeaconRoomKeyUpThenTalkOnTG9(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeBeacon, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	base := len(dmrdTo(m, 0))
	if err := n.Tune(ctx, ctl.Target{TG: 38306}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "key-up", func() bool {
		ds := keyUpTo(m, base, 38306)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 38306), 38306)

	// The target is the room: that is what the tile shows.
	n.mu.Lock()
	tgt := n.target
	n.mu.Unlock()
	if tgt == nil || tgt.TG != 38306 {
		t.Fatalf("target %+v", tgt)
	}

	// A call from the radio on the room's number, or with none, goes out on TG 9.
	for i, tg := range []uint32{38306, 0} {
		base = len(dmrdTo(m, 0))
		id := uint64(10 + i)
		if err := n.StartTX(network.CallHeader{Call: id, SrcID: 1234567, TG: tg}); err != nil {
			t.Fatal(err)
		}
		if err := n.EndTX(id); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "call", func() bool {
			ds := dmrdTo(m, 0)
			return len(ds) > base && ds[len(ds)-1].DType == dtTerminator
		})
		for _, d := range dmrdTo(m, 0)[base:] {
			if d.Dst != ctl.BeaconTalkTG {
				t.Fatalf("call (TG %d) went to %d, want %d", tg, d.Dst, ctl.BeaconTalkTG)
			}
		}
	}
	// A private call (the parrot) is left alone.
	base = len(dmrdTo(m, 0))
	if err := n.StartTX(network.CallHeader{Call: 20, SrcID: 1234567, TG: 9990, Private: true}); err != nil {
		t.Fatal(err)
	}
	_ = n.EndTX(20)
	waitFor(t, "private", func() bool { return len(dmrdTo(m, 0)) > base })
	if d := dmrdTo(m, 0)[base]; d.Dst != 9990 || !d.Private {
		t.Fatalf("private call %+v", d)
	}

	// Quiet: a key-up on TG 4000.
	base = len(dmrdTo(m, 0))
	if err := n.Unlink(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "quiet", func() bool {
		ds := keyUpTo(m, base, 4000)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 4000), 4000)
}

// A second room is a second key-up on that room; after a new login the room is keyed again.
func TestBeaconRelinksRoomAfterRelogin(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeBeacon, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	ctx := context.Background()
	if err := n.Tune(ctx, ctl.Target{TG: 38305}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first key-up", func() bool {
		ds := keyUpTo(m, 0, 38305)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	base := len(dmrdTo(m, 0))
	m.reply([]byte("MSTNAK\x00\x00\x00\x00"))
	waitFor(t, "relink", func() bool {
		ds := keyUpTo(m, base, 38305)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 38305), 38305)
}

// Other modes keep their header-and-terminator kerchunk and their own talkgroup.
func TestTGIFKerchunkUnchanged(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	base := len(dmrdTo(m, 0))
	if err := n.Tune(context.Background(), ctl.Target{TG: 91}); err != nil {
		t.Fatal(err)
	}
	for _, d := range keyUpTo(m, base, 91) {
		if d.FrameTyp == ftVoice || d.FrameTyp == ftVoiceSync {
			t.Fatalf("TGIF kerchunk carries voice: %+v", d)
		}
	}
	if err := n.StartTX(network.CallHeader{Call: 3, TG: 91}); err != nil {
		t.Fatal(err)
	}
	_ = n.EndTX(3)
	waitFor(t, "call", func() bool { return len(keyUpTo(m, base, 91)) > 4 })
	for _, d := range dmrdTo(m, 0)[base:] {
		if d.Dst == ctl.BeaconTalkTG {
			t.Fatalf("a TGIF call went to TG 9: %+v", d)
		}
	}
}

// Beacon has no built-in server: without an address and port, or a key, it does not start, and says where to
// look.
func TestBeaconNeedsServerAndKey(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  ctl.NetConfig
		want string
	}{
		{"no address", ctl.NetConfig{Mode: ctl.ModeBeacon, Port: 62031, Password: "k"}, "My hotspots"},
		{"no port", ctl.NetConfig{Mode: ctl.ModeBeacon, Address: "h.example", Password: "k"}, "My hotspots"},
		{"no key", ctl.NetConfig{Mode: ctl.ModeBeacon, Address: "h.example", Port: 62031}, "My hotspots"},
	} {
		_, err := New(c.cfg, ctl.Identity{DMRID: 3100001})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

// Beacon is timeslot 2 only: a saved slot of 1 or the both-slots option has no effect.
func TestBeaconIgnoresSlotOptions(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeBeacon, m, testPW, map[string]string{"slot": "1", "rf_slots": "3"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	base := len(dmrdTo(m, 0))
	if err := n.Tune(context.Background(), ctl.Target{TG: 38306}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "key-up", func() bool {
		ds := keyUpTo(m, base, 38306)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 38306), 38306)
	if bn := n; bn.dualSlot || bn.slot != 2 {
		t.Errorf("slot %d dualSlot %v", bn.slot, bn.dualSlot)
	}
}

// logBuf is a goroutine-safe buffer for a captured logger.
type logBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// startLogged is start with the node's logger captured.
func startLogged(t *testing.T, mode string, m *fakeMaster) (*Net, *recSink, *logBuf) {
	t.Helper()
	n, err := New(ctl.NetConfig{Mode: mode, Enabled: true, Address: "127.0.0.1", Port: m.port(), Password: testPW,
		Options: fastOpts(nil)}, testID)
	if err != nil {
		t.Fatal(err)
	}
	lb := &logBuf{}
	n.SetLogger(slog.New(slog.NewTextHandler(lb, nil)))
	s := &recSink{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return n, s, lb
}

// Beacon hears calls of both slots (it sends on TS2 only), one call at a time.
func TestBeaconReceivesOnEitherSlot(t *testing.T) {
	m := newMaster(t)
	_, s, _, _ := start(t, ctl.ModeBeacon, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	sendCall(m, 1, 41, 38001, 6, true)
	waitFor(t, "ts1 call", func() bool { return s.nEnd() >= 1 })
	sendCall(m, 2, 42, 38001, 6, true)
	waitFor(t, "ts2 call", func() bool { return s.nEnd() >= 2 })
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.hdrs) != 2 || s.hdrs[0].Slot != 1 || s.hdrs[1].Slot != 2 || len(s.voice) != 12 {
		t.Fatalf("hdrs %+v voice %d", s.hdrs, len(s.voice))
	}

	// a call in progress on one slot is not disturbed by a packet of the other
	s.mu.Unlock()
	sendCall(m, 1, 43, 38001, 3, false)
	waitFor(t, "ts1 started", func() bool { return s.nHdr() == 3 })
	sendCall(m, 2, 44, 38001, 3, true)
	time.Sleep(50 * time.Millisecond)
	s.mu.Lock()
	if len(s.hdrs) != 3 {
		t.Fatalf("other-slot call replaced the one in progress: %d headers", len(s.hdrs))
	}
}

func TestBeaconTraceLines(t *testing.T) {
	m := newMaster(t)
	n, s, lb := startLogged(t, ctl.ModeBeacon, m)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	base := len(dmrdTo(m, 0))
	if err := n.Tune(context.Background(), ctl.Target{TG: 38001}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "key-up", func() bool {
		ds := keyUpTo(m, base, 38001)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	waitFor(t, "key-up line", func() bool { return strings.Contains(lb.String(), "beacon key-up dst=38001 slot=2") })

	// own call: start and end lines
	if err := n.StartTX(network.CallHeader{Call: 1, SrcID: 1234567}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		_ = n.WriteVoice(network.VoiceFrame{Call: 1, Data: make([]byte, 7)})
	}
	if err := n.EndTX(1); err != nil {
		t.Fatal(err)
	}

	// incoming on TS1: start and end lines
	sendCall(m, 1, 51, 38001, 6, true)
	waitFor(t, "rx end", func() bool { return s.nEnd() >= 1 })

	// a stray terminator and its repeats: dropped, logged once
	for i := 0; i < 3; i++ {
		d := dmrd{Src: 1234567, Dst: 38001, Repeater: testRID, Slot: 2, FrameTyp: ftDataSync, DType: dtTerminator, Stream: 99}
		m.reply(d.marshal())
	}
	// an unknown packet type of the master
	m.reply([]byte("MSTXYZ\x00\x01\x02"))
	m.reply([]byte("MSTXYZ\x00\x01\x02"))
	waitFor(t, "dropped line", func() bool { return strings.Contains(lb.String(), "beacon rx dropped") })
	waitFor(t, "unexpected line", func() bool { return strings.Contains(lb.String(), "beacon rx unexpected packet type=MSTXYZ") })
	time.Sleep(50 * time.Millisecond)

	out := strings.ReplaceAll(lb.String(), `\"`, `"`) // the text handler quotes the message
	for _, want := range []string{
		"beacon tx start slot=2 src=1234567 dst=9 private=false",
		"beacon tx end slot=2 src=1234567 dst=9 frames=",
		"beacon rx start slot=1 src=1234567 dst=38001 private=false",
		"stream=51",
		"beacon rx end slot=1 stream=51 reason=terminator frames=",
		`beacon rx dropped reason="stray terminator" slot=2 src=1234567 dst=38001 private=false stream=99`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if c := strings.Count(out, "beacon rx dropped"); c != 1 {
		t.Errorf("%d dropped lines, want 1:\n%s", c, out)
	}
	if c := strings.Count(out, "beacon rx unexpected"); c != 1 {
		t.Errorf("%d unexpected lines, want 1", c)
	}
	if strings.Contains(out, testPW) {
		t.Errorf("the key is in the log:\n%s", out)
	}
}

// Other modes log no Beacon trace.
func TestNoBeaconTraceInOtherModes(t *testing.T) {
	m := newMaster(t)
	_, s, lb := startLogged(t, ctl.ModeTGIF, m)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	sendCall(m, 2, 61, 1998, 3, true)
	waitFor(t, "end", func() bool { return s.nEnd() >= 1 })
	if strings.Contains(lb.String(), "beacon ") {
		t.Fatalf("trace in TGIF:\n%s", lb.String())
	}
}

// With talk_tg=0 ("talk on the room number") speech goes to the room's talkgroup, also when the radio keys TG 9;
// the key-up and the 4000 unlink are as before, and an explicit 0 is not replaced by the default 9.
func TestBeaconTalkOnRoom(t *testing.T) {
	m := newMaster(t)
	n, s, _, _ := start(t, ctl.ModeBeacon, m, testPW, map[string]string{"talk_tg": "0"})
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	if n.talkTG != 0 {
		t.Fatalf("talkTG %d", n.talkTG)
	}
	base := len(dmrdTo(m, 0))
	if err := n.Tune(context.Background(), ctl.Target{TG: 38306}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "key-up", func() bool {
		ds := keyUpTo(m, base, 38306)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 38306), 38306)
	for i, tg := range []uint32{0, ctl.BeaconTalkTG, 38306} {
		base = len(dmrdTo(m, 0))
		id := uint64(20 + i)
		if err := n.StartTX(network.CallHeader{Call: id, SrcID: 1234567, TG: tg}); err != nil {
			t.Fatal(err)
		}
		if err := n.EndTX(id); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "call", func() bool { return len(dmrdTo(m, 0)) > base })
		for _, d := range dmrdTo(m, 0)[base:] {
			if d.Dst != 38306 || d.Slot != 2 {
				t.Fatalf("call (TG %d) went to %d slot %d, want the room 38306 on slot 2", tg, d.Dst, d.Slot)
			}
		}
	}
	base = len(dmrdTo(m, 0))
	if err := n.Unlink(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "unlink", func() bool {
		ds := keyUpTo(m, base, 4000)
		return len(ds) > 0 && ds[len(ds)-1].DType == dtTerminator
	})
	checkKeyUp(t, keyUpTo(m, base, 4000), 4000)
}
