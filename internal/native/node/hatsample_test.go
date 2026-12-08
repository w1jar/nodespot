package node

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// sampleRF is a tapRF that can announce and report its slots, as
// rf.Endpoint does.
type sampleRF struct {
	tapRF
	amu   sync.Mutex
	anns  []rf.Announcement
	state rf.State      // what Status reports for every slot
	hold  chan struct{} // Announce waits for this (or ctx) when set
}

func (r *sampleRF) Announce(ctx context.Context, a rf.Announcement) error {
	if r.hold != nil {
		select {
		case <-r.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.amu.Lock()
	r.anns = append(r.anns, a)
	r.amu.Unlock()
	return nil
}

func (r *sampleRF) played() []rf.Announcement {
	r.amu.Lock()
	defer r.amu.Unlock()
	return append([]rf.Announcement(nil), r.anns...)
}

func (r *sampleRF) Status() []rf.SlotStatus {
	r.amu.Lock()
	defer r.amu.Unlock()
	st := r.state
	if st == "" {
		st = rf.StateIdle
	}
	return []rf.SlotStatus{{Slot: 2, State: st}}
}

// sampleAMBE decodes like toneAMBE (for the probe) and encodes like numberAMBE.
type sampleAMBE struct{ flipAMBE }

func (*sampleAMBE) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return numberAMBE{}.Encode(ctx, pcm)
}

// hatSampleEngine is a DMR hat engine whose RF endpoint can announce, with
// the station's DMR ID set, the leveler on and transmit allowed (set and mc
// change the config and the modem settings).
func hatSampleEngine(t *testing.T, voc vocoder.AMBE, set func(*Config), mcSet func(*MMDVMConfig)) (*Engine, *sampleRF) {
	t.Helper()
	cfg := quietConfig()
	cfg.Station.DMRID = 1234567
	delete(cfg.Modes, mode.BM) // the guided test's Apply validates the config
	if set != nil {
		set(cfg)
	}
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	if mcSet != nil {
		mcSet(mc)
	}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r := &sampleRF{tapRF: tapRF{slotRF: slotRF{slots: []int{2}}}}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: r, Log: hatTestLog, Now: time.Now, StateDir: hatTestState,
		AMBE: voc, Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return nil, errors.New("no modes") }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	r.meter = e.hatLvl
	return e, r
}

func TestLevelerTargetResolved(t *testing.T) {
	if got := (&MMDVMConfig{}).Resolved().LevelerTargetDb; got != DefaultLevelerTargetDb || DefaultLevelerTargetDb != -38 {
		t.Errorf("default %d", got)
	}
	if HatCheckTargetDb != -38 {
		t.Errorf("the check's target is %v", HatCheckTargetDb)
	}
}

// The leveler's target loudness comes from the setting: the follower's
// target (and so the limiter's reference) and the start from memory follow
// it, live. The radio level check's target for your own transmissions does not.
func TestHatLevelerUsesTarget(t *testing.T) {
	v := &sampleAMBE{}
	e, r := hatSampleEngine(t, v, nil, func(mc *MMDVMConfig) { mc.LevelerTargetDb = ip(-33) })
	m := r.meter
	if h := e.HatLevelNow(); h.LevelerTargetDb != -33 || h.TargetDb != HatCheckTargetDb {
		t.Fatalf("at start: leveler %v, check %v", h.LevelerTargetDb, h.TargetDb)
	}
	m.mu.Lock()
	m.mem.update(dmrKey(7654321), -42)
	m.mu.Unlock()
	start := func(call uint64) rf.FollowBegin {
		return m.followBegin(rf.LevelStart{Slot: 2, Call: call, Mode: mode.BM, SrcID: 7654321})
	}
	if b := start(1); !b.Follow || !b.Known || b.Db != 6 || b.Params.TargetDb != -33 { // -33 - -42 = 9, at most +6
		t.Errorf("at -33: %+v", b)
	}
	c := e.Config()
	c.Station.Radio.MMDVM.LevelerTargetDb = ip(-44)
	e.applyModemTimers(c)
	if b := start(2); b.Db != -2 || b.Params.TargetDb != -44 {
		t.Errorf("at -44: %+v", b)
	}
	if v, _ := memGet(m, 7654321); v != -42 {
		t.Errorf("the memory changed with the target: %v", v)
	}
	if h := e.HatLevelNow(); h.LevelerTargetDb != -44 || h.TargetDb != HatCheckTargetDb {
		t.Errorf("after: leveler %v, check %v", h.LevelerTargetDb, h.TargetDb)
	}
	// A new station starts held, then follows the target.
	if b := m.followBegin(rf.LevelStart{Slot: 2, Call: 3, Mode: mode.BM, SrcID: 7000001}); !b.Hold || b.Params.TargetDb != -44 {
		t.Errorf("a new station: %+v", b)
	}
	if d := m.par.desired(-50); d != 6 {
		t.Errorf("desired %v", d)
	}
}

