package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A listener that stops answering is let go; one that answers is kept.
func TestKeepListener(t *testing.T) {
	const every = 100 * time.Millisecond
	for _, answers := range []bool{true, false} {
		ended := make(chan struct{})
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer ws.CloseNow()
			go func() { _, _, _ = ws.Read(r.Context()) }()
			keepListener(r.Context(), ws, every)
			close(ended)
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if answers {
			go func() { _, _, _ = c.Read(ctx) }() // reading answers the pings
			select {
			case <-ended:
				t.Error("a listener that answers was dropped")
			case <-time.After(8 * every):
			}
		} else {
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Error("a listener that does not answer was kept")
			}
		}
		cancel()
		_ = c.CloseNow()
		ts.Close()
	}
}
