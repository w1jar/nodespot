package node

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// quietFake is a BrandMeister mode that can disconnect without a kerchunk.
type quietFake struct {
	*bmHookFake
	mu2    sync.Mutex
	quiets int
}

func (f *quietFake) DisconnectQuiet(ctx context.Context) error {
	f.mu2.Lock()
	f.quiets++
	f.mu2.Unlock()
	f.SetTarget(nil)
	f.SetState(mode.StateReady, "", "")
	return nil
}

type dropRig struct {
	e    *Engine
	fake *quietFake

	mu       sync.Mutex
	calls    []string // API paths, in order
	failDrop bool
	subs     string // profile body
}

func (r *dropRig) paths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func (r *dropRig) drops() (n []string) {
	for _, p := range r.paths() {
		if strings.Contains(p, "/action/dropDynamicGroups/") {
			n = append(n, p[strings.LastIndex(p, "/")+1:])
		}
	}
	return
}

func newDropRig(t *testing.T, duplex bool, key string) *dropRig {
	t.Helper()
	r := &dropRig{subs: `{"staticSubscriptions":[],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.calls = append(r.calls, req.URL.Path)
		fail, subs := r.failDrop, r.subs
		r.mu.Unlock()
		switch {
		case strings.Contains(req.URL.Path, "/action/"):
			if fail {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case strings.HasSuffix(req.URL.Path, "/profile"):
			_, _ = w.Write([]byte(subs))
		case strings.HasSuffix(req.URL.Path, "/static"):
			_, _ = w.Write([]byte(`[]`))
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
	vals := map[string]string{"dmr_id": "1234567", "essid": "01", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew"}
	if key != "" {
		vals["bm_api_key"] = key
	}
	cfg.Modes[mode.BM] = mode.Settings{Values: vals}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	opt := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl,
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.Resolved(),
		BMKeepTick: time.Hour, BMRefetchDelay: 20 * time.Millisecond,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.BM {
				r.fake = &quietFake{bmHookFake: &bmHookFake{Fake: f}}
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
	if err := e.Select(context.Background(), mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

const dropKey = "eyJ0ZXN0IjoxfQ.e30.c2ln"

func (r *dropRig) tune(t *testing.T, id string, slot int) {
	t.Helper()
	if err := r.e.Select(context.Background(), mode.BM, &mode.Target{ID: id, Slot: slot}); err != nil {
		t.Fatal(err)
	}
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A tune to another talkgroup on the slot clears the slot through the API
// first, once the mode is linked; the first tune (nothing linked) does not.
func TestBMDropBeforeTune(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	if d := r.drops(); len(d) != 0 {
		t.Fatalf("first tune dropped %v", d)
	}
	r.tune(t, "3100", 2)
	if d := r.drops(); !eq(d, []string{"2"}) {
		t.Fatalf("drops %v", d)
	}
	r.fake.mu.Lock()
	dropped := append([]int(nil), r.fake.dropped...)
	r.fake.mu.Unlock()
	if len(dropped) != 1 || dropped[0] != 2 {
		t.Fatalf("mode told %v", dropped)
	}
	// The same talkgroup again is no switch.
	r.tune(t, "3100", 2)
	if d := r.drops(); len(d) != 1 {
		t.Fatalf("drops %v", d)
	}
}

// Moving to the other slot clears the old slot.
func TestBMDropOldSlotOnSlotSwitch(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	r.tune(t, "91", 2)
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
}

// A simplex hat drops the simplex slot.
func TestBMDropSimplex(t *testing.T) {
	r := newDropRig(t, false, dropKey)
	r.tune(t, "91", 0)
	r.tune(t, "3100", 0)
	if d := r.drops(); !eq(d, []string{"0"}) {
		t.Fatalf("drops %v", d)
	}
}

// Without a key nothing is called.
func TestBMDropNoKey(t *testing.T) {
	r := newDropRig(t, true, "")
	r.tune(t, "91", 2)
	r.tune(t, "3100", 2)
	if err := r.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, p := range r.paths() {
		if strings.Contains(p, "/action/") {
			t.Fatalf("API called: %s", p)
		}
	}
	r.fake.mu2.Lock()
	defer r.fake.mu2.Unlock()
	if r.fake.quiets != 0 {
		t.Fatal("quiet disconnect without a key")
	}
}

// A failed drop still tunes.
func TestBMDropFailureStillTunes(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	r.mu.Lock()
	r.failDrop = true
	r.mu.Unlock()
	r.tune(t, "3100", 2)
	if st := r.fake.Status(); st.Target == nil || st.Target.ID != "3100" {
		t.Fatalf("target %+v", st.Target)
	}
}

// A disconnect clears the slot through the API and sends no kerchunk.
func TestBMDisconnectDropsQuietly(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	if err := r.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
	r.fake.mu2.Lock()
	q := r.fake.quiets
	r.fake.mu2.Unlock()
	if q != 1 {
		t.Fatalf("quiet disconnects %d", q)
	}
	if n := discs(r.fake); n != 0 {
		t.Fatalf("plain disconnects (TG 4000) %d", n)
	}
}

// When the API fails the plain disconnect (TG 4000) is the fallback.
func TestBMDisconnectFallsBack(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	r.mu.Lock()
	r.failDrop = true
	r.mu.Unlock()
	if err := r.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.fake.mu2.Lock()
	q := r.fake.quiets
	r.fake.mu2.Unlock()
	if q != 0 || discs(r.fake) != 1 {
		t.Fatalf("quiet %d plain %d", q, discs(r.fake))
	}
}

// After a tune that dropped dynamics, the talkgroup is linked once more when
// BrandMeister does not list it; when it lists it, nothing happens.
func TestBMVerifyRelinks(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	r.tune(t, "3100", 2) // profile is empty: 3100 is missing
	waitUntil(t, func() bool { return len(r.fake.Fake.Connects()) == 3 })
	time.Sleep(150 * time.Millisecond)
	if n := len(r.fake.Fake.Connects()); n != 3 {
		t.Fatalf("connects %d, want 3 (one re-link)", n)
	}
	if d := r.drops(); len(d) != 1 {
		t.Fatalf("the re-link dropped again: %v", d)
	}

	r.mu.Lock()
	r.subs = `{"staticSubscriptions":[],"dynamicSubscriptions":{"2":{"91":1795953600}},"timedSubscriptions":{},"autoStatic":null}`
	r.mu.Unlock()
	r.tune(t, "91", 2)
	time.Sleep(250 * time.Millisecond)
	if n := len(r.fake.Fake.Connects()); n != 4 {
		t.Fatalf("connects %d, want 4 (no re-link)", n)
	}
}

func discs(f *quietFake) int { _, _, d, _ := f.Fake.Counts(); return d }

func waitUntil(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}
