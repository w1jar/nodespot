package node

import (
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

func synthPCM(amp float64, n int) []audio.Frame {
	out := make([]audio.Frame, n)
	for i := range out {
		for k := range out[i] {
			out[i][k] = int16(amp * math.Sin(2*math.Pi*440*float64(i*audio.FrameSamples+k)/8000))
		}
	}
	return out
}

// The level window counts active speech only: silence before, between and
// after the speech neither shortens the window nor lowers the level.
func TestLevelTrackWindowExcludesSilence(t *testing.T) {
	p := DefaultLevelParams()
	speech := synthPCM(4000, 150)
	ref := newLevelTrack(p)
	for i := range speech {
		ref.add(&speech[i])
	}
	got := newLevelTrack(p)
	var silent audio.Frame
	for i := range speech {
		if i%30 == 0 {
			for range 40 { // 0.8 s of silence now and then
				got.add(&silent)
			}
		}
		got.add(&speech[i])
	}
	for range 100 {
		got.add(&silent)
	}
	a, b := ref.state(150, 0, false), got.state(150+5*40+100, 0, false)
	if !a.HaveLevel || !b.HaveLevel || math.Abs(a.Level-b.Level) > 0.3 || math.Abs(a.Level-toneDb(4000)) > 1.5 {
		t.Errorf("level %v with silence, %v without, tone %v", b.Level, a.Level, toneDb(4000))
	}
	if d := a.Speech - b.Speech; d > 100*time.Millisecond || d < -100*time.Millisecond {
		t.Errorf("speech %v with silence, %v without", b.Speech, a.Speech)
	}
	// The window is about 2 s of speech: an old loud start has left it.
	w := newLevelTrack(p)
	loud, quiet := synthPCM(12000, 100), synthPCM(1500, 200)
	for i := range loud {
		w.add(&loud[i])
	}
	for i := range quiet {
		w.add(&quiet[i])
	}
	if s := w.state(300, 0, false); math.Abs(s.Level-toneDb(1500)) > 1.5 {
		t.Errorf("window level %v, want about %v", s.Level, toneDb(1500))
	}
	// Under 0.5 s of speech there is no level: the follower holds its start.
	short := newLevelTrack(p)
	for i := range 20 {
		short.add(&speech[i])
	}
	if s := short.state(20, 0, false); s.HaveLevel {
		t.Errorf("a level from 0.4 s of speech: %+v", s)
	}
	if fp := p.poll(short.state(20, 0, false), false); fp.Have || fp.Release {
		t.Errorf("poll %+v with no level", fp)
	}
}

// poll follows the decoded level, falls back to the gain index estimate when
// the decoder fails, and never raises a level under the boost floor.
func TestFollowPoll(t *testing.T) {
	p := DefaultLevelParams()
	if fp := p.poll(followState{HaveLevel: true, Level: -20, Speech: 600 * time.Millisecond}, false); !fp.Have || fp.Estimate || fp.Release || math.Abs(fp.Db+18) > 1e-9 {
		t.Errorf("decoded, 0.6 s: %+v", fp)
	}
	if fp := p.poll(followState{HaveLevel: true, Level: -20, Speech: time.Second}, false); !fp.Release {
		t.Errorf("decoded, 1 s: %+v", fp)
	}
	if fp := p.poll(followState{HaveLevel: true, Level: -70, Speech: time.Second}, false); fp.Db != 0 {
		t.Errorf("below the floor: %+v", fp)
	}
	if fp := p.poll(followState{HaveLevel: true, Level: 0, Speech: time.Second}, false); fp.Db != HatLevelMinDb {
		t.Errorf("clamped: %+v", fp)
	}
	if fp := p.poll(followState{Failed: true, HaveEst: true, Est: -30}, false); !fp.Release || !fp.Estimate || !fp.Have || math.Abs(fp.Db+8) > 1e-9 {
		t.Errorf("failed with an estimate: %+v", fp)
	}
	if fp := p.poll(followState{Failed: true}, false); !fp.Release || !fp.Estimate || fp.Have {
		t.Errorf("failed, nothing: %+v", fp)
	}
	if fp := p.poll(followState{HaveEst: true, Est: -30}, true); !fp.Have || !fp.Estimate {
		t.Errorf("last poll, estimate only: %+v", fp)
	}
}

// A call the meter lost frames of, or the decoder failed on, is followed from
// the estimate (the meter is behind).
func TestFollowFallsBackToEstimate(t *testing.T) {
	m := followMeter(t)
	b := m.followBegin(rf.LevelStart{Slot: 1, Call: 5, Mode: mode.BM, SrcID: 1234567})
	if !b.Follow || !b.Hold || b.Known {
		t.Fatalf("a new station: %+v", b)
	}
	m.mu.Lock()
	m.fol[1].st = followState{Failed: true, HaveEst: true, Est: -26}
	m.mu.Unlock()
	fp := m.followPoll(1, 5, false)
	if !fp.Release || !fp.Estimate || math.Abs(fp.Db-m.par.desired(-26)) > 1e-9 {
		t.Errorf("poll %+v", fp)
	}
	m.mu.Lock()
	f := m.fol[1]
	m.mu.Unlock()
	if f.start != StartFallback || f.input != "estimate" {
		t.Errorf("start %q input %q", f.start, f.input)
	}
	// A lost frame after the call began is the same.
	m.followBegin(rf.LevelStart{Slot: 1, Call: 6, Mode: mode.BM, SrcID: 1234568})
	m.netLost.Add(3)
	if fp := m.followPoll(1, 6, false); !fp.Release || !fp.Estimate {
		t.Errorf("lost frames: %+v", fp)
	}
	// A call the meter has no record of is released with nothing.
	if fp := m.followPoll(1, 99, false); !fp.Release || fp.Have {
		t.Errorf("unknown call: %+v", fp)
	}
	// With no vocoder the call is not held and starts on the estimate.
	m.noVoc.Store(true)
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 7, Mode: mode.BM, SrcID: 1234569}); !b.Follow || b.Hold {
		t.Errorf("no vocoder: %+v", b)
	}
	// Off, the leveler follows nothing; the node's own call neither.
	m.setLeveler(false)
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 8, Mode: mode.BM, SrcID: 1234570}); b.Follow {
		t.Errorf("leveler off: %+v", b)
	}
}

