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

// poll follows the decoded level, stops (and changes nothing) when the decoder
// fails, and never raises a level under the boost floor.
func TestFollowPoll(t *testing.T) {
	p := DefaultLevelParams()
	if fp := p.poll(followState{HaveLevel: true, Level: -20, Speech: 600 * time.Millisecond}, false); !fp.Have || fp.Stop || fp.Release || math.Abs(fp.Db+18) > 1e-9 {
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
	// A failed decode never gives a correction, whatever else is known.
	if fp := p.poll(followState{Failed: true, HaveLevel: true, Level: -20, Speech: time.Second}, false); !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("failed: %+v", fp)
	}
	if fp := p.poll(followState{Failed: true}, false); !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("failed, nothing: %+v", fp)
	}
	// A call that ends before the hold decides plays at the level decoded so
	// far, else at 0 dB.
	if fp := p.poll(followState{}, true); fp.Have || fp.Release {
		t.Errorf("last poll, nothing: %+v", fp)
	}
	if fp := p.poll(followState{HaveLevel: true, Level: -20, Speech: 300 * time.Millisecond}, true); !fp.Have || fp.Stop || math.Abs(fp.Db+18) > 1e-9 {
		t.Errorf("last poll, decoded so far: %+v", fp)
	}
}

// A call the meter lost frames of, or the decoder failed on, is not leveled:
// the poll stops it (Release and Stop, no correction), the failure stays for
// the call, and the call is noted with its reason.
func TestFollowStopsOnFailure(t *testing.T) {
	m := followMeter(t)
	b := m.followBegin(rf.LevelStart{Slot: 1, Call: 5, Mode: mode.BM, SrcID: 1234567})
	if !b.Follow || !b.Hold || b.Known {
		t.Fatalf("a new station: %+v", b)
	}
	m.mu.Lock()
	m.fol[1].st = followState{Failed: true, HaveLevel: true, Level: -26, Speech: 2 * time.Second}
	m.mu.Unlock()
	fp := m.followPoll(1, 5, false)
	if !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("poll %+v", fp)
	}
	m.mu.Lock()
	f := m.fol[1]
	m.mu.Unlock()
	if f.start != StartNone || !f.failed || f.failReason != hatFailDecode {
		t.Errorf("start %q failed %v (%q)", f.start, f.failed, f.failReason)
	}
	// The failure stays: a later state that looks fine does not undo it.
	m.mu.Lock()
	f.st = followState{HaveLevel: true, Level: -26, Speech: 2 * time.Second}
	m.mu.Unlock()
	if fp := m.followPoll(1, 5, false); !fp.Stop || fp.Have {
		t.Errorf("after the failure: %+v", fp)
	}
	// A lost frame after the call began is the same, with its own reason.
	m.followBegin(rf.LevelStart{Slot: 1, Call: 6, Mode: mode.BM, SrcID: 1234568})
	m.netLost.Add(3)
	if fp := m.followPoll(1, 6, false); !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("lost frames: %+v", fp)
	}
	m.mu.Lock()
	reason := m.fol[1].failReason
	m.mu.Unlock()
	if reason != hatFailBehind {
		t.Errorf("reason %q", reason)
	}
	// A call the meter has no record of is released and left alone.
	if fp := m.followPoll(1, 99, false); !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("unknown call: %+v", fp)
	}
	// With no vocoder the call is not held and not leveled.
	m.noVoc.Store(true)
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 7, Mode: mode.BM, SrcID: 1234569}); !b.Follow || b.Hold || b.Known {
		t.Errorf("no vocoder: %+v", b)
	}
	if fp := m.followPoll(1, 7, false); !fp.Release || !fp.Stop || fp.Have {
		t.Errorf("no vocoder poll: %+v", fp)
	}
	m.mu.Lock()
	f = m.fol[1]
	m.mu.Unlock()
	if f.start != StartNone || f.failReason != hatFailUnavailable {
		t.Errorf("start %q reason %q", f.start, f.failReason)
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

// The memory takes the level a call settled at: the decoded window level over
// its speech, not the first reading.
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
		"limitedMs=100", "limitMaxDb=7.3", "callDbov=", "outDbov="} {
		i := strings.Index(info[0], k)
		if i < 0 || i < at {
			t.Fatalf("line lacks %q in order: %s", k, info[0])
		}
		at = i
	}
	if strings.Contains(info[0], "correctionDb") || strings.Contains(info[0], "estimateDbov") || strings.Contains(info[0], "input=") {
		t.Errorf("fields of the old leveler: %s", info[0])
	}
}

