package rf

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// fakeHold is a LevelHold whose answers the test sets.
type fakeHold struct {
	mu    sync.Mutex
	begin bool
	poll  HoldPoll
	began []LevelStart
	polls int
	done  []time.Duration
}

func (f *fakeHold) set(p HoldPoll) { f.mu.Lock(); f.poll = p; f.mu.Unlock() }

func (f *fakeHold) hold() *LevelHold {
	return &LevelHold{
		Begin: func(l LevelStart) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.began = append(f.began, l)
			return f.begin
		},
		Poll: func(int, uint64) HoldPoll { f.mu.Lock(); defer f.mu.Unlock(); f.polls++; return f.poll },
		Done: func(_ int, _ uint64, d time.Duration) { f.mu.Lock(); f.done = append(f.done, d); f.mu.Unlock() },
	}
}

func (f *fakeHold) doneN() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.done) }

// holdRig is a harness with a BM network call on slot 2 that the hold wants.
func holdRig(t *testing.T, cfg Config, leveler func(LevelRequest) float64) (*harness, *fakeHold) {
	t.Helper()
	h := start(t, 2, cfg)
	h.m[1].name = mode.BM
	f := &fakeHold{begin: true}
	h.e.SetNetTap(func(NetTapEvent) {})
	if leveler == nil {
		leveler = func(LevelRequest) float64 { return 0 }
	}
	h.e.SetLeveler(leveler)
	h.e.SetLevelHold(f.hold())
	return h, f
}

func (h *harness) holdFrames(call uint64, from, n int, data []byte) {
	for i := from; i < from+n; i++ {
		h.m[1].recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: call,
			Frame: network.VoiceFrame{Call: call, Seq: uint32(i), Codec: network.CodecAMBE, Data: data}}
	}
}

func (h *harness) holdHeader(call uint64) {
	h.m[1].header(call, src)
}

// writes reads n frames the radio was given.
func (h *harness) gotWrites(n int) []network.VoiceFrame {
	h.t.Helper()
	out := make([]network.VoiceFrame, n)
	for i := range out {
		out[i] = recv(h.t, h.r.writes, "WriteVoice")
	}
	return out
}

