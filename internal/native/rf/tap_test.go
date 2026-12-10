package rf

import (
	"bytes"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The tap sees a copy of every RF frame and the end; the frames still reach
// the mode unchanged, in order, even when the tap's listener is far behind
// (its handler only drops).
func TestTapCopiesAndPassesThrough(t *testing.T) {
	h := start(t, 2, Config{})
	var got []TapEvent
	h.e.SetTap(func(ev TapEvent) { got = append(got, ev) }) // runs in the loop
	m := h.m[1]
	h.rfHeader(10, 2, src)
	recv(t, m.hdrs, "SendHeader")
	for i := range 9 {
		h.rfVoice(10, i)
	}
	h.sink.End(10)
	for i := range 9 {
		f := recv(t, m.voice, "SendFrame")
		if !bytes.Equal(f.Data, ambe(i)) {
			t.Fatalf("frame %d changed: %x", i, f.Data)
		}
	}
	recv(t, m.ends, "EndFrames")
	h.sync()
	if len(got) != 10 {
		t.Fatalf("tap saw %d events, want 9 frames and the end", len(got))
	}
	for i, ev := range got[:9] {
		if ev.End || ev.Slot != 2 || ev.Call != 10 || ev.SrcID != src || !bytes.Equal(ev.Frame[:], ambe(i)) {
			t.Errorf("event %d: %+v", i, ev)
		}
	}
	if end := got[9]; !end.End || end.Call != 10 || end.Slot != 2 {
		t.Errorf("end %+v", end)
	}
}

// A tap that drops everything (a full queue) changes nothing for the mode.
func TestTapDroppingChangesNothing(t *testing.T) {
	h := start(t, 2, Config{})
	h.e.SetTap(func(TapEvent) {})
	m := h.m[1]
	h.rfHeader(11, 2, src)
	recv(t, m.hdrs, "SendHeader")
	for i := range 300 {
		h.rfVoice(11, i)
	}
	for i := range 300 {
		if f := recv(t, m.voice, "SendFrame"); !bytes.Equal(f.Data, ambe(i)) {
			t.Fatalf("frame %d changed", i)
		}
	}
}

// Frames of a call the endpoint does not pass on (a busy slot) are not tapped.
func TestTapSkipsCallsNotPassedOn(t *testing.T) {
	h := start(t, 2, Config{})
	var n int
	h.e.SetTap(func(TapEvent) { n++ })
	h.netOnAir(2, 20, src+1)
	h.rfHeader(12, 2, src) // the slot is the network's: busy
	h.rfVoice(12, 0)
	h.sync()
	if n != 0 {
		t.Errorf("tap saw %d events of a busy call", n)
	}
}

func (m *fakeMode) Status() mode.Status { return mode.Status{Target: m.target} }

// netCallOn plays a network call of three frames to slot 2 on the harness
// and waits for the endpoint to have put it on the air (or dropped it).
func (h *harness) netCallOn(call uint64, srcID, tg uint32) {
	m := h.m[1]
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call,
		Header: network.CallHeader{Call: call, Src: "N0CALL", SrcID: srcID, TG: tg}}
	for i := range DefaultPrebuffer {
		m.frame(call, i)
	}
	recv(h.t, h.r.starts, "StartTX")
	for range DefaultPrebuffer {
		recv(h.t, h.r.writes, "WriteVoice")
	}
	m.end(call)
	h.sync()
}

// Another station's DMR network call is copied to the net tap, frame by
// frame and its end, with the radio's last source ID, and still reaches the
// radio untouched.
func TestNetTapCopiesDMRNetworkCall(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var got []NetTapEvent
	h.e.SetNetTap(func(ev NetTapEvent) { got = append(got, ev) }) // runs in the loop
	h.rfHeader(10, 2, 7654321)                                    // the radio's own call sets its ID
	recv(t, h.m[1].hdrs, "SendHeader")
	h.sink.End(10)
	recv(t, h.m[1].ends, "EndFrames")
	h.clk.add(5 * time.Second)
	h.tick()
	h.netCallOn(20, src, 91)
	if len(got) != DefaultPrebuffer+1 {
		t.Fatalf("net tap saw %d events, want %d frames and the end", len(got), DefaultPrebuffer)
	}
	for i, ev := range got[:DefaultPrebuffer] {
		if ev.End || ev.Slot != 2 || ev.Call != 20 || ev.SrcID != src || ev.TG != 91 || ev.RadioID != 7654321 || !bytes.Equal(ev.Frame[:], ambe(i)) {
			t.Errorf("event %d: %+v", i, ev)
		}
	}
	if end := got[DefaultPrebuffer]; !end.End || end.Call != 20 || end.SrcID != src || end.TG != 91 {
		t.Errorf("end %+v", end)
	}
}

