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
	// The final state must reach the cache and the clients. The cache can
	// pass through connected before the stale reply is adopted (connecting
	// again) and the kicked refresh restores it, so wait until the last
	// broadcast is the connected one and nothing reverts it afterwards.
	var last string
	drain := func() {
		for {
			select {
			case m := <-c.ch:
				last = string(m.all)
			default:
				return
			}
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		if slotState(s) == mode.StateConnected && strings.Contains(last, `"state":"connected"`) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Quiet period longer than the refresh loop's pause: no later broadcast
	// may revert the state.
	time.Sleep(500 * time.Millisecond)
	drain()
	if got := slotState(s); got != mode.StateConnected {
		t.Fatalf("cache stays on %q, want connected", got)
	}
	if !strings.Contains(last, `"state":"connected"`) {
		t.Errorf("last broadcast is not the connected state: %s", last)
	}
}
