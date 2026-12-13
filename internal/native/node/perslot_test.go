package node

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// slotFake is a BrandMeister mode with a talkgroup per slot, like dv.Mode
// on both slots of a duplex hat.
type slotFake struct {
	*expFake
	smu        sync.Mutex
	slots      map[int]mode.Target
	last       int
	expiries   []dv.Expiry
	slotDiscs  []int
	slotQuiets []int
	onSlot     func(int, *mode.Target)
	open       atomic.Bool // StartsOpen (mode.OpenStarter)
}

func (f *slotFake) PerSlot() bool { return true }

func (f *slotFake) StartsOpen() bool { return f.open.Load() }

func (f *slotFake) Connect(ctx context.Context, t mode.Target) error {
	if err := f.Fake.Connect(ctx, t); err != nil {
		return err
	}
	f.smu.Lock()
	f.slots[t.Slot] = t
	f.last = t.Slot
	f.smu.Unlock()
	return nil
}

func (f *slotFake) Disconnect(ctx context.Context) error {
	f.smu.Lock()
	f.slots = map[int]mode.Target{}
	f.smu.Unlock()
	return f.Fake.Disconnect(ctx)
}

func (f *slotFake) DisconnectQuiet(ctx context.Context) error {
	f.smu.Lock()
	f.slots = map[int]mode.Target{}
	f.smu.Unlock()
	return f.quietFake.DisconnectQuiet(ctx)
}

func (f *slotFake) DisconnectSlot(_ context.Context, s int) error {
	f.smu.Lock()
	f.slotDiscs = append(f.slotDiscs, s)
	f.smu.Unlock()
	f.drop(s)
	return nil
}

func (f *slotFake) DisconnectQuietSlot(_ context.Context, s int) error {
	f.smu.Lock()
	f.slotQuiets = append(f.slotQuiets, s)
	f.smu.Unlock()
	f.drop(s)
	return nil
}

func (f *slotFake) drop(s int) {
	f.smu.Lock()
	delete(f.slots, s)
	var rest *mode.Target
	for _, t := range f.slots {
		c := t
		rest = &c
	}
	f.smu.Unlock()
	f.SetTarget(rest)
	if rest == nil {
		f.SetState(mode.StateReady, "", "")
	}
}

func (f *slotFake) Status() mode.Status {
	st := f.Fake.Status()
	f.smu.Lock()
	defer f.smu.Unlock()
	for s := 1; s <= 2; s++ {
		ss := mode.SlotStatus{Slot: s, State: mode.StateReady}
		if t, ok := f.slots[s]; ok {
			c := t
			ss.Target, ss.State = &c, st.State
		}
		st.Slots = append(st.Slots, ss)
	}
	return st
}

func (f *slotFake) BMExpiries() []dv.Expiry {
	f.smu.Lock()
	defer f.smu.Unlock()
	var out []dv.Expiry
	for _, x := range f.expiries {
		if _, ok := f.slots[x.Slot]; ok {
			out = append(out, x)
		}
	}
	return out
}

func (f *slotFake) OnSlotRetune(fn func(int, *mode.Target)) {
	f.smu.Lock()
	f.onSlot = fn
	f.smu.Unlock()
}

// rfRetune plays an RF call on slot s to t (nil: TG 4000).
func (f *slotFake) rfRetune(s int, t *mode.Target) {
	if t == nil {
		f.drop(s)
	} else {
		_ = f.Connect(context.Background(), *t)
	}
	f.smu.Lock()
	fn := f.onSlot
	f.smu.Unlock()
	fn(s, t)
}

func (f *slotFake) counts() (discs, quiets []int) {
	f.smu.Lock()
	defer f.smu.Unlock()
	return append([]int(nil), f.slotDiscs...), append([]int(nil), f.slotQuiets...)
}

type slotRig struct {
	e    *Engine
	fake *slotFake
	in   *instance
	logs logBuf

	mu       sync.Mutex
	now      time.Time
	calls    []string
	failDrop bool
	// failRemove makes a removal of a static fail with a BrandMeister message.
	failRemove bool
	profile    string
	// statics, when set, is the answer of the static list (else the profile's).
	statics string
}

func (r *slotRig) clock() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }

func (r *slotRig) drops() (n []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.calls {
		if strings.Contains(p, "/action/dropDynamicGroups/") {
			n = append(n, p[strings.LastIndex(p, "/")+1:])
		}
	}
	return
}