// What is not another station's call as it came is not copied: every mode
// that is not a DMR network, YSF, NXDN or the Parrot (the Bridge's audio).
func TestNetTapSkipsNodeAudio(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.AllStar
	n := 0
	h.e.SetNetTap(func(NetTapEvent) { n++ })
	h.netCallOn(21, src, 91)
	if n != 0 {
		t.Errorf("net tap saw %d events", n)
	}
}

// The Parrot mode's playback (rf.Parrot) is copied, marked Echo so the leveler
// skips it, for a listener to hear; it is never followed.
func TestNetTapCopiesParrotPlaybackAsEcho(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.EchoTest
	var got []NetTapEvent
	h.e.SetNetTap(func(ev NetTapEvent) { got = append(got, ev) })
	f := &fakeHold{known: true, knownD: 6}
	h.e.SetLevelFollow(f.hold())
	h.netCallOn(21, src, 91)
	if len(got) < 2 || !got[len(got)-1].End {
		t.Fatalf("net tap saw %d events, want the frames and the end", len(got))
	}
	for i, ev := range got {
		if !ev.End && !ev.Echo || ev.Mode != mode.EchoTest {
			t.Errorf("event %d: %+v, want Echo from the Parrot", i, ev)
		}
	}
	if len(f.began) != 0 {
		t.Errorf("Begin asked %d times", len(f.began))
	}
}

// levelAMBE builds a frame with pitch index b0 and gain index b2 (the other
// bits 0), at the AMBE+2 bit positions of the gain meter.
func levelAMBE(b0, b2 int) []byte {
	f := make([]byte, 7)
	set := func(p int, v bool) {
		if v {
			f[p>>3] |= 0x80 >> (p & 7)
		}
	}
	for k, p := range []int{0, 1, 2, 3, 37, 38, 39} {
		set(p, b0&(1<<(6-k)) != 0)
	}
	for k, p := range []int{8, 9, 10, 11, 36} {
		set(p, b2&(1<<(4-k)) != 0)
	}
	return f
}

// Frame kinds for the leveler tests: a loud voice frame (steady level about
// 83 dB on the gain scale), a quiet one (about 24 dB below zero, far under
// the loud window), silence, erasure and tone.
var (
	fLoud    = levelAMBE(40, 31)
	fQuiet   = levelAMBE(40, 0)
	fMid     = levelAMBE(40, 20) // about 47 dB steady: far under fLoud
	fSilence = levelAMBE(124, 31)
	fErasure = levelAMBE(121, 31)
	fTone    = levelAMBE(126, 31)
)

// rep is n copies of frame f.
func rep(n int, f []byte) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = f
	}
	return out
}

// netLevelFrames plays a network call made of frames to slot 2 and returns
// the GainDb of every frame the radio was given.
func (h *harness) netLevelFrames(call uint64, tg uint32, frames [][]byte) []float64 {
	return h.netLevelFramesFrom(network.CallHeader{Call: call, Src: "N0CALL", SrcID: src, TG: tg}, frames)
}

// netLevelFramesFrom is netLevelFrames for the call of header hdr.
func (h *harness) netLevelFramesFrom(hdr network.CallHeader, frames [][]byte) []float64 {
	m, call := h.m[1], hdr.Call
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call, Header: hdr}
	for i, d := range frames {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: call,
			Frame: network.VoiceFrame{Call: call, Seq: uint32(i), Codec: network.CodecAMBE, Data: d}}
	}
	recv(h.t, h.r.starts, "StartTX")
	gains := make([]float64, len(frames))
	for i := range gains {
		gains[i] = recv(h.t, h.r.writes, "WriteVoice").GainDb
	}
	m.end(call)
	h.sync()
	return gains
}

