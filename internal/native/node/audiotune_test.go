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
	for _, bad := range []string{"dBov", "P.56", "AGC", "codec"} {
		for _, fr := range [][]audio.Frame{speechFrames(time.Second, 6000), speechFrames(5*time.Second, 30)} {
			if strings.Contains(judgeTake(1, fr, 0, 0, -50).Message, bad) {
				t.Errorf("a take message uses %q", bad)
			}
		}
	}
}

func TestCombineTakes(t *testing.T) {
	a, b := speechFrames(4*time.Second, 2000), speechFrames(4*time.Second, 8000) // 12 dB apart
	la, _, _ := audio.P56Of(a)
	lb, _, _ := audio.P56Of(b)
	out, avg := combineTakes([][]audio.Frame{a, b}, []float64{la, lb})
	if want := (la + lb) / 2; math.Abs(avg-want) > 1e-9 {
		t.Errorf("average %.2f, want %.2f", avg, want)
	}
	lo, _, ok := audio.P56Of(out)
	if !ok || math.Abs(lo-avg) > 1.5 {
		t.Errorf("the combined take is at %.1f dBov, want about %.1f", lo, avg)
	}
	if len(out) <= len(a)+len(b) {
		t.Error("no gap between the takes")
	}
	if got, _ := combineTakes(nil, nil); got != nil {
		t.Error("no takes gave audio")
	}
}

func TestTakeSpread(t *testing.T) {
	if v := takeSpread([]float64{-26}); v != 0 {
		t.Errorf("one take: %v", v)
	}
	if v := takeSpread([]float64{-26, -19.5}); v != 6.5 {
		t.Errorf("spread %v", v)
	}
	if v := takeSpread([]float64{-20, -26}); v != 6 {
		t.Errorf("spread is not signed: %v", v)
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
	t.Parallel()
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
	t.Parallel()
	take := speechFrames(6*time.Second, 3000)
	adv := Advanced{RadioAGC: bp(true), RxLevelDB: 2, RxAGCTarget: -10, LevelTrimDB: map[string]float64{CodecULaw: 5}}
	for _, r := range measureRows(context.Background(), take, tuneMeasureCfg{Adv: adv, AMBE: &lossyAMBE{}}) {
		if r.Codec == CodecULaw && r.TargetDb != -22+2-1 {
			t.Errorf("target %.1f, want the path target plus the offset (-21)", r.TargetDb)
		}
	}
}

func TestMeasureRowsNoVocoder(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	take := speechFrames(6*time.Second, 3000)
	rows := measureRows(context.Background(), take, tuneMeasureCfg{Adv: Advanced{RadioAGC: bp(false)}, AMBE: &lossyAMBE{db: -3}})
	for _, r := range rows {
		if r.AGC || r.TrimDb != 0 || !r.Available || r.Note == "" {
			t.Errorf("%s: %+v", r.Codec, r)
		}
	}
}

func TestMeasureRowsTrimClamped(t *testing.T) {
	t.Parallel()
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
	// Measuring runs every take down each codec path, which is slow under
	// -race on a busy CI runner, so allow well over the usual few seconds.
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		st := g.e.TuneStatus()
		if st.State == state {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.t.Fatalf("the test never reached %q: %+v", state, g.e.TuneStatus())
	return TuneStatus{}
}

// tuneToTalk starts a test, gives the verdicts in Listen and goes on to Talk.
func (g *rig) tuneToTalk(verdicts ...string) {
	g.t.Helper()
	st, err := g.e.TuneStart()
	if err != nil {
		g.t.Fatal(err)
	}
	if st.State != TuneReference {
		g.t.Fatalf("a test starts in Listen: %+v", st)
	}
	for _, v := range verdicts {
		if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: v}); err != nil {
			g.t.Fatal(err)
		}
	}
	if st, err = g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil || st.State != TuneTaking {
		g.t.Fatalf("Listen to Talk: %+v %v", st.State, err)
	}
}