func newSlotRig(t *testing.T, key string) *slotRig {
	t.Helper()
	r := &slotRig{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), profile: emptyProfile}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.calls = append(r.calls, req.URL.Path)
		fail, prof, failRm, stat := r.failDrop, r.profile, r.failRemove, r.statics
		r.mu.Unlock()
		switch {
		case failRm && req.Method == http.MethodDelete:
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"message":"not allowed"}`))
		case strings.Contains(req.URL.Path, "/action/"):
			if fail {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case strings.HasSuffix(req.URL.Path, "/profile"):
			_, _ = w.Write([]byte(prof))
		case strings.HasSuffix(req.URL.Path, "/talkgroup"), strings.HasSuffix(req.URL.Path, "/static"):
			// The static list agrees with the profile's.
			if stat != "" {
				_, _ = w.Write([]byte(stat))
				break
			}
			var p struct {
				S json.RawMessage `json:"staticSubscriptions"`
			}
			if json.Unmarshal([]byte(prof), &p) != nil || len(p.S) == 0 || string(p.S) == "null" {
				p.S = json.RawMessage(`[]`)
			}
			_, _ = w.Write(p.S)
		default:
			_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1}`))
		}
	}))
	t.Cleanup(srv.Close)
	cl := bmapi.New("test")
	cl.BaseURL = srv.URL + "/v2/"
	mc := &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}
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
	opt := Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl, Now: r.clock,
		Log:   slog.New(slog.NewTextHandler(&r.logs, nil)),
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), BMKeepTick: time.Hour,
		RF: &slotRF{slots: []int{1, 2}},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.BM {
				r.fake = &slotFake{expFake: &expFake{quietFake: &quietFake{bmHookFake: &bmHookFake{Fake: f}}}, slots: map[int]mode.Target{}}
				return r.fake, nil
			}
			return f, nil
		}}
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
	if !r.in.env.RFBothSlots {
		t.Fatal("not on both slots")
	}
	return r
}

func (r *slotRig) tune(t *testing.T, id string, slot int) {
	t.Helper()
	if err := r.e.Select(context.Background(), mode.BM, &mode.Target{ID: id, Slot: slot}); err != nil {
		t.Fatal(err)
	}
}

// slotIDs is the talkgroup linked on TS1 and TS2 ("" for none).
func (r *slotRig) slotIDs() (ts1, ts2 string) {
	st := r.fake.Status()
	if t := slotTarget(st, 1); t != nil {
		ts1 = t.ID
	}
	if t := slotTarget(st, 2); t != nil {
		ts2 = t.ID
	}
	return
}

func tuneSlots(tu Tune) string {
	var b []string
	for _, s := range tu.Slots {
		b = append(b, s.ID+"@"+string(rune('0'+s.Slot)))
	}
	return strings.Join(b, ",")
}

// A tune on one slot keeps the other slot's talkgroup, drops only the
// retuned slot's dynamics, and both are remembered.
func TestPerSlotTuneIndependent(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	if d := r.drops(); len(d) != 0 {
		t.Fatalf("drops %v: nothing was linked on the slot", d)
	}
	if a, b := r.slotIDs(); a != "3100" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	r.tune(t, "3101", 1)
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
	// The same talkgroup again drops nothing.
	r.tune(t, "3101", 1)
	if d := r.drops(); len(d) != 1 {
		t.Fatalf("drops %v", d)
	}
	tu, _ := r.e.tuneOf(mode.BM)
	if tu.Unlinked || tu.Target == nil || tu.Target.ID != "3101" || tuneSlots(tu) != "3101@1,91@2" {
		t.Fatalf("tune %+v", tu)
	}
	var last []mode.Target
	for _, mi := range r.e.Modes() {
		if mi.Name == mode.BM {
			last = mi.LastSlots
		}
	}
	if len(last) != 2 {
		t.Fatalf("lastSlots %+v", last)
	}
}

