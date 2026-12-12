package allstar

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// scanNodes lists the nodes in Status().Scan, in order.
func scanNodes(h *harness) []string {
	var l []string
	for _, s := range h.m.Status().Scan {
		l = append(l, s.Node)
	}
	return l
}

func scanState(h *harness, node string) (mode.ScanNode, bool) {
	for _, s := range h.m.Status().Scan {
		if s.Node == node {
			return s, true
		}
	}
	return mode.ScanNode{}, false
}

// dialed lists the nodes dialed so far, in order.
func (h *harness) dialed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var l []string
	for _, c := range h.dials {
		l = append(l, c.RemoteNode)
	}
	return l
}

// linkTo returns the fake link of the first dial to node (every dial must
// have succeeded, so links and dials match up).
func (h *harness) linkTo(t *testing.T, node string) *fakeLink {
	t.Helper()
	waitFor(t, "dial to "+node, func() bool {
		for _, n := range h.dialed() {
			if n == node {
				return true
			}
		}
		return false
	})
	h.mu.Lock()
	idx := -1
	for i, c := range h.dials {
		if c.RemoteNode == node {
			idx = i
			break
		}
	}
	h.mu.Unlock()
	return h.link(t, idx+1)
}

func waitScan(t *testing.T, h *harness, want ...string) {
	t.Helper()
	waitFor(t, "scan list "+strings.Join(want, ","), func() bool {
		return reflect.DeepEqual(scanNodes(h), want)
	})
}

func (l *fakeLink) isHungUp() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.hungup }

func TestScanNotStarted(t *testing.T) {
	h := newHarness(t, nil)
	h.m.SetScan([]string{"2000", "2001"}, []string{"2000"})
	time.Sleep(50 * time.Millisecond)
	if len(h.dialed()) != 0 || len(h.m.Status().Scan) != 0 {
		t.Fatalf("scanned while not started: dials %v scan %v", h.dialed(), h.m.Status().Scan)
	}
	// Started later: the stored lists take effect.
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	waitScan(t, h, "2000", "2001")
}

func TestScanActiveScansAll(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2010", "2000", "2005"}, []string{"2000"})
	waitScan(t, h, "2000", "2005", "2010") // sorted
	waitFor(t, "all idle", func() bool {
		for _, s := range h.m.Status().Scan {
			if s.State != mode.ScanIdle {
				return false
			}
		}
		return len(h.m.Status().Scan) == 3
	})
	// Dial config: ephemeral port, own node as local node.
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.dials {
		if c.LocalNode != "1999" || c.ListenAddr.IsValid() {
			t.Fatalf("dial config %+v", c)
		}
	}
}

func TestScanMutedScansPinnedOnly(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(true)
	h.m.SetScan([]string{"2000", "2001", "2005"}, []string{"2001"})
	waitScan(t, h, "2001")
	// Back to active: everything; muted again: only pinned, others hung up.
	h.m.SetMuted(false)
	waitScan(t, h, "2000", "2001", "2005")
	l := h.linkTo(t, "2005")
	h.m.SetMuted(true)
	waitScan(t, h, "2001")
	if !l.isHungUp() {
		t.Fatal("dropped scan link not hung up")
	}
}

