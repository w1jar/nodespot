package rf

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// fakeHold is a LevelFollow whose answers the test sets.
type fakeHold struct {
	mu     sync.Mutex
	off    bool    // Begin declines (the call is not followed)
	begin  bool    // Begin holds the call
	known  bool    // Begin knows the station: no hold, starts at knownDb
	knownD float64 // the remembered correction
	limit  bool    // the limiter is on (off by default: the test frames are all loud)
	gap    float64 // the follower's gap, 0 for the default
	poll   FollowPoll
	last   FollowPoll // the answer to the poll of a hold that is ending without a Release
	began  []LevelStart
	polls  int
	done   []time.Duration // Held of each Done
	stats  []FollowStats
}

func (f *fakeHold) set(p FollowPoll) { f.mu.Lock(); f.poll = p; f.mu.Unlock() }

func (f *fakeHold) hold() *LevelFollow {
	return &LevelFollow{
		Begin: func(l LevelStart) FollowBegin {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.began = append(f.began, l)
			p := DefaultFollowParams(-38, -76.5)
			if f.gap != 0 {
				p.GapDb = f.gap
			}
			if !f.limit {
				p.ThreshDb = 1000
			}
			return FollowBegin{Follow: !f.off, Known: f.known, Db: f.knownD, Hold: f.begin, Params: p}
		},
		Poll: func(_ int, _ uint64, last bool) FollowPoll {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.polls++
			if last && !f.poll.Release {
				return f.last
			}
			return f.poll
		},
		Done: func(_ int, _ uint64, d FollowDone) {
			f.mu.Lock()
			f.done = append(f.done, d.Held)
			f.stats = append(f.stats, d.Stats)
			f.mu.Unlock()
		},
	}
}

func (f *fakeHold) doneN() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.done) }