// A slot disconnect drops that slot through the API without TG 4000 and
// keeps the other; the last slot unlinks.
func TestPerSlotDisconnectQuiet(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	ctx := context.Background()
	if err := r.e.DisconnectSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"1"}) {
		t.Fatalf("drops %v", d)
	}
	discs, quiets := r.fake.counts()
	if len(discs) != 0 || len(quiets) != 1 || quiets[0] != 1 {
		t.Fatalf("discs %v quiets %v", discs, quiets)
	}
	if a, b := r.slotIDs(); a != "" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	tu, _ := r.e.tuneOf(mode.BM)
	if tu.Unlinked || tuneSlots(tu) != "3100@1,91@2" || tu.Target.ID != "91" {
		t.Fatalf("tune %+v", tu)
	}
	// Nothing on TS1 any more: nothing happens.
	if err := r.e.DisconnectSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); len(d) != 1 {
		t.Fatalf("drops %v", d)
	}
	if err := r.e.DisconnectSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if tu, _ := r.e.tuneOf(mode.BM); !tu.Unlinked || tu.Target == nil || tu.Target.ID != "91" {
		t.Fatalf("tune %+v", tu)
	}
	if err := r.e.DisconnectSlot(ctx, 3); err == nil {
		t.Fatal("slot 3 accepted")
	}
}

// Without the API (it fails, or there is no key) a slot disconnect is TG
// 4000 on that slot.
func TestPerSlotDisconnectFallsBack(t *testing.T) {
	for _, key := range []string{"", dropKey} {
		r := newSlotRig(t, key)
		r.tune(t, "91", 2)
		r.tune(t, "3100", 1)
		r.mu.Lock()
		r.failDrop = true
		r.mu.Unlock()
		if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
			t.Fatal(err)
		}
		discs, quiets := r.fake.counts()
		if len(quiets) != 0 || len(discs) != 1 || discs[0] != 2 {
			t.Fatalf("key %q: discs %v quiets %v", key, discs, quiets)
		}
		if a, b := r.slotIDs(); a != "3100" || b != "" {
			t.Fatalf("key %q: slots %q %q", key, a, b)
		}
	}
}

// A disconnect without a slot drops both slots.
func TestPerSlotDisconnectAll(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	if err := r.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"1", "2"}) {
		t.Fatalf("drops %v", d)
	}
	if a, b := r.slotIDs(); a != "" || b != "" {
		t.Fatalf("slots %q %q", a, b)
	}
	tu, _ := r.e.tuneOf(mode.BM)
	if !tu.Unlinked || tuneSlots(tu) != "3100@1,91@2" {
		t.Fatalf("tune %+v", tu)
	}
}

// The card's drop of one slot unlinks that slot only.
func TestPerSlotDropButton(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	if _, err := r.e.BMAction(context.Background(), BMDropDynamic, 2, 0); err != nil {
		t.Fatal(err)
	}
	if a, b := r.slotIDs(); a != "3100" || b != "" {
		t.Fatalf("slots %q %q", a, b)
	}
	if _, quiets := r.fake.counts(); len(quiets) != 1 || quiets[0] != 2 {
		t.Fatalf("quiets %v", quiets)
	}
	if tu, _ := r.e.tuneOf(mode.BM); tu.Unlinked || tuneSlots(tu) != "3100@1,91@2" {
		t.Fatalf("tune %+v", tu)
	}
}

// Each slot's dynamic expires on its own.
func TestPerSlotExpiry(t *testing.T) {
	r := newSlotRig(t, "")
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	now := r.clock()
	r.fake.smu.Lock()
	r.fake.expiries = []dv.Expiry{
		{TG: 3100, Slot: 1, At: now.Add(5 * time.Minute), Keyed: now},
		{TG: 91, Slot: 2, At: now.Add(15 * time.Minute), Keyed: now},
	}
	r.fake.smu.Unlock()
	var k bmKeeper
	r.e.bmKeepStep(context.Background(), r.in, &k)
	r.mu.Lock()
	r.now = now.Add(6 * time.Minute)
	r.mu.Unlock()
	r.e.bmKeepStep(context.Background(), r.in, &k)
	if a, b := r.slotIDs(); a != "" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	if _, quiets := r.fake.counts(); len(quiets) != 1 || quiets[0] != 1 {
		t.Fatalf("quiets %v", quiets)
	}
	// TS2's talkgroup is still listed past its expiry: it stays.
	r.mu.Lock()
	r.profile = `{"staticSubscriptions":[],"dynamicSubscriptions":{"2":{"91":4102444800}},"timedSubscriptions":{},"autoStatic":null}`
	r.now = now.Add(20 * time.Minute)
	r.mu.Unlock()
	r.e.bmKeepStep(context.Background(), r.in, &k)
	if _, b := r.slotIDs(); b != "91" {
		t.Fatal("a listed talkgroup was unlinked")
	}
}

