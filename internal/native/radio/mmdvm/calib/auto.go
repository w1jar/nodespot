package calib

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// The automatic search. The operator keys a handheld once and holds the
// key; the search retunes the modem itself and scores each offset on the
// bursts it hears there. It measures a fixed range, 0 +-Span in Step
// steps (21 offsets, see [Mode]) whatever the saved offset, so every run
// covers the same ground and gives the same answer, and the operator sees
// how far it is. It first finds an offset that hears the handheld (the
// one nearest the saved offset, as a rule), scores it, then the rest from
// low to high. [Analyze] suggests
// the middle of the good range. It only ever calls [Session.SetOffset]:
// the modem stays receive-only, RF power 0.
//
// An offset that decodes nothing, or drops out for longer than Deaf, is
// either too far off or the operator let go. The search tells them apart
// by going back to the best offset that heard (the probe): if the handheld
// is heard there, the offset counts as deaf (the worst); if not, the
// search waits there for the next key-up and measures the offset again.

// AutoState is where an automatic search is.
type AutoState string

// The states of an automatic search.
const (
	// AutoListening: nothing heard yet; key up the handheld.
	AutoListening AutoState = "listening"
	// AutoMeasuring: the handheld is heard and the offsets are being scored.
	AutoMeasuring AutoState = "measuring"
	// AutoWaiting: the handheld stopped; key up again to carry on.
	AutoWaiting AutoState = "waiting"
	// AutoDone: every offset is scored; Result holds the suggestion.
	AutoDone AutoState = "done"
	// AutoFailed: the search stopped; Err says why.
	AutoFailed AutoState = "failed"
)

// AutoOptions tune an automatic search. Zero values take the defaults, which
// are DMR's; [Mode.Auto] gives those of a mode.
type AutoOptions struct {
	// Saved is the offset in the config: the search starts listening
	// nearest it. The range does not move with it.
	Saved int
	// Span and Step: the search measures 0 +-Span in Step steps
	// (defaults 500 and 50 Hz).
	Span, Step int
	// Settle is how long after a retune bursts are not counted (default
	// 200 ms): one read from the serial port may be from before it.
	Settle time.Duration
	// Bursts is the voice bursts that score an offset (default 25, 1.5 s
	// of transmission).
	Bursts int
	// Deaf is how long an offset may hear nothing, after a retune or
	// between two bursts, before the probe (default 1.2 s: a DMR
	// voice superframe has a sync every 360 ms, the other modes one in
	// every frame).
	Deaf time.Duration
	// Probe is how long the probe listens on an offset that heard (default
	// 1.2 s).
	Probe time.Duration
	// Rewake is how often the modem is retuned to the offset it waits on
	// while nothing is heard (default 5 s), in case it stopped listening.
	Rewake time.Duration
	// Log, when set, gets one line per offset scored and per retune error.
	Log func(msg string, args ...any)
	// Quiet is how long without a burst counts as the handheld unkeyed
	// (default 700 ms).
	Quiet time.Duration
	// Tick is how often the search looks at the meter (default 20 ms).
	Tick time.Duration
	// Now is the clock (default time.Now); it must match the driver's.
	Now func() time.Time
}

func (o *AutoOptions) defaults() {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	defD := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&o.Span, 500)
	def(&o.Step, 50)
	def(&o.Bursts, 25)
	defD(&o.Settle, 200*time.Millisecond)
	defD(&o.Deaf, 1200*time.Millisecond)
	defD(&o.Probe, 1200*time.Millisecond)
	defD(&o.Rewake, 5*time.Second)
	defD(&o.Quiet, 700*time.Millisecond)
	defD(&o.Tick, 20*time.Millisecond)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
}

// AutoPoint is one scored offset.
type AutoPoint struct {
	Offset int
	// BER is the bit error rate there; 1 when Deaf.
	BER float64
	// Bursts is the voice bursts scored, Unusable those past the limit.
	Bursts, Unusable int
	// Deaf is true when the handheld was heard elsewhere but not here.
	Deaf bool
}

// AutoStatus is what the search shows.
type AutoStatus struct {
	State AutoState
	// Offset is the offset the modem is on now.
	Offset int
	Saved  int
	// Measured of Planned offsets are scored.
	Measured, Planned int
	// Undecoded is the offset that decoded nothing while the search checks,
	// back on an offset that heard, that the handheld is still keyed
	// (Checking).
	Undecoded int
	Checking  bool
	// Points are the scored offsets, in the order they were measured.
	Points []AutoPoint
	// Live is the BER of the last second, when LiveOK.
	Live   float64
	LiveOK bool
	// Keyed is true while bursts arrive.
	Keyed bool
	// Result is the suggestion once State is AutoDone.
	Result *Suggestion
	Err    string
}

