package node

import (
	"context"
	"strings"
	"testing"
)

// Every unlink on BrandMeister logs how it went out when it is not the API:
// a call to TG 4000 and why, or nothing at all.

func wantLog(t *testing.T, r *slotRig, parts ...string) {
	t.Helper()
	got := r.logs.String()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Fatalf("log lacks %q:\n%s", p, got)
		}
	}
}

func TestUnlinkLogNoKey(t *testing.T) {
	r := newSlotRig(t, "")
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	wantLog(t, r, "unlinking TS2 with a call to TG 4000, not the API", "no API key")
}

func TestUnlinkLogAPIFailed(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	r.mu.Lock()
	r.failDrop = true
	r.mu.Unlock()
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	wantLog(t, r, "unlinking TS2 with a call to TG 4000, the API drop failed")
}

func TestUnlinkLogNothingLinked(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	wantLog(t, r, "nothing to unlink on TS1, nothing sent", "nothing is linked there")
	if d := r.drops(); len(d) != 0 {
		t.Fatalf("drops %v", d)
	}
}

func TestUnlinkLogQuietAPIIsSilent(t *testing.T) {
	r := newSlotRig(t, dropKey)
	r.tune(t, "91", 2)
	if err := r.e.DisconnectSlot(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	wantLog(t, r, "dropped dynamics on TS2 through the API")
	if strings.Contains(r.logs.String(), "TG 4000") {
		t.Fatalf("API unlink logged a TG 4000 fallback:\n%s", r.logs.String())
	}
}
