package node

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

const tgifTestToken = "tgif-test-token-abcdef"

// tgifRig is a node with a TGIF mode (a fake) and a TGIF API on a test server.
type tgifRig struct {
	t   *testing.T
	e   *Engine
	srv *httptest.Server
	mu  sync.Mutex
	now time.Time
	// Server side.
	gets, posts, deletes int
	getStatus            int // 0: 200
	getRetryAfter        string
	mutStatus            int
	mutBody              string
	members              []tgifapi.Membership
	lastAuth             string
	lastPath             string
	lastBody             string
	fake                 *modetest.Fake
	hooked               *tgifHooked // the TGIF mode, told the statics
}

func (r *tgifRig) clock() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }
func (r *tgifRig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}
func (r *tgifRig) counts() (g, p, d int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gets, r.posts, r.deletes
}

func (r *tgifRig) handler(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastAuth, r.lastPath = req.Header.Get("Authorization"), req.URL.Path
	b, _ := io.ReadAll(req.Body)
	r.lastBody = string(b)
	members := func() string {
		out, _ := json.Marshal(r.members)
		return string(out)
	}
	switch req.Method {
	case "GET":
		r.gets++
		if r.getStatus != 0 {
			if r.getRetryAfter != "" {
				w.Header().Set("Retry-After", r.getRetryAfter)
			}
			w.WriteHeader(r.getStatus)
			_, _ = w.Write([]byte(`{"ok":false,"error":"unavailable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"device":123456701,"enabled":true,"limit":5,"supports_ts1":true,"supports_ts2":true,"memberships":` + members() + `}`))
	default:
		var in tgifapi.Membership
		_ = json.Unmarshal(b, &in)
		if req.Method == "POST" {
			r.posts++
		} else {
			r.deletes++
		}
		if r.mutStatus != 0 {
			w.WriteHeader(r.mutStatus)
			_, _ = w.Write([]byte(r.mutBody))
			return
		}
		if req.Method == "POST" {
			r.members = append(r.members, in)
		} else {
			var keep []tgifapi.Membership
			for _, m := range r.members {
				if m != in {
					keep = append(keep, m)
				}
			}
			r.members = keep
		}
		_, _ = w.Write([]byte(`{"ok":true,"device":123456701,"changed":true,"runtime_seen":true,"memberships":` + members() + `}`))
	}
}

func newTGIFRig(t *testing.T, token string) *tgifRig {
	t.Helper()
	tgifJitter = func(d time.Duration) time.Duration { return d }
	t.Cleanup(func() {
		tgifJitter = func(d time.Duration) time.Duration { return d }
	})
	r := &tgifRig{t: t, now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		members: []tgifapi.Membership{{Slot: 2, Talkgroup: 91}}}
	r.srv = httptest.NewServer(http.HandlerFunc(r.handler))
	t.Cleanup(r.srv.Close)
	cl := tgifapi.New("test")
	cl.BaseURL = r.srv.URL + "/v1/"

	cfg := quietConfig()
	cfg.Station.ESSID = "01"
	vals := map[string]string{"dmr_id": "1234567", "password": "test-tgif-secret"}
	if token != "" {
		vals[dv.KeyTGIFToken] = token
	}
	cfg.Modes[mode.TGIF] = mode.Settings{Values: vals}
	e, err := New(cfg, Options{Radio: radio.NewFake(), TGIFAPI: cl, Now: r.clock, TGIFKeepTick: time.Hour,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.TGIF {
				r.fake = f
				r.hooked = &tgifHooked{Fake: f}
				return r.hooked, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	r.e = e
	return r
}

func (r *tgifRig) login() {
	r.t.Helper()
	if err := r.e.Select(context.Background(), mode.TGIF, nil); err != nil {
		r.t.Fatal(err)
	}
}

func (r *tgifRig) step(k *tgifKeeper) { r.e.tgifKeepStep(context.Background(), k) }

// Without a token nothing is asked and nothing can be changed.
func TestTGIFNoTokenChangesNothing(t *testing.T) {
	r := newTGIFRig(t, "")
	var k tgifKeeper
	r.login()
	r.step(&k)
	st := r.e.TGIFCard(context.Background(), true)
	if st.TokenSet || st.Known || len(st.Statics) != 0 || !st.LoggedIn {
		t.Errorf("card %+v", st)
	}
	if g, p, d := r.counts(); g+p+d != 0 {
		t.Errorf("TGIF was asked without a token: %d %d %d", g, p, d)
	}
	if _, err := r.e.TGIFAction(context.Background(), TGIFAddStatic, 2, 31665); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("add without a token: %v", err)
	}
}

// One read after each login, none otherwise; a refresh is paced; the token
// is never in the card.
func TestTGIFReadsOncePerLogin(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	ctx := context.Background()
	var k tgifKeeper
	r.step(&k) // not logged in: nothing
	if g, _, _ := r.counts(); g != 0 {
		t.Fatalf("read before the login: %d", g)
	}
	if st := r.e.TGIFCard(ctx, true); st.LoggedIn || st.Known || !st.TokenSet {
		t.Errorf("card before login %+v", st)
	}
	if g, _, _ := r.counts(); g != 0 {
		t.Fatalf("a refresh read while not logged in: %d", g)
	}
	r.login()
	r.step(&k)
	r.step(&k)
	r.step(&k)
	if g, _, _ := r.counts(); g != 1 {
		t.Fatalf("reads after the login: %d, want 1", g)
	}
	if r.lastAuth != "Bearer "+tgifTestToken || r.lastPath != "/v1/static-talkgroups/123456701" {
		t.Errorf("request %q %q", r.lastAuth, r.lastPath)
	}
	st := r.e.TGIFCard(ctx, false)
	if !st.Known || !st.LoggedIn || st.DeviceID != 123456701 || len(st.Statics) != 1 || st.Statics[0].Talkgroup != 91 || !st.SupportsTS2 || st.Limit != 5 {
		t.Errorf("card %+v", st)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), tgifTestToken) {
		t.Errorf("the token is in the card: %s", b)
	}
	// A refresh within the pacing is served from the cache.
	r.e.TGIFCard(ctx, true)
	if g, _, _ := r.counts(); g != 1 {
		t.Errorf("refresh too soon read: %d", g)
	}
	r.advance(tgifRefreshMin + time.Second)
	r.e.TGIFCard(ctx, true)
	if g, _, _ := r.counts(); g != 2 {
		t.Errorf("refresh after the pacing: %d, want 2", g)
	}
	// Time alone never reads.
	r.advance(6 * time.Hour)
	r.step(&k)
	if g, _, _ := r.counts(); g != 2 {
		t.Errorf("a timer read: %d", g)
	}
	// Logout, then a new login reads again.
	r.fake.SetState(mode.StateIdle, "", "")
	r.step(&k)
	if st := r.e.TGIFCard(ctx, false); st.LoggedIn {
		t.Errorf("still logged in: %+v", st)
	}
	r.fake.SetState(mode.StateReady, "", "")
	r.step(&k)
	if g, _, _ := r.counts(); g != 3 {
		t.Errorf("reads after the second login: %d, want 3", g)
	}
}

// tgifHooked is a fake TGIF mode that takes the statics (tgifHooks).
type tgifHooked struct {
	*modetest.Fake
	mu  sync.Mutex
	got [][]tgifapi.Membership
}

func (h *tgifHooked) TGIFStatics(l []tgifapi.Membership) {
	h.mu.Lock()
	h.got = append(h.got, l)
	h.mu.Unlock()
}

func (h *tgifHooked) last() []tgifapi.Membership {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.got) == 0 {
		return nil
	}
	return h.got[len(h.got)-1]
}

// The TGIF mode is told the statics TGIF lists: after a read and after a
// lock or unlock (for a keyup with only one static, dv.Mode.TGIFStatics).
func TestTGIFStaticsToldToMode(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	ctx := context.Background()
	var k tgifKeeper
	r.login()
	r.step(&k)
	if l := r.hooked.last(); len(l) != 1 || l[0].Talkgroup != 91 || l[0].Slot != 2 {
		t.Fatalf("after the read: %+v", l)
	}
	if _, err := r.e.TGIFAction(ctx, TGIFAddStatic, 2, 31665); err != nil {
		t.Fatal(err)
	}
	if l := r.hooked.last(); len(l) != 2 || l[1].Talkgroup != 31665 {
		t.Fatalf("after the add: %+v", l)
	}
	if _, err := r.e.TGIFAction(ctx, TGIFRemoveStatic, 2, 91); err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.TGIFAction(ctx, TGIFRemoveStatic, 2, 31665); err != nil {
		t.Fatal(err)
	}
	if l := r.hooked.last(); l == nil || len(l) != 0 {
		t.Fatalf("after removing all: %+v (want an empty list, not none)", l)
	}
}

// A lock or unlock calls POST or DELETE and takes TGIF's answer as the list.
func TestTGIFAddRemove(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	ctx := context.Background()
	var k tgifKeeper
	if _, err := r.e.TGIFAction(ctx, TGIFAddStatic, 2, 31665); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("add while not logged in: %v", err)
	}
	if _, p, _ := r.counts(); p != 0 {
		t.Fatal("a call went to TGIF while not logged in")
	}
	r.login()
	r.step(&k)
	st, err := r.e.TGIFAction(ctx, TGIFAddStatic, 2, 31665)
	if err != nil {
		t.Fatal(err)
	}
	if g, p, _ := r.counts(); g != 1 || p != 1 {
		t.Errorf("gets %d posts %d", g, p)
	}
	if r.lastBody != `{"slot":2,"talkgroup":31665}` {
		t.Errorf("body %s", r.lastBody)
	}
	if len(st.Statics) != 2 || st.Statics[1].Talkgroup != 31665 || !st.Known {
		t.Errorf("state %+v", st)
	}
	st, err = r.e.TGIFAction(ctx, TGIFRemoveStatic, 2, 91)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, d := r.counts(); d != 1 || len(st.Statics) != 1 || st.Statics[0].Talkgroup != 31665 {
		t.Errorf("remove: deletes %d state %+v", d, st)
	}
	// What the node's cache says is what the card says.
	if c := r.e.TGIFCard(ctx, false); len(c.Statics) != 1 || c.Statics[0].Talkgroup != 31665 {
		t.Errorf("card %+v", c)
	}
	// Checks before any call.
	for _, bad := range []struct{ slot, group int }{{0, 91}, {3, 91}, {2, 4000}, {2, 9}, {2, 777}, {2, 9990}, {2, 31000}, {2, 0}} {
		if _, err := r.e.TGIFAction(ctx, TGIFAddStatic, bad.slot, bad.group); err == nil {
			t.Errorf("add %v accepted", bad)
		}
	}
	if _, p, _ := r.counts(); p != 1 {
		t.Errorf("a refused add reached TGIF: %d", p)
	}
}

