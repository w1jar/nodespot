package rf

import (
	"bytes"
	"math"
	"slices"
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

// What is not another station's call as it came is not copied: the echo
// talkgroup, a parrot target, and every mode that is not a DMR network, YSF
// or NXDN (the Bridge's and Parrot's audio).
func TestNetTapSkipsNodeAudioAndParrots(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
		tg   uint32
	}{
		{"echo talkgroup", mode.BM, EchoTG},
		{"bridge (ASL)", mode.AllStar, 91},
		{"parrot", mode.EchoTest, 91},
	} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		n := 0
		h.e.SetNetTap(func(NetTapEvent) { n++ })
		h.netCallOn(21, src, c.tg)
		if n != 0 {
			t.Errorf("%s: net tap saw %d events", c.name, n)
		}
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
	fMid     = levelAMBE(40, 20) // about 73 dB steady: 10 dB under fLoud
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

// gainChange is a new correction asked for at frame at.
type gainChange struct {
	at int
	db float64
}

// rampedGains is the GainDb of n frames that start at start and move, from
// every change's frame on, to its correction in LevelRampFrames equal steps
// (a change during a ramp starts from where the ramp is).
func rampedGains(n int, start float64, changes ...gainChange) []float64 {
	out := make([]float64, n)
	gain, target, step := start, start, 0.0
	for i := range out {
		for _, c := range changes {
			if c.at == i {
				target, step = c.db, math.Abs(c.db-gain)/LevelRampFrames
			}
		}
		if d := target - gain; math.Abs(d) <= step {
			gain = target
		} else {
			gain += math.Copysign(step, d)
		}
		out[i] = gain
	}
	return out
}

// noEarly is f for the tests that do not look at the early question (see
// TestLevelerAsksEarly): it is answered 0 and not counted.
func noEarly(f func(LevelRequest) float64) func(LevelRequest) float64 {
	return func(r LevelRequest) float64 {
		if r.Early {
			return 0
		}
		return f(r)
	}
}

// The leveler is first asked once the call has LevelSpeechFrames speech frames
// (after the LevelSkipFrames settling ones) and once more at LevelSettleFrames;
// the frames before an answer go out untouched, and the latest answer applies
// to the frames after it.
func TestLevelerAsksOnSpeechAndSettles(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(noEarly(func(r LevelRequest) float64 { asked = append(asked, r); return float64(len(asked)) * 2 })) // runs in the loop
	first := LevelSkipFrames + LevelSpeechFrames
	settle := LevelSkipFrames + LevelSettleFrames
	gains := h.netLevelCall(30, 91, settle+2*LevelSpeechFrames+10)
	if len(asked) != 2 {
		t.Fatalf("leveler asked %d times: %+v", len(asked), asked)
	}
	if r := asked[0]; r.Slot != 2 || r.Call != 30 || r.SrcID != src || r.TG != 91 || r.SpeechFrames != LevelSpeechFrames || r.MedianDb < 80 || r.ActivePowDb < 80 {
		t.Errorf("first request %+v", r)
	}
	if asked[1].SpeechFrames != LevelSettleFrames {
		t.Errorf("second request covers %d speech frames", asked[1].SpeechFrames)
	}
	want := rampedGains(len(gains), 0, gainChange{first - 1, 2}, gainChange{settle - 1, 4})
	for i, g := range gains {
		if math.Abs(g-want[i]) > 1e-9 {
			t.Errorf("frame %d: GainDb %v, want %v", i, g, want[i])
		}
	}
	// The next call starts over: untouched until its own decision.
	h.clk.add(5 * time.Second)
	h.tick()
	n := len(asked)
	for i, v := range h.netLevelCall(31, 91, first-5) {
		if v != 0 {
			t.Errorf("short call frame %d: GainDb %v", i, v)
		}
	}
	if len(asked) != n {
		t.Errorf("a short call was asked: %+v", asked[n:])
	}
}

// Silence, erasure and tone frames, and frames far below the call's loudest,
// are not speech: a call that starts with a second of silence or low frames
// is asked only once it has speech, and the reading covers the loud frames
// only (a steady loud frame reads about 83 dB on the gain scale).
func TestLevelerCountsSpeechOnly(t *testing.T) {
	for _, c := range []struct {
		name string
		head [][]byte
	}{
		{"silence", rep(50, fSilence)},
		{"erasure and tone", append(rep(25, fErasure), rep(25, fTone)...)},
	} {
		h := start(t, 2, Config{})
		h.m[1].name = mode.BM
		var asked []LevelRequest
		h.e.SetNetTap(func(NetTapEvent) {})
		h.e.SetLeveler(noEarly(func(r LevelRequest) float64 { asked = append(asked, r); return -10 }))
		// Fewer than the needed speech frames after the head: never asked.
		h.netLevelFrames(40, 91, append(slices.Clone(c.head), rep(LevelSkipFrames+LevelSpeechFrames-1, fLoud)...))
		if len(asked) != 0 {
			t.Errorf("%s: asked before enough speech: %+v", c.name, asked)
		}
		h.clk.add(5 * time.Second)
		h.tick()
		h.netLevelFrames(41, 91, append(slices.Clone(c.head), rep(LevelSkipFrames+LevelSpeechFrames, fLoud)...))
		if len(asked) != 1 || asked[0].SpeechFrames != LevelSpeechFrames || asked[0].ActivePowDb < 80 {
			t.Errorf("%s: asked %+v", c.name, asked)
		}
	}
	// Quiet frames before the loud speech are outside the active window: they
	// do not count and do not pull the reading down.
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(noEarly(func(r LevelRequest) float64 { asked = append(asked, r); return 0 }))
	h.netLevelFrames(42, 91, slices.Concat(rep(50, fQuiet), rep(LevelSkipFrames+LevelSpeechFrames+10, fLoud)))
	if len(asked) != 1 || asked[0].SpeechFrames != LevelSpeechFrames || asked[0].ActivePowDb < 80 {
		t.Errorf("quiet head: asked %+v", asked)
	}
	// A quieter call (10 dB under the loud one) reads 10 dB lower.
	h.clk.add(5 * time.Second)
	h.tick()
	h.netLevelFrames(43, 91, rep(LevelSkipFrames+LevelSpeechFrames, fMid))
	if len(asked) != 2 || asked[0].ActivePowDb-asked[1].ActivePowDb < 8 {
		t.Errorf("mid call: asked %+v", asked)
	}
}

// Calls the net tap skips are never leveled.
func TestLevelerSkipsWhatTheTapSkips(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
		tg   uint32
	}{{"echo talkgroup", mode.BM, EchoTG}, {"bridge (ASL)", mode.AllStar, 91}, {"parrot", mode.EchoTest, 91}} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		n := 0
		h.e.SetNetTap(func(NetTapEvent) {})
		h.e.SetLeveler(noEarly(func(LevelRequest) float64 { n++; return 6 }))
		for i, g := range h.netLevelCall(32, c.tg, LevelSkipFrames+3*LevelSpeechFrames) {
			if g != 0 {
				t.Errorf("%s: frame %d GainDb %v", c.name, i, g)
			}
		}
		if n != 0 {
			t.Errorf("%s: leveler asked %d times", c.name, n)
		}
	}
}

