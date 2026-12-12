package api

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"github.com/w1jar/nodespot/internal/bmlh"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/useragent"
)

// bmFeed is the BrandMeister last-heard follower (*bmlh.Feed; a fake in
// tests): Run until ctx ends, with SetWant changing the talkgroups followed.
type bmFeed interface {
	SetWant(tgs []int64)
	Run(ctx context.Context)
}

// defaultBMFeed builds a feed reporting its state to onChange.
func (s *Server) defaultBMFeed(onChange func(bmlh.State)) bmFeed {
	f := bmlh.NewFeed(useragent.String(), onChange)
	f.Logf = s.d.Logger.Printf
	return f
}

// bmState runs the last-heard feed while BrandMeister runs (active, on a
// Split slot or in the background) and there is a BrandMeister favorite, and
// tells the browsers (SSE "bmactive") which favorite talkgroups it follows
// (the feed is joined to their rooms) and which of those have a call in
// progress.
type bmState struct {
	// NewFeed builds the feed (a field so tests need no network).
	newFeed func(onChange func(bmlh.State)) bmFeed

	evalMu  sync.Mutex // serializes start/stop decisions
	base    context.Context
	cancel  context.CancelFunc
	feed    bmFeed
	modeOn  bool // BrandMeister was running at the last check
	stopped bool // Shutdown ran

	mu       sync.Mutex // guards cur, followed and active
	cur      bmFeed     // the feed whose reports count
	followed []int64
	active   []int64
}

// setBMBase sets the context feeds run under (the server's).
func (s *Server) setBMBase(ctx context.Context) {
	s.bm.evalMu.Lock()
	s.bm.base = ctx
	s.bm.evalMu.Unlock()
	s.bmEval()
}

// bmActiveFrame is the current "bmactive" frame.
func (s *Server) bmActiveFrame() []byte {
	s.bm.mu.Lock()
	defer s.bm.mu.Unlock()
	return bmFrame(s.bm.followed, s.bm.active)
}

func bmFrame(followed, tgs []int64) []byte {
	if followed == nil {
		followed = []int64{}
	}
	if tgs == nil {
		tgs = []int64{}
	}
	return frame("bmactive", map[string]any{"followed": followed, "tgs": tgs})
}

// bmModeActive reports whether BrandMeister runs on the node (as the active
// mode, on either slot in Split, or in the background) and the node is
// reachable.
func (s *Server) bmModeActive() bool {
	st, running := s.nw.status()
	if !running {
		return false
	}
	if st.Active == mode.BM {
		return true
	}
	for _, ss := range st.Slots {
		if ss.Active == mode.BM {
			return true
		}
	}
	for _, bg := range st.Background {
		if bg.Mode == mode.BM {
			return true
		}
	}
	return false
}

// bmNodeChanged is called on every node status change: it re-evaluates only
// when BrandMeister's being active has changed.
func (s *Server) bmNodeChanged() {
	on := s.bmModeActive()
	s.bm.evalMu.Lock()
	same := on == s.bm.modeOn
	s.bm.evalMu.Unlock()
	if !same {
		s.bmEval()
	}
}

// bmWanted is the BrandMeister favorites' talkgroups worth following.
func (s *Server) bmWanted() []int64 {
	if s.d.Store == nil {
		return nil
	}
	favs, err := s.d.Store.ListFavorites(mode.BM)
	if err != nil {
		s.d.Logger.Printf("brandmeister last heard: favorites: %v", err)
		return nil
	}
	var out []int64
	for _, f := range favs {
		tg, err := strconv.ParseInt(f.Target, 10, 64)
		if err == nil && bmlh.Followable(tg) && !slices.Contains(out, tg) {
			out = append(out, tg)
		}
	}
	return out
}

// bmEval starts, stops or retargets the feed: it runs only while BrandMeister
// runs (active, on a Split slot or in the background) and a BrandMeister
// favorite exists.
func (s *Server) bmEval() {
	b := &s.bm
	b.evalMu.Lock()
	defer b.evalMu.Unlock()
	b.modeOn = s.bmModeActive()
	var want []int64
	if b.modeOn && !b.stopped {
		want = s.bmWanted()
	}
	if len(want) == 0 {
		s.bmStopLocked()
		return
	}
	if b.feed == nil {
		var f bmFeed
		f = b.newFeed(func(st bmlh.State) { s.bmReport(f, st) })
		base := b.base
		if base == nil {
			base = context.Background()
		}
		ctx, cancel := context.WithCancel(base)
		b.feed, b.cancel = f, cancel
		b.mu.Lock()
		b.cur = f
		b.mu.Unlock()
		go f.Run(ctx)
	}
	b.feed.SetWant(want)
}

// bmStopLocked stops the feed (evalMu held) and clears both lists.
func (s *Server) bmStopLocked() {
	b := &s.bm
	if b.feed == nil {
		return
	}
	b.cancel()
	b.feed, b.cancel = nil, nil
	b.mu.Lock()
	b.cur = nil
	s.bmSetState(bmlh.State{})
	b.mu.Unlock()
}

// bmReport is the feed's OnChange: f's state, ignored once f is stopped.
func (s *Server) bmReport(f bmFeed, st bmlh.State) {
	s.bm.mu.Lock()
	defer s.bm.mu.Unlock()
	if s.bm.cur != f {
		return
	}
	s.bmSetState(st)
}

// bmSetState stores and broadcasts the state if it changed (bm.mu held).
func (s *Server) bmSetState(st bmlh.State) {
	f, a := st.Followed, st.Active
	if len(f) == 0 {
		f = nil
	}
	if len(a) == 0 {
		a = nil
	}
	if slices.Equal(f, s.bm.followed) && slices.Equal(a, s.bm.active) {
		return
	}
	s.bm.followed, s.bm.active = slices.Clone(f), slices.Clone(a)
	s.hub.broadcast(sseMsg{all: bmFrame(s.bm.followed, s.bm.active)})
}

// bmShutdown stops the feed for good.
func (s *Server) bmShutdown() {
	s.bm.evalMu.Lock()
	defer s.bm.evalMu.Unlock()
	s.bm.stopped = true
	s.bmStopLocked()
}
