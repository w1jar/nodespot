package node

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// expFake is a BrandMeister mode with a settable expiry and a quiet
// disconnect.
type expFake struct {
	*quietFake
	xmu sync.Mutex
	x   dv.Expiry
	ok  bool
}

func (f *expFake) BMExpiry() (dv.Expiry, bool) {
	f.xmu.Lock()
	defer f.xmu.Unlock()
	return f.x, f.ok
}

func (f *expFake) set(x dv.Expiry, ok bool) {
	f.xmu.Lock()
	f.x, f.ok = x, ok
	f.xmu.Unlock()
}

type expRig struct {
	e    *Engine
	fake *expFake
	in   *instance

	mu       sync.Mutex
	now      time.Time
	profile  string
	failing  bool
	profiles int
	calls    []string
}

func (r *expRig) clock() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }
func (r *expRig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}
func (r *expRig) setProfile(p string, fail bool) {
	r.mu.Lock()
	r.profile, r.failing = p, fail
	r.mu.Unlock()
}
func (r *expRig) fetches() int { r.mu.Lock(); defer r.mu.Unlock(); return r.profiles }
func (r *expRig) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		if strings.Contains(c, "/action/") {
			out = append(out, c)
		}
	}
	return out
}

const emptyProfile = `{"staticSubscriptions":[],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`