// Auto is one automatic search on a session.
type Auto struct {
	s *Session
	o AutoOptions

	mu     sync.Mutex
	st     AutoStatus
	ref    int     // the offset with the lowest BER that heard the handheld
	refBER float64 // its BER; 1 before it is scored
}

// NewAuto prepares a search on s; nothing happens until Run.
func NewAuto(s *Session, o AutoOptions) *Auto {
	o.defaults()
	return &Auto{s: s, o: o, st: AutoStatus{State: AutoListening, Offset: s.Offset(), Saved: o.Saved}}
}

// Status returns the search's state now.
func (a *Auto) Status() AutoStatus {
	snap := a.s.T.Snapshot(a.o.Now())
	m := a.s.T.Meter()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.st
	st.Points = slices.Clone(a.st.Points)
	if a.st.Result != nil {
		r := *a.st.Result
		st.Result = &r
	}
	st.Live, st.LiveOK = snap.Rolling, snap.RollingOK
	st.Keyed = !m.Last.IsZero() && a.o.Now().Sub(m.Last) < a.o.Quiet
	return st
}

func (a *Auto) set(f func(*AutoStatus)) {
	a.mu.Lock()
	f(&a.st)
	a.mu.Unlock()
}

// errNothingHeard ends a search that scored no offset.
var errNothingHeard = errors.New("no offset heard the handheld")

// Run searches until done, failed or ctx ends, and returns the final
// status. It leaves the modem on the suggested offset when there is one.
func (a *Auto) Run(ctx context.Context) AutoStatus {
	err := a.run(ctx)
	if err != nil {
		msg := err.Error()
		if ctx.Err() != nil {
			msg = "stopped"
		}
		a.set(func(s *AutoStatus) { s.State, s.Err = AutoFailed, msg })
	}
	return a.Status()
}

func (a *Auto) run(ctx context.Context) error {
	o := a.o
	var grid []int
	for off := -o.Span; off <= o.Span; off += o.Step {
		if a.s.Check(off) == nil {
			grid = append(grid, off)
		}
	}
	if len(grid) == 0 {
		return errors.New("no offset around the saved one is allowed")
	}
	a.set(func(s *AutoStatus) { s.Planned = len(grid) })
	// Nearest the saved offset first, to find the handheld quickly.
	near := slices.Clone(grid)
	slices.SortStableFunc(near, func(x, y int) int { return abs(x-o.Saved) - abs(y-o.Saved) })
	ref, err := a.find(ctx, near)
	if err != nil {
		return err
	}
	if err := a.measureOne(ctx, ref); err != nil {
		return err
	}
	for _, off := range grid {
		if off == ref {
			continue
		}
		if err := a.measureOne(ctx, off); err != nil {
			return err
		}
	}
	sg, err := Analyze(asPoints(a.points()))
	if err != nil {
		return err
	}
	if err := a.s.SetOffset(ctx, sg.Center); err != nil {
		o.Log("receive tuner: retune to the suggestion failed", "offset", sg.Center, "err", err)
	}
	o.Log("receive tuner: done", "suggested", sg.Center, "lo", sg.Lo, "hi", sg.Hi, "best", sg.Best.Offset, "bestBer", sg.Best.BER, "edge", sg.Edge)
	a.set(func(s *AutoStatus) { s.State, s.Result, s.Offset = AutoDone, &sg, a.s.Offset() })
	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// find dwells on each offset of order in turn until the handheld is heard,
// and returns that offset. Nothing is scored.
func (a *Auto) find(ctx context.Context, order []int) (int, error) {
	o := a.o
	for {
		for _, off := range order {
			a.set(func(s *AutoStatus) { s.State = AutoListening })
			t0, err := a.retune(ctx, off)
			if err != nil {
				return 0, err
			}
			for a.o.Now().Sub(t0) < o.Settle+o.Deaf {
				if err := a.sleep(ctx); err != nil {
					return 0, err
				}
				if a.s.T.Meter().Bursts > 0 {
					a.mu.Lock()
					a.ref, a.refBER = off, 1
					a.st.State = AutoMeasuring
					a.mu.Unlock()
					o.Log("receive tuner: handheld heard", "offset", off)
					return off, nil
				}
			}
		}
	}
}

// measureOne scores off, waiting for the next key-up as often as the
// handheld stops.
func (a *Auto) measureOne(ctx context.Context, off int) error {
	o := a.o
	for {
		t0, err := a.retune(ctx, off)
		if err != nil {
			return err
		}
		a.mu.Lock()
		ref := a.ref
		a.mu.Unlock()
		for {
			if err := a.sleep(ctx); err != nil {
				return err
			}
			now := o.Now()
			m := a.s.T.Meter()
			if m.Voice >= o.Bursts {
				ber, _ := m.BER()
				a.score(AutoPoint{Offset: off, BER: ber, Bursts: m.Voice, Unusable: m.Unusable})
				return nil
			}
			// Only bursts past the settle time count: one read from the
			// serial port just after the retune may be from before it.
			since := t0
			if !m.Last.IsZero() {
				since = m.Last
			}
			if off == ref {
				// The offset that heard best: silence here means the
				// handheld stopped. Wait, retuning now and then.
				st := AutoMeasuring
				if (m.Bursts > 0 && now.Sub(m.Last) > o.Quiet) || (m.Bursts == 0 && now.Sub(t0) > o.Settle+o.Deaf) {
					st = AutoWaiting
				}
				a.set(func(s *AutoStatus) { s.State = st })
				if now.Sub(since) > o.Settle+o.Rewake {
					break
				}
				continue
			}
			a.set(func(s *AutoStatus) { s.State = AutoMeasuring })
			if now.Sub(since) < o.Settle+o.Deaf {
				continue
			}
			// Nothing decoded here, or it dropped out: too far off, or the
			// handheld stopped. Ask the offset that heard best.
			a.set(func(s *AutoStatus) { s.Undecoded, s.Checking = off, true })
			keyed, err := a.probe(ctx, ref)
			a.set(func(s *AutoStatus) { s.Checking = false })
			if err != nil {
				return err
			}
			if keyed {
				a.score(AutoPoint{Offset: off, BER: 1, Bursts: m.Voice, Deaf: true})
				return nil
			}
			break // the handheld is back: measure off again
		}
	}
}

func (a *Auto) points() []AutoPoint {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.st.Points)
}

