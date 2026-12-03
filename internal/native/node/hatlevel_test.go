package node

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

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
	meter *hatMeter
}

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
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, Frame: [7]byte{amp, byte(i >> 8), byte(i)}})
	}
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, End: true})
}

// refCallsN waits until the reference holds n calls.
func refCallsN(t *testing.T, e *Engine, n int) {
	t.Helper()
	hatWait(t, "reference calls", func() bool { return e.HatLevelNow().RefCalls == n })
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
		r.send(rf.TapEvent{Slot: 2, Call: id, SrcID: 1234567, Frame: [7]byte{amp, byte(i >> 8), byte(i)}})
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
	mc := &MMDVMConfig{RXFreqHz: 441000000}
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
	if h.TargetDb != HatDefaultRefDb || h.RefDb != -38 || !h.RefDefault || h.RefReady || h.RefCalls != 0 || h.OKDb != 3 || h.MinSpeechSec != 2 || h.Vocoder != "ok" {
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

// Until three calls of other stations are heard the reference is the
// provisional default; then it is their median, of the last HatRefN, and the
// card judges against it. The Audio tab's target no longer matters.
func TestHatReference(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, func(c *Config) { c.Station.Advanced.RxAGCTarget = -30 })
	if h := e.HatLevelNow(); h.RefDb != -38 || !h.RefDefault || h.RefReady || h.RefCalls != 0 || h.TargetDb != -38 {
		t.Fatalf("start %+v", h)
	}
	r.netCall(1, 111, 999, 150, 5) // about -39
	r.netCall(2, 112, 999, 150, 5)
	refCallsN(t, e, 2)
	if h := e.HatLevelNow(); !h.RefDefault || h.RefReady || h.RefDb != -38 {
		t.Errorf("two calls: %+v", h)
	}
	r.netCall(3, 113, 999, 150, 20) // about -27
	refCallsN(t, e, 3)
	h := e.HatLevelNow()
	if !h.RefReady || h.RefDefault || h.RefCalls != 3 || math.Abs(h.RefDb-toneDb(500)) > 1 || h.TargetDb != h.RefDb {
		t.Fatalf("three calls: %+v (median is the -39 call)", h)
	}
	// The radio is judged against it: a call as loud as the median is good.
	r.call(10, 150, 5, true)
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	if res := e.HatLevelNow().History[0]; res.Verdict != HatOK || math.Abs(res.DeltaDb) > 1 {
		t.Errorf("result %+v", res)
	}
}

// refDb is the median (the mean of the middle two when even), ready from
// HatRefMinCalls, the default before.
func TestRefDb(t *testing.T) {
	for _, c := range []struct {
		in    []float64
		want  float64
		calls int
		ready bool
	}{
		{nil, HatDefaultRefDb, 0, false},
		{[]float64{-20, -30}, HatDefaultRefDb, 2, false},
		{[]float64{-30, -20, -50}, -30, 3, true},
		{[]float64{-30, -20, -50, -40}, -35, 4, true},
		{[]float64{-30.04, -30.04, -30.04}, -30, 3, true},
	} {
		got, n, ready := refDb(c.in)
		if got != c.want || n != c.calls || ready != c.ready {
			t.Errorf("refDb(%v) = %v, %d, %v; want %v, %d, %v", c.in, got, n, ready, c.want, c.calls, c.ready)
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
	if db, n, ready := m.reference(); db != -30 || n != HatRefN || !ready {
		t.Errorf("reference %v %d %v", db, n, ready)
	}
}

// Calls from the radio's own ID (a parrot echoing the owner) and calls too
// short to judge are not other stations.
func TestHatReferenceExclusions(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	r.netCall(1, 999, 999, 150, 20) // the radio's own ID
	r.netCall(2, 111, 999, 50, 20)  // 1 s: too short
	r.netCall(3, 112, 999, 150, 20) // a real one: the only one that counts
	refCallsN(t, e, 1)
	time.Sleep(50 * time.Millisecond)
	if n := e.HatLevelNow().RefCalls; n != 1 {
		t.Errorf("%d reference calls, want 1", n)
	}
	// With no known radio ID, a call from ID 0 is kept (nothing to compare).
	r.netCall(4, 0, 0, 150, 20)
	refCallsN(t, e, 2)
}

// The offset is the vocoder path's RX target minus the reference, clamped
// to 0..24 dB.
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
	refCallsN(t, e, 3)
	e.mu.Lock()
	got := e.hatOffsetLocked()
	e.mu.Unlock()
	if want := hatOffset(-25, toneDb(2000)); math.Abs(got-want) > 0.1 || got > 3 {
		t.Errorf("learned offset %v, want %v", got, want)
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
			TargetDb   float64
			RefDb      float64
			RefCalls   int
			RefReady   bool
			RefDefault bool
			History    []struct {
				Verdict string
				DeltaDb float64
			}
		}
	}
	if err := json.Unmarshal(b, &m); err != nil || m.LastRx.Source != "dmr" || m.Hat.TargetDb != -38 || !m.Hat.RefDefault || m.Hat.RefDb != -38 || m.Hat.RefCalls != 0 || m.Hat.RefReady ||
		len(m.Hat.History) != 1 || m.Hat.History[0].Verdict != "hot" {
		t.Errorf("%v %s", err, b)
	}
}
