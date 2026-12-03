package node

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// speechFrames makes a speech-like signal: syllables of two tones, 400 ms
// on and 100 ms off, d long, at peak amplitude amp.
func speechFrames(d time.Duration, amp float64) []audio.Frame {
	n := int(d / audio.FrameDuration)
	out := make([]audio.Frame, n)
	for i := range out {
		if (i % 25) >= 20 { // the last 100 ms of every 500 ms
			continue
		}
		a, b := sineFrame(300, amp*0.6, i), sineFrame(1100, amp*0.4, i)
		for j := range out[i] {
			out[i][j] = a[j] + b[j]
		}
	}
	return out
}

func TestJudgeTake(t *testing.T) {
	loudSpeech := speechFrames(5*time.Second, 6000)
	cases := []struct {
		name    string
		frames  []audio.Frame
		clipped int
		quiet   float64
		want    string // "" usable
	}{
		{"good", loudSpeech, 0, -50, ""},
		{"too short", speechFrames(1*time.Second, 6000), 0, -50, TakeShort},
		{"silence", make([]audio.Frame, 200), 0, -50, TakeShort},
		{"clipped", loudSpeech, 5, -50, TakeClipped},
		{"a stray sample is not clipping", loudSpeech, 1, -50, ""},
		{"quiet", speechFrames(5*time.Second, 30), 0, -50, TakeQuiet},
	}
	for _, tc := range cases {
		got := judgeTake(1, tc.frames, tc.clipped, 0, tc.quiet)
		if got.Reason != tc.want || got.Usable != (tc.want == "") {
			t.Errorf("%s: reason %q usable %v (%s), want %q", tc.name, got.Reason, got.Usable, got.Message, tc.want)
		}
		if got.Message == "" {
			t.Errorf("%s: no message", tc.name)
		}
	}
	// The static gain is part of the level into the node.
	a := judgeTake(1, loudSpeech, 0, 0, -90)
	b := judgeTake(1, loudSpeech, 0, 6, -90)
	if d := b.P56Db - a.P56Db; math.Abs(d-6) > 1e-9 {
		t.Errorf("gain 6 dB changed the level by %.2f", d)
	}
	if !strings.Contains(judgeTake(1, speechFrames(5*time.Second, 30), 0, 0, -50).Message, "Auto-set") {
		t.Error("the quiet reason does not point to Auto-set")
	}
}

func TestTuneVerdict(t *testing.T) {
	cases := []struct {
		name     string
		levels   []float64
		attempts int
		done     bool
		pick     int
		varied   bool
	}{
		{"one take is not enough", []float64{-26}, 1, false, -1, false},
		{"two that agree", []float64{-26, -25}, 2, true, 1, false},
		{"two that differ", []float64{-26, -20}, 2, false, -1, false},
		{"the last two agree", []float64{-26, -20, -19}, 3, true, 2, false},
		{"exactly 2 dB agrees", []float64{-26, -24}, 2, true, 1, false},
		{"five that never agree: the median", []float64{-30, -20, -26, -16, -23}, 5, true, 4, true},
		{"unusable ones count as attempts", []float64{-30, -20}, 8, true, 1, true},
		{"nothing usable yet", nil, 8, false, -1, false},
	}
	for _, tc := range cases {
		done, pick, varied := tuneVerdict(tc.levels, tc.attempts)
		if done != tc.done || pick != tc.pick || varied != tc.varied {
			t.Errorf("%s: %v %d %v, want %v %d %v", tc.name, done, pick, varied, tc.done, tc.pick, tc.varied)
		}
	}
}

func TestSuggestTx(t *testing.T) {
	if v := suggestTx(0, VerdictQuiet, 0); v != 3 {
		t.Errorf("first quiet: %v", v)
	}
	if v := suggestTx(3, VerdictLoud, 1); v != 1.5 {
		t.Errorf("then loud: %v", v)
	}
	if v := suggestTx(5, VerdictQuiet, 0); v != 6 {
		t.Errorf("clamped: %v", v)
	}
	if v := suggestTx(-5, VerdictLoud, 0); v != -6 {
		t.Errorf("clamped: %v", v)
	}
	if v := suggestTx(2, VerdictComfortable, 1); v != 2 {
		t.Errorf("comfortable: %v", v)
	}
}

