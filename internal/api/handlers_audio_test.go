package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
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
		h.Set("Cookie", auth.CookieNameHTTP+"="+c)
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

// With ?rate=48000 a call that came at 48 kHz is relayed so, the rest as ever.
func TestAudioListenRelayWide(t *testing.T) {
	e := newEnv(t, opts{})
	c, _, err := e.dialAudio("admin", "?ticket="+e.audioTicket("admin")+"&rate=48000", "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	hub := e.node.Engine.Listen()
	deadline := time.Now().Add(5 * time.Second)
	for !hub.Active() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	read := func() []byte {
		typ, b, err := c.Read(ctx)
		if err != nil || typ != websocket.MessageBinary {
			t.Fatalf("read: %v %v", err, typ)
		}
		return b
	}
	var f audio.Frame
	var w audio.Wide
	w[0], w[959] = 1234, -5
	// The node reads the request for 48 kHz on its own time.
	var b []byte
	for i := 0; i < 100; i++ {
		hub.PublishSound(0, &audio.Sound{PCM: f, Wide: &w}, false)
		if b = read(); b[0] == node.AudioRXWide {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(b) != 1922 || b[0] != 7 || b[1] != 0 || int16(uint16(b[2])|uint16(b[3])<<8) != 1234 || int16(uint16(b[1920])|uint16(b[1921])<<8) != -5 {
		t.Fatalf("48 kHz frame: % x, %d bytes", b[:4], len(b))
	}
	hub.Publish(1, &f)
	if b = read(); len(b) != 322 || b[0] != 1 || b[1] != 1 {
		t.Fatalf("8 kHz frame: % x, %d bytes", b[:4], len(b))
	}
}

// pttDial opens a Listen socket as the admin.
func (e *env) pttDial() *websocket.Conn {
	e.t.Helper()
	c, _, err := e.dialAudio("admin", "?ticket="+e.audioTicket("admin"), "")
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.CloseNow() })
	return c
}

// pttState reads text messages until one has ptt want.
func pttState(t *testing.T, c *websocket.Conn, want string) node.WebState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", want, err)
		}
		if typ != websocket.MessageText {
			continue
		}
		var st node.WebState
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatalf("state %s: %v", b, err)
		}
		if st.PTT == want {
			return st
		}
	}
}

func pttSend(t *testing.T, c *websocket.Conn, msg []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, msg); err != nil {
		t.Fatal(err)
	}
}

func pttFrame() []byte {
	m := make([]byte, 2+node.AudioFrameLen)
	m[0] = node.AudioTX
	for i := 2; i < len(m); i += 2 {
		m[i] = 0x10 // a loud frame
	}
	return m
}

func (e *env) setPTT(on bool) {
	e.t.Helper()
	var out struct {
		Enabled bool `json:"enabled"`
	}
	if c := e.do("admin", "PUT", "/api/audio/ptt", map[string]bool{"enabled": on}, &out); c != 200 || out.Enabled != on {
		e.t.Fatalf("PUT ptt %v: %d %+v", on, c, out)
	}
}

// webTalker waits for the browser's talker in the last-heard list to be on
// (or to have ended).
func (e *env) webTalker(on bool) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h := e.node.Engine.Heard(1)
		if len(h) == 1 && h[0].Via == mode.ViaWeb && h[0].End.IsZero() == on {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatalf("web talker on=%v: %+v", on, e.node.Engine.Heard(1))
}

// Push-to-talk from the browser is off until turned on: a KEY is answered
// denied/disabled and never reaches the node.
func TestPTTOffByDefault(t *testing.T) {
	e := newEnv(t, opts{})
	var out struct {
		Enabled *bool `json:"enabled"`
	}
	if c := e.do("admin", "GET", "/api/audio/ptt", nil, &out); c != 200 || out.Enabled == nil || *out.Enabled {
		t.Fatalf("GET ptt: %d %+v", c, out)
	}
	if err := e.node.Engine.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	c := e.pttDial()
	pttSend(t, c, []byte{node.AudioKey, 0})
	if st := pttState(t, c, node.WebDenied); st.Why != "disabled" {
		t.Fatalf("state %+v", st)
	}
	pttSend(t, c, pttFrame())
	time.Sleep(100 * time.Millisecond)
	if len(e.node.Engine.Heard(1)) != 0 || len(e.fake(mode.BM).Sent()) != 0 {
		t.Fatal("the key reached the node while off")
	}
	// The switch needs the CSRF header and a value.
	if code, _, _ := e.raw("PUT", "/api/audio/ptt", map[string]bool{"enabled": true}, e.ck["admin"], map[string]string{"X-nodespot": ""}); code != 403 {
		t.Fatalf("PUT without CSRF header: %d", code)
	}
	if code := e.do("admin", "PUT", "/api/audio/ptt", map[string]any{}, nil); code != 400 {
		t.Fatalf("PUT without enabled: %d", code)
	}
}