func TestScanExcludesOwnLinkedAndOutOfRange(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	h.m.SetScan([]string{
		"1999",    // own node
		"2003",    // linked node
		"1234",    // private, below 2000
		"1999999", // public, below the EchoLink range
		"3000000", // EchoLink range
		"3500000", // EchoLink range
		"3999999", // EchoLink range
		"4000000", // above EchoLink range
		"abc",     // not a node
		"2000",
	}, nil)
	waitScan(t, h, "1999999", "2000", "4000000")
	for _, n := range h.dialed() {
		switch n {
		case "1999", "1234", "3000000", "3500000", "3999999", "abc":
			t.Fatalf("dialed excluded node %s", n)
		}
	}
	// 2003 was dialed once only: as the main link.
	h.linkTo(t, "2003")
	time.Sleep(30 * time.Millisecond)
	cnt := 0
	for _, n := range h.dialed() {
		if n == "2003" {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatalf("2003 dialed %d times", cnt)
	}
}

func TestScanSkipList(t *testing.T) {
	h := newHarness(t, map[string]string{KeyScanSkip: "2001, 2005"})
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000", "2001", "2005"}, []string{"2001"})
	waitScan(t, h, "2000")
	time.Sleep(30 * time.Millisecond)
	for _, n := range h.dialed() {
		if n != "2000" {
			t.Fatalf("dialed skipped node %s", n)
		}
	}
	h.m.SetMuted(true) // only 2001 is pinned, and it is skipped
	waitScan(t, h)
}

func TestScanSkipListChecked(t *testing.T) {
	s := mode.Settings{Values: map[string]string{KeyNode: "1999", KeyScanSkip: "55553, N0CALL"}}
	if err := Spec().Check(s); err == nil || !strings.Contains(err.Error(), "never scan") {
		t.Fatalf("err = %v", err)
	}
	s.Values[KeyScanSkip] = "55553 2000,55553"
	if err := Spec().Check(s); err != nil {
		t.Fatal(err)
	}
}

func TestScanKeyedIdleAndEvents(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanIdle })
	s0, _ := scanState(h, "2000")
	if !s0.LastKeyed.IsZero() {
		t.Fatalf("LastKeyed set before any key: %v", s0.LastKeyed)
	}
	// Drain earlier events, then key.
	for drained := false; !drained; {
		select {
		case <-h.m.Events():
		default:
			drained = true
		}
	}
	l := h.linkTo(t, "2000")
	l.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
	waitFor(t, "keyed", func() bool { s, _ := scanState(h, "2000"); return s.State == mode.ScanKeyed })
	s1, _ := scanState(h, "2000")
	if s1.LastKeyed.IsZero() {
		t.Fatal("LastKeyed not recorded")
	}
	gotScan := false
	for done := false; !done; {
		select {
		case ev := <-h.m.Events():
			if ev.Kind == mode.EventScan {
				gotScan = true
			}
		default:
			done = true
		}
	}
	if !gotScan {
		t.Fatal("no EventScan on key")
	}
	// Audio is dropped and an unkey returns it to idle.
	l.recv <- audio.Frame{}
	l.events <- iax2.Event{Kind: iax2.EventLinkList, Links: iax2.ParseLinkList("T2001")}
	l.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: false}
	waitFor(t, "idle again", func() bool { s, _ := scanState(h, "2000"); return s.State == mode.ScanIdle })
	s2, _ := scanState(h, "2000")
	if s2.LastKeyed.Before(s1.LastKeyed) || s2.LastKeyed.IsZero() {
		t.Fatalf("LastKeyed %v then %v", s1.LastKeyed, s2.LastKeyed)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sent != 0 || len(l.keys) != 0 {
		t.Fatalf("scan link sent %d frames, keys %v", l.sent, l.keys)
	}
}

func TestScanStopEndsAll(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000", "2001"}, nil)
	waitScan(t, h, "2000", "2001")
	a, b := h.linkTo(t, "2000"), h.linkTo(t, "2001")
	_ = h.m.Stop()
	if !a.isHungUp() || !b.isHungUp() {
		t.Fatal("scan links not hung up by Stop")
	}
	if len(h.m.Status().Scan) != 0 {
		t.Fatalf("scan after Stop: %v", h.m.Status().Scan)
	}
	n := len(h.dialed())
	time.Sleep(60 * time.Millisecond) // several retry periods
	if len(h.dialed()) != n {
		t.Fatal("redialed after Stop")
	}
}

func TestScanSetScanAddsAndDrops(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000", "2001"}, nil)
	waitScan(t, h, "2000", "2001")
	l0 := h.linkTo(t, "2000")
	l1 := h.linkTo(t, "2001")
	h.m.SetScan([]string{"2001", "2002x", "2004"}, nil)
	waitScan(t, h, "2001", "2004")
	if !l0.isHungUp() {
		t.Fatal("dropped node's link not hung up")
	}
	if l1.isHungUp() {
		t.Fatal("kept node's link was restarted")
	}
	n := 0
	for _, d := range h.dialed() {
		if d == "2001" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("2001 dialed %d times", n)
	}
	h.m.SetScan(nil, nil)
	waitScan(t, h)
	if !l1.isHungUp() {
		t.Fatal("link not hung up on empty list")
	}
}

func TestScanRetriesThenRedialsSlowlyAfterRefusal(t *testing.T) {
	h := newHarness(t, nil)
	h.mu.Lock()
	h.fail = iax2.ErrRejected
	h.mu.Unlock()
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000"}, nil)
	waitFor(t, "dial", func() bool { return len(h.dialed()) >= 1 })
	waitFor(t, "error shown", func() bool {
		s, ok := scanState(h, "2000")
		return ok && s.State == mode.ScanConnecting && s.Error != ""
	})
	time.Sleep(100 * time.Millisecond) // RetryMin is 10 ms: a plain error would have retried
	if n := len(h.dialed()); n != 1 {
		t.Fatalf("redialed %d times after a rejection", n)
	}
	if scanRedial < time.Minute {
		t.Fatalf("scanRedial %v", scanRedial)
	}
}

