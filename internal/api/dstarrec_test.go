package api_test

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/w1jar/nodespot/internal/native/node"
)

// The D-Star test recorder: login, start and stop, the zip and delete.
func TestDStarRecRoutes(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{state: t.TempDir()})
	expectErr(t, e, "", "POST", "/api/dstar/record", nil, 401, "unauthorized")
	expectErr(t, e, "", "GET", "/api/dstar/record/zip", nil, 401, "unauthorized")
	expectErr(t, e, "admin", "GET", "/api/dstar/record/zip", nil, 404, "not_found")
	var st node.DStarRec
	if c := e.do("admin", "POST", "/api/dstar/record", nil, &st); c != 200 || !st.On {
		t.Fatalf("start: %d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/dstar/record/stop", nil, &st); c != 200 || st.On {
		t.Fatalf("stop: %d %+v", c, st)
	}

	// A file longer than one read of the socket comes out whole.
	want := map[string][]byte{"a-N0ABC-REF050C.wav": bytes.Repeat([]byte("nodespot"), 150_000), "a-N0ABC-REF050C.txt": []byte("0 0 5a\n")}
	for n, b := range want {
		if err := os.WriteFile(filepath.Join(e.state, "dstarrec", n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.session("admin")
	c, body, hd := e.raw("GET", "/api/dstar/record/zip", nil, e.ck["admin"], nil)
	if c != 200 || hd.Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %v", c, hd)
	}
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 2 {
		t.Fatalf("%d files in the zip", len(z.File))
	}
	for _, zf := range z.File {
		f, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil || !bytes.Equal(b, want[zf.Name]) {
			t.Fatalf("%s: %d bytes, %v", zf.Name, len(b), err)
		}
	}
	if c := e.do("admin", "DELETE", "/api/dstar/record", nil, &st); c != 200 || st.Calls != 0 || len(st.Files) != 0 {
		t.Fatalf("delete: %d %+v", c, st)
	}
}
