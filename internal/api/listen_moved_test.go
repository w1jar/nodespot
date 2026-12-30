package api_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/w1jar/nodespot/internal/api"
)

// The package's mark of an upgrade from a version with Listen on the tiles
// shows in the settings until it is dismissed, for every browser.
func TestListenMoved(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), ".listen-moved")
	e := newEnv(t, opts{noNode: true, listenMoved: f})
	var s api.SettingsJSON
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || s.ListenMoved {
		t.Fatalf("without the mark: %d %+v", c, s)
	}
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if c := e.do("admin", "GET", "/api/settings", nil, &s); c != 200 || !s.ListenMoved {
		t.Fatalf("with the mark: %d %+v", c, s)
	}
	expectErr(t, e, "", "POST", "/api/settings/listen-moved/dismiss", nil, 401, "unauthorized")
	for range 2 { // the second time there is nothing left to remove
		if c := e.do("admin", "POST", "/api/settings/listen-moved/dismiss", nil, &s); c != 200 || s.ListenMoved {
			t.Fatalf("dismiss: %d %+v", c, s)
		}
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatalf("the mark is still there: %v", err)
	}
}
