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
// bursts it hears there. A hat decodes only a few hundred Hz either side of
// the right offset, so the search does not sweep a fixed range: it starts
// where the handheld is heard (the saved offset, as a rule) and steps
// outward, up and then down, stopping each way at the first offset that is
// deaf or clearly worse than the best. Then it measures half a step past
// each end of the good range, and suggests its middle with [Analyze]. That
// takes about 20 seconds of one transmission. It only ever calls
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
	// PhaseWalk: stepping outward from where the handheld was heard.
	PhaseWalk = "walk"
	// PhaseEdges: measuring half a step past each end of the good range.
	PhaseEdges = "edges"
)

// AutoOptions tune an automatic search. Zero values take the defaults.
type AutoOptions struct {
	// Saved is the offset in the config: the search starts there.
	Saved int
	// Span is how far from Saved the search may go (default 2000 Hz), Step
	// the step outward (default 200 Hz; the ends of the good range are
	// then measured at half a step).
	Span, Step int
	// Settle is how long after a retune bursts are not counted (default
	// 200 ms): one read from the serial port may be from before it.
	Settle time.Duration
	// Bursts is the voice bursts that score an offset (default 15, 0.9 s
	// of speech).
	Bursts int
	// Deaf is how long an offset may hear nothing after a retune before the
	// probe (default 1.2 s: a voice superframe has a sync every 360 ms).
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
	def(&o.Span, 2000)
	def(&o.Step, 200)
	def(&o.Bursts, 15)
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
	Phase string
	// Offset is the offset the modem is on now.
	Offset int
	Saved  int
	// Measured counts the offsets scored; Planned is Measured plus the one
	// being measured (the search does not know in advance how many).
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

	mu  sync.Mutex
	st  AutoStatus
	ref int // an offset that heard the handheld
}

// NewAuto prepares a search on s; nothing happens until Run.
func NewAuto(s *Session, o AutoOptions) *Auto {
	o.defaults()
	return &Auto{s: s, o: o, st: AutoStatus{State: AutoListening, Phase: PhaseWalk, Offset: s.Offset(), Saved: o.Saved}}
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
	order := a.plan(o.Saved, o.Span, o.Step)
	if len(order) == 0 {
		return errors.New("no offset around the saved one is allowed")
	}
	ref, err := a.find(ctx, order)
	if err != nil {
		return err
	}
	if _, err := a.measureOne(ctx, ref); err != nil {
		return err
	}
	for _, dir := range []int{1, -1} {
		for off := ref + dir*o.Step; a.inSpan(off); off += dir * o.Step {
			if a.scored(off) {
				continue
			}
			p, err := a.measureOne(ctx, off)
			if err != nil {
				return err
			}
			if p.Deaf || p.BER > a.threshold() {
				break
			}
		}
	}
	// Half a step past each end of the good range sharpens its middle.
	sg, err := Analyze(asPoints(a.points()))
	if err != nil {
		return err
	}
	a.set(func(s *AutoStatus) { s.Phase = PhaseEdges })
	for _, off := range []int{sg.Lo - o.Step/2, sg.Hi + o.Step/2} {
		if o.Step/2 == 0 || !a.inSpan(off) || a.scored(off) {
			continue
		}
		if _, err := a.measureOne(ctx, off); err != nil {
			return err
		}
	}
	sg, err = Analyze(asPoints(a.points()))
	if err != nil {
		return err
	}
	if err := a.s.SetOffset(ctx, sg.Center); err != nil {
		o.Log("receive tuner: retune to the suggestion failed", "offset", sg.Center, "err", err)
	}
	o.Log("receive tuner: done", "suggested", sg.Center, "lo", sg.Lo, "hi", sg.Hi, "best", sg.Best.Offset, "bestBer", sg.Best.BER)
	a.set(func(s *AutoStatus) { s.State, s.Result, s.Offset, s.Planned = AutoDone, &sg, a.s.Offset(), s.Measured })
	return nil
}

// plan lists center +-span in step steps, nearest first (center, +step,
// -step, ...), without offsets the session refuses.
func (a *Auto) plan(center, span, step int) []int {
	var out []int
	for d := 0; d <= span; d += step {
		for _, off := range []int{center + d, center - d} {
			if slices.Contains(out, off) || a.s.Check(off) != nil {
				continue
			}
			out = append(out, off)
		}
	}
	return out
}

// inSpan reports whether the search may measure off.
func (a *Auto) inSpan(off int) bool {
	d := off - a.o.Saved
	return d >= -a.o.Span && d <= a.o.Span && a.s.Check(off) == nil
}

func (a *Auto) scored(off int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.st.Points, func(p AutoPoint) bool { return p.Offset == off })
}

// threshold is the BER above which an offset is clearly worse than the
// best so far (the limit of [Analyze]'s good range).
func (a *Auto) threshold() float64 {
	best := 1.0
	for _, p := range a.points() {
		if !p.Deaf && p.BER < best {
			best = p.BER
		}
	}
	return best + Margin(best)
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
					a.ref = off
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
// handheld stops, and returns the point.
func (a *Auto) measureOne(ctx context.Context, off int) (AutoPoint, error) {
	o := a.o
	a.set(func(s *AutoStatus) { s.Planned = s.Measured + 1 })
	for {
		t0, err := a.retune(ctx, off)
		if err != nil {
			return AutoPoint{}, err
		}
		for {
			if err := a.sleep(ctx); err != nil {
				return AutoPoint{}, err
			}
			now := o.Now()
			m := a.s.T.Meter()
			if m.Voice >= o.Bursts {
				ber, _ := m.BER()
				p := AutoPoint{Offset: off, BER: ber, Bursts: m.Voice, Unusable: m.Unusable}
				a.score(p)
				return p, nil
			}
			// Only bursts past the settle time count: one read from the
			// serial port just after the retune may be from before it.
			if m.Bursts > 0 {
				a.mu.Lock()
				st := AutoMeasuring
				if now.Sub(m.Last) > o.Quiet {
					st = AutoWaiting
				}
				a.st.State = st
				a.mu.Unlock()
				if st == AutoWaiting && now.Sub(m.Last) > o.Rewake {
					break // retune again, in case the modem stopped listening
				}
				continue
			}
			if now.Sub(t0) < o.Settle+o.Deaf {
				continue
			}
			a.mu.Lock()
			ref := a.ref
			a.mu.Unlock()
			if ref == off {
				// Nothing on the offset that heard before: the handheld
				// stopped. Wait here, retuning now and then.
				a.set(func(s *AutoStatus) { s.State = AutoWaiting })
				if now.Sub(t0) < o.Settle+o.Rewake {
					continue
				}
				break
			}
			keyed, err := a.probe(ctx, ref)
			if err != nil {
				return AutoPoint{}, err
			}
			if keyed {
				p := AutoPoint{Offset: off, BER: 1, Deaf: true}
				a.score(p)
				return p, nil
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
	a.st.Points = append(a.st.Points, p)
	a.st.Measured = len(a.st.Points)
	if !p.Deaf {
		a.st.State = AutoMeasuring
	}
}
