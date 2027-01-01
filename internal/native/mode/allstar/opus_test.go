package allstar

import (
	"context"
	"fmt"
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

// Opus is saved only while it is off: versions before 1.10.0 do not start with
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
