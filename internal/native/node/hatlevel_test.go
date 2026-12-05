package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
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
	out   float64 // the outgoing level last set (SetOutLevel)
	b4    byte    // byte 4 of every frame sent (bit 36 is the low bit of the gain index)
	hi    byte    // or-ed into byte 1 of every frame sent (its high nibble is the gain index's upper bits)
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
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, TG: r.tg, RadioID: radioID, Frame: [7]byte{amp, byte(i>>8) | r.hi, byte(i), 0, r.b4}})
	}
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, End: true})
}

// othersCallsN waits until the others' median covers n calls and the list
// shows them (the two are kept apart, so a test that reads Others[0] must wait
// for the list too).
func othersCallsN(t *testing.T, e *Engine, n int) {
	t.Helper()
	hatWait(t, "other stations' calls", func() bool {
		h := e.HatLevelNow()
		return h.OthersCalls == n && len(h.Others) == min(n, HatOthersN)
	})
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

// hatTestLog, when set, is the logger the next hatModeEngine uses; hatTestState
// the node's state directory and hatTestMC a change to its modem settings.
var (
	hatTestLog   *slog.Logger
	hatTestState string
	hatTestMC    func(*MMDVMConfig)
)

// lockedBuf is a bytes.Buffer safe for a logger and a test to share.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func hatMeterEngine(t *testing.T, voc vocoder.AMBE, set func(*Config)) (*Engine, *tapRF) {
	return hatModeEngine(t, voc, "", set)
}

