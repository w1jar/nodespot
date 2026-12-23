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
	"unicode/utf8"
)

func TestParseXLX(t *testing.T) {
	items := ParseXLX(fixture(t, "XLX_Reflectors.xml"))
	if len(items) != 3 || items[0].Value != "XLX307" || items[0].Name != "USA, Ohio - XRF307 replacement" || items[0].Address != "192.0.2.51" || items[0].Detail != "" || items[2].Name != "Testland" {
		t.Fatalf("%+v", items)
	}
	one := func(country, comment string) Item {
		t.Helper()
		l := ParseXLX([]byte("<reflector><name>XLX001</name><lastip>192.0.2.1</lastip><country>" + country + "</country><comment>" + comment + "</comment></reflector>"))
		if len(l) != 1 {
			t.Fatalf("%q %q: %+v", country, comment, l)
		}
		return l[0]
	}
	for _, c := range [][3]string{
		{"Germany", "Germany, Celle", "Germany, Celle"},
		{"", "Only a comment", "Only a comment"},
		{"A &amp; B", "&lt;b&gt;x&lt;/b&gt;", "A & B, <b>x</b>"}, // text: the page escapes it
		{"Two\n   lines", "a\x00b\u202ec\u200bd", "Two lines, abcd"},
		{"Türkiye", "日本", "Türkiye, 日本"},
	} {
		if it := one(c[0], c[1]); it.Name != c[2] {
			t.Errorf("%q %q: %q, want %q", c[0], c[1], it.Name, c[2])
		}
	}
	long := one("USA", strings.Repeat("wörd ", 80))
	if n := utf8.RuneCountInString(long.Name); n > maxDStarName || !strings.HasSuffix(long.Name, "wörd…") || !strings.HasPrefix(long.Detail, "USA, wörd") {
		t.Errorf("long: %d %q %q", n, long.Name, long.Detail)
	}
	for _, s := range []string{"", "<reflector>", "<html><body>Error</body></html>", "<reflector><name>XLX001</name></reflector>"} {
		if l := ParseXLX([]byte(s)); len(l) != 0 {
			t.Errorf("%q: %+v", s, l)
		}
	}
}

func TestDStarNames(t *testing.T) {
	var body atomic.Value
	body.Store(string(fixture(t, "XLX_Reflectors.xml")))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if s := body.Load().(string); s != "FAIL" {
			_, _ = w.Write([]byte(s))
			return
		}
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer ts.Close()
	dir := t.TempDir()
	for mode, text := range map[string]string{
		ModeDPlus:  "REF001\t192.0.2.1\n",
		ModeDExtra: "XRF307\t192.0.2.51\nXRF050\t192.0.2.7\n",
		ModeDCS:    "DCS307\t192.0.2.51\nXLX307\t192.0.2.51\nXLX001\t192.0.2.99\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, files[mode]), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := New(Options{Dir: dir, TGURLs: map[string]string{ModeXLX: ts.URL}})
	m.Load()
	name := func(v string) string {
		t.Helper()
		r, ok := m.Resolve("dstar", v)
		it, ok2 := LookupFile(dir, ModeDStar, v)
		if !ok || !ok2 || r.Name != it.Name || r.Host != it.Address {
			t.Fatalf("%s: %+v %v, file %+v %v", v, r, ok, it, ok2)
		}
		return r.Name
	}
	before, err := m.Get(ModeDCS)
	if err != nil || name("XLX307 B") != "" {
		t.Fatalf("a name without the directory: %+v %v", before, err)
	}
	if err := m.fetch(context.Background(), ModeXLX, false); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		// By number and address: XRF050 has the number of XLX050 at another
		// address, REF001 that of XLX001.
		for v, want := range map[string]string{
			"XLX307 B": "USA, Ohio - XRF307 replacement", "XRF307 A": "USA, Ohio - XRF307 replacement", "DCS307 C": "USA, Ohio - XRF307 replacement",
			"XLX001 A": "Testland, Not REF001: another address", "REF001 C": "", "XRF050 A": "",
		} {
			if got := name(v); got != want {
				t.Errorf("%s: %q, want %q", v, got, want)
			}
		}
	}
	check()
	after, err := m.Get(ModeDCS)
	if err != nil || after.ETag == before.ETag || after.Items[1].Name == "" || len(after.Items) != len(before.Items) {
		t.Fatalf("list %+v %v", after, err)
	}
	// A failed download, or a page that is not the directory, keeps the names.
	for _, bad := range []string{"FAIL", "<html>moved</html>"} {
		body.Store(bad)
		if err := m.fetch(context.Background(), ModeXLX, false); err == nil {
			t.Errorf("%q: no error", bad)
		}
		check()
	}
	if (&Manager{o: Options{Settings: setting("http://mirror.example.net/")}}).tgURL(ModeXLX) != "" {
		t.Error("downloaded although the lists come from a mirror")
	}
}
