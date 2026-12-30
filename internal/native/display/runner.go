package display

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Config is the display's settings, already resolved to concrete values.
type Config struct {
	Enabled bool
	// Type is TypeOLED (the default when empty) or TypeNextion. The OLED
	// settings below apply to the first, Nextion to the second.
	Type       string
	Controller string // SSD1306 or SH1106
	Bus        int
	Address    uint8
	Rotate180  bool
	Invert     bool
	// Contrast is the normal brightness (0x81 value).
	Contrast uint8
	// IdleAfter is how long without a call before the picture dims (or goes
	// blank); 0 keeps it as it is.
	IdleAfter time.Duration
	IdleBlank bool

	Nextion NextionConfig
}

// Display types.
const (
	TypeOLED    = "oled"
	TypeNextion = "nextion"
)

// oledOn is true when the I2C OLED is the display that is switched on.
func (c Config) oledOn() bool { return c.Enabled && c.Type != TypeNextion }

// nextionOn is true when the Nextion screen is the display that is switched on.
func (c Config) nextionOn() bool { return c.Enabled && c.Type == TypeNextion }

// SplitOnDMRPage reports whether calls in Split, each timeslot with its own
// mode, all go to the DMR page, which has boxes for both timeslots. For now
// only on the N5NZZ layout (owner, 2026-12-30).
func (c Config) SplitOnDMRPage() bool { return c.nextionOn() && c.Nextion.Layout == LayoutN5NZZ }

// Source is what the Runner reads: the node's current state and settings, and
// a channel that signals a change of either (so the display need not wait for
// its next tick). The returned func stops the subscription.
type Source interface {
	Snapshot() Snapshot
	Config() Config
	Events() (<-chan struct{}, func())
}

// Status is what the API reports about the display.
type Status struct {
	// Type is "oled" or "nextion"; the fields below the type apply to it.
	Type       string `json:"type"`
	Enabled    bool   `json:"enabled"`
	Found      bool   `json:"found"`
	Error      string `json:"error,omitempty"`
	Controller string `json:"controller"`
	Bus        int    `json:"bus"`
	Address    string `json:"address"`
	// Testing is true while the test pattern is shown.
	Testing bool `json:"testing"`
	// Nextion: the port ("modem" or a device), its speed and the layout.
	Port   string `json:"port,omitempty"`
	Baud   int    `json:"baud,omitempty"`
	Layout string `json:"layout,omitempty"`
}

// Timing defaults.
const (
	DefaultTick      = 500 * time.Millisecond
	DefaultMinRender = 450 * time.Millisecond
	DefaultRetry     = 30 * time.Second
	DefaultTestFor   = 10 * time.Second
)

// ErrDisabled is returned by Test when the display is switched off in the
// settings.
var ErrDisabled = errors.New("the display is switched off in the settings")

// Runner keeps the display up to date. It follows the settings live, retries
// when the display is missing, and never panics or blocks its caller: every
// failure becomes a Status.
type Runner struct {
	src Source

	// Open, Now and the intervals can be replaced before Run (tests do).
	Open      OpenFunc
	Now       func() time.Time
	Tick      time.Duration
	MinRender time.Duration
	Retry     time.Duration
	TestFor   time.Duration

	wake chan struct{}

	mu        sync.Mutex
	status    Status
	testUntil time.Time
	retryNow  bool // a test or settings change cancels the retry wait

	// Owned by the Run goroutine.
	panel      *Panel
	open       Config // the settings the panel was opened with
	retryAt    time.Time
	lastActive time.Time
	lastRender time.Time
	power      bool
	contrast   uint8
	frame      Frame
}

// NewRunner returns a Runner reading src; Run starts it.
func NewRunner(src Source) *Runner {
	return &Runner{
		src:       src,
		Open:      OpenI2C,
		Now:       time.Now,
		Tick:      DefaultTick,
		MinRender: DefaultMinRender,
		Retry:     DefaultRetry,
		TestFor:   DefaultTestFor,
		wake:      make(chan struct{}, 1),
	}
}

// Status returns the last known state of the display.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Testing = s.Found && r.Now().Before(r.testUntil)
	return s
}

