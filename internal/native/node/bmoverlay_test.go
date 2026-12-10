package node

import (
	"context"
	"testing"
	"time"
)

const profile91ts1 = `{"staticSubscriptions":[{"talkgroup":91,"slot":1}],"dynamicSubscriptions":{},"timedSubscriptions":{},"autoStatic":null}`

func hasSt(st BMState, slot, tg int) bool {
	return hasStatic(st.Subscriptions, slot, tg)
}

func (r *slotRig) advance(d time.Duration) { r.mu.Lock(); r.now = r.now.Add(d); r.mu.Unlock() }

// Two quick adds while BrandMeister still answers with the old lists: both show.
func TestBMOverlayQuickAdds(t *testing.T) {
	r := newSlotRig(t, dropKey)
	ctx := context.Background()
	if _, err := r.e.BMAction(ctx, BMAddStatic, 1, 91); err != nil {
		t.Fatal(err)
	}
	st, err := r.e.BMAction(ctx, BMAddStatic, 2, 3100)
	if err != nil {
		t.Fatal(err)
	}
	if !hasSt(st, 1, 91) || !hasSt(st, 2, 3100) {
		t.Fatalf("lagging read-back undid a change: %+v", st.Subscriptions)
	}
	if got := r.e.BMCard(ctx); !hasSt(got, 1, 91) || !hasSt(got, 2, 3100) {
		t.Fatalf("cached card lost a change: %+v", got.Subscriptions)
	}
}

// A remove while BrandMeister still lists the static: absent in the answer.
func TestBMOverlayRemoveWhileListed(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.profile = profile91ts1
	r.mu.Unlock()
	ctx := context.Background()
	st, err := r.e.BMAction(ctx, BMRemoveStatic, 1, 91)
	if err != nil {
		t.Fatal(err)
	}
	if hasSt(st, 1, 91) {
		t.Fatalf("removed static still shown: %+v", st.Subscriptions)
	}
}

// Once BrandMeister lists the change the pending entry is gone: a later
// removal outside the node shows.
func TestBMOverlayDroppedWhenAgreed(t *testing.T) {
	r := newSlotRig(t, dropKey)
	ctx := context.Background()
	if _, err := r.e.BMAction(ctx, BMAddStatic, 1, 91); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.profile = profile91ts1
	r.mu.Unlock()
	r.advance(bmCacheTTL)
	if st := r.e.BMCard(ctx); !hasSt(st, 1, 91) {
		t.Fatalf("agreed static missing: %+v", st.Subscriptions)
	}
	r.e.bm.mu.Lock()
	n := len(r.e.bm.pending)
	r.e.bm.mu.Unlock()
	if n != 0 {
		t.Fatalf("pending not dropped: %d", n)
	}
	r.mu.Lock()
	r.profile = emptyProfile
	r.mu.Unlock()
	r.advance(bmCacheTTL)
	if st := r.e.BMCard(ctx); hasSt(st, 1, 91) {
		t.Fatalf("outside removal not reflected: %+v", st.Subscriptions)
	}
}

// BrandMeister never agrees: the overlay stops after bmPendingTTL.
func TestBMOverlayExpires(t *testing.T) {
	r := newSlotRig(t, dropKey)
	ctx := context.Background()
	if _, err := r.e.BMAction(ctx, BMAddStatic, 1, 91); err != nil {
		t.Fatal(err)
	}
	r.advance(bmPendingTTL - time.Second)
	if st := r.e.BMCard(ctx); !hasSt(st, 1, 91) {
		t.Fatalf("overlay ended early: %+v", st.Subscriptions)
	}
	r.advance(2 * time.Second)
	if st := r.e.BMCard(ctx); hasSt(st, 1, 91) {
		t.Fatalf("overlay did not expire: %+v", st.Subscriptions)
	}
}

// A non-fresh refetch reads the static list too and merges it.
func TestBMRefetchMergesStatics(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.mu.Lock()
	r.statics = `[{"talkgroup":3100,"slot":2}]`
	r.mu.Unlock()
	st := r.e.BMCard(context.Background())
	if !hasSt(st, 2, 3100) {
		t.Fatalf("statics not merged on a plain fetch: %+v", st.Subscriptions)
	}
}
