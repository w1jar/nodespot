package rf

import (
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// The applied correction moves toward the wanted one by FollowRateDb a frame,
// and reaches it exactly.
func TestFollowerMovesAtTheRateLimit(t *testing.T) {
	f := NewFollower(DefaultFollowParams(-38, -76.5))
	f.Want(-6)
	prev := 0.0
	for i := 0; i < 100; i++ {
		g := f.Frame(math.NaN(), false)
		if step := prev - g; i < 49 && !near(step, FollowRateDb, 1e-9) {
			t.Fatalf("frame %d: step %v, want %v", i, step, FollowRateDb)
		}
		prev = g
	}
	if prev != -6 {
		t.Errorf("settled at %v, want -6", prev)
	}
	// The wanted value is clamped like the correction.
	f.Want(-99)
	if f.Desired() != FollowMinDb {
		t.Errorf("desired %v, want %v", f.Desired(), FollowMinDb)
	}
	f.Want(99)
	if f.Desired() != FollowMaxDb {
		t.Errorf("desired %v, want %v", f.Desired(), FollowMaxDb)
	}
}

// settled returns a follower that has seen n speech frames at level lv.
func settled(n int, lv float64) *Follower {
	f := NewFollower(DefaultFollowParams(-38, -38-lv))
	for i := 0; i < n; i++ {
		f.Frame(lv, true)
	}
	return f
}

// A frame louder than the running level by more than the threshold is cut
// within that frame, to the threshold, and the cut releases to 0 over
// LimitReleaseFrames.
func TestLimiterAttacksAtOnceAndReleases(t *testing.T) {
	f := settled(50, 60)
	if g := f.Frame(60, true); g != 0 {
		t.Fatalf("steady frame cut: %v", g)
	}
	// 10 dB over: 4 dB over the 6 dB threshold.
	if g := f.Frame(70, true); !near(g, -4, 1e-9) {
		t.Fatalf("loud frame GainDb %v, want -4 (cut to the threshold in the same frame)", g)
	}
	// A frame within the threshold is not cut but the release is under way.
	var last float64
	n := 0
	for ; n < 40; n++ {
		last = f.Frame(60, true)
		if last == 0 {
			break
		}
		if last > 0 || last < -4 {
			t.Fatalf("release frame %d: %v", n, last)
		}
	}
	if n+1 != LimitReleaseFrames {
		t.Errorf("released after %d frames, want %d", n+1, LimitReleaseFrames)
	}
	if st := f.Stats(); st.LimitMaxDb != 4 || st.LimitedFrames < 2 {
		t.Errorf("stats %+v", st)
	}
}

// The most the limiter cuts is LimitMaxCutDb, and a louder frame still gets it.
func TestLimiterMaxCut(t *testing.T) {
	f := settled(50, 40)
	if g := f.Frame(100, true); !near(g, -LimitMaxCutDb, 1e-9) {
		t.Errorf("GainDb %v, want -%v", g, LimitMaxCutDb)
	}
}

// The limiter is relative: the same level that is loud for a quiet call is
// normal for a loud one, so estimator bias cancels.
func TestLimiterIsRelativeToTheRunningLevel(t *testing.T) {
	for _, base := range []float64{30, 55, 80} {
		f := settled(50, base)
		if g := f.Frame(base+5, true); g != 0 {
			t.Errorf("base %v: 5 dB over was cut: %v", base, g)
		}
		if g := f.Frame(base+14, true); g >= 0 {
			t.Errorf("base %v: 14 dB over was not cut: %v", base, g)
		}
	}
}

// One loud word does not lift the reference: the frames after it are judged by
// the level the call had.
func TestLimiterReferenceIgnoresLoudWord(t *testing.T) {
	f := settled(60, 50)
	for i := 0; i < 15; i++ {
		f.Frame(75, true)
	}
	if ref := f.Reference(); ref != 50 {
		t.Errorf("reference %v after a loud word on a call at 50", ref)
	}
}

// Before it has LimitRefMin speech frames the limiter compares with the level
// implied by the target, the gap and the correction; silence does not count.
func TestLimiterImpliedReference(t *testing.T) {
	p := DefaultFollowParams(-38, -76.5)
	f := NewFollower(p)
	f.Start(-10)
	if ref, want := f.Reference(), -38+10+76.5; !near(ref, want, 1e-9) {
		t.Errorf("implied reference %v, want %v", ref, want)
	}
	for i := 0; i < 20; i++ {
		f.Frame(math.NaN(), false)
	}
	if f.n != 0 {
		t.Errorf("silence counted: %d", f.n)
	}
	for i := 0; i < LimitRefMin-1; i++ {
		f.Frame(60, true)
	}
	if f.n != LimitRefMin-1 || !near(f.Reference(), 38.5+10, 1e-9) {
		t.Errorf("n %d reference %v before the minimum", f.n, f.Reference())
	}
	f.Frame(60, true)
	if !near(f.Reference(), 60, 1e-6) {
		t.Errorf("reference %v after the minimum, want 60", f.Reference())
	}
}

// The frame's GainDb is clamped; the extra cut does not take it past the
// lowest correction.
func TestFollowerClamp(t *testing.T) {
	f := NewFollower(DefaultFollowParams(-38, -76.5))
	f.Start(-20)
	for i := 0; i < 20; i++ {
		f.Frame(40, true)
	}
	if g := f.Frame(100, true); g != FollowMinDb {
		t.Errorf("GainDb %v, want the clamp %v", g, FollowMinDb)
	}
	f = NewFollower(DefaultFollowParams(-38, -76.5))
	f.Start(6)
	if g := f.Frame(math.NaN(), false); g != FollowMaxDb {
		t.Errorf("GainDb %v, want %v", g, FollowMaxDb)
	}
}

// Through the endpoint: the wanted correction the meter polls is applied at
// the rate limit from the call's start.
func TestFollowEndpointAppliesAtTheRate(t *testing.T) {
	h, f := followRig(t, mode.BM)
	f.known, f.knownD = true, 0
	f.set(FollowPoll{Have: true, Db: -6})
	gains := h.netLevelCall(100, 91, 80)
	prev, steps := 0.0, 0
	for i, g := range gains {
		if g > prev+1e-9 {
			t.Fatalf("frame %d rose to %v", i, g)
		}
		if d := prev - g; d > 1e-9 {
			if !near(d, FollowRateDb, 1e-9) && g != -6 {
				t.Fatalf("frame %d: step %v, want %v", i, d, FollowRateDb)
			}
			steps++
		}
		prev = g
	}
	if prev != -6 || steps < 49 || steps > 51 {
		t.Errorf("settled at %v after %d steps, want -6 after 50", prev, steps)
	}
}

// Through the endpoint: a louder frame is cut on its own frame, then
// released over LimitReleaseFrames; the others stay at the correction.
func TestFollowEndpointLimitsLoudFrame(t *testing.T) {
	h, f := followRig(t, mode.BM)
	f.limit, f.known, f.knownD, f.gap = true, true, 0, -38-47
	frames := append(rep(60, fMid), rep(6, fLoud)...)
	frames = append(frames, rep(40, fMid)...)
	gains := h.netLevelFrames(101, 91, frames)
	for i := 0; i < 60; i++ {
		if gains[i] < -1 {
			t.Fatalf("steady frame %d cut to %v", i, gains[i])
		}
	}
	lo := 0.0
	for _, g := range gains[60:66] {
		lo = min(lo, g)
	}
	if lo > -1 || lo < -18 {
		t.Errorf("loud word cut to %v, want a cut", lo)
	}
	if g := gains[len(gains)-1]; g != 0 {
		t.Errorf("last frame GainDb %v, want the cut released", g)
	}
	if st := f.stats[0]; st.LimitMaxDb <= 0 {
		t.Errorf("stats %+v", st)
	}
}

// The limiter works on the frames released from a hold, each by its own level,
// and the loud frame in the queue is cut when it is played.
func TestFollowLimiterOnHeldFrames(t *testing.T) {
	h, f := holdRig(t, Config{})
	f.limit, f.gap = true, -38-47
	h.holdHeader(110)
	h.holdFrames(110, 0, 30, fMid)
	h.holdFrames(110, 30, 6, fLoud)
	h.holdFrames(110, 36, 4, fMid)
	h.sync()
	none(t, h.r.starts, "StartTX before the decision")
	f.set(FollowPoll{Release: true, Have: true, Db: 0})
	h.clk.add(time.Second)
	h.tick()
	recv(t, h.r.starts, "StartTX")
	gains := h.gotWrites(40)
	for i := 0; i < 30; i++ {
		if gains[i].GainDb < -1 {
			t.Fatalf("frame %d cut to %v", i, gains[i].GainDb)
		}
	}
	lo := 0.0
	for _, w := range gains[30:36] {
		lo = min(lo, w.GainDb)
	}
	if lo > -1 {
		t.Errorf("the loud frames in the queue were not cut: %v", lo)
	}
}

// A Bridge call is never limited nor followed.
func TestFollowNotOnBridge(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = mode.AllStar
	if err := h.e.Link(2, bridgeMode{h.m[1]}); err != nil {
		t.Fatal(err)
	}
	recv(t, h.m[1].frames, "SetFrames")
	f := &fakeHold{limit: true, known: true, knownD: -9}
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetLevelFollow(f.hold())
	frames := append(rep(40, fMid), rep(6, fLoud)...)
	for i, g := range h.netLevelFrames(111, 91, frames) {
		if g != 0 {
			t.Fatalf("frame %d GainDb %v on a Bridge call", i, g)
		}
	}
	if len(f.began) != 0 {
		t.Errorf("Begin asked for a Bridge call")
	}
}

// Freeze stops the leveling: the gain stays where it was (the limiter's cut
// included), a later Want changes nothing, and a loud frame is not cut.
func TestFollowerFreeze(t *testing.T) {
	f := NewFollower(DefaultFollowParams(-38, -76.5))
	f.Start(-6)
	var g float64
	for range 20 {
		g = f.Frame(30, true)
	}
	f.Want(3)
	f.Freeze()
	for i := range 50 {
		lv := 30.0
		if i == 10 {
			lv = 60 // a loud word the limiter would cut
		}
		if got := f.Frame(lv, true); got != g {
			t.Fatalf("frame %d: gain %v, want the frozen %v", i, got, g)
		}
	}
	f.Want(-20)
	if got := f.Frame(30, true); got != g {
		t.Errorf("after Want: %v, want %v", got, g)
	}
}