func TestHatTuneNext(t *testing.T) {
	type s = HatTuneSettings
	for _, c := range []struct {
		cur     s
		verdict string
		answers int
		want    s
		moved   bool
	}{
		{s{-38, 0, 0}, VerdictQuiet, 0, s{-35, 0, 0}, true},
		{s{-35, 0, 0}, VerdictQuiet, 1, s{-34, 0, 0}, true},
		{s{-31, 0, 0}, VerdictQuiet, 0, s{-30, 0, 0}, true},  // at most -30
		{s{-30, 0, 0}, VerdictQuiet, 2, s{-30, 0, 0}, false}, // the loudest
		{s{-30, -6, 0}, VerdictQuiet, 0, s{-30, -3, 0}, true},
		{s{-31, -6, 0}, VerdictQuiet, 0, s{-30, -4, 0}, true}, // the rest of the step takes back volume
		{s{-38, -2, 0}, VerdictQuiet, 0, s{-35, -2, 0}, true}, // the target first
		{s{-35, 0, 0}, VerdictLoud, 0, s{-38, 0, 0}, true},
		{s{-36, 0, 0}, VerdictLoud, 0, s{-38, -1, 0}, true}, // to -38, then the volume
		{s{-38, 0, 0}, VerdictLoud, 0, s{-38, -3, 0}, true},
		{s{-38, -3, 0}, VerdictLoud, 1, s{-38, -4, 0}, true},
		{s{-38, -24, 0}, VerdictLoud, 1, s{-38, -24, 0}, false}, // the quietest
		{s{-38, -23, 0}, VerdictLoud, 0, s{-38, -24, 0}, true},
		{s{-42, 0, 0}, VerdictLoud, 0, s{-42, -3, 0}, true}, // a lower target set by hand stays
		{s{-38, 0, 0}, VerdictComfortable, 0, s{-38, 0, 0}, false},
	} {
		got, moved := hatTuneNext(c.cur, c.verdict, c.answers)
		if got != c.want || moved != c.moved {
			t.Errorf("%+v %s (%d answers): %+v %v, want %+v %v", c.cur, c.verdict, c.answers, got, moved, c.want, c.moved)
		}
	}
}

// Play sample is refused, with the reason, without the vocoder, with
// transmit off, with no DMR ID to call and with the slot busy.
func TestHatSampleRefusals(t *testing.T) {
	sampleCode := func(e *Engine) string {
		if b := e.HatLevelFull().SampleBlocker; b != nil {
			return b.Code
		}
		return ""
	}
	t.Run("tx", func(t *testing.T) {
		e, r := hatSampleEngine(t, &sampleAMBE{}, nil, func(mc *MMDVMConfig) { mc.TXHold = true })
		if c := sampleCode(e); c != HatSampleTX {
			t.Errorf("blocker %q", c)
		}
		if _, err := e.HatSample(); err == nil || err.Error() != HatSampleTXMsg(TXOffHold) {
			t.Errorf("err %v", err)
		}
		if len(r.played()) != 0 {
			t.Error("played")
		}
	})
	t.Run("vocoder", func(t *testing.T) {
		v := &sampleAMBE{}
		v.down.Store(true)
		e, _ := hatSampleEngine(t, v, nil, nil)
		hatWait(t, "the vocoder missing", func() bool { return e.HatLevelNow().VocoderMissing })
		if c := sampleCode(e); c != HatSampleVocoder {
			t.Errorf("blocker %q", c)
		}
		if _, err := e.HatSample(); err == nil || err.Error() != HatSampleVocoderMsg {
			t.Errorf("err %v", err)
		}
	})
	t.Run("busy", func(t *testing.T) {
		e, r := hatSampleEngine(t, &sampleAMBE{}, nil, nil)
		r.amu.Lock()
		r.state = rf.StateNet
		r.amu.Unlock()
		if c := sampleCode(e); c != HatSampleBusy {
			t.Errorf("blocker %q", c)
		}
		if _, err := e.HatSample(); err == nil || err.Error() != HatSampleBusyMsg {
			t.Errorf("err %v", err)
		}
	})
	t.Run("no-call", func(t *testing.T) {
		e, _ := hatSampleEngine(t, &sampleAMBE{}, func(c *Config) { c.Station.DMRID = 0 }, nil)
		if c := sampleCode(e); c != HatSampleNoCall {
			t.Errorf("blocker %q", c)
		}
	})
	t.Run("no-hat", func(t *testing.T) {
		e, _ := hatMeterEngine(t, &toneAMBE{}, nil) // its RF endpoint cannot announce
		if c := sampleCode(e); c != HatSampleNoHat {
			t.Errorf("blocker %q", c)
		}
	})
}

