package hostlists

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseIPSC3Directory(t *testing.T) {
	servers := ParseIPSC3Directory(readTestdata(t, "ipsc3_directory.json"))
	if len(servers) != 3 {
		t.Fatalf("servers %+v", servers)
	}
	vk, uk, nw := servers[0], servers[1], servers[2]
	if vk.ID != "ipsc3-vkdmr" || vk.Name != "VKDMR" || uk.Name != "UK" {
		t.Errorf("ids/names %q %q %q", vk.ID, vk.Name, uk.Name)
	}
	// The directory's host name, then the built-in addresses (HAMNET), no repeats, no passwords kept.
	if got := strings.Join(vk.Hosts, ","); got != "ipsc3.vkdmr.com,44.136.160.146" {
		t.Errorf("vk hosts %q", got)
	}
	if got := strings.Join(uk.Hosts, ","); got != "uk.ipsc3.net,172.237.116.153" {
		t.Errorf("uk hosts %q", got)
	}
	// A server the program does not know: name from the ID, hosts lower case.
	if nw.Name != "NEWNET" || strings.Join(nw.Hosts, ",") != "new.example.org,192.0.2.7" {
		t.Errorf("new server %+v", nw)
	}
	if len(nw.Talkgroups) != 1 || nw.Talkgroups[0].TG != 9 || nw.Talkgroups[0].Slot != 2 {
		t.Errorf("new talkgroups (tg 0 is dropped): %+v", nw.Talkgroups)
	}
	// Sorted by number; static and listen_only mapped; no timeout without the view.
	var tgs []uint32
	for _, tg := range vk.Talkgroups {
		tgs = append(tgs, tg.TG)
		if tg.CampTimeout != 0 {
			t.Errorf("tg %d has a timeout", tg.TG)
		}
	}
	if len(tgs) != 5 || tgs[0] != 1 || tgs[4] != 530 {
		t.Errorf("order %v", tgs)
	}
	if c, ok := vk.Talkgroup(505); !ok || !c.Static || c.ListenOnly || c.Name != "VKDMR Call Channel" || c.Slot != 1 && c.Slot != 2 {
		t.Errorf("505 %+v", c)
	}
	if c, _ := vk.Talkgroup(530); !c.ListenOnly || c.Static {
		t.Errorf("530 %+v", c)
	}
	if c, _ := vk.Talkgroup(5); c.ListenOnly {
		t.Errorf("local_only is not listen only: %+v", c)
	}
	for _, bad := range []string{"", "not json", `{"servers":[]}`, `{"servers":[{"id":"","hostname":"x"}]}`, `{"servers":[{"id":"a"}]}`} {
		if got := ParseIPSC3Directory([]byte(bad)); len(got) != 0 {
			t.Errorf("%q: %+v", bad, got)
		}
	}
}

