package display

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// NextionRunner keeps a Nextion screen up to date. Like [Runner] it follows
// the settings live, retries when the screen is missing, and turns every
// failure into a Status.
type NextionRunner struct {
	src Source
	// Modem gives the MMDVM driver's passthrough, or nil without one.
	Modem func() ModemSerial

	// Open, Now and the intervals can be replaced before Run (tests do).
	Open    NextionOpenFunc
	Now     func() time.Time
	Tick    time.Duration
	Retry   time.Duration
	TestFor time.Duration

	wake chan struct{}

	mu        sync.Mutex
	status    Status
	testUntil time.Time
	retryNow  bool

	// Owned by the Run goroutine.
	port    nxPort
	open    NextionConfig
	retryAt time.Time
	page    string
	sent    map[string]string
	reader  nxReader
	ready   bool // the modem was open at the last turn
	scratch [64]byte
}

// NewNextionRunner returns a runner reading src.
func NewNextionRunner(src Source, modem func() ModemSerial) *NextionRunner {
	return &NextionRunner{
		src: src, Modem: modem, Open: OpenNextion, Now: time.Now,
		Tick: DefaultTick, Retry: DefaultRetry, TestFor: DefaultTestFor,
		wake: make(chan struct{}, 1),
	}
}

// Status returns the last known state of the screen.
func (r *NextionRunner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Testing = s.Found && r.Now().Before(r.testUntil)
	return s
}

// Test shows a test message for a few seconds. It also ends a retry wait.
func (r *NextionRunner) Test() error {
	if !r.src.Config().nextionOn() {
		return ErrDisabled
	}
	r.mu.Lock()
	r.testUntil = r.Now().Add(r.TestFor)
	r.retryNow = true
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
	return nil
}

// Run drives the screen until ctx is done.
func (r *NextionRunner) Run(ctx context.Context) {
	events, stop := r.src.Events()
	defer stop()
	tick := time.NewTicker(r.Tick)
	defer tick.Stop()
	defer r.shutdown()
	for {
		r.safeStep()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-events:
		case <-r.wake:
		}
	}
}

func (r *NextionRunner) safeStep() {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("display: nextion panic", "panic", p)
			r.fail(r.open, fmt.Errorf("internal error: %v", p))
		}
	}()
	r.step(r.Now())
}

func (r *NextionRunner) shutdown() {
	if r.port != nil {
		_ = r.port.Close()
		r.port = nil
	}
	r.page, r.sent = "", nil
}

func (r *NextionRunner) setStatus(cfg Config, found bool, errText string) {
	r.mu.Lock()
	r.status = Status{
		Type: TypeNextion, Enabled: cfg.nextionOn(), Found: found, Error: errText,
		Port: cfg.Nextion.Port, Baud: cfg.Nextion.Baud, Layout: cfg.Nextion.Layout,
	}
	r.mu.Unlock()
}

// fail records the error, drops the port and waits Retry before the next try.
func (r *NextionRunner) fail(n NextionConfig, err error) {
	r.shutdown()
	r.retryAt = r.Now().Add(r.Retry)
	r.mu.Lock()
	r.status.Found = false
	r.status.Error = err.Error()
	r.mu.Unlock()
	_ = n
}

func (r *NextionRunner) modem() ModemSerial {
	if r.Modem == nil {
		return nil
	}
	return r.Modem()
}

func (r *NextionRunner) step(now time.Time) {
	cfg := r.src.Config()
	n := cfg.Nextion
	r.mu.Lock()
	testing := now.Before(r.testUntil)
	if r.retryNow {
		r.retryNow = false
		r.retryAt = time.Time{}
	}
	r.mu.Unlock()

	if !cfg.nextionOn() {
		r.shutdown()
		r.setStatus(cfg, false, "")
		return
	}
	if r.port != nil && (n.Port != r.open.Port || n.Baud != r.open.Baud) {
		r.shutdown() // another port or speed: start over
		r.retryAt = time.Time{}
	}
	if r.port == nil {
		if now.Before(r.retryAt) {
			r.mu.Lock()
			r.status.Type, r.status.Enabled = TypeNextion, true
			r.status.Port, r.status.Baud, r.status.Layout = n.Port, n.Baud, n.Layout
			r.mu.Unlock()
			return
		}
		if err := r.connect(cfg); err != nil {
			r.setStatus(cfg, false, err.Error())
			r.fail(n, err)
			return
		}
	}
	// A modem that reopened has lost what was queued: draw everything again.
	if n.Port == PortModem {
		m := r.modem()
		ready := m != nil && m.SerialReady()
		if !ready {
			r.fail(n, errors.New("the MMDVM modem is not open (no hat found)"))
			return
		}
		if !r.ready {
			r.page, r.sent = "", nil
		}
		r.ready = true
	}
	// Whatever the screen sent (touches, replies) is read and dropped.
	for {
		k := r.port.Poll(r.scratch[:])
		if k <= 0 {
			break
		}
		r.reader.feed(r.scratch[:k])
	}
	if n.Layout != r.open.Layout || n.Clock != r.open.Clock {
		r.sent = nil // another layout: every field again
	}
	r.open = n

	snap := r.src.Snapshot()
	var plan nxPlan
	dim := n.IdleBrightness
	switch {
	case testing:
		plan, dim = nxTest(n, snap, now), n.Brightness
	case snap.Call != nil:
		plan, dim = nxCall(n, *snap.Call), n.Brightness
	default:
		plan = nxIdle(n, snap, now)
	}
	if n.Brightness <= 0 {
		dim = -1 // a brightness of 0 leaves the screen's own
	}
	cmds, page, sent := nxBuild(n, plan, dim, r.page, r.sent)
	for _, b := range nxPack(cmds) {
		if err := r.port.Write(b); err != nil {
			if errors.Is(err, errBusy) {
				// Not sent: forget the fields, they go again next turn.
				r.page, r.sent = "", nil
				return
			}
			r.setStatus(cfg, false, err.Error())
			r.fail(n, err)
			return
		}
	}
	r.page, r.sent = page, sent
}

// connect opens the way to the screen and starts it: an empty instruction to
// end anything half sent, then replies off (bkcmd=0; whatever it sends is read
// and dropped), and for the L3 layout status 0.
func (r *NextionRunner) connect(cfg Config) error {
	n := cfg.Nextion
	port, err := r.Open(n, r.modem())
	if err != nil {
		return err
	}
	start := []string{"bkcmd=0"}
	if n.Layout == LayoutL3 {
		start = append(start, nxAct(0)...)
	}
	for i, b := range nxPack(start) {
		if i == 0 {
			b = append(append([]byte{}, nxEnd...), b...)
		}
		if err := port.Write(b); err != nil {
			_ = port.Close()
			return err
		}
	}
	r.port, r.open = port, n
	r.page, r.sent = "", nil
	r.ready = n.Port == PortModem
	r.setStatus(cfg, true, "")
	return nil
}
