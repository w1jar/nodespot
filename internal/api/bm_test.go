package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
)

const bmFakeKey = "eyJ0ZXN0IjoxfQ.e30.c2ln"

// fakeBM is a BrandMeister API v2 for one device.
type fakeBM struct {
	mu      sync.Mutex
	hits    map[string]int
	auth    []string
	statics []string // "slot/group"
	refuse  bool     // answer 401 to every change
}

func (f *fakeBM) handler(dev string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits[r.Method+" "+r.URL.Path]++
		base := "/v2/device/" + dev
		switch {
		case r.URL.Path == base:
			_, _ = w.Write([]byte(`{"id":` + dev + `,"callsign":"N0CALL","status":1,"lastKnownMaster":3101,"hardware":"MMDVM_HS","firmware":"v1.2"}`))
		case r.URL.Path == base+"/profile":
			var rows []string
			for _, s := range f.statics {
				p := strings.Split(s, "/")
				rows = append(rows, `{"talkgroup":`+p[1]+`,"slot":`+p[0]+`}`)
			}
			_, _ = w.Write([]byte(`{"staticSubscriptions":[` + strings.Join(rows, ",") + `],"dynamicSubscriptions":{"2":{"3100":1795953600}},"timedSubscriptions":{},"autoStatic":null}`))
		case r.URL.Path == base+"/talkgroup" && r.Method == "GET":
			var rows []string
			for _, s := range f.statics {
				p := strings.Split(s, "/")
				rows = append(rows, `{"talkgroup":`+p[1]+`,"slot":`+p[0]+`}`)
			}
			_, _ = w.Write([]byte(`[` + strings.Join(rows, ",") + `]`))
		default:
			f.auth = append(f.auth, r.Header.Get("Authorization"))
			if f.refuse {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"message":"Unauthenticated."}`))
				return
			}
			switch {
			case r.URL.Path == base+"/talkgroup" && r.Method == "POST":
				var b struct{ Group, Slot int }
				_ = readJSON(r, &b)
				f.statics = append(f.statics, strconv.Itoa(b.Slot)+"/"+strconv.Itoa(b.Group))
			case strings.HasPrefix(r.URL.Path, base+"/talkgroup/") && r.Method == "DELETE":
				key := strings.TrimPrefix(r.URL.Path, base+"/talkgroup/")
				for i, s := range f.statics {
					if s == key {
						f.statics = append(f.statics[:i], f.statics[i+1:]...)
						break
					}
				}
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}
}

func (f *fakeBM) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[key]
}

func readJSON(r *http.Request, v any) error {
	return jsonDecode(r.Body, v)
}

// bmEnv is an API with a duplex hat and the BrandMeister mode on Homebrew, at
// device 123456701, over a fake BrandMeister.
func bmEnv(t *testing.T) (*env, *fakeBM, *bmapi.Client) {
	t.Helper()
	f := &fakeBM{hits: map[string]int{}}
	srv := httptest.NewServer(f.handler("123456701"))
	t.Cleanup(srv.Close)
	cl := bmapi.New("test")
	cl.BaseURL = srv.URL + "/v2/"
	cfg := testNodeConfig()
	cfg.Station.Radio = node.RadioConfig{Preset: "mmdvm", MMDVM: &node.MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	cfg.Modes[mode.BM] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "essid": "01", "password": "test-bm-secret", "address": "master.example.net", "connection": "homebrew"}}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, bm: cl})
	return e, f, cl
}

func TestBMCardReadOnlyWithoutKey(t *testing.T) {
	e, f, _ := bmEnv(t)
	var st node.BMState
	if c := e.do("admin", "GET", "/api/bm", nil, &st); c != 200 {
		t.Fatalf("status %d", c)
	}
	if st.DeviceID != 123456701 || !st.Duplex || st.KeySet || st.Error != "" {
		t.Fatalf("state %+v", st)
	}
	if st.Info == nil || st.Info.Master != "3101" || st.Info.Hardware != "MMDVM_HS" || st.Info.Status != "connected" {
		t.Errorf("info %+v", st.Info)
	}
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].Kind != bmapi.KindDynamic || st.Subscriptions[0].Slot != 2 || st.Subscriptions[0].ExpiresAt == nil {
		t.Errorf("subscriptions %+v", st.Subscriptions)
	}
	// A change needs the key.
	expectErr(t, e, "admin", "POST", "/api/bm/static", map[string]int{"slot": 2, "group": 91}, 409, "node_refused")
	if n := len(f.auth); n != 0 {
		t.Errorf("%d changes reached BrandMeister without a key", n)
	}
	// Admins only.
	for _, role := range []string{"op", "viewer"} {
		expectErr(t, e, role, "GET", "/api/bm", nil, 403, "forbidden")
		expectErr(t, e, role, "PUT", "/api/bm/key", map[string]string{"key": bmFakeKey}, 403, "forbidden")
	}
}

func TestBMCardCache(t *testing.T) {
	e, f, _ := bmEnv(t)
	var st node.BMState
	for i := 0; i < 3; i++ {
		if c := e.do("admin", "GET", "/api/bm", nil, &st); c != 200 {
			t.Fatalf("status %d", c)
		}
	}
	if n := f.count("GET /v2/device/123456701/profile"); n != 1 {
		t.Errorf("the profile was fetched %d times for 3 reads", n)
	}
	if n := f.count("GET /v2/device/123456701"); n != 1 {
		t.Errorf("the device was fetched %d times for 3 reads", n)
	}
	// A change drops the cache.
	if c := e.do("admin", "PUT", "/api/bm/key", map[string]string{"key": bmFakeKey}, &st); c != 200 || !st.KeySet {
		t.Fatalf("key %d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/bm/static", map[string]int{"slot": 2, "group": 91}, &st); c != 200 {
		t.Fatalf("add %d", c)
	}
	if n := f.count("GET /v2/device/123456701/profile"); n != 2 {
		t.Errorf("profile fetched %d times after a change, want 2", n)
	}
	found := false
	for _, s := range st.Subscriptions {
		if s.Kind == bmapi.KindStatic && s.Slot == 2 && s.Talkgroup == 91 {
			found = true
		}
	}
	if !found {
		t.Errorf("the new static is not in %+v", st.Subscriptions)
	}
	// ... and the answer is cached again.
	e.do("admin", "GET", "/api/bm", nil, &st)
	if n := f.count("GET /v2/device/123456701/profile"); n != 2 {
		t.Errorf("profile fetched %d times, want 2", n)
	}
}

func TestBMCardMutations(t *testing.T) {
	e, f, _ := bmEnv(t)
	var st node.BMState
	if c := e.do("admin", "PUT", "/api/bm/key", map[string]string{"key": bmFakeKey}, &st); c != 200 || !st.KeySet {
		t.Fatalf("key %d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/bm/static", map[string]int{"slot": 1, "group": 3100}, &st); c != 200 {
		t.Fatalf("add %d", c)
	}
	if c := e.do("admin", "DELETE", "/api/bm/static/1/3100", nil, &st); c != 200 {
		t.Fatalf("remove %d", c)
	}
	if c := e.do("admin", "POST", "/api/bm/drop-dynamic", map[string]int{"slot": 2}, &st); c != 200 {
		t.Fatalf("drop dynamic %d", c)
	}
	if c := e.do("admin", "POST", "/api/bm/drop-call-route", map[string]int{"slot": 2}, &st); c != 200 {
		t.Fatalf("drop route %d", c)
	}
	for _, k := range []string{
		"POST /v2/device/123456701/talkgroup",
		"DELETE /v2/device/123456701/talkgroup/1/3100",
		"GET /v2/device/123456701/action/dropDynamicGroups/2",
		"GET /v2/device/123456701/action/dropCallRoute/2",
	} {
		if f.count(k) != 1 {
			t.Errorf("%s: %d calls", k, f.count(k))
		}
	}
	for _, a := range f.auth {
		if a != "Bearer "+bmFakeKey {
			t.Errorf("Authorization %q", a)
		}
	}
	aud, _ := e.st.ListAudit(20)
	seen := map[string]bool{}
	for _, a := range aud {
		seen[a.Action] = true
		if strings.Contains(a.Detail, bmFakeKey) {
			t.Errorf("the audit holds the key: %+v", a)
		}
	}
	for _, k := range []string{"bm.add_static", "bm.remove_static", "bm.drop_dynamic", "bm.key.set"} {
		if !seen[k] {
			t.Errorf("no audit entry %s", k)
		}
	}
	// BrandMeister refusing the key is not a 401 to the browser.
	f.mu.Lock()
	f.refuse = true
	f.mu.Unlock()
	code, msg := e.errCode("admin", "POST", "/api/bm/static", map[string]int{"slot": 2, "group": 91})
	if code != 409 || msg != "node_refused" {
		t.Errorf("refused key: %d %s", code, msg)
	}
	_, raw, _ := e.raw("POST", "/api/bm/static", map[string]int{"slot": 2, "group": 91}, e.ck["admin"], nil)
	if !strings.Contains(string(raw), "API key refused") {
		t.Errorf("message %s", raw)
	}
}

func TestBMCardValidation(t *testing.T) {
	e, f, _ := bmEnv(t)
	var st node.BMState
	e.do("admin", "PUT", "/api/bm/key", map[string]string{"key": bmFakeKey}, &st)
	for name, c := range map[string]struct {
		body map[string]int
		code string
	}{
		"4000":     {map[string]int{"slot": 2, "group": 4000}, "bad_group"},
		"9990":     {map[string]int{"slot": 2, "group": 9990}, "bad_group"},
		"zero":     {map[string]int{"slot": 2, "group": 0}, "bad_group"},
		"negative": {map[string]int{"slot": 2, "group": -5}, "bad_group"},
		"too big":  {map[string]int{"slot": 2, "group": 16777216}, "bad_group"},
		"slot 3":   {map[string]int{"slot": 3, "group": 91}, "bad_slot"},
		"duplex 0": {map[string]int{"slot": 0, "group": 91}, "node_refused"},
		"slot -1":  {map[string]int{"slot": -1, "group": 91}, "bad_slot"},
	} {
		code, got := e.errCode("admin", "POST", "/api/bm/static", c.body)
		if code < 400 || code >= 500 || got != c.code {
			t.Errorf("%s: %d %s, want %s", name, code, got, c.code)
		}
	}
	if c := e.do("admin", "POST", "/api/bm/static", map[string]int{"slot": 2, "group": 16777215}, &st); c != 200 {
		t.Errorf("the largest talkgroup: %d", c)
	}
	expectErr(t, e, "admin", "POST", "/api/bm/drop-dynamic", map[string]int{"slot": 5}, 400, "bad_slot")
	expectErr(t, e, "admin", "DELETE", "/api/bm/static/2/x", nil, 400, "bad_group")
	expectErr(t, e, "admin", "PUT", "/api/bm/key", map[string]string{"key": "not a key"}, 400, "bad_key")
	if f.count("POST /v2/device/123456701/talkgroup") != 1 {
		t.Errorf("invalid requests reached BrandMeister: %d posts", f.count("POST /v2/device/123456701/talkgroup"))
	}
}

// A request cannot name another device; the card is for the mode's own one.
func TestBMCardNeedsHomebrew(t *testing.T) {
	e, _, _ := bmEnv(t)
	cfg := testNodeConfig() // no hat: Rewind
	e.stopNode()
	e.startNode(cfg)
	var st node.BMState
	if c := e.do("admin", "GET", "/api/bm", nil, &st); c != 200 || st.DeviceID != 0 || !strings.Contains(st.Error, "Homebrew") {
		t.Fatalf("%d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/bm/drop-dynamic", map[string]int{"slot": 1}, 409, "node_refused")
}

// The API key is stored on the node and is in no answer of the API.
func TestBMKeyNeverReturned(t *testing.T) {
	e, _, cl := bmEnv(t)
	_ = cl
	var st node.BMState
	before := e.node.Fake(mode.BM)
	if before == nil {
		t.Fatal("the BrandMeister mode was not built")
	}
	if c := e.do("admin", "PUT", "/api/bm/key", map[string]string{"key": bmFakeKey}, &st); c != 200 || !st.KeySet {
		t.Fatalf("set %d %+v", c, st)
	}
	if e.node.Fake(mode.BM) != before {
		t.Errorf("saving the API key rebuilt the BrandMeister mode")
	}
	paths := []string{"/api/bm", "/api/modes", "/api/node", "/api/station", "/api/diagnostics", "/api/audit?limit=50"}
	check := func(when string) {
		for _, p := range paths {
			code, raw, _ := e.raw("GET", p, nil, e.ck["admin"], nil)
			if code == 404 {
				continue
			}
			if strings.Contains(string(raw), bmFakeKey) || strings.Contains(string(raw), "e30.c2ln") {
				t.Errorf("%s: GET %s returns the API key", when, p)
			}
		}
	}
	check("after set")
	// The modes list says only that it is set.
	var modes []node.ModeInfo
	e.do("admin", "GET", "/api/modes", nil, &modes)
	for _, m := range modes {
		if m.Name == mode.BM {
			if !m.SecretsSet["bm_api_key"] || m.Settings.Values["bm_api_key"] != "" || m.Connection != mode.ConnHomebrew {
				t.Errorf("BM mode info: set %v values %v connection %q", m.SecretsSet, m.Settings.Values, m.Connection)
			}
		}
	}
	// Saving the mode's other settings keeps the key.
	if c := e.do("admin", "PUT", "/api/modes/"+mode.BM, mode.Settings{Values: map[string]string{"dmr_id": "1234567", "essid": "01", "address": "master.example.net", "connection": "homebrew"}}, nil); c != 200 {
		t.Fatalf("save mode %d", c)
	}
	if c := e.do("admin", "GET", "/api/bm", nil, &st); c != 200 || !st.KeySet {
		t.Fatalf("the key is gone after a save: %d %+v", c, st)
	}
	// The key is saved with the node's own secrets and changing it does not restart the mode.
	raw := readFile(t, e.node.ConfigPath)
	if !strings.Contains(raw, bmFakeKey) {
		t.Errorf("the key is not in the node's config")
	}
	// Clear it.
	if c := e.do("admin", "DELETE", "/api/bm/key", nil, &st); c != 200 || st.KeySet {
		t.Fatalf("clear %d %+v", c, st)
	}
	if strings.Contains(readFile(t, e.node.ConfigPath), bmFakeKey) {
		t.Errorf("the key is still in the node's config after Remove")
	}
	check("after clear")
}

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
