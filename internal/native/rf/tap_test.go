package rf

import (
	"bytes"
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

// netLevelCall plays a network call of n frames to slot 2 and returns the
// GainDb of every frame the radio was given.
func (h *harness) netLevelCall(call uint64, tg uint32, n int) []float64 {
	m := h.m[1]
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: call,
		Header: network.CallHeader{Call: call, Src: "N0CALL", SrcID: src, TG: tg}}
	for i := range n {
		m.frame(call, i)
	}
	recv(h.t, h.r.starts, "StartTX")
	gains := make([]float64, n)
	for i := range gains {
		gains[i] = recv(h.t, h.r.writes, "WriteVoice").GainDb
	}
	m.end(call)
	h.sync()
	return gains
}

// The leveler is asked once, after LevelFrames frames, and its answer applies
// from then to the end of the call; the frames before it go out untouched.
func TestLevelerLatchesAfterLevelFrames(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var asked []LevelRequest
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLeveler(func(r LevelRequest) float64 { asked = append(asked, r); return 6 }) // runs in the loop
	gains := h.netLevelCall(30, 91, LevelFrames+15)
	if len(asked) != 1 || asked[0].Slot != 2 || asked[0].Call != 30 || asked[0].SrcID != src || asked[0].TG != 91 {
		t.Fatalf("leveler asked %+v", asked)
	}
	for i, g := range gains {
		want := 0.0
		if i >= LevelFrames-1 {
			want = 6
		}
		if g != want {
			t.Errorf("frame %d: GainDb %v, want %v", i, g, want)
		}
	}
	// The next call starts over: untouched until its own decision.
	h.clk.add(5 * time.Second)
	h.tick()
	if g := h.netLevelCall(31, 91, LevelFrames-5); len(asked) != 1 {
		t.Errorf("a short call was asked: %+v", asked)
	} else {
		for i, v := range g {
			if v != 0 {
				t.Errorf("short call frame %d: GainDb %v", i, v)
			}
		}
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
		for i, g := range h.netLevelCall(32, c.tg, LevelFrames+5) {
			if g != 0 {
				t.Errorf("%s: frame %d GainDb %v", c.name, i, g)
			}
		}
		if n != 0 {
			t.Errorf("%s: leveler asked %d times", c.name, n)
		}
	}
}