// holdRig is a harness with a BM network call on slot 2 that the hold wants.
func holdRig(t *testing.T, cfg Config) (*harness, *fakeHold) {
	t.Helper()
	h := start(t, 2, cfg)
	h.m[1].name = mode.BM
	f := &fakeHold{begin: true}
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLevelFollow(f.hold())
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
// out, from the first, at that correction.
func TestHoldKeysOnDecisionWithAllFramesAtTheCorrection(t *testing.T) {
	h, f := holdRig(t, Config{})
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
	f.set(FollowPoll{Release: true, Have: true, Db: -9})
	h.clk.add(300 * time.Millisecond)
	h.holdFrames(70, 20, 1, fLoud)
	recv(t, h.r.starts, "StartTX")
	for i, w := range h.gotWrites(21) {
		if w.GainDb != -9 {
			t.Fatalf("frame %d: GainDb %v, want -9 from the first frame", i, w.GainDb)
		}
	}
	if f.doneN() != 0 {
		t.Errorf("Done before the call ended: %v", f.done)
	}
	// The call carries on at that correction: the follower holds it while the
	// meter keeps asking for it.
	h.holdFrames(70, 21, 30, fLoud)
	for _, w := range h.gotWrites(30) {
		if math.Abs(w.GainDb+9) > 3 {
			t.Fatalf("GainDb %v after the release", w.GainDb)
		}
	}
	h.m[1].end(70)
	recv(t, h.r.ends, "EndTX")
	if f.doneN() != 1 || f.done[0] != 300*time.Millisecond {
		t.Errorf("Done %v, want one at 300ms", f.done)
	}
}

// A decision that comes in housekeeping, with no frame arriving, keys the call.
func TestHoldDecisionPolledInHousekeeping(t *testing.T) {
	h, f := holdRig(t, Config{})
	h.holdHeader(71)
	h.holdFrames(71, 0, 6, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX")
	f.set(FollowPoll{Release: true, Have: true, Db: 4})
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(6) {
		if w.GainDb != 4 {
			t.Errorf("GainDb %v, want 4", w.GainDb)
		}
	}
}

// With no decision the call plays after LevelHoldMax from its first speech
// frame, at the best correction the meter has then (the gain index estimate's
// if the decoded one is not ready), frames or not.
func TestHoldTimeoutFallsBackToTheEstimate(t *testing.T) {
	h, f := holdRig(t, Config{})
	f.last = FollowPoll{Have: true, Db: -6, Estimate: true}
	h.holdHeader(72)
	h.holdFrames(72, 0, 30, fLoud)
	h.sync()
	h.clk.add(DefaultLevelHoldMax - time.Millisecond)
	h.tick()
	none(t, h.r.starts, "StartTX before the limit")
	h.clk.add(time.Millisecond)
	h.tick()
	recv(t, h.r.starts, "StartTX")
	for i, w := range h.gotWrites(30) {
		if w.GainDb != -6 {
			t.Fatalf("frame %d: GainDb %v, want the estimate's -6", i, w.GainDb)
		}
	}
	if f.doneN() != 0 {
		t.Errorf("Done before the call ended: %v", f.done)
	}
	// The call carries on as any other: a later frame goes straight out.
	h.holdFrames(72, 30, 1, fLoud)
	if w := recv(t, h.r.writes, "WriteVoice"); w.GainDb != -6 {
		t.Errorf("GainDb %v", w.GainDb)
	}
	h.m[1].end(72)
	h.sync()
	if f.doneN() != 1 || f.done[0] != DefaultLevelHoldMax {
		t.Errorf("Done %v, want one at %v", f.done, DefaultLevelHoldMax)
	}
}

// A call the estimate has no answer for yet plays at 0 on the timeout.
func TestHoldTimeoutWithoutEstimatePlaysUncorrected(t *testing.T) {
	h, _ := holdRig(t, Config{LevelHoldMax: 400 * time.Millisecond})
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
	h, _ := holdRig(t, Config{})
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
// call at once, on the estimate the meter gives.
func TestHoldFallbackPlaysAtOnce(t *testing.T) {
	h, f := holdRig(t, Config{})
	h.holdHeader(75)
	h.holdFrames(75, 0, 2, fLoud)
	h.sync()
	none(t, h.r.starts, "StartTX")
	f.set(FollowPoll{Release: true, Estimate: true, Have: true, Db: -2})
	h.holdFrames(75, 2, 1, fLoud)
	recv(t, h.r.starts, "StartTX")
	for _, w := range h.gotWrites(3) {
		if w.GainDb != -2 {
			t.Errorf("GainDb %v, want the estimate's -2", w.GainDb)
		}
	}
}

// A call that ends during the hold is decided with what there is and played,
// even when it is shorter than the prebuffer, and then ends normally.
func TestHoldEndDuringHoldFlushes(t *testing.T) {
	for _, c := range []struct {
		name   string
		poll   FollowPoll
		frames int
		want   float64
	}{
		{"nothing decided", FollowPoll{}, 2, 0},
		{"decision just made", FollowPoll{Release: true, Have: true, Db: -7}, 10, -7},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, f := holdRig(t, Config{})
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
			if st := f.stats[0]; st.SpeechFrames == 0 || st.AvgDb != c.want {
				t.Errorf("stats %+v, want %d speech frames at %v", st, c.frames, c.want)
			}
		})
	}
}

// A call that stalls during the hold is flushed and ended on the air as any
// stalled call, counting the stall from the last received frame, and it
// resumes when its voice does, at the correction it had.
func TestHoldStallDuringHoldFlushesAndResumes(t *testing.T) {
	h, f := holdRig(t, Config{LevelHoldMax: 10 * time.Second})
	h.holdHeader(77)
	h.holdFrames(77, 0, 4, fLoud)
	h.sync()
	h.clk.add(DefaultNetFrameTimeout)
	h.tick()
	none(t, h.r.starts, "StartTX (the stall is not due yet)")
	h.clk.add(time.Millisecond)
	f.set(FollowPoll{Release: true, Have: true, Db: -5})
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
	f.set(FollowPoll{})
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
		h, f := holdRig(t, Config{})
		f.known, f.knownD = true, -8
		h.holdHeader(80)
		h.holdFrames(80, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		for _, w := range h.gotWrites(DefaultPrebuffer) {
			if w.GainDb != -8 {
				t.Errorf("GainDb %v, want the remembered -8 from the first frame", w.GainDb)
			}
		}
		if len(f.began) != 1 {
			t.Errorf("Begin asked %d times", len(f.began))
		}
	})
	t.Run("unknown station held", func(t *testing.T) {
		h, f := holdRig(t, Config{})
		h.holdHeader(81)
		h.holdFrames(81, 0, DefaultPrebuffer, fLoud)
		h.sync()
		none(t, h.r.starts, "StartTX")
		if len(f.began) != 1 {
			t.Errorf("Begin asked %d times", len(f.began))
		}
	})
	t.Run("bridge", func(t *testing.T) {
		h, f := holdRig(t, Config{})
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
		h, f := holdRig(t, Config{})
		f.off = true
		h.holdHeader(83)
		h.holdFrames(83, 0, DefaultPrebuffer, fLoud)
		recv(t, h.r.starts, "StartTX")
		h.gotWrites(DefaultPrebuffer)
		if f.polls != 0 {
			t.Errorf("polled %d times", f.polls)
		}
	})
	t.Run("echo", func(t *testing.T) {
		h, f := holdRig(t, Config{})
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
	h, f := holdRig(t, Config{})
	h.rfHeader(10, 2, src+9)
	recv(t, h.m[1].hdrs, "SendHeader")
	h.sink.End(10)
	recv(t, h.m[1].ends, "EndFrames")
	h.sync()
	h.m[1].header(90, src)
	h.holdFrames(90, 0, 5, fLoud)
	f.set(FollowPoll{Release: true, Have: true, Db: -3})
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