// Play sample sends the reference clip as a private call to the station on
// the radio slot; a second Play while it plays is refused, and Stop stops it.
func TestHatSamplePlays(t *testing.T) {
	e, r := hatSampleEngine(t, &sampleAMBE{}, nil, nil)
	if b := e.HatLevelFull().SampleBlocker; b != nil {
		t.Fatalf("blocker %+v", b)
	}
	r.hold = make(chan struct{})
	h, err := e.HatSample()
	if err != nil || !h.SamplePlaying {
		t.Fatalf("play: %v %+v", err, h)
	}
	if _, err := e.HatSample(); err == nil || err.Error() != HatSamplePlayingMsg {
		t.Errorf("a second play: %v", err)
	}
	if _, err := e.HatSampleStop(); err != nil {
		t.Errorf("stop: %v", err)
	}
	hatWait(t, "the sample to stop", func() bool { return !e.HatLevelFull().SamplePlaying })
	if _, err := e.HatSampleStop(); !errors.Is(err, ErrHatSampleNone) {
		t.Errorf("stop with nothing playing: %v", err)
	}
	close(r.hold)
	if _, err := e.HatSample(); err != nil {
		t.Fatal(err)
	}
	hatWait(t, "the sample", func() bool { return len(r.played()) == 1 })
	a := r.played()[0]
	if a.Slot != 2 || a.Dst != 1234567 || !a.Private || len(a.Frames) < 100 {
		t.Errorf("sent %+v (%d frames)", a.Slot, len(a.Frames))
	}
	if h := e.HatLevelFull(); h.SampleError != "" {
		t.Errorf("error %q", h.SampleError)
	}
}