func TestParseIPSC3View(t *testing.T) {
	v, err := ParseIPSC3View(readTestdata(t, "ipsc3_view.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := ParseIPSC3Directory(readTestdata(t, "ipsc3_directory.json"))[0]
	v.Apply(&s)
	for tg, want := range map[uint32]int{1: 90, 5: 300, 505: 90, 530: 90} {
		if c, _ := s.Talkgroup(tg); c.CampTimeout != want {
			t.Errorf("tg %d timeout %d, want %d", tg, c.CampTimeout, want)
		}
	}
	if !v.ListenOnly[530] || v.ListenOnly[1] {
		t.Errorf("listen only %v", v.ListenOnly)
	}
	if _, err := ParseIPSC3View([]byte("<html>")); err == nil {
		t.Error("junk accepted")
	}
	// A view's listen_only marks a talkgroup the directory does not.
	s2 := mode.IPSC3Server{Talkgroups: []mode.IPSC3Talkgroup{{TG: 7}}}
	IPSC3View{ListenOnly: map[uint32]bool{7: true}}.Apply(&s2)
	if !s2.Talkgroups[0].ListenOnly {
		t.Error("view listen_only ignored")
	}
}

// ipsc3Servers serves the directory and a view per host; a host in failViews answers 500.
func ipsc3Test(t *testing.T, failViews map[string]bool) (*httptest.Server, Options) {
	t.Helper()
	dirData, viewData := readTestdata(t, "ipsc3_directory.json"), readTestdata(t, "ipsc3_view.json")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/dir":
			w.Write(dirData)
		case strings.HasPrefix(r.URL.Path, "/view/"):
			if failViews[strings.TrimPrefix(r.URL.Path, "/view/")] {
				http.Error(w, "down", 500)
				return
			}
			w.Write(viewData)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, Options{
		Dir:          filepath.Join(t.TempDir(), "hostlists"),
		TGURLs:       map[string]string{ModeIPSC3: ts.URL + "/dir"},
		IPSC3ViewURL: func(host string) string { return ts.URL + "/view/" + host },
	}
}

func TestIPSC3Fetch(t *testing.T) {
	_, opts := ipsc3Test(t, map[string]bool{"uk.ipsc3.net": true})
	m := New(opts)
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.fetch(context.Background(), ModeIPSC3, true); err != nil {
		t.Fatal(err)
	}
	// The failing view leaves UK's timeouts 0; the others have them.
	s, ok := m.IPSC3Server("IPSC3.VKDMR.COM")
	if !ok || s.CampTimeout(5) != 300*time.Second || s.CampTimeout(505) != 90*time.Second {
		t.Fatalf("vk %+v %v", s, ok)
	}
	if uk, ok := m.IPSC3Server("172.237.116.153"); !ok || uk.CampTimeout(5) != 0 || len(uk.Talkgroups) != 5 {
		t.Fatalf("uk %+v %v", uk, ok)
	}
	if _, ok := m.IPSC3Server("example.com"); ok {
		t.Fatal("unknown host found")
	}
	// The compact file is on disk and the node's lookup reads it.
	b, err := os.ReadFile(filepath.Join(opts.Dir, "IPSC3_Servers.json"))
	if err != nil || strings.Contains(string(b), "\n") || strings.Contains(string(b), "passw0rd") {
		t.Fatalf("file %v %q", err, b)
	}
	var onDisk []mode.IPSC3Server
	if json.Unmarshal(b, &onDisk) != nil || len(onDisk) != 3 {
		t.Fatalf("file content %s", b)
	}
	if f, ok := IPSC3ServerFile(opts.Dir, "44.136.160.146"); !ok || f.ID != "ipsc3-vkdmr" || f.CampTimeout(5) != 300*time.Second {
		t.Fatalf("file lookup %+v %v", f, ok)
	}
	if st := m.Status().Lists[ModeIPSC3]; st.Entries != 3 || st.Error != "" || st.Updated == "" {
		t.Fatalf("status %+v", st)
	}
	// Restarted: loaded from disk.
	m2 := New(opts)
	m2.Load()
	if s, ok := m2.IPSC3Server("ipsc3.vkdmr.com"); !ok || s.CampTimeout(5) != 300*time.Second {
		t.Fatal("not loaded from disk")
	}
}

func TestIPSC3ViewFailureKeepsOldTimeouts(t *testing.T) {
	fail := map[string]bool{}
	_, opts := ipsc3Test(t, fail)
	m := New(opts)
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.fetch(context.Background(), ModeIPSC3, true); err != nil {
		t.Fatal(err)
	}
	fail["ipsc3.vkdmr.com"] = true
	if err := m.fetch(context.Background(), ModeIPSC3, true); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.IPSC3Server("ipsc3.vkdmr.com"); s.CampTimeout(5) != 300*time.Second {
		t.Fatalf("timeout lost: %+v", s)
	}
}

func TestIPSC3DirectoryFailureKeepsLastGoodCopy(t *testing.T) {
	var down bool
	dirData, viewData := readTestdata(t, "ipsc3_directory.json"), readTestdata(t, "ipsc3_view.json")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			http.Error(w, "down", 500)
			return
		}
		if r.URL.Path == "/dir" {
			w.Write(dirData)
		} else {
			w.Write(viewData)
		}
	}))
	defer ts.Close()
	opts := Options{Dir: t.TempDir(), TGURLs: map[string]string{ModeIPSC3: ts.URL + "/dir"}, IPSC3ViewURL: func(h string) string { return ts.URL + "/v/" + h }}
	m := New(opts)
	if err := m.fetch(context.Background(), ModeIPSC3, true); err != nil {
		t.Fatal(err)
	}
	down = true
	if err := m.fetch(context.Background(), ModeIPSC3, true); err == nil {
		t.Fatal("no error")
	}
	if _, ok := m.IPSC3Server("ipsc3.vkdmr.com"); !ok {
		t.Fatal("lost the list")
	}
	if _, ok := IPSC3ServerFile(opts.Dir, "ipsc3.vkdmr.com"); !ok {
		t.Fatal("lost the file")
	}
}

