package calib_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/calib"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

func fastAuto(saved int) calib.AutoOptions {
	return calib.AutoOptions{
		Saved:  saved,
		Settle: 5 * time.Millisecond,
		Deaf:   120 * time.Millisecond,
		Probe:  100 * time.Millisecond,
		Quiet:  60 * time.Millisecond,
		Tick:   2 * time.Millisecond,
	}
}

// keyer keys the handheld: calls of burst bursts back to back, with a
// pause between them when pause is set, until ctx ends. It plays on while
// the modem is retuning (ErrNoRX) as a handheld that stays keyed does.
type keyer struct {
	pause  time.Duration
	bursts int
	keyed  atomic.Bool
}

func (k *keyer) run(ctx context.Context, r *rig) {
	for ctx.Err() == nil {
		k.keyed.Store(true)
		err := r.m.PlayCall(ctx, fake.RXCall{Src: testSrc, Dst: 91, CC: 1, AMBE: manyAMBE(3 * k.bursts), Interval: time.Millisecond})
		if errors.Is(err, fake.ErrNoRX) {
			time.Sleep(time.Millisecond)
			continue
		}
		if k.pause > 0 {
			k.keyed.Store(false)
			select {
			case <-ctx.Done():
			case <-time.After(k.pause):
			}
		}
	}
}

// model: no errors within baseRX+300 +-100 Hz, 3 errors a burst per 100 Hz
// further, and nothing decoded past 1200 Hz from it.
var autoModel = fake.RXErrorModel{CenterHz: baseRX + 300, ErrsPerKHz: 30, DeadbandHz: 100, DeafHz: 1200}

func runAuto(t *testing.T, k *keyer) (calib.AutoStatus, *rig) {
	t.Helper()
	m := autoModel
	r := newRig(t, 0, &m)
	kctx, stop := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { k.run(kctx, r); close(done) }()
	defer func() { stop(); <-done }()
	a := calib.NewAuto(r.s, fastAuto(0))
	st := a.Run(r.ctx)
	return st, r
}

func checkResult(t *testing.T, st calib.AutoStatus, r *rig) {
	t.Helper()
	if st.State != calib.AutoDone || st.Result == nil {
		t.Fatalf("state %s, err %q", st.State, st.Err)
	}
	if st.Result.Center != 300 {
		t.Errorf("center %d, want 300 (%+v)", st.Result.Center, *st.Result)
	}
	if r.s.Offset() != 300 {
		t.Errorf("left on %d, want the suggestion", r.s.Offset())
	}
	seen := map[int]bool{}
	for _, p := range st.Points {
		if seen[p.Offset] {
			t.Errorf("offset %d scored twice", p.Offset)
		}
		seen[p.Offset] = true
		d := p.Offset - 300
		if d < 0 {
			d = -d
		}
		if p.Deaf != (d > 1200) {
			t.Errorf("offset %d: deaf %v", p.Offset, p.Deaf)
		}
		if !p.Deaf && p.Bursts < 20 {
			t.Errorf("offset %d scored on %d bursts", p.Offset, p.Bursts)
		}
	}
	// 17 coarse (-2000..2000 by 250) and the fine steps around 300 that
	// the coarse pass did not have.
	if len(st.Points) != st.Planned || st.Measured != st.Planned || st.Planned < 17+6 {
		t.Errorf("measured %d of %d planned, %d points", st.Measured, st.Planned, len(st.Points))
	}
	noTX(t, r.m)
}

func TestAutoKeyedThroughout(t *testing.T) {
	st, r := runAuto(t, &keyer{bursts: 400})
	checkResult(t, st, r)
}

func TestAutoKeyerLetsGo(t *testing.T) {
	// Overs with gaps: the search has to tell a gap from a deaf offset, and
	// wait. An over is longer than the deaf time and the probe together,
	// as on the air (1.5 + 1.2 s, against overs of several seconds).
	st, r := runAuto(t, &keyer{bursts: 300, pause: 250 * time.Millisecond})
	checkResult(t, st, r)
}

func TestAutoNothingHeard(t *testing.T) {
	m := autoModel
	r := newRig(t, 0, &m)
	ctx, cancel := context.WithTimeout(r.ctx, 300*time.Millisecond)
	defer cancel()
	a := calib.NewAuto(r.s, fastAuto(0))
	st := a.Run(ctx)
	if st.State != calib.AutoFailed || st.Err != "stopped" || len(st.Points) != 0 {
		t.Fatalf("%+v", st)
	}
	noTX(t, r.m)
}

func TestTuner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m := fake.New(fake.Options{})
	model := autoModel
	m.SetRXErrors(&model)
	s := calib.NewSession(fastSettings(m), freqFor, mmdvm.FreqRules{UHFOnly: true}, 0)
	o := fastAuto(0)
	tn := calib.NewTuner(s, o, 5*time.Second)
	defer tn.Close()
	r := &rig{t: t, ctx: ctx, m: m, s: s}
	k := &keyer{bursts: 400}
	kctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { k.run(kctx, r); close(done) }()
	defer func() { stop(); <-done }()
	waitDone := func() node.RXTune {
		for ctx.Err() == nil {
			if st := tn.Status(); st.State == "done" || st.State == "failed" {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out")
		return node.RXTune{}
	}
	st := waitDone()
	if st.Result == nil || st.Result.OffsetHz != 300 || st.Measured != st.Planned || len(st.Points) != st.Measured {
		t.Fatalf("%+v", st)
	}
	tn.Again()
	if st := tn.Status(); st.State == "done" || st.Measured != 0 {
		t.Errorf("again kept the old search: %+v", st)
	}
	if st := waitDone(); st.Result == nil || st.Result.OffsetHz != 300 {
		t.Fatalf("again: %+v", st)
	}
	tn.Close()
	tn.Close() // twice is fine
	noTX(t, m)
}
