package node

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	_ "github.com/w1jar/nodespot/internal/native/mode/all"
)

// A saved Beacon hotspot key is scrubbed from log lines by its exact value, whatever it looks like (this one
// does not start with QB1-), in the message, in text attributes, in errors and in groups.
func TestLogScrubsSavedSecretsByValue(t *testing.T) {
	const key = "zz-9f3k-not-a-beacon-prefix"
	e := &Engine{}
	e.noteSecrets(&Config{Modes: map[string]mode.Settings{
		mode.Beacon: {Values: map[string]string{"dmr_id": "3100001", "password": key}},
	}})
	var buf bytes.Buffer
	log := slog.New(secretLog{next: slog.NewTextHandler(&buf, nil), secrets: &e.secrets})
	log.Info("login with "+key+" failed", "opts", "PASS="+key, "err", errString("bad "+key),
		slog.Group("g", slog.String("k", key)))
	log.With("w", key).Warn("again")
	if strings.Contains(buf.String(), key) {
		t.Fatalf("a log line holds the key:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "<redacted>") {
		t.Fatalf("scrubbed too much or nothing:\n%s", buf.String())
	}
	if got := e.scrub("event " + key); strings.Contains(got, key) {
		t.Fatalf("event text %q", got)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
