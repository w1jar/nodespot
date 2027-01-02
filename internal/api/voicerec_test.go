package api_test

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/node"
)

// The voice recorder: login, start and stop, the zip and delete.
func TestVoiceRecRoutes(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{state: t.TempDir()})
	expectErr(t, e, "", "POST", "/api/voice/record", nil, 401, "unauthorized")
	expectErr(t, e, "", "GET", "/api/voice/record", nil, 401, "unauthorized")
	expectErr(t, e, "", "POST", "/api/voice/record/stop", nil, 401, "unauthorized")
	expectErr(t, e, "", "DELETE", "/api/voice/record", nil, 401, "unauthorized")
	expectErr(t, e, "", "GET", "/api/voice/record/zip", nil, 401, "unauthorized")
	expectErr(t, e, "admin", "GET", "/api/voice/record/zip", nil, 404, "not_found")
	var st node.VoiceRec
	if c := e.do("admin", "POST", "/api/voice/record", nil, &st); c != 200 || !st.On {
		t.Fatalf("start: %d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/voice/record/stop", nil, &st); c != 200 || st.On {
		t.Fatalf("stop: %d %+v", c, st)
	}

	// A file longer than one read of the socket comes out whole.
	want := map[string][]byte{"a-ts1-decode.wav": bytes.Repeat([]byte("nodespot"), 150_000), "a-ts1-decode.txt": []byte("0 0 5a\n")}
	for n, b := range want {
		if err := os.WriteFile(filepath.Join(e.state, "voicerec", n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.session("admin")
	c, body, hd := e.raw("GET", "/api/voice/record/zip", nil, e.ck["admin"], nil)
	if c != 200 || hd.Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %v", c, hd)
	}
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 3 { // and the settings written at the start
		t.Fatalf("%d files in the zip", len(z.File))
	}
	for _, zf := range z.File {
		if strings.HasSuffix(zf.Name, "-settings.json") {
			continue
		}
		f, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil || !bytes.Equal(b, want[zf.Name]) {
			t.Fatalf("%s: %d bytes, %v", zf.Name, len(b), err)
		}
	}
	if c := e.do("admin", "DELETE", "/api/voice/record", nil, &st); c != 200 || st.Calls != 0 || len(st.Files) != 0 {
		t.Fatalf("delete: %d %+v", c, st)
	}
}
