package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

const tgifFakeToken = "tgif-api-token-for-tests-0123456789"

// fakeTGIF is the TGIF Static Talkgroups API for one device.
type fakeTGIF struct {
	mu      sync.Mutex
	hits    map[string]int
	auth    []string
	statics []tgifapi.Membership
	refuse  int // status to answer every change with
}

func (f *fakeTGIF) handler(dev string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits[r.Method]++
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if r.URL.Path != "/v1/static-talkgroups/"+dev {
			w.WriteHeader(404)
			return
		}
		list := func() string { b, _ := json.Marshal(f.statics); return string(b) }
		if r.Method == "GET" {
			_, _ = w.Write([]byte(`{"ok":true,"device":` + dev + `,"enabled":true,"limit":2,"supports_ts1":true,"supports_ts2":true,"memberships":` + list() + `}`))
			return
		}
		if f.refuse != 0 {
			w.WriteHeader(f.refuse)
			_, _ = w.Write([]byte(`{"ok":false,"error":"limit_reached"}`))
			return
		}
		var in tgifapi.Membership
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		if r.Method == "POST" {
			f.statics = append(f.statics, in)
		} else {
			var keep []tgifapi.Membership
			for _, m := range f.statics {
				if m != in {
					keep = append(keep, m)
				}
			}
			f.statics = keep
		}
		_, _ = w.Write([]byte(`{"ok":true,"device":` + dev + `,"changed":true,"runtime_seen":true,"memberships":` + list() + `}`))
	}
}

func (f *fakeTGIF) count(m string) int { f.mu.Lock(); defer f.mu.Unlock(); return f.hits[m] }

// tgifEnv is an API with a duplex hat and the TGIF mode, at device 123456701,
// over a fake TGIF.
func tgifEnv(t *testing.T, token string) (*env, *fakeTGIF) {
	t.Helper()
	f := &fakeTGIF{hits: map[string]int{}, statics: []tgifapi.Membership{{Slot: 1, Talkgroup: 91}}}
	srv := httptest.NewServer(f.handler("123456701"))
	t.Cleanup(srv.Close)
	cl := tgifapi.New("test")
	cl.BaseURL = srv.URL + "/v1/"
	cfg := testNodeConfig()
	cfg.Station.Radio = node.RadioConfig{Preset: "mmdvm", MMDVM: &node.MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	cfg.Station.ESSID = "01"
	vals := map[string]string{"dmr_id": "1234567", "password": "test-tgif-secret"}
	if token != "" {
		vals["tgif_token"] = token
	}
	cfg.Modes[mode.TGIF] = mode.Settings{Values: vals}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, tgif: cl})
	return e, f
}

func TestTGIFCardWithoutTokenIsQuiet(t *testing.T) {
	t.Parallel()
	e, f := tgifEnv(t, "")
	var st node.TGIFState
	if c := e.do("admin", "GET", "/api/tgif?refresh=1", nil, &st); c != 200 {
		t.Fatalf("status %d", c)
	}
	if st.TokenSet || st.Known || st.DeviceID != 123456701 {
		t.Errorf("state %+v", st)
	}
	expectErr(t, e, "admin", "POST", "/api/tgif/static", map[string]int{"slot": 2, "group": 31665}, 409, "node_refused")
	if f.count("GET")+f.count("POST")+f.count("DELETE") != 0 {
		t.Error("TGIF was asked without a token")
	}
}

