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
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// bmHookFake is a BrandMeister mode that records what the card tells it.
type bmHookFake struct {
	*modetest.Fake
	mu      sync.Mutex
	dropped []int
	facts   [][]bmapi.Subscription
	fetched []time.Time
	want    bool // BMWantFacts: a call was not played
}

func (f *bmHookFake) BMWantFacts() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.want
	f.want = false
	return w
}

func (f *bmHookFake) setWant() { f.mu.Lock(); f.want = true; f.mu.Unlock() }

func (f *bmHookFake) BMDropped(slot int) {
	f.mu.Lock()
	f.dropped = append(f.dropped, slot)
	f.mu.Unlock()
}

func (f *bmHookFake) BMFacts(subs []bmapi.Subscription, at time.Time) {
	f.mu.Lock()
	f.facts = append(f.facts, subs)
	f.fetched = append(f.fetched, at)
	f.mu.Unlock()
}

// A successful Drop dynamics tells the mode; a refused one does not. Every
// fresh profile is passed on.
func TestBMCardTellsTheMode(t *testing.T) {
	var refuse bool
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/profile"):
			_, _ = w.Write([]byte(`{"staticSubscriptions":[{"talkgroup":3100,"slot":1}],"dynamicSubscriptions":{"2":{"91":1795953600}},"timedSubscriptions":{},"autoStatic":null}`))
		case strings.Contains(p, "/action/"):
			if refuse {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"message":"Unauthenticated."}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case strings.HasSuffix(p, "/talkgroup"):
			_, _ = w.Write([]byte(`[{"talkgroup":3100,"slot":1}]`))
		default:
			_, _ = w.Write([]byte(`{"id":123456701,"callsign":"N0CALL","status":1}`))
		}
	}))
	t.Cleanup(srv.Close)
	cl := bmapi.New("test")
	cl.BaseURL = srv.URL + "/v2/"

	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}}
	cfg.Station.ESSID = "01" // the same device ID in every Timeslots
	cfg.Modes[mode.BM] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "test-bm-secret",
		"address": "master.example.net", "connection": "homebrew", dv.KeyBMAPIKey: "eyJ0ZXN0IjoxfQ.e30.c2ln"}}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	var fake *bmHookFake
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, BMAPI: cl, Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			f := modetest.New(n)
			if n == mode.BM {
				fake = &bmHookFake{Fake: f}
				return fake, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	ctx := context.Background()

	st := e.BMCard(ctx)
	if st.Error != "" {
		t.Fatalf("card: %s", st.Error)
	}
	fake.mu.Lock()
	if len(fake.facts) != 1 || len(fake.facts[0]) != 2 || !fake.fetched[0].Equal(st.FetchedAt) {
		t.Errorf("facts after the first fetch: %+v at %v (card %v)", fake.facts, fake.fetched, st.FetchedAt)
	}
	fake.mu.Unlock()
	_ = e.BMCard(ctx) // cached: no new fetch, no new facts
	fake.mu.Lock()
	if len(fake.facts) != 1 {
		t.Errorf("the cache told the mode again: %d", len(fake.facts))
	}
	fake.mu.Unlock()

	mu.Lock()
	refuse = true
	mu.Unlock()
	if _, err := e.BMAction(ctx, BMDropDynamic, 2, 0); err == nil {
		t.Fatal("a refused drop succeeded")
	}
	fake.mu.Lock()
	if len(fake.dropped) != 0 {
		t.Errorf("a refused drop told the mode: %v", fake.dropped)
	}
	fake.mu.Unlock()

	mu.Lock()
	refuse = false
	mu.Unlock()
	if _, err := e.BMAction(ctx, BMDropDynamic, 2, 0); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.dropped) != 1 || fake.dropped[0] != 2 {
		t.Errorf("dropped slots %v, want [2]", fake.dropped)
	}
	if len(fake.facts) != 2 {
		t.Errorf("the refetch after the drop was not passed on: %d", len(fake.facts))
	}
}