// The guided test of a hat: in Listen Too quiet raises the target (3 dB, then
// 1 dB) and plays the sample again, Too loud lowers it to -38 and then the
// Radio volume; Talk and Results measure the radio and suggest the outgoing
// level; Apply saves all three in one write, Undo puts them back.
func TestHatGuidedListen(t *testing.T) {
	e, r := hatSampleEngine(t, &sampleAMBE{}, nil, nil)
	if b := e.TuneStatus().Blocker; b != nil {
		t.Fatalf("blocker %+v", b)
	}
	st, err := e.TuneStart()
	if err != nil || !st.Hat || st.State != TuneReference || st.HatSuggested == nil || *st.HatSuggested != (HatTuneSettings{-38, 0, 0}) {
		t.Fatalf("start: %v %+v", err, st)
	}
	if !e.Status().Radio.TuneRunning {
		t.Error("the banner does not show")
	}
	step := func(a TuneAction) TuneStatus {
		t.Helper()
		st, err := e.TuneStep(a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		return st
	}
	answer := func(v string) TuneStatus { return step(TuneAction{Action: TuneActAnswer, Verdict: v}) }
	step(TuneAction{Action: TuneActReference})
	hatWait(t, "the sample", func() bool { return len(r.played()) == 1 })
	if st := answer(VerdictQuiet); *st.HatSuggested != (HatTuneSettings{-35, 0, 0}) || st.RefStepDb != 1 {
		t.Errorf("quiet: %+v", st.HatSuggested)
	}
	hatWait(t, "the sample again", func() bool { return len(r.played()) == 2 })
	if st := answer(VerdictQuiet); *st.HatSuggested != (HatTuneSettings{-34, 0, 0}) {
		t.Errorf("quiet again: %+v", st.HatSuggested)
	}
	for range 4 {
		answer(VerdictLoud)
	}
	if st := answer(VerdictLoud); *st.HatSuggested != (HatTuneSettings{-38, -1, 0}) {
		t.Errorf("loud past -38: %+v", st.HatSuggested)
	}
	st = answer(VerdictComfortable)
	if !st.RefComfort {
		t.Error("not comfortable")
	}
	if _, err := e.TuneApply(); !errors.Is(err, ErrTuneStep) {
		t.Errorf("apply before the summary: %v", err)
	}
	if st := step(TuneAction{Action: TuneActNext}); st.State != TuneTaking || st.TakesNeeded != HatOutTakesMin || len(st.Takes) != 0 {
		t.Errorf("talk: %+v", st)
	}
	if _, err := e.TuneApply(); !errors.Is(err, ErrTuneStep) {
		t.Errorf("apply during Talk: %v", err)
	}
	if _, err := e.TuneStep(TuneAction{Action: TuneActNext}); !errors.Is(err, ErrTuneStep) {
		t.Errorf("next during Talk: %v", err)
	}
	// Three takes of the radio at about -41.4 dBov: Results, with the outgoing level.
	for i := range 3 {
		before := len(e.TuneStatus().Takes)
		r.call(uint64(i+1), 150, 4, true)
		hatWait(t, "a take", func() bool { return len(e.TuneStatus().Takes) == before+1 })
	}
	// A take is counted before hatTuneTaken moves Talk to Results, so the
	// count alone does not mean the step has been reached.
	hatWait(t, "the results", func() bool { return e.TuneStatus().State == TuneResults })
	st = e.TuneStatus()
	if st.State != TuneResults || st.HatOut == nil || st.HatOut.SuggestDb <= 0 || st.HatSuggested.OutLevelDb != st.HatOut.SuggestDb || !st.Parrot && st.Notice == "" {
		t.Fatalf("results: %+v", st)
	}
	out := st.HatOut.SuggestDb
	if st.Takes[0].N != 1 || !st.Takes[0].Usable {
		t.Errorf("takes %+v", st.Takes)
	}
	// Talk again clears the takes and the suggestion.
	st = step(TuneAction{Action: TuneActRedo})
	if st.State != TuneTaking || len(st.Takes) != 0 || st.HatSuggested.OutLevelDb != 0 {
		t.Fatalf("talk again: %+v", st)
	}
	for i := range 3 {
		before := len(e.TuneStatus().Takes)
		r.call(uint64(10+i), 150, 4, true)
		hatWait(t, "a take", func() bool { return len(e.TuneStatus().Takes) == before+1 })
	}
	// A take is counted before hatTuneTaken moves Talk to Results, so the
	// count alone does not mean the step has been reached.
	hatWait(t, "the results", func() bool { return e.TuneStatus().State == TuneResults })
	if st := step(TuneAction{Action: TuneActNext}); st.State != TuneSummary || *st.HatSuggested != (HatTuneSettings{-38, -1, out}) {
		t.Fatalf("summary: %+v", st)
	}
	st, err = e.TuneApply()
	if err != nil || st.State != TuneApplied || *st.HatCurrent != (HatTuneSettings{-38, -1, out}) || *st.HatPrevious != (HatTuneSettings{-38, 0, 0}) {
		t.Fatalf("apply: %v %+v", err, st)
	}
	if mc := e.Config().Station.Radio.MMDVM; mc.LevelerTargetDb != nil || mc.VoiceLevelDb == nil || *mc.VoiceLevelDb != -1 || mc.OutLevelDb == nil || *mc.OutLevelDb != out {
		t.Errorf("saved %+v", mc)
	}
	st = step(TuneAction{Action: TuneActUndo})
	if !st.Undone || *st.HatCurrent != (HatTuneSettings{-38, 0, 0}) {
		t.Errorf("undo: %+v", st)
	}
	if mc := e.Config().Station.Radio.MMDVM; mc.VoiceLevelDb != nil || mc.OutLevelDb != nil {
		t.Errorf("undo kept the volume or outgoing level: %+v", mc)
	}
	if st := e.TuneCancel(); st.State != TuneIdle || e.Status().Radio.TuneRunning {
		t.Errorf("cancel: %+v", st)
	}
}

// Louder applies the target live; at the top the answer says so.
func TestHatGuidedListenTopAndApply(t *testing.T) {
	e, r := hatSampleEngine(t, &sampleAMBE{}, nil, func(mc *MMDVMConfig) { mc.LevelerTargetDb = ip(-31) })
	if _, err := e.TuneStart(); err != nil {
		t.Fatal(err)
	}
	st, _ := e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet})
	if *st.HatSuggested != (HatTuneSettings{-30, 0, 0}) || st.RefEdge != "" {
		t.Errorf("quiet: %+v %q", st.HatSuggested, st.RefEdge)
	}
	st, _ = e.TuneStep(TuneAction{Action: TuneActAnswer, Verdict: VerdictQuiet})
	if st.RefEdge != HatTuneLoudest {
		t.Errorf("edge %q", st.RefEdge)
	}
	hatWait(t, "the sample", func() bool { return len(r.played()) >= 1 })
	e.TuneStep(TuneAction{Action: TuneActNext})
	for i := range 3 {
		r.call(uint64(i+1), 150, 4, true)
		hatWait(t, "a take", func() bool { return len(e.TuneStatus().Takes) == i+1 || e.TuneStatus().State == TuneResults })
	}
	hatWait(t, "the results", func() bool { return e.TuneStatus().State == TuneResults })
	e.TuneStep(TuneAction{Action: TuneActNext})
	if _, err := e.TuneApply(); err != nil {
		t.Fatal(err)
	}
	if h := e.HatLevelNow(); h.LevelerTargetDb != -30 {
		t.Errorf("not applied live: %v", h.LevelerTargetDb)
	}
}