// tuneTalk records two takes and waits for the results.
func (g *rig) tuneTalk() TuneStatus {
	g.t.Helper()
	g.say(4*time.Second, 4000)
	g.say(4*time.Second, 4200)
	return g.tuneWait(TuneResults)
}

// tuneToResults runs Listen and two takes and waits for the results.
func (g *rig) tuneToResults() TuneStatus {
	g.t.Helper()
	g.tuneToTalk()
	return g.tuneTalk()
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

func TestTuneTakesNeedTwoUsableAndAreAveraged(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStart(); !errors.Is(err, ErrTuneBusy) {
		t.Errorf("second start: %v", err)
	}
	// Take steps out of order are refused.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActRedo}); !errors.Is(err, ErrTuneStep) {
		t.Errorf("redo in Listen: %v", err)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	g.say(500*time.Millisecond, 4000) // a kerchunk
	st := g.e.TuneStatus()
	if len(st.Takes) != 1 || st.Takes[0].Usable || st.Takes[0].Reason != TakeShort || st.Take != 1 || st.TakesNeeded != 2 || st.State != TuneTaking {
		t.Fatalf("after a short take: %+v", st)
	}
	g.say(4*time.Second, 4000)
	st = g.e.TuneStatus()
	if st.State != TuneTaking || st.Take != 2 || usableTakes(st.Takes) != 1 {
		t.Fatalf("after one usable take: %+v", st)
	}
	// Two takes 3 dB apart used to be "agreeing", 10 dB apart "disagreeing";
	// now two usable takes are all that is needed, and it moves on.
	g.say(4*time.Second, 12000)
	st = g.tuneWait(TuneResults)
	if len(st.Takes) != 3 || len(st.Rows) != len(tuneCodecs) {
		t.Fatalf("results %+v", st)
	}
	if !st.OffMic || st.SpreadDb < 8 || st.SpreadDb > 12 {
		t.Errorf("takes 10 dB apart: offMic %v spread %.1f", st.OffMic, st.SpreadDb)
	}
	a, b := st.Takes[1].P56Db, st.Takes[2].P56Db
	if want := (a + b) / 2; math.Abs(st.InDb-want) > 1e-6 {
		t.Errorf("into the node %.2f, want the average %.2f", st.InDb, want)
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
	// Talk again keeps what was chosen in Listen and starts the takes over.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet}); !errors.Is(err, ErrTuneStep) {
		t.Errorf("answer after Listen: %v", err)
	}
	st, err := g.e.TuneStep(TuneAction{Action: TuneActRedo})
	if err != nil || st.State != TuneTaking || len(st.Takes) != 0 || st.OffMic || st.Take != 1 {
		t.Fatalf("talk again: %+v %v", st, err)
	}
}

func TestTuneTwoCloseTakesAreNotOffMic(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	g.tuneToTalk()
	g.say(4*time.Second, 4000)
	g.say(4*time.Second, 7000) // about 5 dB: no note
	st := g.tuneWait(TuneResults)
	if st.OffMic || st.SpreadDb < 3 || st.SpreadDb > 6 {
		t.Errorf("offMic %v spread %.1f", st.OffMic, st.SpreadDb)
	}
}

func TestTuneStatusShowsSpeechSoFar(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToTalk()
	g.r.SetCarrier(true)
	for _, f := range speechFrames(1500*time.Millisecond, 4000) {
		g.r.Inject(f)
		g.step(1)
	}
	st := g.e.TuneStatus()
	if !st.Recording || st.SpeechSec < 0.8 || st.SpeechSec > 1.6 || st.MinSpeechSec != 2 {
		t.Errorf("while keyed: %+v", st)
	}
	g.r.SetCarrier(false)
	g.step(3)
	st = g.e.TuneStatus()
	if st.Recording || st.SpeechSec != 0 || len(st.Takes) != 1 || st.Takes[0].Usable {
		t.Errorf("after a short take: %+v", st)
	}
}

func TestTuneGivesUpAfterEightUnusableTakes(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToTalk()
	for i := 0; i < tuneMaxAttempts; i++ {
		g.say(500*time.Millisecond, 4000)
	}
	if st := g.e.TuneStatus(); st.State != TuneFailed {
		t.Errorf("%+v", st.State)
	}
}

func TestTuneTakeIsCappedAndClippedRetried(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToTalk()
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
	t.Parallel()
	g := guidedRig(t, func(c *Config) {
		c.Station.Advanced.TxAGCTarget = -15 // an Audio tab target: Apply clears it
		c.Station.Advanced.RxLevelDB = 1
	})
	g.tuneToTalk(VerdictQuiet, VerdictLoud)
	st := g.tuneTalk()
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
	// The level chosen in Listen is the one in the results.
	if st = g.e.TuneStatus(); st.Suggested == nil || st.Suggested.TxLevelDb != 1.5 || st.RefAnswers != 2 {
		t.Fatalf("after quiet then loud: %+v", st.Suggested)
	}
	if !st.ClearsTxOverride {
		t.Error("the status does not say the Audio tab target is in the way")
	}
	// Summary.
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
	if at, err := time.Parse(time.RFC3339, a.LevelTunedAt); err != nil || at.Sub(g.e.now()) > time.Minute || g.e.now().Sub(at) > time.Minute {
		t.Errorf("levelTunedAt %q (%v)", a.LevelTunedAt, err)
	}
	if st.Previous.LevelTunedAt != "" || st.Current.LevelTunedAt != a.LevelTunedAt {
		t.Errorf("previous %+v current %+v", st.Previous, st.Current)
	}
	if st.Previous == nil || st.Previous.TxAgcTargetDb != -15 || st.Previous.TxLevelDb != 0 {
		t.Fatalf("previous %+v", st.Previous)
	}
	// Undo puts it all back.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActUndo}); err != nil {
		t.Fatal(err)
	}
	a = g.e.Config().Station.Advanced
	if a.TxAGCTarget != -15 || a.TxLevelDB != 0 || len(a.LevelTrimDB) != 0 || a.LevelTunedAt != "" {
		t.Errorf("after undo: %+v", a)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActUndo}); !errors.Is(err, ErrTuneNoUndo) {
		t.Errorf("second undo: %v", err)
	}
}