// lossyAMBE is a software vocoder stand-in that makes everything dB quieter,
// or fails every call.
type lossyAMBE struct {
	mu   sync.Mutex
	db   float64
	fail bool
	q    [][vocoder.PCMSamples]int16
}

func (v *lossyAMBE) Encode(_ context.Context, p *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	if v.fail {
		return vocoder.SilenceAMBE, errors.New("down")
	}
	v.mu.Lock()
	v.q = append(v.q, *p)
	v.mu.Unlock()
	return [vocoder.AMBEBytes]byte{1}, nil
}

func (v *lossyAMBE) Decode(_ context.Context, _ [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if v.fail {
		return [vocoder.PCMSamples]int16{}, errors.New("down")
	}
	v.mu.Lock()
	p := v.q[0]
	v.q = v.q[1:]
	v.mu.Unlock()
	f := audio.Frame(p)
	audio.ApplyGain(&f, v.db)
	return [vocoder.PCMSamples]int16(f), nil
}

func TestMeasureRows(t *testing.T) {
	adv := Advanced{RadioAGC: bp(true), RxGainDB: 0}
	take := speechFrames(8*time.Second, 400) // quiet: the AGC has work to do
	rows := measureRows(context.Background(), take, tuneMeasureCfg{Adv: adv, AMBE: &lossyAMBE{db: -4}})
	if len(rows) != len(tuneCodecs) {
		t.Fatalf("%d rows", len(rows))
	}
	by := map[string]TuneRow{}
	for _, r := range rows {
		by[r.Codec] = r
		if !r.Available || !r.AGC {
			t.Errorf("%s: available %v agc %v (%s)", r.Codec, r.Available, r.AGC, r.Note)
		}
		if len(r.Modes) == 0 || r.Path == "" {
			t.Errorf("%s: no modes or path", r.Codec)
		}
		if math.Abs(r.DiffDb-(r.SentDb-r.TargetDb)) > 1e-9 {
			t.Errorf("%s: diff %.2f is not sent-target", r.Codec, r.DiffDb)
		}
	}
	// The vocoder path's target is -26 dBov, EchoLink and AllStar's -23.
	if v := by[CodecAMBE]; v.TargetDb != -26 || by[CodecULaw].TargetDb != -23 || by[CodecGSM].TargetDb != -23 {
		t.Errorf("targets %v %v %v", v.TargetDb, by[CodecULaw].TargetDb, by[CodecGSM].TargetDb)
	}
	// The test vocoder takes 4 dB off: the trim gives them back, to the half dB.
	if a := by[CodecAMBE]; math.Abs(a.CodecShiftDb+4) > 0.3 || a.TrimDb != 4 {
		t.Errorf("AMBE shift %.2f trim %.2f, want -4 and 4", a.CodecShiftDb, a.TrimDb)
	}
	if u := by[CodecULaw]; math.Abs(u.CodecShiftDb) > 1 || math.Abs(u.TrimDb) > 1 {
		t.Errorf("ulaw shift %.2f trim %.2f, want about 0", u.CodecShiftDb, u.TrimDb)
	}
	// The AGC does bring the quiet take to about its target before the codec.
	if u := by[CodecULaw]; math.Abs(u.DiffDb) > 6 {
		t.Errorf("ulaw ends %.1f dB from its target", u.DiffDb)
	}
	if by[CodecAMBE].Modes[0] == "" || len(by[CodecAMBE].sent) != len(take) {
		t.Error("AMBE row has no modes or no audio to play")
	}
}

func TestMeasureRowsUseTheLevelOffsetNotTheAudioTabOverride(t *testing.T) {
	take := speechFrames(6*time.Second, 3000)
	adv := Advanced{RadioAGC: bp(true), RxLevelDB: 2, RxAGCTarget: -10, LevelTrimDB: map[string]float64{CodecULaw: 5}}
	for _, r := range measureRows(context.Background(), take, tuneMeasureCfg{Adv: adv, AMBE: &lossyAMBE{}}) {
		if r.Codec == CodecULaw && r.TargetDb != -22+2-1 {
			t.Errorf("target %.1f, want the path target plus the offset (-21)", r.TargetDb)
		}
	}
}

func TestMeasureRowsNoVocoder(t *testing.T) {
	take := speechFrames(6*time.Second, 3000)
	rows := measureRows(context.Background(), take, tuneMeasureCfg{Adv: Advanced{RadioAGC: bp(true)}, AMBE: &lossyAMBE{fail: true}})
	for _, r := range rows {
		switch r.Codec {
		case CodecAMBE:
			if r.Available || !strings.Contains(strings.ToLower(r.Note), "not available") || r.TrimDb != 0 {
				t.Errorf("AMBE row %+v", r)
			}
		default:
			if !r.Available {
				t.Errorf("%s should not need the vocoder: %s", r.Codec, r.Note)
			}
		}
	}
}

func TestMeasureRowsAGCOff(t *testing.T) {
	take := speechFrames(6*time.Second, 3000)
	rows := measureRows(context.Background(), take, tuneMeasureCfg{Adv: Advanced{RadioAGC: bp(false)}, AMBE: &lossyAMBE{db: -3}})
	for _, r := range rows {
		if r.AGC || r.TrimDb != 0 || !r.Available || r.Note == "" {
			t.Errorf("%s: %+v", r.Codec, r)
		}
	}
}

func TestMeasureRowsTrimClamped(t *testing.T) {
	take := speechFrames(6*time.Second, 3000)
	rows := measureRows(context.Background(), take, tuneMeasureCfg{Adv: Advanced{RadioAGC: bp(true)}, AMBE: &lossyAMBE{db: -12}})
	if r := rows[0]; r.TrimDb != MaxTrimDb {
		t.Errorf("trim %.1f for a 12 dB loss, want %d", r.TrimDb, MaxTrimDb)
	}
}

func TestReferenceClipIsNormalized(t *testing.T) {
	clip := referenceClip()
	if len(clip) < 50 {
		t.Fatalf("the reference clip has %d frames", len(clip))
	}
	lvl, _, ok := audio.P56Of(clip)
	if !ok || math.Abs(lvl-tuneRefDb) > 0.5 {
		t.Errorf("reference level %.2f dBov, want %.0f", lvl, tuneRefDb)
	}
}

// ---- Through the engine ----

// guidedRig is a node on the Parrot with the guided test's defaults: the radio
// AGC on, so the takes have a target.
func guidedRig(t *testing.T, mut func(*Config)) *rig {
	t.Helper()
	cfg := quietConfig()
	cfg.Station.Advanced.RadioAGC = bp(true)
	cfg.Station.Advanced.ModeAGC = bp(true)
	cfg.Modes = map[string]mode.Settings{mode.EchoTest: {}} // nothing that needs a password: the test saves the config
	if mut != nil {
		mut(cfg)
	}
	g := newRig(t, cfg)
	g.e.o.AMBE = &lossyAMBE{db: -2}
	g.sel(mode.EchoTest, nil)
	return g
}

// say keys the receiver and plays d of speech at amp, then unkeys.
func (g *rig) say(d time.Duration, amp float64) {
	g.r.SetCarrier(true)
	for _, f := range speechFrames(d, amp) {
		g.r.Inject(f)
		g.step(1)
	}
	g.r.SetCarrier(false)
	g.step(3)
}

func (g *rig) tuneWait(state string) TuneStatus {
	g.t.Helper()
	for i := 0; i < 300; i++ {
		st := g.e.TuneStatus()
		if st.State == state {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.t.Fatalf("the test never reached %q: %+v", state, g.e.TuneStatus())
	return TuneStatus{}
}

// tuneToResults runs two agreeing takes and waits for the results.
func (g *rig) tuneToResults() TuneStatus {
	g.t.Helper()
	if _, err := g.e.TuneStart(); err != nil {
		g.t.Fatal(err)
	}
	g.say(4*time.Second, 4000)
	g.say(4*time.Second, 4200)
	return g.tuneWait(TuneResults)
}

func TestTuneRefusedWhileLinked(t *testing.T) {
	g := guidedRig(t, nil)
	g.sel(mode.BM, nil)
	if err := g.e.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	st, err := g.e.TuneStart()
	if err == nil || !strings.Contains(err.Error(), "linked") {
		t.Fatalf("start while linked: %v", err)
	}
	if st.Blocker == nil || st.Blocker.Code != "linked" || st.State != TuneIdle {
		t.Errorf("status %+v", st)
	}
	// Disconnected and logged in only: fine.
	if err := g.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStart(); err != nil {
		t.Errorf("start while not linked: %v", err)
	}
}

func TestTuneRefusedWithNoMode(t *testing.T) {
	g := guidedRig(t, nil)
	if err := g.e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	_, err := g.e.TuneStart()
	if err == nil || g.e.TuneStatus().Blocker.Code != "no-mode" {
		t.Fatalf("start with no mode: %v", err)
	}
}

func TestTuneTakesAgreeAndMeasure(t *testing.T) {
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStart(); !errors.Is(err, ErrTuneBusy) {
		t.Errorf("second start: %v", err)
	}
	g.say(500*time.Millisecond, 4000) // a kerchunk
	st := g.e.TuneStatus()
	if len(st.Takes) != 1 || st.Takes[0].Usable || st.Takes[0].Reason != TakeShort || st.Take != 2 || st.State != TuneTaking {
		t.Fatalf("after a short take: %+v", st)
	}
	g.say(4*time.Second, 4000)
	g.say(4*time.Second, 14000) // 10 dB louder: does not agree
	st = g.e.TuneStatus()
	if st.State != TuneTaking || len(st.Takes) != 3 {
		t.Fatalf("takes that disagree: %+v", st)
	}
	g.say(4*time.Second, 13000)
	st = g.tuneWait(TuneResults)
	if st.Varied || st.Chosen != 4 || len(st.Rows) != len(tuneCodecs) {
		t.Fatalf("results %+v", st)
	}
	if st.InDb > -5 || st.InDb < -60 {
		t.Errorf("into the node %.1f dBov", st.InDb)
	}
	// Nothing was sent to the Parrot, and nothing is saved.
	if n := len(g.fake(mode.EchoTest).Sent()); n != 0 {
		t.Errorf("%d frames of the takes went to the mode", n)
	}
	if st.Suggested == nil || st.Suggested.LevelTrimDb[CodecAMBE] <= 0 {
		t.Errorf("no AMBE trim suggested: %+v", st.Suggested)
	}
	if len(g.e.Config().Station.Advanced.LevelTrimDB) != 0 {
		t.Error("the config changed before Apply")
	}
}

func TestTuneFiveTakesUseTheMedian(t *testing.T) {
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	for _, amp := range []float64{2000, 6000, 3000, 9000, 4300} { // 3 dB or more apart in a row
		g.say(4*time.Second, amp)
	}
	st := g.tuneWait(TuneResults)
	if !st.Varied || len(st.Takes) != 5 {
		t.Fatalf("%+v", st)
	}
	// The median level is the 4300 take (index 5).
	if st.Chosen != 5 {
		t.Errorf("chose take %d, want 5", st.Chosen)
	}
}

func TestTuneTakeIsCappedAndClippedRetried(t *testing.T) {
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	g.say(20*time.Second, 5000) // longer than 15 s
	st := g.e.TuneStatus()
	if len(st.Takes) != 1 || !st.Takes[0].Usable {
		t.Fatalf("a long take: %+v", st)
	}
	g.say(4*time.Second, 32767)
	st = g.e.TuneStatus()
	if len(st.Takes) != 2 || st.Takes[1].Reason != TakeClipped {
		t.Fatalf("a clipped take: %+v", st.Takes)
	}
}

func TestTuneHearYourselfAndApply(t *testing.T) {
	g := guidedRig(t, func(c *Config) {
		c.Station.Advanced.TxAGCTarget = -15 // an Audio tab target: Apply clears it
		c.Station.Advanced.RxLevelDB = 1
	})
	st := g.tuneToResults()
	if _, err := g.e.TuneStep(TuneAction{Action: "bogus"}); err == nil {
		t.Error("an unknown action was accepted")
	}
	// Hear yourself through the vocoder path, with the network to radio chain.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecAMBE}); err != nil {
		t.Fatal(err)
	}
	if st = g.e.TuneStatus(); st.Playing != CodecAMBE || st.Playback != "hear" {
		t.Fatalf("playing %q %q", st.Playing, st.Playback)
	}
	g.step(1)
	if !g.r.PTT() {
		t.Fatal("playback did not key the radio")
	}
	g.run(3 * time.Second)
	if countLoud(g.r.Played()) == 0 {
		t.Fatal("nothing was played")
	}
	// Stop: the radio is let go at once.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActStop}); err != nil {
		t.Fatal(err)
	}
	g.step(2)
	if g.r.PTT() {
		t.Error("still keyed after stop")
	}
	// Refused while receiving.
	g.r.SetCarrier(true)
	g.step(1)
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecAMBE}); !errors.Is(err, ErrTuneReceiving) {
		t.Errorf("play while receiving: %v", err)
	}
	g.r.SetCarrier(false)
	g.step(3)
	// An unmeasured path cannot be played.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: "nope"}); !errors.Is(err, ErrTuneNoCodec) {
		t.Errorf("play an unknown codec: %v", err)
	}
	// Results, reference, summary.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictLoud}); err != nil {
		t.Fatal(err)
	}
	st = g.e.TuneStatus()
	if st.Suggested == nil || st.Suggested.TxLevelDb != 1.5 || st.RefAnswers != 2 {
		t.Fatalf("after quiet then loud: %+v", st.Suggested)
	}
	if !st.ClearsTxOverride {
		t.Error("the status does not say the Audio tab target is in the way")
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	if g.e.Config().Station.Advanced.TxLevelDB != 0 {
		t.Fatal("something was saved before Apply")
	}
	st, err := g.e.TuneApply()
	if err != nil {
		t.Fatal(err)
	}
	a := g.e.Config().Station.Advanced
	if st.State != TuneApplied || a.TxLevelDB != 1.5 || a.TxAGCTarget != 0 || a.RxAGCTarget != 0 || a.RxLevelDB != 1 {
		t.Fatalf("after apply: %+v %+v", st.State, a)
	}
	if a.LevelTrimDB[CodecAMBE] <= 0 {
		t.Errorf("no AMBE trim saved: %v", a.LevelTrimDB)
	}
	if st.Previous == nil || st.Previous.TxAgcTargetDb != -15 || st.Previous.TxLevelDb != 0 {
		t.Fatalf("previous %+v", st.Previous)
	}
	// Undo puts it all back.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActUndo}); err != nil {
		t.Fatal(err)
	}
	a = g.e.Config().Station.Advanced
	if a.TxAGCTarget != -15 || a.TxLevelDB != 0 || len(a.LevelTrimDB) != 0 {
		t.Errorf("after undo: %+v", a)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActUndo}); !errors.Is(err, ErrTuneNoUndo) {
		t.Errorf("second undo: %v", err)
	}
}