// netLevelCall plays n loud voice frames to slot 2 and returns their GainDb.
func (h *harness) netLevelCall(call uint64, tg uint32, n int) []float64 {
	return h.netLevelFrames(call, tg, rep(n, fLoud))
}

// followRig is a harness with a BM call on slot 2 whose level follower
// is the fake's and which holds nothing (every call is released from the
// header), for tests of the follower and the tap.
func followRig(t *testing.T, c string) (*harness, *fakeHold) {
	t.Helper()
	h := start(t, 2, Config{})
	h.m[1].name = c
	f := &fakeHold{}
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLevelFollow(f.hold())
	return h, f
}

// A remembered station's call carries its correction from the first frame
// and the follower is told about the call at the header, once.
func TestFollowStartsAtTheRememberedCorrection(t *testing.T) {
	h, f := followRig(t, mode.BM)
	f.known, f.knownD = true, -10
	gains := h.netLevelCall(60, 91, 20)
	if len(f.began) != 1 {
		t.Fatalf("Begin asked %d times", len(f.began))
	}
	for i, g := range gains {
		if g != -10 {
			t.Fatalf("frame %d: GainDb %v, want -10 from the first frame", i, g)
		}
	}
}

// Calls the net tap skips, and the radio's own ID, are never followed.
func TestFollowSkipsWhatTheTapSkips(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
		tg   uint32
		own  bool
	}{{"echo talkgroup", mode.BM, EchoTG, false}, {"bridge (ASL)", mode.AllStar, 91, false}, {"own ID", mode.BM, 91, true}} {
		h, f := followRig(t, c.mode)
		f.known, f.knownD = true, 6
		if c.own {
			h.e.mu.Lock()
			h.e.radioSrc = src
			h.e.mu.Unlock()
		}
		for i, g := range h.netLevelCall(62, c.tg, 10) {
			if g != 0 {
				t.Errorf("%s: frame %d GainDb %v", c.name, i, g)
			}
		}
		if len(f.began) != 0 {
			t.Errorf("%s: Begin asked %d times", c.name, len(f.began))
		}
	}
}

// The YSF and NXDN modes' calls (a YSF or NXDN hat) are tapped, leveled and
// named by the mode, with the callsign (YSF) or the ID (NXDN), and a
// remembered station is corrected at the header.
func TestLevelerLevelsYSFAndNXDNCalls(t *testing.T) {
	for _, c := range []struct {
		mode string
		hdr  network.CallHeader
	}{
		{mode.YSF, network.CallHeader{Call: 70, Src: "N1CALL-7"}},
		{mode.NXDN, network.CallHeader{Call: 70, Src: "1234567", SrcID: 1234, TG: 2002}},
	} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		f := &fakeHold{known: true, knownD: -8}
		var tapped []NetTapEvent
		h.e.SetNetTap(func(ev NetTapEvent) { tapped = append(tapped, ev) })
		h.e.SetLevelFollow(f.hold())
		gains := h.netLevelFramesFrom(c.hdr, rep(30, fLoud))
		starts := f.began
		if len(starts) != 1 || starts[0].Mode != c.mode || starts[0].Src != c.hdr.Src || starts[0].SrcID != c.hdr.SrcID || starts[0].TG != c.hdr.TG {
			t.Errorf("%s: header hook %+v", c.mode, starts)
		}
		for i, g := range gains {
			if g != -8 {
				t.Fatalf("%s: frame %d GainDb %v, want -8", c.mode, i, g)
			}
		}
		if len(tapped) == 0 || tapped[0].Mode != c.mode || tapped[0].Src != c.hdr.Src || tapped[0].SrcID != c.hdr.SrcID || tapped[0].Echo {
			t.Errorf("%s: net tap %+v", c.mode, tapped)
		}
	}
}