func TestTuneApplyNeedsTheSummary(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	g.tuneToResults()
	if _, err := g.e.TuneApply(); !errors.Is(err, ErrTuneStep) {
		t.Errorf("apply from the results: %v", err)
	}
}

// playedLevel plays call through the reference or a result and returns the
// P.56 level on the air.
func (g *rig) playedLevel(act TuneAction) float64 {
	g.t.Helper()
	n := len(g.r.Played())
	if _, err := g.e.TuneStep(act); err != nil {
		g.t.Fatal(err)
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
		g.t.Fatalf("%v played %d loud frames", act.Action, len(fr))
	}
	l, _, _ := audio.P56Of(fr)
	g.step(30)
	return l
}

func TestTuneListenComesFirstAndPlaysAtTheSuggestedLevel(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	if st, err := g.e.TuneStart(); err != nil || st.State != TuneReference || len(st.RefPaths) != len(tuneCodecs) {
		t.Fatalf("start: %+v %v", st, err)
	}
	// The clip can be played before anything was recorded.
	before := g.playedLevel(TuneAction{Action: TuneActReference, Codec: CodecULaw})
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet}); err != nil {
		t.Fatal(err)
	}
	after := g.playedLevel(TuneAction{Action: TuneActReference, Codec: CodecULaw})
	if d := after - before; d < 2 || d > 4 {
		t.Errorf("the replay is %.1f dB louder after one quiet answer, want about 3", d)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActReference, Codec: "nope"}); !errors.Is(err, ErrTuneNoCodec) {
		t.Errorf("an unknown path: %v", err)
	}
	// Talk and results come after; the results' Play is at the chosen level.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActReference, Codec: CodecULaw}); !errors.Is(err, ErrTuneStep) {
		t.Errorf("the clip in Talk: %v", err)
	}
	g.tuneTalk()
	hear := g.playedLevel(TuneAction{Action: TuneActPlay, Codec: CodecULaw})
	// A second, quieter result: the same take after a "loud" answer is not
	// possible now (Listen is over), so check against the suggested level.
	st := g.e.TuneStatus()
	if st.Suggested == nil || st.Suggested.TxLevelDb != 3 {
		t.Fatalf("suggested %+v", st.Suggested)
	}
	// With the chosen +3 dB and the network to radio AGC at its target
	// of -25 dBFS + 3, the take is leveled to about the same as the clip.
	if math.Abs(hear-after) > 6 {
		t.Errorf("Play in the results is at %.1f dBov, the Listen clip at %.1f", hear, after)
	}
}

