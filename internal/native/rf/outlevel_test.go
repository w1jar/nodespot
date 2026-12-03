package rf

import (
	"bytes"
	"math"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// speechFrame is a steady voice frame: pitch index 40 and a mid-scale gain
// index, the other bits 0 (a loud frame with room to boost).
func speechFrame() []byte {
	var f dmr.AMBE
	for _, p := range []int{8, 11, 2, 4} { // gain index bits, then pitch 40
		f[p>>3] |= 0x80 >> (p & 7)
	}
	return f[:]
}

func medianDb(frames [][]byte) float64 {
	m := dmr.GainMeter{SkipVoice: LevelSkipFrames}
	for _, f := range frames {
		m.Add(dmr.AMBE(f))
	}
	return m.Result().MedianDb
}

// rfSpeech plays one RF call of n speech frames on slot 2 and returns the
// frames the mode got.
func (h *harness) rfSpeech(m *fakeMode, call uint64, n int) [][]byte {
	h.t.Helper()
	h.rfHeader(call, 2, src)
	recv(h.t, m.hdrs, "SendHeader")
	for i := range n {
		h.sink.Voice(network.VoiceFrame{Call: call, Seq: uint32(i), Codec: network.CodecAMBE, Data: speechFrame()})
	}
	h.sink.End(call)
	recv(h.t, m.ends, "EndFrames")
	var out [][]byte
	for range n {
		out = append(out, recv(h.t, m.voice, "SendFrame").Data)
	}
	h.sync()
	return out
}

func within(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s: %.1f dB, want %.1f +- %.0f", what, got, want, tol)
	}
}

// The outgoing level shifts the radio's frames by about the set amount on the
// DMR networks and on a YSF or NXDN mode, cut or boost.
func TestOutLevelShiftsPassthroughModes(t *testing.T) {
	for _, name := range []string{mode.BM, mode.DMR, mode.TGIF, mode.YSF, mode.NXDN} {
		for _, db := range []float64{-12, -6, -3.5, 3, 6} {
			h := start(t, 2, Config{})
			h.m[1].name = name
			h.e.SetOutLevel(db)
			base := medianDb(repeat(speechFrame(), 60))
			got := medianDb(h.rfSpeech(h.m[1], 10, 60))
			within(t, name, got-base, db, 2)
		}
	}
}

func repeat(f []byte, n int) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = f
	}
	return out
}

// An RF call to a YSF or NXDN reflector through a Reflector is shifted too.
func TestOutLevelThroughReflector(t *testing.T) {
	for _, name := range []string{mode.YSF, mode.NXDN} {
		h := start(t, 2, Config{})
		m := &reflFake{fakeMode: newFakeMode(name), linked: "12345"}
		r := NewReflector(ReflectorConfig{Mode: m, Slot: 2, Link: m.set, Unlink: func() error { return m.set("") }, StationID: 7654321})
		if err := h.e.Link(2, r); err != nil {
			t.Fatal(err)
		}
		recv(t, m.frames, "SetFrames")
		h.e.SetOutLevel(-6)
		base := medianDb(repeat(speechFrame(), 60))
		got := medianDb(h.rfSpeech(m.fakeMode, 10, 60))
		within(t, name+" reflector", got-base, -6, 2)
	}
}

// With 0 the frames reach the mode byte for byte, and so do the frames of
// modes the outgoing level does not apply to.
func TestOutLevelZeroAndTranscodedUntouched(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	for i, f := range h.rfSpeech(h.m[1], 10, 30) {
		if !bytes.Equal(f, speechFrame()) {
			t.Fatalf("frame %d changed at 0 dB: %x", i, f)
		}
	}
	for _, name := range []string{mode.AllStar, mode.EchoLink, mode.P25, mode.M17} {
		h := start(t, 2, Config{})
		h.m[1].name = name
		h.e.SetOutLevel(-9)
		for i, f := range h.rfSpeech(h.m[1], 10, 30) {
			if !bytes.Equal(f, speechFrame()) {
				t.Fatalf("%s frame %d changed: %x", name, i, f)
			}
		}
	}
	// The Bridge is never shifted, whatever its name; the Parrot and the
	// Reflector are.
	e := &Endpoint{cfg: Config{Codec: network.CodecAMBE}}
	if e.outShifts(&Bridge{}) || !e.outShifts(&Parrot{}) || !e.outShifts(&Reflector{}) || e.outShifts(nil) {
		t.Error("outShifts: Bridge, Parrot, Reflector")
	}
	// A hat that carries IMBE (P25) is never shifted.
	e.cfg.Codec = network.CodecIMBE
	if e.outShifts(&Parrot{}) {
		t.Error("outShifts on an IMBE endpoint")
	}
}

// The tap (the leveler's own-call calibration) sees the frames as the radio
// sent them, before the shift, and the shift is fixed for a call: a change
// applies from the next one.
func TestOutLevelTapSeesFramesBeforeShiftAndAppliesNextCall(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	var tapped [][]byte
	h.e.SetTap(func(ev TapEvent) {
		if !ev.End {
			tapped = append(tapped, append([]byte(nil), ev.Frame[:]...))
		}
	})
	h.e.SetOutLevel(-8)
	out := h.rfSpeech(h.m[1], 10, 40)
	h.sync()
	if len(tapped) != 40 {
		t.Fatalf("tap saw %d frames", len(tapped))
	}
	for i, f := range tapped {
		if !bytes.Equal(f, speechFrame()) {
			t.Fatalf("tapped frame %d was shifted: %x", i, f)
		}
	}
	within(t, "sent", medianDb(out)-medianDb(tapped), -8, 2)

	// A change in the middle of a call waits for the next call.
	h.clk.add(5e9)
	h.tick()
	h.rfHeader(11, 2, src)
	recv(t, h.m[1].hdrs, "SendHeader")
	h.sink.Voice(network.VoiceFrame{Call: 11, Codec: network.CodecAMBE, Data: speechFrame()})
	h.e.SetOutLevel(0)
	h.sink.Voice(network.VoiceFrame{Call: 11, Seq: 1, Codec: network.CodecAMBE, Data: speechFrame()})
	h.sink.End(11)
	recv(t, h.m[1].ends, "EndFrames")
	a, b := recv(t, h.m[1].voice, "frame").Data, recv(t, h.m[1].voice, "frame").Data
	if bytes.Equal(a, speechFrame()) || bytes.Equal(b, speechFrame()) {
		t.Errorf("the call lost its shift mid-call: %x %x", a, b)
	}
}

// The data of a frame the caller owns is not changed.
func TestOutLevelDoesNotChangeTheCallersFrame(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	h.e.SetOutLevel(-12)
	h.rfHeader(10, 2, src)
	recv(t, h.m[1].hdrs, "SendHeader")
	d := speechFrame()
	for i := range 30 {
		h.sink.Voice(network.VoiceFrame{Call: 10, Seq: uint32(i), Codec: network.CodecAMBE, Data: d})
	}
	h.sync()
	if !bytes.Equal(d, speechFrame()) {
		t.Errorf("the caller's frame changed: %x", d)
	}
}

func TestClampOutLevel(t *testing.T) {
	for in, want := range map[float64]float64{0: 0, 0.2: 0, 0.3: 0.5, -0.2: 0, -20: -12, 20: 6, -11.8: -12, 5.74: 5.5, math.NaN(): 0, math.Inf(1): 0} {
		if got := ClampOutLevel(in); got != want || math.Signbit(got) && got == 0 {
			t.Errorf("ClampOutLevel(%v) = %v, want %v", in, got, want)
		}
	}
}
