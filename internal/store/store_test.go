package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/legacy"
	"github.com/w1jar/nodespot/internal/schedules"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrationsIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.Version()
	if v != len(migrations) {
		t.Fatalf("version %d", v)
	}
	s.CreateUser("a", "h")
	s.Close()
	s, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n, _ := s.CountUsers(); n != 1 {
		t.Fatal("data lost")
	}
	if v2, _ := s.Version(); v2 != v {
		t.Fatal("version changed")
	}
}

func TestUsers(t *testing.T) {
	s := open(t)
	u, err := s.CreateUser("Alice", "hash")
	if err != nil {
		t.Fatal(err)
	}
	// The node has one account: a second one is refused, whatever its name.
	if _, err := s.CreateUser("alice", "x"); !errors.Is(err, ErrExists) {
		t.Fatalf("want ErrExists got %v", err)
	}
	if _, err := s.CreateUser("bob", "x"); !errors.Is(err, ErrExists) {
		t.Fatalf("second account: want ErrExists got %v", err)
	}
	if n, _ := s.CountUsers(); n != 1 {
		t.Fatal("users", n)
	}
	got, err := s.UserByName("ALICE")
	if err != nil || got.ID != u.ID || got.PWHash != "hash" {
		t.Fatal(got, err)
	}
	if err := s.UpdateUserPassword(u.ID, "h2"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.UserByID(u.ID)
	if got.PWHash != "h2" {
		t.Fatal(got)
	}
	l, _ := s.ListUsers()
	if len(l) != 1 || l[0].PWHash != "" {
		t.Fatal(l)
	}
	if _, err := s.UserByName("nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.UpdateUserPassword(999, "h"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// rawUser inserts an account the way a database of an earlier version holds
// it (several accounts, with roles).
func rawUser(t *testing.T, s *Store, id int64, name, role string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO users(id,username,pw_hash,role,created) VALUES (?,?,?,?,?)`, id, name, "h", role, 1000+id); err != nil {
		t.Fatal(err)
	}
}

func TestEnforceSingleAccount(t *testing.T) {
	s := open(t)
	rawUser(t, s, 1, "viewer1", "viewer")
	rawUser(t, s, 2, "boss", "admin")
	rawUser(t, s, 3, "op", "operator")
	rawUser(t, s, 4, "boss2", "admin")
	now := time.Now()
	for i, id := range []int64{1, 2, 3, 4} {
		if err := s.CreateSession("tok"+string(rune('a'+i)), id, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.EnforceSingleAccount()
	if err != nil || n != 3 {
		t.Fatalf("removed %d, %v", n, err)
	}
	l, _ := s.ListUsers()
	if len(l) != 1 || l[0].Username != "boss" || l[0].ID != 2 {
		t.Fatalf("the oldest administrator stays: %v", l)
	}
	for i, want := range []bool{false, true, false, false} {
		_, _, err := s.SessionByHash("tok"+string(rune('a'+i)), now)
		if (err == nil) != want {
			t.Fatalf("session %d: valid=%v want %v", i, err == nil, want)
		}
	}
	// A former viewer-style session is gone for good.
	if _, _, err := s.SessionByHash("toka", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("viewer session survived")
	}
	if n, err := s.EnforceSingleAccount(); err != nil || n != 0 {
		t.Fatalf("second run removed %d, %v", n, err)
	}
	if _, err := s.CreateUser("again", "h"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
}

func TestEnforceSingleAccountNoAdmin(t *testing.T) {
	s := open(t)
	if n, err := s.EnforceSingleAccount(); err != nil || n != 0 {
		t.Fatalf("empty: %d, %v", n, err)
	}
	rawUser(t, s, 5, "late", "viewer")
	rawUser(t, s, 3, "first", "operator")
	if n, err := s.EnforceSingleAccount(); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	l, _ := s.ListUsers()
	if len(l) != 1 || l[0].Username != "first" {
		t.Fatal(l)
	}
	var role string
	if err := s.db.QueryRow(`SELECT role FROM users WHERE id=3`).Scan(&role); err != nil || role != "admin" {
		t.Fatalf("role %q, %v", role, err)
	}
}

// Opening a database file that holds several accounts (an install of an
// earlier version, or a restored backup) applies the rule.
func TestOpenEnforcesSingleAccount(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	rawUser(t, s, 1, "viewer1", "viewer")
	rawUser(t, s, 2, "boss", "admin")
	if err := s.CreateSession("t1", 1, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l, _ := s.ListUsers()
	if len(l) != 1 || l[0].Username != "boss" {
		t.Fatal(l)
	}
	if _, _, err := s.SessionByHash("t1", time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatal("session of a deleted account survived")
	}
}

func TestSessions(t *testing.T) {
	s := open(t)
	u, _ := s.CreateUser("bob", "h")
	now := time.Now()
	if err := s.CreateSession("th", u.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	se, uu, err := s.SessionByHash("th", now)
	if err != nil || uu.Username != "bob" || se.UserID != u.ID {
		t.Fatal(err, uu)
	}
	if _, _, err := s.SessionByHash("th", now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired session valid")
	}
	if err := s.TouchSession("th", now, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByHash("th", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.CreateSession("old", u.ID, now.Add(-time.Hour))
	if n, _ := s.DeleteExpiredSessions(now); n != 1 {
		t.Fatal(n)
	}
	s.CreateSession("other", u.ID, now.Add(time.Hour))
	s.DeleteUserSessions(u.ID, "th")
	if _, _, err := s.SessionByHash("other", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("other survived")
	}
	if _, _, err := s.SessionByHash("th", now); err != nil {
		t.Fatal("kept session removed")
	}
	// cascade
	s.db.Exec(`DELETE FROM users WHERE id=?`, u.ID)
	if _, _, err := s.SessionByHash("th", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("cascade failed")
	}
}

func TestFavorites(t *testing.T) {
	s := open(t)
	a, _ := s.AddFavorite("allstar", "1997", "A", "")
	b, _ := s.AddFavorite("allstar", "1998", "B", "Hubs")
	c, _ := s.AddFavorite("allstar", "1999", "C", "Hubs")
	y, err := s.AddFavorite("ysf", "1997", "Room", "")
	if err != nil || y.Position != 0 {
		t.Fatalf("same target, other mode: %+v %v", y, err)
	}
	if a.Position != 0 || b.Position != 1 || c.Position != 2 {
		t.Fatal(a, b, c)
	}
	if _, err := s.AddFavorite("allstar", "1997", "again", ""); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	l, _ := s.ListFavorites("allstar")
	if len(l) != 3 || l[0].ID != a.ID || l[1].ID != b.ID {
		t.Fatal(l)
	}
	if all, _ := s.ListFavorites(""); len(all) != 4 {
		t.Fatal(all)
	}
	if err := s.ReorderFavorites("allstar", []int64{c.ID, b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	l, _ = s.ListFavorites("allstar")
	if l[0].ID != c.ID || l[1].ID != b.ID || l[2].ID != a.ID {
		t.Fatal(l)
	}
	bad := map[string][]int64{
		"short":      {c.ID, b.ID},
		"other mode": {c.ID, b.ID, y.ID},
		"repeated":   {c.ID, c.ID, b.ID},
		"unknown":    {c.ID, b.ID, 12345},
	}
	for name, ids := range bad {
		if err := s.ReorderFavorites("allstar", ids); !errors.Is(err, ErrMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	lbl := "Renamed"
	f, err := s.UpdateFavorite(a.ID, nil, &lbl, nil, nil, nil)
	if err != nil || f.Label != "Renamed" || f.Target != "1997" || f.Mode != "allstar" {
		t.Fatal(f, err)
	}
	tgt := "1998"
	if _, err := s.UpdateFavorite(a.ID, &tgt, nil, nil, nil, nil); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("update to a saved target: %v", err)
	}
	if _, err := s.UpdateFavorite(999, nil, &lbl, nil, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
	if err := s.DeleteFavorite(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFavorite(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.GetFavorite(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for i := 0; i < MaxFavoritesPerMode; i++ {
		if _, err := s.AddFavorite("nxdn", strconv.Itoa(i+1), "x", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddFavorite("nxdn", "90000", "x", ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("limit: %v", err)
	}
}

func TestSettings(t *testing.T) {
	s := open(t)
	if _, err := s.GetSetting("k"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	s.SetSetting("k", "1")
	s.SetSetting("k", "2")
	if v, _ := s.GetSetting("k"); v != "2" {
		t.Fatal(v)
	}
}

func TestAudit(t *testing.T) {
	s := open(t)
	for _, a := range []string{"config.apply", "config.read"} {
		if err := s.AddAudit(Audit{Username: "admin", Action: a, Detail: `{"path":"rpt.conf"}`}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.ListAudit(10)
	if err != nil || len(l) != 2 || l[0].Action != "config.read" || l[0].Username != "admin" || l[0].Time.IsZero() {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := s.ListAudit(1); len(l) != 1 {
		t.Fatal("limit")
	}
}

func TestAuditPage(t *testing.T) {
	s := open(t)
	for _, e := range [][2]string{{"admin", "system.hostname"}, {"op", "radio.save"}, {"admin", "system.reboot"}, {"admin", "config.apply"}, {"admin", "sys_tem%"}} {
		if err := s.AddAudit(Audit{Username: e[0], Action: e[1]}); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.ListAuditPage(AuditFilter{})
	if len(all) != 5 || all[0].Action != "sys_tem%" {
		t.Fatalf("%+v", all)
	}
	// paging by id: no overlap, no gap, newest first
	p1, _ := s.ListAuditPage(AuditFilter{Limit: 2})
	p2, _ := s.ListAuditPage(AuditFilter{Limit: 2, BeforeID: p1[1].ID})
	p3, _ := s.ListAuditPage(AuditFilter{Limit: 2, BeforeID: p2[1].ID})
	if len(p1) != 2 || len(p2) != 2 || len(p3) != 1 || p1[1].ID <= p2[0].ID || p2[1].ID <= p3[0].ID {
		t.Fatalf("%+v %+v %+v", p1, p2, p3)
	}
	// a new entry does not shift the next page
	_ = s.AddAudit(Audit{Username: "admin", Action: "new"})
	if q, _ := s.ListAuditPage(AuditFilter{Limit: 2, BeforeID: p1[1].ID}); q[0].ID != p2[0].ID {
		t.Fatal("page shifted")
	}
	if l, _ := s.ListAuditPage(AuditFilter{User: "op"}); len(l) != 1 || l[0].Action != "radio.save" {
		t.Fatalf("%+v", l)
	}
	if l, _ := s.ListAuditPage(AuditFilter{ActionPrefix: "system."}); len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	// wildcards in the prefix are literal
	if l, _ := s.ListAuditPage(AuditFilter{ActionPrefix: "sys_"}); len(l) != 1 || l[0].Action != "sys_tem%" {
		t.Fatalf("%+v", l)
	}
	if l, _ := s.ListAuditPage(AuditFilter{ActionPrefix: "%"}); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
}

func TestSchedules(t *testing.T) {
	s := open(t)
	if v, _ := s.Version(); v < 4 {
		t.Fatalf("schema version %d", v)
	}
	l, err := s.ListSchedules()
	if err != nil || len(l) != 0 {
		t.Fatalf("empty list: %v %v", l, err)
	}
	a, err := s.AddSchedule(schedules.Schedule{Name: "Net", Enabled: true, Mode: "allstar", Target: "1999", Action: "connect",
		Days: []int{2, 4}, Start: "19:00", End: "20:30"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.Name != "Net" || !a.Enabled || a.Mode != "allstar" || a.Target != "1999" ||
		len(a.Days) != 2 || a.Days[0] != 2 || a.Days[1] != 4 || a.Start != "19:00" || a.End != "20:30" || a.LastRun != nil {
		t.Fatalf("added: %+v", a)
	}
	b, err := s.AddSchedule(schedules.Schedule{Mode: "ysf", Target: "", Action: "disconnect", Days: []int{}, Date: "2026-12-01", Start: "07:00"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Date != "2026-12-01" || len(b.Days) != 0 || b.Days == nil || b.Enabled {
		t.Fatalf("once: %+v", b)
	}
	a.Name, a.Days, a.End = "Net 2", []int{0}, ""
	u, err := s.UpdateSchedule(a)
	if err != nil || u.Name != "Net 2" || len(u.Days) != 1 || u.End != "" {
		t.Fatalf("update: %+v %v", u, err)
	}
	if _, err := s.UpdateSchedule(schedules.Schedule{ID: 999, Mode: "allstar", Target: "2", Action: "connect", Start: "00:00"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.SetScheduleResult(a.ID, at, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetScheduleEnabled(b.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetScheduleEnabled(999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("enable missing: %v", err)
	}
	g, _ := s.GetSchedule(a.ID)
	if g.LastRun == nil || !g.LastRun.Equal(at) || g.LastResult != "ok" {
		t.Fatalf("result: %+v", g)
	}
	if g, _ := s.GetSchedule(b.ID); !g.Enabled {
		t.Fatal("enable did not stick")
	}
	if err := s.DeleteSchedule(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSchedule(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := s.GetSchedule(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	if l, _ := s.ListSchedules(); len(l) != 1 {
		t.Fatalf("list: %v", l)
	}
}

func TestFavoritePins(t *testing.T) {
	st := open(t)
	a, _ := st.AddFavorite("allstar", "1997", "A", "")
	if a.Pinned {
		t.Fatal("new favorites are not pinned")
	}
	yes := true
	if f, err := st.UpdateFavorite(a.ID, nil, nil, nil, &yes, nil); err != nil || !f.Pinned {
		t.Fatalf("%+v %v", f, err)
	}
	lbl := "B"
	if f, _ := st.UpdateFavorite(a.ID, nil, &lbl, nil, nil, nil); !f.Pinned {
		t.Fatal("an edit without pinned keeps the pin")
	}
	if fl, _ := st.ListFavorites(""); !fl[0].Pinned {
		t.Fatalf("list: %+v", fl)
	}
}

// openAt opens a new database at path migrated to version n only.
func openAt(t *testing.T, path string, n int) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	s = &Store{db: db}
	if err := s.migrateTo(n); err != nil {
		t.Fatal(err)
	}
	return s
}

// A 2.x database (schema 7) has AllStar favorites, digital modes favorites
// and node-based schedules; opening it merges them into the per-mode
// tables.
func TestMigrateNative(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v7.db")
	s := openAt(t, path, 7)
	_, err := s.db.Exec(`INSERT INTO favorites(node,label,grp,position,pinned) VALUES
			('1999','Hub','Hubs',0,1), ('3001997','Link','',1,0), ('2000','Two','',2,0);
		INSERT INTO dv_favorites(mode,value,name,sort,created,pinned) VALUES
			('BM','91','World',0,1,1), ('YSF','12345','Room',0,1,0), ('LOOP','1','Gone',0,1,0);
		INSERT INTO schedules(name,enabled,node,target,action,mode,permanent,exclusive,days,date,start,end_time,created,updated) VALUES
			('Net',1,'1998','2000','connect','transceive',1,1,'2,4','','19:00','20:00',1,1),
			('EL',0,'1998','3001997','connect','monitor',0,0,'','2026-12-01','07:00','',1,1);
		INSERT INTO activity(node,link,start,duration_ms) VALUES ('1998','2000',1,1000);`)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	favs, err := s.ListFavorites("")
	if err != nil {
		t.Fatal(err)
	}
	type fav struct {
		mode, target, label string
		pinned              bool
	}
	want := []fav{
		{"allstar", "1999", "Hub", true}, {"allstar", "2000", "Two", false},
		{"bm", "91", "World", true}, {"echolink", "1997", "Link", false}, {"ysf", "12345", "Room", false},
	}
	if len(favs) != len(want) {
		t.Fatalf("favorites %+v", favs)
	}
	for i, w := range want {
		f := favs[i]
		if (fav{f.Mode, f.Target, f.Label, f.Pinned}) != w {
			t.Errorf("favorite %d: %+v, want %+v", i, f, w)
		}
	}
	sch, err := s.ListSchedules()
	if err != nil || len(sch) != 2 {
		t.Fatalf("schedules %+v %v", sch, err)
	}
	for _, x := range sch {
		switch x.Name {
		case "Net":
			if x.Mode != "allstar" || x.Target != "2000" || !x.Enabled || len(x.Days) != 2 || x.End != "20:00" {
				t.Errorf("net: %+v", x)
			}
		case "EL":
			if x.Mode != "echolink" || x.Target != "1997" || x.Date != "2026-12-01" {
				t.Errorf("echolink: %+v", x)
			}
		default:
			t.Errorf("unexpected %+v", x)
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('activity','dv_favorites')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("old tables left: %d %v", n, err)
	}
	if _, err := s.AddFavorite("allstar", "1999", "x", ""); !errors.Is(err, ErrDuplicate) {
		t.Errorf("the unique index is missing: %v", err)
	}
}

// A 1.x database holds the digital modes favorites table and the settings
// keys under the previous stack's names; opening it moves them.
func TestMigrateOldDVNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s := openAt(t, path, 5)
	_, err := s.db.Exec(`ALTER TABLE dv_favorites RENAME TO ` + legacy.OldFavoritesTable + `;
		INSERT INTO settings(k,v) VALUES ('` + legacy.OldSettingsPrefix + `node','1999'), ('` + legacy.OldSettingsPrefix + `resume','{"a":1}'), ('dv.resume','new'), ('other','x');
		INSERT INTO ` + legacy.OldFavoritesTable + `(mode,value,name,sort,created) VALUES ('YSF','00001','Test',0,1)`)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.GetSetting("dv.node"); err != nil || v != "1999" {
		t.Errorf("dv.node = %q, %v", v, err)
	}
	if v, _ := s.GetSetting("dv.resume"); v != "new" {
		t.Errorf("existing dv.resume overwritten: %q", v)
	}
	if v, _ := s.GetSetting("other"); v != "x" {
		t.Errorf("other = %q", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM settings WHERE k LIKE ?`, legacy.OldSettingsPrefix+"%").Scan(&n); err != nil || n != 0 {
		t.Errorf("old keys left: %d %v", n, err)
	}
	favs, err := s.ListFavorites("ysf")
	if err != nil || len(favs) != 1 || favs[0].Label != "Test" || favs[0].Target != "00001" {
		t.Errorf("favorites %+v %v", favs, err)
	}
}

// The same target on slot 1 and slot 2 are two favorites; slot 0 counts as slot 2.
func TestFavoriteSlot(t *testing.T) {
	s := open(t)
	a, err := s.AddFavoriteSlot("bm", "91", "One", "", 1)
	if err != nil || a.Slot != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	b, err := s.AddFavoriteSlot("bm", "91", "Two", "", 0)
	if err != nil || b.Slot != 0 {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := s.AddFavoriteSlot("bm", "91", "Dup", "", 2); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("slot 2 after slot 0: %v", err)
	}
	if _, err := s.AddFavoriteSlot("bm", "91", "Dup", "", 1); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("slot 1 twice: %v", err)
	}
	one := 1
	if _, err := s.UpdateFavorite(b.ID, nil, nil, nil, nil, &one); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("update onto slot 1: %v", err)
	}
	two := 2
	if f, err := s.UpdateFavorite(a.ID, nil, nil, nil, nil, &two); err == nil || !errors.Is(err, ErrDuplicate) {
		t.Fatalf("slot 1 to 2 collides with the default: %+v %v", f, err)
	}
}