func TestTuneResultsPlayUsesTheListenLevelNotTheSavedOne(t *testing.T) {
	t.Parallel()
	// The saved txLevelDb is 0 and an Audio tab target is set: Play must
	// follow what Apply will leave (the Listen choice, no Audio tab target).
	g := guidedRig(t, func(c *Config) { c.Station.Advanced.TxAGCTarget = -10 })
	g.tuneToTalk(VerdictLoud)
	g.tuneTalk()
	quiet := g.playedLevel(TuneAction{Action: TuneActPlay, Codec: CodecULaw})
	g2 := guidedRig(t, func(c *Config) { c.Station.Advanced.TxAGCTarget = -10 })
	g2.tuneToTalk(VerdictQuiet)
	g2.tuneTalk()
	loudL := g2.playedLevel(TuneAction{Action: TuneActPlay, Codec: CodecULaw})
	if d := loudL - quiet; d < 5 || d > 7 {
		t.Errorf("a +3 dB and a -3 dB choice play %.1f dB apart, want 6", d)
	}
}

func TestTuneAbortsWhenLinkedMidSession(t *testing.T) {
	t.Parallel()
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

func TestTuneCancel(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	g.tuneToResults()
	g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecULaw})
	g.step(3)
	if st := g.e.TuneCancel(); st.State != TuneIdle {
		t.Fatalf("after cancel %+v", st)
	}
	if g.e.Status().Radio.TuneRunning {
		t.Error("the status still says a test runs")
	}
	g.step(2)
	if g.r.PTT() {
		t.Error("keyed after cancel")
	}
}

func TestTuneIdleLimitIsFiveMinutes(t *testing.T) {
	if tuneIdleLimit != 5*time.Minute {
		t.Fatalf("the idle limit is %v", tuneIdleLimit)
	}
	g := guidedRig(t, nil)
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	if !g.e.Status().Radio.TuneRunning {
		t.Error("the status does not say a test runs")
	}
	g.mu.Lock()
	g.now = g.now.Add(tuneIdleLimit - time.Minute)
	g.mu.Unlock()
	g.step(1)
	if st := g.e.TuneStatus(); st.State != TuneReference {
		t.Fatalf("stopped after 4 minutes: %+v", st.State)
	}
	// A step is activity.
	g.e.TuneStep(TuneAction{Action: TuneActStop})
	g.mu.Lock()
	g.now = g.now.Add(tuneIdleLimit - time.Minute)
	g.mu.Unlock()
	g.step(1)
	if st := g.e.TuneStatus(); st.State != TuneReference {
		t.Fatalf("stopped although the user was active: %+v", st.State)
	}
	g.mu.Lock()
	g.now = g.now.Add(2 * time.Minute)
	g.mu.Unlock()
	g.step(1)
	if st := g.e.TuneStatus(); st.State != TuneAborted || !strings.Contains(st.Reason, "5 minutes") {
		t.Errorf("after a long wait %+v", st)
	}
	if g.e.Status().Radio.TuneRunning {
		t.Error("the status still says a test runs")
	}
}