// A slot TGIF says the hotspot does not support is refused; a refusal of
// TGIF comes back in plain words.
func TestTGIFRefusals(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	ctx := context.Background()
	var k tgifKeeper
	r.login()
	r.step(&k)
	r.mu.Lock()
	r.mutStatus, r.mutBody = 422, `{"ok":false,"error":"limit_reached"}`
	r.mu.Unlock()
	_, err := r.e.TGIFAction(ctx, TGIFAddStatic, 2, 31665)
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("limit: %v", err)
	}
	r.mu.Lock()
	r.mutStatus, r.mutBody = 409, `{"ok":false,"error":"device_offline"}`
	r.mu.Unlock()
	_, err = r.e.TGIFAction(ctx, TGIFAddStatic, 2, 31665)
	if err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("offline: %v", err)
	}
	if strings.Contains(err.Error(), tgifTestToken) {
		t.Error("token in the error")
	}
	// The list is unchanged by a refusal.
	if c := r.e.TGIFCard(ctx, false); len(c.Statics) != 1 {
		t.Errorf("card %+v", c)
	}
}

func TestTGIFSimplexSlotOnly(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	r.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"device":123456701,"enabled":true,"limit":3,"supports_ts1":false,"supports_ts2":true,"memberships":[]}`))
	})
	ctx := context.Background()
	var k tgifKeeper
	r.login()
	r.step(&k)
	c := r.e.TGIFCard(ctx, false)
	if !c.Known || c.SupportsTS1 || !c.SupportsTS2 {
		t.Fatalf("card %+v", c)
	}
	if _, err := r.e.TGIFAction(ctx, TGIFAddStatic, 1, 31665); err == nil || !strings.Contains(err.Error(), "TS1") {
		t.Errorf("TS1 on a TS2-only hotspot: %v", err)
	}
}

// A failed read is retried with a growing wait, never at once; a refusal
// that is not a rate limit or an outage is not retried by itself.
func TestTGIFBackoff(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	ctx := context.Background()
	var k tgifKeeper
	r.mu.Lock()
	r.getStatus, r.getRetryAfter = 429, "120"
	r.mu.Unlock()
	r.login()
	r.step(&k)
	if g, _, _ := r.counts(); g != 1 {
		t.Fatalf("gets %d", g)
	}
	c := r.e.TGIFCard(ctx, false)
	if c.Known || !strings.Contains(c.Error, "too many requests") {
		t.Errorf("card %+v", c)
	}
	r.advance(time.Minute)
	r.step(&k)
	if g, _, _ := r.counts(); g != 1 {
		t.Errorf("retried before Retry-After: %d", g)
	}
	r.advance(61 * time.Second)
	r.mu.Lock()
	r.getRetryAfter = ""
	r.getStatus = 503
	r.mu.Unlock()
	r.step(&k)
	if g, _, _ := r.counts(); g != 2 {
		t.Errorf("no retry after the wait: %d", g)
	}
	// The second failure waits longer than the first base.
	r.advance(tgifBackoffBase + time.Second)
	r.step(&k)
	if g, _, _ := r.counts(); g != 2 {
		t.Errorf("the wait did not grow: %d", g)
	}
	r.advance(tgifBackoffBase)
	r.mu.Lock()
	r.getStatus = 0
	r.mu.Unlock()
	r.step(&k)
	c = r.e.TGIFCard(ctx, false)
	if !c.Known || c.Error != "" || len(c.Statics) != 1 {
		t.Errorf("card after recovery %+v", c)
	}
	r.advance(24 * time.Hour)
	r.step(&k)
	if g, _, _ := r.counts(); g != 3 {
		t.Errorf("reads after recovery: %d", g)
	}

	// A refused token is not retried by itself.
	r2 := newTGIFRig(t, tgifTestToken)
	var k2 tgifKeeper
	r2.mu.Lock()
	r2.getStatus = 401
	r2.mu.Unlock()
	r2.login()
	r2.step(&k2)
	r2.advance(24 * time.Hour)
	r2.step(&k2)
	if g, _, _ := r2.counts(); g != 1 {
		t.Errorf("a refused token was retried: %d", g)
	}
	if c := r2.e.TGIFCard(ctx, false); !strings.Contains(c.Error, "refused the API token") {
		t.Errorf("card %+v", c)
	}
}

// Saving a token while logged in reads once; the token is not part of what
// restarts the mode.
func TestTGIFTokenSavedWhileLoggedIn(t *testing.T) {
	r := newTGIFRig(t, "")
	var k tgifKeeper
	r.login()
	r.step(&k)
	if g, _, _ := r.counts(); g != 0 {
		t.Fatal("read without a token")
	}
	c := r.e.cfg.Clone()
	s := c.Modes[mode.TGIF]
	s.Values[dv.KeyTGIFToken] = tgifTestToken
	c.Modes[mode.TGIF] = s
	r.e.opMu.Lock()
	err := r.e.commit(c, true)
	r.e.opMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	started, _, _, _ := r.fake.Counts()
	r.step(&k)
	if g, _, _ := r.counts(); g != 1 {
		t.Errorf("reads after saving the token: %d", g)
	}
	if s2, _, _, _ := r.fake.Counts(); s2 != started {
		t.Errorf("saving the token restarted the mode")
	}
	if !r.e.TGIFCard(context.Background(), false).Known {
		t.Error("not known")
	}
}

// A finished read, and a lock or unlock, tell the subscribers that the card changed.
func TestTGIFCardChangePublishesEvent(t *testing.T) {
	r := newTGIFRig(t, tgifTestToken)
	evs, stop := r.e.Subscribe()
	defer stop()
	gotTGIF := func() bool {
		for {
			select {
			case ev := <-evs:
				if ev.Kind == EventTGIF {
					return true
				}
			case <-time.After(200 * time.Millisecond):
				return false
			}
		}
	}
	r.login()
	var k tgifKeeper
	r.step(&k)
	if !gotTGIF() {
		t.Error("no tgif event after the read")
	}
	if _, err := r.e.TGIFAction(context.Background(), TGIFAddStatic, 2, 31665); err != nil {
		t.Fatal(err)
	}
	if !gotTGIF() {
		t.Error("no tgif event after the lock")
	}
}