// A call from the radio's own source ID (its own voice played back) is not
// leveled.
func TestLevelerSkipsOwnID(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	n := 0
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(noEarly(func(LevelRequest) float64 { n++; return 6 }))
	h.e.mu.Lock()
	h.e.radioSrc = src
	h.e.mu.Unlock()
	for i, g := range h.netLevelCall(33, 91, LevelSkipFrames+2*LevelSpeechFrames) {
		if g != 0 {
			t.Errorf("frame %d GainDb %v", i, g)
		}
	}
	if n != 0 {
		t.Errorf("leveler asked %d times", n)
	}
}

// A remembered talker's call is corrected at the header: every frame, the
// first included, carries the correction, and the leveler's later answers
// (the endpoint still asks) can keep it; an unknown talker goes out untouched
// until its first decision.
func TestLevelStartCorrectsFromTheFirstFrame(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	h.e.SetNetTap(func(NetTapEvent) {})
	var asked, headers int
	h.e.SetLeveler(func(r LevelRequest) float64 {
		if !r.Early {
			asked++
		}
		return -10
	})
	h.e.SetLevelStart(func(l LevelStart) (float64, bool) {
		headers++
		return -10, l.SrcID == src
	})
	gains := h.netLevelCall(60, 91, LevelSkipFrames+LevelSettleFrames+10)
	if headers != 1 {
		t.Fatalf("header hook asked %d times", headers)
	}
	for i, g := range gains {
		if g != -10 {
			t.Fatalf("frame %d: GainDb %v, want -10 from the first frame", i, g)
		}
	}
	if asked != 2 {
		t.Errorf("the leveler was asked %d times, want the first decision and the refinement", asked)
	}
}