func newExpRig(t *testing.T, duplex bool, slot int, key string) *expRig {
	t.Helper()
	r := &expRig{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), profile: emptyProfile}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.calls = append(r.calls, req.URL.Path)
		prof, failing := r.profile, r.failing
		if strings.HasSuffix(req.URL.Path, "/profile") {
			r.profiles++
		}
		r.mu.Unlock()
		switch {
		case strings.Contains(req.URL.Path, "/action/"):
			_, _ = w.Write([]byte(`{"success":true}`))
		case strings.HasSuffix(req.URL.Path, "/profile"):
			if failing {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(prof))
		case strings.HasSuffix(req.URL.Path, "/talkgroup"):
			// The real-time static list: what the profile lists as static.
			var p struct {
				S json.RawMessage `json:"staticSubscriptions"`
			}
			_ = json.Unmarshal([]byte(prof), &p)
			_, _ = w.Write(p.S)
		default:
			_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1}`))
		}
	}))
	t.Cleanup(srv.Close)
	cl := bmapi.New("test")
	cl.BaseURL = srv.URL + "/v2/"

	mc := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}
	if !duplex {
		mc = &MMDVMConfig{Duplex: bp(false), RXFreqHz: 438800000}
	}
	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	cfg.Station.ESSID, cfg.Station.ESSIDDuplex = "01", "01" // the same device ID, Duplex or not
	vals := map[string]string{"dmr_id": "1234567", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew"}
	if key != "" {
		vals["bm_api_key"] = key
	}
	cfg.Modes[mode.BM] = mode.Settings{Values: vals}
	cfg.Modes[mode.AllStar] = mode.Settings{Values: map[string]string{"node": "1999"}}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	opt := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl, Now: r.clock,
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), BMKeepTick: time.Hour,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.BM {
				r.fake = &expFake{quietFake: &quietFake{bmHookFake: &bmHookFake{Fake: f}}}
				return r.fake, nil
			}
			return f, nil
		}}
	if duplex {
		opt.RF = &slotRF{slots: []int{1, 2}}
	}
	e, err := New(cfg, opt)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	r.e = e
	if err := e.Select(context.Background(), mode.BM, &mode.Target{ID: "91", Slot: slot}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	r.in = e.modes[mode.BM]
	e.mu.Unlock()
	r.fake.set(dv.Expiry{TG: 91, Slot: slot, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	return r
}

func (r *expRig) step(k *bmKeeper) { r.e.bmKeepStep(context.Background(), r.in, k) }
func (r *expRig) connected() bool {
	st := r.fake.Status()
	return st.State == mode.StateConnected && st.Target != nil
}
func (r *expRig) quiets() int {
	r.fake.mu2.Lock()
	defer r.fake.mu2.Unlock()
	return r.fake.quiets
}

const expKey = "eyJ0ZXN0IjoxfQ.e30.c2ln"

// The talkgroup is not in the profile 30 seconds after the expiry: the mode
// is unlinked quietly (also without an API key), nothing is sent to
// BrandMeister, and the tune is kept as unlinked.
func TestBMExpiryDisconnects(t *testing.T) {
	for _, key := range []string{"", expKey} {
		r := newExpRig(t, true, 2, key)
		var k bmKeeper
		r.step(&k) // login fetch (duplex)
		r.advance(15*time.Minute + 29*time.Second)
		r.step(&k) // the periodic fetch (5 minutes) is due, the expiry check is not
		if !r.connected() || r.quiets() != 0 {
			t.Fatalf("key %q: disconnected before the grace time", key)
		}
		before := r.fetches()
		r.advance(time.Second)
		r.step(&k)
		if r.fetches() != before+1 {
			t.Fatalf("key %q: fetches %d, want %d", key, r.fetches(), before+1)
		}
		if r.connected() || r.quiets() != 1 || discs(r.fake.quietFake) != 0 {
			t.Fatalf("key %q: connected %v, quiet %d, plain %d", key, r.connected(), r.quiets(), discs(r.fake.quietFake))
		}
		if s := r.sent(); len(s) != 0 {
			t.Fatalf("key %q: sent to BrandMeister: %v", key, s)
		}
		tu, ok := r.e.tuneOf(mode.BM)
		if !ok || !tu.Unlinked || tu.Target == nil || tu.Target.ID != "91" {
			t.Fatalf("key %q: tune %+v", key, tu)
		}
	}
}

// A simplex hat works too, with the simplex slot.
func TestBMExpirySimplex(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	var k bmKeeper
	r.advance(16 * time.Minute)
	r.step(&k)
	if r.connected() || r.quiets() != 1 {
		t.Fatalf("connected %v, quiet %d", r.connected(), r.quiets())
	}
	// Listed on the simplex slot: stays.
	r2 := newExpRig(t, false, 0, "")
	r2.setProfile(`{"staticSubscriptions":[],"dynamicSubscriptions":{"0":{"91":4102444800}},"timedSubscriptions":{},"autoStatic":null}`, false)
	var k2 bmKeeper
	r2.advance(16 * time.Minute)
	r2.step(&k2)
	if !r2.connected() {
		t.Fatal("disconnected a listed talkgroup on simplex")
	}
}

// A talkgroup that BrandMeister still lists (dynamic, static or auto-static)
// stays connected; the next look is a minute later, or at the moved expiry.
func TestBMExpiryStillListed(t *testing.T) {
	for _, p := range []string{
		`{"staticSubscriptions":[],"dynamicSubscriptions":{"2":{"91":4102444800}},"timedSubscriptions":{},"autoStatic":null}`,
		`{"staticSubscriptions":[{"talkgroup":91,"slot":2}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`,
	} {
		r := newExpRig(t, true, 2, expKey)
		r.setProfile(p, false)
		var k bmKeeper
		r.step(&k)
		r.advance(16 * time.Minute)
		n := r.fetches()
		r.step(&k)
		if !r.connected() || r.fetches() != n+1 {
			t.Fatalf("connected %v, fetches %d", r.connected(), r.fetches()-n)
		}
		r.advance(10 * time.Second)
		r.step(&k) // not again within a minute
		if r.fetches() != n+1 {
			t.Fatalf("fetched again at once: %d", r.fetches()-n)
		}
		// The expiry moved later (BrandMeister's own): wait for it.
		r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.clock().Add(10 * time.Minute)}, true)
		r.advance(3 * time.Minute)
		r.step(&k)
		if r.fetches() != n+1 {
			t.Fatalf("fetched before the moved expiry: %d", r.fetches()-n)
		}
		// The same talkgroup on the other slot does not count.
		r.setProfile(`{"staticSubscriptions":[{"talkgroup":91,"slot":1}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`, false)
		r.advance(8 * time.Minute)
		r.step(&k)
		if r.connected() {
			t.Fatal("a static on the other slot kept the link")
		}
	}
}

// A static (the mode knows it) has no expiry, so nothing is fetched.
func TestBMExpiryStaticNever(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	r.fake.set(dv.Expiry{}, false)
	var k bmKeeper
	r.advance(2 * time.Hour)
	r.step(&k)
	if !r.connected() || r.fetches() != 0 {
		t.Fatalf("connected %v, fetches %d", r.connected(), r.fetches())
	}
}

// A key-up after the expiry and before the check keeps the link, and so does
// one that moved the expiry.
func TestBMExpiryKeyUp(t *testing.T) {
	r := newExpRig(t, true, 2, "")
	var k bmKeeper
	r.step(&k)
	r.advance(16 * time.Minute)
	// Keyed after the planned expiry, in the middle of the check: the mode
	// reports it by the time the check takes the lock.
	r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.clock().Add(15 * time.Minute), Keyed: r.clock()}, true)
	r.step(&k)
	if !r.connected() {
		t.Fatal("disconnected after a key-up")
	}
	r.advance(15*time.Minute + 31*time.Second)
	r.step(&k)
	if r.connected() {
		t.Fatal("not disconnected after the new expiry")
	}
}

// A key-up after the expiry that the mode counts as expired still (Keyed after
// the planned At while At is in the past) is no disconnect either.
func TestBMExpiryKeyedAfterPlanned(t *testing.T) {
	r := newExpRig(t, true, 2, "")
	r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.clock().Add(-time.Minute), Keyed: r.clock().Add(time.Second)}, true)
	var k bmKeeper
	// The step plans At; Keyed is after it, so the check never disconnects.
	r.step(&k)
	if !r.connected() {
		t.Fatal("disconnected despite a key-up after the expiry")
	}
}

// A failed fetch disconnects nothing and is retried after a minute.
func TestBMExpiryFetchFails(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	r.setProfile("", true)
	var k bmKeeper
	r.advance(16 * time.Minute)
	r.step(&k)
	n := r.fetches()
	if n != 1 || !r.connected() {
		t.Fatalf("fetches %d, connected %v", n, r.connected())
	}
	r.advance(59 * time.Second)
	r.step(&k)
	if r.fetches() != n || !r.connected() {
		t.Fatalf("retried early: %d", r.fetches())
	}
	r.advance(time.Second)
	r.step(&k)
	if r.fetches() != n+1 || !r.connected() {
		t.Fatalf("no retry after a minute: %d", r.fetches())
	}
	r.setProfile(emptyProfile, false)
	r.advance(time.Minute)
	r.step(&k)
	if r.connected() {
		t.Fatal("not disconnected after the fetch worked")
	}
}

// Not for another active mode, nor for a private call.
func TestBMExpiryOnlyForActiveBM(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	if err := r.e.Select(context.Background(), mode.AllStar, nil); err != nil {
		t.Fatal(err)
	}
	var k bmKeeper
	r.advance(2 * time.Hour)
	r.step(&k)
	if r.fetches() != 0 || r.quiets() != 0 {
		t.Fatalf("fetches %d quiets %d", r.fetches(), r.quiets())
	}
}

// A key-up schedules one profile re-read 20 s later; many key-ups share it,
// and the once-a-minute limit defers it instead of dropping it.
func TestBMKeyUpReread(t *testing.T) {
	r := newExpRig(t, true, 2, "")
	var k bmKeeper
	r.step(&k) // login fetch; the cache is fresh now; the tune's key-up is the baseline
	r.advance(2 * time.Minute)
	r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	base := r.fetches()
	r.step(&k) // sees the key-up, schedules
	r.advance(5 * time.Second)
	r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	r.step(&k) // a second key-up: still one pending
	r.advance(10 * time.Second)
	r.step(&k)
	if r.fetches() != base {
		t.Fatalf("fetched early: %d, want %d", r.fetches(), base)
	}
	r.advance(10 * time.Second) // 25 s after the first, 20 s after the second
	r.step(&k)
	if r.fetches() != base+1 {
		t.Fatalf("fetches %d, want %d", r.fetches(), base+1)
	}
	r.advance(time.Minute)
	r.step(&k)
	if r.fetches() != base+1 {
		t.Fatalf("re-read again without a key-up: %d", r.fetches())
	}

	// Rate limited: the cache is fresh at the due time, so it waits.
	r.fake.set(dv.Expiry{TG: 91, Slot: 2, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	r.step(&k)
	r.e.bm.invalidate()
	r.e.bmState(context.Background(), false) // someone else fetched just now
	fetched := r.fetches()
	r.advance(bmKeyReread)
	r.step(&k)
	if r.fetches() != fetched {
		t.Fatalf("fetched within a minute of the last: %d, want %d", r.fetches(), fetched)
	}
	r.advance(bmCacheTTL)
	r.step(&k)
	if r.fetches() != fetched+1 {
		t.Fatalf("deferred re-read lost: %d, want %d", r.fetches(), fetched+1)
	}
}

// A tune to a talkgroup (another one, or one after not being connected) is
// read at once past the 60 s cache, on a duplex hat, a simplex hat and Split
// alike; a newer tune replaces the follow-up.
func TestBMTuneReread(t *testing.T) {
	for _, duplex := range []bool{true, false} {
		r := newExpRig(t, duplex, 2, "")
		if !duplex {
			r = newExpRig(t, false, 0, "")
		}
		var k bmKeeper
		r.step(&k) // login; the baseline
		r.advance(5 * time.Second)
		base := r.fetches()
		r.step(&k)
		if r.fetches() != base {
			t.Fatalf("duplex %v: fetched without a tune: %d, want %d", duplex, r.fetches(), base)
		}
		slot := 2
		if !duplex {
			slot = 0
		}
		// A tune 5 s after the last fetch: the cache is fresh, yet it is read.
		r.fake.set(dv.Expiry{TG: 92, Slot: slot, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
		r.step(&k)
		if r.fetches() != base+1 {
			t.Fatalf("duplex %v: fetches %d, want %d", duplex, r.fetches(), base+1)
		}
		// The cache serves /api/bm from that read.
		if st := r.e.BMCard(context.Background()); st.FetchedAt != r.now {
			t.Fatalf("duplex %v: card not refreshed: %v", duplex, st.FetchedAt)
		}
		if r.fetches() != base+1 {
			t.Fatalf("duplex %v: the card fetched again", duplex)
		}
		// A newer tune replaces the follow-up: its 2 minutes count from there.
		r.advance(5 * time.Second)
		r.fake.set(dv.Expiry{TG: 93, Slot: slot, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
		r.step(&k)
		if r.fetches() != base+2 {
			t.Fatalf("duplex %v: second tune: fetches %d, want %d", duplex, r.fetches(), base+2)
		}
		if f := k.follow[slot]; f == nil || f.tg != 93 {
			t.Fatalf("duplex %v: follow-up %+v", duplex, f)
		}
	}
}

const tuneListed = `{"autoStatic":{"talkgroup":3100,"repeaterid":316442901},"dynamicSubscriptions":[{"talkgroup":3100,"repeaterid":316442901,"slot":0,"timeout":1796534011}]}`

// The follow-up reads every 10 s until the profile lists the talkgroup, then
// stops; a key-up still schedules its own re-read.
func TestBMTuneFollowStops(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	var k bmKeeper
	r.step(&k) // login
	r.advance(time.Minute)
	base := r.fetches()
	r.fake.set(dv.Expiry{TG: 3100, Slot: 0, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	r.step(&k)
	if r.fetches() != base+1 {
		t.Fatalf("no immediate read: %d", r.fetches()-base)
	}
	r.advance(9 * time.Second)
	r.step(&k)
	if r.fetches() != base+1 {
		t.Fatalf("followed up early: %d", r.fetches()-base)
	}
	r.advance(time.Second)
	r.step(&k)
	r.advance(10 * time.Second)
	r.step(&k)
	if r.fetches() != base+3 {
		t.Fatalf("follow-ups %d, want 2 more", r.fetches()-base-1)
	}
	r.setProfile(tuneListed, false)
	r.advance(10 * time.Second)
	r.step(&k)
	if r.fetches() != base+4 {
		t.Fatalf("fetches %d", r.fetches()-base)
	}
	for i := 0; i < 6; i++ {
		r.advance(10 * time.Second)
		r.step(&k)
	}
	if r.fetches() != base+4 {
		t.Fatalf("kept reading after the talkgroup was listed: %d", r.fetches()-base)
	}
	if len(k.follow) != 0 {
		t.Fatalf("follow-up left: %+v", k.follow)
	}
}

// With the talkgroup never listed the follow-ups stop after two minutes.
func TestBMTuneFollowCap(t *testing.T) {
	r := newExpRig(t, false, 0, "")
	var k bmKeeper
	r.step(&k)
	r.advance(time.Minute)
	base := r.fetches()
	r.fake.set(dv.Expiry{TG: 3100, Slot: 0, At: r.now.Add(15 * time.Minute), Keyed: r.now}, true)
	r.step(&k)
	for i := 0; i < 11; i++ {
		r.advance(10 * time.Second)
		r.step(&k)
	}
	if got := r.fetches() - base; got != 12 {
		t.Fatalf("reads in the first 110 s: %d, want 12", got)
	}
	r.advance(10 * time.Second) // 2 minutes
	r.step(&k)
	r.advance(10 * time.Second)
	r.step(&k)
	if got := r.fetches() - base; got != 12 {
		t.Fatalf("read after the cap: %d", got)
	}
	if len(k.follow) != 0 {
		t.Fatalf("follow-up left: %+v", k.follow)
	}
}