// A remembered station starts at the correction of its remembered level, not
// held; with the memory off it is held like a new one.
func TestFollowStartsFromMemory(t *testing.T) {
	m := followMeter(t)
	key := hatStationKey(mode.BM, "", 1234567)
	m.mu.Lock()
	m.mem.update(key, -26)
	m.mu.Unlock()
	b := m.followBegin(rf.LevelStart{Slot: 1, Call: 1, Mode: mode.BM, SrcID: 1234567})
	if !b.Follow || !b.Known || b.Hold || math.Abs(b.Db+12) > 1e-9 {
		t.Errorf("remembered: %+v", b)
	}
	m.mu.Lock()
	f := m.fol[1]
	m.mu.Unlock()
	if f.start != StartMemory || f.memLevel != -26 {
		t.Errorf("start %q level %v", f.start, f.memLevel)
	}
	// Polling does not change where it started.
	m.followPoll(1, 1, false)
	if f.start != StartMemory {
		t.Errorf("start %q after a poll", f.start)
	}
	m.setMemory(false)
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 2, Mode: mode.BM, SrcID: 1234567}); b.Known || !b.Hold {
		t.Errorf("memory off: %+v", b)
	}
}

// With the hold off a new station is never held: it starts open at 0 dB. The
// memory still applies, and turning the hold back on holds again.
func TestFollowBeginHoldOff(t *testing.T) {
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	start := rf.LevelStart{Slot: 1, Call: 1, Mode: mode.BM, SrcID: 1234567}
	if b := m.followBegin(start); !b.Follow || !b.Hold {
		t.Fatalf("hold on by default: %+v", b)
	}
	m.setHold(false)
	start.Call = 2
	b := m.followBegin(start)
	if !b.Follow || b.Hold || b.Known || b.Db != 0 {
		t.Errorf("hold off: %+v", b)
	}
	m.mu.Lock()
	f := m.fol[1]
	m.mu.Unlock()
	if f.start != StartOpen {
		t.Errorf("start %q", f.start)
	}
	m.mem.update(hatStationKey(mode.BM, "", 1234567), -26)
	start.Call = 3
	if b := m.followBegin(start); !b.Known {
		t.Errorf("a remembered station still starts at its level: %+v", b)
	}
	m.setHold(true)
	start.Call, start.SrcID = 4, 7654321
	if b := m.followBegin(start); !b.Hold {
		t.Errorf("hold back on: %+v", b)
	}
}