// A talker the header hook does not know is leveled as before: untouched
// until the first decision.
func TestLevelStartUnknownTalker(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(noEarly(func(LevelRequest) float64 { return -10 }))
	h.e.SetLevelStart(func(LevelStart) (float64, bool) { return 0, false })
	gains := h.netLevelCall(61, 91, LevelSkipFrames+LevelSpeechFrames+LevelRampFrames+5)
	if gains[0] != 0 || gains[len(gains)-1] != -10 {
		t.Errorf("gains %v ... %v", gains[0], gains[len(gains)-1])
	}
	// The change came while the call was on the air: it was eased in.
	at := LevelSkipFrames + LevelSpeechFrames - 1
	if g := gains[at]; g >= 0 || g <= -10 {
		t.Errorf("frame %d: GainDb %v, want a step on the way to -10", at, g)
	}
}

// The header hook is not asked for the calls the net tap skips nor for the
// radio's own ID.
func TestLevelStartSkipsWhatTheTapSkips(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
		tg   uint32
		own  bool
	}{{"echo talkgroup", mode.BM, EchoTG, false}, {"bridge (ASL)", mode.AllStar, 91, false}, {"parrot", mode.EchoTest, 91, false}, {"own ID", mode.BM, 91, true}} {
		h := start(t, 2, Config{})
		h.m[1].name = c.mode
		n := 0
		h.e.SetNetTap(func(NetTapEvent) {})
		h.e.SetLeveler(noEarly(func(LevelRequest) float64 { return 6 }))
		h.e.SetLevelStart(func(LevelStart) (float64, bool) { n++; return 6, true })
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
		if n != 0 {
			t.Errorf("%s: header hook asked %d times", c.name, n)
		}
	}
}