// A schedule keeps its slot; one saved before the slot column loads with
// slot 0.
func TestScheduleSlot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s := openAt(t, path, 9)
	if _, err := s.db.Exec(`INSERT INTO schedules(name,enabled,mode,target,action,days,date,start,end_time,created,updated)
		VALUES ('Net',1,'bm','91','connect','2','','19:00','20:00',1,1)`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListSchedules()
	if err != nil || len(l) != 1 || l[0].Slot != 0 || l[0].Target != "91" {
		t.Fatalf("%+v %v", l, err)
	}
	a, err := s.AddSchedule(schedules.Schedule{Enabled: true, Mode: "bm", Target: "3100", Slot: 1, Action: "connect", Days: []int{2}, Start: "19:00", End: "20:00"})
	if err != nil || a.Slot != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	a.Slot = 2
	if u, err := s.UpdateSchedule(a); err != nil || u.Slot != 2 {
		t.Fatalf("%+v %v", u, err)
	}
	s.Close()
}

// Migration 11 gives every pinned favorite a pin_position in the order the
// Pinned row showed them (mode, position, id); unpinned ones stay at 0.
func TestMigratePinPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v10.db")
	s := openAt(t, path, 10)
	_, err := s.db.Exec(`INSERT INTO favorites(mode,target,label,grp,position,pinned,slot) VALUES
		('ysf','Y1','Y','',0,1,0), ('bm','91','A','',1,1,0), ('bm','92','B','',0,1,0),
		('bm','93','C','',2,0,0), ('allstar','1999','D','',0,1,0), ('bm','94','E','',1,1,0);`)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	all, _ := s.ListFavorites("")
	var got []string
	pins := map[string]int{}
	for _, f := range all {
		pins[f.Target] = f.PinPosition
	}
	// visible order before: allstar 1999, bm 92 (pos 0), bm 91 (pos 1, id 2), bm 94 (pos 1, id 6), ysf Y1
	for i, tgt := range []string{"1999", "92", "91", "94", "Y1"} {
		got = append(got, tgt)
		if pins[tgt] != i {
			t.Errorf("%s: pin_position %d, want %d (%v)", tgt, pins[tgt], i, pins)
		}
	}
	if pins["93"] != 0 {
		t.Errorf("unpinned: %d", pins["93"])
	}
}