// A YSF reflector's or NXDN talkgroup's parrot is not tapped nor leveled, and
// neither is the node's own call heard back (its callsign on YSF, its ID on
// NXDN). The DMR echo talkgroup number is an ordinary NXDN talkgroup.
func TestLevelerSkipsYSFAndNXDNParrotsAndOwnCalls(t *testing.T) {
	ysfHdr := network.CallHeader{Call: 71, Src: "N1CALL"}
	nxdnHdr := network.CallHeader{Call: 71, Src: "1234567", SrcID: 1234, TG: 2002}
	for _, c := range []struct {
		name   string
		mode   string
		hdr    network.CallHeader
		target *mode.Target
		own    bool // the radio's last RF call was from the talker
		leveld bool // the call is another station's: leveled
	}{
		{"YSF parrot reflector", mode.YSF, ysfHdr, &mode.Target{ID: "22022"}, false, false},
		{"YSF parrot by name", mode.YSF, ysfHdr, &mode.Target{ID: "12345", Name: "Parrot"}, false, false},
		{"NXDN parrot talkgroup", mode.NXDN, nxdnHdr, &mode.Target{ID: "10"}, false, false},
		{"YSF own callsign", mode.YSF, network.CallHeader{Call: 71, Src: "n1call/p"}, &mode.Target{ID: "12345"}, true, false},
		{"NXDN own ID", mode.NXDN, nxdnHdr, &mode.Target{ID: "2002"}, true, false},
		{"YSF other station", mode.YSF, ysfHdr, &mode.Target{ID: "12345"}, false, true},
		{"NXDN talkgroup 9990", mode.NXDN, network.CallHeader{Call: 71, Src: "1234567", SrcID: 1234, TG: EchoTG}, &mode.Target{ID: "9990"}, false, true},
	} {
		h := start(t, 2, Config{})
		h.m[1].name, h.m[1].target = c.mode, c.target
		var tapped int
		f := &fakeHold{known: true, knownD: -6}
		h.e.SetNetTap(func(NetTapEvent) { tapped++ })
		h.e.SetLevelFollow(f.hold())
		if c.own {
			h.e.mu.Lock()
			h.e.radioSrc, h.e.radioCall = 1234, "N1CALL"
			h.e.mu.Unlock()
		}
		gains := h.netLevelFramesFrom(c.hdr, rep(30, fLoud))
		got := gains[len(gains)-1] != 0
		if got != c.leveld || (len(f.began) > 0) != c.leveld {
			t.Errorf("%s: last GainDb %v, header hook %d, want leveled %v", c.name, gains[len(gains)-1], len(f.began), c.leveld)
		}
		// The tap still copies the node's own call heard back (marked Echo).
		if tapped == 0 {
			t.Errorf("%s: net tap saw %d events", c.name, tapped)
		}
	}
}

// reflectorCall plays a call of the YSF or NXDN reflector behind a Reflector
// linked to slot 2 (a DMR hat): the reflector mode's header hdr and n loud
// frames, as they reach the radio. It returns the frames' GainDb.
func (h *harness) reflectorCall(r *Reflector, in *fakeMode, hdr network.CallHeader, n int) []float64 {
	h.t.Helper()
	call := hdr.Call
	in.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call, Header: hdr}
	for i, d := range rep(n, fLoud) {
		in.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: call,
			Frame: network.VoiceFrame{Call: call, Seq: uint32(i), Codec: network.CodecAMBE, Data: d}}
	}
	recv(h.t, h.r.starts, "StartTX")
	gains := make([]float64, n)
	for i := range gains {
		gains[i] = recv(h.t, h.r.writes, "WriteVoice").GainDb
	}
	in.end(call)
	h.sync()
	return gains
}

// linkReflector links a Reflector over a fake mode called name to slot 2.
func (h *harness) linkReflector(name string, target *mode.Target, ids map[string]uint32) (*Reflector, *fakeMode) {
	h.t.Helper()
	in := newFakeMode(name)
	in.target = target
	r := NewReflector(ReflectorConfig{Mode: in, Slot: 2, StationID: src,
		IDOf: func(call string) uint32 { return ids[call] }})
	if err := h.e.Link(2, r); err != nil {
		h.t.Fatal(err)
	}
	if !recv(h.t, in.frames, "SetFrames") {
		h.t.Fatal("SetFrames(false) on link")
	}
	return r, in
}