// hatModeEngine is hatMeterEngine for a modem running hat ("" is DMR).
func hatModeEngine(t *testing.T, voc vocoder.AMBE, hat string, set func(*Config)) (*Engine, *tapRF) {
	t.Helper()
	cfg := quietConfig()
	if set != nil {
		set(cfg)
	}
	mc := &MMDVMConfig{RXFreqHz: 441000000, LevelerOn: bp(false)} // most tests start with the leveler off
	if hat != "" {
		mc.ExperimentalModes, mc.HatMode = true, hat
	}
	if hatTestMC != nil {
		hatTestMC(mc)
	}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r := &tapRF{slotRF: slotRF{slots: []int{2}}}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(), RF: r, Log: hatTestLog, Now: time.Now, StateDir: hatTestState,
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

// The estimate uses the median reading with at least HatMedianGapMin own
// calls that have a median gap, and the power reading plus the power gap
// (HatDefaultGapDb below HatOwnGapMin calls) before.
func TestLevelEstimator(t *testing.T) {
	r := rf.LevelRequest{ActivePowDb: 40, MedianDb: 30, SpeechFrames: 50}
	pow := func(est float64, by string, e float64, b string, what string) {
		t.Helper()
		if math.Abs(est-e) > 1e-9 || by != b {
			t.Errorf("%s: %v by %s, want %v by %s", what, est, by, e, b)
		}
	}
	est, by := levelEstimate(r, nil, nil)
	pow(est, by, 40+HatDefaultGapDb, "power", "fresh node")
	est, by = levelEstimate(r, []float64{-70, -72, -74}, []float64{-60, -62})
	pow(est, by, 40-72, "power", "two median gaps, three power gaps")
	est, by = levelEstimate(r, []float64{-70, -72}, []float64{-60, -62, -64})
	pow(est, by, 30-62, "median", "three median gaps")
	est, by = levelEstimate(r, nil, []float64{-60, -62, -64})
	pow(est, by, 30-62, "median", "median gaps only")
}

// The meter takes the gaps from the radio's own calls: the median gap only
// from calls that have a median reading.
func TestLevelEstimateLocked(t *testing.T) {
	m := newHatMeter(&Engine{})
	r := rf.LevelRequest{ActivePowDb: 40, MedianDb: 30}
	for i := range 3 {
		m.raw = append(m.raw, hatRaw{gain: &HatGain{GapDb: -70 - float64(i), MedianGapDb: -60 - float64(i), median: i > 0}})
	}
	m.raw = append(m.raw, hatRaw{}) // a call with no frame reading
	m.mu.Lock()
	est, by := m.levelEstimateLocked(r)
	m.mu.Unlock()
	if by != "power" || math.Abs(est-(40-71)) > 1e-9 {
		t.Errorf("two median calls: %v by %s", est, by)
	}
	m.raw = append(m.raw, hatRaw{gain: &HatGain{GapDb: -70, MedianGapDb: -64, median: true}})
	m.mu.Lock()
	est, by = m.levelEstimateLocked(r)
	m.mu.Unlock()
	if by != "median" || math.Abs(est-(30-62.333333333)) > 1e-6 {
		t.Errorf("three median calls: %v by %s", est, by)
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

// The gain reading's median reaches the history, the others list, the
// statistics and the JSON, from the calls that have one.
func TestHatMedianGap(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	now := time.Now()
	m.mu.Lock()
	for i := range 3 {
		m.raw = append(m.raw, hatRaw{at: now, p56Db: -40, speechSc: 3, gain: hatGainOf(dmr.GainReading{ActiveFrames: 9, FramesPowDb: 35, MedianFrames: 9, MedianDb: 30 + float64(i)}, -40)})
	}
	m.raw = append(m.raw, hatRaw{at: now, p56Db: -40, speechSc: 3, gain: hatGainOf(dmr.GainReading{ActiveFrames: 9, FramesPowDb: 35}, -40)}) // no median
	m.others = append(m.others, hatOtherRaw{at: now, src: 5, tg: 91, p56Db: -30, speechSc: 3, gain: hatGainOf(dmr.GainReading{ActiveFrames: 9, FramesPowDb: 45, MedianFrames: 9, MedianDb: 40}, -30)})
	m.mu.Unlock()
	h := e.HatLevelNow()
	s := h.MedianGapStats
	if s.Own.N != 3 || math.Abs(s.Own.MeanDb+71) > 1e-9 || s.Others.N != 1 || s.Others.MeanDb != -70 || s.All.N != 4 {
		t.Errorf("median gap stats %+v", s)
	}
	if h.GapStats.Own.N != 4 {
		t.Errorf("power gap stats %+v", h.GapStats)
	}
	if o := h.Others[0]; o.MedianDb != 40 || o.MedianGapDb != -70 {
		t.Errorf("other %+v", o.HatGain)
	}
	if res := h.History[0]; res.MedianDb != 0 || res.MedianGapDb != 0 {
		t.Errorf("call without a median: %+v", res.HatGain) // newest first
	}
	if res := h.History[1]; res.MedianDb != 32 || res.MedianGapDb != -72 {
		t.Errorf("history %+v", res.HatGain)
	}
	b, err := json.Marshal(e.InputLevel())
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		Hat struct {
			History        []map[string]any
			Others         []map[string]any
			MedianGapStats map[string]map[string]float64
		}
	}
	if err := json.Unmarshal(b, &j); err != nil {
		t.Fatal(err)
	}
	if j.Hat.Others[0]["medianDb"] != float64(40) || j.Hat.Others[0]["medianGapDb"] != float64(-70) {
		t.Errorf("others entry %+v", j.Hat.Others[0])
	}
	if _, ok := j.Hat.History[0]["medianDb"]; ok {
		t.Errorf("a call without a median has one: %+v", j.Hat.History[0])
	}
	if j.Hat.MedianGapStats["own"]["n"] != 3 || j.Hat.MedianGapStats["all"]["n"] != 4 {
		t.Errorf("medianGapStats %+v", j.Hat.MedianGapStats)
	}
}

// The station memory keeps an exponential average per source ID, at most
// HatMemoryMax stations, evicting the least recently used, and clears.
func TestHatMemory(t *testing.T) {
	h := newHatMemory(3)
	if _, ok := h.get(dmrKey(1)); ok || h.len() != 0 {
		t.Fatal("not empty")
	}
	h.update(dmrKey(1), -30)
	if v, _ := h.get(dmrKey(1)); v != -30 {
		t.Errorf("first call sets the level: %v", v)
	}
	h.update(dmrKey(1), -40)
	if v, _ := h.get(dmrKey(1)); math.Abs(v-(-33)) > 1e-9 { // 0.7*-30 + 0.3*-40
		t.Errorf("average %v, want -33", v)
	}
	h.update(dmrKey(2), -20)
	h.update(dmrKey(3), -20)
	h.get(dmrKey(1)) // 1 is the most recently used; 2 the least
	h.update(dmrKey(4), -20)
	if _, ok := h.get(dmrKey(2)); ok || h.len() != 3 {
		t.Errorf("the least recently used station was not evicted (len %d)", h.len())
	}
	for _, id := range []uint32{1, 3, 4} {
		if _, ok := h.get(dmrKey(id)); !ok {
			t.Errorf("station %d evicted", id)
		}
	}
	h.clear()
	if h.len() != 0 {
		t.Error("clear left stations")
	}
	if _, ok := h.get(dmrKey(1)); ok {
		t.Error("a cleared station is remembered")
	}
	if HatMemoryMax != 500 {
		t.Errorf("cap %d", HatMemoryMax)
	}
}

// dmrKey is the memory key of a DMR station.
func dmrKey(id uint32) string { return hatStationKey("", "", id) }

func memGet(m *hatMeter, src uint32) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mem.get(dmrKey(src))
}

// levelerMemoryOn defaults to on, like levelerOn, and is applied live.
func TestHatLevelerMemorySetting(t *testing.T) {
	if !(&MMDVMConfig{}).Resolved().LevelerMemoryOn || !(*MMDVMConfig)(nil).Resolved().LevelerMemoryOn || (&MMDVMConfig{LevelerMemoryOn: bp(false)}).Resolved().LevelerMemoryOn {
		t.Error("levelerMemoryOn defaults to on, and an explicit false is off")
	}
	var saved MMDVMConfig
	if err := json.Unmarshal([]byte(`{"levelerMemoryOn":false}`), &saved); err != nil || saved.Resolved().LevelerMemoryOn {
		t.Errorf("saved false: %+v %v", saved, err)
	}
	a, b := (&MMDVMConfig{LevelerMemoryOn: bp(false)}).Resolved(), (&MMDVMConfig{}).Resolved()
	if a.Equal(b) && !sameWiring(a, b) {
		t.Error("inconsistent")
	}
	if !sameWiring(a, b) {
		t.Error("the memory setting needs no modem reopen")
	}
}

// A DMR ID, an NXDN ID and a YSF callsign never share a memory key, and a
// callsign is the same station with a portable or SSID part, any case.
func TestHatStationKeys(t *testing.T) {
	d, n := hatStationKey(mode.BM, "", 1234), hatStationKey(mode.NXDN, "", 1234)
	if d == n || d != hatStationKey(mode.TGIF, "", 1234) || d != hatStationKey("", "", 1234) {
		t.Errorf("DMR %q, NXDN %q", d, n)
	}
	y := hatStationKey(mode.YSF, "N1CALL", 0)
	for _, c := range []string{"n1call", " N1CALL ", "N1CALL-7", "N1CALL/P", "n1call/m"} {
		if got := hatStationKey(mode.YSF, c, 0); got != y {
			t.Errorf("%q: key %q, want %q", c, got, y)
		}
	}
	if y == hatStationKey(mode.YSF, "N0CALL", 0) || y == d || y == n {
		t.Errorf("YSF key %q collides", y)
	}
	if k := hatStationKey(mode.YSF, "  ", 99); k != "" {
		t.Errorf("a YSF call with no callsign has key %q", k)
	}
	if k := hatStationKey(mode.NXDN, "N1CALL", 0); k != "" {
		t.Errorf("an NXDN call with no ID has key %q", k)
	}
}

// One memory holds every mode's stations under the shared 500 cap, and clear
// forgets them all.
func TestHatMemoryAcrossModes(t *testing.T) {
	h := newHatMemory(3)
	d, n, y := hatStationKey(mode.BM, "", 1234), hatStationKey(mode.NXDN, "", 1234), hatStationKey(mode.YSF, "N1CALL", 0)
	h.update(d, -30)
	h.update(n, -40)
	h.update(y, -20)
	if h.len() != 3 {
		t.Fatalf("%d stations, want 3 (a DMR and an NXDN ID with the same digits are two)", h.len())
	}
	for k, want := range map[string]float64{d: -30, n: -40, y: -20} {
		if v, ok := h.get(k); !ok || v != want {
			t.Errorf("%q: %v %v, want %v", k, v, ok, want)
		}
	}
	h.update(hatStationKey(mode.NXDN, "", 5), -10) // evicts the least recently used, whatever its mode
	if h.len() != 3 {
		t.Errorf("%d stations over the cap", h.len())
	}
	h.clear()
	if h.len() != 0 {
		t.Error("clear left stations")
	}
}

// A YSF or NXDN hat has the meter, the leveler and the memory; a P25 hat
// (transcoded) has none.
func TestHatMeterOnYSFAndNXDNHats(t *testing.T) {
	for hat, want := range map[string]bool{HatYSF: true, HatNXDN: true, HatP25: false} {
		e, _ := hatModeEngine(t, &toneAMBE{}, hat, nil)
		if got := e.HatLevelNow() != nil; got != want {
			t.Errorf("%s hat: level check %v, want %v", hat, got, want)
		}
	}
}

// The node's own callsign on YSF and its own NXDN ID are not other stations:
// not measured, not leveled, not remembered.
func TestLevelerSkipsOwnYSFCallsignAndNXDNID(t *testing.T) {
	e, r := hatModeEngine(t, &toneAMBE{}, HatNXDN, func(c *Config) { c.Station.NXDNID = 4321 })
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	for _, ev := range []rf.NetTapEvent{
		{Slot: 2, Call: 1, Mode: mode.YSF, Src: "n0call-1"}, // the station's callsign is N0CALL
		{Slot: 2, Call: 2, Mode: mode.NXDN, SrcID: 4321, TG: 2002},
	} {
		if b := m.followBegin(rf.LevelStart{Slot: 2, Call: ev.Call, Mode: ev.Mode, Src: ev.Src, SrcID: ev.SrcID}); b.Follow {
			t.Errorf("%s: own call followed at the header", ev.Mode)
		}
		for i := range 100 {
			for len(m.netJobs) > hatQueue/2 {
				time.Sleep(time.Millisecond)
			}
			ev.Frame = [7]byte{20, byte(i >> 8), byte(i)}
			f(ev)
		}
		ev.End = true
		f(ev)
	}
	// An echo marked by the endpoint is skipped the same way.
	for i := range 100 {
		f(rf.NetTapEvent{Slot: 2, Call: 3, Mode: mode.YSF, Src: "N2CALL", Echo: true, Frame: [7]byte{20, 0, byte(i)}})
	}
	f(rf.NetTapEvent{Slot: 2, Call: 3, Mode: mode.YSF, Src: "N2CALL", Echo: true, End: true})
	hatWait(t, "the worker to take every event", func() bool { return len(m.netJobs) == 0 })
	time.Sleep(100 * time.Millisecond) // the last event is being handled
	if h := e.HatLevelNow(); h.OthersCalls != 0 || h.MemoryStations != 0 {
		t.Errorf("%d calls, %d stations: own calls were measured", h.OthersCalls, h.MemoryStations)
	}
}

// bridgeLoudFrame is a loud voice frame on the gain scale (pitch index 40,
// gain index 31).
func bridgeLoudFrame() [7]byte {
	var f [7]byte
	for k, p := range []int{0, 1, 2, 3, 37, 38, 39} {
		if 40&(1<<(6-k)) != 0 {
			f[p>>3] |= 0x80 >> (p & 7)
		}
	}
	for _, p := range []int{8, 9, 10, 11, 36} {
		f[p>>3] |= 0x80 >> (p & 7)
	}
	return f
}

// bridgePlayer returns a function that plays one Bridge call of n loud frames
// through the net tap (as the endpoint does) and waits until the worker has
// taken it. When ask is set it also asks the leveler once, at the first
// decision, as the endpoint would, for a call estimated at est dBov (by
// power, from the default gap), and returns that answer.
func bridgePlayer(t *testing.T, m *hatMeter, r *tapRF) func(call uint64, n int, ask bool, est float64) float64 {
	t.Helper()
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	loud := bridgeLoudFrame()
	return func(call uint64, n int, ask bool, est float64) float64 {
		var corr float64
		for range n {
			for len(m.netJobs) > hatQueue/2 {
				time.Sleep(time.Millisecond)
			}
			f(rf.NetTapEvent{Slot: 2, Call: call, Mode: mode.AllStar, SrcID: 999, RadioID: 999, Measure: true, Frame: loud})
		}
		if ask {
			corr = m.level(rf.LevelRequest{Slot: 2, Call: call, Mode: mode.AllStar, ActivePowDb: est - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames, Bridge: true})
		}
		f(rf.NetTapEvent{Slot: 2, Call: call, Mode: mode.AllStar, SrcID: 999, RadioID: 999, Measure: true, End: true})
		hatWait(t, "the worker to take every event", func() bool { return len(m.netJobs) == 0 })
		time.Sleep(100 * time.Millisecond)
		return corr
	}
}

func infoLines(buf *lockedBuf) []string {
	var lines []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=INFO") {
			lines = append(lines, l)
		}
	}
	return lines
}

