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

// The leveler's correction for an estimate: toward the fixed target, 0 inside
// the deadband, clamped to -24..+6, and a raise needs 100 speech frames (a cut
// does not) and an estimate at or above the -50 dBov floor.
func TestLevelCorrection(t *testing.T) {
	for _, c := range []struct {
		name   string
		est    float64
		frames int
		corr   float64
	}{
		{"on target", -38, 100, 0},
		{"inside the deadband, loud", -36, 50, 0},
		{"inside the deadband, quiet", -40.9, 100, 0},
		{"at the deadband edge, loud", -35, 50, -3},
		{"at the deadband edge, quiet", -41, 100, 3},
		{"loud", -26, 50, -12},
		{"quiet", -44, 100, 6},
		{"quiet, too early to raise", -44, 99, 0},
		{"loud, clamped", 0, 50, -24},
		{"quiet, clamped", -50, 500, 6},
		{"just above the floor", -48, 100, 6},
		{"at the floor", -50, 100, 6},
		{"below the floor, at the boost gate", -68, 100, 0},
		{"below the floor, many frames", -68, 5000, 0},
		{"below the floor, few frames", -68, 1, 0},
		{"below the floor, a kerchunk", -70, 500, 0},
		{"loud, many frames", -20, 5000, -18},
	} {
		if corr := levelCorrection(c.est, c.frames); math.Abs(corr-c.corr) > 1e-9 {
			t.Errorf("%s: corr %.2f, want %.2f", c.name, corr, c.corr)
		}
	}
}

// The refinement keeps the first decision unless the new target is at least
// HatLevelStepDb away; a cut then goes in full, a raise by at most
// HatLevelStepDb.
func TestLevelRefine(t *testing.T) {
	for _, c := range []struct{ first, target, want float64 }{
		{-18, -18, -18}, {-18, -19, -18}, {-18, -16, -18}, {-18, -15.01, -18},
		{-18, -15, -15}, {-18, -21, -21}, {-18, -30, -30}, {-18, 0, -15},
		{0, 6, 3}, {0, 2.9, 0}, {0, -3, -3}, {0, -14.9, -14.9}, {-24, -24, -24}, {6, 6, 6},
		{-3, -2, -3}, {-3, 0, 0}, {-9, -5, -6}, {-9, -24, -24},
	} {
		if got := levelRefine(c.first, c.target); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("first %v target %v: %v, want %v", c.first, c.target, got, c.want)
		}
	}
}

// levelRun feeds a leveler a call's readings the way the RF endpoint does:
// a request at rf.LevelSpeechFrames speech frames and one at
// rf.LevelSettleFrames (the endpoint asks no more), with the power reading
// that puts the call at each given P.56 under the default gap.
func levelRun(m *hatMeter, call uint64, readsDbov ...float64) []float64 {
	var out []float64
	for i, p56 := range readsDbov {
		n := rf.LevelSpeechFrames
		if i > 0 {
			n = rf.LevelSettleFrames
		}
		out = append(out, m.level(rf.LevelRequest{Slot: 2, Call: call, SrcID: 1234567, TG: 91,
			ActivePowDb: p56 - HatDefaultGapDb, SpeechFrames: n}))
	}
	return out
}

func levelerMeter(t *testing.T) *hatMeter {
	t.Helper()
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.meter.setLeveler(true)
	return r.meter
}

// A call that starts low (key-up breath, a gamma that has not settled) and
// then reads loud is not raised at the first decision (50 speech frames), and
// the refinement cuts it in full: the field call at -23.1 dBov toward -38 got
// only -3 dB when cuts were limited to a step.
func TestLevelerLoudCallAfterLowStartNeverRaised(t *testing.T) {
	m := levelerMeter(t)
	got := levelRun(m, 1, -50, -23.1)
	if got[0] != 0 || math.Abs(got[1]+14.9) > 1e-9 {
		t.Errorf("answers %v, want 0 then -14.9", got)
	}
	if got := levelRun(m, 2, -50, -5); got[0] != 0 || got[1] != HatLevelMinDb {
		t.Errorf("answers %v, want 0 then the -24 limit", got)
	}
	// A call that starts loud and turns quiet is still raised by at most 3 dB.
	if got := levelRun(m, 3, -20, -44); math.Abs(got[0]+18) > 1e-9 || math.Abs(got[1]+15) > 1e-9 {
		t.Errorf("answers %v, want -18 then -15", got)
	}
}

// A steady quiet call gets no raise at 50 speech frames; the refinement (150
// frames) may raise it, by at most 3 dB from the first decision.
func TestLevelerQuietCallRaisedLateAndCapped(t *testing.T) {
	m := levelerMeter(t)
	got := levelRun(m, 2, -47, -47)
	if got[0] != 0 || got[1] != 3 {
		t.Errorf("answers %v, want 0 then +3", got)
	}
}

// A loud steady call is cut at the first decision, 50 speech frames in, with
// no step limit on that first decision, and the refinement keeps it.
func TestLevelerLoudCallCutAtFirstDecision(t *testing.T) {
	m := levelerMeter(t)
	got := levelRun(m, 3, -21, -21)
	if math.Abs(got[0]+17) > 1e-9 || got[1] != -17 {
		t.Errorf("answers %v, want -17 throughout", got)
	}
}