// The calls of a YSF or NXDN reflector reach a DMR hat as DMR group calls
// (Reflector): they are tapped, leveled and named by the original station,
// never by the DMR ID the Reflector maps it to, which is the node's own when
// the caller has none (two unknown callsigns are two stations).
func TestLevelerLevelsReflectorCalls(t *testing.T) {
	for _, c := range []struct {
		name    string
		mode    string
		hdr     network.CallHeader
		wantSrc string
		wantID  uint32
	}{
		{"YSF mapped ID", mode.YSF, network.CallHeader{Call: 80, Src: "N1CALL-7"}, "N1CALL-7", 0},
		{"YSF unknown, ID fell back to the station's", mode.YSF, network.CallHeader{Call: 81, Src: "N2CALL"}, "N2CALL", 0},
		{"NXDN", mode.NXDN, network.CallHeader{Call: 82, Src: "1234567", SrcID: 1234}, "1234567", 1234},
	} {
		h := start(t, 2, Config{})
		r, in := h.linkReflector(c.mode, &mode.Target{ID: "12345"}, map[string]uint32{"N1CALL-7": 3101234})
		f := &fakeHold{known: true, knownD: -8}
		var tapped []NetTapEvent
		var mu sync.Mutex // the call's end reaches the endpoint through the Reflector's goroutine
		h.e.SetNetTap(func(ev NetTapEvent) { mu.Lock(); tapped = append(tapped, ev); mu.Unlock() })
		h.e.SetLevelFollow(f.hold())
		gains := h.reflectorCall(r, in, c.hdr, 30)
		mu.Lock()
		defer mu.Unlock()
		starts := f.began
		if gains[len(gains)-1] != -8 {
			t.Errorf("%s: last GainDb %v, want -8", c.name, gains[len(gains)-1])
		}
		if len(starts) != 1 || starts[0].Mode != c.mode || starts[0].Src != c.wantSrc || starts[0].SrcID != c.wantID {
			t.Errorf("%s: header hook %+v", c.name, starts)
		}
		if len(tapped) == 0 || tapped[0].Mode != c.mode || tapped[0].Src != c.hdr.Src || tapped[0].SrcID != c.wantID || tapped[0].Echo {
			t.Errorf("%s: net tap %+v", c.name, tapped)
		}
	}
}

// A reflector's parrot through a Reflector is tapped (a listener hears the
// playback) but marked Echo and never leveled.
func TestLevelerSkipsReflectorParrot(t *testing.T) {
	for _, c := range []struct {
		mode   string
		target string
		hdr    network.CallHeader
	}{
		{mode.YSF, "22022", network.CallHeader{Call: 83, Src: "N1CALL"}},
		{mode.NXDN, "10", network.CallHeader{Call: 84, Src: "1234567", SrcID: 1234}},
	} {
		h := start(t, 2, Config{})
		r, in := h.linkReflector(c.mode, &mode.Target{ID: c.target}, nil)
		var tapped, echoes atomic.Int32
		f := &fakeHold{known: true, knownD: -8}
		h.e.SetNetTap(func(ev NetTapEvent) {
			tapped.Add(1)
			if ev.Echo || ev.End {
				echoes.Add(1)
			}
		})
		h.e.SetLevelFollow(f.hold())
		for i, g := range h.reflectorCall(r, in, c.hdr, 30) {
			if g != 0 {
				t.Fatalf("%s: frame %d GainDb %v", c.mode, i, g)
			}
		}
		if tapped.Load() == 0 || echoes.Load() != tapped.Load() || len(f.began) != 0 {
			t.Errorf("%s: parrot tapped %d (echo-marked %d), followed %d", c.mode, tapped.Load(), echoes.Load(), len(f.began))
		}
	}
}

// netTapped takes a Reflector's calls, a parrot target's too (marked Echo).
func TestNetTappedReflector(t *testing.T) {
	for _, n := range []string{mode.YSF, mode.NXDN} {
		fm := newFakeMode(n)
		h := network.CallHeader{Src: "N0CALL", SrcID: src, TG: 91}
		if !netTapped(fm, h) || !netTapped(NewReflector(ReflectorConfig{Mode: fm}), h) {
			t.Errorf("%s: a hat's or a reflector's call is not tapped", n)
		}
	}
	fm := newFakeMode(mode.YSF)
	fm.target = &mode.Target{ID: "22022"}
	r := NewReflector(ReflectorConfig{Mode: fm})
	if !netTapped(r, network.CallHeader{}) {
		t.Error("a reflector parrot is not tapped")
	}
	if !parrotCall(r, network.CallHeader{}) || parrotCall(newFakeMode(mode.YSF), network.CallHeader{}) {
		t.Error("parrotCall")
	}
}

