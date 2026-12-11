package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

// oldNode is the data directory of a 1.4.x node: nodespot.db at schema n (12 or 13) with QSOs in its qsos table, no qso.db.
func oldNode(t *testing.T, n int, rows string) string {
	t.Helper()
	dir := t.TempDir()
	s := openAt(t, filepath.Join(dir, "nodespot.db"), n)
	if _, err := s.db.Exec(rows); err != nil {
		t.Fatal(err)
	}
	s.Close()
	return dir
}

func hasTable(t *testing.T, s *Store, name string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func listQ(t *testing.T, s *Store) []qsolog.QSO {
	t.Helper()
	l, _, err := s.ListQSOs(qsolog.Filter{}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestFreshInstallHasQSODB(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(dir, "qso.db")); err != nil {
		t.Fatal(err)
	}
	if hasTable(t, s, "qsos") {
		t.Error("nodespot.db keeps a qsos table")
	}
	if _, err := s.AddQSO(mkQSO("K1ABC", 0, true), false); err != nil {
		t.Fatal(err)
	}
}

// 1.4.7 (schema 12, no grid column): the QSOs move with ids and times, exported marks included; the table is dropped.
func TestMoveLegacyQSOs(t *testing.T) {
	dir := oldNode(t, 12, `INSERT INTO qsos(id,call,time_on,time_off,mode,tg,my_grid,created_at,updated_at,exported_at) VALUES
		(7,'K1ABC',1000000,1000090,'bm','91','AA00aa',5000,6000,7000),
		(9,'N0DEMO',2000000,NULL,'ysf','',  '',5000,5000,0)`)
	s, err := Open(filepath.Join(dir, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	if hasTable(t, s, "qsos") {
		t.Error("qsos table not dropped")
	}
	a, err := s.GetQSO(7)
	if err != nil || a.Call != "K1ABC" || a.TG != "91" || a.Grid != "" || a.UpdatedAt.UnixMilli() != 6000 || a.ExportedAt == nil || a.ExportedAt.UnixMilli() != 7000 || a.TimeOff == nil {
		t.Fatalf("%v %+v", err, a)
	}
	if b, err := s.GetQSO(9); err != nil || b.TimeOff != nil || b.ExportedAt != nil {
		t.Fatalf("%v %+v", err, b)
	}
	s.Close()
	s, err = Open(filepath.Join(dir, "nodespot.db")) // again: nothing to move
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n := len(listQ(t, s)); n != 2 {
		t.Fatalf("%d QSOs", n)
	}
}

// A crash between the copy and the drop: the next start finds the QSOs in qso.db already and adds none.
func TestMoveLegacyQSOsInterrupted(t *testing.T) {
	dir := oldNode(t, 13, `INSERT INTO qsos(id,call,time_on,time_off,mode,created_at,updated_at) VALUES
		(1,'K1ABC',1000000,1000090,'bm',5000,5000), (2,'K1ABC',1000500,1000590,'bm',5000,5000)`)
	main := filepath.Join(dir, "nodespot.db")
	s, err := OpenMain(main)
	if err != nil {
		t.Fatal(err)
	}
	if s.qdb, err = openQSODB(filepath.Join(dir, "qso.db")); err != nil {
		t.Fatal(err)
	}
	qs, _ := readQSOs(s.db)
	if r, err := s.mergeQSOs(qs, mergeOpts{keepTimes: true, keepIDs: true}); err != nil || r.Added != 2 { // the copy commits; the process dies before the drop
		t.Fatalf("%v %+v", err, r)
	}
	s.Close()
	s, err = Open(main)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if hasTable(t, s, "qsos") || len(listQ(t, s)) != 2 {
		t.Fatalf("%d QSOs", len(listQ(t, s)))
	}
}

// qso.db has QSOs already (a restored 1.4.7 backup): contacts it has are skipped, the others come with new ids.
func TestMoveLegacyQSOsIntoFilledLog(t *testing.T) {
	dir := oldNode(t, 13, `INSERT INTO qsos(id,call,time_on,time_off,mode,created_at,updated_at) VALUES
		(1,'K1ABC',1000020,1000090,'bm',5000,5000), (2,'N2OLD',2000000,2000090,'ysf',5000,5000), (3,'N3OPEN',3000000,NULL,'bm',5000,5000)`)
	q, err := openQSODB(filepath.Join(dir, "qso.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Exec(`INSERT INTO qsos(uid,call,time_on,time_off,mode,created_at,updated_at) VALUES
		(lower(hex(randomblob(16))),'K1ABC',1000030,1000100,'tgif',1,1), (lower(hex(randomblob(16))),'N9OPEN',9000000,NULL,'bm',1,1)`); err != nil { // same contact (DMR, same minute); a QSO in progress
		t.Fatal(err)
	}
	q.Close()
	s, err := Open(filepath.Join(dir, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := listQ(t, s)
	calls := map[string]bool{}
	for _, x := range l {
		calls[x.Call] = true
	}
	if len(l) != 3 || !calls["K1ABC"] || !calls["N2OLD"] || !calls["N9OPEN"] || calls["N3OPEN"] {
		t.Fatalf("%+v", l)
	}
}

func TestSnapshotAndMergeQSOFile(t *testing.T) {
	src := open(t)
	a, _ := src.AddQSO(mkQSO("K1ABC", 0, true), false)
	b, _ := src.AddQSO(mkQSO("N0DEMO", time.Hour, true), false)
	if _, err := src.AddQSO(mkQSO("N5OPEN", 2*time.Hour, false), false); err != nil {
		t.Fatal(err)
	}
	if _, err := src.ExportQSOs(qsolog.Filter{}, true); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "qso.db")
	if err := src.SnapshotQSO(snap); err != nil {
		t.Fatal(err)
	}
	if n, err := InspectQSO(snap); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	// This node: has K1ABC (same contact), a newer QSO, and a QSO in progress; the backup's other QSOs are added, its open one is not.
	dst := open(t)
	dst.AddQSO(mkQSO("K1ABC", 20*time.Second, true), false)
	dst.AddQSO(mkQSO("N7NEW", 5*time.Hour, true), false)
	dst.AddQSO(mkQSO("N8OPEN", 6*time.Hour, false), false)
	r, err := dst.MergeQSOFile(snap)
	if err != nil || r.Added != 1 || r.Duplicates != 1 || r.Skipped != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	r, err = dst.MergeQSOFile(snap) // again: nothing new
	if err != nil || r.Added != 0 || r.Duplicates != 2 {
		t.Fatalf("%v %+v", err, r)
	}
	calls := map[string]qsolog.QSO{}
	for _, x := range listQ(t, dst) {
		calls[x.Call] = x
	}
	if len(calls) != 4 || calls["N0DEMO"].ExportedAt == nil || calls["N7NEW"].ExportedAt != nil {
		t.Fatalf("%+v", calls)
	}
	_ = a
	_ = b
	// Without a QSO in progress here, the open one of the backup comes along.
	empty := open(t)
	if r, err := empty.MergeQSOFile(snap); err != nil || r.Added != 3 {
		t.Fatalf("%v %+v", err, r)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "bad.db")
	os.WriteFile(bad, []byte("not a database at all, not at all, no"), 0o600)
	if _, err := InspectQSO(bad); err == nil {
		t.Error("garbage accepted")
	}
}