// After the refinement the leveler is not asked again in the call.
func TestLevelerLocksAfterRefinement(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(noEarly(func(r LevelRequest) float64 { asked = append(asked, r); return float64(len(asked)) * -2 }))
	gains := h.netLevelCall(63, 91, LevelSkipFrames+4*LevelSpeechFrames+LevelSettleFrames)
	if len(asked) != 2 || asked[0].SpeechFrames != LevelSpeechFrames || asked[1].SpeechFrames != LevelSettleFrames {
		t.Fatalf("asked %+v, want the first decision and one refinement", asked)
	}
	if g := gains[len(gains)-1]; g != -4 {
		t.Errorf("final GainDb %v, want the refinement's -4 held", g)
	}
	// The next call starts over.
	h.clk.add(5 * time.Second)
	h.tick()
	h.netLevelCall(64, 91, LevelSkipFrames+LevelSpeechFrames)
	if len(asked) != 3 || asked[2].SpeechFrames != LevelSpeechFrames {
		t.Errorf("next call: %+v", asked[2:])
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
		var asked []LevelRequest
		var starts []LevelStart
		var tapped []NetTapEvent
		h.e.SetNetTap(func(ev NetTapEvent) { tapped = append(tapped, ev) })
		h.e.SetLeveler(func(r LevelRequest) float64 {
			if !r.Early {
				asked = append(asked, r)
			}
			return -8
		})
		h.e.SetLevelStart(func(l LevelStart) (float64, bool) { starts = append(starts, l); return -8, true })
		gains := h.netLevelFramesFrom(c.hdr, rep(LevelSkipFrames+LevelSettleFrames+10, fLoud))
		if len(asked) != 2 || asked[0].Mode != c.mode || asked[0].Src != c.hdr.Src || asked[0].SrcID != c.hdr.SrcID || asked[0].SpeechFrames != LevelSpeechFrames {
			t.Errorf("%s: leveler asked %+v", c.mode, asked)
		}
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
		var tapped, asked, starts int
		h.e.SetNetTap(func(NetTapEvent) { tapped++ })
		h.e.SetLeveler(noEarly(func(LevelRequest) float64 { asked++; return -6 }))
		h.e.SetLevelStart(func(LevelStart) (float64, bool) { starts++; return -6, true })
		if c.own {
			h.e.mu.Lock()
			h.e.radioSrc, h.e.radioCall = 1234, "N1CALL"
			h.e.mu.Unlock()
		}
		gains := h.netLevelFramesFrom(c.hdr, rep(LevelSkipFrames+LevelSettleFrames, fLoud))
		got := gains[len(gains)-1] != 0
		if got != c.leveld || (asked > 0) != c.leveld || (starts > 0) != c.leveld {
			t.Errorf("%s: last GainDb %v, asked %d, header hook %d, want leveled %v", c.name, gains[len(gains)-1], asked, starts, c.leveld)
		}
		// The tap still copies the node's own call heard back (marked Echo).
		if (tapped > 0) != (c.leveld || c.own) {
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
		var asked []LevelRequest
		var starts []LevelStart
		var tapped []NetTapEvent
		var mu sync.Mutex // the call's end reaches the endpoint through the Reflector's goroutine
		h.e.SetNetTap(func(ev NetTapEvent) { mu.Lock(); tapped = append(tapped, ev); mu.Unlock() })
		h.e.SetLeveler(noEarly(func(q LevelRequest) float64 { asked = append(asked, q); return -8 }))
		h.e.SetLevelStart(func(l LevelStart) (float64, bool) { starts = append(starts, l); return -8, true })
		gains := h.reflectorCall(r, in, c.hdr, LevelSkipFrames+LevelSettleFrames+10)
		mu.Lock()
		defer mu.Unlock()
		if gains[len(gains)-1] != -8 {
			t.Errorf("%s: last GainDb %v, want -8", c.name, gains[len(gains)-1])
		}
		if len(asked) != 2 || asked[0].Mode != c.mode || asked[0].Src != c.hdr.Src || asked[0].SrcID != c.wantID {
			t.Errorf("%s: leveler asked %+v", c.name, asked)
		}
		if len(starts) != 1 || starts[0].Mode != c.mode || starts[0].Src != c.wantSrc || starts[0].SrcID != c.wantID {
			t.Errorf("%s: header hook %+v", c.name, starts)
		}
		if len(tapped) == 0 || tapped[0].Mode != c.mode || tapped[0].Src != c.hdr.Src || tapped[0].SrcID != c.wantID || tapped[0].Echo {
			t.Errorf("%s: net tap %+v", c.name, tapped)
		}
	}
}

// A reflector's parrot through a Reflector is not tapped nor leveled.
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
		var tapped atomic.Int32
		asked := 0
		h.e.SetNetTap(func(NetTapEvent) { tapped.Add(1) })
		h.e.SetLeveler(noEarly(func(LevelRequest) float64 { asked++; return -8 }))
		for i, g := range h.reflectorCall(r, in, c.hdr, LevelSkipFrames+LevelSpeechFrames+5) {
			if g != 0 {
				t.Fatalf("%s: frame %d GainDb %v", c.mode, i, g)
			}
		}
		if tapped.Load() != 0 || asked != 0 {
			t.Errorf("%s: parrot tapped %d, asked %d", c.mode, tapped.Load(), asked)
		}
	}
}

// netTapped takes a Reflector's calls, but not a parrot target's.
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
	if netTapped(NewReflector(ReflectorConfig{Mode: fm}), network.CallHeader{}) {
		t.Error("a reflector parrot is tapped")
	}
}

func TestStationCall(t *testing.T) {
	for in, want := range map[string]string{"N0CALL": "N0CALL", " n0call ": "N0CALL", "N0CALL-7": "N0CALL", "n0call/p": "N0CALL", "N0CALL  ": "N0CALL", "": "", "-7": "-7"} {
		if got := StationCall(in); got != want {
			t.Errorf("StationCall(%q) = %q, want %q", in, got, want)
		}
	}
}

// bridgeMode is a fake mode that the net tap treats as the Bridge: leveled
// like any call, but with no talker for the station memory.
type bridgeMode struct{ *fakeMode }