// The refinement raises at most 3 dB from the first decision, cuts in full,
// and moves only for a target at least 3 dB away; a new call starts fresh.
func TestLevelerRefinementStep(t *testing.T) {
	m := levelerMeter(t)
	for i, c := range []struct {
		first, second float64 // P.56 readings
		want          float64 // the refinement
	}{
		{-20, -19, -18},   // target -19: within 3 dB of -18, kept
		{-20, -21.5, -18}, // target -16.5: 1.5 away, kept
		{-20, -23, -15},   // target -15: 3 away, moves
		{-20, -30, -15},   // target -8: 10 away, limited to 3
		{-20, -50, -15},   // target 12 -> quiet, still limited
		{-20, -39, -15},   // target 0 (deadband): -18 away, limited to 3
		{-20, -16, -22},   // target -22: 4 louder, a cut in full
		{-20, -10, -24},   // target -28, clamped to the -24 limit
	} {
		got := levelRun(m, uint64(10+i), c.first, c.second)
		if math.Abs(got[0]+18) > 1e-9 || math.Abs(got[1]-c.want) > 1e-9 {
			t.Errorf("case %d: answers %v, want -18 then %v", i, got, c.want)
		}
	}
	if g := levelRun(m, 50, -20); math.Abs(g[0]+18) > 1e-9 {
		t.Errorf("new call first answer %v", g)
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

// settleRun plays frames through a gain meter the way the RF endpoint does
// and asks the leveler at the first and the settle mark, returning the answers
// and the estimator names.
func settleRun(m *hatMeter, call uint64, frames []dmr.AMBE) (answers []float64) {
	gm := dmr.GainMeter{SkipVoice: rf.LevelSkipFrames}
	next := rf.LevelSpeechFrames
	for _, f := range frames {
		gm.Add(f)
		if next == 0 {
			continue
		}
		if r := gm.Result(); r.MedianFrames >= next {
			answers = append(answers, m.level(rf.LevelRequest{Slot: 2, Call: call, SrcID: 1234567, TG: 91,
				ActivePowDb: r.FramesPowDb, MedianDb: r.MedianDb, SpeechFrames: r.MedianFrames}))
			if next == rf.LevelSpeechFrames {
				next = rf.LevelSettleFrames
			} else {
				next = 0
			}
		}
	}
	return answers
}

// A call that alternates loud and quiet every second gets two corrections at
// most, the second within 3 dB of the first.
func TestLevelerAlternatingCall(t *testing.T) {
	var frames []dmr.AMBE
	for i := range 10 {
		b2 := 31
		if i%2 == 1 {
			b2 = 12
		}
		for range 50 {
			frames = append(frames, levelFrameBits(40, b2))
		}
	}
	m := levelerMeter(t)
	got := settleRun(m, 60, frames)
	if len(got) != 2 {
		t.Fatalf("answers %v, want two", got)
	}
	if got[0] >= 0 {
		t.Errorf("a loud call was not cut: %v", got)
	}
	if math.Abs(got[1]-got[0]) > HatLevelStepDb+1e-9 {
		t.Errorf("the second correction moved %.1f dB: %v", got[1]-got[0], got)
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
	req := rf.LevelRequest{Slot: 2, Call: 1, SrcID: 1234567, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames} // est -30: -8 dB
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

// A call that reads below the floor is never raised, at the refinement
// either; one above it is raised there (by at most 3 dB), and a loud one is
// still cut.
func TestLevelerNoBoostBelowFloor(t *testing.T) {
	m := levelerMeter(t)
	for i, g := range levelRun(m, 20, -68, -68) {
		if g != 0 {
			t.Errorf("-68 dBov raised at update %d: %v", i, g)
		}
	}
	if got := levelRun(m, 21, -48, -48); got[0] != 0 || got[1] != 3 {
		t.Errorf("-48 dBov: %v, want 0 then +3", got)
	}
	if got := levelRun(m, 22, -20); got[0] >= 0 {
		t.Errorf("a loud call was not cut: %v", got)
	}
	// Below the floor at the refinement after a first decision that cut.
	if got := levelRun(m, 23, -30, -68); got[1] > 0 || got[1] < got[0] {
		t.Errorf("raised below the floor: %v", got)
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

// A station's call that reached the first decision enters the memory when it
// ends, at its decoded P.56 level (the estimate only when too little was
// decoded); its next call is leveled at the header and holds that correction,
// and its level joins the average. The Other stations entry says so.
func TestLevelerMemoryFlow(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.tg = 91
	const src = 1234567
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 1, SrcID: src, TG: 91}); ok {
		t.Fatal("an unknown station was leveled at the header")
	}
	req := rf.LevelRequest{Slot: 2, Call: 1, SrcID: src, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
	if got := m.level(req); math.Abs(got+8) > 1e-9 {
		t.Fatalf("first call: %v", got)
	}
	r.netCall(1, src, 999, 100, 20)
	othersCallsN(t, e, 1)
	loud := toneDb(2000) // what 100 frames of amplitude 20 decode to
	if v, ok := memGet(m, src); !ok || math.Abs(v-loud) > 0.05 {
		t.Fatalf("remembered %v %v, want the decoded %v, not the estimate -30", v, ok, loud)
	}
	corr := levelCorrection(loud, HatLevelBoostFrames)
	if h := e.HatLevelNow(); !h.MemoryOn || h.MemoryStations != 1 || h.Others[0].FromMemory {
		t.Errorf("snapshot %+v / %+v", h, h.Others[0])
	}
	// The next call: corrected at the header, and the leveler's answers hold it.
	if got, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 2, SrcID: src, TG: 91}); !ok || math.Abs(got-corr) > 0.05 {
		t.Fatalf("header: %v %v, want %v", got, ok, corr)
	}
	req.Call, req.ActivePowDb = 2, -50-HatDefaultGapDb // reads far quieter now
	for _, n := range []int{rf.LevelSpeechFrames, rf.LevelSettleFrames} {
		req.SpeechFrames = n
		if got := m.level(req); math.Abs(got-corr) > 0.05 {
			t.Errorf("at %d speech frames: %v, want the remembered %v", n, got, corr)
		}
	}
	r.netCall(2, src, 999, 100, 10) // 6 dB quieter
	othersCallsN(t, e, 2)
	quiet := toneDb(1000)
	if v, _ := memGet(m, src); math.Abs(v-(0.7*loud+0.3*quiet)) > 0.05 {
		t.Errorf("average %v, want %v", v, 0.7*loud+0.3*quiet)
	}
	if o := e.HatLevelNow().Others[0]; !o.FromMemory || math.Abs(o.LevelDb-round1(corr)) > 1e-9 {
		t.Errorf("other %+v", o)
	}
	// Clearing empties it.
	if h := e.HatForget(); h.MemoryStations != 0 {
		t.Errorf("after forget: %d stations", h.MemoryStations)
	}
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 3, SrcID: src, TG: 91}); ok {
		t.Error("a forgotten station was leveled at the header")
	}
}

// A call that never reached the first decision, one from the radio's own ID,
// and one with the memory or the leveler off add nothing to the memory.
func TestLevelerMemoryOnlyLeveledCalls(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.tg = 91
	// Not asked: 100 frames of audio, but no leveler answer for the call.
	r.netCall(1, 4001, 999, 100, 20)
	othersCallsN(t, e, 1)
	// From the radio's own ID: asked here by hand, but the call is skipped.
	m.level(rf.LevelRequest{Slot: 2, Call: 2, SrcID: 999, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames})
	r.netCall(2, 999, 999, 100, 20)
	// Memory off: the call is leveled but not remembered.
	m.setMemory(false)
	m.level(rf.LevelRequest{Slot: 2, Call: 3, SrcID: 4003, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames})
	r.netCall(3, 4003, 999, 100, 20)
	othersCallsN(t, e, 2)
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 4, SrcID: 4003, TG: 91}); ok {
		t.Error("memory off: leveled at the header")
	}
	m.setMemory(true)
	if h := e.HatLevelNow(); h.MemoryStations != 0 {
		t.Errorf("%d stations remembered, want 0", h.MemoryStations)
	}
	// Leveler off: no memory either.
	m.setLeveler(false)
	m.mu.Lock()
	m.lvl[2] = hatLevelRec{call: 5, est: -30, has: true}
	m.mu.Unlock()
	r.netCall(5, 4005, 999, 100, 20)
	othersCallsN(t, e, 3)
	if h := e.HatLevelNow(); h.MemoryStations != 0 {
		t.Errorf("leveler off: %d stations remembered", h.MemoryStations)
	}
}

