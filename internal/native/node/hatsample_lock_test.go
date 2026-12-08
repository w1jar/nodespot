package node

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// hatSampleBlocker holds mu while it works out the sample's call. On a duplex
// hat (two RF slots) once the radio has keyed (radioLast set), that path used
// to take mu again (through splitOn) and block forever, freezing every other
// user of mu: the web Audio page's polling of InputLevel did it.
func TestHatSampleBlockerDuplexRadioKeyedNoDeadlock(t *testing.T) {
	e, r := hatSampleEngine(t, &sampleAMBE{}, nil, nil)
	r.slots = []int{1, 2}
	last := func() int { return 2 }
	e.radioLast.Store(&last)
	e.mu.Lock()
	e.active = &instance{name: mode.TGIF, m: modetest.New(mode.TGIF)}
	e.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		e.InputLevel()
		e.hatSampleBlocker(true)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("InputLevel/hatSampleBlocker did not return: self-deadlock on Engine.mu")
	}
	// mu is free afterwards.
	locked := make(chan struct{})
	go func() { e.mu.Lock(); e.mu.Unlock(); close(locked) }()
	select {
	case <-locked:
	case <-time.After(2 * time.Second):
		t.Fatal("Engine.mu is still held")
	}
}
