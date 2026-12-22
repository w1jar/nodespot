package api

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/nowcalling"
)

// The status kept for the Dashboard follows a local transmission that goes
// nowhere, apart from the transmission itself.
func TestNotLinkedInNodeStatus(t *testing.T) {
	s := &Server{nw: newNodeWatch(), hub: newHub(func(int) {})}
	send := func(k node.EventKind, on bool) {
		s.nodeEvent(context.Background(), node.Event{Kind: k, On: &on, At: time.Now()})
	}
	send(node.EventNotLinked, true)
	send(node.EventRx, true)
	if r := s.nw.st.Radio; !r.RxNotLinked || !r.RxActive {
		t.Fatalf("keyed: %+v", r)
	}
	send(node.EventNotLinked, false)
	if r := s.nw.st.Radio; r.RxNotLinked || !r.RxActive {
		t.Fatalf("linked meanwhile: %+v", r)
	}
}

// A call on a background mode never shows in Now calling (that is the active
// mode's); once over it goes to the recent calls.
func TestBackgroundCallNotNowCalling(t *testing.T) {
	s := &Server{nc: &ncState{tr: nowcalling.New()}}
	at := time.Now()
	tk := mode.Talker{Callsign: "N1CALL", Target: "93", Since: at}
	s.nodeEvent(context.Background(), node.Event{Kind: node.EventMode, Background: true,
		Mode: &mode.Event{Kind: mode.EventTalkStart, Mode: mode.BM, Talker: &tk, At: at}})
	if c := s.nc.tr.Snapshot().Current; c != nil {
		t.Fatalf("now calling shows a background call: %+v", c)
	}
	s.nodeEvent(context.Background(), node.Event{Kind: node.EventMode, Background: true,
		Mode: &mode.Event{Kind: mode.EventTalkEnd, Mode: mode.BM, Talker: &tk, At: at.Add(3 * time.Second)}})
	sn := s.nc.tr.Snapshot()
	if sn.Current != nil || len(sn.Recent) != 1 || sn.Recent[0].Kind != mode.BM || sn.Recent[0].Call != "N1CALL" {
		t.Fatalf("snapshot %+v", sn)
	}
}
