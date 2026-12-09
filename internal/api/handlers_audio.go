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
// (the node's audio socket) to a WebSocket as binary messages. The ticket is
// the terminal's mechanism (terminal_session.go), kept in its own store.

// audioRoutes registers the endpoints.
func (s *Server) audioRoutes() {
	s.mux.HandleFunc("POST /api/audio/ticket", s.authed(s.handleAudioTicket))
	s.mux.HandleFunc("GET /api/audio/listen", s.authed(s.handleAudioListen))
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
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 10)
	// The browser sends nothing; reading detects that it went away.
	ctx := ws.CloseRead(r.Context())
	go func() { <-ctx.Done(); stream.Close() }()
	relayAudio(ctx, ws, stream)
}

// relayAudio sends each frame as one binary message: the type byte, the slot
// byte, then 320 bytes of little-endian int16 PCM.
func relayAudio(ctx context.Context, ws *websocket.Conn, stream *node.AudioStream) {
	msg := make([]byte, 2, 2+node.AudioFrameLen)
	msg[0] = node.AudioRX
	for {
		slot, pcm, err := stream.Next()
		if err != nil {
			if ctx.Err() == nil {
				_ = ws.Close(websocket.StatusTryAgainLater, "audio unavailable")
			}
			return
		}
		msg[1] = slot
		msg = append(msg[:2], pcm...)
		wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err = ws.Write(wctx, websocket.MessageBinary, msg)
		cancel()
		if err != nil {
			_ = ws.Close(websocket.StatusGoingAway, "")
			return
		}
	}
}