// Both slots come back on activation, the slot tuned last last.
func TestPerSlotRemembered(t *testing.T) {
	r := newSlotRig(t, "")
	r.tune(t, "3100", 1)
	r.tune(t, "91", 2)
	ctx := context.Background()
	if err := r.e.Select(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	n := len(r.fake.Connects())
	if err := r.e.Select(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	got := r.fake.Connects()[n:]
	if len(got) != 2 || got[0].ID != "3100" || got[0].Slot != 1 || got[1].ID != "91" || got[1].Slot != 2 {
		t.Fatalf("connects %+v", got)
	}
}

// A mode that starts Open (it arbitrates its timeslots) reconnects nothing
// on activation, and keeps both slots' targets for display and Reconnect.
// An explicit tune still connects.
func TestPerSlotStartsOpen(t *testing.T) {
	r := newSlotRig(t, "")
	r.tune(t, "3100", 1)
	r.tune(t, "91", 2)
	r.fake.open.Store(true)
	ctx := context.Background()
	if err := r.e.Select(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	n := len(r.fake.Connects())
	if err := r.e.Select(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.fake.Connects()[n:]; len(got) != 0 {
		t.Fatalf("connects %+v", got)
	}
	if tu, _ := r.e.tuneOf(mode.BM); tuneSlots(tu) != "3100@1,91@2" || tu.Unlinked {
		t.Fatalf("remembered %+v", tu)
	}
	r.tune(t, "3101", 1)
	if got := r.fake.Connects()[n:]; len(got) != 1 || got[0].ID != "3101" {
		t.Fatalf("explicit tune: connects %+v", got)
	}
}

// An RF call that retunes or unlinks one slot is remembered with the other.
func TestPerSlotRFRetuneRemembered(t *testing.T) {
	r := newSlotRig(t, "")
	r.tune(t, "91", 2)
	r.tune(t, "3100", 1)
	r.fake.rfRetune(1, &mode.Target{ID: "3101", Slot: 1})
	waitUntil(t, func() bool { tu, _ := r.e.tuneOf(mode.BM); return tuneSlots(tu) == "3101@1,91@2" })
	r.fake.rfRetune(2, nil)
	waitUntil(t, func() bool { tu, _ := r.e.tuneOf(mode.BM); return tuneSlots(tu) == "3101@1,91@2" && !tu.Unlinked })
}

// A mode with one target refuses a slot it is not linked on.
func TestDisconnectSlotOneTarget(t *testing.T) {
	r := newDropRig(t, true, "")
	r.tune(t, "91", 1)
	if err := r.e.DisconnectSlot(context.Background(), 2); err == nil {
		t.Fatal("TS2 accepted for a TS1 link")
	}
	if err := r.e.DisconnectSlot(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if discs(r.fake) != 1 {
		t.Fatal("not disconnected")
	}
}

// A tune file from before the slots loads as it was; bad slot entries are
// left out.
func TestTuneFileSlots(t *testing.T) {
	p := filepath.Join(t.TempDir(), TuneFile)
	old := `{"version":1,"modes":{"bm":{"target":{"id":"91","slot":2}},"tgif":{"target":{"id":"31665","slot":1},"slots":[{"id":"31665","slot":1},{"id":"91","slot":2},{"id":"","slot":1},{"id":"9","slot":3}]}}}`
	if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := loadTunes(p)
	if err != nil {
		t.Fatal(err)
	}
	if bm := m["bm"]; bm.Target == nil || bm.Target.ID != "91" || bm.Slots != nil {
		t.Fatalf("bm %+v", bm)
	}
	if tg := m["tgif"]; tuneSlots(tg) != "31665@1,91@2" {
		t.Fatalf("tgif %+v", tg)
	}
	if err := saveTunes(p, m); err != nil {
		t.Fatal(err)
	}
	m2, err := loadTunes(p)
	if err != nil || !m2["tgif"].same(m["tgif"]) || !m2["bm"].same(m["bm"]) {
		t.Fatalf("round trip %+v %v", m2, err)
	}
}

// Calls on the two slots are two open calls in the last-heard list.
func TestHeardPerSlot(t *testing.T) {
	var h heardLog
	t0 := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	h.startSlot(mode.BM, 1, mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 1, Since: t0})
	h.startSlot(mode.BM, 2, mode.Talker{Callsign: "N1CALL", ID: 2345678, Slot: 2, Since: t0.Add(time.Second)})
	l := h.list(0)
	if len(l) != 2 || !l[0].End.IsZero() || !l[1].End.IsZero() {
		t.Fatalf("heard %+v", l)
	}
	h.endSlot(mode.BM, 1, t0.Add(2*time.Second))
	l = h.list(0)
	if !l[0].End.IsZero() || l[1].End.IsZero() {
		t.Fatalf("heard %+v", l)
	}
	h.end(mode.BM, t0.Add(3*time.Second))
	if l = h.list(0); l[0].End.IsZero() {
		t.Fatalf("heard %+v", l)
	}
}

// lastSlotsOf is what GET /api/modes reports as lastSlots for the mode.
func (r *slotRig) lastSlots() (last *mode.Target, slots []mode.Target) {
	for _, mi := range r.e.Modes() {
		if mi.Name == mode.BM {
			return mi.Last, mi.LastSlots
		}
	}
	return nil, nil
}

// Disconnecting the slots one at a time, then every slot, keeps both
// talkgroups remembered and reported.
func TestPerSlotLastBothAfterDisconnects(t *testing.T) {
	for _, key := range []string{dropKey, ""} {
		r := newSlotRig(t, key)
		ctx := context.Background()
		r.tune(t, "91", 2)
		r.tune(t, "3100", 1)
		if err := r.e.DisconnectSlot(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if _, sl := r.lastSlots(); len(sl) != 2 {
			t.Fatalf("after TS1 disconnect: lastSlots %+v", sl)
		}
		if err := r.e.DisconnectSlot(ctx, 2); err != nil {
			t.Fatal(err)
		}
		last, sl := r.lastSlots()
		if last == nil || len(sl) != 2 || sl[0].ID != "3100" || sl[0].Slot != 1 || sl[1].ID != "91" || sl[1].Slot != 2 {
			t.Fatalf("after both: last %+v lastSlots %+v", last, sl)
		}
		// Disconnect all after a tune of both.
		r.tune(t, "3100", 1)
		r.tune(t, "91", 2)
		if err := r.e.Disconnect(ctx); err != nil {
			t.Fatal(err)
		}
		if _, sl := r.lastSlots(); len(sl) != 2 {
			t.Fatalf("after disconnect all: lastSlots %+v", sl)
		}
		// Disconnect TS2 first, then all.
		r.tune(t, "3100", 1)
		r.tune(t, "91", 2)
		if err := r.e.DisconnectSlot(ctx, 2); err != nil {
			t.Fatal(err)
		}
		if err := r.e.Disconnect(ctx); err != nil {
			t.Fatal(err)
		}
		if _, sl := r.lastSlots(); len(sl) != 2 {
			t.Fatalf("after TS2 then all: lastSlots %+v", sl)
		}
	}
}

// Connecting one slot again keeps the other slot's remembered talkgroup,
// and a restart or reactivation links only the slot that was linked.
func TestPerSlotReconnectKeepsOther(t *testing.T) {
	r := newSlotRig(t, "")
	ctx := context.Background()
	r.tune(t, "3100", 1)
	r.tune(t, "91", 2)
	if err := r.e.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	r.tune(t, "3100", 2) // reconnect: TS2 only
	tu, _ := r.e.tuneOf(mode.BM)
	if tuneSlots(tu) != "3100@1,3100@2" {
		t.Fatalf("slots %q", tuneSlots(tu))
	}
	r.tune(t, "91", 2)
	tu, _ = r.e.tuneOf(mode.BM)
	if tuneSlots(tu) != "3100@1,91@2" || tu.Unlinked {
		t.Fatalf("tune %+v", tu)
	}
	if a, b := r.slotIDs(); a != "" || b != "91" {
		t.Fatalf("slots %q %q: only TS2 was connected", a, b)
	}
	// Reactivation does not bring TS1 back.
	if err := r.e.Select(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	n := len(r.fake.Connects())
	if err := r.e.Select(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	got := r.fake.Connects()[n:]
	if len(got) != 1 || got[0].ID != "91" || got[0].Slot != 2 {
		t.Fatalf("connects %+v", got)
	}
}
