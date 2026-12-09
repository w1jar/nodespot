package node

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBMStatics is a BrandMeister that keeps a hotspot's statics as slot/talkgroup
// pairs and counts the changes made to them.
type fakeBMStatics struct {
	mu      sync.Mutex
	statics map[[2]int]bool
	changes int
	failAdd bool
}

func newFakeBMStatics(pairs ...[2]int) *fakeBMStatics {
	f := &fakeBMStatics{statics: map[[2]int]bool{}}
	for _, p := range pairs {
		f.statics[p] = true
	}
	return f
}

func (f *fakeBMStatics) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for p := range f.statics {
		out = append(out, fmt.Sprintf("%d:%d", p[0], p[1]))
	}
	sort.Strings(out)
	return out
}

func (f *fakeBMStatics) changeCount() int  { f.mu.Lock(); defer f.mu.Unlock(); return f.changes }
func (f *fakeBMStatics) setFailAdd(b bool) { f.mu.Lock(); f.failAdd = b; f.mu.Unlock() }

func (f *fakeBMStatics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/talkgroup"):
		if f.failAdd {
			w.WriteHeader(500)
			return
		}
		var b struct{ Group, Slot int }
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.statics[[2]int{b.Slot, b.Group}] = true
		f.changes++
	case r.Method == http.MethodDelete:
		var slot, tg int
		i := strings.Index(path, "/talkgroup/")
		_, _ = fmt.Sscanf(path[i:], "/talkgroup/%d/%d", &slot, &tg)
		delete(f.statics, [2]int{slot, tg})
		f.changes++
	case strings.HasSuffix(path, "/talkgroup"), strings.HasSuffix(path, "/profile"):
		var l []map[string]int
		for p := range f.statics {
			l = append(l, map[string]int{"slot": p[0], "talkgroup": p[1]})
		}
		if strings.HasSuffix(path, "/talkgroup") {
			_ = json.NewEncoder(w).Encode(l)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"staticSubscriptions": l, "dynamicSubscriptions": map[string]any{}, "timedSubscriptions": map[string]any{}, "autoStatic": nil})
	default:
		_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1}`))
	}
}

const testKey = "aaa.bbb.ccc"
const testDev = uint32(123456701)

func writeMem(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// memOf reads the remembered slots back from the file.
func memOf(t *testing.T, path string) map[int][]int {
	t.Helper()
	m, err := loadBMMemory(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int][]int{}
	for tg, b := range m[testDev] {
		out[tg] = b.list()
	}
	return out
}

// A simplex login moves the statics of slot 1 and 2 to slot 0 (a talkgroup on both once), keeps the slots in
// the memory, and a second pass changes nothing.
func TestBMStaticsToSimplex(t *testing.T) {
	f := newFakeBMStatics([2]int{1, 91}, [2]int{2, 91}, [2]int{2, 3100})
	p := filepath.Join(t.TempDir(), BMStaticsFile)
	r := newKeepRig(t, keepOpts{duplex: false, handler: f, apiKey: testKey, staticsPath: p})
	var k bmKeeper
	r.step(&k)
	if got, want := f.list(), []string{"0:3100", "0:91"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("statics %v, want %v", got, want)
	}
	if got, want := memOf(t, p), map[int][]int{91: {1, 2}, 3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("memory %v, want %v", got, want)
	}
	if n := r.e.BMCard(context.Background()).StaticsNote; !strings.Contains(n, "moved 2 statics to the simplex slot: TG 91 (TS1, TS2), TG 3100 (TS2)") {
		t.Fatalf("note %q", n)
	}
	n := f.changeCount()
	r.e.bmm.mu.Lock()
	r.e.bmm.syncedAt = time.Time{}
	r.e.bmm.mu.Unlock()
	if err := r.e.bmStaticsSync(context.Background()); err != nil || f.changeCount() != n {
		t.Fatalf("second pass: err %v, changes %d -> %d", err, n, f.changeCount())
	}
}

// Back on a duplex login the statics of slot 0 go to their remembered slots; one with no memory goes to TS2;
// one the user removed from slot 0 meanwhile is forgotten.
func TestBMStaticsToDuplex(t *testing.T) {
	f := newFakeBMStatics([2]int{0, 91}, [2]int{0, 3100}, [2]int{0, 5}, [2]int{1, 7})
	p := filepath.Join(t.TempDir(), BMStaticsFile)
	writeMem(t, p, `{"version":1,"devices":{"123456701":[{"tg":91,"slots":[1,2]},{"tg":3100,"slots":[2]},{"tg":8,"slots":[1]}]}}`)
	r := newKeepRig(t, keepOpts{duplex: true, handler: f, apiKey: testKey, staticsPath: p})
	var k bmKeeper
	r.step(&k)
	want := []string{"1:7", "1:91", "2:3100", "2:5", "2:91"}
	if got := f.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("statics %v, want %v", got, want)
	}
	if got, want := memOf(t, p), map[int][]int{5: {2}, 7: {1}, 91: {1, 2}, 3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("memory %v, want %v", got, want)
	}
	n := f.changeCount()
	if err := r.e.bmStaticsSync(context.Background()); err != nil || f.changeCount() != n {
		t.Fatalf("second pass: err %v, changes %d -> %d", err, n, f.changeCount())
	}
}

// A failed move keeps the memory and the statics BrandMeister still has, is tried again later, and finishes.
func TestBMStaticsFailureKeepsMemory(t *testing.T) {
	f := newFakeBMStatics([2]int{1, 91}, [2]int{2, 3100})
	f.setFailAdd(true)
	p := filepath.Join(t.TempDir(), BMStaticsFile)
	r := newKeepRig(t, keepOpts{duplex: false, handler: f, apiKey: testKey, staticsPath: p})
	var k bmKeeper
	r.step(&k)
	if got, want := f.list(), []string{"1:91", "2:3100"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("statics after the failure %v, want %v", got, want)
	}
	if got, want := memOf(t, p), map[int][]int{91: {1}, 3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("memory %v, want %v", got, want)
	}
	f.setFailAdd(false)
	r.step(&k) // not due yet
	if f.changeCount() != 0 {
		t.Fatalf("retried at once: %d changes", f.changeCount())
	}
	r.advance(bmStaticsRetry)
	r.step(&k)
	if got, want := f.list(), []string{"0:3100", "0:91"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("statics after the retry %v, want %v", got, want)
	}
}

// Without an API key nothing is moved; the card flags the statics BrandMeister does not deliver.
func TestBMStaticsNoKeyFlags(t *testing.T) {
	f := newFakeBMStatics([2]int{1, 91}, [2]int{0, 5})
	r := newKeepRig(t, keepOpts{duplex: false, handler: f})
	var k bmKeeper
	r.step(&k)
	if f.changeCount() != 0 {
		t.Fatalf("changed without a key: %d", f.changeCount())
	}
	st := r.e.BMCard(context.Background())
	flags := map[int]bool{}
	for _, s := range st.Subscriptions {
		flags[s.Talkgroup] = s.WrongSlot
	}
	if !flags[91] || flags[5] {
		t.Fatalf("flags %v: want TG 91 on TS1 flagged and TG 5 on slot 0 not", flags)
	}
}

// Changes made through the node: in duplex an add is remembered on its slot and a remove drops that slot; while
// simplex a remove forgets the talkgroup and an add is not remembered.
func TestBMStaticsActionsUpdateMemory(t *testing.T) {
	f := newFakeBMStatics()
	p := filepath.Join(t.TempDir(), BMStaticsFile)
	r := newKeepRig(t, keepOpts{duplex: true, handler: f, apiKey: testKey, staticsPath: p})
	ctx := context.Background()
	for _, a := range [][2]int{{1, 91}, {2, 91}, {2, 3100}} {
		if _, err := r.e.BMAction(ctx, BMAddStatic, a[0], a[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.e.BMAction(ctx, BMRemoveStatic, 2, 91); err != nil {
		t.Fatal(err)
	}
	if got, want := memOf(t, p), map[int][]int{91: {1}, 3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("duplex memory %v, want %v", got, want)
	}

	f2 := newFakeBMStatics([2]int{0, 91}, [2]int{0, 4})
	p2 := filepath.Join(t.TempDir(), BMStaticsFile)
	writeMem(t, p2, `{"version":1,"devices":{"123456701":[{"tg":91,"slots":[1]},{"tg":3100,"slots":[2]}]}}`)
	r2 := newKeepRig(t, keepOpts{duplex: false, handler: f2, apiKey: testKey, staticsPath: p2})
	if _, err := r2.e.BMAction(ctx, BMRemoveStatic, 0, 91); err != nil {
		t.Fatal(err)
	}
	if _, err := r2.e.BMAction(ctx, BMAddStatic, 0, 77); err != nil {
		t.Fatal(err)
	}
	if got, want := memOf(t, p2), map[int][]int{3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("simplex memory %v, want %v", got, want)
	}
}

// Reading the statics on a duplex login learns them, SelfCare changes included.
func TestBMStaticsLearnsOnRead(t *testing.T) {
	f := newFakeBMStatics([2]int{1, 91}, [2]int{2, 91}, [2]int{2, 3100})
	p := filepath.Join(t.TempDir(), BMStaticsFile)
	r := newKeepRig(t, keepOpts{duplex: true, handler: f, staticsPath: p})
	if st := r.e.BMCard(context.Background()); st.Error != "" {
		t.Fatal(st.Error)
	}
	if got, want := memOf(t, p), map[int][]int{91: {1, 2}, 3100: {2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("memory %v, want %v", got, want)
	}
}