func TestStationCall(t *testing.T) {
	for in, want := range map[string]string{"N0CALL": "N0CALL", " n0call ": "N0CALL", "N0CALL-7": "N0CALL", "n0call/p": "N0CALL", "N0CALL  ": "N0CALL", "": "", "-7": "-7"} {
		if got := StationCall(in); got != want {
			t.Errorf("StationCall(%q) = %q, want %q", in, got, want)
		}
	}
}

// bridgeMode is a fake mode that stands for the Bridge: the node's own
// audio, not a station's call.
type bridgeMode struct{ *fakeMode }

// A Bridge call is not copied to the net tap and not followed: its frames go
// out as they are (GainDb 0), and the follower is never asked about it.
func TestNetTapSkipsBridgeCalls(t *testing.T) {
	h := start(t, 2, Config{})
	fm := h.m[1]
	fm.name = mode.AllStar
	if err := h.e.Link(2, bridgeMode{fm}); err != nil {
		t.Fatal(err)
	}
	recv(t, fm.frames, "SetFrames")
	var got []NetTapEvent
	h.e.SetNetTap(func(ev NetTapEvent) { got = append(got, ev) })
	f := &fakeHold{known: true, knownD: -9}
	h.e.SetLevelFollow(f.hold())
	gains := h.netLevelFrames(40, 91, rep(60, fLoud))
	if len(got) != 0 || len(f.began) != 0 {
		t.Fatalf("net tap saw %d events, follow begin %d; want 0 and 0", len(got), len(f.began))
	}
	for i, g := range gains {
		if g != 0 {
			t.Fatalf("frame %d: GainDb %v, want 0", i, g)
		}
	}
}

// QSO One sends its app users' calls under the radio's own ID too: on Beacon a
// call under the radio's ID is the radio heard back only in an echo room. Every
// other mode keeps taking it as an echo.
func TestBeaconOwnIDIsAnEchoOnlyInAnEchoRoom(t *testing.T) {
	inList := func(_ mode.FrameMode, h network.CallHeader) bool { return h.TG == 38999 }
	for _, c := range []struct {
		name   string
		mode   string
		target string // the target's name
		tg     uint32
		pred   bool // the injected predicate is set
		echo   bool
	}{
		{"beacon normal room", mode.Beacon, "TG 38001", 38001, true, false},
		{"beacon no predicate", mode.Beacon, "TG 38001", 38001, false, false},
		{"beacon room named Echo", mode.Beacon, "QSO Echo Room", 38001, true, true},
		{"beacon room named parrot", mode.Beacon, "Parrot", 38001, false, true},
		{"beacon room in the list", mode.Beacon, "TG 38999", 38999, true, true},
		{"BM own ID", mode.BM, "TG 91", 91, true, true},
		{"TGIF own ID", mode.TGIF, "TG 91", 91, true, true},
		{"BM target named Echo", mode.BM, "Echo", 91, true, true},
	} {
		h, f := followRig(t, c.mode)
		h.m[1].target = &mode.Target{ID: "1", Name: c.target}
		var got []NetTapEvent
		h.e.SetNetTap(func(ev NetTapEvent) { got = append(got, ev) })
		if c.pred {
			h.e.SetEchoRoom(inList)
		}
		h.e.mu.Lock()
		h.e.radioSrc = src
		h.e.mu.Unlock()
		hdr := network.CallHeader{Call: 70, Src: "N0CALL", SrcID: src, TG: c.tg}
		h.netLevelFramesFrom(hdr, rep(10, fLoud))
		followed := len(f.began) == 1
		for _, ev := range got {
			if !ev.End && ev.Echo != c.echo {
				t.Errorf("%s: tap Echo = %v, want %v", c.name, ev.Echo, c.echo)
				break
			}
		}
		// (A parrot-named target is not tapped at all, which is as good as an echo.)
		if followed == c.echo {
			t.Errorf("%s: followed = %v, want %v", c.name, followed, !c.echo)
		}
	}
}

