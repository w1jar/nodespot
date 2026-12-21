package api_test

import (
	"time"

	"github.com/w1jar/nodespot/internal/api"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/hostlists"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// baseSetting is a Settings that points the downloader at a test server.
type baseSetting string

func (b baseSetting) GetSetting(k string) (string, error) {
	if k == hostlists.SettingBaseURL {
		return string(b), nil
	}
	return "", nil
}

const (
	dmrFile = "# test\nBM_3104_United_States 192.0.2.10 passw0rd 62031\nBM_2001_Test_Land 192.0.2.11 passw0rd 62031\nTGIF_Network 192.0.2.12 passw0rd 62031\nOther_Master 192.0.2.13 secret 55555\nIPSC3_US 62.146.230.148 passw0rd 55555\nIPSC3_UK uk.ipsc3.net passw0rd 62031\n"
	ysfFile = "00001;Test Room;Test;192.0.2.20;42000;000\n"
)

func hostListsEnv(t *testing.T, fail bool) *env {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case fail:
			http.Error(w, "gone", http.StatusInternalServerError)
		case strings.HasSuffix(r.URL.Path, "DMR_Hosts.txt"):
			w.Write([]byte(dmrFile))
		case strings.HasSuffix(r.URL.Path, "YSF_Hosts.txt"):
			w.Write([]byte(ysfFile))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	hl := hostlists.New(hostlists.Options{Dir: filepath.Join(t.TempDir(), "hostlists"), Settings: baseSetting(ts.URL)})
	return newEnv(t, opts{hostlists: hl})
}

type statusDoc struct {
	Busy       bool                            `json:"busy"`
	NextManual string                          `json:"nextManual"`
	Lists      map[string]hostlists.ListStatus `json:"lists"`
	Nodelist   *struct {
		Count int     `json:"count"`
		Error *string `json:"error"`
	} `json:"nodelist"`
}

func TestHostListsStatusAndRefresh(t *testing.T) {
	t.Parallel()
	e := hostListsEnv(t, false)

	var st statusDoc
	if c := e.do("admin", "GET", "/api/hostlists/status", nil, &st); c != 200 {
		t.Fatalf("status: %d", c)
	}
	if len(st.Lists) != 12 || st.Lists["dmr"].Entries != 0 || st.Nodelist == nil || st.Nodelist.Count != 4 {
		t.Fatalf("status before: %+v nodelist %+v", st, st.Nodelist)
	}

	// The DMR list is not there yet: the pickers get 503.
	if c, code := e.errCode("admin", "GET", "/api/hostlists?mode=bm", nil); c != 503 || code != "hostlists_unavailable" {
		t.Fatalf("bm before refresh: %d %q", c, code)
	}

	// Refresh: lists that download are counted, the others report their error,
	// and the node list (no URL in the test) reports its own.
	if c := e.do("admin", "POST", "/api/hostlists/refresh", nil, &st); c != 200 {
		t.Fatalf("refresh: %d", c)
	}
	if st.Lists["dmr"].Entries != 6 || st.Lists["ysf"].Entries != 1 || st.Lists["dmr"].Updated == "" || st.Lists["p25"].Error == "" {
		t.Fatalf("status after: %+v", st.Lists)
	}
	if st.NextManual == "" || st.Nodelist == nil || st.Nodelist.Error == nil || !strings.Contains(*st.Nodelist.Error, "URL") {
		t.Fatalf("next manual %q nodelist %+v", st.NextManual, st.Nodelist)
	}

	// The second manual refresh is refused with the reason.
	var er struct{ Error, Code string }
	if c := e.do("admin", "POST", "/api/hostlists/refresh", nil, &er); c != 409 || !strings.Contains(er.Error, "refreshed a moment ago") {
		t.Fatalf("second refresh: %d %+v", c, er)
	}

	// The BrandMeister and other-master pickers.
	var bm, other hostlists.List
	if c := e.do("admin", "GET", "/api/hostlists?mode=bm", nil, &bm); c != 200 || len(bm.Items) != 2 || bm.Items[0].Name != "2001 – Test Land" || bm.Items[1].Value != "192.0.2.10" || bm.Items[1].Port != 0 {
		t.Fatalf("bm: %d %+v", c, bm)
	}
	if c := e.do("admin", "GET", "/api/hostlists?mode=dmr-other", nil, &other); c != 200 || len(other.Items) != 1 || other.Items[0].Value != "192.0.2.13" || other.Items[0].Port != 55555 || other.Items[0].Password != "secret" {
		t.Fatalf("other: %d %+v", c, other)
	}

	// The IPSC3 servers are picked in an IPSC3 connection: built in, one per
	// server at its default address (host:port when the port is not 62031),
	// with its other hosts as aliases.
	var ipsc3 hostlists.List
	if c := e.do("admin", "GET", "/api/hostlists?mode=ipsc3-masters", nil, &ipsc3); c != 200 || len(ipsc3.Items) != 5 {
		t.Fatalf("ipsc3-masters: %d %+v", c, ipsc3)
	}
	if it := ipsc3.Items[0]; it.Name != "VKDMR" || it.Value != "ipsc3.vkdmr.com:55555" || it.Address != "ipsc3.vkdmr.com" || it.Port != 55555 || !slices.Equal(it.Aliases, []string{"44.136.160.146"}) {
		t.Errorf("first: %+v", it)
	}
	if it := ipsc3.Items[3]; it.Name != "IPSC3 US" || it.Value != "us.ipsc3.net" || it.Port != 0 || !slices.Equal(it.Aliases, []string{"62.146.230.148"}) {
		t.Errorf("us: %+v", it)
	}
}

// The IPSC3 master list needs no download.
func TestIPSC3MastersWithoutHostLists(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var l hostlists.List
	if c := e.do("admin", "GET", "/api/hostlists?mode=ipsc3-masters", nil, &l); c != 200 || len(l.Items) == 0 {
		t.Fatalf("ipsc3-masters: %d %+v", c, l)
	}
}

func TestHostListsRefreshFailureIsNotARefusal(t *testing.T) {
	t.Parallel()
	e := hostListsEnv(t, true)
	var st statusDoc
	if c := e.do("admin", "POST", "/api/hostlists/refresh", nil, &st); c != 200 {
		t.Fatalf("refresh: %d", c)
	}
	if st.Lists["dmr"].Error == "" || !strings.Contains(st.Lists["dmr"].Error, "HTTP 500") {
		t.Fatalf("status: %+v", st.Lists)
	}
}

func TestHostListsRequireLogin(t *testing.T) {
	t.Parallel()
	e := hostListsEnv(t, false)
	expectErr(t, e, "", "GET", "/api/hostlists/status", nil, 401, "unauthorized")
}

func TestHostListsStatusWithoutManager(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var st statusDoc
	if c := e.do("admin", "GET", "/api/hostlists/status", nil, &st); c != 200 || st.Lists == nil || len(st.Lists) != 0 {
		t.Fatalf("status: %d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/hostlists/refresh", nil, 503, "hostlists_unavailable")
}

// A connect that needs a host list with no entries is a 409 hostlist_empty
// that starts a background download; once it is there the connect works.
func TestConnectWithEmptyHostList(t *testing.T) {
	t.Parallel()
	e := hostListsEnv(t, false)
	var n api.NodeJSON
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "ysf"}, &n); c != 200 {
		t.Fatalf("select: %d", c)
	}
	var er struct{ Error, Code string }
	c := e.do("admin", "POST", "/api/connect", map[string]string{"target": "00001"}, &er)
	if c != 409 || er.Code != "hostlist_empty" || er.Error != "The YSF list hasn't downloaded yet; trying now. Try again in a moment." {
		t.Fatalf("connect: %d %+v", c, er)
	}
	// a literal host:port needs no list
	if c := e.do("admin", "POST", "/api/connect", map[string]string{"target": "192.0.2.50:42000"}, &n); c != 200 {
		t.Fatalf("host:port: %d", c)
	}
	// the background download fills the list; the admin's button is not blocked
	deadline := time.Now().Add(10 * time.Second)
	var st statusDoc
	for time.Now().Before(deadline) {
		e.do("admin", "GET", "/api/hostlists/status", nil, &st)
		if st.Lists["ysf"].Entries == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Lists["ysf"].Entries != 1 || st.NextManual != "" {
		t.Fatalf("after: %+v", st)
	}
	if c := e.do("admin", "POST", "/api/connect", map[string]string{"target": "00001"}, &n); c != 200 {
		t.Fatalf("connect after download: %d", c)
	}
}

// GET /api/ipsc3 lists the built-in servers when nothing is downloaded, and
// needs a login.
func TestIPSC3Endpoint(t *testing.T) {
	t.Parallel()
	for _, e := range []*env{hostListsEnv(t, false), newEnv(t, opts{})} {
		var out struct {
			Servers []struct {
				ID    string   `json:"id"`
				Name  string   `json:"name"`
				Hosts []string `json:"hosts"`
			} `json:"servers"`
		}
		if c := e.do("admin", "GET", "/api/ipsc3", nil, &out); c != 200 {
			t.Fatalf("ipsc3: %d", c)
		}
		if len(out.Servers) != len(mode.KnownIPSC3) || out.Servers[0].ID != "ipsc3-vkdmr" || out.Servers[0].Name != "VKDMR" || len(out.Servers[0].Hosts) != 2 {
			t.Fatalf("servers %+v", out.Servers)
		}
		expectErr(t, e, "", "GET", "/api/ipsc3", nil, 401, "unauthorized")
	}
}
