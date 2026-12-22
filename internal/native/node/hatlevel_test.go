package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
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
	nsent func(rf.NetSentEvent)
	// manual stops netCall from reporting its frames as sent (the leveler
	// holds them): the test sends the word itself with sent.
	manual bool
	noEnd  bool // netCall does not send the call's end (endCall does)
	meter  *hatMeter
	out    float64 // the outgoing level last set (SetOutLevel)
	b4     byte    // byte 4 of every frame sent (bit 36 is the low bit of the gain index)
	hi     byte    // or-ed into byte 1 of every frame sent (its high nibble is the gain index's upper bits)
	tg     uint32
	air    rf.BeaconAir // the Beacon air settings last set (SetBeaconAir)
}

func (r *tapRF) SetBeaconAir(a rf.BeaconAir) { r.mu.Lock(); r.air = a; r.mu.Unlock() }

func (r *tapRF) SetNetSent(f func(rf.NetSentEvent)) { r.mu.Lock(); r.nsent = f; r.mu.Unlock() }

// sent tells the meter what became of n frames of call on slot 2, as the
// endpoint does: handed to the radio, or discarded.
func (r *tapRF) sent(call uint64, send bool, n int) {
	r.mu.Lock()
	f := r.nsent
	r.mu.Unlock()
	f(rf.NetSentEvent{Slot: 2, Call: call, Sent: send, N: n})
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
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, TG: r.tg, RadioID: radioID, Frame: [7]byte{amp, byte(i>>8) | r.hi, byte(i), 0, r.b4}})
		if !r.manual { // the leveler is off: the frame goes straight to the radio
			r.sent(id, true, 1)
		}
	}
	if !r.noEnd {
		f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, End: true})
	}
}

// endCall sends the end of a network call on slot 2.
func (r *tapRF) endCall(id uint64, src, radioID uint32) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	f(rf.NetTapEvent{Slot: 2, Call: id, SrcID: src, RadioID: radioID, End: true})
}