// Test shows the test pattern for a few seconds. It also ends a retry wait,
// so a display that was just wired up is tried at once.
func (r *Runner) Test() error {
	if !r.src.Config().oledOn() {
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

// Run drives the display until ctx is done, then switches it off.
func (r *Runner) Run(ctx context.Context) {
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

func (r *Runner) safeStep() {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("display: panic", "panic", p)
			r.fail(fmt.Errorf("internal error: %v", p))
		}
	}()
	r.step(r.Now())
}

// shutdown puts the panel off on a clean stop.
func (r *Runner) shutdown() {
	if r.panel != nil {
		_ = r.panel.Off()
		r.panel = nil
	}
}

// fail records an error and drops the panel; the next try is after Retry.
func (r *Runner) fail(err error) {
	if r.panel != nil {
		_ = r.panel.Off()
		r.panel = nil
	}
	r.retryAt = r.Now().Add(r.Retry)
	r.mu.Lock()
	r.status.Found = false
	r.status.Error = err.Error()
	r.mu.Unlock()
}

func (r *Runner) setStatus(cfg Config, found bool, errText string) {
	r.mu.Lock()
	r.status = Status{
		Type:       TypeOLED,
		Enabled:    cfg.oledOn(),
		Found:      found,
		Error:      errText,
		Controller: cfg.Controller,
		Bus:        cfg.Bus,
		Address:    fmt.Sprintf("0x%02x", cfg.Address),
	}
	r.mu.Unlock()
}

func sameHardware(a, b Config) bool {
	return a.Controller == b.Controller && a.Bus == b.Bus && a.Address == b.Address
}

func (r *Runner) step(now time.Time) {
	cfg := r.src.Config()
	r.mu.Lock()
	testing := now.Before(r.testUntil)
	if r.retryNow {
		r.retryNow = false
		r.retryAt = time.Time{}
	}
	r.mu.Unlock()

	if !cfg.oledOn() {
		r.shutdown()
		r.setStatus(cfg, false, "")
		return
	}
	if r.panel != nil && !sameHardware(r.open, cfg) {
		r.shutdown() // another chip, bus or address: start over
		r.retryAt = time.Time{}
	}
	if r.panel == nil {
		if now.Before(r.retryAt) {
			// Waiting to retry; keep the settings shown in the status.
			r.mu.Lock()
			r.status.Type, r.status.Enabled, r.status.Controller, r.status.Bus = TypeOLED, true, cfg.Controller, cfg.Bus
			r.status.Address = fmt.Sprintf("0x%02x", cfg.Address)
			r.mu.Unlock()
			return
		}
		if err := r.connect(cfg, now); err != nil {
			r.setStatus(cfg, false, err.Error())
			r.fail(err)
			return
		}
	}

	// Live settings.
	if cfg.Rotate180 != r.open.Rotate180 {
		if err := r.panel.SetRotate(cfg.Rotate180); err != nil {
			r.failCfg(cfg, err)
			return
		}
	}
	if cfg.Invert != r.open.Invert {
		if err := r.panel.SetInvert(cfg.Invert); err != nil {
			r.failCfg(cfg, err)
			return
		}
	}
	if cfg.Contrast != r.open.Contrast || cfg.IdleAfter != r.open.IdleAfter || cfg.IdleBlank != r.open.IdleBlank {
		r.lastActive = now // a change of the settings wakes the display
	}
	r.open = cfg

	snap := r.src.Snapshot()
	if snap.Call != nil || testing {
		r.lastActive = now
	}
	idle := cfg.IdleAfter > 0 && now.Sub(r.lastActive) >= cfg.IdleAfter
	wantPower := !(idle && cfg.IdleBlank)
	wantContrast := cfg.Contrast
	if idle && !cfg.IdleBlank {
		wantContrast = min(cfg.Contrast, ContrastDim)
	}
	if wantPower != r.power {
		if err := r.panel.SetPower(wantPower); err != nil {
			r.failCfg(cfg, err)
			return
		}
		r.power = wantPower
	}
	if wantContrast != r.contrast {
		if err := r.panel.SetContrast(wantContrast); err != nil {
			r.failCfg(cfg, err)
			return
		}
		r.contrast = wantContrast
	}
	if !r.power {
		return
	}

	if !r.lastRender.IsZero() && now.Sub(r.lastRender) < r.MinRender && now.After(r.lastRender) {
		return
	}
	r.lastRender = now
	switch {
	case testing:
		TestPattern(&r.frame, cfg.Controller, cfg.Address)
	case snap.Call != nil:
		CallScreen(&r.frame, *snap.Call, now)
	default:
		Idle(&r.frame, snap, now)
	}
	if err := r.panel.Show(&r.frame); err != nil {
		r.failCfg(cfg, err)
	}
}

func (r *Runner) failCfg(cfg Config, err error) {
	r.setStatus(cfg, false, err.Error())
	r.fail(err)
}

// connect opens the bus and starts the controller.
func (r *Runner) connect(cfg Config, now time.Time) error {
	bus, err := r.Open(cfg.Bus, cfg.Address)
	if err != nil {
		return err
	}
	p, err := NewPanel(bus, Options{
		Controller: cfg.Controller,
		Rotate180:  cfg.Rotate180,
		Invert:     cfg.Invert,
		Contrast:   cfg.Contrast,
	})
	if err != nil {
		bus.Close()
		return err
	}
	if err := p.Init(); err != nil {
		_ = p.Off()
		return err
	}
	r.panel, r.open = p, cfg
	r.power, r.contrast = true, cfg.Contrast
	r.lastActive, r.lastRender = now, time.Time{}
	r.setStatus(cfg, true, "")
	return nil
}
