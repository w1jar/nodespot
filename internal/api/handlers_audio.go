package api

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// Listen in the browser: GET /api/audio/listen relays what the node hears
// (the node's audio socket) to a WebSocket as binary messages, and the
// browser's push-to-talk the other way (KEY, TX audio, UNKEY), with the
// node's transmission states as text (JSON) messages. The ticket is the
// terminal's mechanism (terminal_session.go), kept in its own store.

// audioRoutes registers the endpoints.
func (s *Server) audioRoutes() {
	s.mux.HandleFunc("POST /api/audio/ticket", s.authed(s.handleAudioTicket))
	s.mux.HandleFunc("GET /api/audio/listen", s.authed(s.handleAudioListen))
	s.mux.HandleFunc("GET /api/audio/ptt", s.authed(s.handlePTTGet))
	s.mux.HandleFunc("PUT /api/audio/ptt", s.authed(s.handlePTTPut))
}

// AudioOpener is implemented by the node client: it connects to the node's
// audio socket. The API finds it by type assertion on Deps.Node.
type AudioOpener interface {
	OpenAudio(ctx context.Context) (*node.AudioStream, error)
}

func (s *Server) audioOpener(w http.ResponseWriter) AudioOpener {
	if s.d.Node == nil {
		writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node is not available")
		return nil
	}
	op, ok := s.d.Node.(AudioOpener)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node has no audio channel")
		return nil
	}
	return op
}

func (s *Server) handleAudioTicket(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.audioOpener(w) == nil {
		return
	}
	tok, err := s.audioTickets.issue(u.ID, auth.SessionHash(auth.TokenFrom(r)))
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many tickets, try again in a moment")
		return
	}
	writeJSON(w, 200, map[string]any{"ticket": tok, "expiresIn": int(terminalTicketTTL / time.Second)})
}

func (s *Server) handleAudioListen(w http.ResponseWriter, r *http.Request, u store.User) {
	// Same rules as the terminal: the Origin must name this host, and the
	// one-time ticket must belong to this user and login session.
	if !terminalOriginOK(r, s.d.AllowedOrigins) {
		writeErr(w, http.StatusForbidden, "csrf", "cross-origin request rejected")
		return
	}
	op := s.audioOpener(w)
	if op == nil {
		return
	}
	if !s.audioTickets.redeem(r.URL.Query().Get("ticket"), u.ID, auth.SessionHash(auth.TokenFrom(r))) {
		writeErr(w, http.StatusForbidden, "bad_ticket", "invalid or expired ticket")
		return
	}
	stream, err := op.OpenAudio(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node is not running")
		return
	}
	defer stream.Close()
	if r.URL.Query().Get("rate") == "48000" { // the page plays 48 kHz too
		if err := stream.Send(node.AudioWide, 0, nil); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node is not running")
			return
		}
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	// A TX message is the largest the browser sends; anything bigger closes
	// the socket, which ends its transmission.
	ws.SetReadLimit(webReadLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() { <-ctx.Done(); stream.Close() }() // the node ends the transmission
	pc := &pttConn{ws: ws, stream: stream}
	s.ptt.add(pc)
	defer s.ptt.remove(pc)
	go func() { defer cancel(); s.readPTT(ctx, pc) }()
	go func() { defer cancel(); keepListener(ctx, ws, listenPing) }()
	relayAudio(ctx, ws, stream)
}

// listenPing is how often a listener's browser is asked whether it is still
// there, and how long it may take to answer.
var listenPing = 10 * time.Second

// keepListener returns once the browser no longer answers. Without it, one
// that vanished (a sleeping phone, a lost network) keeps one of the few places
// for listeners until something is played. The browser answers by itself;
// readPTT must be reading for the answer to be seen.
func keepListener(ctx context.Context, ws *websocket.Conn, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, every)
		err := ws.Ping(pctx)
		cancel()
		if err != nil {
			return
		}
	}
}

// webReadLimit bounds a message from the browser.
const webReadLimit = 2 + node.AudioWideLen

// readPTT copies the browser's push-to-talk to the node until the socket
// closes, while the push-to-talk switch is on (forwardPTT): KEY and UNKEY are
// 2 bytes (type, slot; a KEY may have a third, its flags), TX is 2 + 320 bytes
// of little-endian int16 PCM (at 48 kHz 2 + 1920).
// Anything else is dropped.
func (s *Server) readPTT(ctx context.Context, c *pttConn) {
	for {
		typ, msg, err := c.ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary || len(msg) < 2 {
			continue
		}
		switch {
		case (msg[0] == node.AudioKey || msg[0] == node.AudioUnkey) && len(msg) == 2,
			msg[0] == node.AudioKey && len(msg) == 3,
			msg[0] == node.AudioTX && len(msg) == 2+node.AudioFrameLen,
			msg[0] == node.AudioTXWide && len(msg) == 2+node.AudioWideLen:
			if !s.forwardPTT(ctx, c, msg[0], msg[1], msg[2:]) {
				return
			}
		}
	}
}

// relayAudio sends each frame as one binary message: the type byte, the slot
// byte, then 320 bytes (1920 at 48 kHz) of little-endian int16 PCM; and each transmission state
// as a text message (its JSON).
func relayAudio(ctx context.Context, ws *websocket.Conn, stream *node.AudioStream) {
	msg := make([]byte, 2, 2+node.AudioWideLen)
	for {
		typ, slot, p, err := stream.Next()
		if err != nil {
			if ctx.Err() == nil {
				_ = ws.Close(websocket.StatusTryAgainLater, "audio unavailable")
			}
			return
		}
		kind, out := websocket.MessageBinary, msg
		if typ == node.AudioState {
			kind, out = websocket.MessageText, p
		} else {
			msg[0], msg[1] = typ, slot
			msg = append(msg[:2], p...)
			out = msg
		}
		wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err = ws.Write(wctx, kind, out)
		cancel()
		if err != nil {
			_ = ws.Close(websocket.StatusGoingAway, "")
			return
		}
	}
}