// airOf plays a network call (one frame past the prebuffer) from srcID to tg on
// the harness's slot 2 and returns the header the radio was given.
func (h *harness) airOf(call uint64, srcID, tg uint32, private bool) network.CallHeader {
	h.t.Helper()
	m := h.m[1]
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call,
		Header: network.CallHeader{Call: call, Src: "N0CALL", SrcID: srcID, TG: tg, Private: private}}
	for i := range DefaultPrebuffer {
		m.frame(call, i)
	}
	st := recv(h.t, h.r.starts, "StartTX")
	for range DefaultPrebuffer {
		recv(h.t, h.r.writes, "WriteVoice")
	}
	m.end(call)
	h.sync()
	return st
}

// The Beacon "ID for app callers" setting: a call under the node's own ID that
// is not an echo goes to the radio with source ID 0, whether the ID is known
// from the settings or from the radio's last call; an echo, the default, other
// IDs and other modes keep the ID. The tap still sees the original ID.
func TestBeaconAppCallerIDZero(t *testing.T) {
	const own, other = 3100001, 3100002
	inList := func(_ mode.FrameMode, h network.CallHeader) bool { return h.TG == 38999 }
	for _, c := range []struct {
		name     string
		mode     string
		air      BeaconAir
		radioSrc uint32
		target   string
		srcID    uint32
		want     uint32
	}{
		{"zero, own ID from settings, radio not keyed", mode.Beacon, BeaconAir{OwnID: own, ZeroAppID: true}, 0, "38001", own, 0},
		{"zero, own ID from the radio", mode.Beacon, BeaconAir{ZeroAppID: true}, own, "38001", own, 0},
		{"zero, echo room by name", mode.Beacon, BeaconAir{OwnID: own, ZeroAppID: true}, 0, "Echo", own, own},
		{"zero, echo room in the list", mode.Beacon, BeaconAir{OwnID: own, ZeroAppID: true}, 0, "38999", own, own},
		{"zero, other ID", mode.Beacon, BeaconAir{OwnID: own, ZeroAppID: true}, own, "38001", other, other},
		{"default keeps own ID", mode.Beacon, BeaconAir{OwnID: own}, own, "38001", own, own},
		{"other mode unaffected", mode.BM, BeaconAir{OwnID: own, ZeroAppID: true}, own, "38001", own, own},
	} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		h.m[1].target = &mode.Target{ID: c.target, Name: c.target}
		if c.mode == mode.Beacon && c.target == "Echo" {
			h.m[1].target.Name = "Echo"
		}
		h.e.SetEchoRoom(inList)
		h.e.SetBeaconAir(c.air)
		var seen []uint32
		h.e.SetNetTap(func(ev NetTapEvent) { seen = append(seen, ev.SrcID) })
		h.e.mu.Lock()
		h.e.radioSrc = c.radioSrc
		h.e.mu.Unlock()
		tg := uint32(38001)
		if c.target == "38999" {
			tg = 38999
		}
		got := h.airOf(80, c.srcID, tg, false)
		if got.SrcID != c.want {
			t.Errorf("%s: radio got source %d, want %d", c.name, got.SrcID, c.want)
		}
		h.sync()
		for _, s := range seen {
			if s != c.srcID {
				t.Errorf("%s: tap saw source %d, want the original %d", c.name, s, c.srcID)
			}
		}
	}
}

// The Beacon "Show calls on" setting: a group call to TG 9 shows on the tuned
// room's number; with no room, a private call, another talkgroup or the default
// it is left as the network sent it. The echo decision is unaffected.
func TestBeaconShowCallsOnRoom(t *testing.T) {
	for _, c := range []struct {
		name    string
		mode    string
		show    bool
		target  *mode.Target
		tg      uint32
		private bool
		want    uint32
	}{
		{"room", mode.Beacon, true, &mode.Target{ID: "38306"}, 9, false, 38306},
		{"default stays 9", mode.Beacon, false, &mode.Target{ID: "38306"}, 9, false, 9},
		{"no room", mode.Beacon, true, nil, 9, false, 9},
		{"target not a number", mode.Beacon, true, &mode.Target{ID: "x"}, 9, false, 9},
		{"private call", mode.Beacon, true, &mode.Target{ID: "38306"}, 9, true, 9},
		{"another talkgroup", mode.Beacon, true, &mode.Target{ID: "38306"}, 38305, false, 38305},
		{"other mode", mode.BM, true, &mode.Target{ID: "38306"}, 9, false, 9},
	} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		h.m[1].target = c.target
		h.e.SetBeaconAir(BeaconAir{ShowRoom: c.show})
		var tgs []uint32
		h.e.SetNetTap(func(ev NetTapEvent) { tgs = append(tgs, ev.TG) })
		got := h.airOf(81, 3100002, c.tg, c.private)
		if got.TG != c.want || got.Private != c.private {
			t.Errorf("%s: radio got %+v, want TG %d", c.name, got, c.want)
		}
		h.sync()
		for _, tg := range tgs {
			if tg != c.tg {
				t.Errorf("%s: tap saw TG %d, want the network's %d", c.name, tg, c.tg)
			}
		}
	}
}

