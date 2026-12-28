package api

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// lastNodeSent is the last "node" event queued for c.
func lastNodeSent(c *client) (j NodeJSON, ok bool) {
	for {
		select {
		case m := <-c.ch:
			if data, is := bytes.CutPrefix(m.all, []byte("event: node\ndata: ")); is {
				j = NodeJSON{}
				ok = json.Unmarshal(data, &j) == nil
			}
		default:
			return j, ok
		}
	}
}

// readNodeStub answers Status with what read gives.
type readNodeStub struct {
	Node
	read func() node.Status
}

func (n readNodeStub) Status(context.Context) (node.Status, error) { return n.read(), nil }

// A status read from before an event that was folded in meanwhile does not
// bring the old state back: the transmission stayed on the Dashboard, which
// kept the browser's push-to-talk off.
func TestReadOlderThanEvent(t *testing.T) {
	asked, answer := make(chan bool), make(chan node.Status)
	s := &Server{nw: newNodeWatch(), hub: newHub(func(int) {}), nwKick: make(chan struct{}, 1)}
	s.d.Node = readNodeStub{read: func() node.Status { asked <- true; return <-answer }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.refreshLoop(ctx)
	c := s.hub.add()
	event := func(on bool) {
		s.nodeEvent(ctx, node.Event{Kind: node.EventRx, On: &on, At: time.Now()})
	}
	event(true)
	s.nodeChanged()
	<-asked
	event(false)
	old := node.Status{Active: mode.BM}
	old.Radio.RxActive = true
	answer <- old

	select { // it is read again, as the rest of it may be old too
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the status was not read again")
	}
	if j, ok := lastNodeSent(c); !ok || j.Radio.RxActive || j.Active != mode.BM {
		t.Fatalf("sent %v: rxActive %v, active %q", ok, j.Radio.RxActive, j.Active)
	}
	answer <- node.Status{Active: mode.YSF}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if j, ok := lastNodeSent(c); ok && j.Active == mode.YSF && !j.Radio.RxActive {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the second read was not sent")
		}
		time.Sleep(time.Millisecond)
	}
}

// Two senders at once: the pages end on the status the server has.
func TestNodeStatusSentInOrder(t *testing.T) {
	s := &Server{nw: newNodeWatch(), hub: newHub(func(int) {})}
	c := s.hub.add()
	st := func(state mode.State) node.Status {
		return node.Status{Active: mode.BM, Mode: &mode.Status{Mode: mode.BM, State: state}}
	}
	for i := range 20000 {
		s.nw.set(st(mode.StateConnecting))
		done := make(chan bool)
		go func() { s.broadcastNodeStatus(); done <- true }()
		s.setAndBroadcast(st(mode.StateConnected))
		<-done
		if j, ok := lastNodeSent(c); !ok || j.Mode.State != mode.StateConnected {
			t.Fatalf("round %d: the last status sent is %q", i, j.Mode.State)
		}
	}
}
