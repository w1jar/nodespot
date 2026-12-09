package backupsvc

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/backup"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/store"
)

func newSvc(t *testing.T) (*Service, *store.Store, string) {
	t.Helper()
	ops, err := helper.NewDemoOps(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	st, err := store.Open(filepath.Join(data, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.CreateUser("alice", "hash"); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Helper: helper.LocalBackup{Ops: ops}, Store: st, DataDir: data, Version: "1.0.0",
		Logger: log.New(io.Discard, "", 0), Hostname: func() string { return "node-a" }, Timezone: func() string { return "UTC" }})
	return s, st, data
}

func TestStagedRestoreAndSwap(t *testing.T) {
	s, st, data := newSvc(t)
	on := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)
	mk := func(call string, d time.Duration) qsolog.QSO {
		off := on.Add(d + time.Minute)
		return qsolog.QSO{Call: call, TimeOn: on.Add(d), TimeOff: &off, Mode: "bm", Band: "70cm"}
	}
	before, _ := st.AddQSO(mk("K1ABC", 0), false)
	if _, err := st.AddQSO(mk("N0DEMO", time.Hour), false); err != nil {
		t.Fatal(err)
	}
	c, err := s.Create(context.Background(), helper.BackupRequest{Secrets: true}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	m, err := backup.Read(c.File, nil) // the archive carries the QSO log
	if err != nil || !m.Parts.QSO || m.Find(backup.PathQSODB) == nil {
		t.Fatalf("manifest %+v %v", m, err)
	}
	c.File.Seek(0, io.SeekStart)
	up, err := s.Upload(context.Background(), c.File)
	if err != nil {
		t.Fatal(err)
	}
	pv := up.Preview
	if pv.Backup.Hostname != "node-a" || len(pv.Users) != 1 || !pv.Parts.Node || !pv.Parts.Secrets || !pv.Parts.SA818 ||
		pv.Radio == nil || len(pv.Modes) == 0 || len(pv.MissingSecrets) != 0 {
		t.Fatalf("preview %+v", pv)
	}
	if _, err := s.Apply(context.Background(), "nope", "alice"); err != ErrNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	res, err := s.Apply(context.Background(), up.ID, "alice")
	if err != nil || !res.OK || !res.Restarting {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if _, err := os.Stat(StagedPath(data)); err != nil {
		t.Fatalf("not staged: %v", err)
	}
	if _, err := os.Stat(QSOStagedPath(data)); err != nil {
		t.Fatalf("QSO log not staged: %v", err)
	}
	r, ok := s.LastResult()
	if !ok || !r.Health.Pending {
		t.Fatalf("result %+v %v", r, ok)
	}
	// After the backup: a QSO is logged, another is deleted.
	if _, err := st.AddQSO(mk("N7NEW", 5*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteQSO(before.ID); err != nil {
		t.Fatal(err)
	}

	// the next start swaps the staged database in
	st.Close()
	swapped, err := ApplyStaged(data)
	if err != nil || !swapped {
		t.Fatalf("ApplyStaged: %v %v", swapped, err)
	}
	for _, p := range []string{"nodespot.db", "nodespot.db.pre-restore"} {
		if _, err := os.Stat(filepath.Join(data, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := os.Stat(StagedPath(data)); err == nil {
		t.Error("staged file remains")
	}
	st2, err := store.Open(filepath.Join(data, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	res2, merged, err := MergeStagedQSOs(st2, data)
	if err != nil || !merged || res2.Added != 1 || res2.Duplicates != 1 {
		t.Fatalf("merge: %+v %v %v", res2, merged, err)
	}
	if _, err := os.Stat(QSOStagedPath(data)); err == nil {
		t.Error("staged QSO log remains")
	}
	got, _, _ := st2.ListQSOs(qsolog.Filter{}, 0, 0)
	calls := map[string]bool{}
	for _, q := range got {
		calls[q.Call] = true
	}
	if len(got) != 3 || !calls["K1ABC"] || !calls["N0DEMO"] || !calls["N7NEW"] { // the deleted one is back, the new one stays
		t.Fatalf("QSOs after the merge: %+v", got)
	}
	if _, merged, _ := MergeStagedQSOs(st2, data); merged {
		t.Error("merged twice")
	}
	aud, _ := st2.ListAudit(10)
	found := false
	for _, a := range aud {
		found = found || a.Action == "backup.restore"
	}
	if !found {
		t.Errorf("restore audit entry missing: %v", aud)
	}

	// health check completes the pending result
	s2 := New(s.o)
	s2.RunHealth(context.Background(), func(context.Context) []Check {
		return []Check{{Name: "x", OK: true, Detail: "fine"}}
	})
	r, _ = s2.LastResult()
	if r.Health.Pending || !r.Health.OK || len(r.Health.Checks) != 1 {
		t.Fatalf("health %+v", r.Health)
	}
	_ = time.Second
}

func TestApplyStagedRejectsJunk(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "nodespot.db")
	os.WriteFile(live, []byte("live"), 0o600)
	os.WriteFile(StagedPath(dir), []byte("junk junk junk junk junk junk junk junk junk junk"), 0o600)
	swapped, err := ApplyStaged(dir)
	if swapped || err == nil {
		t.Fatalf("junk staged db was accepted: %v %v", swapped, err)
	}
	if b, _ := os.ReadFile(live); string(b) != "live" {
		t.Error("live database touched")
	}
	if swapped, err := ApplyStaged(t.TempDir()); swapped || err != nil {
		t.Errorf("nothing staged: %v %v", swapped, err)
	}
}

// An old backup has no QSO log part: it restores, and nothing is staged for the merge.
func TestRestoreWithoutQSOPart(t *testing.T) {
	_, _, data := newSvc(t)
	if _, merged, err := MergeStagedQSOs(nil, data); merged || err != nil {
		t.Fatalf("%v %v", merged, err)
	}
	m := &backup.Manifest{Format: backup.FormatVersion, Parts: backup.Parts{}, Files: []backup.Entry{{Path: backup.PathNodespotDB, Type: backup.TypeFile,
		SHA256: strings.Repeat("a", 64), Owner: "nodespot", Group: "nodespot", Mode: "0600"}}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Parts.QSO = true // a manifest that claims a QSO log it does not carry is wrong
	if err := m.Validate(); err == nil {
		t.Fatal("accepted")
	}
}