func (bridgeMode) MeasureOnly() bool { return true }

// A Bridge call is copied to the net tap with Measure set (and never as an
// echo), and is leveled like any call: the leveler is asked (with Bridge set)
// at the first and the settle mark, and its answer is the GainDb of the frames
// that follow. The station memory is never asked for it (no level start).
func TestNetTapLevelsBridgeCalls(t *testing.T) {
	h := start(t, 2, Config{})
	fm := h.m[1]
	fm.name = mode.AllStar
	if err := h.e.Link(2, bridgeMode{fm}); err != nil {
		t.Fatal(err)
	}
	recv(t, fm.frames, "SetFrames")
	var got []NetTapEvent
	var asked []LevelRequest
	started := 0
	h.e.SetNetTap(func(ev NetTapEvent) { got = append(got, ev) })
	h.e.SetLeveler(noEarly(func(r LevelRequest) float64 { asked = append(asked, r); return -5 }))
	h.e.SetLevelStart(func(LevelStart) (float64, bool) { started++; return -9, true })
	n := LevelSkipFrames + LevelSettleFrames + 10
	gains := h.netLevelFrames(40, 91, rep(n, fLoud))
	if len(got) != n+1 {
		t.Fatalf("net tap saw %d events, want %d frames and the end", len(got), n)
	}
	for i, ev := range got {
		if !ev.Measure || ev.Echo || ev.Mode != mode.AllStar || ev.End != (i == n) {
			t.Fatalf("event %d: %+v", i, ev)
		}
	}
	if len(asked) != 2 || started != 0 {
		t.Fatalf("leveler asked %d times, level start %d; want 2 and 0", len(asked), started)
	}
	for _, r := range asked {
		if !r.Bridge || r.Mode != mode.AllStar {
			t.Errorf("request %+v", r)
		}
	}
	// The first frames go out as they are; the answer applies to the rest.
	if gains[0] != 0 || gains[n-1] != -5 {
		t.Errorf("first GainDb %v, last %v; want 0 and -5", gains[0], gains[n-1])
	}
	// The call to a parrot target through a bridge is not copied.
	got = nil
	fm.target = &mode.Target{ID: "x", Name: "Parrot"}
	h.clk.add(5 * time.Second)
	h.tick()
	h.netLevelFrames(41, 91, rep(10, fLoud))
	if len(got) != 0 {
		t.Errorf("a parrot call was copied: %d events", len(got))
	}
}

// The leveler is asked three times: an early question at LevelEarlyFrames
// speech frames (LevelRequest.Early), then the first decision and the settle
// question. The early answer applies from the next frame, and a call too short
// for it is never asked.
func TestLevelerAsksEarly(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return float64(-4 * len(asked)) })
	early := LevelSkipFrames + LevelEarlyFrames
	first := LevelSkipFrames + LevelSpeechFrames
	settle := LevelSkipFrames + LevelSettleFrames
	gains := h.netLevelCall(90, 91, settle+10)
	if len(asked) != 3 {
		t.Fatalf("asked %d times: %+v", len(asked), asked)
	}
	for i, want := range []struct {
		frames int
		early  bool
	}{{LevelEarlyFrames, true}, {LevelSpeechFrames, false}, {LevelSettleFrames, false}} {
		if asked[i].SpeechFrames != want.frames || asked[i].Early != want.early {
			t.Errorf("request %d: %+v, want %d speech frames, early %v", i, asked[i], want.frames, want.early)
		}
	}
	if LevelEarlyFrames >= LevelSpeechFrames {
		t.Fatal("the early mark must come before the first decision")
	}
	want := rampedGains(len(gains), 0, gainChange{early - 1, -4}, gainChange{first - 1, -8}, gainChange{settle - 1, -12})
	for i, g := range gains {
		if math.Abs(g-want[i]) > 1e-9 {
			t.Errorf("frame %d: GainDb %v, want %v", i, g, want[i])
		}
	}
	// A call that ends before the early mark is never asked.
	h.clk.add(5 * time.Second)
	h.tick()
	n := len(asked)
	h.netLevelCall(91, 91, early-2)
	if len(asked) != n {
		t.Errorf("a short call was asked: %+v", asked[n:])
	}
}
