package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/native/audio"
)

func (e *env) audioTicket(role string) string {
	e.t.Helper()
	var out struct {
		Ticket    string `json:"ticket"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if c := e.do(role, "POST", "/api/audio/ticket", nil, &out); c != 200 || out.Ticket == "" || out.ExpiresIn != 30 {
		e.t.Fatalf("audio ticket: %d %+v", c, out)
	}
	return out.Ticket
}

func (e *env) dialAudio(role, query, origin string) (*websocket.Conn, *http.Response, error) {
	h := http.Header{}
	if c := e.ck[role]; c != "" {
		h.Set("Cookie", auth.CookieName+"="+c)
	}
	if origin == "" {
		origin = e.ts.URL
	}
	if origin != "-" {
		h.Set("Origin", origin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/api/audio/listen"+query, &websocket.DialOptions{HTTPHeader: h})
}

func TestAudioAuth(t *testing.T) {
	e := newEnv(t, opts{})
	// Signed out: no ticket, no socket.
	if c, _, _ := e.raw("POST", "/api/audio/ticket", nil, "", map[string]string{"X-nodespot": "1"}); c != 401 {
		t.Fatalf("ticket signed out: %d", c)
	}
	// The ticket POST needs the CSRF header like every write.
	if c, _, _ := e.raw("POST", "/api/audio/ticket", nil, e.ck["admin"], map[string]string{"X-nodespot": ""}); c != 403 {
		t.Fatalf("ticket without CSRF header: %d", c)
	}
	_, resp, err := e.dialAudio("admin", "", "")
	if !refused(resp, err, 403) {
		t.Fatalf("no ticket: %v %v", resp, err)
	}
	_, resp, err = e.dialAudio("admin", "?ticket=nonsense", "")
	if !refused(resp, err, 403) {
		t.Fatalf("bad ticket: %v %v", resp, err)
	}
	_, resp, err = e.dialAudio("admin", "?ticket="+e.audioTicket("admin"), "https://evil.example")
	if !refused(resp, err, 403) {
		t.Fatalf("bad origin: %v %v", resp, err)
	}
	_, resp, err = e.dialAudio("admin", "?ticket="+e.audioTicket("admin"), "-")
	if !refused(resp, err, 403) {
		t.Fatalf("no origin: %v %v", resp, err)
	}
	_, resp, err = e.dialAudio("", "?ticket="+e.audioTicket("admin"), "")
	if !refused(resp, err, 401) {
		t.Fatalf("no cookie: %v %v", resp, err)
	}
}

func TestAudioListenRelay(t *testing.T) {
	e := newEnv(t, opts{})
	tk := e.audioTicket("admin")
	c, _, err := e.dialAudio("admin", "?ticket="+tk, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	// A ticket works once.
	if _, resp, err := e.dialAudio("admin", "?ticket="+tk, ""); !refused(resp, err, 403) {
		t.Fatalf("ticket reused: %v %v", resp, err)
	}
	hub := e.node.Engine.Listen()
	deadline := time.Now().Add(5 * time.Second)
	for !hub.Active() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	var f audio.Frame
	f[0], f[159] = 1234, -5
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hub.Publish(2, &f)
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(b) != 322 || b[0] != 1 || b[1] != 2 {
		t.Fatalf("read: %v %v len %d", err, typ, len(b))
	}
	if int16(uint16(b[2])|uint16(b[3])<<8) != 1234 || int16(uint16(b[320])|uint16(b[321])<<8) != -5 {
		t.Fatalf("samples % x", b[:4])
	}
}
