package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// tapFake is a mode that decodes for the listeners itself (D-Star on a chip).
type tapFake struct {
	*modetest.Fake
	mu   sync.Mutex
	tap  func(uint64, *audio.Frame)
	want func() bool
}

func (f *tapFake) SetListenTap(tap func(uint64, *audio.Frame), want func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tap, f.want = tap, want
}

// A mode's own decode reaches the browser's Listen, paced, and want follows
// whether anybody listens.
func TestListenTapReachesListeners(t *testing.T) {
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	var fake *tapFake
	e, err := New(cfg, Options{Radio: radio.NewFake(), Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n == mode.DStar {
				fake = &tapFake{Fake: modetest.New(n)}
				return fake, nil
			}
			return modetest.New(n), nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if fake == nil {
		t.Fatal("the mode was not built")
	}
	fake.mu.Lock()
	tap, want := fake.tap, fake.want
	fake.mu.Unlock()
	if tap == nil || want == nil {
		t.Fatal("no listen tap set")
	}
	if want() {
		t.Fatal("want with nobody listening")
	}
	l, ok := e.listen.Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	if !want() {
		t.Fatal("no want with a listener")
	}
	for k := range 4 {
		var f audio.Frame
		f[0] = int16(100 + k)
		tap(7, &f)
	}
	for k := range 4 {
		select {
		case lf := <-l.C:
			if lf.Slot != listenTapTag || lf.PCM[0] != int16(100+k) {
				t.Fatalf("frame %d: slot %d sample %d", k, lf.Slot, lf.PCM[0])
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("frame %d did not reach the listener", k)
		}
	}
}
