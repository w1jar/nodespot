package node

import (
	"context"
	"testing"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func (r *dropRig) quietCount() int {
	r.fake.mu2.Lock()
	defer r.fake.mu2.Unlock()
	return r.fake.quiets
}

// The card's Drop dynamics on the slot the node is tuned to disconnects the
// mode quietly: Unlinked, no TG 4000, the target kept for Reconnect.
func TestBMActionDropTunedSlotDisconnects(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	if _, err := r.e.BMAction(context.Background(), BMDropDynamic, 2, 0); err != nil {
		t.Fatal(err)
	}
	if q := r.quietCount(); q != 1 {
		t.Fatalf("quiet disconnects %d", q)
	}
	if n := discs(r.fake); n != 0 {
		t.Fatalf("plain disconnects (TG 4000) %d", n)
	}
	if st := r.fake.Status(); st.State == mode.StateConnected || st.Target != nil {
		t.Fatalf("still linked: %+v", st)
	}
	tu, _ := r.e.tuneOf(mode.BM)
	if !tu.Unlinked || tu.Target == nil || tu.Target.ID != "91" || tu.Target.Slot != 2 {
		t.Fatalf("tune %+v, want unlinked with TG 91 TS2 kept", tu)
	}
}

// Dropping the other slot leaves the link alone.
func TestBMActionDropOtherSlotKeepsLink(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	r.tune(t, "91", 2)
	if _, err := r.e.BMAction(context.Background(), BMDropDynamic, 1, 0); err != nil {
		t.Fatal(err)
	}
	if q := r.quietCount(); q != 0 {
		t.Fatalf("quiet disconnects %d", q)
	}
	if st := r.fake.Status(); st.State != mode.StateConnected || st.Target == nil || st.Target.ID != "91" {
		t.Fatalf("link changed: %+v", st)
	}
}

// Simplex: the hotspot's one slot.
func TestBMActionDropSimplexDisconnects(t *testing.T) {
	r := newDropRig(t, false, dropKey)
	r.tune(t, "91", 0)
	if _, err := r.e.BMAction(context.Background(), BMDropDynamic, bmapi.SimplexSlot, 0); err != nil {
		t.Fatal(err)
	}
	if q := r.quietCount(); q != 1 {
		t.Fatalf("quiet disconnects %d", q)
	}
}

// Not linked: nothing to disconnect, and no plain disconnect either.
func TestBMActionDropWhenNotLinked(t *testing.T) {
	r := newDropRig(t, true, dropKey)
	if _, err := r.e.BMAction(context.Background(), BMDropDynamic, 2, 0); err != nil {
		t.Fatal(err)
	}
	if q := r.quietCount(); q != 0 || discs(r.fake) != 0 {
		t.Fatalf("quiet %d plain %d", q, discs(r.fake))
	}
}
