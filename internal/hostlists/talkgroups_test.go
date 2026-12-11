package hostlists

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const bmJSON = `{"91":"World-wide","93":"North America","3100":"USA","0":"zero","99999999":"too big","x":"bad","7":"","2":{"name":"Cluster"}}`

const tgifJSON = `[{"id":"91","name":"Worldwide","website":" ","description":"c29tZQ=="},{"id":93,"Name":" North America "},{"Id":"3100","name":"USA"},{"id":"91","name":"Dup"},{"id":"abc","name":"bad"},{"id":"5"}]`

func names(items []Item) string {
	var b []string
	for _, it := range items {
		b = append(b, it.Value+"="+it.Name)
	}
	return strings.Join(b, ",")
}

func TestParseTalkgroups(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"bm", bmJSON, "2=Cluster,91=World-wide,93=North America,3100=USA"},
		{"tgif", tgifJSON, "91=Worldwide,93=North America,3100=USA"},
		{"wrapped", `{"talkgroups":[{"id":"9","name":"Local"}]}`, "9=Local"},
		{"bom", "\xef\xbb\xbf" + `{"9":"Local"}`, "9=Local"},
		{"junk", `not json`, ""},
		{"empty", `[]`, ""},
		{"scalars", `"x"`, ""},
	} {
		if got := names(ParseTalkgroups([]byte(c.in))); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := ParseTalkgroups([]byte(`{"1":"` + strings.Repeat("é", 200) + `"}`)); len([]rune(got[0].Name)) != 64 {
		t.Errorf("name not cut: %d", len([]rune(got[0].Name)))
	}
}

func TestTGNameLookup(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	l, err := load(ModeBMTG, []byte(bmJSON))
	if err != nil {
		t.Fatal(err)
	}
	m.lists[ModeBMTG] = l
	for _, c := range []struct{ net, tg, want string }{
		{"bm", "91", "World-wide"}, {"BM", " 091 ", "World-wide"}, {"brandmeister", "3100", "USA"},
		{"bm", "92", ""}, {"bm", "", ""}, {"tgif", "91", ""}, {"dmr", "91", ""}, {"bm", "9x", ""},
	} {
		if got := m.TGName(c.net, c.tg); got != c.want {
			t.Errorf("TGName(%q, %q) = %q, want %q", c.net, c.tg, got, c.want)
		}
	}
}