func TestIPSC3RefreshIsOptional(t *testing.T) {
	// The directory is down: refresh reports only the core lists, and the status carries the error.
	ts := httptest.NewServer(http.NotFoundHandler())
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: setting(ts.URL), TGURLs: map[string]string{ModeIPSC3: ts.URL + "/dir"}})
	_ = m.refresh(context.Background(), true)
	if st := m.Status().Lists[ModeIPSC3]; st.Error == "" || st.Entries != 0 {
		t.Fatalf("status %+v", st)
	}
	// Only the core lists make a refresh fail.
	m2 := New(Options{Dir: t.TempDir(), Settings: setting(ts.URL)})
	if err := m2.refreshModes(context.Background(), true, []string{ModeIPSC3}); err != nil {
		t.Fatalf("ipsc3 alone failed the refresh: %v", err)
	}
}

func TestIPSC3SkippedWhenBaseOverridden(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "ipsc3") || strings.Contains(r.URL.Path, "IPSC3") {
			t.Errorf("fetched %s", r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	m := New(Options{Dir: t.TempDir(), Settings: setting(ts.URL)})
	_ = m.refresh(context.Background(), true)
	if m.tgURL(ModeIPSC3) != "" {
		t.Fatal("url with an overridden base")
	}
}

func TestIPSC3SizeBound(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"servers":[]}` + strings.Repeat(" ", MaxFile+10)))
	}))
	defer big.Close()
	m := New(Options{Dir: t.TempDir(), TGURLs: map[string]string{ModeIPSC3: big.URL}})
	if err := m.fetch(context.Background(), ModeIPSC3, true); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("err %v", err)
	}
}

func TestIPSC3ServerFile(t *testing.T) {
	dir := t.TempDir()
	if _, ok := IPSC3ServerFile(dir, "ipsc3.vkdmr.com"); ok {
		t.Fatal("found without a file")
	}
	if IPSC3ServersFile(dir) != nil {
		t.Fatal("servers without a file")
	}
	p := filepath.Join(dir, "IPSC3_Servers.json")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`[{"id":"ipsc3-vkdmr","name":"VKDMR","hosts":["ipsc3.vkdmr.com","44.136.160.146"],"talkgroups":[{"tg":505,"static":true}]},{"id":"x","hosts":[]}]`)
	for _, c := range []struct {
		host string
		ok   bool
	}{
		{"ipsc3.vkdmr.com", true}, {"IPSC3.VKDMR.COM", true}, {" ipsc3.vkdmr.com. ", true}, {"44.136.160.146", true},
		{"44.136.160.147", false}, {"", false}, {"x", false},
	} {
		s, ok := IPSC3ServerFile(dir, c.host)
		if ok != c.ok || ok && len(s.Statics()) != 1 {
			t.Errorf("%q: %+v %v", c.host, s, ok)
		}
	}
	// A changed file (other size) is re-read; an unusable one gives nothing.
	write(`[{"id":"ipsc3-vkdmr","name":"VKDMR","hosts":["new.example"]}]`)
	if _, ok := IPSC3ServerFile(dir, "ipsc3.vkdmr.com"); ok {
		t.Error("old content cached")
	}
	if _, ok := IPSC3ServerFile(dir, "new.example"); !ok {
		t.Error("new content not read")
	}
	write(`junk`)
	if _, ok := IPSC3ServerFile(dir, "new.example"); ok {
		t.Error("junk accepted")
	}
	os.Remove(p)
	if _, ok := IPSC3ServerFile(dir, "new.example"); ok {
		t.Error("removed file cached")
	}
}

// A server's view is fetched only from a public DNS name.
func TestIPSC3ViewHost(t *testing.T) {
	for h, want := range map[string]bool{
		"ipsc3.vkdmr.com": true, "zl.ipsc3.net": true,
		"44.136.160.146": false, "::1": false, "localhost": false, "box.local": false, "a.localhost": false, "x.internal": false, "h:80": false,
	} {
		if got := viewHost(h); got != want {
			t.Errorf("%q: %t, want %t", h, got, want)
		}
	}
}
