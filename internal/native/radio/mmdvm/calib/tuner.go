package calib

import (
	"context"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
)

// Tuner runs the automatic search for the node's receive tuner: it opens the
// session, searches, and can search again. It is node.RXTuner.
type Tuner struct {
	s    *Session
	o    AutoOptions
	wait time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	opening bool
	openErr string
	auto    *Auto
	stopRun context.CancelFunc
}

var _ node.RXTuner = (*Tuner)(nil)

// NewTuner opens s in the background (waiting up to wait for the modem)
// and starts a search with o. Close ends it and closes s.
func NewTuner(s *Session, o AutoOptions, wait time.Duration) *Tuner {
	ctx, cancel := context.WithCancel(context.Background())
	t := &Tuner{s: s, o: o, wait: wait, ctx: ctx, cancel: cancel, opening: true}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		if err := s.Start(ctx, wait); err != nil {
			t.mu.Lock()
			t.opening, t.openErr = false, err.Error()
			t.mu.Unlock()
			return
		}
		t.mu.Lock()
		t.opening = false
		t.mu.Unlock()
		t.Again()
	}()
	return t
}

// Again starts the search over, around the saved offset; or around the
// last suggestion when its good range reached the end of the range, as the
// best offset may lie beyond it.
func (t *Tuner) Again() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.opening || t.openErr != "" || t.ctx.Err() != nil {
		return
	}
	if t.stopRun != nil {
		t.stopRun()
	}
	o := t.o
	if t.auto != nil {
		if r := t.auto.Status().Result; r != nil && r.Edge {
			o.Saved = r.Center
		}
	}
	ctx, stop := context.WithCancel(t.ctx)
	a := NewAuto(t.s, o)
	t.auto, t.stopRun = a, stop
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		a.Run(ctx)
	}()
}

// Status is the search's state.
func (t *Tuner) Status() node.RXTune {
	t.mu.Lock()
	opening, openErr, a := t.opening, t.openErr, t.auto
	t.mu.Unlock()
	switch {
	case opening:
		return node.RXTune{State: "opening", OffsetHz: t.o.Saved}
	case openErr != "":
		return node.RXTune{State: string(AutoFailed), OffsetHz: t.o.Saved, Error: openErr}
	case a == nil:
		return node.RXTune{State: string(AutoFailed), OffsetHz: t.o.Saved, Error: "stopped"}
	}
	st := a.Status()
	out := node.RXTune{State: string(st.State), OffsetHz: st.Offset,
		Measured: st.Measured, Planned: st.Planned, Keyed: st.Keyed, Error: st.Err}
	if st.Checking && st.State == AutoMeasuring {
		v := st.Undecoded
		out.UndecodedHz = &v
	}
	if st.LiveOK && st.Keyed {
		v := st.Live
		out.LiveBER = &v
	}
	for _, p := range st.Points {
		out.Points = append(out.Points, node.RXTunePoint{OffsetHz: p.Offset, BER: p.BER, Bursts: p.Bursts, Deaf: p.Deaf})
	}
	if r := st.Result; r != nil {
		out.Result = &node.RXTuneResult{OffsetHz: r.Center, LoHz: r.Lo, HiHz: r.Hi, BestHz: r.Best.Offset,
			BestBER: r.Best.BER, Edge: r.Edge, Flat: r.Flat}
	}
	return out
}

// Close stops the search and closes the modem.
func (t *Tuner) Close() {
	t.cancel()
	t.wg.Wait()
	t.s.Close()
}
