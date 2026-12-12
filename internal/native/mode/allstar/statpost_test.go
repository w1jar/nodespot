package allstar

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/statpost"
)

func runBackground(t *testing.T, h *harness) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.m.RunBackground(ctx); close(done) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("RunBackground did not return")
		}
	}
}

func TestStatPostSettingsAndLifecycle(t *testing.T) {
	h := newHarness(t, map[string]string{KeyStatPostS: "5", KeyPassword: ""})
	h.m.env.Version = "1.4.17"
	stop := runBackground(t, h)
	waitFor(t, "reporter started", func() bool { s, _, _ := h.stat.snapshot(); return s })
	h.stat.mu.Lock()
	cfg := h.stat.cfg
	h.stat.mu.Unlock()
	if cfg.Node != "1999" || cfg.URL != statpost.DefaultURL || cfg.Interval != statpost.MinInterval || cfg.Version != "1.4.17" {
		t.Fatalf("config %+v", cfg)
	}
	if got := cfg.Links(); got != nil {
		t.Fatalf("idle links %v", got)
	}
	stop()
	if _, stopped, _ := h.stat.snapshot(); !stopped {
		t.Fatal("reporter not stopped with the mode's background")
	}
}

func TestStatPostOff(t *testing.T) {
	h := newHarness(t, map[string]string{KeyStatPost: "false", KeyPassword: ""})
	h.m.opt.NewStatPost = func(statpost.Config) (StatPost, error) {
		t.Error("reporter built while turned off")
		return h.stat, nil
	}
	h.m.RunBackground(context.Background()) // returns at once: nothing to run
}

func TestStatPostLinksAndKeyed(t *testing.T) {
	h := newHarness(t, nil)
	stop := runBackground(t, h)
	defer stop()
	waitFor(t, "reporter started", func() bool { s, _, _ := h.stat.snapshot(); return s })
	_ = h.m.Start(context.Background())
	links := func() []statpost.Link {
		h.stat.mu.Lock()
		defer h.stat.mu.Unlock()
		return h.stat.cfg.Links()
	}
	if len(links()) != 0 {
		t.Fatalf("idle: %v", links())
	}
	h.reg.set(true)
	_ = h.m.Connect(context.Background(), mode.Target{ID: "2000"})
	h.link(t, 1)
	waitFor(t, "connected", func() bool { return h.m.State() == mode.StateConnected })
	if got := links(); len(got) != 1 || got[0] != (statpost.Link{Node: "2000", Mode: statpost.ModeTransceive}) {
		t.Fatalf("up: %v", got)
	}
	h.m.Send(audio.Frame{})
	h.m.Send(audio.Frame{})
	h.m.EndTx()
	h.m.EndTx()
	waitFor(t, "key posts", func() bool { _, _, k := h.stat.snapshot(); return slices.Equal(k, []bool{true, false}) })
	// A link that goes away while keyed unkeys the report.
	h.m.Send(audio.Frame{})
	_ = h.m.Disconnect(context.Background())
	waitFor(t, "unkey on drop", func() bool { _, _, k := h.stat.snapshot(); return slices.Equal(k, []bool{true, false, true, false}) })
	if len(links()) != 0 {
		t.Fatalf("after disconnect: %v", links())
	}
}

func TestStatLinksConnecting(t *testing.T) {
	h := newHarness(t, map[string]string{KeyLinkWaitS: "5"})
	_ = h.m.Start(context.Background())
	h.reg.set(false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.m.mu.Lock()
	h.m.reg = h.reg  // a registrar that is not ready holds the link in "connecting"
	h.m.regBG = true // as while RunBackground runs: without it nothing waits for the registrar, and the link can come up before the check
	h.m.mu.Unlock()
	_ = h.m.Connect(ctx, mode.Target{ID: "2000"})
	got := h.m.statLinks()
	if len(got) != 1 || got[0].Mode != statpost.ModeConnecting || got[0].Node != "2000" {
		t.Fatalf("connecting: %v", got)
	}
	_ = h.m.Stop()
}

func TestStatPostSpecDefaults(t *testing.T) {
	var onField, urlField, ivField *mode.Field
	for _, f := range Spec().Fields {
		f := f
		switch f.Key {
		case KeyStatPost:
			onField = &f
		case KeyStatPostURL:
			urlField = &f
		case KeyStatPostS:
			ivField = &f
		}
	}
	if onField == nil || urlField == nil || ivField == nil {
		t.Fatal("missing statpost fields")
	}
	if onField.Default != "true" || urlField.Default != "https://stats.allstarlink.org/uhandler" || ivField.Default != "60" {
		t.Fatalf("defaults %q %q %q", onField.Default, urlField.Default, ivField.Default)
	}
	if !onField.Advanced || !urlField.Advanced || !ivField.Advanced {
		t.Fatal("statpost fields must be Advanced")
	}
}