func tgServer(t *testing.T, bm, tgif *atomic.Value, hits *int32) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		v := bm
		if strings.HasSuffix(r.URL.Path, "/tgif") {
			v = tgif
		}
		s, _ := v.Load().(string)
		if s == "FAIL" {
			http.Error(w, "down", 500)
			return
		}
		w.Write([]byte(s))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestTGRefreshKeepsLastGoodCopy(t *testing.T) {
	var bm, tgif atomic.Value
	var hits int32
	bm.Store(bmJSON)
	tgif.Store(tgifJSON)
	ts := tgServer(t, &bm, &tgif, &hits)
	dir := filepath.Join(t.TempDir(), "hostlists")
	opts := Options{Dir: dir, TGURLs: map[string]string{ModeBMTG: ts.URL + "/bm", ModeTGIFTG: ts.URL + "/tgif"}}
	m := New(opts)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Only the talkgroup lists have a URL here (the host list base is the real
	// default, which these tests must not reach): fetch them directly.
	for _, mode := range []string{ModeBMTG, ModeTGIFTG} {
		if err := m.fetch(context.Background(), mode, true); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
	}
	if m.TGName("bm", "91") != "World-wide" || m.TGName("tgif", "91") != "Worldwide" {
		t.Fatalf("names: %q %q", m.TGName("bm", "91"), m.TGName("tgif", "91"))
	}
	if _, err := os.Stat(filepath.Join(dir, "BM_Talkgroups.json")); err != nil {
		t.Fatal(err)
	}
	// A failing server, then garbage: the old copy stays, in memory and on disk.
	for _, bad := range []string{"FAIL", `{"nothing":1}`} {
		bm.Store(bad)
		if err := m.fetch(context.Background(), ModeBMTG, true); err == nil {
			t.Fatalf("%q: no error", bad)
		}
		if m.TGName("bm", "91") != "World-wide" {
			t.Fatalf("%q: lost the list", bad)
		}
	}
	m2 := New(opts)
	m2.Load()
	if m2.TGName("bm", "3100") != "USA" {
		t.Fatal("not on disk")
	}
	st := m2.Status()
	if st.Lists[ModeBMTG].Entries != 4 || st.Lists[ModeTGIFTG].Entries != 3 {
		t.Fatalf("status %+v", st.Lists)
	}
}

func TestTGRefreshFailureDoesNotFailRefresh(t *testing.T) {
	var bm, tgif atomic.Value
	var hits int32
	bm.Store("FAIL")
	tgif.Store(tgifJSON)
	ts := tgServer(t, &bm, &tgif, &hits)
	listBase := httptest.NewServer(http.NotFoundHandler())
	defer listBase.Close()
	m := New(Options{Dir: t.TempDir(), Settings: setting(listBase.URL),
		TGURLs: map[string]string{ModeBMTG: ts.URL + "/bm", ModeTGIFTG: ts.URL + "/tgif"}})
	_ = m.refresh(context.Background(), true) // the host list files 404
	st := m.Status()
	if st.Lists[ModeBMTG].Error == "" || st.Lists[ModeTGIFTG].Error != "" || st.Lists[ModeTGIFTG].Entries != 3 {
		t.Fatalf("status %+v", st.Lists)
	}
	if m.missing() == false {
		t.Fatal("the core lists are missing")
	}
}

type setting string

func (s setting) GetSetting(k string) (string, error) {
	if k == SettingBaseURL {
		return string(s), nil
	}
	return "", nil
}

func TestTGSkippedWhenBaseOverridden(t *testing.T) {
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if strings.Contains(r.URL.Path, "Talkgroups") {
			t.Errorf("fetched %s", r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: setting(ts.URL)})
	_ = m.refresh(context.Background(), true)
	if atomic.LoadInt32(&hits) != int32(len(Modes)) {
		t.Fatalf("hits %d", hits)
	}
}

func TestTGSizeBound(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"1":"`))
		w.Write([]byte(strings.Repeat("a", MaxFile+10)))
		w.Write([]byte(`"}`))
	}))
	defer big.Close()
	m := New(Options{Dir: t.TempDir(), TGURLs: map[string]string{ModeBMTG: big.URL}})
	if err := m.fetch(context.Background(), ModeBMTG, true); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("err %v", err)
	}
	if m.TGName("bm", "1") != "" {
		t.Fatal("oversized list was kept")
	}
}

func TestTGFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	f := NewTGFiles(dir)
	f.now = func() time.Time { return now }
	if f.Name("bm", "91") != "" {
		t.Fatal("name without a file")
	}
	p := filepath.Join(dir, "BM_Talkgroups.json")
	if err := os.WriteFile(p, []byte(bmJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := f.Name("bm", "91"); got != "World-wide" {
		t.Fatalf("got %q", got)
	}
	if f.Name("tgif", "91") != "" || f.Name("echolink", "91") != "" {
		t.Fatal("wrong network")
	}
	// A changed file is picked up after the check interval, not before.
	if err := os.WriteFile(p, []byte(`{"91":"Worldwide changed"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := f.Name("bm", "91"); got != "World-wide" {
		t.Fatalf("early re-read: %q", got)
	}
	now = now.Add(2 * time.Minute)
	if got := f.Name("bm", "91"); got != "Worldwide changed" {
		t.Fatalf("got %q", got)
	}
	var nilFiles *TGFiles
	if nilFiles.Name("bm", "91") != "" {
		t.Fatal("nil reader")
	}
}
