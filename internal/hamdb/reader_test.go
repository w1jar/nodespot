package hamdb

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// readerOf returns a Reader of the rig's cache file on the rig's clock, with
// the file already read.
func readerOf(t *testing.T, r *rig) *Reader {
	t.Helper()
	rd := NewReader(filepath.Join(r.dir, FileName))
	rd.now = r.clk.Now
	settle(t, rd)
	return rd
}

// settle makes rd look at its file now and waits for the reading to end.
func settle(t *testing.T, rd *Reader) {
	t.Helper()
	rd.mu.Lock()
	rd.checked = time.Time{}
	rd.mu.Unlock()
	rd.Lookup("N0CALL") // starts the reading
	for i := 0; i < 200; i++ {
		rd.mu.Lock()
		busy := rd.loading
		rd.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the reader did not finish reading")
}

func TestReaderReadsTheManagersCache(t *testing.T) {
	r := newRig(t, true)
	rd := NewReader(filepath.Join(r.dir, FileName))
	rd.now = r.clk.Now
	if _, ok := rd.Lookup("N0CALL"); ok {
		t.Fatal("no file yet, yet found")
	}
	r.m.Lookup("N0CALL")
	r.m.Lookup("N9NONE") // not known to hamdb.org
	r.step()
	r.clk.Add(MinInterval)
	r.step()
	// The node runs as another user: the file is readable by everyone.
	fi, err := os.Stat(filepath.Join(r.dir, FileName))
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("cache file %v %v", fi, err)
	}
	settle(t, rd)
	in, ok := rd.Lookup("n0call")
	if !ok || in.Name != "Pat Example" || in.First != "Pat" || in.Place() != "Springfield, XX" {
		t.Fatalf("got %+v %v", in, ok)
	}
	if _, ok := rd.Lookup("N9NONE"); ok {
		t.Error("a not-found answer was found")
	}
	if _, ok := rd.Lookup("bad call!"); ok {
		t.Error("an invalid callsign was found")
	}
	// An answer past its time is not shown.
	r.clk.Add(FoundTTL)
	if _, ok := rd.Lookup("N0CALL"); ok {
		t.Error("an expired answer was found")
	}
}

func TestReaderFollowsTheSwitch(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N0CALL")
	r.step()
	rd := readerOf(t, r)
	if _, ok := rd.Lookup("N0CALL"); !ok {
		t.Fatal("not found while on")
	}
	if err := r.m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	// The rewrite may keep the size and the second of the old file.
	rd.mu.Lock()
	rd.mod = time.Time{}
	rd.mu.Unlock()
	settle(t, rd)
	if _, ok := rd.Lookup("N0CALL"); ok {
		t.Fatal("found while the switch is off")
	}
	// A manager started with the switch off marks a file written while on.
	if err := r.m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	r.set[SettingKey] = "false"
	r.make("http://192.0.2.1:1")
	rd.mu.Lock()
	rd.mod = time.Time{}
	rd.mu.Unlock()
	settle(t, rd)
	if _, ok := rd.Lookup("N0CALL"); ok {
		t.Fatal("found after a start with the switch off")
	}
}

func TestReaderForgetsARemovedFile(t *testing.T) {
	r := newRig(t, true)
	r.m.Lookup("N0CALL")
	r.step()
	rd := readerOf(t, r)
	if err := os.Remove(filepath.Join(r.dir, FileName)); err != nil {
		t.Fatal(err)
	}
	settle(t, rd)
	if _, ok := rd.Lookup("N0CALL"); ok {
		t.Fatal("found after the file was removed")
	}
}
