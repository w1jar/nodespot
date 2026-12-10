package api_test

import (
	"io"
	"log"
	"net/http"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/tlscert"
)

func TestHTTPSEndpoint(t *testing.T) {
	t.Parallel()
	l := &tlscert.Listener{
		Addr: "127.0.0.1:0", Handler: http.NotFoundHandler(), Logger: log.New(io.Discard, "", 0),
		Source: &tlscert.SelfSigned{Dir: t.TempDir()},
	}
	t.Cleanup(l.Close)
	e := newEnv(t, opts{https: l})

	if code := e.do("", "GET", "/api/system/https", nil, nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	var st struct {
		Enabled, Running bool
		URL              string
		Cert             *tlscert.Info
	}
	if code := e.do("admin", "GET", "/api/system/https", nil, &st); code != 200 || st.Running || st.URL != "" || st.Cert != nil {
		t.Fatalf("before: %d %+v", code, st)
	}
	if code := e.do("admin", "PUT", "/api/system/https", map[string]any{}, nil); code != 400 {
		t.Fatalf("missing enabled: %d", code)
	}
	if code := e.do("admin", "PUT", "/api/system/https", map[string]any{"enabled": true}, &st); code != 200 || !st.Enabled || !st.Running {
		t.Fatalf("on: %d %+v", code, st)
	}
	if st.Cert == nil || st.Cert.SHA256 == "" || !strings.HasPrefix(st.URL, "https://") {
		t.Fatalf("cert or url missing: %+v", st)
	}
	if code := e.do("admin", "PUT", "/api/system/https", map[string]any{"enabled": false}, &st); code != 200 || st.Running {
		t.Fatalf("off: %d %+v", code, st)
	}
}

func TestHTTPSUnavailable(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	if code := e.do("admin", "GET", "/api/system/https", nil, nil); code != 503 {
		t.Fatalf("got %d", code)
	}
}
