package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

var qt0 = time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)

func mkQSO(call string, d time.Duration, ended bool) qsolog.QSO {
	q := qsolog.QSO{Call: call, TimeOn: qt0.Add(d), Mode: "bm", TG: "91"}
	if ended {
		off := q.TimeOn.Add(time.Minute)
		q.TimeOff = &off
	}
	return q
}

func TestQSODuplicate(t *testing.T) {
	s := open(t)
	a, err := s.AddQSO(mkQSO("N0CALL", 0, false), false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AddQSO(mkQSO("N0CALL", 0, false), false)
	var d *DuplicateQSOError
	if !errors.As(err, &d) || d.ID != a.ID {
		t.Fatalf("err = %v", err)
	}
	if _, err = s.AddQSO(mkQSO("N0CALL", time.Second, false), false); err != nil {
		t.Fatal(err)
	}
	f, err := s.AddQSO(mkQSO("N0CALL", 0, false), true) // force
	if err != nil {
		t.Fatal(err)
	}
	s.DeleteQSO(f.ID)
	// an empty call never clashes
	for i := 0; i < 2; i++ {
		if _, err = s.AddQSO(mkQSO("", time.Hour, false), false); err != nil {
			t.Fatal(err)
		}
	}
	// an edit that makes a duplicate is refused too
	b, _ := s.AddQSO(mkQSO("K1ABC", 0, false), false)
	b.Call = "N0CALL"
	if _, err = s.UpdateQSO(b, false); !errors.As(err, &d) {
		t.Fatalf("update err = %v", err)
	}
	if _, err = s.UpdateQSO(a, false); err != nil { // itself is no duplicate
		t.Fatal(err)
	}
}

func TestQSOListAndOpen(t *testing.T) {
	s := open(t)
	s.AddQSO(mkQSO("N0CALL", 0, true), false)
	s.AddQSO(mkQSO("K1ABC", time.Hour, false), false)
	y := mkQSO("N1CALL", 2*time.Hour, true)
	y.Mode = "ysf"
	s.AddQSO(y, false)
	all, n, err := s.ListQSOs(qsolog.Filter{}, 2, 0)
	if err != nil || n != 3 || len(all) != 2 || all[0].Call != "N1CALL" {
		t.Fatalf("%v %d %+v", err, n, all)
	}
	open, n, _ := s.ListQSOs(qsolog.Filter{Open: true}, 0, 0)
	if n != 1 || open[0].Call != "K1ABC" || open[0].TimeOff != nil {
		t.Fatalf("open: %+v", open)
	}
	if _, n, _ = s.ListQSOs(qsolog.Filter{Mode: "ysf"}, 10, 0); n != 1 {
		t.Fatalf("mode: %d", n)
	}
	if _, n, _ = s.ListQSOs(qsolog.Filter{Q: "1ab"}, 10, 0); n != 1 {
		t.Fatalf("search: %d", n)
	}
	r, _ := qsolog.ParseRange("2026-12-09T15:00", "2026-12-09T15:30")
	if _, n, _ = s.ListQSOs(qsolog.Filter{Range: r}, 10, 0); n != 1 {
		t.Fatalf("range: %d", n)
	}
}

func TestQSOSinceLastExport(t *testing.T) {
	s := open(t)
	a, _ := s.AddQSO(mkQSO("N0CALL", 0, true), false)
	s.AddQSO(mkQSO("K1ABC", time.Hour, true), false)
	s.AddQSO(mkQSO("N2CALL", 2*time.Hour, false), false) // open: never exported
	since := qsolog.Filter{SinceExport: true}
	got, err := s.ExportQSOs(since, true)
	if err != nil || len(got) != 2 || got[0].Call != "N0CALL" {
		t.Fatalf("first: %v %+v", err, got)
	}
	if got, _ = s.ExportQSOs(since, true); len(got) != 0 {
		t.Fatalf("second export holds %d", len(got))
	}
	a.Name = "Pat" // an edit puts it back
	if _, err = s.UpdateQSO(a, false); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ExportQSOs(since, false); len(got) != 1 || got[0].Name != "Pat" {
		t.Fatalf("after edit: %+v", got)
	}
	// mark=false leaves it pending
	if got, _ = s.ExportQSOs(since, false); len(got) != 1 {
		t.Fatal("mark=false marked")
	}
	// All exports everything finished, and marks it
	if got, _ = s.ExportQSOs(qsolog.Filter{}, true); len(got) != 2 {
		t.Fatalf("all: %d", len(got))
	}
	if got, _ = s.ExportQSOs(since, false); len(got) != 0 {
		t.Fatal("still pending after All")
	}
	// ending the open one makes it exportable
	o, _, _ := s.ListQSOs(qsolog.Filter{Open: true}, 0, 0)
	off := o[0].TimeOn.Add(time.Minute)
	o[0].TimeOff = &off
	s.UpdateQSO(o[0], false)
	if got, _ = s.ExportQSOs(since, false); len(got) != 1 || got[0].Call != "N2CALL" {
		t.Fatalf("ended: %+v", got)
	}
}

func TestQSODelete(t *testing.T) {
	s := open(t)
	a, _ := s.AddQSO(mkQSO("N0CALL", 0, true), false)
	if err := s.DeleteQSO(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteQSO(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// A v12 database has no grid column; migration 13 adds it, empty for the QSOs that exist.
func TestMigrateQSOGrid(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "v12.db"), 12)
	defer s.Close()
	if _, err := s.db.Exec(`INSERT INTO qsos(call,time_on,mode,my_grid,created_at,updated_at) VALUES ('K1ABC',1,'bm','AA00aa',1,1)`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetQSO(1)
	if err != nil || got.Call != "K1ABC" || got.MyGrid != "AA00aa" || got.Grid != "" {
		t.Fatalf("%v %+v", err, got)
	}
	got.Grid = "BB11bb"
	if got, err = s.UpdateQSO(got, false); err != nil || got.Grid != "BB11bb" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestSetQSOGridIfEmpty(t *testing.T) {
	s := open(t)
	a, _ := s.AddQSO(mkQSO("K1ABC", 0, true), false)
	if ok, err := s.SetQSOGridIfEmpty(a.ID, "N9XYZ", "AA00aa"); err != nil || ok { // the call changed meanwhile
		t.Fatalf("other call: %v %v", ok, err)
	}
	if ok, err := s.SetQSOGridIfEmpty(a.ID, "K1ABC", "AA00aa"); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, _ := s.SetQSOGridIfEmpty(a.ID, "K1ABC", "BB11bb"); ok { // never over a grid
		t.Fatal("overwrote a grid")
	}
	if got, _ := s.GetQSO(a.ID); got.Grid != "AA00aa" {
		t.Fatalf("%+v", got)
	}
}
