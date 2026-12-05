package node

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func logTo(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// The recordings folder of the removed level review is deleted, with one
// Info line saying what was freed; the rest of the state directory stays.
func TestCleanOldRecordings(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Join(state, oldRecordingsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, n := range map[string]int{"20261201T100000-ab12.ambe": 700, "20261201T100000-ab12.json": 300} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(state, "keep.json")
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	cleanOldRecordings(state, logTo(&buf))
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the recordings folder is still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another file in the state directory was touched: %v", err)
	}
	log := buf.String()
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "level=INFO") || !strings.Contains(log, "files=2") || !strings.Contains(log, "freedBytes=1000") {
		t.Errorf("log %q, want one Info line with 2 files and 1000 bytes", log)
	}
}

// Nothing to delete is not an error and logs nothing, also with no state
// directory and when the name is a plain file.
func TestCleanOldRecordingsNothing(t *testing.T) {
	var buf bytes.Buffer
	cleanOldRecordings("", logTo(&buf))
	cleanOldRecordings(filepath.Join(t.TempDir(), "missing"), logTo(&buf))
	state := t.TempDir()
	cleanOldRecordings(state, logTo(&buf))
	file := filepath.Join(state, oldRecordingsDir)
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanOldRecordings(state, logTo(&buf))
	if _, err := os.Stat(file); err != nil {
		t.Errorf("a file of that name was removed: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("log %q, want none", buf.String())
	}
}

// A node.json that still has the removed call recorder's keys loads; they
// are dropped at the next save, and other unknown keys are still refused.
func TestLegacyRecorderKeysLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	raw := `{"version":1,"station":{"radio":{"preset":"mmdvm","mmdvm":{"device":"/dev/serial0","baud":115200,
		"recordCalls":true,"recordMaxMb":500,"recordDays":30,"callGapMs":250}}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a config with the recorder's keys did not load: %v", err)
	}
	if m := c.Station.Radio.MMDVM; m == nil || m.CallGapMs == nil || *m.CallGapMs != 250 || m.Device != "/dev/serial0" {
		t.Fatalf("mmdvm %+v", m)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "record") {
		t.Errorf("the saved config still has the recorder's keys:\n%s", b)
	}
	bad := strings.Replace(raw, `"recordDays":30`, `"nonsense":1`, 1)
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "nonsense") {
		t.Errorf("an unknown key in mmdvm: err = %v, want it refused", err)
	}
}
