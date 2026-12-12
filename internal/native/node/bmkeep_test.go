package node

import (
	"context"
	"errors"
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

// keepRig is a node with a BrandMeister mode on a fake clock, and a fake
// BrandMeister that counts profile requests.
type keepRig struct {
	e    *Engine
	fake *bmHookFake
	in   *instance

	mu       sync.Mutex
	now      time.Time
	profiles int
	failing  bool
}

type keepOpts struct {
	duplex    bool
	noRF      bool
	conn      string
	timeslots string
	split     bool
	// handler replaces the fake BrandMeister; apiKey saves an API key;
	// staticsPath is where the node keeps the remembered timeslots.
	handler     http.Handler
	apiKey      string
	staticsPath string
}

func (r *keepRig) clock() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }
func (r *keepRig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}
func (r *keepRig) fetches() int { r.mu.Lock(); defer r.mu.Unlock(); return r.profiles }
func (r *keepRig) fail(f bool)  { r.mu.Lock(); r.failing = f; r.mu.Unlock() }
func (r *keepRig) factsTold() int {
	r.fake.mu.Lock()
	defer r.fake.mu.Unlock()
	return len(r.fake.facts)
}

func newKeepRig(t *testing.T, o keepOpts) *keepRig {
	t.Helper()
	return newKeepRigWith(t, o, time.Hour)
}