// With the leveler off a Bridge call is only measured and logged once ("hat
// level") when it had enough speech for the leveler's first decision, and
// nothing else changes: no leveling, no memory, no reference, no history. A
// shorter call logs nothing.
func TestBridgeCallMeasuredOnly(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(false)
	m.setMemory(true)
	m.setTrim(4)
	play := bridgePlayer(t, m, r)
	play(1, rf.LevelSkipFrames+rf.LevelSpeechFrames-1, false, 0) // one speech frame short
	if corr := play(2, 100, true, -30); corr != 0 {
		t.Errorf("the leveler is off but answered %v dB", corr)
	}
	lines := infoLines(buf)
	if len(lines) != 1 {
		t.Fatalf("%d Info lines, want 1:\n%s", len(lines), buf.String())
	}
	var gm dmr.GainMeter
	gm.SkipVoice = rf.LevelSkipFrames
	for range 100 {
		gm.Add(dmr.AMBE(bridgeLoudFrame()))
	}
	g := gm.Result()
	for _, want := range []string{`msg="hat level"`, "slot=2", "mode=allstar", "by=power", "speechSec=1.9"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("line lacks %q: %s", want, lines[0])
		}
	}
	if est := fmt.Sprintf("estimateDbov=%v", round1(g.FramesPowDb+HatDefaultGapDb)); !strings.Contains(lines[0], est) {
		t.Errorf("line lacks %q: %s", est, lines[0])
	}
	h := e.HatLevelNow()
	if h.OthersCalls != 0 || len(h.Others) != 0 || len(h.History) != 0 || h.MemoryStations != 0 {
		t.Errorf("a bridge call changed the state: %+v", h)
	}
	m.mu.Lock()
	n, refs := len(m.lvl), len(m.refs)
	m.mu.Unlock()
	if n != 0 || refs != 0 {
		t.Errorf("leveler state %d, references %d", n, refs)
	}
	if strings.Contains(buf.String(), `msg="hat leveler"`) || strings.Contains(buf.String(), "decision") {
		t.Errorf("the leveler ran:\n%s", buf.String())
	}
}