func TestScanRetriesAfterPlainFailure(t *testing.T) {
	h := newHarness(t, nil)
	h.mu.Lock()
	h.fail = context.DeadlineExceeded
	h.mu.Unlock()
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000"}, nil)
	waitFor(t, "retries", func() bool { return len(h.dialed()) >= 3 })
	h.mu.Lock()
	h.fail = nil
	h.mu.Unlock()
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanIdle })
	if s, _ := scanState(h, "2000"); s.Error != "" {
		t.Fatalf("error not cleared: %q", s.Error)
	}
}

func TestScanNodeNotFoundWaitsLong(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2002"}, nil) // the harness resolver says not found
	waitFor(t, "error shown", func() bool { s, ok := scanState(h, "2002"); return ok && s.Error != "" })
	time.Sleep(100 * time.Millisecond)
	if n := len(h.dialed()); n != 0 {
		t.Fatalf("dialed %d times", n)
	}
	if s, _ := scanState(h, "2002"); s.State != mode.ScanConnecting {
		t.Fatalf("state %q", s.State)
	}
}

// endedScan starts the mode, scans node 2000 and has the far end hang up
// the answered link; it returns once the scan state is ended.
func endedScan(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2000"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanIdle })
	h.linkTo(t, "2000").end(iax2.ErrHungUp)
	waitFor(t, "ended", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanEnded })
	return h
}

func TestScanFarEndEndsLinkNoRedial(t *testing.T) {
	h := endedScan(t)
	time.Sleep(60 * time.Millisecond) // well beyond RetryMin/RetryMax
	if n := len(h.dialed()); n != 1 {
		t.Fatalf("dials %d, want 1 (no redial)", n)
	}
	s, _ := scanState(h, "2000")
	if s.State != mode.ScanEnded || s.Error != "the node ended the scan link" {
		t.Fatalf("scan %+v", s)
	}
}

func TestScanRetryScanRedials(t *testing.T) {
	h := endedScan(t)
	h.m.RetryScan([]string{"2000"})
	waitFor(t, "second dial", func() bool { return len(h.dialed()) == 2 })
	waitFor(t, "idle again", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanIdle })
}

func TestScanStopStartRedials(t *testing.T) {
	h := endedScan(t)
	_ = h.m.Stop()
	if len(h.m.Status().Scan) != 0 {
		t.Fatalf("scan after stop: %v", h.m.Status().Scan)
	}
	_ = h.m.Start(context.Background())
	waitFor(t, "second dial", func() bool { return len(h.dialed()) == 2 })
	waitFor(t, "idle again", func() bool { s, ok := scanState(h, "2000"); return ok && s.State == mode.ScanIdle })
}

func TestScanEndedStaysEndedWhenReadded(t *testing.T) {
	h := endedScan(t)
	h.m.SetScan(nil, nil)
	waitScan(t, h)
	h.m.SetScan([]string{"2000"}, nil)
	waitScan(t, h, "2000")
	time.Sleep(60 * time.Millisecond)
	if n := len(h.dialed()); n != 1 {
		t.Fatalf("dials %d, want 1", n)
	}
	if s, _ := scanState(h, "2000"); s.State != mode.ScanEnded {
		t.Fatalf("state %q", s.State)
	}
}

// linkedToFavorite starts the mode scanning 2003 (and more) and links to
// 2003, which takes over its scan link's call: no dial for the link.
func linkedToFavorite(t *testing.T, mod func(*Options), more ...string) (*harness, *fakeLink) {
	t.Helper()
	h := newHarnessWith(t, nil, mod)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan(append([]string{"2003"}, more...), nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool { return h.m.Status().State == mode.StateConnected })
	main := h.linkTo(t, "2003")
	if main.isHungUp() {
		t.Fatal("scan call hung up on connect")
	}
	return h, main
}

// Disconnecting from a favorite keeps the call as its scan link: no hangup,
// no new dial, and its key state shows on the scan link at once.
func TestScanDisconnectHandsCallOver(t *testing.T) {
	h, main := linkedToFavorite(t, nil)
	h.m.Send(audio.Frame{}) // keyed: the handover unkeys
	waitFor(t, "keyed", func() bool { main.mu.Lock(); defer main.mu.Unlock(); return len(main.keys) > 0 })
	if err := h.m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle at once", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	if main.isHungUp() {
		t.Fatal("main call hung up")
	}
	if n := len(h.dialed()); n != 1 {
		t.Fatalf("dials %v, want only the first scan dial", h.dialed())
	}
	main.mu.Lock()
	keys := append([]bool(nil), main.keys...)
	main.mu.Unlock()
	if len(keys) == 0 || keys[len(keys)-1] {
		t.Fatalf("keys %v, want the last one false", keys)
	}
	main.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
	waitFor(t, "keyed on the scan link", func() bool { s, _ := scanState(h, "2003"); return s.State == mode.ScanKeyed })
	if tk := h.m.Status().Talker; tk != nil {
		t.Fatalf("talker %+v from a scan link", tk)
	}
	// The scan link owns the call now: stopping hangs it up.
	_ = h.m.Stop()
	waitFor(t, "hung up on stop", main.isHungUp)
}