// What the radio hears is held back from the mode only while a take is waited
// for or recorded, and while the test plays on the radio.
func TestTuneForwardsToTheModeExceptWhileTakingOrPlaying(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, nil)
	sent := func() int { return len(g.fake(mode.EchoTest).Sent()) }

	// Listen: the mode hears the radio as usual.
	if _, err := g.e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	g.say(2*time.Second, 4000)
	n0 := sent()
	if n0 == 0 {
		t.Fatal("RF audio is held back in Listen")
	}
	// Talk: held back, takes recorded.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	g.say(4*time.Second, 4000)
	if sent() != n0 {
		t.Errorf("%d frames reached the mode while a take was recorded", sent()-n0)
	}
	if len(g.e.TuneStatus().Takes) != 1 {
		t.Error("the take was not recorded")
	}
	g.say(4*time.Second, 4000)
	g.tuneWait(TuneResults)
	// Results: forwarded again.
	g.say(2*time.Second, 4000)
	g.step(50) // the mode's own tail
	n1 := sent()
	if n1 == n0 {
		t.Error("RF audio is held back in the results")
	}
	// Playing on the radio: held back (the playback itself ends when the
	// radio starts receiving).
	blocked := func() bool {
		g.e.mu.Lock()
		defer g.e.mu.Unlock()
		return g.e.tuneBlocksRF()
	}
	if blocked() {
		t.Error("held back in the results")
	}
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActPlay, Codec: CodecULaw}); err != nil {
		t.Fatal(err)
	}
	if !blocked() {
		t.Error("not held back while the test plays")
	}
	g.e.TuneStep(TuneAction{Action: TuneActStop})
	g.step(5)
	if blocked() {
		t.Error("still held back after stop")
	}
	// Summary: forwarded.
	if _, err := g.e.TuneStep(TuneAction{Action: TuneActNext}); err != nil {
		t.Fatal(err)
	}
	g.say(2*time.Second, 4000)
	if sent() == n1 {
		t.Error("RF audio is held back in the summary")
	}
}

func TestTuneTakesAreNotSentToTheModeAndAfterCancelTheyAre(t *testing.T) {
	g := guidedRig(t, nil)
	g.tuneToTalk()
	g.say(3*time.Second, 4000)
	if n := len(g.fake(mode.EchoTest).Sent()); n != 0 {
		t.Errorf("%d frames reached the mode", n)
	}
	g.e.TuneCancel()
	g.say(2*time.Second, 4000)
	if n := len(g.fake(mode.EchoTest).Sent()); n == 0 {
		t.Error("RF audio no longer reaches the mode")
	}
}

func TestTuneNoAGCSkipsListen(t *testing.T) {
	t.Parallel()
	g := guidedRig(t, func(c *Config) { c.Station.Advanced.ModeAGC = bp(false) })
	st, err := g.e.TuneStart()
	if err != nil || st.State != TuneTaking || st.RefAGC {
		t.Fatalf("%+v %v", st.State, err)
	}
	g.tuneTalk()
	st, err = g.e.TuneStep(TuneAction{Action: TuneActNext})
	if err != nil || st.State != TuneSummary {
		t.Fatalf("%+v %v", st.State, err)
	}
}

func TestLevelTunedAtIsValidated(t *testing.T) {
	c := guidedRig(t, nil).e.Config()
	c.Station.Advanced.LevelTunedAt = "2026-12-02T10:00:00Z"
	if err := c.Validate(); err != nil {
		t.Errorf("a good time: %v", err)
	}
	c.Station.Advanced.LevelTunedAt = "yesterday"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "levelTunedAt") {
		t.Errorf("a bad time: %v", err)
	}
}