// A Bridge call is leveled like any call, toward HatDefaultRefDb plus the
// trim (applied once, to the target): the same estimate, the same limits. It
// logs the normal "hat leveler" line with its mode and target, and never uses
// or writes the station memory or the reference.
func TestBridgeCallLeveledTowardTrim(t *testing.T) {
	const est = -34.0 // the call's estimate, dBov: 4 dB over the target at trim 0, on it at +4
	for _, c := range []struct {
		name       string
		trim, corr float64
	}{{"trim 0", 0, -4}, {"trim +4", 4, 0}, {"trim -3", -3, -7}} {
		t.Run(c.name, func(t *testing.T) {
			buf := &lockedBuf{}
			hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			t.Cleanup(func() { hatTestLog = nil })
			e, r := hatMeterEngine(t, &toneAMBE{}, nil)
			m := r.meter
			m.setLeveler(true)
			m.setMemory(true)
			m.setTrim(c.trim)
			play := bridgePlayer(t, m, r)
			target := HatDefaultRefDb + c.trim
			want := c.corr
			if got := play(1, 100, true, est); got != want {
				t.Errorf("correction %v, want %v (estimate %.1f toward %.1f)", got, want, est, target)
			}
			lines := infoLines(buf)
			if len(lines) != 1 {
				t.Fatalf("%d Info lines, want 1:\n%s", len(lines), buf.String())
			}
			if strings.Contains(lines[0], "callDbov=") || strings.Contains(lines[0], "outDbov=") || !strings.Contains(lines[0], "early=false") {
				t.Errorf("a bridge call is never decoded, so it has no level fields: %s", lines[0])
			}
			for _, w := range []string{`msg="hat leveler"`, "slot=2", "mode=allstar", "by=power", fmt.Sprintf("targetDb=%v", round1(target)), fmt.Sprintf("correctionDb=%v", round1(want))} {
				if !strings.Contains(lines[0], w) {
					t.Errorf("line lacks %q: %s", w, lines[0])
				}
			}
			h := e.HatLevelNow()
			if h.OthersCalls != 0 || len(h.Others) != 0 || len(h.History) != 0 || h.MemoryStations != 0 {
				t.Errorf("a bridge call changed the state: %+v", h)
			}
			m.mu.Lock()
			rec, refs, mem := m.lvl[2], len(m.refs), m.mem.len()
			m.mu.Unlock()
			if rec.targetDb != target || refs != 0 || mem != 0 {
				t.Errorf("rec %+v, references %d, memory %d", rec, refs, mem)
			}
		})
	}
	// The trim moves the target once: the same estimate gets a correction that
	// differs by the trim, not by twice it.
	m := newHatMeter(&Engine{log: slog.New(slog.DiscardHandler)})
	m.lvlOn = true
	req := rf.LevelRequest{Slot: 1, Call: 1, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames, Bridge: true}
	c0 := m.level(req)
	m.trimDb = 4
	req.Call = 2
	c4 := m.level(req)
	if c0 != -8 || c4 != -4 {
		t.Errorf("an estimate of -30 got %v at trim 0 and %v at +4, want -8 and -4", c0, c4)
	}
	// A network call is not decided here: the follower levels it.
	req.Call, req.Bridge = 3, false
	if c := m.level(req); c != 0 {
		t.Errorf("a network call got %v from the Bridge leveler, want 0", c)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// netFrames sends n frames of amplitude amp (in 100s) of another station's
// call on slot 2, from frame number from, without ending it.
func (r *tapRF) netFrames(id uint64, src uint32, from, n int, amp byte) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	for i := from; i < from+n; i++ {
		for len(r.meter.netJobs) > hatQueue/2 {
			time.Sleep(time.Millisecond)
		}
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, TG: r.tg, RadioID: 999, Frame: [7]byte{amp, byte(i>>8) | r.hi, byte(i), 0, r.b4}})
	}
}

// send2end ends the network call id of src on slot 2.
func (r *tapRF) send2end(id uint64, src uint32) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: 999, End: true})
}
