package bmapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeKey = "eyJ0ZXN0IjoxfQ.e30.c2ln"

var testNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type rec struct {
	mu   sync.Mutex
	reqs []*http.Request
	body []string
}

func (r *rec) last() (*http.Request, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reqs[len(r.reqs)-1], r.body[len(r.body)-1]
}

func newServer(t *testing.T, h http.HandlerFunc) (*Client, *rec) {
	t.Helper()
	r := &rec{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var sb strings.Builder
		b := make([]byte, 512)
		n, _ := q.Body.Read(b)
		sb.Write(b[:n])
		r.mu.Lock()
		r.reqs = append(r.reqs, q)
		r.body = append(r.body, sb.String())
		r.mu.Unlock()
		h(w, q)
	}))
	t.Cleanup(srv.Close)
	c := New("1.2.3")
	c.BaseURL = srv.URL + "/v2/"
	c.Now = func() time.Time { return testNow }
	return c, r
}

func TestUserAgentAndNoKeyOnReads(t *testing.T) {
	c, r := newServer(t, func(w http.ResponseWriter, q *http.Request) {
		_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1,"lastKnownMaster":3101,"hardware":"MMDVM_HS","firmware":"v1.2"}`))
	})
	in, err := c.Info(context.Background(), 123456701)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := r.last()
	if q.URL.Path != "/v2/device/123456701" || q.Method != "GET" {
		t.Errorf("%s %s", q.Method, q.URL.Path)
	}
	if ua := q.Header.Get("User-Agent"); ua != "nodespot/1.2.3 (+https://w1jar.github.io/nodespot)" {
		t.Errorf("User-Agent %q", ua)
	}
	if q.Header.Get("Authorization") != "" {
		t.Errorf("a read sent Authorization")
	}
	if in.Status != "connected" || in.Master != "3101" || in.Hardware != "MMDVM_HS" || in.Firmware != "v1.2" {
		t.Errorf("info %+v", in)
	}
}

func TestAuthHeaderAndMutations(t *testing.T) {
	c, r := newServer(t, func(w http.ResponseWriter, q *http.Request) { _, _ = w.Write([]byte(`{"success":true}`)) })
	ctx := context.Background()
	check := func(method, path, body string) {
		t.Helper()
		q, b := r.last()
		if q.Method != method || q.URL.Path != path {
			t.Errorf("got %s %s, want %s %s", q.Method, q.URL.Path, method, path)
		}
		if got := q.Header.Get("Authorization"); got != "Bearer "+fakeKey {
			t.Errorf("%s: Authorization %q", path, got)
		}
		if body != "" && b != body {
			t.Errorf("%s: body %q, want %q", path, b, body)
		}
	}
	if err := c.AddStatic(ctx, fakeKey, 123456701, 2, 91); err != nil {
		t.Fatal(err)
	}
	check("POST", "/v2/device/123456701/talkgroup", `{"group":91,"slot":2}`)
	if err := c.RemoveStatic(ctx, fakeKey, 123456701, 2, 91); err != nil {
		t.Fatal(err)
	}
	check("DELETE", "/v2/device/123456701/talkgroup/2/91", "")
	if err := c.DropDynamicGroups(ctx, fakeKey, 123456701, 1); err != nil {
		t.Fatal(err)
	}
	check("GET", "/v2/device/123456701/action/dropDynamicGroups/1", "")
	if err := c.DropCallRoute(ctx, fakeKey, 123456701, 0); err != nil {
		t.Fatal(err)
	}
	check("GET", "/v2/device/123456701/action/dropCallRoute/0", "")
}

func TestErrors(t *testing.T) {
	status, body := 401, `{"message":"Unauthenticated."}`
	c, _ := newServer(t, func(w http.ResponseWriter, q *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	err := c.AddStatic(context.Background(), fakeKey, 1, 1, 91)
	var e *Error
	if err == nil || err.Error() != "API key refused" || !asErr(err, &e) || e.HTTPStatus != 401 {
		t.Fatalf("401: %v", err)
	}
	status, body = 422, `{"message":"The group is reserved."}`
	err = c.AddStatic(context.Background(), fakeKey, 1, 1, 91)
	if err == nil || !strings.Contains(err.Error(), "The group is reserved.") || !strings.Contains(err.Error(), "422") {
		t.Fatalf("422: %v", err)
	}
	if !asErr(err, &e) || e.Detail != "The group is reserved." {
		t.Fatalf("detail %+v", e)
	}
	status, body = 500, `<html>oops</html>`
	if err = c.AddStatic(context.Background(), fakeKey, 1, 1, 91); err == nil || err.Error() != "BrandMeister answered HTTP 500" {
		t.Fatalf("500: %v", err)
	}
	if strings.Contains(err.Error(), fakeKey) {
		t.Error("an error holds the key")
	}
}

func asErr(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestTimeout(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, q *http.Request) { time.Sleep(300 * time.Millisecond) })
	c.Timeout = 50 * time.Millisecond
	if _, err := c.Info(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Fatalf("err %v", err)
	}
}

func TestNormalizeProfile(t *testing.T) {
	const profile = `{
	  "staticSubscriptions": [{"talkgroup":91,"repeaterid":123456701,"slot":2},{"talkgroup":9,"slot":1}],
	  "dynamicSubscriptions": {"2":{"3100":1795953600,"3101":"2026-11-29T12:15:00Z"},"1":[2,5]},
	  "timedSubscriptions": [{"talkgroup":235,"slot":2,"timeout":600}],
	  "autoStatic": {"talkgroup":3126,"slot":0},
	  "blockedGroups": {}
	}`
	var p map[string]json.RawMessage
	if err := json.Unmarshal([]byte(profile), &p); err != nil {
		t.Fatal(err)
	}
	got := NormalizeProfile(p, testNow)
	type row struct {
		slot, tg int
		kind     string
		exp      bool
	}
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.Slot, s.Talkgroup, s.Kind, s.ExpiresAt != nil})
	}
	want := []row{
		{0, 3126, KindAutoStatic, false},
		{1, 9, KindStatic, false},
		{1, 2, KindDynamic, false},
		{1, 5, KindDynamic, false},
		{2, 91, KindStatic, false},
		{2, 235, KindTimed, true},
		{2, 3100, KindDynamic, true},
		{2, 3101, KindDynamic, true},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows %+v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d: %+v, want %+v", i, rows[i], want[i])
		}
	}
	for _, s := range got {
		switch s.Talkgroup {
		case 235:
			if !s.ExpiresAt.Equal(testNow.Add(10 * time.Minute)) {
				t.Errorf("relative expiry %v", s.ExpiresAt)
			}
		case 3101:
			if !s.ExpiresAt.Equal(testNow.Add(15 * time.Minute)) {
				t.Errorf("text expiry %v", s.ExpiresAt)
			}
		case 3100:
			if s.ExpiresAt.Unix() != 1795953600 {
				t.Errorf("unix expiry %v", s.ExpiresAt)
			}
		}
	}
}

func TestNormalizeTolerant(t *testing.T) {
	for name, profile := range map[string]string{
		"empty":        `{}`,
		"nulls":        `{"autoStatic":null,"dynamicSubscriptions":null,"staticSubscriptions":null}`,
		"empty arrays": `{"dynamicSubscriptions":[],"timedSubscriptions":[],"staticSubscriptions":[]}`,
		"wrong types":  `{"dynamicSubscriptions":"x","timedSubscriptions":7,"staticSubscriptions":{"a":1},"autoStatic":true}`,
	} {
		var p map[string]json.RawMessage
		if err := json.Unmarshal([]byte(profile), &p); err != nil {
			t.Fatal(name, err)
		}
		if got := NormalizeProfile(p, testNow); got == nil || len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A group keyed object with details, and a plain group -> expiry object.
	var p map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"dynamicSubscriptions":{"3100":{"slot":2,"expires":1795953600}},"timedSubscriptions":{"91":900}}`), &p)
	got := NormalizeProfile(p, testNow)
	if len(got) != 2 || got[0].Slot != 0 || got[0].Talkgroup != 91 || got[1].Slot != 2 || got[1].Talkgroup != 3100 || got[1].ExpiresAt == nil {
		t.Errorf("%+v", got)
	}
}

