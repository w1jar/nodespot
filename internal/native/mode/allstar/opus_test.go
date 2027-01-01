package allstar

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestOpusLink(t *testing.T) {
	l := newFakeLink()
	l.opus = true
	h := newHarnessWith(t, nil, func(o *Options) {
		o.Dial = func(_ context.Context, cfg iax2.Config) (Link, error) {
			if !cfg.Opus {
				t.Error("Opus was not offered")
			}
			return l, nil
		}
	})
	h.reg.set(true)
	if err := h.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer h.m.Stop()
	if h.m.WideTx() {
		t.Error("48 kHz without a link")
	}
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the link", func() bool { return h.m.WideTx() })

	w := new(audio.Wide)
	l.recv <- audio.Sound{Wide: w}
	waitFor(t, "the frame", func() bool { return len(h.m.Recv()) == 1 })
	if s := <-h.m.Recv(); s.Wide != w {
		t.Error("its 48 kHz side is gone")
	}

	h.m.SendSound(audio.Sound{Wide: w})
	h.m.Send(audio.Frame{})
	waitFor(t, "the key", func() bool { l.mu.Lock(); defer l.mu.Unlock(); return len(l.keys) == 1 && l.keys[0] })
	l.mu.Lock()
	if l.sent != 2 {
		t.Errorf("sent %d frames, want 2", l.sent)
	}
	l.mu.Unlock()
}

// The codec is in the status when the link is announced: the page reads the
// status then, and not again before something else happens.
func TestCodecIsThereWithTheLink(t *testing.T) {
	for _, opus := range []bool{true, false} {
		l := newFakeLink()
		l.opus = opus
		h := newHarnessWith(t, nil, func(o *Options) {
			o.Dial = func(context.Context, iax2.Config) (Link, error) { return l, nil }
		})
		h.reg.set(true)
		if err := h.m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := h.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{true: "opus", false: "ulaw"}[opus]
		for linked, timeout := false, time.After(10*time.Second); !linked; {
			select {
			case ev := <-h.m.Events():
				if linked = ev.Kind == mode.EventState && ev.State == mode.StateConnected; linked {
					if st := h.m.Status().Link; st == nil || st.Codec != want {
						t.Errorf("opus %v: the link's status is %+v when it is announced", opus, st)
					}
				}
			case <-timeout:
				t.Fatal("no link")
			}
		}
		_ = h.m.Stop()
	}
}

// A node that refuses the call for its codec is called again at once without
// Opus; any other refusal is not.
func TestOpusFallsBack(t *testing.T) {
	for _, tt := range []struct {
		opus  string
		err   error
		dials []bool // the Opus offer of each call
	}{
		{"true", fmt.Errorf("%w: Unable to negotiate codec (cause code 58)", iax2.ErrRejected), []bool{true, false}},
		{"false", nil, []bool{false}},
		{"true", nil, []bool{true}},
	} {
		h := newHarness(t, map[string]string{KeyOpus: tt.opus})
		h.failOnce = tt.err
		h.reg.set(true)
		if err := h.m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := h.m.Connect(context.Background(), mode.Target{ID: "2001"}); err != nil {
			t.Fatal(err)
		}
		h.link(t, 1)
		h.mu.Lock()
		if len(h.dials) != len(tt.dials) {
			t.Errorf("%s, %v: %d calls", tt.opus, tt.err, len(h.dials))
		} else {
			for i, want := range tt.dials {
				if h.dials[i].Opus != want {
					t.Errorf("%s, %v: call %d offers Opus %v", tt.opus, tt.err, i, h.dials[i].Opus)
				}
			}
		}
		h.mu.Unlock()
		_ = h.m.Stop()
	}
	if codecRefused(fmt.Errorf("%w: No authority found", iax2.ErrRejected)) || codecRefused(nil) {
		t.Error("a refusal for another reason counts as one for the codec")
	}
}

// Opus is saved only while it is off: versions before 1.9.10 do not start with
// a setting they do not know.
func TestOpusSavedOnlyWhenOff(t *testing.T) {
	sp := Spec()
	for v, want := range map[string]string{"true": "", "": "", "false": "false"} {
		got := sp.Merge(mode.Settings{Values: map[string]string{KeyOpus: "true"}},
			mode.Settings{Values: map[string]string{KeyNode: "1999", KeyOpus: v}})
		if s, has := got.Values[KeyOpus]; s != want || has != (want != "") {
			t.Errorf("%q is saved as %q (%v), want %q", v, s, has, want)
		}
	}
}