// A new station's call stays off the air, however many frames arrive, until
// the decision is ready; then the radio is keyed and every held frame goes
// out, from the first, at that correction. The early and first questions are
// not asked of a call that was decided.
func TestHoldKeysOnDecisionWithAllFramesAtTheCorrection(t *testing.T) {
	var asked []LevelRequest
	h, f := holdRig(t, Config{}, func(r LevelRequest) float64 { asked = append(asked, r); return 0 })
	h.holdHeader(70)
	h.holdFrames(70, 0, 20, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX before the decision")
	none(t, h.r.writes, "WriteVoice before the decision")
	if s := h.status(2); s.State != StatePending {
		t.Fatalf("state %v, want pending", s.State)
	}
	if len(f.began) != 1 || f.began[0].Call != 70 || f.began[0].SrcID != src {
		t.Fatalf("Begin %+v", f.began)
	}
	f.set(HoldPoll{Ready: true, Db: -9})
	h.clk.add(300 * time.Millisecond)
	h.holdFrames(70, 20, 1, fLoud)
	recv(t, h.r.starts, "StartTX")
	for i, w := range h.gotWrites(21) {
		if w.GainDb != -9 {
			t.Fatalf("frame %d: GainDb %v, want -9 from the first frame", i, w.GainDb)
		}
	}
	if f.doneN() != 1 || f.done[0] != 300*time.Millisecond {
		t.Errorf("Done %v, want one at 300ms", f.done)
	}
	// The rest of the call: no early or first question (it is decided), the
	// settle one still comes and moves the correction gradually.
	h.holdFrames(70, 21, LevelSkipFrames+LevelSettleFrames, fLoud)
	h.sync()
	if len(asked) != 1 || asked[0].SpeechFrames != LevelSettleFrames || asked[0].Early {
		t.Errorf("asked %+v, want only the settle mark", asked)
	}
	h.m[1].end(70)
	recv(t, h.r.ends, "EndTX")
}

// A decision that comes in housekeeping, with no frame arriving, keys the call.
func TestHoldDecisionPolledInHousekeeping(t *testing.T) {
	h, f := holdRig(t, Config{}, nil)
	h.holdHeader(71)
	h.holdFrames(71, 0, 6, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX")
	f.set(HoldPoll{Ready: true, Db: 4})
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(6) {
		if w.GainDb != 4 {
			t.Errorf("GainDb %v, want 4", w.GainDb)
		}
	}
}

// With no decision the call plays after LevelHoldMax from its first voice
// frame, at the gain index estimate's correction so far, frames or not.
func TestHoldTimeoutFallsBackToTheEstimate(t *testing.T) {
	h, f := holdRig(t, Config{}, func(r LevelRequest) float64 {
		if r.Early {
			return -6
		}
		return 0
	})
	h.holdHeader(72)
	// The gain index is read from 30 frames (the skipped ones and the early
	// mark): the early answer is -6 and applies to the held frames too.
	h.holdFrames(72, 0, LevelSkipFrames+LevelEarlyFrames, fLoud)
	h.sync()
	h.clk.add(DefaultLevelHoldMax - time.Millisecond)
	h.tick()
	none(t, h.r.starts, "StartTX before the limit")
	h.clk.add(time.Millisecond)
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for i, w := range h.gotWrites(LevelSkipFrames + LevelEarlyFrames) {
		if w.GainDb != -6 {
			t.Fatalf("frame %d: GainDb %v, want the estimate's -6", i, w.GainDb)
		}
	}
	if f.doneN() != 1 || f.done[0] != DefaultLevelHoldMax {
		t.Errorf("Done %v", f.done)
	}
	// The call carries on as any other: a later frame goes straight out.
	h.holdFrames(72, 30, 1, fLoud)
	if w := recv(t, h.r.writes, "WriteVoice"); w.GainDb != -6 {
		t.Errorf("GainDb %v", w.GainDb)
	}
}

// A call the estimate has no answer for yet plays at 0 on the timeout.
func TestHoldTimeoutWithoutEstimatePlaysUncorrected(t *testing.T) {
	h, _ := holdRig(t, Config{LevelHoldMax: 400 * time.Millisecond}, nil)
	h.holdHeader(73)
	h.holdFrames(73, 0, 5, fLoud)
	h.sync()
	h.clk.add(400 * time.Millisecond)
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(5) {
		if w.GainDb != 0 {
			t.Errorf("GainDb %v, want 0", w.GainDb)
		}
	}
}

// The timeout counts from the first voice frame, not from the header.
func TestHoldTimeoutCountsFromFirstVoiceFrame(t *testing.T) {
	h, _ := holdRig(t, Config{}, nil)
	h.holdHeader(74)
	h.sync()
	h.clk.add(500 * time.Millisecond)
	h.holdFrames(74, 0, 4, fLoud)
	h.sync()
	h.clk.add(DefaultLevelHoldMax - 100*time.Millisecond)
	h.tick()
	none(t, h.r.starts, "StartTX")
	h.clk.add(100 * time.Millisecond)
	h.tick()
	recv(t, h.r.starts, "StartTX")
}

// A decision that will not come (the decoder failed or fell behind) plays the
// call at once, on the estimate.
func TestHoldFallbackPlaysAtOnce(t *testing.T) {
	h, f := holdRig(t, Config{}, nil)
	h.holdHeader(75)
	h.holdFrames(75, 0, 2, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX")
	f.set(HoldPoll{Fallback: true})
	h.holdFrames(75, 2, 1, fLoud)
	recv(t, h.r.starts, "StartTX")
	h.gotWrites(3)
	if f.doneN() != 1 {
		t.Errorf("Done %d times", f.doneN())
	}
}

// A call that ends during the hold is decided with what there is and played,
// even when it is shorter than the prebuffer, and then ends normally.
func TestHoldEndDuringHoldFlushes(t *testing.T) {
	for _, c := range []struct {
		name   string
		poll   HoldPoll
		frames int
		want   float64
	}{
		{"nothing decided", HoldPoll{}, 2, 0},
		{"decision just made", HoldPoll{Ready: true, Db: -7}, 10, -7},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, f := holdRig(t, Config{}, nil)
			h.holdHeader(76)
			h.holdFrames(76, 0, c.frames, fLoud)
			h.sync()
			f.set(c.poll)
			h.m[1].end(76)
			h.sync()
			recv(t, h.r.starts, "StartTX")
			for _, w := range h.gotWrites(c.frames) {
				if w.GainDb != c.want {
					t.Errorf("GainDb %v, want %v", w.GainDb, c.want)
				}
			}
			recv(t, h.r.ends, "EndTX")
			if s := h.status(2); s.State != StateHang {
				t.Errorf("state %v, want hang", s.State)
			}
			if f.doneN() != 1 {
				t.Errorf("Done %d times", f.doneN())
			}
		})
	}
}

// A call that stalls during the hold is flushed and ended on the air as any
// stalled call, counting the stall from the last received frame, and it
// resumes when its voice does, at the correction it had.
func TestHoldStallDuringHoldFlushesAndResumes(t *testing.T) {
	h, f := holdRig(t, Config{LevelHoldMax: 10 * time.Second}, nil)
	h.holdHeader(77)
	h.holdFrames(77, 0, 4, fLoud)
	h.sync()
	h.clk.add(DefaultNetFrameTimeout)
	h.tick()
	none(t, h.r.starts, "StartTX (the stall is not due yet)")
	h.clk.add(time.Millisecond)
	f.set(HoldPoll{Ready: true, Db: -5})
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(4) {
		if w.GainDb != -5 {
			t.Errorf("GainDb %v, want -5", w.GainDb)
		}
	}
	recv(t, h.r.ends, "EndTX")
	if s := h.status(2); s.State != StateHang || s.Stalls != 1 {
		t.Fatalf("status %+v", s)
	}
	if f.doneN() != 1 {
		t.Errorf("Done %d times", f.doneN())
	}
	// Its voice resumes: back on the air, not held again, at -5.
	f.set(HoldPoll{})
	h.holdFrames(77, 4, DefaultPrebuffer, fLoud)
	recv(t, h.r.starts, "StartTX after the resume")
	for _, w := range h.gotWrites(DefaultPrebuffer) {
		if w.GainDb != -5 {
			t.Errorf("resumed GainDb %v, want -5", w.GainDb)
		}
	}
	if len(f.began) != 1 {
		t.Errorf("Begin asked %d times", len(f.began))
	}
}

// A station the memory knows is not held, and neither is a Bridge call, an
// echo, nor a call when the hold declines.
func TestHoldSkipsKnownStationsBridgeAndDeclined(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		h, f := holdRig(t, Config{}, nil)
		h.e.SetLevelStart(func(LevelStart) (float64, bool) { return -8, true })
		h.holdHeader(80)
		h.holdFrames(80, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		for _, w := range h.gotWrites(DefaultPrebuffer) {
			if w.GainDb != -8 {
				t.Errorf("GainDb %v, want the remembered -8 from the first frame", w.GainDb)
			}
		}
		if len(f.began) != 0 {
			t.Errorf("Begin asked for a remembered station: %+v", f.began)
		}
	})
	t.Run("unknown level start still held", func(t *testing.T) {
		h, f := holdRig(t, Config{}, nil)
		h.e.SetLevelStart(func(LevelStart) (float64, bool) { return 0, false })
		h.holdHeader(81)
		h.holdFrames(81, 0, DefaultPrebuffer, fLoud)
		h.sync()
		none(t, h.r.starts, "StartTX")
		if len(f.began) != 1 {
			t.Errorf("Begin asked %d times", len(f.began))
		}
	})
	t.Run("bridge", func(t *testing.T) {
		h, f := holdRig(t, Config{}, nil)
		fm := h.m[1]
		fm.name = mode.AllStar
		if err := h.e.Link(2, bridgeMode{fm}); err != nil {
			t.Fatal(err)
		}
		recv(t, fm.frames, "SetFrames")
		h.holdHeader(82)
		h.holdFrames(82, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		h.gotWrites(DefaultPrebuffer)
		if len(f.began) != 0 {
			t.Errorf("Begin asked for a Bridge call: %+v", f.began)
		}
	})
	t.Run("declined", func(t *testing.T) {
		h, f := holdRig(t, Config{}, nil)
		f.begin = false
		h.holdHeader(83)
		h.holdFrames(83, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		h.gotWrites(DefaultPrebuffer)
		if f.polls != 0 {
			t.Errorf("polled %d times", f.polls)
		}
	})
	t.Run("echo", func(t *testing.T) {
		h, f := holdRig(t, Config{}, nil)
		h.rfHeader(10, 2, src)
		recv(t, h.m[1].hdrs, "SendHeader")
		h.sink.End(10)
		recv(t, h.m[1].ends, "EndFrames")
		h.clk.add(5 * time.Second)
		h.tick()
		h.holdHeader(84)
		h.holdFrames(84, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		h.gotWrites(DefaultPrebuffer)
		if len(f.began) != 0 {
			t.Errorf("Begin asked for the radio's own call: %+v", f.began)
		}
	})
}

// A held call and the RF hang: the call waits for both.
func TestHoldAndRFHangBothWait(t *testing.T) {
	h, f := holdRig(t, Config{}, nil)
	h.rfHeader(10, 2, src+9)
	recv(t, h.m[1].hdrs, "SendHeader")
	h.sink.End(10)
	recv(t, h.m[1].ends, "EndFrames")
	h.sync()
	h.m[1].header(90, src)
	h.holdFrames(90, 0, 5, fLoud)
	f.set(HoldPoll{Ready: true, Db: -3})
	h.holdFrames(90, 5, 1, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX during the RF hang")
	h.clk.add(DefaultHang)
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(6) {
		if w.GainDb != -3 {
			t.Errorf("GainDb %v", w.GainDb)
		}
	}
}

// A change of the correction while the call is on the air takes
// LevelRampFrames frames, in equal steps, from where the gain is; a new
// change during a ramp turns it around from there.
func TestRampIsGradual(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.BM
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLevelStart(func(LevelStart) (float64, bool) { return 0, true })
	answers := map[int]float64{LevelSpeechFrames: -10, LevelSettleFrames: 0}
	h.e.SetLeveler(func(r LevelRequest) float64 {
		if r.Early {
			return 0
		}
		return answers[r.SpeechFrames]
	})
	first := LevelSkipFrames + LevelSpeechFrames - 1
	gains := h.netLevelCall(95, 91, first+LevelRampFrames+10)
	for i := range first {
		if gains[i] != 0 {
			t.Fatalf("frame %d: GainDb %v before the change", i, gains[i])
		}
	}
	for k := 1; k <= LevelRampFrames; k++ {
		want := -10 * float64(k) / LevelRampFrames
		if g := gains[first+k-1]; math.Abs(g-want) > 1e-9 {
			t.Errorf("ramp step %d: GainDb %v, want %v", k, g, want)
		}
	}
	for _, g := range gains[first+LevelRampFrames:] {
		if g != -10 {
			t.Errorf("after the ramp GainDb %v, want exactly -10", g)
		}
	}
	// The change arrives at 0.5 s, so the frames in between move one step each.
	for i := 1; i < LevelRampFrames; i++ {
		if d := gains[first+i] - gains[first+i-1]; math.Abs(d+10.0/LevelRampFrames) > 1e-9 {
			t.Errorf("step %d is %v dB", i, d)
		}
	}
}