// Every open page follows the switch: a change is sent as a settings event,
// and GET /api/settings has it.
func TestPTTSwitchReachesOpenPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	page := e.stream("admin")
	if ev := page.first(); ev.name != "hello" || !strings.Contains(ev.data, `"webPtt":false`) {
		t.Fatalf("hello without the switch: %s %s", ev.name, ev.data)
	}
	for _, on := range []bool{true, false} {
		e.setPTT(on)
		ev := page.wait(func(ev sseEvent) bool { return ev.name == "settings" })
		var got, now api.SettingsJSON
		if err := json.Unmarshal([]byte(ev.data), &got); err != nil || got.WebPTT != on {
			t.Fatalf("switch %v: event %s %v", on, ev.data, err)
		}
		if c := e.do("admin", "GET", "/api/settings", nil, &now); c != 200 || now.WebPTT != on {
			t.Fatalf("switch %v: GET settings %d %+v", on, c, now)
		}
	}
}

// Turned on, KEY, TX and UNKEY reach the node and its states come back as
// text; turned off mid-transmission, the talker is unkeyed at once.
func TestPTTOnRelaysAndOffUnkeys(t *testing.T) {
	e := newEnv(t, opts{})
	e.setPTT(true)
	var al struct {
		Entries []struct {
			Action string `json:"action"`
		} `json:"entries"`
	}
	if code := e.do("admin", "GET", "/api/audit?action=ptt.web", nil, &al); code != 200 || len(al.Entries) == 0 {
		t.Fatalf("audit: %d %+v", code, al)
	}
	if err := e.node.Engine.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	bm := e.fake(mode.BM)
	c := e.pttDial()
	pttSend(t, c, []byte{node.AudioKey, 0})
	if st := pttState(t, c, node.WebTX); st.Talker != "N0CALL" || st.Left == 0 {
		t.Fatalf("state %+v", st)
	}
	e.webTalker(true)
	for i := 0; i < 10; i++ {
		pttSend(t, c, pttFrame())
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(bm.Sent()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(bm.Sent()) == 0 {
		t.Fatal("the browser's audio did not reach the mode")
	}
	pttSend(t, c, []byte{node.AudioUnkey, 0})
	pttState(t, c, node.WebIdle)
	e.webTalker(false)

	// Off while keyed: unkeyed at once.
	pttSend(t, c, []byte{node.AudioKey, 0})
	pttState(t, c, node.WebTX)
	e.setPTT(false)
	if st := pttState(t, c, node.WebEnded); st.Why != "disabled" {
		t.Fatalf("state %+v", st)
	}
	e.webTalker(false)
	pttSend(t, c, []byte{node.AudioKey, 0})
	if st := pttState(t, c, node.WebDenied); st.Why != "disabled" {
		t.Fatalf("state %+v", st)
	}
}

// A KEY with the flag "level set by hand" reaches the node with it: the
// node's AGC, on here, leaves the audio alone. Without it the audio is leveled.
func TestPTTNoLevelFlag(t *testing.T) {
	e := newEnv(t, opts{})
	e.setPTT(true)
	var st map[string]any
	if code := e.do("admin", "GET", "/api/station", nil, &st); code != 200 {
		t.Fatalf("station: %d", code)
	}
	adv, _ := st["advanced"].(map[string]any)
	if adv == nil {
		adv = map[string]any{}
	}
	adv["radioAgc"] = true
	st["advanced"] = adv
	if code := e.do("admin", "PUT", "/api/station", st, nil); code != 200 {
		t.Fatalf("save station: %d", code)
	}
	if err := e.node.Engine.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	bm := e.fake(mode.BM)
	in := pttFrame()
	for i := 3; i < len(in); i += 2 {
		in[i] = 0x01 // quiet, but speech to the AGC
	}
	want, err := node.DecodeAudioFrame(in[2:])
	if err != nil {
		t.Fatal(err)
	}
	c := e.pttDial()
	for _, tc := range []struct {
		key    []byte
		asItIs bool
	}{{[]byte{node.AudioKey, 0, node.KeyNoLevel}, true}, {[]byte{node.AudioKey, 0}, false}} {
		before := len(bm.Sent())
		pttSend(t, c, tc.key)
		pttState(t, c, node.WebTX)
		for i := 0; i < 10; i++ {
			pttSend(t, c, in)
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(bm.Sent()) == before && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(bm.Sent()) == before {
			t.Fatalf("key % x: the audio did not reach the mode", tc.key)
		}
		if got := bm.Sent()[before]; (got == want) != tc.asItIs {
			t.Errorf("key % x: first sample %d, sent in as %d", tc.key, got[0], want[0])
		}
		pttSend(t, c, []byte{node.AudioUnkey, 0})
		pttState(t, c, node.WebIdle)
	}
}

// A message bigger than a TX frame closes the socket, which ends the
// transmission.
func TestPTTOversizeCloses(t *testing.T) {
	e := newEnv(t, opts{})
	e.setPTT(true)
	if err := e.node.Engine.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	c := e.pttDial()
	pttSend(t, c, []byte{node.AudioKey, 0})
	pttState(t, c, node.WebTX)
	e.webTalker(true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.Write(ctx, websocket.MessageBinary, make([]byte, 2+node.AudioWideLen+1))
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
				t.Fatalf("read: %v", err)
			}
			break
		}
	}
	e.webTalker(false)
}
