package radio

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Fake is an in-memory [Radio] for tests and for a node with no radio. Tests
// feed received audio with Inject, set the squelch with SetCarrier and read
// what the node transmitted with Played. A radioless node uses it with
// nothing injected: it hears silence and never has a carrier.
type Fake struct {
	capCh chan audio.Sound
	cosCh chan bool

	mu       sync.Mutex
	ptt      bool
	cos      bool
	wideRx   bool
	wideTx   bool
	played   []Frame
	playedW  []audio.Wide
	pttLog   []bool
	vols     Volumes
	boostOK  bool      // the fake chip has a boost control
	boostAGC bool      // it is the CM108 family's
	capDbs   []float64 // the fake capture control's step gains, nil: no steps
	boost    bool
	closed   bool
	pttErr   error
	ledLog   []bool
	rx, tx   audio.Meter
	dropped  atomic.Uint64
}

// NewFake returns a Fake with a default mixer position of 0.5.
func NewFake() *Fake {
	return &Fake{
		capCh: make(chan audio.Sound, captureQueue),
		cosCh: make(chan bool, 16),
		vols:  Volumes{Capture: 0.5, Playback: 0.5},
	}
}

// Inject delivers a received frame. It reports false if the queue was full.
func (f *Fake) Inject(fr Frame) bool { return f.InjectSound(audio.Sound{PCM: fr}) }

// InjectSound is Inject for a sound chip in 48 kHz mode (SetWide).
func (f *Fake) InjectSound(s audio.Sound) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.rx.Observe(time.Now(), &s.PCM)
	select {
	case f.capCh <- s:
		return true
	default:
		f.dropped.Add(1)
		return false
	}
}

// SetCarrier sets the squelch state and reports a change on COS.
func (f *Fake) SetCarrier(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.cos == on {
		return
	}
	f.cos = on
	select {
	case f.cosCh <- on:
	default:
	}
}

// Played returns a copy of the frames transmitted so far.
func (f *Fake) Played() []Frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Frame(nil), f.played...)
}

// PTTLog returns every PTT state set, in order.
func (f *Fake) PTTLog() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.pttLog...)
}

// SetWide implements WideRadio.
func (f *Fake) SetWide(rx, tx bool) { f.mu.Lock(); f.wideRx, f.wideTx = rx, tx; f.mu.Unlock() }

// IsWide is the last SetWide.
func (f *Fake) IsWide() (rx, tx bool) { f.mu.Lock(); defer f.mu.Unlock(); return f.wideRx, f.wideTx }

// PlayedWide returns a copy of the 48 kHz sides played so far (each is also a
// frame of Played).
func (f *Fake) PlayedWide() []audio.Wide {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]audio.Wide(nil), f.playedW...)
}

// Capture implements Radio.
func (f *Fake) Capture() <-chan audio.Sound { return f.capCh }

// COS implements Radio.
func (f *Fake) COS() <-chan bool { return f.cosCh }

// Play implements Radio. It records every frame, keyed or not, so tests can
// check that audio is not sent before PTT; compare with PTTLog.
func (f *Fake) Play(s audio.Sound) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.tx.Observe(time.Now(), &s.PCM)
	f.played = append(f.played, s.PCM)
	if s.Wide != nil {
		f.playedW = append(f.playedW, *s.Wide)
	}
}

// FailPTT makes every SetPTT fail with err, leaving the PTT as it was,
// until it is called with nil. It stands in for a failed HID write.
func (f *Fake) FailPTT(err error) {
	f.mu.Lock()
	f.pttErr = err
	f.mu.Unlock()
}

// SetPTT implements Radio.
func (f *Fake) SetPTT(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pttErr != nil {
		return f.pttErr
	}
	f.ptt = on
	f.pttLog = append(f.pttLog, on)
	return nil
}

// SetCOSLED implements COSLEDer, recording each call.
func (f *Fake) SetCOSLED(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ledLog = append(f.ledLog, on)
	return nil
}

// LEDLog returns every SetCOSLED value, in order.
func (f *Fake) LEDLog() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.ledLog...)
}

// PTT implements Radio.
func (f *Fake) PTT() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.ptt }

// Carrier implements Radio.
func (f *Fake) Carrier() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.cos }

// Levels implements Radio.
func (f *Fake) Levels() Levels {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	l := Levels{
		CaptureVolume: f.vols.Capture, PlaybackVolume: f.vols.Playback,
		BoostAvailable: f.boostOK, Boost: f.boostOK && f.boost, BoostAGC: f.boostOK && f.boostAGC,
		Rx: f.rx.Snapshot(now), Tx: f.tx.Snapshot(now), DroppedRx: f.dropped.Load(),
	}
	if n := len(f.capDbs) - 1; n > 0 {
		l.CaptureSteps = n
		l.CaptureStep = int(math.Round(f.vols.Capture * float64(n)))
		l.CaptureDbs = f.capDbs
		if db := f.capDbs[l.CaptureStep]; !math.IsNaN(db) {
			l.CaptureDb = &db
		}
	}
	return l
}

// SetCaptureSteps gives the fake capture control the hardware steps with
// these gains in dB (one per step, so len-1 steps); nil removes them.
func (f *Fake) SetCaptureSteps(dbs []float64) { f.mu.Lock(); f.capDbs = dbs; f.mu.Unlock() }

// SetVolumes implements Radio.
func (f *Fake) SetVolumes(capture, playback float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vols = Volumes{Capture: capture, Playback: playback}
	return nil
}

// SetBoostAvailable says whether the fake sound chip has a boost control.
func (f *Fake) SetBoostAvailable(ok bool) { f.mu.Lock(); f.boostOK = ok; f.mu.Unlock() }

// SetBoostAGC gives the fake sound chip the CM108 family's boost control, the
// "Auto Gain Control" switch (see Levels.BoostAGC), switched on.
func (f *Fake) SetBoostAGC() {
	f.mu.Lock()
	f.boostOK, f.boostAGC, f.boost = true, true, true
	f.mu.Unlock()
}

// SetBoost implements Booster.
func (f *Fake) SetBoost(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.boostOK {
		return ErrNoBoost
	}
	f.boost = on
	return nil
}

// Close implements Radio.
func (f *Fake) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	f.ptt = false
	f.pttLog = append(f.pttLog, false)
	close(f.capCh)
	close(f.cosCh)
	return nil
}