func newKeepRigWith(t *testing.T, o keepOpts, tick time.Duration) *keepRig {
	t.Helper()
	r := &keepRig{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/profile") {
			r.mu.Lock()
			r.profiles++
			failing := r.failing
			r.mu.Unlock()
			if failing {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(`{"staticSubscriptions":[{"talkgroup":91,"slot":1}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1}`))
	})
	if o.handler != nil {
		h = o.handler
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cl := bmapi.New("test")
	cl.BaseURL = srv.URL + "/v2/"

	mc := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}
	if o.split {
		mc = &MMDVMConfig{Split: true, RXFreqHz: 438800000, TXFreqHz: 446000000}
	} else if !o.duplex {
		mc = &MMDVMConfig{Duplex: bp(false), RXFreqHz: 438800000}
	}
	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	cfg.Station.ESSID = "01" // the same device ID in every Timeslots
	conn := o.conn
	if conn == "" {
		conn = "homebrew"
	}
	vals := map[string]string{"dmr_id": "1234567", "password": "test-bm-secret", "address": "master.example.net", "connection": conn}
	if o.timeslots != "" {
		vals["timeslots"] = o.timeslots
	}
	if o.apiKey != "" {
		vals[dv.KeyBMAPIKey] = o.apiKey
	}
	cfg.Modes[mode.BM] = mode.Settings{Values: vals}
	cfg.Modes[mode.AllStar] = mode.Settings{Values: map[string]string{"node": "1999"}}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	opt := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl, Now: r.clock,
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), BMKeepTick: tick, BMStaticsPath: o.staticsPath,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.BM {
				r.fake = &bmHookFake{Fake: f}
				return r.fake, nil
			}
			return f, nil
		}}
	if !o.noRF {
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
	if err := e.Select(context.Background(), mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	r.in = e.modes[mode.BM]
	e.mu.Unlock()
	return r
}

// step runs one look of the background fetch with the engine's own state.
func (r *keepRig) step(k *bmKeeper) { r.e.bmKeepStep(context.Background(), r.in, k) }

// The profile is fetched when the mode has logged in, then every 5 minutes;
// a failed fetch is tried again after a minute; the cache is shared with the
// card, so a fetch the card made counts, and BrandMeister is asked at most
// once a minute.
func TestBMKeepSchedule(t *testing.T) {
	r := newKeepRig(t, keepOpts{duplex: true})
	var k bmKeeper
	r.step(&k)
	if r.fetches() != 1 || r.factsTold() != 1 {
		t.Fatalf("after the login: %d fetches, %d facts", r.fetches(), r.factsTold())
	}
	r.advance(bmKeepEvery - time.Second)
	r.step(&k)
	if r.fetches() != 1 {
		t.Fatalf("fetched before 5 minutes: %d", r.fetches())
	}
	r.advance(time.Second)
	r.step(&k)
	if r.fetches() != 2 || r.factsTold() != 2 {
		t.Fatalf("at 5 minutes: %d fetches, %d facts", r.fetches(), r.factsTold())
	}
	r.step(&k) // again at once: not due
	if r.fetches() != 2 {
		t.Fatalf("fetched twice at once: %d", r.fetches())
	}

	// The card's fetch counts: the next one is 5 minutes after it.
	r.advance(4 * time.Minute)
	if st := r.e.BMCard(context.Background()); st.Error != "" {
		t.Fatal(st.Error)
	}
	if r.fetches() != 3 {
		t.Fatalf("card fetch: %d", r.fetches())
	}
	r.advance(4 * time.Minute)
	r.step(&k)
	if r.fetches() != 3 {
		t.Fatalf("fetched 4 minutes after the card: %d", r.fetches())
	}
	r.advance(time.Minute)
	r.fail(true)
	r.step(&k)
	if r.fetches() != 4 {
		t.Fatalf("due fetch: %d", r.fetches())
	}
	// A failed fetch is retried after a minute, no sooner.
	r.advance(bmKeepRetry - time.Second)
	r.step(&k)
	if r.fetches() != 4 {
		t.Fatalf("retried at once: %d", r.fetches())
	}
	r.advance(time.Second)
	r.step(&k)
	if r.fetches() != 5 {
		t.Fatalf("no retry after a minute: %d", r.fetches())
	}
	r.fail(false)
	r.advance(bmKeepRetry)
	r.step(&k)
	if r.fetches() != 6 || r.factsTold() != 4 {
		t.Fatalf("recovered: %d fetches, %d facts", r.fetches(), r.factsTold())
	}
}

// A new login fetches (within the cache rule) and tells the mode again.
func TestBMKeepLogin(t *testing.T) {
	r := newKeepRig(t, keepOpts{duplex: true})
	var k bmKeeper
	r.step(&k)
	r.advance(10 * time.Second)
	// The mode loses its login and gets it back: a login within the
	// minute is served by the cache, but the mode is told again.
	r.fake.SetState(mode.StateStarting, "logging in", "")
	r.step(&k)
	r.fake.SetState(mode.StateReady, "", "")
	r.step(&k)
	if r.fetches() != 1 {
		t.Errorf("fetched twice within a minute: %d", r.fetches())
	}
	if r.factsTold() != 2 {
		t.Errorf("facts told %d times, want 2", r.factsTold())
	}
	r.advance(time.Minute)
	r.fake.SetState(mode.StateStarting, "logging in", "")
	r.step(&k)
	r.fake.SetState(mode.StateConnected, "TG 91", "")
	r.step(&k)
	if r.fetches() != 2 {
		t.Errorf("no fetch after a login a minute later: %d", r.fetches())
	}
}

// In Split timeslots the mode logs in as a simplex hotspot on one slot; the
// profile is still fetched on login and every 5 minutes, and the mode is told.
func TestBMKeepSplit(t *testing.T) {
	r := newKeepRig(t, keepOpts{duplex: true, split: true})
	if !r.in.env.RFSplit || r.in.env.RFBothSlots {
		t.Fatalf("env %+v, want Split", r.in.env)
	}
	var k bmKeeper
	r.step(&k)
	if r.fetches() != 1 || r.factsTold() != 1 {
		t.Fatalf("login: %d fetches, %d facts told", r.fetches(), r.factsTold())
	}
	r.advance(bmKeepEvery - time.Second)
	r.step(&k)
	if r.fetches() != 1 {
		t.Errorf("fetched early: %d", r.fetches())
	}
	r.advance(2 * time.Second)
	r.step(&k)
	if r.fetches() != 2 {
		t.Errorf("no fetch after 5 minutes: %d", r.fetches())
	}
	// A new login within the cache's minute tells the mode again.
	r.advance(10 * time.Second)
	r.fake.SetState(mode.StateStarting, "logging in", "")
	r.step(&k)
	r.fake.SetState(mode.StateReady, "", "")
	r.step(&k)
	if r.fetches() != 2 || r.factsTold() != 3 {
		t.Errorf("re-login: %d fetches, %d facts told", r.fetches(), r.factsTold())
	}
}

// Nothing is fetched without a duplex hat on Homebrew, with the mode
// stopped, not logged in or not the active one.
func TestBMKeepNoFetch(t *testing.T) {
	for _, c := range []struct {
		name string
		o    keepOpts
	}{
		{"simplex hat", keepOpts{duplex: false}},
		{"rewind", keepOpts{duplex: true, conn: "rewind"}},
		{"no hat", keepOpts{duplex: true, noRF: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newKeepRig(t, c.o)
			var k bmKeeper
			for range 3 {
				r.step(&k)
				r.advance(6 * time.Minute)
			}
			if r.fetches() != 0 {
				t.Errorf("%d fetches", r.fetches())
			}
		})
	}
	t.Run("not logged in", func(t *testing.T) {
		r := newKeepRig(t, keepOpts{duplex: true})
		r.fake.SetState(mode.StateStarting, "logging in", "")
		var k bmKeeper
		r.step(&k)
		if r.fetches() != 0 {
			t.Errorf("%d fetches", r.fetches())
		}
	})
	t.Run("other mode", func(t *testing.T) {
		r := newKeepRig(t, keepOpts{duplex: true})
		if err := r.e.Select(context.Background(), mode.AllStar, nil); err != nil {
			t.Fatal(err)
		}
		var k bmKeeper
		r.step(&k)
		if r.fetches() != 0 {
			t.Errorf("%d fetches", r.fetches())
		}
	})
	t.Run("stopped", func(t *testing.T) {
		r := newKeepRig(t, keepOpts{duplex: true})
		_ = r.fake.Stop()
		var k bmKeeper
		r.step(&k)
		if r.fetches() != 0 {
			t.Errorf("%d fetches", r.fetches())
		}
	})
}

// The loop itself runs on its tick and ends with the engine.
func TestBMKeepLoopRuns(t *testing.T) {
	r2 := newKeepRigWith(t, keepOpts{duplex: true}, 10*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for r2.fetches() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if r2.fetches() == 0 {
		t.Fatal("the background loop never fetched")
	}
}

// Timeslots on the BrandMeister mode: ModeInfo shows the one slot and a
// target gets it whatever slot it names.
func TestTimeslotsOneSlot(t *testing.T) {
	r := newKeepRig(t, keepOpts{duplex: true, timeslots: "1"})
	for _, mi := range r.e.Modes() {
		if mi.Name == mode.BM && (len(mi.Slots) != 1 || mi.Slots[0] != 1 || mi.Slot != 1) {
			t.Errorf("ModeInfo slots %v slot %d", mi.Slots, mi.Slot)
		}
	}
	ctx := context.Background()
	if err := r.e.Connect(ctx, mode.Target{ID: "92", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, r.fake.Fake); got.Slot != 1 {
		t.Errorf("connect %+v, want slot 1", got)
	}
	if err := r.e.Connect(ctx, mode.Target{ID: "93"}); err != nil {
		t.Fatal(err)
	}
	if got := lastConnect(t, r.fake.Fake); got.Slot != 1 {
		t.Errorf("connect %+v, want slot 1", got)
	}
	if !r.in.env.RFBothSlots || r.in.env.RFSlot != 1 {
		t.Errorf("env %+v", r.in.env)
	}
	// Both: two slots as before.
	r2 := newKeepRig(t, keepOpts{duplex: true})
	for _, mi := range r2.e.Modes() {
		if mi.Name == mode.BM && len(mi.Slots) != 2 {
			t.Errorf("both: slots %v", mi.Slots)
		}
	}
}

// A tune the mode refuses for the slot reaches the caller with the mode's
// own message, and is not remembered.
func TestTuneStaticOtherSlotRefused(t *testing.T) {
	r := newKeepRig(t, keepOpts{duplex: true})
	msg := "TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1."
	r.fake.ConnectFn = func(tg mode.Target) error {
		if tg.Slot == 2 {
			return &mode.SlotBlockedError{Msg: msg}
		}
		return nil
	}
	err := r.e.Connect(context.Background(), mode.Target{ID: "91", Slot: 2})
	if err == nil || err.Error() != msg {
		t.Fatalf("Connect: %v", err)
	}
	var sb *mode.SlotBlockedError
	if !errors.As(err, &sb) {
		t.Errorf("not a SlotBlockedError: %T", err)
	}
	if tu, _ := r.e.tuneOf(mode.BM); tu.Target != nil && tu.Target.Slot == 2 {
		t.Errorf("the refused tune was remembered: %+v", tu.Target)
	}
	if err := r.e.Connect(context.Background(), mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
}

// A call the mode did not play (neither tuned nor static on its slot) reads
// the profile again, on a simplex hat too, through the cache: a static added
// on BrandMeister's website plays within about a minute.
func TestBMKeepRereadOnUnwanted(t *testing.T) {
	r := newKeepRig(t, keepOpts{})
	var k bmKeeper
	r.step(&k)
	before := r.fetches()
	r.step(&k)
	if r.fetches() != before {
		t.Fatalf("fetched with nothing dropped: %d, was %d", r.fetches(), before)
	}
	r.fake.setWant()
	r.advance(bmCacheTTL)
	r.step(&k)
	if r.fetches() != before+1 {
		t.Fatalf("no read after a dropped call: %d, was %d", r.fetches(), before)
	}
	r.fake.setWant()
	r.advance(bmCacheTTL / 2)
	r.step(&k)
	if r.fetches() != before+1 {
		t.Fatalf("read within the cache: %d", r.fetches())
	}
	r.advance(bmCacheTTL)
	r.fake.setWant()
	r.step(&k)
	if r.fetches() != before+2 {
		t.Fatalf("no read after the cache: %d", r.fetches())
	}
}
