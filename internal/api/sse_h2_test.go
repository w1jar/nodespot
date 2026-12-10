package api

import (
	"bufio"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/store"
)

// Over HTTP/2 a write deadline left armed resets the stream when it fires, so
// a quiet event stream must survive several write timeouts.
func TestEventsSurvivesWriteTimeoutOverHTTP2(t *testing.T) {
	old := sseWriteTimeout
	sseWriteTimeout = 200 * time.Millisecond
	t.Cleanup(func() { sseWriteTimeout = old })

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	as, err := auth.NewService(st, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser("admin", "x")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := as.StartSession(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Deps{Auth: as, Store: st, Version: "test", Logger: log.New(io.Discard, "", 0)})
	s.PingInterval = time.Hour
	s.SystemInterval = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go s.Run(ctx)
	ts := httptest.NewUnstartedServer(s.Handler())
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(func() { cancel(); s.Shutdown(); ts.Close() })

	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/events", nil)
	req.Header.Set("Cookie", auth.CookieName+"="+tok)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.ProtoMajor != 2 {
		t.Fatalf("status %d proto %s, want 200 over HTTP/2", resp.StatusCode, resp.Proto)
	}
	lines := make(chan string, 100)
	errc := make(chan error, 1)
	go func() {
		br := bufio.NewReader(resp.Body)
		for {
			l, err := br.ReadString('\n')
			if err != nil {
				errc <- err
				return
			}
			lines <- strings.TrimRight(l, "\r\n")
		}
	}()
	wait := func(want string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case l := <-lines:
				if l == want {
					return
				}
			case err := <-errc:
				t.Fatalf("stream ended before %q: %v", want, err)
			case <-timeout:
				t.Fatalf("timed out waiting for %q", want)
			}
		}
	}
	wait("event: node")
	time.Sleep(3 * sseWriteTimeout)
	s.hub.broadcast(sseMsg{all: frame("x", map[string]any{"a": 1})})
	wait("event: x")
}
