package homebrew

import (
	"context"
	"strings"
	"testing"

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
