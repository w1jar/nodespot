package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// settingPTT is the switch of push-to-talk from the browser; unset means off,
// only "true" turns it on.
const settingPTT = "ptt.web"

// PTTEnabled reports the stored push-to-talk switch (default off).
func PTTEnabled(st *store.Store) bool {
	if st == nil {
		return false
	}
	v, err := st.GetSetting(settingPTT)
	return err == nil && v == "true"
}

// pttGate passes the browser's push-to-talk to the node only while the switch
// is on, and unkeys every talker when it is turned off.
type pttGate struct {
	mu    sync.Mutex
	conns map[*pttConn]struct{}
}

// pttConn is one Listen WebSocket's talk path.
type pttConn struct {
	ws     *websocket.Conn
	stream *node.AudioStream
	keyed  bool // a KEY went to the node and no UNKEY yet (under pttGate.mu)
	slot   byte
}

func (g *pttGate) add(c *pttConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.conns == nil {
		g.conns = map[*pttConn]struct{}{}
	}
	g.conns[c] = struct{}{}
}

func (g *pttGate) remove(c *pttConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.conns, c)
}

// pttText is a state the server itself sends the browser.
func pttText(ctx context.Context, ws *websocket.Conn, ptt string, slot byte) {
	b, _ := json.Marshal(node.WebState{PTT: ptt, Slot: int(slot), Why: "disabled"})
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = ws.Write(wctx, websocket.MessageText, b)
}

// forward passes one message from the browser to the node, as the switch
// allows: while it is off a KEY is answered denied/disabled and nothing goes
// to the node. It reports false when the node's stream failed.
func (s *Server) forwardPTT(ctx context.Context, c *pttConn, typ, slot byte, p []byte) bool {
	g := &s.ptt
	g.mu.Lock()
	switch typ {
	case node.AudioKey:
		if !PTTEnabled(s.d.Store) {
			g.mu.Unlock()
			pttText(ctx, c.ws, node.WebDenied, slot)
			return true
		}
		c.keyed, c.slot = true, slot
	case node.AudioUnkey:
		if !c.keyed {
			g.mu.Unlock()
			return true
		}
		c.keyed = false
	case node.AudioTX, node.AudioTXWide:
		if !c.keyed {
			g.mu.Unlock()
			return true
		}
	}
	err := c.stream.Send(typ, slot, p)
	g.mu.Unlock()
	return err == nil
}

// pttOff unkeys every browser that is keyed: the switch was turned off.
func (s *Server) pttOff() {
	g := &s.ptt
	g.mu.Lock()
	defer g.mu.Unlock()
	for c := range g.conns {
		if !c.keyed {
			continue
		}
		c.keyed = false
		_ = c.stream.Send(node.AudioUnkey, c.slot, nil)
		go pttText(context.Background(), c.ws, node.WebEnded, c.slot)
	}
}

func (s *Server) handlePTTGet(w http.ResponseWriter, _ *http.Request, _ store.User) {
	writeJSON(w, 200, map[string]bool{"enabled": PTTEnabled(s.d.Store)})
}

// handlePTTPut switches push-to-talk from the browser on or off. Off unkeys
// whoever is transmitting at once. Every open page hears of it (settings event).
func (s *Server) handlePTTPut(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.d.Store == nil {
		writeErr(w, 503, "unavailable", "settings are not available")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Enabled == nil {
		writeErr(w, 400, "bad_request", "enabled (true or false) is required")
		return
	}
	v := "false"
	if *in.Enabled {
		v = "true"
	}
	s.ptt.mu.Lock() // a KEY in flight sees the old or the new switch, never half
	err := s.d.Store.SetSetting(settingPTT, v)
	s.ptt.mu.Unlock()
	if err != nil {
		s.internal(w, err)
		return
	}
	if !*in.Enabled {
		s.pttOff()
	}
	s.audit(u, "ptt.web", map[string]any{"enabled": *in.Enabled})
	s.hub.broadcast(sseMsg{all: frame("settings", s.settings())})
	writeJSON(w, 200, map[string]bool{"enabled": *in.Enabled})
}