// levelerHoldOn defaults to on and is applied live (no modem reopen).
func TestHatLevelerHoldSetting(t *testing.T) {
	if !(&MMDVMConfig{}).Resolved().LevelerHoldOn || !(*MMDVMConfig)(nil).Resolved().LevelerHoldOn || (&MMDVMConfig{LevelerHoldOn: bp(false)}).Resolved().LevelerHoldOn {
		t.Error("levelerHoldOn defaults to on, and an explicit false is off")
	}
	var saved MMDVMConfig
	if err := json.Unmarshal([]byte(`{"levelerHoldOn":false}`), &saved); err != nil || saved.Resolved().LevelerHoldOn {
		t.Errorf("saved false: %+v %v", saved, err)
	}
	if !sameWiring((&MMDVMConfig{LevelerHoldOn: bp(false)}).Resolved(), (&MMDVMConfig{}).Resolved()) {
		t.Error("the hold setting needs no modem reopen")
	}
}

// The memory takes the level a call settled at: the decoded window level over
// its speech, not the first reading and not the gain index estimate.
func TestMemoryStoresSettledLevel(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.tg = 91
	m.followBegin(rf.LevelStart{Slot: 2, Call: 1, Mode: mode.BM, SrcID: 1234567, TG: 91})
	m.followDone(2, 1, rf.FollowDone{})
	r.netCall(1, 1234567, 999, 100, 20) // 2 s of a tone of amplitude 2000
	othersCallsN(t, e, 1)
	hatWait(t, "the memory", func() bool { _, ok := memGet(m, 1234567); return ok })
	lv, _ := memGet(m, 1234567)
	if math.Abs(lv-toneDb(2000)) > 1.5 {
		t.Errorf("remembered %.1f dBov, want about %.1f", lv, toneDb(2000))
	}
	// Its next call starts at the correction of that level.
	b := m.followBegin(rf.LevelStart{Slot: 2, Call: 2, Mode: mode.BM, SrcID: 1234567, TG: 91})
	if !b.Known || math.Abs(b.Db-m.par.desired(lv)) > 1e-9 {
		t.Errorf("second call: %+v", b)
	}
	// A call the leveler did not follow is not remembered.
	r.netCall(9, 1234999, 999, 100, 20)
	othersCallsN(t, e, 2)
	if _, ok := memGet(m, 1234999); ok {
		t.Error("an unfollowed call was remembered")
	}
}

// A followed call logs exactly one Info line "hat leveler" at its end, with the
// fields in order.
func TestFollowLogsOneLinePerCall(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.tg = 91
	const src = 1234567
	b := m.followBegin(rf.LevelStart{Slot: 2, Call: 1, Mode: mode.BM, SrcID: src, TG: 91})
	if !b.Hold {
		t.Fatalf("begin %+v", b)
	}
	r.netFrames(1, src, 0, 100, 20)
	hatWait(t, "the hold's release", func() bool { return m.followPoll(2, 1, false).Release })
	m.followDone(2, 1, rf.FollowDone{Held: 1200 * time.Millisecond, Stats: rf.FollowStats{StartDb: -11.2, AvgDb: -10.4, MinDb: -11.2, MaxDb: -9.1, LimitedFrames: 5, LimitMaxDb: 7.3, SpeechFrames: 90}})
	r.send2end(1, src)
	othersCallsN(t, e, 1)
	var info []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=INFO") && strings.Contains(l, "hat leveler") {
			info = append(info, l)
		}
	}
	if len(info) != 1 {
		t.Fatalf("%d Info lines, want 1:\n%s", len(info), buf.String())
	}
	at := -1
	for _, k := range []string{`msg="hat leveler"`, "slot=2", "mode=dmr", "caller=1234567", "start=held", "heldMs=1200", "startDb=-11.2", "avgGainDb=-10.4", "minGainDb=-11.2", "maxGainDb=-9.1",
		"limitedMs=100", "limitMaxDb=7.3", "callDbov=", "outDbov=", "input=decoded"} {
		i := strings.Index(info[0], k)
		if i < 0 || i < at {
			t.Fatalf("line lacks %q in order: %s", k, info[0])
		}
		at = i
	}
	if strings.Contains(info[0], "correctionDb") || strings.Contains(info[0], "estimateDbov") {
		t.Errorf("fields of the old leveler: %s", info[0])
	}
}