func TestTuneApplyNeedsTheSummary(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToResults()
	if _, err := g.e.TuneApply(); !errors.Is(err, ErrTuneStep) {
		t.Errorf("apply from the results: %v", err)
	}
}

func TestTuneReferencePlaysAtTheSuggestedLevel(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToResults()
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	level := func() float64 {
		n := len(g.r.Played())
		if _, err := g.e.TuneStep(TuneAction{Action: TuneActReference, Codec: CodecULaw}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3000 && g.e.TuneStatus().Playing != ""; i++ {
			g.step(1)
		}
		var fr []audio.Frame
		for _, f := range g.r.Played()[n:] {
			if loud(f) {
				fr = append(fr, f)
			}
		}
		if len(fr) < 20 {
			t.Fatalf("the reference played %d loud frames", len(fr))
		}
		l, _, _ := audio.P56Of(fr)
		g.step(30)
		return l
	}
	before := level()
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet}); err != nil {
		t.Fatal(err)
	}
	after := level()
	if d := after - before; d < 2 || d > 4 {
		t.Errorf("the replay is %.1f dB louder after one quiet answer, want about 3", d)
	}
}

func TestTuneAbortsWhenLinkedMidSession(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToResults()
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecULaw}); err != nil {
		t.Fatal(err)
	}
	g.step(5)
	if !g.r.PTT() {
		t.Fatal("not playing")
	}
	g.sel(mode.BM, nil)
	if err := g.e.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	g.step(3)
	st := g.e.TuneStatus()
	if st.State != TuneAborted || !strings.Contains(st.Reason, "linked") {
		t.Fatalf("after linking: %+v", st)
	}
	if g.r.PTT() || st.Playing != "" {
		t.Error("the playback went on")
	}
	if len(g.e.Config().Station.Advanced.LevelTrimDB) != 0 {
		t.Error("settings changed")
	}
	if len(st.Rows) != 0 {
		t.Error("the aborted test still shows results")
	}
}