// othersCallsN waits until the others' median covers n calls.
func othersCallsN(t *testing.T, e *Engine, n int) {
	t.Helper()
	hatWait(t, "other stations' calls", func() bool {
		h := e.HatLevelNow()
		return h.OthersCalls == n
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
	if h.TargetDb != HatCheckTargetDb || h.OthersDb != 0 || h.OthersCalls != 0 || h.LevelerOn || h.OKDb != 3 || h.MinSpeechSec != 2 || h.Vocoder != "ok" {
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

// The target is fixed at HatCheckTargetDb: the median of other stations (and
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
	if calls != hatFailLimit+1 { // the startup probe, then the calls
		t.Errorf("the vocoder was asked %d times, want %d (the probe, then back off)", calls, hatFailLimit+1)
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
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: &tapRF{slotRF: slotRF{slots: []int{2}}}, Now: time.Now,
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

// A YSF, NXDN or P25 hat has the meter, the leveler and the memory; a P25 hat
// has no check of the radio's own level, so nothing taps its calls.
func TestHatMeterOnOtherHats(t *testing.T) {
	for _, hat := range []string{HatYSF, HatNXDN, HatP25} {
		e, r := hatModeEngine(t, &toneAMBE{}, hat, nil)
		if e.HatLevelNow() == nil {
			t.Errorf("%s hat: no meter", hat)
		}
		r.mu.Lock()
		tapped := r.tap != nil
		r.mu.Unlock()
		if tapped != (hat != HatP25) {
			t.Errorf("%s hat: the radio's own calls tapped: %v", hat, tapped)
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

// flipAMBE is a vocoder that can go missing and come back.
type flipAMBE struct {
	toneAMBE
	down atomic.Bool
}

func (v *flipAMBE) Decode(ctx context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if v.down.Load() {
		return [vocoder.PCMSamples]int16{}, errors.New("no vocoder")
	}
	return v.toneAMBE.Decode(ctx, b)
}

// No software vocoder at the probe turns the leveler off: the status says so
// (the web disables the checkbox), and calls go to the radio untouched (no
// follow, so no gate, hold or limiter). A later probe that finds it turns the
// leveler back on.
func TestHatLevelerOffWithoutVocoder(t *testing.T) {
	v := &flipAMBE{}
	v.down.Store(true)
	e, r := hatMeterEngine(t, v, nil)
	m := r.meter
	m.setLeveler(true)
	hatWait(t, "the vocoder missing", func() bool { return e.HatLevelNow().VocoderMissing })
	if h := e.HatLevelNow(); !h.LevelerOn {
		t.Errorf("the setting changed: %+v", h)
	}
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 1, Mode: mode.BM, SrcID: 1234567}); b.Follow || b.Hold {
		t.Errorf("followed without a vocoder: %+v", b)
	}
	v.down.Store(false)
	m.reprobe()
	hatWait(t, "the vocoder back", func() bool { return !e.HatLevelNow().VocoderMissing })
	if b := m.followBegin(rf.LevelStart{Slot: 1, Call: 2, Mode: mode.BM, SrcID: 1234567}); !b.Follow || !b.Hold {
		t.Errorf("a new station with the vocoder back: %+v", b)
	}
}

// tuned is a FrameMode that is tuned to a target and does nothing else.
type tuned struct {
	mode.FrameMode
	t *mode.Target
}

func (m tuned) Name() string        { return mode.Beacon }
func (m tuned) Status() mode.Status { return mode.Status{Target: m.t} }

// Beacon's echo rooms are the rooms in the Echo rooms setting, however the
// radio tuned to them. The mode settings' favorites do not count: the web app's
// favorites never reach the node.
func TestBeaconEchoRooms(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	_ = e
	m := r.meter
	m.setEchoRooms(mode.Settings{
		Values: map[string]string{dv.KeyEchoRooms: "38777, 38888"},
		Favorites: []mode.Target{{ID: "38001", Name: "Worldwide"}, {ID: "38002", Name: "QSO echo"},
			{ID: "38003", Name: "My PARROT"}},
	})
	for _, c := range []struct {
		room string
		tg   uint32
		want bool
	}{{"38001", 38001, false}, {"38002", 38002, false}, {"38003", 38003, false}, {"38777", 38777, true},
		{"38888", 0, true}, {"TG 5", 38777, true}, {"40000", 40000, false}} {
		fm := tuned{t: &mode.Target{ID: c.room, Name: "TG " + c.room}}
		if got := m.echoRoom(fm, network.CallHeader{TG: c.tg}); got != c.want {
			t.Errorf("room %s tg %d: echo room = %v, want %v", c.room, c.tg, got, c.want)
		}
	}
	m.setEchoRooms(mode.Settings{})
	if m.echoRoom(tuned{t: &mode.Target{ID: "38777"}}, network.CallHeader{TG: 38777}) {
		t.Error("an echo room stayed after the settings were cleared")
	}
}

// On Beacon a call under the radio's own ID is another station's unless the
// endpoint says it is an echo; on other modes it is skipped as before.
func TestLevelerLevelsBeaconCallUnderOwnID(t *testing.T) {
	for _, c := range []struct {
		mode string
		echo bool
		want int // calls measured
	}{{mode.Beacon, false, 1}, {mode.Beacon, true, 0}, {mode.BM, false, 0}} {
		e, r := hatMeterEngine(t, &toneAMBE{}, nil)
		r.mu.Lock()
		f := r.ntap
		r.mu.Unlock()
		for i := range 100 {
			f(rf.NetTapEvent{Slot: 2, Call: 5, Mode: c.mode, SrcID: 999, RadioID: 999, Echo: c.echo, TG: 38001, Frame: [7]byte{20, 0, byte(i)}})
		}
		f(rf.NetTapEvent{Slot: 2, Call: 5, Mode: c.mode, SrcID: 999, RadioID: 999, Echo: c.echo, End: true})
		hatWait(t, "the worker to take every event", func() bool { return len(r.meter.netJobs) == 0 })
		time.Sleep(100 * time.Millisecond)
		if n := e.HatLevelNow().OthersCalls; (n > 0) != (c.want > 0) {
			t.Errorf("%s echo=%v: %d calls measured, want %d", c.mode, c.echo, n, c.want)
		}
	}
}
