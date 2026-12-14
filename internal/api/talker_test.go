package api_test

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/hostlists"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/nowcalling"
	"github.com/w1jar/nodespot/internal/radioid"
)

// fakeRadioID is a radioid.net list on disk with two placeholder users.
func fakeRadioID(t *testing.T) *radioid.Manager {
	t.Helper()
	dir := t.TempDir()
	csv := radioid.Header + "\n" +
		"1234567,N0CALL,Pat,Example,Springfield,ST,United States\n" +
		"1234568,N1CALL,Sam,Example,Exampleton,ON,Canada\n"
	if err := os.WriteFile(filepath.Join(dir, radioid.FileName), []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	g := radioid.New(radioid.Options{Dir: dir, Logger: log.New(io.Discard, "", 0)})
	g.Load()
	if _, ok := g.ByID(1234568); !ok {
		t.Fatal("the fake list did not load")
	}
	return g
}

func talkerOf(n api.NodeJSON) *mode.Talker {
	if n.Mode == nil {
		return nil
	}
	return n.Mode.Talker
}

func TestTalkerLookup(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{radioid: fakeRadioID(t)})
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "bm", "target": "91"}, nil); c != 200 {
		t.Fatalf("select bm: %d", c)
	}
	f := e.fake(mode.BM)

	// Only the DMR ID: the callsign, name and place come from the list.
	f.KeyTalker(mode.Talker{ID: 1234568, Target: "91"})
	n := e.waitNode("the talker", func(n api.NodeJSON) bool { return talkerOf(n) != nil && talkerOf(n).ID == 1234568 })
	if tk := talkerOf(n); tk.Callsign != "N1CALL" || tk.Name != "Sam Example" || tk.Place != "Exampleton, ON, Canada" {
		t.Fatalf("resolved talker: %+v", tk)
	}
	// What the network sent is kept.
	f.KeyTalker(mode.Talker{ID: 1234567, Callsign: "N0CALL", Name: "Radio Name", Target: "91"})
	n = e.waitNode("the second talker", func(n api.NodeJSON) bool { return talkerOf(n) != nil && talkerOf(n).ID == 1234567 })
	if tk := talkerOf(n); tk.Name != "Radio Name" || tk.Place != "Springfield, ST, United States" {
		t.Fatalf("partly sent talker: %+v", tk)
	}
	// An unknown ID stays as it is (the UI shows "ID …").
	f.KeyTalker(mode.Talker{ID: 7654321, Target: "91"})
	n = e.waitNode("the unknown talker", func(n api.NodeJSON) bool { return talkerOf(n) != nil && talkerOf(n).ID == 7654321 })
	if tk := talkerOf(n); tk.Callsign != "" || tk.Name != "" || tk.Place != "" {
		t.Fatalf("unknown ID: %+v", tk)
	}
	time.Sleep(nowcalling.MinDuration + 50*time.Millisecond)
	f.Unkey()

	// The last-heard list: the ID-only call has the person filled in.
	var l []mode.Heard
	deadline := time.Now().Add(5 * time.Second)
	var row *mode.Heard
	for row == nil && time.Now().Before(deadline) {
		e.do("admin", "GET", "/api/heard?limit=10", nil, &l)
		for i := range l {
			if l[i].ID == 1234568 {
				row = &l[i]
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if row == nil || row.Callsign != "N1CALL" || row.Name != "Sam Example" || row.Place != "Exampleton, ON, Canada" {
		t.Fatalf("heard row: %+v (%+v)", row, l)
	}
	for _, h := range l {
		if h.ID == 7654321 && (h.Callsign != "" || h.Name != "") {
			t.Fatalf("unknown heard row: %+v", h)
		}
	}

	// AllStar is never looked up, even for a callsign the list knows.
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "allstar", "target": "2000"}, nil); c != 200 {
		t.Fatalf("select allstar: %d", c)
	}
	e.fake(mode.AllStar).Key("N1CALL")
	n = e.waitNode("the AllStar talker", func(n api.NodeJSON) bool { return n.Active == mode.AllStar && talkerOf(n) != nil })
	if tk := talkerOf(n); tk.Callsign != "N1CALL" || tk.Name != "" || tk.Place != "" {
		t.Fatalf("AllStar talker: %+v", tk)
	}
	time.Sleep(nowcalling.MinDuration + 50*time.Millisecond)
	e.fake(mode.AllStar).Unkey()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		e.do("admin", "GET", "/api/heard?limit=10", nil, &l)
		if len(l) > 0 && l[0].Mode == mode.AllStar && !l[0].End.IsZero() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(l) == 0 || l[0].Mode != mode.AllStar || l[0].Name != "" || l[0].Place != "" {
		t.Fatalf("AllStar heard row: %+v", l)
	}
}

