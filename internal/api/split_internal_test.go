package api

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/helper"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// splitNode is a Node that records the select and connect calls.
type splitNode struct {
	Node
	mu    sync.Mutex
	calls []string
	st    node.Status
}

func (n *splitNode) rec(format string, a ...any) (node.Status, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, fmt.Sprintf(format, a...))
	return n.st, nil
}

func (n *splitNode) got() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return strings.Join(n.calls, ";")
}

func tgt(t *mode.Target) string {
	if t == nil {
		return "-"
	}
	return fmt.Sprintf("%s@%d", t.ID, t.Slot)
}

func (n *splitNode) Select(_ context.Context, m string, t *mode.Target) (node.Status, error) {
	return n.rec("select %s %s", m, tgt(t))
}
func (n *splitNode) SelectSlot(_ context.Context, s int, m string, t *mode.Target) (node.Status, error) {
	return n.rec("selectslot %d %s %s", s, m, tgt(t))
}
func (n *splitNode) SelectAnnounced(_ context.Context, m string, t *mode.Target) (node.Status, error) {
	return n.rec("announced %s %s", m, tgt(t))
}
func (n *splitNode) SelectSlotAnnounced(_ context.Context, s int, m string, t *mode.Target) (node.Status, error) {
	return n.rec("announcedslot %d %s %s", s, m, tgt(t))
}
func (n *splitNode) Connect(_ context.Context, t mode.Target) (node.Status, error) {
	return n.rec("connect %s", tgt(&t))
}
func (n *splitNode) ConnectSlot(_ context.Context, s int, t mode.Target) (node.Status, error) {
	return n.rec("connectslot %d %s", s, tgt(&t))
}
func (n *splitNode) DisconnectSlotAnnounced(_ context.Context, s int) (node.Status, error) {
	return n.rec("disconnectannounced %d", s)
}

// splitStatus is a Split node: TGIF on TS1 linked to 91, BrandMeister on TS2
// linked to 3100.
func splitStatus() node.Status {
	on := func(id string) *mode.Status {
		return &mode.Status{State: mode.StateConnected, Target: &mode.Target{ID: id}}
	}
	return node.Status{Active: mode.BM, Mode: on("3100"), Split: true, Slots: []node.SlotStatus{
		{Slot: 1, Active: mode.TGIF, Mode: on("91")},
		{Slot: 2, Active: mode.BM, Mode: on("3100")},
	}}
}

func splitServer(t *testing.T, st node.Status) (*Server, *splitNode) {
	t.Helper()
	db, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	n := &splitNode{st: st}
	s := New(Deps{Store: db, Node: n, Logger: log.New(io.Discard, "", 0)})
	s.nw.set(st)
	return s, n
}

func post(t *testing.T, h func(http.ResponseWriter, *http.Request, store.User), body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("POST", "/", strings.NewReader(body)), store.User{Username: "admin"})
	return w
}

// In Split the request's slot is the radio slot: it goes to SelectSlot and
// the target keeps no slot of its own.
func TestSplitSelectPassesRadioSlot(t *testing.T) {
	s, n := splitServer(t, splitStatus())
	if w := post(t, s.handleSelect, `{"mode":"ysf","target":"12345","slot":1}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	post(t, s.handleSelect, `{"mode":"bm","target":"91"}`) // no slot: the node's rule
	post(t, s.handleSelect, `{"mode":"","slot":1}`)
	if got, want := n.got(), "selectslot 1 ysf 12345@0;selectslot 0 bm 91@0;selectslot 1  -"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
	if w := post(t, s.handleSelect, `{"mode":"ysf","target":"1","slot":3}`); w.Code != 400 {
		t.Errorf("slot 3: %d", w.Code)
	}
}

// Beacon is timeslot 2 only: a Split select of Beacon on TS1 is a 400 and never reaches the node.
func TestSplitBeaconTS1Refused(t *testing.T) {
	s, n := splitServer(t, splitStatus())
	w := post(t, s.handleSelect, `{"mode":"beacon","target":"38306","slot":1}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "timeslot 2 only") {
		t.Errorf("TS1: %d %s", w.Code, w.Body)
	}
	if got := n.got(); got != "" {
		t.Errorf("calls %q", got)
	}
	if w := post(t, s.handleSelect, `{"mode":"beacon","target":"38306","slot":2}`); w.Code != 200 {
		t.Errorf("TS2: %d %s", w.Code, w.Body)
	}
}