func TestProfileEndpoint(t *testing.T) {
	c, r := newServer(t, func(w http.ResponseWriter, q *http.Request) {
		_, _ = w.Write([]byte(`{"staticSubscriptions":[{"talkgroup":91,"slot":2}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`))
	})
	subs, err := c.Profile(context.Background(), 123456701)
	if err != nil || len(subs) != 1 || subs[0].Talkgroup != 91 || subs[0].Kind != KindStatic {
		t.Fatalf("%v %+v", err, subs)
	}
	if q, _ := r.last(); q.URL.Path != "/v2/device/123456701/profile" {
		t.Errorf("path %s", q.URL.Path)
	}
}

func TestChecks(t *testing.T) {
	for _, g := range []int{0, -1, 4000, 9990, MaxGroup + 1} {
		if CheckGroup(g) == nil {
			t.Errorf("group %d accepted", g)
		}
	}
	for _, g := range []int{1, 91, 3100, 9, MaxGroup} {
		if err := CheckGroup(g); err != nil {
			t.Errorf("group %d: %v", g, err)
		}
	}
	if CheckSlot(1, true) != nil || CheckSlot(2, true) != nil || CheckSlot(0, true) == nil || CheckSlot(3, true) == nil {
		t.Error("duplex slots")
	}
	if CheckSlot(SimplexSlot, false) != nil || CheckSlot(1, false) == nil {
		t.Error("simplex slot")
	}
	if CheckDropSlot(0) != nil || CheckDropSlot(2) != nil || CheckDropSlot(3) == nil || CheckDropSlot(-1) == nil {
		t.Error("drop slots")
	}
}

// The profile BrandMeister returned right after a tune: the auto-static
// object has no slot (it counts for any slot), the dynamic one has slot 0.
func TestNormalizeProfileLiveAutoStatic(t *testing.T) {
	const profile = `{"autoStatic":{"talkgroup":3100,"repeaterid":316442901},"dynamicSubscriptions":[{"talkgroup":3100,"repeaterid":316442901,"slot":0,"timeout":1796534011}],"staticSubscriptions":[],"timedSubscriptions":[]}`
	var p map[string]json.RawMessage
	if err := json.Unmarshal([]byte(profile), &p); err != nil {
		t.Fatal(err)
	}
	got := NormalizeProfile(p, testNow)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if a := got[0]; a.Kind != KindAutoStatic || a.Talkgroup != 3100 || a.Slot != 0 || a.ExpiresAt != nil {
		t.Fatalf("auto-static %+v", a)
	}
	if d := got[1]; d.Kind != KindDynamic || d.Talkgroup != 3100 || d.Slot != 0 || d.ExpiresAt == nil || d.ExpiresAt.Unix() != 1796534011 {
		t.Fatalf("dynamic %+v", d)
	}
}