func TestPinnedOrder(t *testing.T) {
	s := open(t)
	a, _ := s.AddFavorite("bm", "91", "A", "")
	b, _ := s.AddFavorite("bm", "92", "B", "")
	c, _ := s.AddFavorite("ysf", "Y", "C", "")
	d, _ := s.AddFavorite("allstar", "1999", "D", "")
	yes, no := true, false
	pin := func(id int64, v *bool) Favorite {
		t.Helper()
		f, err := s.UpdateFavorite(id, nil, nil, nil, v, nil)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// newly pinned favorites go to the end, in the order they were pinned
	if f := pin(c.ID, &yes); f.PinPosition != 0 || !f.Pinned {
		t.Fatalf("first pin: %+v", f)
	}
	pin(a.ID, &yes)
	pin(d.ID, &yes)
	pinned := func() []int64 {
		t.Helper()
		all, _ := s.ListFavorites("")
		var ps []Favorite
		for _, f := range all {
			if f.Pinned {
				ps = append(ps, f)
			}
		}
		sort.Slice(ps, func(i, j int) bool { return ps[i].PinPosition < ps[j].PinPosition })
		var ids []int64
		for _, f := range ps {
			ids = append(ids, f.ID)
		}
		return ids
	}
	if got := pinned(); !slices.Equal(got, []int64{c.ID, a.ID, d.ID}) {
		t.Fatalf("pin order %v", got)
	}
	// pinning an already pinned favorite keeps its place
	pin(a.ID, &yes)
	if got := pinned(); !slices.Equal(got, []int64{c.ID, a.ID, d.ID}) {
		t.Fatalf("re-pin moved it: %v", got)
	}
	if err := s.ReorderPinned([]int64{d.ID, c.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	if got := pinned(); !slices.Equal(got, []int64{d.ID, c.ID, a.ID}) {
		t.Fatalf("after reorder %v", got)
	}
	// the order inside a mode is untouched
	if l, _ := s.ListFavorites("bm"); l[0].ID != a.ID || l[1].ID != b.ID {
		t.Fatalf("mode order changed: %+v", l)
	}
	// unpinning clears the place; the rest keep their order; a re-pin goes last
	if f := pin(c.ID, &no); f.Pinned || f.PinPosition != 0 {
		t.Fatalf("unpin: %+v", f)
	}
	if got := pinned(); !slices.Equal(got, []int64{d.ID, a.ID}) {
		t.Fatalf("after unpin %v", got)
	}
	if f := pin(c.ID, &yes); f.PinPosition != 3 { // after the last one (gaps are fine)
		t.Fatalf("re-pin: %+v", f)
	}
	bad := map[string][]int64{
		"short":    {d.ID, a.ID},
		"unpinned": {d.ID, a.ID, b.ID},
		"repeated": {d.ID, d.ID, a.ID},
		"unknown":  {d.ID, a.ID, 12345},
		"too many": {d.ID, a.ID, c.ID, b.ID},
		"empty":    {},
	}
	for name, ids := range bad {
		if err := s.ReorderPinned(ids); !errors.Is(err, ErrMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := pinned(); !slices.Equal(got, []int64{d.ID, a.ID, c.ID}) {
		t.Fatalf("a refused reorder changed the order: %v", got)
	}
}

func TestAddedModesMigration(t *testing.T) {
	// A new database starts with an empty mode row; one that has an account (a node from before) keeps no value.
	fresh := open(t)
	if v, err := fresh.GetSetting("modes.added"); err != nil || v != "[]" {
		t.Fatalf("new database: %q %v", v, err)
	}
	p := filepath.Join(t.TempDir(), "old.db")
	old, err := OpenMain(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`DELETE FROM settings WHERE k='modes.added'; DELETE FROM schema_version WHERE version=14`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.CreateUser("a", "h"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := OpenMain(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.GetSetting("modes.added"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("existing node: %q %v", v, err)
	}
}

func TestLinuxUsersAndOwnAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.LinuxUser("op")
	if err != nil || !a.Linux || a.PWHash != "" {
		t.Fatal(a, err)
	}
	if again, err := s.LinuxUser("op"); err != nil || again.ID != a.ID {
		t.Fatal(again, err)
	}
	if _, err := s.LinuxUser("op2"); err != nil {
		t.Fatal(err)
	}
	if own, err := s.HasOwnAccount(); err != nil || own {
		t.Fatal(own, err)
	}
	// both are still there after a restart
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n, _ := s.CountUsers(); n != 2 {
		t.Fatal(n)
	}
	if err := s.CreateSession("tok", a.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// an own account takes over, also with the name of a Linux user
	b, err := s.CreateUser("op", "hash")
	if err != nil || b.Linux {
		t.Fatal(b, err)
	}
	if n, _ := s.CountUsers(); n != 1 {
		t.Fatal(n)
	}
	if _, _, err := s.SessionByHash("tok", time.Now()); err != ErrNotFound {
		t.Fatal("the Linux user is still signed in:", err)
	}
	for _, name := range []string{"op", "op2"} {
		if _, err := s.LinuxUser(name); err != ErrExists {
			t.Fatal(name, err)
		}
	}
	if err := s.RemoveOwnAccount(); err != nil {
		t.Fatal(err)
	}
	if own, _ := s.HasOwnAccount(); own {
		t.Fatal("still there")
	}
	if _, err := s.LinuxUser("op"); err != nil {
		t.Fatal(err)
	}
}
