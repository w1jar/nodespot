package store

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

// schema1QSODB writes a qso.db of schema 1 (before uid and seq) with three finished QSOs and returns its path.
func schema1QSODB(t *testing.T, path string) {
	t.Helper()
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`CREATE TABLE schema_version (version INTEGER NOT NULL)`, qsoMigrations[0], `INSERT INTO schema_version(version) VALUES (1)`,
		`INSERT INTO qsos(call,time_on,time_off,mode,created_at,updated_at,exported_at) VALUES
		('K1ABC',1000000,1000090,'bm',5000,6000,7000), ('N0DEMO',2000000,2000090,'ysf',5000,5000,0), ('N5OPEN',3000000,NULL,'bm',5000,5000,0)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQSODBMigration2(t *testing.T) {
	dir := t.TempDir()
	schema1QSODB(t, filepath.Join(dir, "qso.db"))
	s, err := Open(filepath.Join(dir, "nodespot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := listQ(t, s)
	uids := map[string]bool{}
	for _, x := range l {
		if !qsolog.ValidUID(x.UID) {
			t.Errorf("uid %q", x.UID)
		}
		uids[x.UID] = true
	}
	if len(l) != 3 || len(uids) != 3 {
		t.Fatalf("%d QSOs, %d uids", len(l), len(uids))
	}
	if seq, err := s.QSOSeq(); err != nil || seq != 3 {
		t.Errorf("seq %d %v", seq, err)
	}
	if e, err := s.SyncEpoch(); err != nil || len(e) != 32 {
		t.Errorf("epoch %q %v", e, err)
	}
	// the open QSO is not synced
	if p, err := s.SyncChanges(0, 0); err != nil || len(p.QSOs) != 2 || p.More || p.Next != 2 && p.Next != 3 {
		t.Errorf("%v %+v", err, p)
	}
}

// A backup made before the migration (schema 1) and one made after both inspect and merge; uids of the newer one are kept.
func TestMergeQSOFileSchemas(t *testing.T) {
	old := filepath.Join(t.TempDir(), "old.db")
	schema1QSODB(t, old)
	if n, err := InspectQSO(old); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	dst := open(t)
	if r, err := dst.MergeQSOFile(old); err != nil || r.Added != 3 {
		t.Fatalf("%v %+v", err, r)
	}
	for _, x := range listQ(t, dst) {
		if !qsolog.ValidUID(x.UID) {
			t.Errorf("uid %q", x.UID)
		}
	}
}

func TestBackupMergeKeepsUIDs(t *testing.T) {
	src := open(t)
	a, _ := src.AddQSO(mkQSO("K1ABC", 0, true), false)
	b, _ := src.AddQSO(mkQSO("N0DEMO", time.Hour, true), false)
	snap := filepath.Join(t.TempDir(), "qso.db")
	if err := src.SnapshotQSO(snap); err != nil {
		t.Fatal(err)
	}
	dst := open(t)
	if r, err := dst.MergeQSOFile(snap); err != nil || r.Added != 2 {
		t.Fatalf("%v %+v", err, r)
	}
	got := map[string]bool{}
	for _, x := range listQ(t, dst) {
		got[x.UID] = true
	}
	if !got[a.UID] || !got[b.UID] {
		t.Errorf("uids not kept: %v", got)
	}
	// deleted here: a restore brings it back, with a new uid (so a synced node takes it too)
	x := listQ(t, dst)[0]
	if err := dst.DeleteQSO(x.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := dst.MergeQSOFile(snap); err != nil || r.Added != 1 || r.Duplicates != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	back := listQ(t, dst)
	if len(back) != 2 {
		t.Fatalf("%d QSOs", len(back))
	}
	for _, q := range back {
		if q.UID == x.UID || !qsolog.ValidUID(q.UID) {
			t.Errorf("restored QSO uid %q (deleted %q)", q.UID, x.UID)
		}
	}
}

func TestSeqCounts(t *testing.T) {
	s := open(t)
	seq := func() int64 {
		n, err := s.QSOSeq()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a, _ := s.AddQSO(mkQSO("K1ABC", 0, true), false)
	if !qsolog.ValidUID(a.UID) {
		t.Fatalf("uid %q", a.UID)
	}
	s1 := seq()
	b, _ := s.AddQSO(mkQSO("N0DEMO", time.Hour, true), false)
	s2 := seq()
	a.Name = "X"
	if _, err := s.UpdateQSO(a, false); err != nil {
		t.Fatal(err)
	}
	s3 := seq()
	if !(s1 >= 1 && s2 > s1 && s3 > s2) {
		t.Fatalf("%d %d %d", s1, s2, s3)
	}
	if _, err := s.ExportQSOs(qsolog.Filter{}, true); err != nil {
		t.Fatal(err)
	}
	if seq() != s3 {
		t.Error("export marking changed seq")
	}
	o, _ := s.AddQSO(mkQSO("N3OPEN", 2*time.Hour, false), false)
	o.Call = "N3OPEN"
	s4 := seq()
	if ok, err := s.SetQSOGridIfEmpty(o.ID, "N3OPEN", "JO31"); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	s5 := seq()
	if s5 <= s4 {
		t.Error("grid fill did not count")
	}
	// delete the QSO with the largest seq: the tombstone must be above it
	if err := s.DeleteQSO(o.ID); err != nil {
		t.Fatal(err)
	}
	if seq() <= s5 {
		t.Error("tombstone seq not above the deleted row")
	}
	p, err := s.SyncChanges(s5, 0)
	if err != nil || len(p.Deleted) != 1 || p.Deleted[0].UID != o.UID || len(p.QSOs) != 0 {
		t.Fatalf("%v %+v", err, p)
	}
	_ = b
	if err := s.DeleteQSO(9999); err != ErrNotFound {
		t.Errorf("err %v", err)
	}
}

func TestSyncChangesPaging(t *testing.T) {
	s := open(t)
	for i := 0; i < 5; i++ {
		if _, err := s.AddQSO(mkQSO("K1ABC", time.Duration(i)*time.Hour, true), false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddQSO(mkQSO("N0OPEN", 9*time.Hour, false), false); err != nil { // seq 6, open
		t.Fatal(err)
	}
	l := listQ(t, s)
	var gone qsolog.QSO
	for _, x := range l {
		if x.TimeOff != nil {
			gone = x
		}
	}
	s.DeleteQSO(gone.ID) // tombstone, seq 7
	var got []string
	var since int64
	pages := 0
	for {
		p, err := s.SyncChanges(since, 2)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if len(p.QSOs)+len(p.Deleted) > 2 || p.Epoch == "" {
			t.Fatalf("%+v", p)
		}
		for _, q := range p.QSOs {
			got = append(got, q.UID)
			if q.TimeOff == nil || q.ID != 0 {
				t.Errorf("%+v", q)
			}
		}
		for _, d := range p.Deleted {
			got = append(got, "del:"+d.UID)
		}
		if p.Next <= since && (len(p.QSOs)+len(p.Deleted) > 0) {
			t.Fatal("cursor stuck")
		}
		since = p.Next
		if !p.More {
			break
		}
	}
	if len(got) != 5 { // 4 finished QSOs and the tombstone
		t.Fatalf("%v", got)
	}
	if pages != 3 {
		t.Errorf("%d pages", pages)
	}
	if p, _ := s.SyncChanges(since, 2); len(p.QSOs)+len(p.Deleted) != 0 || p.Next != since || p.More {
		t.Errorf("%+v", p)
	}
}

func syncQ(uid, call string, d time.Duration, upd int64) qsolog.QSO {
	q := mkQSO(call, d, true)
	q.UID = uid
	q.CreatedAt = time.UnixMilli(upd - 1000).UTC()
	q.UpdatedAt = time.UnixMilli(upd).UTC()
	return q
}

const (
	uidA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	uidB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	uidC = "cccccccccccccccccccccccccccccccc"
)

func TestApplySync(t *testing.T) {
	now := time.Now().Add(-time.Hour).UnixMilli() // the remote edits are in the past: a local delete made now is later
	s := open(t)
	// add
	r, err := s.ApplySync([]qsolog.QSO{syncQ(uidA, "K1ABC", 0, now)}, nil)
	if err != nil || r != (SyncResult{Added: 1}) {
		t.Fatalf("%v %+v", err, r)
	}
	var a qsolog.QSO
	for _, x := range listQ(t, s) {
		a = x
	}
	if a.UID != uidA || a.UpdatedAt.UnixMilli() != now || a.ExportedAt != nil || a.CreatedAt.UnixMilli() != now-1000 {
		t.Fatalf("%+v", a)
	}
	// every node offers every QSO: a synced one is due for export here, until exported here
	if l, _ := s.ExportQSOs(qsolog.Filter{SinceExport: true}, true); len(l) != 1 {
		t.Errorf("synced QSO not offered for export: %+v", l)
	}
	// older and equal skipped, newer updated
	older, newer := syncQ(uidA, "K1ABC", 0, now-5), syncQ(uidA, "K1ABC", 0, now+5)
	newer.Name = "NEW"
	for _, c := range []struct {
		q    qsolog.QSO
		want SyncResult
	}{{older, SyncResult{Skipped: 1}}, {syncQ(uidA, "K1ABC", 0, now), SyncResult{Skipped: 1}}, {newer, SyncResult{Updated: 1}}} {
		if r, err := s.ApplySync([]qsolog.QSO{c.q}, nil); err != nil || r != c.want {
			t.Fatalf("%v %+v want %+v", err, r, c.want)
		}
	}
	if x, _ := s.GetQSO(a.ID); x.Name != "NEW" || x.UpdatedAt.UnixMilli() != now+5 {
		t.Fatalf("%+v", x)
	}
	// the other node's edit is due for export again, even when this node exported after the edit's time (clocks differ)
	if l, _ := s.ExportQSOs(qsolog.Filter{SinceExport: true}, false); len(l) != 1 {
		t.Errorf("edited QSO not offered for export again: %+v", l)
	}
	if _, err := s.ExportQSOs(qsolog.Filter{}, true); err != nil {
		t.Fatal(err)
	}
	late := syncQ(uidA, "K1ABC", 0, now+6)
	late.Name = "LATE"
	if r, _ := s.ApplySync([]qsolog.QSO{late}, nil); r != (SyncResult{Updated: 1}) {
		t.Fatalf("%+v", r)
	}
	if l, _ := s.ExportQSOs(qsolog.Filter{SinceExport: true}, false); len(l) != 1 {
		t.Errorf("edit older than the export time not offered: %+v", l)
	}
	// invalid ones
	bad := []qsolog.QSO{syncQ("nothex", "K1ABC", time.Hour, now), syncQ(uidB, "K1ABC", 2*time.Hour, now), syncQ(uidB, "K1ABC", 3*time.Hour, now), syncQ(uidB, "not a call!", 4*time.Hour, now)}
	bad[1].TimeOff = nil
	bad[2].UpdatedAt = time.Time{}
	if r, err := s.ApplySync(bad, []Tombstone{{UID: "x", DeletedAt: time.Now()}}); err != nil || r != (SyncResult{Skipped: 5}) {
		t.Fatalf("%v %+v", err, r)
	}
	// tombstone older than a local edit: skipped and not recorded
	if r, _ := s.ApplySync(nil, []Tombstone{{UID: uidA, DeletedAt: time.UnixMilli(now)}}); r != (SyncResult{Skipped: 1}) {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.SyncChanges(0, 0); len(p.Deleted) != 0 || len(p.QSOs) != 1 {
		t.Fatalf("%+v", p)
	}
	// tombstone deletes; again changes nothing; the QSO older than the tombstone is skipped, a newer one comes back
	del := Tombstone{UID: uidA, DeletedAt: time.UnixMilli(now + 10)}
	if r, err := s.ApplySync(nil, []Tombstone{del}); err != nil || r != (SyncResult{Deleted: 1}) {
		t.Fatalf("%v %+v", err, r)
	}
	if r, err := s.ApplySync(nil, []Tombstone{del}); err != nil || r != (SyncResult{}) {
		t.Fatalf("%v %+v", err, r)
	}
	if len(listQ(t, s)) != 0 {
		t.Fatal("not deleted")
	}
	if r, _ := s.ApplySync([]qsolog.QSO{syncQ(uidA, "K1ABC", 0, now+10)}, nil); r != (SyncResult{Skipped: 1}) {
		t.Fatalf("%+v", r)
	}
	if r, _ := s.ApplySync([]qsolog.QSO{syncQ(uidA, "K1ABC", 0, now+20)}, nil); r != (SyncResult{Added: 1}) {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.SyncChanges(0, 0); len(p.Deleted) != 0 || len(p.QSOs) != 1 {
		t.Fatalf("%+v", p)
	}
	// a tombstone for an unknown uid is kept
	if r, _ := s.ApplySync(nil, []Tombstone{{UID: uidC, DeletedAt: time.UnixMilli(now)}}); r != (SyncResult{}) {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.SyncChanges(0, 0); len(p.Deleted) != 1 || p.Deleted[0].UID != uidC {
		t.Fatalf("%+v", p)
	}
	// a local delete made later tombstones with a later time and wins over an incoming older QSO
	l := listQ(t, s)
	s.DeleteQSO(l[0].ID)
	if r, _ := s.ApplySync([]qsolog.QSO{syncQ(uidA, "K1ABC", 0, now+20)}, nil); r != (SyncResult{Skipped: 1}) {
		t.Fatalf("%+v", r)
	}
}

func byUID(s *Store, t *testing.T) map[string]qsolog.QSO {
	m := map[string]qsolog.QSO{}
	for _, x := range listQ(t, s) {
		x.ID, x.ExportedAt = 0, nil
		m[x.UID] = x
	}
	return m
}

// syncBoth runs sync rounds between a and b (a is the client) until nothing changes any more.
func syncBoth(t *testing.T, a, b *Store) {
	t.Helper()
	var push, pull int64
	for round := 0; round < 10; round++ {
		changed := false
		for {
			p, err := a.SyncChanges(push, 3)
			if err != nil {
				t.Fatal(err)
			}
			r, err := b.ApplySync(p.QSOs, p.Deleted)
			if err != nil {
				t.Fatal(err)
			}
			changed = changed || r.Added+r.Updated+r.Merged+r.Deleted > 0
			push = p.Next
			if !p.More {
				break
			}
		}
		for {
			p, err := b.SyncChanges(pull, 3)
			if err != nil {
				t.Fatal(err)
			}
			r, err := a.ApplySync(p.QSOs, p.Deleted)
			if err != nil {
				t.Fatal(err)
			}
			changed = changed || r.Added+r.Updated+r.Merged+r.Deleted > 0
			pull = p.Next
			if !p.More {
				break
			}
		}
		if !changed {
			return
		}
	}
	t.Fatal("sync does not settle")
}

func TestSyncConverges(t *testing.T) {
	a, b := open(t), open(t)
	// the same contact logged on both nodes (different uids), edited on both; B's edit is later
	qa, _ := a.AddQSO(mkQSO("K1ABC", 0, true), false)
	time.Sleep(5 * time.Millisecond)
	qb, _ := b.AddQSO(mkQSO("K1ABC", 20*time.Second, true), false)
	qb.Name = "FROM B"
	if _, err := b.UpdateQSO(qb, true); err != nil {
		t.Fatal(err)
	}
	// others only on one side, a delete, an open QSO that stays
	a.AddQSO(mkQSO("N0ONLYA", time.Hour, true), false)
	b.AddQSO(mkQSO("N0ONLYB", 2*time.Hour, true), false)
	a.AddQSO(mkQSO("N0OPENA", 3*time.Hour, false), false)
	gone, _ := b.AddQSO(mkQSO("N0GONE", 4*time.Hour, true), false)
	syncBoth(t, a, b)
	if n := len(listQ(t, a)); n != 5 { // K1ABC, ONLYA, ONLYB, GONE, OPENA
		t.Fatalf("a has %d", n)
	}
	if x := byUID(b, t); len(x) != 4 {
		t.Fatalf("b has %d", len(x))
	}
	// delete on A, edit on B afterwards of another QSO
	for _, x := range listQ(t, a) {
		if x.Call == "N0GONE" {
			if err := a.DeleteQSO(x.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = gone
	syncBoth(t, a, b)
	ma, mb := byUID(a, t), byUID(b, t)
	delete(ma, "") // no-op
	for uid, x := range ma {
		if x.TimeOff == nil {
			delete(ma, uid) // the open QSO stays on A
		}
	}
	if !reflect.DeepEqual(ma, mb) {
		t.Fatalf("diverged:\nA %+v\nB %+v", ma, mb)
	}
	if len(mb) != 3 {
		t.Fatalf("%d QSOs", len(mb))
	}
	for _, x := range mb {
		if x.Call == "K1ABC" {
			if x.Name != "FROM B" {
				t.Errorf("newer edit lost: %+v", x)
			}
			want := qa.UID
			if qb.UID < want {
				want = qb.UID
			}
			if x.UID != want {
				t.Errorf("uid %s want %s", x.UID, want)
			}
		}
	}
	// ties (equal updated_at) converge too
	c, d := open(t), open(t)
	now := time.Now().UnixMilli()
	c.ApplySync([]qsolog.QSO{syncQ(uidB, "K1ABC", 0, now)}, nil)
	x := syncQ(uidA, "K1ABC", 0, now)
	x.Name = "TIE"
	d.ApplySync([]qsolog.QSO{x}, nil)
	syncBoth(t, c, d)
	if mc, md := byUID(c, t), byUID(d, t); !reflect.DeepEqual(mc, md) || len(mc) != 1 || mc[uidA].Name != "TIE" {
		t.Fatalf("tie: %+v %+v", mc, md)
	}
	_ = sort.Strings
}
