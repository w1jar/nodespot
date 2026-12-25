package favfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWriteRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	if _, err := Read(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	want := []Favorite{{Mode: "bm", Target: "310997", Label: "Test net"}, {Mode: "ysf", Target: "00007"}}
	for _, l := range [][]Favorite{nil, want} {
		if err := Write(p, l); err != nil {
			t.Fatal(err)
		}
		got, err := Read(p)
		if err != nil || !slices.Equal(got, l) {
			t.Fatalf("got %v, %v, want %v", got, err, l)
		}
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if l, _ := os.ReadDir(filepath.Dir(p)); len(l) != 1 {
		t.Fatalf("files left behind: %v", l)
	}
	if err := os.WriteFile(p, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(p); err == nil {
		t.Fatal("a damaged file was read")
	}
}

func TestNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	n, now := NewNames(p), time.Unix(1000, 0)
	n.now = func() time.Time { return now }
	if got := n.Name("m17", "M17-XXX C"); got != "" {
		t.Fatalf("no file: %q", got)
	}
	l := []Favorite{{Mode: "m17", Target: "M17-XXX C", Label: "Club"}, {Mode: "ysf", Target: "00007", Label: "Link"},
		{Mode: "bm", Target: "91", Label: "91"}, {Mode: "bm", Target: "93", Label: "First"}, {Mode: "bm", Target: "93", Label: "Second"}}
	if err := Write(p, l); err != nil {
		t.Fatal(err)
	}
	if got := n.Name("m17", "M17-XXX C"); got != "" {
		t.Fatalf("the file was looked at again at once: %q", got)
	}
	now = now.Add(namesCheck)
	for _, c := range []struct{ mode, target, want string }{
		{"m17", "M17-XXX C", "Club"}, {"m17", " m17-xxx  c", "Club"}, {"m17", "M17-XXX D", ""}, {"ysf", "7", "Link"},
		{"ysf", "00007", "Link"}, {"p25", "7", ""}, {"bm", "91", ""}, {"bm", "93", "First"}, {"bm", "", ""},
	} {
		if got := n.Name(c.mode, c.target); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.mode, c.target, got, c.want)
		}
	}
	l[0].Label = "New name"
	if err := Write(p, l); err != nil {
		t.Fatal(err)
	}
	now = now.Add(namesCheck)
	if got := n.Name("m17", "M17-XXX C"); got != "New name" {
		t.Errorf("after a rename: %q", got)
	}
	if err := os.WriteFile(p, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(namesCheck)
	if got := n.Name("m17", "M17-XXX C"); got != "" {
		t.Errorf("a damaged file: %q", got)
	}
}