// In Duplex the slot is the talkgroup's, and the plain Select is used.
func TestDuplexSelectUnchanged(t *testing.T) {
	st := splitStatus()
	st.Split, st.Slots = false, nil
	s, n := splitServer(t, st)
	post(t, s.handleSelect, `{"mode":"bm","target":"91","slot":1}`)
	post(t, s.handleConnect, `{"target":"92","slot":2}`)
	if got, want := n.got(), "select bm 91@1;connect 92@2"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// In Split connect goes to the mode on the radio slot.
func TestSplitConnectUsesSlotMode(t *testing.T) {
	s, n := splitServer(t, splitStatus())
	if w := post(t, s.handleConnect, `{"target":"3120","slot":1}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	post(t, s.handleConnect, `{"target":"9"}`)
	if got, want := n.got(), "connectslot 1 3120@0;connectslot 0 9@0"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// Schedule windows in Split name the radio slot; none is TS2.
func TestSplitScheduleLinker(t *testing.T) {
	s, n := splitServer(t, splitStatus())
	l := schedLinker{s}
	if err := l.Connect(context.Background(), mode.YSF, "12345", 1); err != nil {
		t.Fatal(err)
	}
	if err := l.Connect(context.Background(), mode.BM, "91", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := n.got(), "announcedslot 1 ysf 12345@0;announcedslot 2 bm 91@0"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
	for _, c := range []struct {
		m, target string
		slot      int
		want      bool
	}{
		{mode.TGIF, "91", 1, true},
		{mode.TGIF, "91", 2, false},
		{mode.BM, "3100", 0, true},
		{mode.BM, "", 2, true},
		{mode.BM, "3100", 1, false},
	} {
		if got, known := l.Linked(c.m, c.target, c.slot); !known || got != c.want {
			t.Errorf("Linked %s %q TS%d: %v, want %v", c.m, c.target, c.slot, got, c.want)
		}
	}
	n.mu.Lock()
	n.calls = nil
	n.mu.Unlock()
	_ = l.Disconnect(context.Background(), mode.TGIF, "91", 1)
	_ = l.Disconnect(context.Background(), mode.TGIF, "91", 2) // TS2 runs BM: nothing to drop
	_ = l.Disconnect(context.Background(), mode.BM, "", 0)
	if got, want := n.got(), "disconnectannounced 1;disconnectannounced 2"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// fakeVoc2 records the second vocoder copy's start and stop.
type fakeVoc2 struct {
	SystemHost
	calls chan string
	res   helper.Vocoder2Result
}

func (f *fakeVoc2) Vocoder2Start(context.Context) (helper.Vocoder2Result, error) {
	f.calls <- "start"
	return f.res, nil
}

func (f *fakeVoc2) Vocoder2Stop(context.Context) (helper.Vocoder2Result, error) {
	f.calls <- "stop"
	return helper.Vocoder2Result{OK: true}, nil
}

func (n *splitNode) SaveStation(_ context.Context, _ node.Station) (node.Status, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st, nil
}

// Saving the station with Split turned on starts the second vocoder copy
// (without the save waiting for it), turning it off stops it, and a save
// that leaves Split alone does neither. A refused start only logs.
func TestStationSaveSyncsVocoder2(t *testing.T) {
	off := splitStatus()
	off.Split, off.Slots = false, nil
	s, n := splitServer(t, off)
	f := &fakeVoc2{calls: make(chan string, 4), res: helper.Vocoder2Result{OK: false, Reason: "no free port"}}
	s.d.SysHost = f
	save := func() {
		t.Helper()
		if w := post(t, s.handleStationPut, `{"callsign":"N0CALL"}`); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	want := func(w string) {
		t.Helper()
		select {
		case got := <-f.calls:
			if got != w {
				t.Fatalf("helper got %q, want %q", got, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("helper not asked to %s", w)
		}
	}
	n.mu.Lock()
	n.st = splitStatus()
	n.mu.Unlock()
	save()
	want("start")
	save() // Split stays on: nothing
	n.mu.Lock()
	n.st = off
	n.mu.Unlock()
	save()
	want("stop")
	select {
	case c := <-f.calls:
		t.Fatalf("unexpected helper call %q", c)
	case <-time.After(50 * time.Millisecond):
	}
}

// A panel that starts with Split on brings the second copy up once the node
// answers.
func TestVocoder2StartsAtBoot(t *testing.T) {
	s, _ := splitServer(t, splitStatus())
	f := &fakeVoc2{calls: make(chan string, 4), res: helper.Vocoder2Result{OK: true, Addr: "127.0.0.1:2471"}}
	s.d.SysHost = f
	s.syncVocoder2(true)
	select {
	case got := <-f.calls:
		if got != "start" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no start")
	}
}

// Any status that changes Split (a reload or a backup restore as well as a
// station save) syncs the second copy once; an unchanged Split does nothing.
func TestSplitChangeFromStatusSyncsVocoder2(t *testing.T) {
	off := splitStatus()
	off.Split, off.Slots = false, nil
	s, _ := splitServer(t, off)
	f := &fakeVoc2{calls: make(chan string, 4), res: helper.Vocoder2Result{OK: true, Addr: "127.0.0.1:2471"}}
	s.d.SysHost = f
	want := func(w string) {
		t.Helper()
		select {
		case got := <-f.calls:
			if got != w {
				t.Fatalf("helper got %q, want %q", got, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("helper not asked to %s", w)
		}
	}
	s.adopt(off) // first status, Split off: nothing
	s.adopt(splitStatus())
	want("start")
	s.adopt(splitStatus())
	s.adopt(off)
	want("stop")
	select {
	case c := <-f.calls:
		t.Fatalf("unexpected helper call %q", c)
	case <-time.After(50 * time.Millisecond):
	}
}

// A duplex hat wants the second copy without Split; a radio that is neither
// duplex nor Split stops it.
func TestDuplexHatSyncsVocoder2(t *testing.T) {
	off := splitStatus()
	off.Split, off.Slots = false, nil
	duplex := off
	duplex.Radio.Duplex = true
	s, _ := splitServer(t, off)
	f := &fakeVoc2{calls: make(chan string, 4), res: helper.Vocoder2Result{OK: true, Addr: "127.0.0.1:2471"}}
	s.d.SysHost = f
	want := func(w string) {
		t.Helper()
		select {
		case got := <-f.calls:
			if got != w {
				t.Fatalf("helper got %q, want %q", got, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("helper not asked to %s", w)
		}
	}
	s.adopt(duplex) // first status, duplex hat: start
	want("start")
	split := duplex
	split.Split = true
	s.adopt(split) // Split on a duplex hat: still wanted
	s.adopt(off)   // not duplex, not Split: stop
	want("stop")
	select {
	case c := <-f.calls:
		t.Fatalf("unexpected helper call %q", c)
	case <-time.After(50 * time.Millisecond):
	}
}

// A slot-less schedule connect in Split goes to the slot the mode is already
// on (TS1 here), not always TS2.
func TestSplitScheduleConnectKeepsModeSlot(t *testing.T) {
	s, n := splitServer(t, splitStatus())
	if err := (schedLinker{s}).Connect(context.Background(), mode.TGIF, "91", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := n.got(), "announcedslot 1 tgif 91@0"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
}