// Leaving a favorite while it transmits: its scan link starts keyed, as no
// new key-up comes until the next transmission.
func TestScanDisconnectWhileKeyedStartsKeyed(t *testing.T) {
	h, main := linkedToFavorite(t, nil)
	main.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
	waitFor(t, "talker", func() bool { return h.m.Status().Talker != nil })
	if err := h.m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "keyed at once", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanKeyed })
	main.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: false}
	waitFor(t, "idle after the unkey", func() bool { s, _ := scanState(h, "2003"); return s.State == mode.ScanIdle })
}

// Linking to a favorite while it transmits shows its talker at once, and a
// key event the scan link reads during the takeover is not lost.
func TestScanConnectWhileKeyedShowsTalker(t *testing.T) {
	for i := 0; i < 20; i++ {
		h := newHarnessWith(t, nil, nil)
		_ = h.m.Start(context.Background())
		h.m.SetMuted(false)
		h.m.SetScan([]string{"2003"}, nil)
		waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
		scan := h.linkTo(t, "2003")
		// Sent just before the takeover: read by the scan link or the main link,
		// the talker shows either way.
		go func() { scan.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true} }()
		if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "talker", func() bool { return h.m.Status().Talker != nil })
		_ = h.m.Stop()
	}
}

// Linking to a favorite mid-transmission and then away from it: it is
// still transmitting, so its scan link starts keyed.
func TestScanTakenKeyedHandsBackKeyed(t *testing.T) {
	h := newHarnessWith(t, nil, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003", "2004"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	scan := h.linkTo(t, "2003")
	scan.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
	waitFor(t, "keyed", func() bool { s, _ := scanState(h, "2003"); return s.State == mode.ScanKeyed })
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "talker", func() bool { return h.m.Status().Talker != nil })
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2004"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "keyed again at once", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanKeyed })
}

// Switching between two favorites while rescans come from elsewhere (a
// favorites update): the call handed back is never hung up and redialed,
// so the favorite left mid-transmission stays keyed, and no scan link is
// dialed to the node being linked.
func TestScanSwitchDuringRescans(t *testing.T) {
	h := newHarnessWith(t, nil, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	list := []string{"2003", "2004"}
	h.m.SetScan(list, nil)
	for _, n := range list {
		waitFor(t, "idle "+n, func() bool { s, ok := scanState(h, n); return ok && s.State == mode.ScanIdle })
	}
	calls := map[string]*fakeLink{"2003": h.linkTo(t, "2003"), "2004": h.linkTo(t, "2004")}
	for _, n := range list {
		calls[n].events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
		waitFor(t, "keyed "+n, func() bool { s, _ := scanState(h, n); return s.State == mode.ScanKeyed })
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				h.m.SetScan(list, nil)
			}
		}
	}()
	for i := 0; i < 30; i++ {
		to, from := list[i%2], list[(i+1)%2]
		if err := h.m.Connect(context.Background(), mode.Target{ID: to}); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			if s, ok := scanState(h, from); !ok || s.State != mode.ScanKeyed {
				close(stop)
				wg.Wait()
				t.Fatalf("switch %d: %s left mid-transmission reads %+v", i, from, s)
			}
		}
	}
	close(stop)
	wg.Wait()
	for n, c := range calls {
		if c.isHungUp() {
			t.Errorf("%s call hung up", n)
		}
	}
	if d := h.dialed(); len(d) != 2 {
		t.Errorf("dials %v, want the two first scan dials only", d)
	}
}

// Linking elsewhere hands the old favorite's call over too.
func TestScanConnectElsewhereHandsCallOver(t *testing.T) {
	h, main := linkedToFavorite(t, nil)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2004"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	h.linkTo(t, "2004")
	if main.isHungUp() {
		t.Fatal("old call hung up")
	}
	for _, n := range h.dialed()[1:] {
		if n == "2003" {
			t.Fatal("2003 dialed again")
		}
	}
}