// Both settings together: an app caller's call to TG 9 in room 38306 shows as
// source 0 on the room; the same call in an echo room keeps the ID.
func TestBeaconAirBothSettings(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.Beacon
	h.m[1].target = &mode.Target{ID: "38306", Name: "TG 38306"}
	h.e.SetBeaconAir(BeaconAir{OwnID: 3100001, ZeroAppID: true, ShowRoom: true})
	if got := h.airOf(82, 3100001, 9, false); got.SrcID != 0 || got.TG != 38306 {
		t.Errorf("app caller: %+v", got)
	}
	h.m[1].target = &mode.Target{ID: "38001", Name: "Echo room"}
	if got := h.airOf(83, 3100001, 9, false); got.SrcID != 3100001 || got.TG != 38001 {
		t.Errorf("echo: %+v", got)
	}
}

// On a duplex hat the Reflector is handed out as a ShareAny view: the checks
// for a repacked YSF or NXDN call must see through it.
func TestRepackedChecksSeeThroughSharedView(t *testing.T) {
	in := newFakeMode(mode.NXDN)
	r := NewReflector(ReflectorConfig{Mode: in, Slot: 2, StationID: src})
	views, _ := ShareAny(r, []int{1, 2}, 2)
	e := &Endpoint{radioSrc: 3101234}
	h := network.CallHeader{SrcID: 3101234, OrigID: 1234}
	for i, m := range []mode.FrameMode{r, views[0], views[1]} {
		if e.radioHeardBack(m, h) {
			t.Errorf("mode %d: a repacked call with the radio's DMR ID taken for an echo", i)
		}
		if got := stationHdr(m, h).SrcID; got != 1234 {
			t.Errorf("mode %d: talker SrcID %d, want the original 1234", i, got)
		}
	}
}

// The owner's case: a duplex hat linked to YSF parrot reflector 22022 through
// a Reflector (handed out as a ShareAny view). The parrot's playback carries
// the radio's own callsign; it is tapped for Listen, marked Echo, not leveled
// and not counted as another station.
func TestDuplexYSFParrotPlaybackIsTappedAsEcho(t *testing.T) {
	h := start(t, 2, Config{})
	in := newFakeMode(mode.YSF)
	in.target = &mode.Target{ID: "22022"}
	r := NewReflector(ReflectorConfig{Mode: in, Slot: 2, StationID: src})
	views, _ := ShareAny(r, []int{1, 2}, 2)
	if err := h.e.Link(2, views[1]); err != nil {
		t.Fatal(err)
	}
	if !recv(h.t, in.frames, "SetFrames") {
		t.Fatal("SetFrames(false) on link")
	}
	f := &fakeHold{known: true, knownD: -8}
	var mu sync.Mutex
	var tapped, echoes int
	h.e.SetNetTap(func(ev NetTapEvent) {
		mu.Lock()
		tapped++
		if ev.Echo || ev.End {
			echoes++
		}
		mu.Unlock()
	})
	h.e.SetLevelFollow(f.hold())
	h.reflectorCall(r, in, network.CallHeader{Call: 90, Src: "N1CALL"}, 30)
	mu.Lock()
	defer mu.Unlock()
	if tapped == 0 || echoes != tapped || len(f.began) != 0 {
		t.Errorf("parrot playback: tapped %d, echo-marked %d, followed %d", tapped, echoes, len(f.began))
	}
}