func asPoints(p []AutoPoint) []Point {
	out := make([]Point, len(p))
	for i, q := range p {
		out[i] = Point{Offset: q.Offset, BER: q.BER, Calls: 1}
	}
	return out
}

// retune moves to off and starts a new count after the settle time.
func (a *Auto) retune(ctx context.Context, off int) (time.Time, error) {
	if err := a.s.SetOffset(ctx, off); err != nil {
		if ctx.Err() == nil {
			a.o.Log("receive tuner: retune failed", "offset", off, "err", err)
		}
		return time.Time{}, err
	}
	t0 := a.o.Now()
	a.s.T.ResetMeter(t0.Add(a.o.Settle))
	a.set(func(s *AutoStatus) { s.Offset = off })
	return t0, nil
}

// sleep waits one tick.
func (a *Auto) sleep(ctx context.Context) error {
	t := time.NewTimer(a.o.Tick)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// probe goes back to ref and reports whether the handheld is still keyed.
// If it is not, it waits there for the next key-up before returning false.
func (a *Auto) probe(ctx context.Context, ref int) (bool, error) {
	t0, err := a.retune(ctx, ref)
	if err != nil {
		return false, err
	}
	for {
		if err := a.sleep(ctx); err != nil {
			return false, err
		}
		if a.s.T.Meter().Bursts > 0 {
			return true, nil
		}
		if a.o.Now().Sub(t0) >= a.o.Settle+a.o.Probe {
			break
		}
	}
	a.set(func(s *AutoStatus) { s.State = AutoWaiting })
	for {
		if err := a.sleep(ctx); err != nil {
			return false, err
		}
		if a.s.T.Meter().Bursts > 0 {
			a.set(func(s *AutoStatus) { s.State = AutoMeasuring })
			return false, nil
		}
		if a.o.Now().Sub(t0) >= a.o.Settle+a.o.Rewake {
			// Retune again, in case the modem stopped listening.
			if t0, err = a.retune(ctx, ref); err != nil {
				return false, err
			}
		}
	}
}

func (a *Auto) score(p AutoPoint) {
	a.o.Log("receive tuner: offset scored", "offset", p.Offset, "ber", p.BER, "bursts", p.Bursts, "unusable", p.Unusable, "deaf", p.Deaf)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !p.Deaf && (p.Offset == a.ref || p.BER < a.refBER) {
		a.ref, a.refBER = p.Offset, p.BER
	}
	a.st.Points = append(a.st.Points, p)
	a.st.Measured = len(a.st.Points)
	if !p.Deaf {
		a.st.State = AutoMeasuring
	}
}
