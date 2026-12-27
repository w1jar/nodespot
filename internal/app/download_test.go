package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/w1jar/ambe-server/internal/softchip"
)

// pack makes a Debian package with content as the program.
func pack(t *testing.T, kind string, content []byte) []byte {
	var data bytes.Buffer
	var z io.WriteCloser
	var err error
	if kind == ".gz" {
		z = gzip.NewWriter(&data)
	} else if z, err = xz.NewWriter(&data); err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(z)
	for _, f := range []struct {
		name string
		b    []byte
	}{{"./opt/md380-emu/qemu-arm-static", []byte("no")}, {"./opt/md380-emu/md380-emu", content}} {
		if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.b))}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(f.b)
	}
	w.Close()
	z.Close()
	out := bytes.NewBufferString("!<arch>\n")
	for _, m := range []struct {
		name string
		b    []byte
	}{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", []byte("odd")}, {"data.tar" + kind, data.Bytes()}} {
		fmt.Fprintf(out, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, 0, 0, 0, "100644", len(m.b))
		out.Write(m.b)
		if len(m.b)%2 != 0 {
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

func TestUnpack(t *testing.T) {
	var want []byte // which cannot be made smaller
	for i := range 250 {
		sum := sha256.Sum256([]byte{byte(i)})
		want = append(want, sum[:]...)
	}
	for _, kind := range []string{".gz", ".xz"} {
		deb := pack(t, kind, want)
		if got, err := unpack(deb); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d bytes, %v", kind, len(got), err)
		}
		for _, n := range []int{0, 7, 30, 100, len(deb) - 4000} {
			if _, err := unpack(deb[:n]); err == nil {
				t.Errorf("%s: %d bytes of it were enough", kind, n)
			}
		}
	}
}

// repo is DVSwitch's repository with deb in it.
func repo(t *testing.T, deb []byte, sum string) string {
	mux := http.NewServeMux()
	mux.HandleFunc("/"+index, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "Package: other\nFilename: pool/other.deb\nSHA256: 00\n\nPackage: md380-emu\nVersion: 1\nFilename: pool/md380-emu_1.deb\nSHA256: %s\n", sum)
	})
	mux.HandleFunc("/pool/md380-emu_1.deb", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(deb) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL + "/"
}

func finish(t *testing.T, d *Download) Progress {
	if err := d.Install(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if p := d.Progress(); p.State != "running" {
			return p
		}
	}
	t.Fatal("the installation goes on and on")
	return Progress{}
}

func TestInstallRefuses(t *testing.T) {
	deb := pack(t, ".xz", []byte("something else"))
	sum := fmt.Sprintf("%x", sha256.Sum256(deb))
	for want, from := range map[string]string{
		"damaged":            repo(t, deb, strings.Repeat("0", 64)),
		"404":                repo(t, deb, sum) + "nowhere/",
		"not the md380-emu":  repo(t, deb, sum),
		"not a Debian packa": repo(t, []byte("x"), fmt.Sprintf("%x", sha256.Sum256([]byte("x")))),
	} {
		d := NewDownload(filepath.Join(t.TempDir(), "emu"))
		d.from = from
		if p := finish(t, d); p.State != "failed" || !strings.Contains(p.Output, want) {
			t.Errorf("%s: %+v", want, p)
		}
		if left, _ := os.ReadDir(d.dir); d.Installed() || len(left) != 0 {
			t.Errorf("%s: left %v", want, left)
		}
	}
}

// TestInstall needs the real md380-emu in MD380_DIR. With MD380_DOWNLOAD set
// it gets it from DVSwitch instead.
func TestInstall(t *testing.T) {
	d := NewDownload(filepath.Join(t.TempDir(), "emu"))
	if os.Getenv("MD380_DOWNLOAD") == "" {
		b, err := os.ReadFile(filepath.Join(os.Getenv("MD380_DIR"), program))
		if err != nil {
			t.Skip("md380-emu is not here")
		}
		deb := pack(t, ".xz", b)
		d.from = repo(t, deb, fmt.Sprintf("%x", sha256.Sum256(deb)))
	}
	if _, err := d.Open(); err == nil || d.Installed() {
		t.Fatal("it is there already")
	}
	if p := finish(t, d); p.State != "done" || !d.Installed() {
		t.Fatalf("%+v", p)
	}
	v, err := d.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	start := time.Now()
	for range 50 {
		f, err := v.Encode(&softchip.PCM{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.Decode(f); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("a frame both ways: %v", time.Since(start)/50)
	// Another file in its place is noticed.
	if err := os.WriteFile(d.file(), []byte("something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(); err == nil || d.Installed() {
		t.Error("took something else for it")
	}
}

func TestLogFile(t *testing.T) {
	dir := t.TempDir()
	l := &LogFile{Path: filepath.Join(dir, "log"), Old: filepath.Join(dir, "old"), Max: 100}
	w := Stamped(l)
	for i := range 10 {
		if _, err := fmt.Fprintf(w, "line %d\n", i); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	fmt.Fprintf(w, "line 10\n") // after a restart
	l.Close()
	b, _ := os.ReadFile(l.Path)
	old, _ := os.ReadFile(l.Old)
	if len(old) == 0 || len(old) > 100 || len(b) > 100 || !strings.HasSuffix(string(b), "line 10\n") || !strings.HasSuffix(string(old), "line 8\n") {
		t.Errorf("%q\n%q", old, b)
	}
}
