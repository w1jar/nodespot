package calib

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// The automatic search. The operator keys a handheld once and keeps it
// keyed (or keys again when the radio's own timer stops it); the search
// retunes the modem itself, scores each offset on the bursts it hears there
// and moves on. It first steps coarsely around the saved offset, then
// finely around the best coarse point, and suggests the middle of the good
// range with [Analyze], as a sweep does. It only ever calls
// [Session.SetOffset]: the modem stays receive-only, RF power 0.
//
// An offset where nothing is heard is either too far off to decode, or the
// operator let go of the key. The search tells them apart by going back to
// an offset that did hear (the probe): if the handheld is heard there, the
// offset was deaf and counts as the worst; if not, the search waits on that
// offset for the next key-up and measures the deaf one again.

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

// Phases of an automatic search.
const (
	PhaseCoarse = "coarse"
	PhaseFine   = "fine"
)

// AutoOptions tune an automatic search. Zero values take the defaults.
type AutoOptions struct {
	// Saved is the offset in the config: the coarse steps go around it.
	Saved int
	// CoarseSpan and CoarseStep: Saved +-CoarseSpan in CoarseStep steps
	// (defaults 2000 and 250 Hz).
	CoarseSpan, CoarseStep int
	// FineSpan and FineStep: the best coarse point +-FineSpan in FineStep
	// steps (defaults 400 and 100 Hz).
	FineSpan, FineStep int
	// Settle is how long after a retune bursts are not counted (default
	// 300 ms): the modem finds the next sync first.
	Settle time.Duration
	// Bursts is the voice bursts that score an offset (default 20, 1.2 s
	// of speech).
	Bursts int
	// Deaf is how long an offset may hear nothing after a retune before the
	// probe (default 1.5 s).
	Deaf time.Duration
	// Probe is how long the probe listens on an offset that heard (default
	// 1.2 s).
	Probe time.Duration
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
	def(&o.CoarseSpan, 2000)
	def(&o.CoarseStep, 250)
	def(&o.FineSpan, 400)
	def(&o.FineStep, 100)
	def(&o.Bursts, 20)
	defD(&o.Settle, 300*time.Millisecond)
	defD(&o.Deaf, 1500*time.Millisecond)
	defD(&o.Probe, 1200*time.Millisecond)
	defD(&o.Quiet, 700*time.Millisecond)
	defD(&o.Tick, 20*time.Millisecond)
	if o.Now == nil {
		o.Now = time.Now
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
	Phase string
	// Offset is the offset the modem is on now.
	Offset int
	Saved  int
	// Measured and Planned count the offsets of the search so far.
	Measured, Planned int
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

	mu      sync.Mutex
	st      AutoStatus
	ref     int // an offset that heard the handheld
	haveRef bool
}

// NewAuto prepares a search on s; nothing happens until Run.
func NewAuto(s *Session, o AutoOptions) *Auto {
	o.defaults()
	return &Auto{s: s, o: o, st: AutoStatus{State: AutoListening, Phase: PhaseCoarse, Offset: s.Offset(), Saved: o.Saved}}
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
	coarse := a.plan(o.Saved, o.CoarseSpan, o.CoarseStep, nil)
	if len(coarse) == 0 {
		return errors.New("no offset around the saved one is allowed")
	}
	a.set(func(s *AutoStatus) { s.Planned = len(coarse) })
	if err := a.measure(ctx, coarse); err != nil {
		return err
	}
	pts := a.points()
	if !anyHeard(pts) {
		return errNothingHeard
	}
	sg, _ := Analyze(asPoints(pts))
	fine := a.plan(sg.Center, o.FineSpan, o.FineStep, pts)
	a.set(func(s *AutoStatus) { s.Phase, s.Planned = PhaseFine, s.Planned+len(fine) })
	if err := a.measure(ctx, fine); err != nil {
		return err
	}
	sg, err := Analyze(asPoints(a.points()))
	if err != nil {
		return err
	}
	_ = a.s.SetOffset(ctx, sg.Center)
	a.set(func(s *AutoStatus) { s.State, s.Result, s.Offset = AutoDone, &sg, a.s.Offset() })
	return nil
}

// plan lists center +-span in step steps, nearest first (center, +step,
// -step, ...), without offsets already scored or refused by the session.
func (a *Auto) plan(center, span, step int, done []AutoPoint) []int {
	var out []int
	for d := 0; d <= span; d += step {
		for _, off := range []int{center + d, center - d} {
			if d == 0 && off != center || slices.Contains(out, off) || slices.ContainsFunc(done, func(p AutoPoint) bool { return p.Offset == off }) {
				continue
			}
			if a.s.Check(off) != nil {
				continue
			}
			out = append(out, off)
		}
	}
	return out
}

func (a *Auto) points() []AutoPoint {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.st.Points)
}

func anyHeard(p []AutoPoint) bool {
	return slices.ContainsFunc(p, func(p AutoPoint) bool { return !p.Deaf })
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

// measure scores each offset of list in turn.
func (a *Auto) measure(ctx context.Context, list []int) error {
	o := a.o
	pending := slices.Clone(list)
	for len(pending) > 0 {
		off := pending[0]
		t0, err := a.retune(ctx, off)
		if err != nil {
			return err
		}
		for {
			if err := a.sleep(ctx); err != nil {
				return err
			}
			now := o.Now()
			m := a.s.T.Meter()
			if m.Voice >= o.Bursts {
				ber, _ := m.BER()
				a.score(AutoPoint{Offset: off, BER: ber, Bursts: m.Voice, Unusable: m.Unusable})
				pending = pending[1:]
				break
			}
			// Only bursts past the settle time count: one read from the
			// serial port just after the retune may be from before it.
			if m.Bursts > 0 {
				a.mu.Lock()
				a.ref, a.haveRef = off, true
				st := AutoMeasuring
				if now.Sub(m.Last) > o.Quiet {
					st = AutoWaiting
				}
				a.st.State = st
				a.mu.Unlock()
				continue
			}
			if now.Sub(t0) < o.Settle+o.Deaf {
				continue
			}
			a.mu.Lock()
			ref, haveRef := a.ref, a.haveRef
			a.mu.Unlock()
			if !haveRef {
				// Nothing heard anywhere yet: try the next offset, and
				// come back to this one later.
				a.set(func(s *AutoStatus) { s.State = AutoListening })
				pending = append(pending[1:], off)
				break
			}
			keyed, err := a.probe(ctx, ref)
			if err != nil {
				return err
			}
			if keyed {
				a.score(AutoPoint{Offset: off, BER: 1, Deaf: true})
				pending = pending[1:]
			}
			break // retune to off (again) or to the next one
		}
	}
	return nil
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
	}
}

func (a *Auto) score(p AutoPoint) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.st.Points = append(a.st.Points, p)
	a.st.Measured = len(a.st.Points)
	if !p.Deaf {
		a.st.State = AutoMeasuring
	}
}
