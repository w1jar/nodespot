package favfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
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
