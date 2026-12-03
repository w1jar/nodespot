package node

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// toneAMBE is a vocoder whose frames carry a tone: Decode makes a 440 Hz sine
// of amplitude b[0]*100, continuous across frames by the number in b[1:3].
// Encode is not used.
type toneAMBE struct {
	delay time.Duration // Decode waits this long (or for ctx)
	block bool          // Decode waits for ctx only
	err   error
	mu    sync.Mutex
	calls int
}

func (v *toneAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return [vocoder.AMBEBytes]byte{}, errors.New("not used")
}

func (v *toneAMBE) Decode(ctx context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	v.mu.Lock()
	v.calls++
	v.mu.Unlock()
	var pcm [vocoder.PCMSamples]int16
	if v.block {
		<-ctx.Done()
		return pcm, ctx.Err()
	}
	if v.delay > 0 {
		select {
		case <-time.After(v.delay):
		case <-ctx.Done():
			return pcm, ctx.Err()
		}
	}
	if v.err != nil {
		return pcm, v.err
	}
	amp := float64(b[0]) * 100
	base := int(b[1])<<8 | int(b[2])
	for i := range pcm {
		pcm[i] = int16(amp * math.Sin(2*math.Pi*440*float64(base*vocoder.PCMSamples+i)/8000))
	}
	return pcm, nil
}

// toneDb is the level of a sine of amplitude a, dBov (its RMS against full scale).
func toneDb(a float64) float64 { return 20 * math.Log10(a/math.Sqrt2/32768) }

// tapRF is an RF endpoint that has a tap, for the engine to link to.
type tapRF struct {
	slotRF
	mu    sync.Mutex
	tap   func(rf.TapEvent)
	ntap  func(rf.NetTapEvent)
	lvl   func(rf.LevelRequest) float64
	meter *hatMeter
	b4    byte // byte 4 of every frame sent (bit 36 is the low bit of the gain index)
	tg    uint32
}

func (r *tapRF) SetLeveler(f func(rf.LevelRequest) float64) { r.mu.Lock(); r.lvl = f; r.mu.Unlock() }

func (r *tapRF) SetNetTap(f func(rf.NetTapEvent)) { r.mu.Lock(); r.ntap = f; r.mu.Unlock() }

// netCall sends a call of another station (src) of n frames of amplitude amp
// (in 100s) on slot 2, then its end; radioID is the radio's last source ID.
func (r *tapRF) netCall(id uint64, src, radioID uint32, n int, amp byte) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	for i := range n {
		for len(r.meter.netJobs) > hatQueue/2 {
			time.Sleep(time.Millisecond)
		}
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, TG: r.tg, RadioID: radioID, Frame: [7]byte{amp, byte(i >> 8), byte(i), 0, r.b4}})
	}
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, End: true})
}

// othersCallsN waits until the others' median covers n calls.
func othersCallsN(t *testing.T, e *Engine, n int) {
	t.Helper()
	hatWait(t, "other stations' calls", func() bool { return e.HatLevelNow().OthersCalls == n })
}

func (r *tapRF) SetTap(f func(rf.TapEvent)) { r.mu.Lock(); r.tap = f; r.mu.Unlock() }
func (r *tapRF) send(ev rf.TapEvent) {
	r.mu.Lock()
	f := r.tap
	r.mu.Unlock()
	f(ev)
}

// call sends a call of n frames of amplitude amp (in 100s) on slot 2, then its end.
func (r *tapRF) call(id uint64, n int, amp byte, end bool) { r.callPaced(id, n, amp, end, true) }

// callPaced is call; paced waits for the worker to keep up, as a radio's 50
// frames a second let it, so nothing is dropped.
func (r *tapRF) callPaced(id uint64, n int, amp byte, end, paced bool) {
	for i := range n {
		for paced && len(r.meter.jobs) > hatQueue/2 {
			time.Sleep(time.Millisecond)
		}
		r.send(rf.TapEvent{Slot: 2, Call: id, SrcID: 1234567, Frame: [7]byte{amp, byte(i >> 8), byte(i), 0, r.b4}})
	}
	if end {
		r.send(rf.TapEvent{Slot: 2, Call: id, SrcID: 1234567, End: true})
	}
}