// A node not to be scanned is hung up as before.
func TestScanDisconnectHangsUpUnscanned(t *testing.T) {
	h := newHarness(t, map[string]string{KeyScanSkip: "2003"})
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003"}, nil)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	main := h.linkTo(t, "2003")
	waitFor(t, "connected", func() bool { return h.m.Status().State == mode.StateConnected })
	_ = h.m.Disconnect(context.Background())
	if !main.isHungUp() {
		t.Fatal("call not hung up")
	}
	if len(h.m.Status().Scan) != 0 {
		t.Fatalf("scan %v", h.m.Status().Scan)
	}
}

// When the favorite drops us, its scan link waits for the node to drop the
// old link, and a hangup on that first dial is retried soon, not after
// scanRedial.
func TestScanAfterDroppedSettlesAndRetries(t *testing.T) {
	h, main := linkedToFavorite(t, func(o *Options) { o.ScanSettle = 80 * time.Millisecond })
	h.mu.Lock()
	h.failOnce = iax2.ErrHungUp // the first scan dial fails; the quick retry works
	h.mu.Unlock()
	start := time.Now()
	main.end(iax2.ErrHungUp)
	waitFor(t, "scan dial", func() bool { return len(h.dialed()) == 2 })
	if d := time.Since(start); d < 60*time.Millisecond {
		t.Fatalf("scan dialed %v after the drop, want the settle first", d)
	}
	waitFor(t, "idle again", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
}

// The settle applies only after an unlink: a plain new favorite is dialed at once.
func TestScanNewFavoriteNoSettle(t *testing.T) {
	h := newHarnessWith(t, nil, func(o *Options) { o.ScanSettle = time.Hour })
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
}

// A call from the IAX port (incoming links off) is not kept: the next link
// needs the port. The scan link dials again after the settle.
func TestScanDisconnectFromIAXPortRedials(t *testing.T) {
	h := newHarnessWith(t, map[string]string{KeyIAXPort: "4569"}, func(o *Options) { o.ScanSettle = 10 * time.Millisecond })
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003"}, nil)
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	main := h.linkTo(t, "2003")
	waitFor(t, "connected", func() bool { return h.m.Status().State == mode.StateConnected })
	_ = h.m.Disconnect(context.Background())
	if !main.isHungUp() {
		t.Fatal("call from the IAX port kept")
	}
	waitFor(t, "scan dial", func() bool { return len(h.dialed()) == 2 })
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
}

// Connecting to a scanned favorite takes over its scan link's call: no
// hangup, no dial; the link keys on that call, and a node keyed on the scan
// link is the talker at once.
func TestScanConnectTakesScanCall(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	scan := h.linkTo(t, "2003")
	scan.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: true}
	waitFor(t, "keyed", func() bool { s, _ := scanState(h, "2003"); return s.State == mode.ScanKeyed })
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool { return h.m.Status().State == mode.StateConnected })
	if scan.isHungUp() || len(h.dialed()) != 1 {
		t.Fatalf("hung up %v, dials %v", scan.isHungUp(), h.dialed())
	}
	if len(h.m.Status().Scan) != 0 {
		t.Fatalf("scan %v while linked", h.m.Status().Scan)
	}
	waitFor(t, "talker", func() bool { tk := h.m.Status().Talker; return tk != nil && tk.Callsign == "2003" })
	h.m.Send(audio.Frame{})
	waitFor(t, "keyed out", func() bool { scan.mu.Lock(); defer scan.mu.Unlock(); return len(scan.keys) > 0 && scan.keys[0] })
}

// A scan call that ended is not taken: the link dials.
func TestScanConnectDialsWhenScanCallEnded(t *testing.T) {
	h := newHarness(t, nil)
	_ = h.m.Start(context.Background())
	t.Cleanup(func() { _ = h.m.Stop() })
	h.m.SetMuted(false)
	h.m.SetScan([]string{"2003"}, nil)
	waitFor(t, "idle", func() bool { s, ok := scanState(h, "2003"); return ok && s.State == mode.ScanIdle })
	h.mu.Lock()
	h.fail = iax2.ErrRejected // the scan link stays down
	h.mu.Unlock()
	h.linkTo(t, "2003").end(errors.New("lost"))
	waitFor(t, "scan down", func() bool { s, _ := scanState(h, "2003"); return s.State == mode.ScanConnecting })
	h.mu.Lock()
	h.fail = nil
	h.mu.Unlock()
	if err := h.m.Connect(context.Background(), mode.Target{ID: "2003"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool { return h.m.Status().State == mode.StateConnected })
	if n := len(h.dialed()); n < 2 {
		t.Fatalf("dials %v, want a new dial for the link", h.dialed())
	}
}