// A remembered level is turned into a correction by the usual rules: the
// deadband, the -24 and +6 caps, a raise at once (the memory is from earlier
// calls) and never below the -50 dBov floor.
func TestLevelerMemoryHeaderRules(t *testing.T) {
	_, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	for i, c := range []struct{ est, want float64 }{{-38, 0}, {-36, 0}, {-26, -12}, {0, -24}, {-44, 6}, {-48, 6}, {-50, 6}, {-55, 0}, {-70, 0}} {
		src := uint32(100 + i)
		m.mu.Lock()
		m.mem.update(dmrKey(src), c.est)
		m.mu.Unlock()
		got, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: uint64(i + 1), SrcID: src, TG: 91})
		if !ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("est %v: %v %v, want %v", c.est, got, ok, c.want)
		}
	}
	m.setLeveler(false)
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 50, SrcID: 100, TG: 91}); ok {
		t.Error("leveler off: leveled at the header")
	}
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

// A YSF call is leveled and remembered by callsign, and the next call of the
// same station (any case, with a suffix) is corrected from its header; an NXDN
// call with a DMR-looking ID of the same digits is another station. The
// snapshot names each call's mode and the YSF callsign, and forgetting empties
// everything.
func TestLevelerYSFAndNXDNFlow(t *testing.T) {
	e, r := hatModeEngine(t, &toneAMBE{}, HatYSF, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	call := func(ev rf.NetTapEvent, n int) {
		for i := range n {
			for len(m.netJobs) > hatQueue/2 {
				time.Sleep(time.Millisecond)
			}
			ev.Frame = [7]byte{20, byte(i >> 8), byte(i)}
			f(ev)
		}
		ev.End = true
		f(ev)
	}
	ysfCall := func(id uint64, src string) rf.NetTapEvent {
		return rf.NetTapEvent{Slot: 2, Call: id, Mode: mode.YSF, Src: src}
	}
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 1, Mode: mode.YSF, Src: "N1CALL-7"}); ok {
		t.Fatal("an unknown YSF station was leveled at the header")
	}
	req := rf.LevelRequest{Slot: 2, Call: 1, Mode: mode.YSF, Src: "N1CALL-7", ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
	if got := m.level(req); math.Abs(got+8) > 1e-9 {
		t.Fatalf("first YSF call: %v, want -8", got)
	}
	call(ysfCall(1, "N1CALL-7"), 100)
	othersCallsN(t, e, 1)
	corr := levelCorrection(toneDb(2000), HatLevelBoostFrames) // the decoded level is what is remembered
	if o := e.HatLevelNow().Others[0]; o.Mode != HatModeYSF || o.Src != "N1CALL-7" || o.SrcID != 0 || o.LevelDb != -8 {
		t.Errorf("other %+v", o)
	}
	if got, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 2, Mode: mode.YSF, Src: "n1call/p"}); !ok || math.Abs(got-corr) > 0.05 {
		t.Errorf("same YSF station, other spelling: %v %v, want %v from memory", got, ok, corr)
	}
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 3, Mode: mode.NXDN, SrcID: 1234}); ok {
		t.Error("an NXDN ID was taken for a YSF callsign")
	}
	// An NXDN call is remembered under its own prefix.
	req = rf.LevelRequest{Slot: 2, Call: 4, Mode: mode.NXDN, SrcID: 1234, TG: 2002, ActivePowDb: -26 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
	if got := m.level(req); got >= 0 {
		t.Fatalf("a loud NXDN call: %v, want a cut", got)
	}
	call(rf.NetTapEvent{Slot: 2, Call: 4, Mode: mode.NXDN, SrcID: 1234, TG: 2002}, 100)
	othersCallsN(t, e, 2)
	if h := e.HatLevelNow(); h.MemoryStations != 2 || h.Others[0].Mode != HatModeNXDN || h.Others[0].SrcID != 1234 {
		t.Errorf("snapshot %d stations, other %+v", h.MemoryStations, h.Others[0])
	}
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 5, Mode: mode.BM, SrcID: 1234, TG: 91}); ok {
		t.Error("a DMR ID was taken for an NXDN ID")
	}
	if h := e.HatForget(); h.MemoryStations != 0 {
		t.Errorf("after forget: %d stations", h.MemoryStations)
	}
	if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: 6, Mode: mode.YSF, Src: "N1CALL"}); ok {
		t.Error("a forgotten YSF station was leveled at the header")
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
		req := rf.LevelRequest{Slot: 2, Call: ev.Call, Mode: ev.Mode, Src: ev.Src, SrcID: ev.SrcID, ActivePowDb: -26 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
		if got := m.level(req); got != 0 {
			t.Errorf("%s: own call leveled by %v", ev.Mode, got)
		}
		if _, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: ev.Call, Mode: ev.Mode, Src: ev.Src, SrcID: ev.SrcID}); ok {
			t.Errorf("%s: own call leveled at the header", ev.Mode)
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

// A leveled call logs exactly one Info line "hat leveler", at its end, naming
// the caller; the decision and the refinement log at debug only.
func TestLevelerLogsOneLinePerCall(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	m.setBase(-20)
	r.tg = 91
	const src = 1234567
	req := rf.LevelRequest{Slot: 2, Call: 1, SrcID: src, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
	m.level(req)
	req.SpeechFrames = rf.LevelSettleFrames
	m.level(req)
	r.netCall(1, src, 999, 100, 20)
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
	for _, want := range []string{`msg="hat leveler"`, "slot=2", "mode=dmr", "caller=1234567", "by=power", "estimateDbov=-30", "correctionDb=-8", "refined=false", "capped=true", "heldMs=0"} {
		if !strings.Contains(info[0], want) {
			t.Errorf("line lacks %q: %s", want, info[0])
		}
	}
	if !strings.Contains(buf.String(), "level=DEBUG msg=\"hat leveler: decision\"") {
		t.Errorf("no debug decision line:\n%s", buf.String())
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
			if rec.mem || rec.targetDb != target || refs != 0 || mem != 0 {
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
	// A call that is not the Bridge's ignores the trim.
	req.Call, req.Bridge = 3, false
	if c := m.level(req); c != -8 {
		t.Errorf("a network call got %v with a trim of 4, want -8", c)
	}
}

// ask is one question of the RF endpoint to the leveler for the DMR station
// 1234567 on slot 2, at the early, first or settle mark, with a call at the
// given P.56 level (dBov, under the default gap).
func ask(m *hatMeter, call uint64, mark string, p56 float64) float64 {
	n := map[string]int{"early": rf.LevelEarlyFrames, "first": rf.LevelSpeechFrames, "settle": rf.LevelSettleFrames}[mark]
	return m.level(rf.LevelRequest{Slot: 2, Call: call, SrcID: 1234567, TG: 91, ActivePowDb: p56 - HatDefaultGapDb, SpeechFrames: n, Early: mark == "early"})
}

// remembered starts a call of the station from a remembered level of est and
// gives the correction the header got.
func remembered(t *testing.T, m *hatMeter, call uint64, est float64) float64 {
	t.Helper()
	m.setMemory(true)
	m.mu.Lock()
	m.mem.update(dmrKey(1234567), est)
	m.mu.Unlock()
	corr, ok := m.levelStart(rf.LevelStart{Slot: 2, Call: call, SrcID: 1234567, TG: 91})
	if !ok {
		t.Fatal("a remembered station was not leveled at the header")
	}
	return corr
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// The early question cuts a call that is at least HatLevelEarlyDb over the
// target and leaves the others alone, and is not a decision.
func TestLevelerEarlyCutsOnlyHotCalls(t *testing.T) {
	m := levelerMeter(t)
	// -24 dBov is 14 dB over the -38 target: cut in full at once.
	if got := ask(m, 1, "early", -24); !near(got, -14) {
		t.Errorf("hot early: %v, want -14", got)
	}
	// -33 is 5 dB over: the first decision's business.
	if got := ask(m, 2, "early", -33); got != 0 {
		t.Errorf("early at -33: %v, want 0", got)
	}
	// Just under the early threshold.
	if got := ask(m, 3, "early", HatDefaultRefDb+HatLevelEarlyDb-0.1); got != 0 {
		t.Errorf("early just under the threshold: %v", got)
	}
	if got := ask(m, 4, "early", HatDefaultRefDb+HatLevelEarlyDb); !near(got, -10) {
		t.Errorf("early at the threshold: %v, want -10", got)
	}
	// A quiet call is never raised early.
	if got := ask(m, 5, "early", -50); got != 0 {
		t.Errorf("quiet early: %v", got)
	}
	// An early answer that did not cut is no decision: the first one still
	// is, and is not a refinement.
	ask(m, 6, "early", -33)
	if got := ask(m, 6, "first", -24); !near(got, -14) {
		t.Errorf("first after a plain early: %v", got)
	}
	m.mu.Lock()
	rec := m.lvl[2]
	m.mu.Unlock()
	if rec.refined || rec.early {
		t.Errorf("record %+v: the first decision is not a refinement and no early cut was made", rec)
	}
}

// After an early cut the 1 s decision decides fresh: it keeps or deepens the
// cut, and eases it by at most HatLevelStepDb; the 3 s mark refines as usual.
func TestLevelerEarlyCutThenFirstDecision(t *testing.T) {
	for _, c := range []struct {
		name         string
		first, third float64 // P.56 readings at the first and the settle mark
		wantFirst    float64
		wantThird    float64
	}{
		{"kept", -24, -24, -14, -14},
		{"deepened", -14, -14, -24, -24},
		{"eased by a step", -38, -38, -11, -8}, // 0 wanted; at most +3 each mark
		{"within a step", -26, -26, -14, -14},  // wants -12: 2 dB away, kept
	} {
		m := levelerMeter(t)
		if got := ask(m, 1, "early", -24); !near(got, -14) {
			t.Fatalf("%s: early %v", c.name, got)
		}
		g1 := ask(m, 1, "first", c.first)
		g3 := ask(m, 1, "settle", c.third)
		if !near(g1, c.wantFirst) || !near(g3, c.wantThird) {
			t.Errorf("%s: answers %v, %v; want %v, %v", c.name, g1, g3, c.wantFirst, c.wantThird)
		}
		m.mu.Lock()
		rec := m.lvl[2]
		m.mu.Unlock()
		if !rec.early {
			t.Errorf("%s: the record does not note the early cut", c.name)
		}
	}
}

// A call from memory is cut early only for a very hot reading that also wants
// at least a step more cut than the memory gave.
func TestLevelerEarlyOnMemoryCall(t *testing.T) {
	m := levelerMeter(t)
	if got := remembered(t, m, 1, -30); !near(got, -8) {
		t.Fatalf("header: %v", got)
	}
	// Hot (14 dB over) but only 6 dB more than the memory's -8: wants -14,
	// 6 more cut, so it cuts.
	if got := ask(m, 1, "early", -24); !near(got, -14) {
		t.Errorf("hot memory call: %v, want -14", got)
	}
	// Not hot enough: 9 dB over, the memory's -8 stays.
	m2 := levelerMeter(t)
	remembered(t, m2, 1, -30)
	if got := ask(m2, 1, "early", -29); !near(got, -8) {
		t.Errorf("early at -29: %v, want the remembered -8", got)
	}
	// Hot enough but within a step of the memory: -8 stays.
	m3 := levelerMeter(t)
	remembered(t, m3, 1, -27) // -11
	if got := ask(m3, 1, "early", -27.5); !near(got, -11) {
		t.Errorf("early at -27.5 with memory -11: %v", got)
	}
	// A quiet reading never raises a memory call.
	m4 := levelerMeter(t)
	remembered(t, m4, 1, -30)
	if got := ask(m4, 1, "early", -50); !near(got, -8) {
		t.Errorf("quiet early on a memory call: %v", got)
	}
}

// A call from memory is overridden downward when the live reading wants at
// least a step more cut than the memory gave, at the 1 s or the 3 s mark, and
// never raised above the memory's correction.
func TestLevelerMemoryOverriddenDownward(t *testing.T) {
	m := levelerMeter(t)
	if got := remembered(t, m, 1, -30); !near(got, -8) { // remembered -30: -8
		t.Fatalf("header: %v", got)
	}
	// Louder than remembered by 5 dB at 1 s: -25 wants -13, 5 dB more cut.
	if got := ask(m, 1, "first", -25); !near(got, -13) {
		t.Errorf("1 s, 5 dB hotter: %v, want -13", got)
	}
	m.mu.Lock()
	rec := m.lvl[2]
	m.mu.Unlock()
	if !rec.refined || rec.by != "power" || !rec.mem || !near(rec.memDb, -8) || !near(rec.est, -25) {
		t.Errorf("record %+v: want refined, by power, still from memory with its -8", rec)
	}
	// At 3 s it reads hotter still: cut in full, not a step.
	if got := ask(m, 1, "settle", -20); !near(got, -18) {
		t.Errorf("3 s, hotter still: %v, want -18", got)
	}

	// A reading 2 dB hotter than remembered is within a step: -8 stays, by memory.
	m2 := levelerMeter(t)
	remembered(t, m2, 1, -30)
	for _, mark := range []string{"first", "settle"} {
		if got := ask(m2, 1, mark, -28); !near(got, -8) {
			t.Errorf("%s, 2 dB hotter: %v, want -8", mark, got)
		}
	}
	m2.mu.Lock()
	rec = m2.lvl[2]
	m2.mu.Unlock()
	if rec.refined || rec.by != "memory" || !near(rec.est, -28) || !rec.has {
		t.Errorf("record %+v: want unrefined by memory, the live estimate kept", rec)
	}

	// Quieter than remembered: never raised, at either mark.
	m3 := levelerMeter(t)
	remembered(t, m3, 1, -30)
	for _, mark := range []string{"first", "settle"} {
		if got := ask(m3, 1, mark, -48); !near(got, -8) {
			t.Errorf("%s, much quieter: %v, want the remembered -8", mark, got)
		}
	}

	// Overridden at 1 s, then reading quiet at 3 s: eased by at most a step,
	// and never above the remembered -8.
	m4 := levelerMeter(t)
	remembered(t, m4, 1, -30)
	ask(m4, 1, "first", -20) // -18
	if got := ask(m4, 1, "settle", -48); !near(got, -15) {
		t.Errorf("3 s after an override, quiet: %v, want -15", got)
	}
	m5 := levelerMeter(t)
	remembered(t, m5, 1, -30)
	ask(m5, 1, "first", -26) // -12
	if got := ask(m5, 1, "settle", -48); !near(got, -9) {
		t.Errorf("eased: %v, want -9", got)
	}
}

// A call that came back to the remembered correction reads as from memory.
func TestLevelerMemoryEarlyCutThenFirstBack(t *testing.T) {
	m := levelerMeter(t)
	remembered(t, m, 1, -30) // -8
	if got := ask(m, 1, "early", -24); !near(got, -14) {
		t.Fatalf("early %v", got)
	}
	// The first decision reads the memory's own level again: eased toward -8,
	// at most a step.
	if got := ask(m, 1, "first", -30); !near(got, -11) {
		t.Errorf("first: %v, want -11", got)
	}
	if got := ask(m, 1, "settle", -30); !near(got, -8) {
		t.Errorf("settle: %v, want -8", got)
	}
	m.mu.Lock()
	rec := m.lvl[2]
	m.mu.Unlock()
	if rec.by != "memory" || !near(rec.db, rec.memDb) {
		t.Errorf("record %+v", rec)
	}
}

// The call's Info line carries the whole call's level as it arrived, the
// level after the final correction, and whether it was cut early; a Bridge
// call (never decoded) has no level fields.
func TestLevelerLogLineLevels(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	m := r.meter
	m.setLeveler(true)
	r.tg = 91
	const src = 1234567
	ask(m, 1, "early", -24) // cut early
	ask(m, 1, "first", -24)
	ask(m, 1, "settle", -24)
	r.netCall(1, src, 999, 100, 20)
	othersCallsN(t, e, 1)
	var line string
	for _, l := range infoLines(buf) {
		if strings.Contains(l, "hat leveler") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no line:\n%s", buf.String())
	}
	var call, out float64
	i := strings.Index(line, "callDbov=")
	if i < 0 || !strings.Contains(line, "early=true") || !strings.Contains(line, "outDbov=") {
		t.Fatalf("line lacks callDbov, outDbov or early=true: %s", line)
	}
	if _, err := fmt.Sscanf(line[i:], "callDbov=%g", &call); err != nil {
		t.Fatal(err)
	}
	j := strings.Index(line, "outDbov=")
	if _, err := fmt.Sscanf(line[j:], "outDbov=%g", &out); err != nil {
		t.Fatal(err)
	}
	if math.Abs(out-(call-14)) > 0.11 || !strings.Contains(line, "correctionDb=-14") {
		t.Errorf("callDbov %v outDbov %v: want out = call - 14: %s", call, out, line)
	}
}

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

// holdPollWait polls the hold as the endpoint does until it says something.
func holdPollWait(t *testing.T, m *hatMeter, call uint64) rf.HoldPoll {
	t.Helper()
	var p rf.HoldPoll
	hatWait(t, "the hold's answer", func() bool {
		p = m.holdPoll(2, call)
		return p.Ready || p.Fallback
	})
	return p
}

func holdMeter(t *testing.T, voc vocoder.AMBE) (*Engine, *tapRF) {
	t.Helper()
	e, r := hatMeterEngine(t, voc, nil)
	r.meter.setLeveler(true)
	r.meter.setMemory(true)
	r.tg = 91
	return e, r
}

// A new station's call is decided from the decoded audio once it has
// HatHoldSpeech of speech: the correction toward the target at the decoded
// P.56 level, which may be a boost up to HatLevelMaxDb even this early (a
// quiet call heard for 0.6 s), unlike the estimate's.
func TestHoldDecidesFromDecodedAudio(t *testing.T) {
	for _, c := range []struct {
		name string
		amp  byte
		want float64
	}{
		{"hot call is cut", 20, HatDefaultRefDb - toneDb(2000)},
		{"quiet call is raised", 3, HatDefaultRefDb - toneDb(300)},
		{"call in the deadband is left", 8, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, r := holdMeter(t, &toneAMBE{})
			m := r.meter
			if !m.holdBegin(rf.LevelStart{Slot: 2, Call: 1, SrcID: 1234567, TG: 91}) {
				t.Fatal("a new station was not held")
			}
			// Fewer frames than HatHoldSpeech: no decision yet.
			r.netFrames(1, 1234567, 0, 20, c.amp)
			hatWait(t, "the frames to be decoded", func() bool { return len(m.netJobs) == 0 })
			time.Sleep(20 * time.Millisecond)
			if p := m.holdPoll(2, 1); p.Ready || p.Fallback {
				t.Fatalf("decided on 0.4 s: %+v", p)
			}
			r.netFrames(1, 1234567, 20, 30, c.amp)
			p := holdPollWait(t, m, 1)
			if !p.Ready || math.Abs(p.Db-c.want) > 0.3 {
				t.Fatalf("poll %+v, want ready at %v", p, c.want)
			}
			m.mu.Lock()
			rec := m.lvl[2]
			m.mu.Unlock()
			if rec.call != 1 || rec.by != "decoded" || !rec.has || math.Abs(rec.db-p.Db) > 1e-9 || rec.early || rec.mem {
				t.Errorf("rec %+v", rec)
			}
			if c.want > 0 && p.Db > HatLevelMaxDb {
				t.Errorf("boost %v over the limit", p.Db)
			}
		})
	}
}

// A call from a station the node is not to level (its own), or with the
// leveler off, is not held; neither is one when the vocoder is known down.
func TestHoldBeginRefusals(t *testing.T) {
	_, r := holdMeter(t, &toneAMBE{})
	m := r.meter
	m.setOwn("N0CALL", 4321)
	if m.holdBegin(rf.LevelStart{Slot: 2, Call: 1, Mode: "ysf", Src: "N0CALL-7"}) {
		t.Error("the node's own call was held")
	}
	if !m.holdBegin(rf.LevelStart{Slot: 2, Call: 2, Mode: "ysf", Src: "N1CALL"}) {
		t.Error("another station was not held")
	}
	m.setLeveler(false)
	if m.holdBegin(rf.LevelStart{Slot: 2, Call: 3, SrcID: 1234567}) {
		t.Error("held with the leveler off")
	}
	m.setLeveler(true)
	m.downUntil.Store(time.Now().Add(time.Minute).UnixNano())
	if m.holdBegin(rf.LevelStart{Slot: 2, Call: 4, SrcID: 1234567}) {
		t.Error("held while the vocoder is backing off")
	}
}

// When the vocoder fails, the held call falls back to the estimate at once,
// the call is still played and, with too little decoded, the memory takes the
// estimate as before.
func TestHoldFallsBackWhenTheVocoderFails(t *testing.T) {
	_, r := holdMeter(t, &toneAMBE{err: errors.New("no vocoder")})
	m := r.meter
	if !m.holdBegin(rf.LevelStart{Slot: 2, Call: 1, SrcID: 1234567, TG: 91}) {
		t.Fatal("not held")
	}
	r.netFrames(1, 1234567, 0, 3, 20)
	if p := holdPollWait(t, m, 1); !p.Fallback || p.Ready {
		t.Fatalf("poll %+v, want fallback", p)
	}
	// The estimate decided this call (asked by hand, as the endpoint does).
	req := rf.LevelRequest{Slot: 2, Call: 1, SrcID: 1234567, TG: 91, ActivePowDb: -30 - HatDefaultGapDb, SpeechFrames: rf.LevelSpeechFrames}
	if got := m.level(req); math.Abs(got+8) > 1e-9 {
		t.Fatalf("estimate: %v, want -8", got)
	}
	r.netFrames(1, 1234567, 3, 97, 20)
	r.send2end(1, 1234567)
	hatWait(t, "the estimate to be remembered", func() bool { _, ok := memGet(m, 1234567); return ok })
	if v, _ := memGet(m, 1234567); math.Abs(v+30) > 1e-9 {
		t.Errorf("remembered %v, want the estimate -30", v)
	}
	// After three failures the vocoder is backing off: new stations are not held.
	if m.holdBegin(rf.LevelStart{Slot: 2, Call: 2, SrcID: 1234567, TG: 91}) {
		t.Error("held while the vocoder is down")
	}
}

// send2end ends the network call id of src on slot 2.
func (r *tapRF) send2end(id uint64, src uint32) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: 999, End: true})
}

// A frame the queue dropped means the meter is behind: the hold gives up.
func TestHoldFallsBackWhenTheMeterIsBehind(t *testing.T) {
	_, r := holdMeter(t, &toneAMBE{})
	m := r.meter
	if !m.holdBegin(rf.LevelStart{Slot: 2, Call: 1, SrcID: 1234567, TG: 91}) {
		t.Fatal("not held")
	}
	if p := m.holdPoll(2, 1); p.Ready || p.Fallback {
		t.Fatalf("poll %+v", p)
	}
	m.netLost.Add(1)
	if p := m.holdPoll(2, 1); !p.Fallback {
		t.Errorf("poll %+v, want fallback", p)
	}
	if p := m.holdPoll(2, 99); !p.Fallback {
		t.Errorf("another call: %+v, want fallback", p)
	}
}

// The 3 s question uses the decoded level when the meter has enough of the
// call, else the estimate; a meter that fell behind is not trusted.
func TestLevelUsesDecodedAudioAtLaterMarks(t *testing.T) {
	_, r := holdMeter(t, &toneAMBE{})
	m := r.meter
	loud := toneDb(2000)
	r.netFrames(5, 1234567, 0, 170, 20)
	hatWait(t, "the call to be decoded", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.dec[2].call == 5 && m.dec[2].speech >= 3*time.Second
	})
	// The estimate says the call is far too quiet (+6); the decoded level says it is loud.
	req := rf.LevelRequest{Slot: 2, Call: 5, SrcID: 1234567, TG: 91, ActivePowDb: -50 - HatDefaultGapDb, SpeechFrames: rf.LevelSettleFrames}
	want := HatDefaultRefDb - loud
	if got := m.level(req); math.Abs(got-want) > 0.3 {
		t.Errorf("settle: %v, want the decoded %v", got, want)
	}
	m.mu.Lock()
	rec := m.lvl[2]
	m.mu.Unlock()
	if rec.by != "decoded" || math.Abs(rec.estUsed-loud) > 0.3 {
		t.Errorf("rec %+v", rec)
	}
	// Behind: the estimate decides.
	m.netLost.Add(1)
	req.Call = 5
	m.mu.Lock()
	delete(m.lvl, 2)
	m.mu.Unlock()
	if got := m.level(req); got != HatLevelMaxDb {
		t.Errorf("meter behind: %v, want the estimate's +6", got)
	}
	// Too little decoded for the mark (a call that just began): the estimate.
	r.netFrames(6, 1234567, 0, 10, 20)
	hatWait(t, "the new call to be decoded", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.dec[2].call == 6
	})
	req.Call = 6
	m.mu.Lock()
	delete(m.lvl, 2)
	m.mu.Unlock()
	if got := m.level(req); got != HatLevelMaxDb {
		t.Errorf("too little decoded: %v, want the estimate's +6", got)
	}
}

// The call's log line says how long it was held and that it was decided on
// decoded audio.
func TestLevelerLogsHeldTime(t *testing.T) {
	buf := &lockedBuf{}
	hatTestLog = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { hatTestLog = nil })
	e, r := holdMeter(t, &toneAMBE{})
	m := r.meter
	if !m.holdBegin(rf.LevelStart{Slot: 2, Call: 1, SrcID: 1234567, TG: 91}) {
		t.Fatal("not held")
	}
	r.netFrames(1, 1234567, 0, 50, 20)
	if p := holdPollWait(t, m, 1); !p.Ready {
		t.Fatalf("poll %+v", p)
	}
	m.holdDone(2, 1, 740*time.Millisecond)
	r.netFrames(1, 1234567, 50, 100, 20)
	r.send2end(1, 1234567)
	othersCallsN(t, e, 1)
	var line string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=INFO") && strings.Contains(l, "hat leveler") {
			line = l
		}
	}
	for _, want := range []string{"by=decoded", "heldMs=740", "callDbov=-27.3", "early=false"} {
		if !strings.Contains(line, want) {
			t.Errorf("line lacks %q: %s", want, line)
		}
	}
}
