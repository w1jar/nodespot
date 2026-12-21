package nodelist

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// waitFor looks up node, waits for the background search it may start and
// returns the lookup after it.
func waitFor(t *testing.T, r *Reader, node string) (Info, bool) {
	t.Helper()
	r.Lookup(node)
	for i := 0; i < 200; i++ {
		r.mu.Lock()
		busy := r.pending[node]
		r.mu.Unlock()
		if !busy {
			return r.Lookup(node)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the reader did not answer")
	return Info{}, false
}

func TestReaderFindsNodes(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	list := "; comment\n2000|N0CALL|Example Hub|Springfield, IL\n20001|N1CALL Pat|Repeater|Shelbyville\n2000|N2CALL|Example Hub 2|Springfield, IL\n"
	if err := os.WriteFile(p, []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewReader(p)
	if _, ok := r.Lookup("2000"); ok {
		t.Fatal("the first lookup must not wait for the file")
	}
	// A later line of the same node wins; a longer node with the same start is another node.
	if in, ok := waitFor(t, r, "2000"); !ok || in.Callsign != "N2CALL" || in.Description != "Example Hub 2" || in.Location != "Springfield, IL" {
		t.Fatalf("2000: %+v %v", in, ok)
	}
	if in, ok := waitFor(t, r, "20001"); !ok || in.Callsign != "N1CALL Pat" {
		t.Fatalf("20001: %+v %v", in, ok)
	}
	if _, ok := waitFor(t, r, "29999"); ok {
		t.Fatal("an unknown node was found")
	}
	if _, ok := r.Lookup("abc"); ok {
		t.Fatal("not a node number")
	}
}

func TestReaderPicksUpANewList(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte("2000|N0CALL|Hub|Here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	r := NewReader(p)
	r.now = func() time.Time { return now }
	if in, ok := waitFor(t, r, "2000"); !ok || in.Callsign != "N0CALL" {
		t.Fatalf("%+v %v", in, ok)
	}
	if err := os.WriteFile(p, []byte("2000|N9CALL|New hub|There\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(p, now.Add(time.Hour), now.Add(time.Hour))
	if in, _ := r.Lookup("2000"); in.Callsign != "N0CALL" {
		t.Fatalf("rechecked before a minute: %+v", in)
	}
	now = now.Add(readerRecheck)
	if in, ok := waitFor(t, r, "2000"); !ok || in.Callsign != "N9CALL" {
		t.Fatalf("new list: %+v %v", in, ok)
	}
	// A removed list: nothing is known.
	_ = os.Remove(p)
	now = now.Add(readerRecheck)
	if _, ok := r.Lookup("2000"); ok {
		t.Fatal("found after the list was removed")
	}
}

func TestReaderWithoutAFile(t *testing.T) {
	r := NewReader(filepath.Join(t.TempDir(), FileName))
	if _, ok := r.Lookup("2000"); ok {
		t.Fatal("found without a file")
	}
}