// An RF talker (a handheld on the modem) is resolved by its DMR ID like a
// network talker, and keeps its via-RF marker and slot in the node status
// and in the last-heard list.
func TestTalkerViaRF(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{radioid: fakeRadioID(t)})
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "bm", "target": "91"}, nil); c != 200 {
		t.Fatalf("select bm: %d", c)
	}
	f := e.fake(mode.BM)
	f.KeyTalker(mode.Talker{ID: 1234568, Target: "91", Via: "rf", Slot: 2})
	n := e.waitNode("the RF talker", func(n api.NodeJSON) bool { return talkerOf(n) != nil && talkerOf(n).ID == 1234568 })
	if tk := talkerOf(n); tk.Callsign != "N1CALL" || tk.Via != "rf" || tk.Slot != 2 {
		t.Fatalf("RF talker: %+v", tk)
	}
	time.Sleep(nowcalling.MinDuration + 50*time.Millisecond)
	f.Unkey()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var l []mode.Heard
		e.do("admin", "GET", "/api/heard?limit=10", nil, &l)
		if len(l) > 0 && l[0].ID == 1234568 && l[0].Callsign == "N1CALL" {
			if l[0].Via != "rf" || l[0].Slot != 2 {
				t.Fatalf("heard row: %+v", l[0])
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no RF row in the last-heard list")
}

// A DMR+ or TGIF call arrives with the DMR ID and no callsign (the talker
// has Callsign ""): "Now calling" and the node status get the callsign from
// the radioid.net list instead of showing the digits.
func TestNowCallingCallsignFromID(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{radioid: fakeRadioID(t)})
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "bm", "target": "91"}, nil); c != 200 {
		t.Fatalf("select bm: %d", c)
	}
	e.fake(mode.BM).KeyTalker(mode.Talker{ID: 1234568, Target: "91"})
	n := e.waitNode("the talker", func(n api.NodeJSON) bool { return talkerOf(n) != nil && talkerOf(n).ID == 1234568 })
	if tk := talkerOf(n); tk.Callsign != "N1CALL" {
		t.Fatalf("talker %+v", tk)
	}
}

// A talkgroup is named by the downloaded list when no favorite names it; a
// favorite wins.
func TestNowCallingTalkgroupName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "BM_Talkgroups.json"), []byte(`{"91":"World-wide","93":"North America","94":"Asia"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	hl := hostlists.New(hostlists.Options{Dir: dir})
	hl.Load()
	e := newEnv(t, opts{hostlists: hl})
	if c := e.do("admin", "POST", "/api/favorites", map[string]string{"mode": "bm", "target": "93", "label": "My NA"}, nil); c != 201 {
		t.Fatalf("favorite: %d", c)
	}
	// A favorite saved without a label is named by the list too.
	var fav api.FavoriteJSON
	if c := e.do("admin", "POST", "/api/favorites", map[string]string{"mode": "bm", "target": "94"}, &fav); c != 201 || fav.Label != "Asia" {
		t.Fatalf("default label: %d %+v", c, fav)
	}
	if c := e.do("admin", "POST", "/api/favorites", map[string]string{"mode": "bm", "target": "7777"}, &fav); c != 201 || fav.Label != "7777" {
		t.Fatalf("unknown label: %d %+v", c, fav)
	}
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "bm", "target": "91"}, nil); c != 200 {
		t.Fatalf("select bm: %d", c)
	}
	f := e.fake(mode.BM)
	for _, c := range []struct{ tg, want string }{{"91", "World-wide"}, {"93", "My NA"}, {"3100", ""}} {
		f.KeyTalker(mode.Talker{ID: 7654321, Target: c.tg})
		var nc nowcalling.Snapshot
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			// A fresh snapshot each time: decoding into the last one would
			// keep its omitted fields (the previous call's targetName).
			nc = nowcalling.Snapshot{}
			e.do("admin", "GET", "/api/nowcalling", nil, &nc)
			if nc.Current != nil && nc.Current.Target == c.tg {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if nc.Current == nil || nc.Current.Target != c.tg || nc.Current.TargetName != c.want {
			t.Fatalf("TG %s: %+v, want name %q", c.tg, nc.Current, c.want)
		}
		time.Sleep(nowcalling.MinDuration + 50*time.Millisecond)
		f.Unkey()
	}
}