// No fallback: when the vocoder fails on a call the leveler stops for it. A
// new station plays at 0 dB, a known one keeps its remembered level and the
// memory keeps what it had, the status carries the error (and the log a
// warning) and the next leveled call clears it.
func TestFollowVocoderFailureIsAnError(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	v := &flipAMBE{}
	e, r := hatMeterEngine(t, v, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.tg = 91
	hatWait(t, "the vocoder probe", func() bool { return e.HatLevelNow().Vocoder == "ok" })
	if h := e.HatLevelNow(); h.LevelerError != nil {
		t.Fatalf("an error before any call: %+v", h.LevelerError)
	}
	v.down.Store(true) // the vocoder fails from here on

	// A known station: it keeps its remembered level, which is not rewritten.
	m.mu.Lock()
	m.mem.update(hatStationKey(mode.BM, "", 1234568), -26)
	m.mu.Unlock()
	b := m.followBegin(rf.LevelStart{Slot: 2, Call: 1, Mode: mode.BM, SrcID: 1234568, TG: 91})
	if !b.Known || b.Hold || math.Abs(b.Db+12) > 1e-9 {
		t.Fatalf("known station: %+v", b)
	}
	r.netCall(1, 1234568, 999, 100, 20)
	hatWait(t, "the error", func() bool { return e.HatLevelNow().LevelerError != nil })
	le := e.HatLevelNow().LevelerError
	if le.Slot != 2 || le.Src != "1234568" || le.Reason != hatFailDecode || time.Since(le.At) > time.Minute {
		t.Errorf("error %+v", le)
	}
	if lv, ok := memGet(m, 1234568); !ok || lv != -26 {
		t.Errorf("memory %v %v, want -26 untouched", lv, ok)
	}
	if fp := m.followPoll(2, 1, false); !fp.Stop || fp.Have {
		t.Errorf("poll after the failure: %+v", fp)
	}
	// A new station while the vocoder is backed off: not held, no correction,
	// and not remembered.
	b = m.followBegin(rf.LevelStart{Slot: 2, Call: 2, Mode: mode.BM, SrcID: 1234567, TG: 91})
	if !b.Follow || b.Hold || b.Known {
		t.Fatalf("new station: %+v", b)
	}
	r.netCall(2, 1234567, 999, 100, 20)
	hatWait(t, "the second call's end", func() bool { return m.followPoll(2, 2, false).Stop })
	if _, ok := memGet(m, 1234567); ok {
		t.Error("a call that was not leveled was remembered")
	}
	var warns []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=WARN") && strings.Contains(l, "call not leveled") {
			warns = append(warns, l)
		}
	}
	if len(warns) == 0 || !strings.Contains(warns[0], `msg="hat leveler: vocoder failed, call not leveled"`) || !strings.Contains(warns[0], "slot=2") ||
		!strings.Contains(warns[0], "src=1234568") || !strings.Contains(warns[0], "reason=") {
		t.Errorf("warnings %q", warns)
	}
	if j, _ := json.Marshal(e.HatLevelNow()); !strings.Contains(string(j), `"levelerError":{"at":`) {
		t.Errorf("no levelerError in the JSON: %s", j)
	}

	// The vocoder is back: the next call is leveled and clears the error.
	v.down.Store(false)
	m.mu.Lock()
	m.downUntil.Store(0)
	m.mu.Unlock()
	if b := m.followBegin(rf.LevelStart{Slot: 2, Call: 3, Mode: mode.BM, SrcID: 1234569, TG: 91}); !b.Hold {
		t.Fatalf("third call: %+v", b)
	}
	r.netFrames(3, 1234569, 0, 100, 20)
	hatWait(t, "the hold's release", func() bool { return m.followPoll(2, 3, false).Release })
	m.followDone(2, 3, rf.FollowDone{Stats: rf.FollowStats{SpeechFrames: 90}})
	r.send2end(3, 1234569)
	hatWait(t, "the error to clear", func() bool { return e.HatLevelNow().LevelerError == nil })

	// An error that no call has cleared goes after hatErrorKeep.
	m.mu.Lock()
	m.lastErr = &HatLevelError{At: time.Now().Add(-hatErrorKeep + time.Minute), Slot: 2, Reason: hatFailDecode}
	m.mu.Unlock()
	if e.HatLevelNow().LevelerError == nil {
		t.Error("an error of 9 minutes ago is gone")
	}
	m.mu.Lock()
	m.lastErr.At = time.Now().Add(-hatErrorKeep - time.Minute)
	m.mu.Unlock()
	if e.HatLevelNow().LevelerError != nil {
		t.Error("an error of 11 minutes ago is still shown")
	}
}

// followMeter is a meter with the leveler and the memory on.
func followMeter(t *testing.T) *hatMeter {
	t.Helper()
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.meter.setLeveler(true)
	r.meter.setMemory(true)
	return r.meter
}
