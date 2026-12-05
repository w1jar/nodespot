package node

import (
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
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

// silenceSeg is n frames of silence: AMBE silence frames (gain -1 marks them),
// decoded to nothing.
func silenceSeg(n int) synthSeg { return synthSeg{n, -1, 0} }

func synthIn(segs ...synthSeg) replayIn {
	in := replayIn{call: 7, mode: "dmr", powGap: HatDefaultGapDb}
	for _, s := range segs {
		for range s.n {
			b0, gain := 40, s.gain
			if gain < 0 {
				b0, gain = 124, 31
			}
			in.frames = append(in.frames, [vocoder.AMBEBytes]byte(levelFrameBits(b0, gain)))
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

// levelFrameBits builds a frame with pitch index b0 and gain index b2.
func levelFrameBits(b0, b2 int) dmr.AMBE {
	var f dmr.AMBE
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

// followMeter is a meter with the leveler and the memory on.
func followMeter(t *testing.T) *hatMeter {
	t.Helper()
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.meter.setLeveler(true)
	r.meter.setMemory(true)
	return r.meter
}

// liveGains runs the live pieces (followBegin, followPoll and publish of the
// meter, rf.Follower, levelTrack) the way the RF endpoint and the meter's
// worker do for one call, and returns the gain of every frame and how the hold
// ended. The decoder is one frame behind the endpoint when it polls a call
// that is not held, and a held call is looked at after the frame is decoded.
func liveGains(m *hatMeter, in replayIn) ([]float32, string) {
	const slot = 1
	m.noVoc.Store(!in.canDecode)
	b := m.followBegin(rf.LevelStart{Slot: slot, Call: in.call, Mode: in.mode, SrcID: 1234567})
	fol := rf.NewFollower(b.Params)
	if b.Known {
		fol.Start(b.Db)
	}
	held := b.Hold
	c := &hatCall{call: in.call, slot: slot, trk: newLevelTrack(m.par), acc: audio.NewRxAccum()}
	var egm dmr.GainMeter
	out := make([]float32, len(in.frames))
	type qf struct {
		lv     float64
		speech bool
	}
	q := make([]qf, len(in.frames))
	why, holdAt, spoke := "", -1, false
	write := func(j int) { out[j] = float32(fol.Frame(q[j].lv, q[j].speech)) }
	want := func(p rf.FollowPoll) {
		if p.Stop {
			fol.Freeze()
		} else if p.Have {
			fol.Want(p.Db)
		}
	}
	end := func(i int, release bool, w string) {
		if !release {
			want(m.followPoll(slot, in.call, true))
		}
		held, why = false, w
		from := i + 1
		if holdAt >= 0 {
			from = holdAt
		}
		fol.Jump()
		for j := from; j <= i; j++ {
			write(j)
		}
	}
	for i := range in.frames {
		egm.Add(dmr.AMBE(in.frames[i]))
		lv, voice := egm.LastLevel()
		q[i] = qf{lv, voice && lv > dmr.SpeechFloorDb}
		if !held {
			want(m.followPoll(slot, in.call, false))
		} else if holdAt < 0 && q[i].speech {
			holdAt = i
		}
		// The worker decodes the frame and publishes.
		c.frames++
		c.gm.Add(dmr.AMBE(in.frames[i]))
		if in.ok[i] {
			f := in.pcm[i]
			c.trk.add(&f)
		} else {
			c.fail++
			c.trk.add(nil)
		}
		m.publish(c, time.Time{}, in.ok[i])
		// The endpoint's speech gate drops the leading silence.
		if !spoke && !q[i].speech {
			continue
		}
		spoke = true
		if held && holdAt >= 0 {
			p := m.followPoll(slot, in.call, false)
			want(p)
			switch {
			case p.Release && p.Stop:
				end(i, true, "failed")
			case p.Release:
				end(i, true, "decoded")
			}
			continue
		}
		write(i)
	}
	if held {
		if holdAt >= 0 {
			p := m.followPoll(slot, in.call, false)
			want(p)
			end(len(in.frames)-1, p.Release, "ended")
		} else {
			why = "ended"
		}
	}
	return out, why
}

// replayCase is a synthetic call the replay and the live code both run.
type replayCase struct {
	name  string
	in    replayIn
	mem   *float64 // a remembered station's level
	noDec bool     // no frame decodes (the vocoder fails)
	hold  string
	start string
	// unleveled: the call keeps 0 dB all through (nothing changes its gain).
	unleveled bool
	limit     bool // the limiter cuts
	settle    bool // the level is near the target at the end
}

// The replay runs the live code: its per-frame gain is the one the endpoint
// and the meter give for the same call, frame by frame.
func TestReplayEqualsLive(t *testing.T) {
	word := func(first, rest synthSeg) replayIn { return synthIn(first, rest) }
	for _, c := range []replayCase{
		{name: "steady", in: synthIn(synthSeg{300, 31, 8000}), hold: "decoded", start: StartHeld, settle: true},
		{name: "quiet", in: synthIn(synthSeg{300, 12, 300}), hold: "decoded", start: StartHeld},
		{name: "loud first word", in: word(synthSeg{8, 31, 20000}, synthSeg{292, 22, 2000}), hold: "decoded", start: StartHeld, limit: true, settle: true},
		{name: "getting louder", in: synthIn(synthSeg{150, 20, 1500}, synthSeg{150, 31, 8000}), hold: "decoded", start: StartHeld},
		{name: "getting quieter", in: synthIn(synthSeg{150, 31, 8000}, synthSeg{150, 20, 1500}), hold: "decoded", start: StartHeld},
		{name: "remembered station", in: synthIn(synthSeg{300, 31, 8000}), mem: ptr(-20.0), start: StartMemory},
		{name: "held new station, leading silence", in: synthIn(silenceSeg(75), synthSeg{300, 31, 8000}), hold: "decoded", start: StartHeld},
		{name: "vocoder fails, new station", in: synthIn(synthSeg{300, 31, 8000}), noDec: true, hold: "failed", start: StartNone, unleveled: true},
		{name: "vocoder fails, remembered station", in: synthIn(synthSeg{300, 31, 8000}), noDec: true, mem: ptr(-20.0), start: StartMemory},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := followMeter(t)
			in := c.in
			in.canDecode = true
			if c.noDec {
				clear(in.ok) // every frame fails to decode
			}
			if c.mem != nil {
				m.mem.update(hatStationKey("dmr", "", 1234567), *c.mem)
				in.memLevel, in.hasMem = *c.mem, true
			}
			want, why := liveGains(m, in)
			got, _ := replayCall(m.par, in)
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
			if moved == c.unleveled {
				t.Errorf("moved %v, want %v: the test proves nothing", moved, !c.unleveled)
			}
			if got.Hold != why || got.Hold != c.hold || got.Start != c.start || got.Failed != c.noDec {
				t.Errorf("replay hold %q start %q failed %v; live hold %q; want %q %q failed %v", got.Hold, got.Start, got.Failed, why, c.hold, c.start, c.noDec)
			}
			m.mu.Lock()
			f := m.fol[1]
			m.mu.Unlock()
			if f == nil || f.start != got.Start || f.failed != got.Failed {
				t.Errorf("live start/failed %+v, replay %q %v", f, got.Start, got.Failed)
			}
			if c.noDec {
				// Whatever the start, the gain never moves after it.
				for i := range got.GainDb {
					if got.GainDb[i] != got.GainDb[0] && got.GainDb[i] != 0 {
						t.Fatalf("frame %d: gain %v moved from %v after the decode failed", i, got.GainDb[i], got.GainDb[0])
					}
				}
			}
			if c.limit && got.LimitedMs == 0 {
				t.Errorf("the limiter did not catch the loud word: %+v", got)
			}
			if c.settle {
				// The rest of the call is near the target: no over-cut after the word.
				const rest = 100 // past the hold and the follower's first seconds
				if db, ok := callP56(in.pcm[rest:], in.ok[rest:], got.GainDb[rest:]); !ok || math.Abs(db-DefaultLevelParams().TargetDb) > 4 {
					t.Errorf("the rest of the call is at %.1f dBov (%v), want near %.0f", db, ok, DefaultLevelParams().TargetDb)
				}
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func replayDefault(in replayIn) ReplayResult {
	in.canDecode = true
	r, _ := replayCall(DefaultLevelParams(), in)
	return r
}

// A new station is held until it has spoken HoldSpeechSec (decoded), and
// starts at the correction its decoded level asks for, from the first frame
// of its speech.
func TestReplayHoldDecidedByDecodedAudio(t *testing.T) {
	r := replayDefault(synthIn(synthSeg{300, 31, 8000}))
	if r.Hold != "decoded" || r.Start != StartHeld || r.Failed {
		t.Fatalf("hold %q start %q failed %v", r.Hold, r.Start, r.Failed)
	}
	if want := DefaultLevelParams().holdSpeech().Milliseconds(); r.HeldMs < want-40 || r.HeldMs > want+400 {
		t.Errorf("held %d ms, want about %d", r.HeldMs, want)
	}
	want := DefaultLevelParams().desired(toneDb(8000))
	if math.Abs(float64(r.GainDb[0])-want) > 1 || math.Abs(r.StartDb-want) > 1 {
		t.Errorf("the held call must start at its decoded gain %.1f: gain0 %v startDb %v", want, r.GainDb[0], r.StartDb)
	}
}

// The hold starts at the call's first speech frame: leading silence plays at
// once, the 1 s of speech and the limit count from the first word, and the
// queued speech starts at the decoded gain.
func TestReplayHoldStartsAtFirstSpeech(t *testing.T) {
	const lead = 75 // 1.5 s of key-up silence
	r := replayDefault(synthIn(silenceSeg(lead), synthSeg{300, 31, 8000}))
	if r.Hold != "decoded" || r.Start != StartHeld {
		t.Fatalf("hold %q start %q", r.Hold, r.Start)
	}
	want := DefaultLevelParams().holdSpeech().Milliseconds()
	if r.HeldMs < want-40 || r.HeldMs > want+400 {
		t.Errorf("held %d ms, want about %d from the first word", r.HeldMs, want)
	}
	for i := range lead {
		if r.GainDb[i] != 0 {
			t.Fatalf("leading silence frame %d has gain %v", i, r.GainDb[i])
		}
	}
	if g := r.GainDb[lead]; g > -10 {
		t.Fatalf("the first word has gain %v: the test call must be cut", g)
	}
	// The hold has no time limit: asking for 3 s of speech holds 3 s from the
	// first word.
	p := DefaultLevelParams()
	p.HoldSpeechSec = 3
	in := synthIn(silenceSeg(lead), synthSeg{300, 31, 8000})
	in.canDecode = true
	if r, _ := replayCall(p, in); r.Hold != "decoded" || r.HeldMs < 3000-40 || r.HeldMs > 3400 {
		t.Errorf("hold %q for %d ms, want decoded after about 3000 from the first word", r.Hold, r.HeldMs)
	}
	// A call that is only silence ends with nothing held.
	if r := replayDefault(synthIn(silenceSeg(50))); r.Hold != "ended" || r.HeldMs != 0 || r.Start != StartNone {
		t.Errorf("silence only: hold %q for %d ms, start %q", r.Hold, r.HeldMs, r.Start)
	}
}

func TestReplayHoldNoCapAndFailure(t *testing.T) {
	// No cap: the hold asks for more speech than the call has, so it holds to
	// the end and the call plays at the level decoded so far.
	p := DefaultLevelParams()
	p.HoldSpeechSec = 10
	in := synthIn(synthSeg{300, 31, 8000})
	in.canDecode = true
	r, _ := replayCall(p, in)
	if r.Hold != "ended" || r.HeldMs < 5900 || r.Failed {
		t.Errorf("hold %q for %d ms, start %q failed %v", r.Hold, r.HeldMs, r.Start, r.Failed)
	}
	// A frame did not decode: the leveler stops for the call, which plays at 0 dB.
	in = synthIn(synthSeg{300, 31, 8000})
	in.canDecode = true
	for i := 2; i < 20; i++ {
		in.ok[i] = false
	}
	if r, _ := replayCall(DefaultLevelParams(), in); r.Hold != "failed" || !r.Failed || r.Start != StartNone || r.AvgGainDb != 0 || r.Settled != nil {
		t.Errorf("hold %q failed %v start %q avg %v settled %v", r.Hold, r.Failed, r.Start, r.AvgGainDb, r.Settled)
	}
	// A call that ends before the hold decides.
	short := synthIn(synthSeg{5, 31, 8000})
	short.canDecode = true
	if r, _ := replayCall(DefaultLevelParams(), short); r.Hold != "ended" || r.Start != StartNone {
		t.Errorf("hold %q start %q", r.Hold, r.Start)
	}
	// No vocoder: not held at all.
	noDec := synthIn(synthSeg{300, 31, 8000})
	if r, _ := replayCall(DefaultLevelParams(), noDec); r.Hold != "" || r.Start != StartNone || !r.Failed || r.AvgGainDb != 0 {
		t.Errorf("hold %q start %q failed %v without a vocoder", r.Hold, r.Start, r.Failed)
	}
}

func TestReplayMemory(t *testing.T) {
	// A remembered station starts at its remembered correction, not held.
	in := synthIn(synthSeg{300, 31, 8000})
	in.canDecode, in.memLevel, in.hasMem = true, -20, true
	r, _ := replayCall(DefaultLevelParams(), in)
	if r.Hold != "" || r.Start != StartMemory || r.MemoryDbov == nil || *r.MemoryDbov != -20 || math.Abs(float64(r.GainDb[0])-(-18)) > 0.2 {
		t.Errorf("memory: %+v gain0 %v", r, r.GainDb[0])
	}
	p := DefaultLevelParams()
	p.MemoryOn = false
	if r, _ := replayCall(p, in); r.MemoryDbov != nil || r.Hold == "" || r.Start != StartHeld {
		t.Errorf("memory off: %+v", r)
	}
}

// The applied correction moves at the follow rate (0.12 dB a frame by
// default), from the held start toward what the call's level asks for.
func TestReplayFollowRate(t *testing.T) {
	in := synthIn(synthSeg{150, 31, 8000}, synthSeg{150, 31, 500})
	in.canDecode, in.memLevel, in.hasMem = true, -38, true // starts at 0 dB
	r, _ := replayCall(DefaultLevelParams(), in)
	rate := DefaultLevelParams().FollowDbPerSec * audio.FrameDuration.Seconds()
	moved := 0
	for i := 1; i < len(r.GainDb); i++ {
		d := math.Abs(float64(r.GainDb[i] - r.GainDb[i-1]))
		if d > rate+1e-3 && d > 0.5 { // the limiter's cut and release are not the follower
			continue
		}
		if d > 0 {
			moved++
		}
	}
	if moved < 100 {
		t.Errorf("only %d frames moved: the correction did not follow", moved)
	}
	p := DefaultLevelParams()
	p.FollowDbPerSec = 60
	r60, _ := replayCall(p, in)
	if r60.MaxGainDb == r.MaxGainDb && r60.MinGainDb == r.MinGainDb {
		t.Error("the follow rate has no effect")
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
