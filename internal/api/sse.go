package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/store"
)

// sseMsg is a pre-framed SSE message for every client.
type sseMsg struct {
	all []byte
}

func frame(event string, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte("null")
	}
	return []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
}

type client struct {
	ch   chan sseMsg
	done chan struct{}
	once sync.Once
}

func (c *client) close() { c.once.Do(func() { close(c.done) }) }

// hub fans events out to SSE clients. A client whose buffer is full is
// dropped (its handler returns, the browser reconnects and gets full state).
type hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
	onCount func(n int)
	dropped atomic.Uint64
}

func newHub(onCount func(int)) *hub {
	return &hub{clients: map[*client]struct{}{}, onCount: onCount}
}

const clientBuffer = 64

func (h *hub) add() *client {
	c := &client{ch: make(chan sseMsg, clientBuffer), done: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	n := len(h.clients)
	h.mu.Unlock()
	h.onCount(n)
	return c
}

func (h *hub) remove(c *client) {
	h.mu.Lock()
	_, ok := h.clients[c]
	delete(h.clients, c)
	n := len(h.clients)
	h.mu.Unlock()
	c.close()
	if ok {
		h.onCount(n)
	}
}

func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (h *hub) broadcast(m sseMsg) {
	h.mu.Lock()
	var dropped []*client
	for c := range h.clients {
		select {
		case c.ch <- m:
		default:
			dropped = append(dropped, c)
			delete(h.clients, c)
		}
	}
	n := len(h.clients)
	h.mu.Unlock()
	for _, c := range dropped {
		c.close()
		h.dropped.Add(1)
	}
	if len(dropped) > 0 {
		h.onCount(n)
	}
}

func (h *hub) closeAll() {
	h.mu.Lock()
	cs := h.clients
	h.clients = map[*client]struct{}{}
	h.mu.Unlock()
	for c := range cs {
		c.close()
	}
}

// broadcastFavorites sends the favorites to the browsers and the scan lists
// to the node. retry: AllStar nodes whose favorite was added or edited.
func (s *Server) broadcastFavorites(retry ...string) {
	go s.pushScan(context.Background(), retry...) // the scan links follow the favorites
	s.bmEval()
	favs, err := s.favoritesJSON("")
	if err != nil {
		s.d.Logger.Printf("favorites broadcast: %v", err)
		return
	}
	f := frame("favorites", favs)
	s.hub.broadcast(sseMsg{all: f})
}

// broadcastSchedules sends the schedules snapshot (the same frame for all
// roles).
func (s *Server) broadcastSchedules() {
	if s.d.Schedules == nil {
		return
	}
	f := frame("schedules", s.d.Schedules.Snapshot())
	s.hub.broadcast(sseMsg{all: f})
}

// systemLoop pushes System to clients every SystemInterval while any are
// connected.
func (s *Server) systemLoop(ctx context.Context) {
	t := time.NewTicker(s.SystemInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.hub.count() == 0 {
				continue
			}
			f := frame("system", s.systemJSON(ctx))
			s.hub.broadcast(sseMsg{all: f})
			if s.d.Updates != nil {
				s.broadcastUpdates()
			}
		}
	}
}

// sseWriteTimeout bounds a single write to an event stream (a var for tests).
var sseWriteTimeout = 10 * time.Second

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, u store.User) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	write := func(b []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
		// Over HTTP/2 the deadline is a per-stream timer that resets the stream
		// (RST_STREAM INTERNAL_ERROR) when it fires, even with nothing to write.
		// Clear it so it only bounds this write, not the idle time after it.
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	c := s.hub.add()
	defer s.hub.remove(c)

	nj := s.nodeJSON()
	if !write(frame("hello", map[string]any{"user": userJSON(u), "version": s.d.Version, "instance": s.instance,
		"settings": s.settings(), "setupNeeded": nj.SetupNeeded})) ||
		!write(frame("node", nj)) {
		return
	}
	if !write(s.bmActiveFrame()) || !write(frame("nowcalling", s.nc.tr.Snapshot())) {
		return
	}
	if s.d.Updates != nil && !write(frame("updates", s.updatesBadge())) {
		return
	}
	ping := time.NewTicker(s.PingInterval)
	defer ping.Stop()
	token := auth.TokenFrom(r)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stop:
			return
		case <-c.done:
			return
		case m := <-c.ch:
			if len(m.all) == 0 {
				continue
			}
			if !write(m.all) {
				return
			}
		case <-ping.C:
			// Re-validate: a logout takes effect.
			if _, err := s.d.Auth.Validate(token); err != nil {
				return
			}
			if !write([]byte(": ping\n\n")) {
				return
			}
		}
	}
}
