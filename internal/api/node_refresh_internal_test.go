package api

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// raceNode is a Node whose select returns the "connecting" status of the
// moment of the command, but only after the node's Connected event has been
// folded into the cache (the refresh it started was adopted first). Status
// reports the node's current state: connected.
type raceNode struct {
	Node
	srv        *Server
	connecting node.Status
	connected  node.Status
}

func (n *raceNode) Status(context.Context) (node.Status, error) { return n.connected, nil }

func (n *raceNode) SelectSlot(context.Context, int, string, *mode.Target) (node.Status, error) {
	n.srv.nodeChanged() // the Connected event
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, _ := n.srv.nw.status(); st.Slots[0].Mode.State == mode.StateConnected {
			break
		}
		time.Sleep(time.Millisecond)
	}
	return n.connecting, nil // the slow reply, older than the cache
}

func slotState(s *Server) mode.State { return s.nodeJSON().Slots[0].Mode.State }

// A command's reply older than an event's refresh must not leave the cache on
// the old state: Split TS1 stayed on "Connecting…" until a page reload.
func TestAdoptStaleCommandStatusConverges(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	slot := func(state mode.State) node.Status {
		return node.Status{Active: mode.BM, Split: true, Slots: []node.SlotStatus{
			{Slot: 1, Active: mode.BM, Mode: &mode.Status{State: state, Target: &mode.Target{ID: "91"}}},
			{Slot: 2},
		}}
	}
	n := &raceNode{connecting: slot(mode.StateConnecting), connected: slot(mode.StateConnected)}
	s := New(Deps{Store: db, Node: n, Logger: log.New(io.Discard, "", 0)})
	n.srv = s
	s.nw.set(slot(mode.StateIdle))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.refreshLoop(ctx)
	c := s.hub.add()
	defer s.hub.remove(c)

	if w := post(t, s.handleSelect, `{"mode":"bm","target":"91","slot":1}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// The final state must reach the cache and the clients.
	deadline := time.Now().Add(3 * time.Second)
	for slotState(s) != mode.StateConnected && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := slotState(s); got != mode.StateConnected {
		t.Fatalf("cache stays on %q, want connected", got)
	}
	var last string
	for drained := false; !drained; {
		select {
		case m := <-c.ch:
			last = string(m.all)
		default:
			drained = true
		}
	}
	if !strings.Contains(last, `"state":"connected"`) {
		t.Errorf("last broadcast is not the connected state: %s", last)
	}
}
