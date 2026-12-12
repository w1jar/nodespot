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
	subs     string        // profile body
	hold     chan struct{} // when set, a drop answers once it is closed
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
	mc := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}
	if !duplex {
		mc = &MMDVMConfig{Duplex: bp(false), RXFreqHz: 438800000}
	}
	return newDropRigMC(t, duplex, mc, key)
}

// newDropRigMC is newDropRig with the MMDVM settings given (duplex: the hat has two RF slots).
func newDropRigMC(t *testing.T, duplex bool, mc *MMDVMConfig, key string) *dropRig {
	t.Helper()
	r := &dropRig{subs: `{"staticSubscriptions":[],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.calls = append(r.calls, req.URL.Path)
		fail, subs, hold := r.failDrop, r.subs, r.hold
		r.mu.Unlock()
		switch {
		case strings.Contains(req.URL.Path, "/action/"):
			if hold != nil {
				<-hold
			}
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

	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	cfg.Station.ESSID = "01" // the same device ID in every Timeslots
	vals := map[string]string{"dmr_id": "1234567", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew"}
	if key != "" {
		vals["bm_api_key"] = key
	}
	cfg.Modes[mode.BM] = mode.Settings{Values: vals}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	opt := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl,
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station),
		BMKeepTick: time.Hour,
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

// Stopping the BrandMeister mode (powering it off) clears the linked slot
// through the API, quietly: no kerchunk, the plain disconnect is not used.
// Switching to another mode keeps it linked in the background: nothing is
// dropped.
func TestBMStopDropsDynamics(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   string
		want []string
	}{{"stop", "", []string{"1"}}, {"another mode", mode.TGIF, nil}} {
		r := newDropRig(t, true, dropKey)
		r.tune(t, "91", 1)
		if err := r.e.Select(context.Background(), tc.to, nil); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		r.e.bmStopDrops.Wait()
		if d := r.drops(); !eq(d, tc.want) {
			t.Errorf("%s: drops %v", tc.name, d)
		}
		if n := discs(r.fake); n != 0 {
			t.Errorf("%s: plain disconnects (TG 4000) %d", tc.name, n)
		}
	}
}

// Leaving BrandMeister does not wait for the API drop: the switch returns
// while BrandMeister is still answering. Starting BrandMeister again waits for
// it, so the late drop cannot clear the talkgroup the new start links to.
func TestBMStopDropDoesNotHoldTheSwitch(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	hold := make(chan struct{})
	r.mu.Lock()
	r.hold = hold
	r.mu.Unlock()
	t0 := time.Now()
	if err := r.e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("the switch waited %v for the drop", d)
	}
	back := make(chan error, 1)
	go func() { back <- r.e.Select(context.Background(), mode.BM, nil) }()
	select {
	case err := <-back:
		t.Fatalf("BrandMeister started before the drop ended (err %v)", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(hold)
	select {
	case err := <-back:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("BrandMeister did not start after the drop")
	}
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
}

// A simplex hat drops the simplex slot on stop; nothing linked, nothing dropped.
func TestBMStopSimplexAndNothingLinked(t *testing.T) {
	r := newDropRig(t, false, dropKey)
	r.tune(t, "91", 0)
	if err := r.e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	r.e.bmStopDrops.Wait()
	if d := r.drops(); !eq(d, []string{"0"}) {
		t.Fatalf("drops %v", d)
	}
	r = newDropRig(t, true, dropKey) // selected, no talkgroup
	if err := r.e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); len(d) != 0 {
		t.Fatalf("dropped with nothing linked: %v", d)
	}
}

// Without an API key a stop calls nothing; a failed drop does not stop the stop.
func TestBMStopNoKeyAndFailure(t *testing.T) {
	r := newDropRig(t, true, "")
	r.tune(t, "91", 1)
	if err := r.e.Select(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range r.paths() {
		if strings.Contains(p, "/action/") {
			t.Fatalf("API called: %s", p)
		}
	}
	r = newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	r.mu.Lock()
	r.failDrop = true
	r.mu.Unlock()
	if err := r.e.Select(context.Background(), "", nil); err != nil {
		t.Fatalf("a failed drop failed the stop: %v", err)
	}
	if s := r.e.Status(); s.Active != "" {
		t.Errorf("still active: %+v", s)
	}
}

// A clean shutdown drops too, once.
func TestBMCloseDropsDynamics(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	if err := r.e.Close(); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"2"}) {
		t.Fatalf("drops %v", d)
	}
}

// A Timeslots switch drops once: the quiet drop before it forgets the target,
// so stopping the mode drops nothing more.
func TestBMTimeslotsSwitchDropsOnce(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 1)
	st := r.e.Config().Station
	m := *st.Radio.MMDVM
	m.Split = true
	st.Radio.MMDVM = &m
	if err := r.e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
}

// The login drop of an idle slot (Env.BMDropDynamics): the API with a key,
// the simplex slot on a simplex hat, nothing without a key.
func TestBMDropNetSlotAtLogin(t *testing.T) {
	ctx := context.Background()
	r := newDropRig(t, true, dropKey)
	if !r.e.bmDropNetSlot(ctx, 1) || !r.e.bmDropNetSlot(ctx, 2) {
		t.Fatal("drop failed")
	}
	if d := r.drops(); !eq(d, []string{"1", "2"}) {
		t.Fatalf("duplex drops %v", d)
	}
	r = newDropRig(t, false, dropKey)
	r.e.bmDropNetSlot(ctx, 2)
	if d := r.drops(); !eq(d, []string{"0"}) {
		t.Fatalf("simplex drops %v", d)
	}
	r = newDropRig(t, true, "")
	if r.e.bmDropNetSlot(ctx, 1) {
		t.Fatal("dropped without a key")
	}
	for _, p := range r.paths() {
		if strings.Contains(p, "/action/") {
			t.Fatalf("API called without a key: %s", p)
		}
	}
}

// A mode built by the engine gets the drop for its Env.
func TestBMEnvHasDrop(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	if r.e.env(r.e.cfg).BMDropDynamics == nil {
		t.Fatal("no BMDropDynamics in the mode Env")
	}
}
