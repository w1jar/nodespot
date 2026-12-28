package api

import (
	"context"
	"io"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// modemNode is a Node whose hat opens after the subscription's first
// snapshot: Subscribe returns "starting", Status reads whatever the modem is
// now, and the node announces the change with an EventModem.
type modemNode struct {
	Node
	ready  atomic.Bool
	events chan node.Event
}

func (n *modemNode) status() node.Status {
	m := "starting"
	if n.ready.Load() {
		m = "ready"
	}
	return node.Status{Radio: node.RadioStatus{Kind: "mmdvm", Modem: m}}
}

func (n *modemNode) Status(context.Context) (node.Status, error) { return n.status(), nil }

func (n *modemNode) Subscribe(context.Context) (node.Status, <-chan node.Event, error) {
	return n.status(), n.events, nil
}
func (n *modemNode) Modes(context.Context) ([]node.ModeInfo, error) { return nil, nil }

// A status cached while the hat is still opening must follow the hat to
// "ready" with no command and no mode event.
func TestModemEventRefreshesStatus(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	n := &modemNode{events: make(chan node.Event, 4)}
	s := New(Deps{Store: db, Node: n, Logger: log.New(io.Discard, "", 0)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := s.hub.add()
	defer s.hub.remove(c)
	go s.watchNode(ctx)

	modem := func() string { return s.nodeJSON().Radio.Modem }
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); modem() != want && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
		}
		if got := modem(); got != want {
			t.Fatalf("cached modem %q, want %q", got, want)
		}
	}
	wait("starting")
	n.ready.Store(true)
	n.events <- node.Event{Kind: node.EventModem, Text: "ready"}
	wait("ready")
	// The broadcast follows the cache, and nothing older follows it.
	var last string
	for end := time.After(3 * time.Second); !strings.Contains(last, `"modem":"ready"`); {
		select {
		case m := <-c.ch:
			last = string(m.all)
		case <-end:
			t.Fatalf("no broadcast says ready; the last one: %s", last)
		}
	}
	for quiet := false; !quiet; {
		select {
		case m := <-c.ch:
			last = string(m.all)
		case <-time.After(50 * time.Millisecond):
			quiet = true
		}
	}
	if !strings.Contains(last, `"modem":"ready"`) {
		t.Errorf("last broadcast does not say ready: %s", last)
	}
}

func (n *modemNode) LastHeard(context.Context, int) ([]mode.Heard, error) { return nil, nil }

// vocoderNode is a Node whose AMBE server is not reached at the
// subscription's first snapshot.
type vocoderNode struct{ modemNode }

func (n *vocoderNode) status() node.Status {
	var st node.Status
	st.Vocoder.Down = !n.ready.Load()
	return st
}

func (n *vocoderNode) Status(context.Context) (node.Status, error) { return n.status(), nil }

func (n *vocoderNode) Subscribe(context.Context) (node.Status, <-chan node.Event, error) {
	return n.status(), n.events, nil
}

// A vocoder that comes back while the node is idle must not stay "Not
// answering" in the web until something else happens.
func TestVocoderEventRefreshesStatus(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	n := &vocoderNode{modemNode{events: make(chan node.Event, 4)}}
	s := New(Deps{Store: db, Node: n, Logger: log.New(io.Discard, "", 0)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.watchNode(ctx)
	wait := func(what string, ok func(NodeJSON) bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); !ok(s.nodeJSON()); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s: %+v", what, s.nodeJSON().Vocoder)
			}
		}
	}
	wait("down", func(j NodeJSON) bool { return j.Running && j.Vocoder.Down })
	n.ready.Store(true)
	n.events <- node.Event{Kind: node.EventVocoder}
	wait("up", func(j NodeJSON) bool { return !j.Vocoder.Down })
}
