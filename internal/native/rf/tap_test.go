package rf

import (
	"bytes"
	"slices"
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

func (m *fakeMode) Status() mode.Status { return mode.Status{} }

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
// talkgroup, a parrot target, and every mode that is not a DMR network (the
// Bridge's and Parrot's audio, a reflector's frames).
func TestNetTapSkipsNodeAudioAndParrots(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
		tg   uint32
	}{
		{"echo talkgroup", mode.BM, EchoTG},
		{"bridge (ASL)", mode.AllStar, 91},
		{"reflector (YSF)", mode.YSF, 91},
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
	m := h.m[1]
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call,
		Header: network.CallHeader{Call: call, Src: "N0CALL", SrcID: src, TG: tg}}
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

// The leveler is first asked once the call has LevelSpeechFrames speech frames
// (after the LevelSkipFrames settling ones) and once more at LevelSettleFrames;
// the frames before an answer go out untouched, and the latest answer applies
// to the frames after it.
func TestLevelerAsksOnSpeechAndSettles(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return float64(len(asked)) * 2 }) // runs in the loop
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
	for i, g := range gains {
		want := 0.0
		switch {
		case i >= settle-1:
			want = 4
		case i >= first-1:
			want = 2
		}
		if g != want {
			t.Errorf("frame %d: GainDb %v, want %v", i, g, want)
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
		h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return -10 })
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
	h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return 0 })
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
		h.e.SetLeveler(func(LevelRequest) float64 { n++; return 6 })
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
	h.e.SetLeveler(func(LevelRequest) float64 { n++; return 6 })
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
	h.e.SetLeveler(func(LevelRequest) float64 { asked++; return -10 })
	h.e.SetLevelStart(func(slot int, call uint64, srcID, tg uint32) (float64, bool) {
		headers++
		return -10, srcID == src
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
	h.e.SetLeveler(func(LevelRequest) float64 { return -10 })
	h.e.SetLevelStart(func(int, uint64, uint32, uint32) (float64, bool) { return 0, false })
	gains := h.netLevelCall(61, 91, LevelSkipFrames+LevelSpeechFrames+5)
	if gains[0] != 0 || gains[len(gains)-1] != -10 {
		t.Errorf("gains %v ... %v", gains[0], gains[len(gains)-1])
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
		h.e.SetLeveler(func(LevelRequest) float64 { return 6 })
		h.e.SetLevelStart(func(int, uint64, uint32, uint32) (float64, bool) { n++; return 6, true })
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
	h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return float64(len(asked)) * -2 })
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
