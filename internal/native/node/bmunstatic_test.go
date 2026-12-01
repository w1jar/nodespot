package node

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
)

const staticOn2 = `{"staticSubscriptions":[{"talkgroup":91,"slot":2}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`

// removals is the API paths of static removals, in order.
func (r *slotRig) removals() (n []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.calls {
		if strings.Contains(p, "/talkgroup/") {
			n = append(n, p[strings.Index(p, "/talkgroup/")+len("/talkgroup/"):])
		}
	}
	return
}

// Disconnect of a slot whose talkgroup is static in the profile removes the
// static, and still disconnects (quietly, through the API).
func TestDisconnectRemovesStatic(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.profile = staticOn2
	r.mu.Unlock()
	r.tune(t, "91", 2)
	note, err := r.e.DisconnectSlotNote(context.Background(), 2)
	if err != nil || note != "" {
		t.Fatalf("note %q err %v", note, err)
	}
	if got := r.removals(); !eq(got, []string{"2/91"}) {
		t.Fatalf("removals %v", got)
	}
	if _, b := r.slotIDs(); b != "" {
		t.Fatalf("TS2 still linked to %q", b)
	}
}

// A dynamic talkgroup is not removed: the disconnect only drops dynamics.
func TestDisconnectDynamicKeepsNoRemove(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.profile = `{"staticSubscriptions":[],"dynamicSubscriptions":{"2":{"91":4102444800}},"timedSubscriptions":{},"autoStatic":null}`
	r.mu.Unlock()
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if got := r.removals(); len(got) != 0 {
		t.Fatalf("removals %v", got)
	}
	if d := r.drops(); !eq(d, []string{"2"}) {
		t.Fatalf("drops %v", d)
	}
}

// A static on the other slot is left alone.
func TestDisconnectOtherSlotStaticKept(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.profile = `{"staticSubscriptions":[{"talkgroup":91,"slot":1}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`
	r.mu.Unlock()
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if got := r.removals(); len(got) != 0 {
		t.Fatalf("removals %v", got)
	}
}

// Without an API key nothing is removed.
func TestDisconnectNoKeyNoRemove(t *testing.T) {
	r := newSlotRig(t, "")
	r.mu.Lock()
	r.profile = staticOn2
	r.mu.Unlock()
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if got := r.removals(); len(got) != 0 {
		t.Fatalf("removals %v", got)
	}
}

// A refused removal is reported and does not block the disconnect.
func TestDisconnectRemoveFailureReported(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.profile = staticOn2
	r.failRemove = true
	r.mu.Unlock()
	r.tune(t, "91", 2)
	note, err := r.e.DisconnectSlotNote(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "TG 91 on TS2 is still static") || !strings.Contains(note, "not allowed") {
		t.Fatalf("note %q", note)
	}
	if _, b := r.slotIDs(); b != "" {
		t.Fatalf("TS2 still linked to %q", b)
	}
	if tu, _ := r.e.tuneOf(mode.BM); tu.Target == nil {
		t.Fatal("tune lost")
	}
}

// A refused add-static reads "BrandMeister refused TG n as static: <message>".
func TestBMStaticRefusalText(t *testing.T) {
	be := &bmapi.Error{HTTPStatus: 403, Message: "BrandMeister: TG 8951 cannot be static (HTTP 403)", Detail: "TG 8951 cannot be static"}
	err := bmStaticRefusal(8951, be)
	if err == nil || err.Error() != "BrandMeister refused TG 8951 as static: TG 8951 cannot be static" {
		t.Fatalf("err %v", err)
	}
	key := &bmapi.Error{HTTPStatus: 401, Message: bmapi.ErrKeyRefused}
	if err := bmStaticRefusal(91, key); err.Error() != bmapi.ErrKeyRefused {
		t.Fatalf("key error changed: %v", err)
	}
	other := errors.New("cannot reach BrandMeister: no route")
	if err := bmStaticRefusal(91, other); err != other {
		t.Fatalf("network error changed: %v", err)
	}
}