func TestTGIFCardLockUnlock(t *testing.T) {
	t.Parallel()
	e, f := tgifEnv(t, tgifFakeToken)
	var st node.TGIFState
	// Not logged in: the card says so, and a change is refused before TGIF is asked.
	if c := e.do("admin", "GET", "/api/tgif?refresh=1", nil, &st); c != 200 || !st.TokenSet || st.LoggedIn || st.Known {
		t.Fatalf("before login %d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/tgif/static", map[string]int{"slot": 2, "group": 31665}, 409, "node_refused")
	if f.count("GET")+f.count("POST") != 0 {
		t.Fatal("TGIF was asked while not logged in")
	}
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "tgif", "target": "91"}, nil); c != 200 {
		t.Fatalf("select %d", c)
	}
	if c := e.do("admin", "GET", "/api/tgif?refresh=1", nil, &st); c != 200 || !st.LoggedIn || !st.Known || len(st.Statics) != 1 || st.Statics[0].Talkgroup != 91 || st.Limit != 2 {
		t.Fatalf("after login %d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/tgif/static", map[string]int{"slot": 2, "group": 31665}, &st); c != 200 || len(st.Statics) != 2 {
		t.Fatalf("add %d %+v", c, st)
	}
	if c := e.do("admin", "DELETE", "/api/tgif/static/1/91", nil, &st); c != 200 || len(st.Statics) != 1 || st.Statics[0].Talkgroup != 31665 {
		t.Fatalf("remove %d %+v", c, st)
	}
	if f.count("POST") != 1 || f.count("DELETE") != 1 {
		t.Errorf("hits %v", f.hits)
	}
	for _, a := range f.auth {
		if a != "Bearer "+tgifFakeToken {
			t.Errorf("authorization %q", a)
		}
	}
	// TGIF's refusal is worded for the operator.
	f.mu.Lock()
	f.refuse = 422
	f.mu.Unlock()
	code, raw, _ := e.raw("POST", "/api/tgif/static", map[string]int{"slot": 2, "group": 4500}, e.ck["admin"], nil)
	if code != 409 || !strings.Contains(string(raw), "limit") || strings.Contains(string(raw), tgifFakeToken) {
		t.Errorf("refused add: %d %s", code, raw)
	}
	// Bad input is stopped here.
	expectErr(t, e, "admin", "POST", "/api/tgif/static", map[string]int{"slot": 2, "group": 4000}, 400, "bad_group")
	expectErr(t, e, "admin", "POST", "/api/tgif/static", map[string]int{"slot": 0, "group": 91}, 400, "bad_slot")
	expectErr(t, e, "admin", "DELETE", "/api/tgif/static/3/91", nil, 400, "bad_slot")
}

// The token is stored on the node, is in no answer of the API, and saving it
// does not rebuild the mode.
func TestTGIFTokenNeverReturned(t *testing.T) {
	t.Parallel()
	e, _ := tgifEnv(t, "")
	before := e.node.Fake(mode.TGIF)
	if before == nil {
		t.Fatal("the TGIF mode was not built")
	}
	s := mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "test-tgif-secret", "tgif_token": tgifFakeToken}}
	if c := e.do("admin", "PUT", "/api/modes/"+mode.TGIF, s, nil); c != 200 {
		t.Fatalf("save %d", c)
	}
	if e.node.Fake(mode.TGIF) != before {
		t.Errorf("saving the token rebuilt the TGIF mode")
	}
	for _, p := range []string{"/api/tgif", "/api/modes", "/api/node", "/api/station", "/api/diagnostics", "/api/audit?limit=50"} {
		code, raw, _ := e.raw("GET", p, nil, e.ck["admin"], nil)
		if code == 404 {
			continue
		}
		if strings.Contains(string(raw), tgifFakeToken) {
			t.Errorf("GET %s returns the token", p)
		}
	}
	var modes []node.ModeInfo
	e.do("admin", "GET", "/api/modes", nil, &modes)
	for _, m := range modes {
		if m.Name == mode.TGIF && (!m.SecretsSet["tgif_token"] || m.Settings.Values["tgif_token"] != "") {
			t.Errorf("TGIF info: set %v values %v", m.SecretsSet, m.Settings.Values)
		}
	}
	// Saving the other settings again, without the token, keeps it.
	s2 := mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	if c := e.do("admin", "PUT", "/api/modes/"+mode.TGIF, s2, nil); c != 200 {
		t.Fatalf("save %d", c)
	}
	var st node.TGIFState
	if c := e.do("admin", "GET", "/api/tgif", nil, &st); c != 200 || !st.TokenSet {
		t.Errorf("the token is gone after a save: %d %+v", c, st)
	}
	// A token with a space is refused.
	bad := mode.Settings{Values: map[string]string{"dmr_id": "1234567", "tgif_token": "two words"}}
	if c := e.do("admin", "PUT", "/api/modes/"+mode.TGIF, bad, nil); c < 400 {
		t.Errorf("bad token saved: %d", c)
	}
}

// A change of the TGIF card (here a read after the login) reaches the web app
// as the SSE event "nodeevent" of kind "tgif", so it can read the card again.
func TestTGIFCardChangeIsBroadcast(t *testing.T) {
	t.Parallel()
	e, _ := tgifEnv(t, tgifFakeToken)
	s := e.stream("admin")
	if c := e.do("admin", "POST", "/api/select", map[string]string{"mode": "tgif", "target": "91"}, nil); c != 200 {
		t.Fatalf("select %d", c)
	}
	var st node.TGIFState
	if c := e.do("admin", "GET", "/api/tgif?refresh=1", nil, &st); c != 200 || !st.Known {
		t.Fatalf("refresh %d %+v", c, st)
	}
	s.wait(func(ev sseEvent) bool { return ev.name == "nodeevent" && strings.Contains(ev.data, `"kind":"tgif"`) })
}