// The guided test needs the leveler on, and stops when left alone.
func TestHatGuidedListenBlockedAndIdle(t *testing.T) {
	e, _ := hatSampleEngine(t, &sampleAMBE{}, nil, func(mc *MMDVMConfig) { mc.LevelerOn = bp(false) })
	if b := e.TuneStatus().Blocker; b == nil || b.Code != HatTuneLeveler {
		t.Errorf("blocker %+v", b)
	}
	if _, err := e.TuneStart(); err == nil || !strings.Contains(err.Error(), "leveler") {
		t.Errorf("start: %v", err)
	}
	e2, _ := hatSampleEngine(t, &sampleAMBE{}, nil, func(mc *MMDVMConfig) { mc.TXHold = true })
	if b := e2.TuneStatus().Blocker; b == nil || b.Code != HatSampleTX {
		t.Errorf("blocker %+v", b)
	}
	e3, _ := hatSampleEngine(t, &sampleAMBE{}, nil, nil)
	if _, err := e3.TuneStart(); err != nil {
		t.Fatal(err)
	}
	e3.mu.Lock()
	e3.sx.tune.lastAct = time.Now().Add(-tuneIdleLimit - time.Second)
	e3.tuneTick(time.Now(), nil)
	st := e3.tuneStatusLocked()
	e3.mu.Unlock()
	if st.State != TuneAborted || !strings.Contains(st.Reason, "5 minutes") {
		t.Errorf("idle: %+v", st)
	}
}

// Cancel and an abandoned test put the mode back that was active before Talk.
func TestHatGuidedTalkRestoresMode(t *testing.T) {
	e, _, _ := outTuneEngine(t, mode.AllStar, nil)
	// Talk is started directly: this engine's RF endpoint cannot play the sample.
	e.mu.Lock()
	e.hatTuneStartLocked()
	e.sx.tune.state = TuneTaking
	e.mu.Unlock()
	e.hatTalkStart()
	if outActive(e) != mode.EchoTest || !e.TuneStatus().Parrot {
		t.Fatalf("active %q parrot %v", outActive(e), e.TuneStatus().Parrot)
	}
	e.TuneCancel()
	if outActive(e) != mode.AllStar {
		t.Errorf("after Cancel: %q", outActive(e))
	}
	e.mu.Lock()
	e.hatTuneStartLocked()
	e.sx.tune.state = TuneTaking
	e.mu.Unlock()
	e.hatTalkStart()
	e.mu.Lock()
	e.sx.tune.lastAct = time.Now().Add(-tuneIdleLimit - time.Second)
	e.tuneTick(time.Now(), nil)
	e.mu.Unlock()
	hatWait(t, "the mode back", func() bool { return outActive(e) == mode.AllStar })
	if st := e.TuneStatus(); st.State != TuneAborted {
		t.Errorf("state %s", st.State)
	}
}