func hatMeterEngine(t *testing.T, voc vocoder.AMBE, set func(*Config)) (*Engine, *tapRF) {
	t.Helper()
	cfg := quietConfig()
	if set != nil {
		set(cfg)
	}
	mc := &MMDVMConfig{RXFreqHz: 441000000, LevelerOn: bp(false)} // most tests start with the leveler off
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r := &tapRF{slotRF: slotRF{slots: []int{2}}}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: r, Now: time.Now,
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

func hatWait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func hatHistoryLen(e *Engine) int { return len(e.HatLevelNow().History) }

func TestHatVerdict(t *testing.T) {
	for _, c := range []struct {
		d    float64
		want string
	}{{0, HatOK}, {3, HatOK}, {-3, HatOK}, {3.1, HatHot}, {12, HatHot}, {-3.1, HatQuiet}, {-20, HatQuiet}} {
		if got := HatVerdict(c.d); got != c.want {
			t.Errorf("HatVerdict(%v) = %s, want %s", c.d, got, c.want)
		}
	}
}

func TestHatTrend(t *testing.T) {
	h, q, o := HatHot, HatQuiet, HatOK
	for _, c := range []struct {
		v    []string
		want string
	}{
		{nil, ""}, {[]string{h, h}, ""}, {[]string{h, h, h}, HatHot}, {[]string{q, q, q}, HatQuiet},
		{[]string{h, h, o}, ""}, {[]string{h, q, h}, ""}, {[]string{o, o, o}, ""},
		{[]string{o, h, h, h}, HatHot}, {[]string{h, h, h, o}, ""}, {[]string{h, h, h, h, q, q, q}, HatQuiet},
	} {
		if got := HatTrend(c.v); got != c.want {
			t.Errorf("HatTrend(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

// A hot radio is measured through the vocoder: the last transmission is
// summarized from the decoded audio, marked dmr, and judged against the
// reference (here the default).
func TestHatMeasureHot(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.call(1, 150, 40, true) // 3 s of a tone of amplitude 4000
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	lx := e.InputLevel().LastRx
	want := toneDb(4000)
	if lx == nil || lx.Source != audio.SourceDMR || math.Abs(lx.P56Db-want) > 1 || lx.P56OutDb != lx.P56Db {
		t.Fatalf("lastRx %+v, want about %.1f dBov", lx, want)
	}
	if st := e.Status(); st.Radio.LastRx == nil || st.Radio.LastRx.Source != "dmr" {
		t.Errorf("status lastRx %+v", st.Radio.LastRx)
	}
	h := e.HatLevelNow()
	if h.TargetDb != HatDefaultRefDb || h.OthersDb != 0 || h.OthersCalls != 0 || h.LevelerOn || h.OKDb != 3 || h.MinSpeechSec != 2 || h.Vocoder != "ok" {
		t.Errorf("hat %+v", h)
	}
	res := h.History[0]
	if res.Verdict != HatHot || math.Abs(res.DeltaDb-(want+38)) > 1 || res.SpeechSec < 2.5 || h.Trend != "" {
		t.Errorf("result %+v trend %q", res, h.Trend)
	}
	// Three hot transmissions in a row raise the trend, in the status too.
	r.call(2, 150, 40, true)
	r.call(3, 150, 40, true)
	hatWait(t, "three results", func() bool { return hatHistoryLen(e) == 3 })
	if tr := e.HatLevelNow().Trend; tr != HatHot {
		t.Errorf("trend %q", tr)
	}
	if st := e.Status(); st.Radio.HatTrend != HatHot {
		t.Errorf("status trend %q", st.Radio.HatTrend)
	}
	// A good one clears it.
	r.call(4, 150, 5, true) // amplitude 500: about -39 dBov, near the default reference
	hatWait(t, "four results", func() bool { return hatHistoryLen(e) == 4 })
	h = e.HatLevelNow()
	if h.History[0].Verdict != HatOK || h.Trend != "" || e.Status().Radio.HatTrend != "" {
		t.Errorf("after a good one: %+v", h)
	}
}

func TestHatQuietAndHistoryLimit(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	for i := range HatHistoryN + 2 {
		r.call(uint64(i+1), 150, 2, true) // amplitude 200: about -47 dBov
	}
	hatWait(t, "the history to fill", func() bool { return hatHistoryLen(e) == HatHistoryN })
	time.Sleep(50 * time.Millisecond)
	h := e.HatLevelNow()
	if len(h.History) != HatHistoryN || h.History[0].Verdict != HatQuiet || h.Trend != HatQuiet {
		t.Errorf("hat %+v", h)
	}
	if !h.History[0].At.After(h.History[1].At) && !h.History[0].At.Equal(h.History[1].At) {
		t.Error("history is not newest first")
	}
}

// A call shorter than two seconds of speech is the last transmission (when it
// has half a second) but not a result.
func TestHatShortCall(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.call(1, 15, 40, true) // 0.3 s: not even a last transmission
	r.call(2, 75, 40, true) // 1.5 s
	hatWait(t, "last transmission", func() bool { return e.InputLevel().LastRx != nil })
	if h := e.HatLevelNow(); len(h.History) != 0 || h.Trend != "" {
		t.Errorf("hat %+v", h)
	}
}

// The target is fixed at HatDefaultRefDb: the median of other stations (and
// the Audio tab's target) is shown for comparison and judges nothing, even
// with hot radios in it.
func TestHatFixedTarget(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, func(c *Config) { c.Station.Advanced.RxAGCTarget = -30 })
	if h := e.HatLevelNow(); h.OthersDb != 0 || h.OthersCalls != 0 || h.TargetDb != -38 {
		t.Fatalf("start %+v", h)
	}
	r.netCall(1, 111, 999, 150, 20) // about -27: hot radios
	r.netCall(2, 112, 999, 150, 20)
	r.netCall(3, 113, 999, 150, 5) // about -39
	othersCallsN(t, e, 3)
	h := e.HatLevelNow()
	if h.TargetDb != -38 || h.OthersCalls != 3 || math.Abs(h.OthersDb-toneDb(2000)) > 1 {
		t.Fatalf("three calls: %+v (median is a -27 call, the target stays -38)", h)
	}
	// A call as loud as the median is too loud against the fixed target.
	r.call(10, 150, 20, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	if res := e.HatLevelNow().History[0]; res.Verdict != HatHot || math.Abs(res.DeltaDb-(toneDb(2000)+38)) > 1 {
		t.Errorf("result %+v", res)
	}
	// And one near -38 is good, whatever the others did.
	r.call(11, 150, 5, true)
	hatWait(t, "a second result", func() bool { return hatHistoryLen(e) == 2 })
	if res := e.HatLevelNow().History[0]; res.Verdict != HatOK {
		t.Errorf("result %+v", res)
	}
}

// othersMedian is the median (the mean of the middle two when even), 0 with
// none.
func TestOthersMedian(t *testing.T) {
	for _, c := range []struct {
		in    []float64
		want  float64
		calls int
	}{
		{nil, 0, 0},
		{[]float64{-20}, -20, 1},
		{[]float64{-30, -20, -50}, -30, 3},
		{[]float64{-30, -20, -50, -40}, -35, 4},
		{[]float64{-30.04, -30.04, -30.04}, -30, 3},
	} {
		in := append([]float64(nil), c.in...)
		got, n := othersMedian(in)
		if got != c.want || n != c.calls {
			t.Errorf("othersMedian(%v) = %v, %d; want %v, %d", c.in, got, n, c.want, c.calls)
		}
		if !slices.Equal(in, c.in) {
			t.Errorf("othersMedian changed its input: %v", in)
		}
	}
}

// Only the last HatRefN calls count.
func TestHatReferenceKeepsLast(t *testing.T) {
	m := newHatMeter(&Engine{})
	for range HatRefN {
		m.addRef(-50)
	}
	for range HatRefN {
		m.addRef(-30)
	}
	if db, n := othersMedian(m.refs); db != -30 || n != HatRefN {
		t.Errorf("median %v %d", db, n)
	}
}

// Calls from the radio's own ID (a parrot echoing the owner) and calls too
// short to judge are not other stations.
func TestHatReferenceExclusions(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.netCall(1, 999, 999, 150, 20) // the radio's own ID
	r.netCall(2, 111, 999, 50, 20)  // 1 s: too short
	r.netCall(3, 112, 999, 150, 20) // a real one: the only one that counts
	othersCallsN(t, e, 1)
	time.Sleep(50 * time.Millisecond)
	if n := e.HatLevelNow().OthersCalls; n != 1 {
		t.Errorf("%d reference calls, want 1", n)
	}
	// With no known radio ID, a call from ID 0 is kept (nothing to compare).
	r.netCall(4, 0, 0, 150, 20)
	othersCallsN(t, e, 2)
}

// The offset is the vocoder path's RX target minus the fixed target, clamped
// to 0..24 dB, and other stations' calls do not move it.
func TestHatOffset(t *testing.T) {
	for _, c := range []struct{ target, ref, want float64 }{
		{-25, -38, 13}, {-25, -25, 0}, {-25, -20, 0}, {-25, -60, 24}, {-25, -49, 24}, {-25, -48, 23}, {-30, -38, 8},
	} {
		if got := hatOffset(c.target, c.ref); got != c.want {
			t.Errorf("hatOffset(%v, %v) = %v, want %v", c.target, c.ref, got, c.want)
		}
	}
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	e.mu.Lock()
	def := e.hatOffsetLocked()
	e.mu.Unlock()
	if def != 13 {
		t.Errorf("default offset %v, want 13", def)
	}
	e.mu.Lock()
	lv := e.bridgeLevelsLocked(PathVocoder, CodecAMBE)
	e.mu.Unlock()
	if lv.HatOffsetDb != 13 {
		t.Errorf("bridge levels carry %v dB, want 13", lv.HatOffsetDb)
	}
	for i := range 3 {
		r.netCall(uint64(i+1), 111, 999, 150, 20) // about -27
	}
	othersCallsN(t, e, 3)
	e.mu.Lock()
	got := e.hatOffsetLocked()
	e.mu.Unlock()
	if got != 13 {
		t.Errorf("offset %v after loud calls from others, want 13", got)
	}
}

// A call whose end never arrives is closed once its frames stop.
func TestHatLostEnd(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.call(1, 150, 40, false)
	hatWait(t, "the idle end", func() bool { return hatHistoryLen(e) == 1 })
}

// No software AMBE vocoder: nothing is measured, quietly, and the status
// says it is down. The decoding backs off, so later frames are not tried.
func TestHatNoVocoder(t *testing.T) {
	v := &toneAMBE{err: errors.New("no vocoder")}
	e, r := hatMeterEngine(t, v, nil)
	r.call(1, 150, 40, true)
	hatWait(t, "down", func() bool { return e.HatLevelNow().Vocoder == "down" })
	r.call(2, 150, 40, true)
	time.Sleep(100 * time.Millisecond)
	v.mu.Lock()
	calls := v.calls
	v.mu.Unlock()
	if calls != hatFailLimit {
		t.Errorf("the vocoder was asked %d times, want %d (then back off)", calls, hatFailLimit)
	}
	if lx := e.InputLevel().LastRx; lx != nil || hatHistoryLen(e) != 0 {
		t.Errorf("lastRx %+v history %d", lx, hatHistoryLen(e))
	}
}

// A vocoder that never answers cannot hold the radio path: the tap returns at
// once however many frames come, and the surplus is dropped.
func TestHatSlowVocoderNeverBlocksTap(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{block: true}, nil)
	start := time.Now()
	r.callPaced(1, 10000, 40, true, false)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("10000 frames took %v to hand over", d)
	}
	if e.hatLvl.lost.Load() == 0 {
		t.Error("a full queue dropped nothing")
	}
	if len(e.hatLvl.jobs) > hatQueue {
		t.Errorf("queue %d", len(e.hatLvl.jobs))
	}
}

// A call that lost frames (slow vocoder) is not judged: its level would read low.
func TestHatLossyCallNotJudged(t *testing.T) {
	m := newHatMeter(&Engine{})
	c := &hatCall{call: 1, acc: audio.NewRxAccum(), frames: 100, fail: 0, lost0: 0}
	m.lost.Store(20)
	m.e.sx.rxAcc = audio.NewRxAccum()
	m.finish(c, time.Now())
	if len(m.raw) != 0 || m.e.sx.lastRx != nil {
		t.Errorf("judged a call that lost a fifth of its frames")
	}
}

// Without a DMR hat there is no check, and the guided test is blocked on one.
func TestHatAbsentAndGuidedTestBlocked(t *testing.T) {
	e, _, _ := bridgeEngine(t, []int{2}, &MMDVMConfig{}, nil) // an RF endpoint with no tap
	e.mu.Lock()
	off := e.bridgeLevelsLocked(PathVocoder, CodecAMBE).HatOffsetDb
	e.mu.Unlock()
	if off != 0 {
		t.Errorf("hat offset %v without a level check", off)
	}
	if e.HatLevelNow() != nil || e.InputLevel().Hat != nil || e.Status().Radio.HatTrend != "" {
		t.Error("a check without a tap")
	}
	e2, _ := hatMeterEngine(t, &toneAMBE{}, nil)
	if b := e2.TuneStatus().Blocker; b == nil || b.Code != "hat" {
		t.Errorf("blocker %+v", b)
	}
	if _, err := e2.TuneStart(); err == nil {
		t.Error("the guided test started on a hat")
	}
}

// The check rides in the live level JSON.
func TestHatJSON(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.call(1, 150, 40, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	b, err := json.Marshal(e.InputLevel())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		LastRx struct{ Source string }
		Hat    struct {
			TargetDb    float64
			OthersDb    float64
			OthersCalls int
			LevelerOn   bool
			History     []struct {
				Verdict string
				DeltaDb float64
			}
		}
	}
	if err := json.Unmarshal(b, &m); err != nil || m.LastRx.Source != "dmr" || m.Hat.TargetDb != -38 || m.Hat.OthersDb != 0 || m.Hat.OthersCalls != 0 || m.Hat.LevelerOn ||
		len(m.Hat.History) != 1 || m.Hat.History[0].Verdict != "hot" {
		t.Errorf("%v %s", err, b)
	}
}

// gainOf is what a GainMeter reads from n frames like the test calls send.
func gainOf(n int, amp, b4 byte) dmr.GainReading {
	var m dmr.GainMeter
	for i := range n {
		m.Add(dmr.AMBE{amp, byte(i >> 8), byte(i), 0, b4})
	}
	return m.Result()
}

func TestGapStats(t *testing.T) {
	if got := gapStats(nil); got != (HatGapStats{}) {
		t.Errorf("empty: %+v", got)
	}
	if got := gapStats([]float64{3}); got != (HatGapStats{N: 1, MeanDb: 3, MinDb: 3, MaxDb: 3}) {
		t.Errorf("one: %+v", got)
	}
	got := gapStats([]float64{2, 4, 4, 4, 5, 5, 7, 9})
	// mean 5, sum of squares 32, sample sd sqrt(32/7)
	if got.N != 8 || got.MeanDb != 5 || got.MinDb != 2 || got.MaxDb != 9 || math.Abs(got.SdDb-math.Sqrt(32.0/7)) > 1e-12 {
		t.Errorf("%+v", got)
	}
	if r := (HatGapStats{N: 2, MeanDb: 1.04, SdDb: 0.96, MinDb: -0.04, MaxDb: 2.06}).rounded(); r != (HatGapStats{N: 2, MeanDb: 1, SdDb: 1, MinDb: -0, MaxDb: 2.1}) {
		t.Errorf("rounded %+v", r)
	}
}

// Every own call gets the gain reading beside the decoded level, and the
// statistics follow.
func TestHatGainOwn(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	for i := range 3 {
		r.call(uint64(i+1), 150, 40, true) // b2 0 throughout
	}
	hatWait(t, "three results", func() bool { return hatHistoryLen(e) == 3 })
	g := gainOf(150, 40, 0)
	h := e.HatLevelNow()
	res := h.History[0]
	if res.HatGain == nil {
		t.Fatalf("no gain in %+v", res)
	}
	if math.Abs(res.FramesDb-g.FramesDb) > 0.06 || math.Abs(res.ActiveDb-g.ActiveDb) > 0.06 || math.Abs(res.ActivePowDb-g.FramesPowDb) > 0.06 {
		t.Errorf("gain %+v, want %+v", res.HatGain, g)
	}
	if math.Abs(res.GapDb-(res.P56Db-g.FramesPowDb)) > 0.06 {
		t.Errorf("gap %v, p56 %v, active pow %v", res.GapDb, res.P56Db, g.FramesPowDb)
	}
	s := h.GapStats
	if s.Own.N != 3 || s.Others.N != 0 || s.All.N != 3 || s.Own.SdDb > 0.3 || math.Abs(s.Own.MeanDb-res.GapDb) > 0.3 {
		t.Errorf("stats %+v", s)
	}
	if len(h.Others) != 0 {
		t.Errorf("others %+v", h.Others)
	}
}

// Calls of other stations carry the same reading, with the talker and the
// talkgroup, newest first, at most HatOthersN; the statistics cover the last
// HatGapN of each kind and combine them.
func TestHatGainOthers(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.b4, r.tg = 0x08, 93 // b2 = 1
	for i := range HatOthersN + 2 {
		r.netCall(uint64(i+1), uint32(1234500+i), 999, 100, 20)
	}
	othersCallsN(t, e, HatOthersN+2)
	r.b4 = 0
	r.call(100, 150, 40, true)
	hatWait(t, "own result", func() bool { return hatHistoryLen(e) == 1 })
	h := e.HatLevelNow()
	if len(h.Others) != HatOthersN {
		t.Fatalf("%d others", len(h.Others))
	}
	o := h.Others[0]
	if o.SrcID != 1234500+HatOthersN+1 || o.TG != 93 || o.HatGain == nil || o.SpeechSec < 1.9 || math.Abs(o.P56Db-toneDb(2000)) > 1 {
		t.Errorf("newest other %+v", o)
	}
	if h.Others[1].SrcID != o.SrcID-1 {
		t.Errorf("order: %d then %d", o.SrcID, h.Others[1].SrcID)
	}
	g := gainOf(100, 20, 0x08)
	if math.Abs(o.FramesDb-g.FramesDb) > 0.06 || math.Abs(o.ActivePowDb-g.FramesPowDb) > 0.06 || math.Abs(o.GapDb-(o.P56Db-g.FramesPowDb)) > 0.06 {
		t.Errorf("other gain %+v, want %+v", o.HatGain, g)
	}
	// The own call has a different gap (other b2), so the kinds differ.
	s := h.GapStats
	if s.Others.N != HatOthersN+2 || s.Own.N != 1 || s.All.N != HatOthersN+3 || s.Others.SdDb > 0.3 {
		t.Errorf("stats %+v", s)
	}
	if lo, hi := math.Min(s.Own.MeanDb, s.Others.MeanDb), math.Max(s.Own.MeanDb, s.Others.MeanDb); s.All.MinDb > lo+0.06 || s.All.MaxDb < hi-0.06 || s.All.MeanDb < lo || s.All.MeanDb > hi {
		t.Errorf("combined %+v", s)
	}
	// The own call of 3 s is not in the others list, and a call from the
	// radio's own ID is in neither.
	r.netCall(50, 999, 999, 100, 20)
	time.Sleep(50 * time.Millisecond)
	if n := e.HatLevelNow().GapStats.Others.N; n != HatOthersN+2 {
		t.Errorf("own-ID call counted: %d", n)
	}
}

// The gain fields reach the JSON of GET /api/radio/input.
func TestHatGainJSON(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.tg = 91
	r.netCall(1, 1234567, 999, 100, 20)
	othersCallsN(t, e, 1)
	r.call(2, 150, 40, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	b, err := json.Marshal(e.InputLevel())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Hat struct {
			History  []map[string]any
			Others   []map[string]any
			GapStats map[string]map[string]float64
		}
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"framesDb", "activeDb", "activePowDb", "gapDb", "p56Db"} {
		if _, ok := m.Hat.History[0][k]; !ok {
			t.Errorf("history entry lacks %s: %s", k, b)
		}
		if _, ok := m.Hat.Others[0][k]; !ok {
			t.Errorf("others entry lacks %s: %s", k, b)
		}
	}
	for _, k := range []string{"at", "srcId", "tg", "speechSec"} {
		if _, ok := m.Hat.Others[0][k]; !ok {
			t.Errorf("others entry lacks %s", k)
		}
	}
	if m.Hat.Others[0]["tg"] != float64(91) || m.Hat.Others[0]["srcId"] != float64(1234567) {
		t.Errorf("others %+v", m.Hat.Others[0])
	}
	for _, kind := range []string{"own", "others", "all"} {
		st, ok := m.Hat.GapStats[kind]
		if !ok {
			t.Fatalf("gapStats lacks %s: %s", kind, b)
		}
		for _, k := range []string{"n", "meanDb", "sdDb", "minDb", "maxDb"} {
			if _, ok := st[k]; !ok {
				t.Errorf("gapStats.%s lacks %s", kind, k)
			}
		}
	}
	if m.Hat.GapStats["all"]["n"] != 2 {
		t.Errorf("all %+v", m.Hat.GapStats["all"])
	}
}

// The leveler's decision: the estimate is the reading plus the gap, the
// correction goes toward the fixed target, inside the deadband it is 0, it is
// clamped to -24..+6, and a raise needs 100 speech frames (a cut does not).
func TestLevelDecision(t *testing.T) {
	const gap = -76.5
	for _, c := range []struct {
		name         string
		reading, gap float64
		frames       int
		est, corr    float64
	}{
		{"on target", -38 - gap, gap, 100, -38, 0},
		{"inside the deadband, loud", -36 - gap, gap, 50, -36, 0},
		{"inside the deadband, quiet", -40.9 - gap, gap, 100, -40.9, 0},
		{"at the deadband edge, loud", -35 - gap, gap, 50, -35, -3},
		{"at the deadband edge, quiet", -41 - gap, gap, 100, -41, 3},
		{"loud", -26 - gap, gap, 50, -26, -12},
		{"quiet", -44 - gap, gap, 100, -44, 6},
		{"quiet, too early to raise", -44 - gap, gap, 99, -44, 0},
		{"loud, clamped", 0 - gap, gap, 50, 0, -24},
		{"quiet, clamped", -50 - gap, gap, 500, -50, 6},
		{"another gap", -38 + 70, -70, 100, -38, 0},
		{"just above the floor", -48 - gap, gap, 100, -48, 6},
		{"at the floor", -50 - gap, gap, 100, -50, 6},
		{"below the floor, at the boost gate", -68 - gap, gap, 100, -68, 0},
		{"below the floor, many frames", -68 - gap, gap, 5000, -68, 0},
		{"below the floor, few frames", -68 - gap, gap, 1, -68, 0},
		{"below the floor, a kerchunk", -70 - gap, gap, 500, -70, 0},
		{"loud, many frames", -20 - gap, gap, 5000, -20, -18},
	} {
		est, corr := levelDecision(c.reading, c.gap, c.frames)
		if math.Abs(est-c.est) > 1e-9 || math.Abs(corr-c.corr) > 1e-9 {
			t.Errorf("%s: est %.2f corr %.2f, want %.2f, %.2f", c.name, est, corr, c.est, c.corr)
		}
	}
}

// levelRun feeds a leveler a call's readings the way the RF endpoint does
// (one request per 50 speech frames, from 50) and returns every answer.
func levelRun(m *hatMeter, call uint64, readsDbov []float64) []float64 {
	var out []float64
	for i, p56 := range readsDbov {
		out = append(out, m.level(rf.LevelRequest{Slot: 2, Call: call, SrcID: 1234567, TG: 91,
			ActivePowDb: p56 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames * (i + 1)}))
	}
	return out
}

func levelerMeter(t *testing.T) *hatMeter {
	t.Helper()
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.meter.setLeveler(true)
	return r.meter
}

// A call whose first estimates are low (key-up breath, a gamma that has not
// settled) and then loud speech is cut at the end and never raised: the
// boost needs 100 speech frames, and by then the readings are loud.
func TestLevelerLoudCallAfterLowStartNeverRaised(t *testing.T) {
	m := levelerMeter(t)
	// The first request (50 speech frames) still reads low, -50 dBov would
	// ask for +12; the next ones are loud.
	got := levelRun(m, 1, []float64{-50, -30, -24, -22, -22})
	for i, g := range got {
		if g > 0 {
			t.Errorf("update %d raised the call: %v", i, got)
		}
	}
	if got[0] != 0 || got[len(got)-1] >= -3 {
		t.Errorf("answers %v: want 0 first and a cut at the end", got)
	}
}

// A steady quiet call gets no raise before 100 speech frames, then at most +6.
func TestLevelerQuietCallRaisedLateAndCapped(t *testing.T) {
	m := levelerMeter(t)
	got := levelRun(m, 2, []float64{-47, -47, -47, -47})
	if got[0] != 0 {
		t.Errorf("raised at 50 speech frames: %v", got)
	}
	if got[1] != 6 {
		t.Errorf("not raised by 100 speech frames: %v", got)
	}
	for _, g := range got {
		if g > HatLevelMaxDb {
			t.Errorf("raise above the cap: %v", got)
		}
	}
}

// A loud steady call is cut at the first decision, 50 speech frames in, with
// no step limit on that first decision.
func TestLevelerLoudCallCutAtFirstDecision(t *testing.T) {
	m := levelerMeter(t)
	got := levelRun(m, 3, []float64{-21, -21, -21})
	if math.Abs(got[0]+17) > 1e-9 || got[1] != -17 || got[2] != -17 {
		t.Errorf("answers %v, want -17 throughout", got)
	}
}

// Each update after the first moves at most 6 dB from the one before.
func TestLevelerUpdatesMoveAtMostSixDb(t *testing.T) {
	m := levelerMeter(t)
	reads := []float64{-20, -38, -52, -20, -60, -20, -20, -20, -20, -60, -60, -60}
	got := levelRun(m, 4, reads)
	for i := 1; i < len(got); i++ {
		if d := math.Abs(got[i] - got[i-1]); d > HatLevelStepDb+1e-9 {
			t.Errorf("update %d moved %.1f dB: %v", i, d, got)
		}
		if got[i] < HatLevelMinDb || got[i] > HatLevelMaxDb {
			t.Errorf("update %d out of range: %v", i, got)
		}
	}
	if got[3] != got[2]-6 && got[3] >= got[2] {
		t.Errorf("a big jump was not followed: %v", got)
	}
	// A new call starts fresh: its first answer is not limited by the old one.
	if g := levelRun(m, 5, []float64{-20}); math.Abs(g[0]+18) > 1e-9 {
		t.Errorf("new call first answer %v", g)
	}
}

// The gap is the mean of the radio's own calls with three or more of them,
// the default constant otherwise.
func TestLevelGap(t *testing.T) {
	if g := levelGap(nil); g != HatDefaultGapDb {
		t.Errorf("none: %v", g)
	}
	if g := levelGap([]float64{-70, -71}); g != HatDefaultGapDb {
		t.Errorf("two: %v", g)
	}
	if g := levelGap([]float64{-70, -72, -74}); math.Abs(g+72) > 1e-9 {
		t.Errorf("three: %v", g)
	}
	m := newHatMeter(&Engine{})
	for _, g := range []float64{-70, -72, -74} {
		m.raw = append(m.raw, hatRaw{gain: &HatGain{GapDb: g}})
	}
	m.raw = append(m.raw, hatRaw{}) // a call with no frame reading
	m.mu.Lock()
	got := m.ownGapLocked()
	m.mu.Unlock()
	if math.Abs(got+72) > 1e-9 {
		t.Errorf("own gap %v", got)
	}
}

// Off, the leveler gives 0 and records nothing; on, it latches the decision,
// and the call's entry in the others list carries it.
func TestHatLevelerReportsCorrection(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, func(c *Config) {})
	r.mu.Lock()
	lvl := r.lvl
	r.mu.Unlock()
	if lvl == nil {
		t.Fatal("the meter did not set the leveler")
	}
	r.tg = 91
	req := rf.LevelRequest{Slot: 2, Call: 1, SrcID: 1234567, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: 50} // est -30: -8 dB
	if got := lvl(req); got != 0 {
		t.Errorf("off: correction %v", got)
	}
	r.netCall(1, 1234567, 999, 100, 20)
	othersCallsN(t, e, 1)
	if h := e.HatLevelNow(); h.LevelerOn || h.Others[0].LevelDb != 0 {
		t.Errorf("off: %+v", h)
	}
	e.hatLvl.setLeveler(true)
	if !e.HatLevelNow().LevelerOn {
		t.Error("levelerOn not reported")
	}
	if got := lvl(req); math.Abs(got+8) > 1e-9 {
		t.Errorf("on: correction %v, want -8", got)
	}
	r.netCall(1, 1234568, 999, 100, 20) // the same slot and call id the decision named
	othersCallsN(t, e, 2)
	if o := e.HatLevelNow().Others[0]; o.LevelDb != -8 {
		t.Errorf("other %+v, want levelDb -8", o)
	}
	// A call the leveler did not decide (another call id) reports 0.
	r.netCall(7, 1234569, 999, 100, 20)
	othersCallsN(t, e, 3)
	if o := e.HatLevelNow().Others[0]; o.LevelDb != 0 {
		t.Errorf("undecided call %+v", o)
	}
}

// The leveler setting comes from the saved MMDVM settings, at start and live.
func TestHatLevelerSetting(t *testing.T) {
	if !(&MMDVMConfig{}).Resolved().LevelerOn || !(*MMDVMConfig)(nil).Resolved().LevelerOn ||
		!(&MMDVMConfig{LevelerOn: bp(true)}).Resolved().LevelerOn || (&MMDVMConfig{LevelerOn: bp(false)}).Resolved().LevelerOn {
		t.Error("levelerOn defaults to on, and an explicit false is off")
	}
	var saved MMDVMConfig
	if err := json.Unmarshal([]byte(`{"rxFreqHz":441000000}`), &saved); err != nil || !saved.Resolved().LevelerOn {
		t.Errorf("a saved config without the field reads off: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"levelerOn":false}`), &saved); err != nil || saved.Resolved().LevelerOn {
		t.Errorf("an explicit false reads on: %v", err)
	}
	a, b := (&MMDVMConfig{LevelerOn: bp(false)}).Resolved(), (&MMDVMConfig{}).Resolved()
	if a.Equal(b) {
		t.Error("settings with and without the leveler are equal")
	}
	e, _ := hatMeterEngine(t, &toneAMBE{}, nil)
	c := e.Config()
	c.Station.Radio.MMDVM = &MMDVMConfig{RXFreqHz: 441000000, LevelerOn: bp(true)}
	e.applyModemTimers(c)
	if !e.HatLevelNow().LevelerOn {
		t.Error("applyModemTimers did not turn the leveler on")
	}
}

// A fresh node (no leveler setting saved) starts with the leveler on.
func TestHatLevelerOnByDefault(t *testing.T) {
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: &tapRF{slotRF: slotRF{slots: []int{2}}}, Now: time.Now,
		AMBE: &toneAMBE{}, Build: func(string, mode.Env, mode.Settings) (mode.Mode, error) { return nil, errors.New("no modes") }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if !e.HatLevelNow().LevelerOn {
		t.Error("a fresh node starts with the leveler off")
	}
}

// A call that reads below the floor is never raised, however long it is; one
// above it still is, and a loud one is still cut.
func TestLevelerNoBoostBelowFloor(t *testing.T) {
	m := levelerMeter(t)
	for i, g := range levelRun(m, 20, []float64{-68, -68, -68, -68, -68, -68}) {
		if g != 0 {
			t.Errorf("-68 dBov raised at update %d: %v", i, g)
		}
	}
	if got := levelRun(m, 21, []float64{-48, -48, -48}); got[0] != 0 || got[1] != 6 {
		t.Errorf("-48 dBov: %v, want 0 then +6", got)
	}
	if got := levelRun(m, 22, []float64{-20}); got[0] >= 0 {
		t.Errorf("a loud call was not cut: %v", got)
	}
}