func TestTuneAbortsOnInboundCall(t *testing.T) {
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	g.fake(mode.EchoTest).Key("N1CALL", frame(100))
	g.step(2)
	st := g.e.TuneStatus()
	if st.State != TuneAborted || !strings.Contains(st.Reason, "call") {
		t.Fatalf("%+v", st)
	}
	// A new test can start once the call is over.
	g.fake(mode.EchoTest).Unkey()
	g.step(5)
	if _, err := g.e.TuneStart(); err != nil {
		t.Errorf("start after an abort: %v", err)
	}
}

func TestTuneCancelAndExpiry(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToResults()
	g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecULaw})
	g.step(3)
	if st := g.e.TuneCancel(); st.State != TuneIdle {
		t.Fatalf("after cancel %+v", st)
	}
	g.step(2)
	if g.r.PTT() {
		t.Error("keyed after cancel")
	}
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.now = g.now.Add(tuneIdleLimit + time.Minute)
	g.mu.Unlock()
	g.step(1)
	if st := g.e.TuneStatus(); st.State != TuneAborted || !strings.Contains(st.Reason, "30 minutes") {
		t.Errorf("after a long wait %+v", st)
	}
}

func TestTuneTakesAreNotSentToTheMode(t *testing.T) {
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	g.say(3*time.Second, 4000)
	if n := len(g.fake(mode.EchoTest).Sent()); n != 0 {
		t.Errorf("%d frames reached the mode", n)
	}
	// And after the test ends, RF audio goes to it again.
	g.e.TuneCancel()
	g.say(2*time.Second, 4000)
	if n := len(g.fake(mode.EchoTest).Sent()); n == 0 {
		t.Error("RF audio no longer reaches the mode")
	}
}

func TestTuneNoAGCSkipsTheReference(t *testing.T) {
	g := guidedRig(t, func(c *Config) { c.Station.Advanced.ModeAGC = bp(false) })
	g.tuneToResults()
	st, err := g.e.TuneStep(TuneAction{Action: TuneActNext})
	if err != nil || st.State != TuneSummary || st.RefAGC {
		t.Fatalf("%+v %v", st.State, err)
	}
}
