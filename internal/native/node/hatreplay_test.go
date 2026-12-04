package node

import (
	"math"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// synthCall is a synthetic call: segs gives the gain index of each frame run
// (n frames of gain index g) and amp the decoded tone's amplitude of the run.
type synthSeg struct {
	n, gain int
	amp     float64
}

func synthIn(segs ...synthSeg) replayIn {
	in := replayIn{call: 7, mode: "dmr", powGap: HatDefaultGapDb}
	for _, s := range segs {
		for range s.n {
			in.frames = append(in.frames, [vocoder.AMBEBytes]byte(levelFrameBits(40, s.gain)))
			var f audio.Frame
			for i := range f {
				f[i] = int16(s.amp * math.Sin(2*math.Pi*440*float64(len(in.pcm)*audio.FrameSamples+i)/8000))
			}
			in.pcm = append(in.pcm, f)
		}
	}
	n := len(in.frames)
	in.noData, in.meterLost, in.ok = make([]bool, n), make([]bool, n), make([]bool, n)
	for i := range in.ok {
		in.ok[i] = true
	}
	return in
}

// liveGains drives the live decision code (m.level, m.levelStart) the way the
// RF endpoint does for a call that is not held, and returns the gain of every
// frame.
func liveGains(m *hatMeter, in replayIn) []float32 {
	var marks rf.LevelMarks
	var ramp rf.LevelRamp
	p := m.par
	if corr, ok := m.levelStart(rf.LevelStart{Slot: 1, Call: in.call, Mode: in.mode, SrcID: 1234567}); ok {
		ramp.Set(corr, false, p.RampFrames)
		ramp.Release()
	}
	out := make([]float32, len(in.frames))
	for i := range in.frames {
		if q, ask := marks.Add(in.frames[i][:]); ask {
			corr := m.level(rf.LevelRequest{Slot: 1, Call: in.call, Mode: in.mode, SrcID: 1234567, ActivePowDb: q.ActivePowDb, MedianDb: q.MedianDb, SpeechFrames: q.SpeechFrames, Early: q.Early})
			ramp.Set(corr, true, p.RampFrames)
		}
		out[i] = float32(ramp.Gain())
		ramp.Step()
	}
	return out
}

// The replay runs the live decision code: for calls that are not held (no
// decoded audio, or a remembered station) it gives the live gain frame by frame.
func TestReplayEqualsLive(t *testing.T) {
	for _, c := range []struct {
		name string
		in   replayIn
		mem  *float64
	}{
		{"loud", synthIn(synthSeg{300, 31, 8000}), nil},
		{"quiet", synthIn(synthSeg{300, 9, 300}), nil},
		{"quiet start then loud (refine at 3 s)", synthIn(synthSeg{60, 9, 300}, synthSeg{240, 31, 8000}), nil},
		{"loud start then quiet", synthIn(synthSeg{60, 31, 8000}, synthSeg{240, 9, 300}), nil},
		{"remembered station", synthIn(synthSeg{300, 31, 8000}), ptr(-20.0)},
		{"remembered quiet station, loud call", synthIn(synthSeg{300, 31, 8000}), ptr(-50.0)},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := levelerMeter(t)
			m.setMemory(true)
			in := c.in
			clear(in.ok) // nothing decoded: the live driver has no decoded audio either
			if c.mem != nil {
				m.mem.update(hatStationKey("dmr", "", 1234567), *c.mem)
				in.memEst, in.hasMem = *c.mem, true
			}
			want := liveGains(m, in)
			got, _, _ := replayCall(m.par, in)
			if len(got.GainDb) != len(want) {
				t.Fatalf("%d gains, want %d", len(got.GainDb), len(want))
			}
			moved := false
			for i := range want {
				if got.GainDb[i] != want[i] {
					t.Fatalf("frame %d: replay %v, live %v", i, got.GainDb[i], want[i])
				}
				moved = moved || want[i] != 0
			}
			if !moved {
				t.Error("the call was never leveled: the test proves nothing")
			}
			if got.Hold != "" {
				t.Errorf("hold %q for a call that is not held", got.Hold)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func replayDefault(in replayIn) ReplayResult {
	in.canDecode = true
	r, _, _ := replayCall(DefaultLevelParams(), in)
	return r
}

func TestReplayHoldDecidedByDecodedAudio(t *testing.T) {
	r := replayDefault(synthIn(synthSeg{300, 31, 8000}))
	if r.Hold != "decoded" || r.By != "decoded" || !r.Decided {
		t.Fatalf("hold %q by %q: %+v", r.Hold, r.By, r)
	}
	if want := DefaultLevelParams().holdSpeech().Milliseconds(); r.HeldMs < want-40 || r.HeldMs > want+400 {
		t.Errorf("held %d ms, want about %d", r.HeldMs, want)
	}
	if math.Abs(r.CorrectionDb-(r.TargetDb-r.EstimateDbov)) > 0.11 {
		t.Errorf("estimate %v correction %v target %v", r.EstimateDbov, r.CorrectionDb, r.TargetDb)
	}
	if r.CorrectionDb >= -3 || math.Abs(float64(r.GainDb[0])-r.CorrectionDb) > 0.06 {
		t.Errorf("the held call must start at its decided gain: gain0 %v correction %v", r.GainDb[0], r.CorrectionDb)
	}
	// Later marks are skipped after a hold's decision: no second decision at 50 frames.
	decoded := 0
	for _, d := range r.Decisions {
		if d.By == "decoded" && d.Frame == int(r.HeldMs/20) {
			decoded++
		}
		if !d.Early && d.SpeechFrames == rf.LevelSpeechFrames {
			t.Errorf("the 50 frame mark was asked after the hold's decision: %+v", d)
		}
	}
	if decoded != 1 {
		t.Errorf("decisions %+v", r.Decisions)
	}
}

func TestReplayHoldTimeoutAndFallback(t *testing.T) {
	// Timeout: the hold asks for more speech than the call has by the hold's end.
	p := DefaultLevelParams()
	p.HoldSpeechSec, p.HoldMaxSec = 3, 0.4
	in := synthIn(synthSeg{300, 31, 8000})
	in.canDecode = true
	r, _, _ := replayCall(p, in)
	if r.Hold != "timeout" || r.HeldMs != 400 {
		t.Errorf("hold %q for %d ms", r.Hold, r.HeldMs)
	}
	if r.By == "" || !r.Decided {
		t.Errorf("a timed out hold falls back to the estimate: %+v", r)
	}
	// Fallback: a frame did not decode.
	in = synthIn(synthSeg{300, 31, 8000})
	in.canDecode = true
	in.ok[2] = false
	if r, _, _ := replayCall(DefaultLevelParams(), in); r.Hold != "fallback" || r.HeldMs != 40 {
		t.Errorf("hold %q for %d ms", r.Hold, r.HeldMs)
	}
	// A call that ends before the hold decides.
	short := synthIn(synthSeg{5, 31, 8000})
	short.canDecode = true
	if r, _, _ := replayCall(DefaultLevelParams(), short); r.Hold != "ended" {
		t.Errorf("hold %q", r.Hold)
	}
	// No vocoder: not held at all.
	noDec := synthIn(synthSeg{300, 31, 8000})
	if r, _, _ := replayCall(DefaultLevelParams(), noDec); r.Hold != "" {
		t.Errorf("hold %q without a vocoder", r.Hold)
	}
	// The hold off (0 s) is the same.
	p = DefaultLevelParams()
	p.HoldMaxSec = 0
	in = synthIn(synthSeg{300, 31, 8000})
	in.canDecode = true
	if r, _, _ := replayCall(p, in); r.Hold != "" {
		t.Errorf("hold %q with the hold off", r.Hold)
	}
}

func TestReplayMemoryAndEarlyAndRefine(t *testing.T) {
	// A remembered station starts at its remembered correction, not held.
	in := synthIn(synthSeg{300, 31, 8000})
	in.canDecode, in.memEst, in.hasMem = true, -20, true
	r, _, _ := replayCall(DefaultLevelParams(), in)
	if r.Hold != "" || r.MemoryEstDbov == nil || *r.MemoryEstDbov != -20 || r.GainDb[0] > -10 {
		t.Errorf("memory: %+v gain0 %v", r, r.GainDb[0])
	}
	p := DefaultLevelParams()
	p.MemoryOn = false
	if r, _, _ := replayCall(p, in); r.MemoryEstDbov != nil || r.Hold == "" {
		t.Errorf("memory off: %+v", r)
	}
	// Refinement: a call that starts quiet and turns loud is cut at the 3 s mark.
	p = DefaultLevelParams()
	p.HoldMaxSec = 0 // decided at the marks, with decoded audio
	in = synthIn(synthSeg{60, 9, 300}, synthSeg{240, 31, 8000})
	in.canDecode = true
	r, _, _ = replayCall(p, in)
	last := r.Decisions[len(r.Decisions)-1]
	if len(r.Decisions) < 2 || last.SpeechFrames < rf.LevelSettleFrames || last.CorrectionDb >= -3 || !r.Refined {
		t.Errorf("decisions %+v refined %v", r.Decisions, r.Refined)
	}
	// Early off drops the early decision.
	pe := DefaultLevelParams()
	pe.HoldMaxSec = 0
	loud := synthIn(synthSeg{300, 31, 8000})
	on, _, _ := replayCall(pe, loud)
	pe.EarlyOn = false
	off, _, _ := replayCall(pe, loud)
	if len(on.Decisions) <= len(off.Decisions) || off.Early {
		t.Errorf("early on %d decisions, off %d (early %v)", len(on.Decisions), len(off.Decisions), off.Early)
	}
}

func TestReplayRamp(t *testing.T) {
	p := DefaultLevelParams()
	p.HoldMaxSec = 0
	in := synthIn(synthSeg{60, 9, 300}, synthSeg{240, 31, 8000})
	in.canDecode = true
	r, _, _ := replayCall(p, in)
	steps := 0
	for i := 1; i < len(r.GainDb); i++ {
		d := math.Abs(float64(r.GainDb[i] - r.GainDb[i-1]))
		if d > 0 {
			steps++
		}
		if d > 24.0/float64(p.RampFrames)+1e-3 {
			t.Fatalf("frame %d jumps %.2f dB with a ramp of %d frames", i, d, p.RampFrames)
		}
	}
	if steps < p.RampFrames/2 {
		t.Errorf("only %d moving frames", steps)
	}
	p.RampFrames = 0
	r0, _, _ := replayCall(p, in)
	big := 0.0
	for i := 1; i < len(r0.GainDb); i++ {
		big = max(big, math.Abs(float64(r0.GainDb[i]-r0.GainDb[i-1])))
	}
	if big < 3 {
		t.Errorf("no ramp should jump at once, largest step %v", big)
	}
}

func TestLevelCurve(t *testing.T) {
	in := synthIn(synthSeg{100, 31, 8000})
	gain := make([]float32, 100)
	for i := range gain {
		gain[i] = -10
	}
	c := levelCurve(in.pcm, in.ok, gain)
	if len(c) != 4 {
		t.Fatalf("%d points for 2 s, want 4: %+v", len(c), c)
	}
	for _, pt := range c {
		if pt.BeforeDb == nil || pt.AfterDb == nil || math.Abs(*pt.BeforeDb-*pt.AfterDb-10) > 1 {
			t.Errorf("point %+v", pt)
		}
	}
}
