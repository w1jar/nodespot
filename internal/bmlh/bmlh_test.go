package bmlh

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func lh(event, sid string, tg int64, types ...string) []byte {
	if len(types) == 0 {
		types = []string{"Group"}
	}
	ct := ""
	for i, c := range types {
		if i > 0 {
			ct += ","
		}
		ct += fmt.Sprintf("%q", c)
	}
	return []byte(fmt.Sprintf(`{"Event":%q,"SessionID":%q,"DestinationID":%d,"CallTypes":[%s]}`, event, sid, tg, ct))
}

func eq(t *testing.T, tr *Tracker, want ...int64) {
	t.Helper()
	if want == nil {
		want = []int64{}
	}
	if got := tr.Active(); !slices.Equal(got, want) {
		t.Fatalf("Active = %v, want %v", got, want)
	}
}

func TestTrackerStartUpdateStop(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{91, 262})
	if !tr.Handle(lh("Session-Start", "a", 91), t0) {
		t.Fatal("start did not report a change")
	}
	eq(t, tr, 91)
	if tr.Handle(lh("Session-Update", "a", 91), t0.Add(3*time.Second)) {
		t.Fatal("update reported a change")
	}
	if !tr.Handle(lh("Session-Stop", "a", 91), t0.Add(5*time.Second)) {
		t.Fatal("stop did not report a change")
	}
	eq(t, tr)
	// Stop is sent more than once.
	if tr.Handle(lh("Session-Stop", "a", 91), t0.Add(5*time.Second)) {
		t.Fatal("second stop reported a change")
	}
	eq(t, tr)
	// An update with no start (joined mid-call) counts.
	tr.Handle(lh("Session-Update", "b", 262), t0)
	eq(t, tr, 262)
}

func TestTrackerIgnores(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{91, 8, 9, 4000, 9990})
	if tr.Handle(lh("Session-Start", "a", 91, "Private"), t0) {
		t.Fatal("private call counted")
	}
	if tr.Handle(lh("Session-Start", "a", 93), t0) {
		t.Fatal("unwanted TG counted")
	}
	if tr.Handle(lh("Session-Start", "", 91), t0) {
		t.Fatal("call without session id counted")
	}
	if tr.Handle([]byte("not json"), t0) || tr.Handle(lh("Session-Bogus", "z", 91), t0) {
		t.Fatal("junk counted")
	}
	for _, tg := range []int64{8, 9, 4000, 9990} {
		if Followable(tg) || tr.Handle(lh("Session-Start", "x", tg), t0) {
			t.Fatalf("TG %d followed", tg)
		}
	}
	if !Followable(91) || Followable(0) {
		t.Fatal("Followable")
	}
	eq(t, tr)
}

func TestTrackerExpire(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{91})
	tr.Handle(lh("Session-Start", "a", 91), t0)
	if tr.Expire(t0.Add(Expire - time.Second)) {
		t.Fatal("expired early")
	}
	tr.Handle(lh("Session-Update", "a", 91), t0.Add(10*time.Second))
	if tr.Expire(t0.Add(10*time.Second + Expire - time.Second)) {
		t.Fatal("update did not extend")
	}
	if !tr.Expire(t0.Add(10*time.Second + Expire)) {
		t.Fatal("did not expire")
	}
	eq(t, tr)
}

func TestTrackerSetWantDropsSessions(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{91, 262})
	tr.Handle(lh("Session-Start", "a", 91), t0)
	tr.Handle(lh("Session-Start", "b", 262), t0)
	if !tr.SetWant([]int64{262}) {
		t.Fatal("dropping 91 did not report a change")
	}
	eq(t, tr, 262)
	if tr.SetWant([]int64{262, 310}) {
		t.Fatal("adding an idle TG reported a change")
	}
}

func TestTrackerActiveSortedDeduplicated(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{3100, 91, 262})
	tr.Handle(lh("Session-Start", "a", 3100), t0)
	tr.Handle(lh("Session-Start", "b", 91), t0)
	tr.Handle(lh("Session-Start", "c", 91), t0)
	tr.Handle(lh("Session-Start", "d", 262), t0)
	eq(t, tr, 91, 262, 3100)
	tr.Handle(lh("Session-Stop", "b", 91), t0)
	eq(t, tr, 91, 262, 3100) // c still talks on 91
}

func TestTrackerClear(t *testing.T) {
	tr := NewTracker()
	tr.SetWant([]int64{91})
	if tr.Clear() {
		t.Fatal("clearing nothing reported a change")
	}
	tr.Handle(lh("Session-Start", "a", 91), t0)
	if !tr.Clear() {
		t.Fatal("Clear did not report a change")
	}
	eq(t, tr)
}

func TestFeedStateFollowedAndActive(t *testing.T) {
	var got []State
	f := NewFeed("t", func(s State) { got = append(got, s) })
	f.SetWant([]int64{91, 262})
	if len(got) != 0 {
		t.Fatalf("state reported before joining: %v", got)
	}
	f.apply(func() { f.joined = []int64{91, 262} })
	f.message([]byte(`["mqtt",{"topic":"LH","payload":` + fmt.Sprintf("%q", lh("Session-Start", "a", 91)) + `}]`))
	f.SetWant([]int64{91}) // 262 dropped before the rejoin: no longer followed
	want := []State{
		{Followed: []int64{91, 262}, Active: []int64{}},
		{Followed: []int64{91, 262}, Active: []int64{91}},
		{Followed: []int64{91}, Active: []int64{91}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].equal(want[i]) {
			t.Fatalf("report %d = %v, want %v", i, got[i], want[i])
		}
	}
	f.apply(func() { f.t.Clear(); f.joined = nil })
	if last := got[len(got)-1]; len(last.Followed) != 0 || len(last.Active) != 0 || last.Followed == nil {
		t.Fatalf("after loss: %v", last)
	}
}