func setOpus(t *testing.T, m *Mode, on bool) {
	t.Helper()
	if err := m.SetLive(mode.Settings{Values: map[string]string{KeyOpus: fmt.Sprint(on)}}); err != nil {
		t.Fatal(err)
	}
}

// Turning Opus off or on while linked calls the same node again when that can
// change the codec, and only then.
func TestOpusLiveOutgoing(t *testing.T) {
	var farOpus atomic.Bool
	farOpus.Store(true)
	h := newHarness(t, nil)
	dial := h.m.opt.Dial
	h.m.opt.Dial = func(ctx context.Context, cfg iax2.Config) (Link, error) {
		if cfg.Opus && !farOpus.Load() {
			cfg.Opus = false // it answers with ulaw
		}
		l, err := dial(ctx, cfg)
		if err == nil {
			l.(*fakeLink).opus = cfg.Opus
		}
		return l, err
	}
	h.reg.set(true)
	if err := h.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer h.m.Stop()
	setOpus(t, h.m, false) // no link: nothing to call
	setOpus(t, h.m, true)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2001", Name: "Hub"}); err != nil {
		t.Fatal(err)
	}
	dials := func() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.dials) }
	codec := func(want string) {
		t.Helper()
		waitFor(t, want, func() bool {
			st := h.m.Status()
			return st.State == mode.StateConnected && st.Link != nil && st.Link.Codec == want
		})
		if tg := h.m.Status().Target; tg == nil || tg.ID != "2001" || tg.Name != "Hub" {
			t.Fatalf("target %+v", tg)
		}
	}
	codec("opus")
	setOpus(t, h.m, true)
	if n := dials(); n != 1 {
		t.Fatalf("%d calls after a save that changes nothing", n)
	}
	setOpus(t, h.m, false)
	codec("ulaw")
	if n := dials(); n != 2 {
		t.Fatalf("%d calls after off, want 2", n)
	}
	setOpus(t, h.m, true)
	codec("opus")
	if n := dials(); n != 3 {
		t.Fatalf("%d calls after on, want 3", n)
	}

	// A node without Opus: off and on again changes nothing for its link.
	farOpus.Store(false)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2001", Name: "Hub"}); err != nil {
		t.Fatal(err)
	}
	codec("ulaw")
	setOpus(t, h.m, false)
	setOpus(t, h.m, true)
	if n := dials(); n != 4 {
		t.Fatalf("%d calls, want 4: the link has the codec it can have", n)
	}
}

// An incoming link stays up with its codec, and the setting counts from the
// next call.
func TestOpusLiveIncoming(t *testing.T) {
	h := newInbound(t, map[string]string{KeyIAXPort: "4570"})
	if err := h.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer h.m.Stop()
	addr := h.listenAddr(t)
	call := func(wantOpus bool) *iax2.Call {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		c, err := iax2.Dial(ctx, iax2.Config{LocalNode: "2000", RemoteNode: "1999", Addr: addr,
			Callsign: "N1CALL", DialTimeout: 5 * time.Second, Opus: true})
		if err != nil {
			t.Fatal(err)
		}
		if c.Wide() != wantOpus {
			t.Fatalf("the call has Opus: %v, want %v", c.Wide(), wantOpus)
		}
		return c
	}
	c := call(true)
	waitFor(t, "incoming link", func() bool { return h.m.WideTx() })
	setOpus(t, h.m, false)
	select {
	case <-c.Done():
		t.Fatal("the incoming link was dropped")
	case <-time.After(200 * time.Millisecond):
	}
	if st := h.m.Status(); st.State != mode.StateConnected || !h.m.WideTx() || h.listenAddr(t) != addr {
		t.Fatalf("after off: %+v", st)
	}
	if len(h.dials) != 0 {
		t.Error("the node called the caller")
	}
	_ = c.Hangup()
	waitFor(t, "ready", func() bool { return h.m.State() == mode.StateReady })
	_ = call(false).Hangup()
	waitFor(t, "ready", func() bool { return h.m.State() == mode.StateReady })
	setOpus(t, h.m, true)
	_ = call(true).Hangup()
}
