package allstar

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/statpost"
)

// testClock is a mode.Env.Now that stands still until it is moved.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func loud() audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = 3000 * int16(1-2*(i/4%2))
	}
	return f
}

// key has the far side of l key or unkey.
func (l *fakeLink) key(on bool) {
	l.mu.Lock()
	l.rxk = on
	l.mu.Unlock()
	l.events <- iax2.Event{Kind: iax2.EventRxKey, Keyed: on}
}

func (l *fakeLink) say(n int) {
	for range n {
		l.recv <- loud()
	}
}

// call is a whole call with n frames of speech, read as they come.
func (l *fakeLink) call(n int) {
	l.key(true)
	l.say(n)
	for i := 0; len(l.recv) > 0 && i < 5000; i++ {
		time.Sleep(time.Millisecond)
	}
	l.key(false)
}

func (l *fakeLink) counts() (sent int, keys []bool, hung bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sent, append([]bool(nil), l.keys...), l.hungup
}

type monRig struct {
	*harness
	clk   *testClock
	mu2   sync.Mutex
	tunes []string // what OnRetune was told ("" for nil)
}

func newMonitors(t *testing.T, vals map[string]string, mod func(*Options)) *monRig {
	t.Helper()
	all := map[string]string{KeyMonitor: "2000, 2001", KeyRegister: "false"}
	for k, v := range vals {
		all[k] = v
	}
	g := &monRig{clk: &testClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}}
	g.harness = newHarnessWith(t, all, func(o *Options) {
		o.MonitorStart, o.MonitorTick = time.Millisecond, 5*time.Millisecond
		o.MonitorSettled = time.Nanosecond
		if mod != nil {
			mod(o)
		}
	})
	g.m.env.Now = g.clk.Now
	g.m.Base.Init(mode.AllStar, "AllStar", g.clk.Now)
	g.m.OnRetune(func(tg *mode.Target) {
		g.mu2.Lock()
		defer g.mu2.Unlock()
		if tg == nil {
			g.tunes = append(g.tunes, "")
		} else {
			g.tunes = append(g.tunes, tg.ID)
		}
	})
	return g
}

func (g *monRig) start(t *testing.T) {
	t.Helper()
	if err := g.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.m.Stop() })
}

// to is the nth call placed to node.
func (g *monRig) to(t *testing.T, node string, n int) *fakeLink {
	t.Helper()
	var l *fakeLink
	waitFor(t, fmt.Sprintf("call %d to %s", n, node), func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		k := 0
		for _, x := range g.links {
			if x.node == node {
				if k++; k == n {
					l = x
					return true
				}
			}
		}
		return false
	})
	return l
}

func (g *monRig) calls() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.links) }

func (g *monRig) monitorState(node string) mode.Monitor {
	for _, x := range g.m.Status().Monitors {
		if x.Node == node {
			return x
		}
	}
	return mode.Monitor{}
}

func (g *monRig) up(t *testing.T, nodes ...string) {
	t.Helper()
	for _, n := range nodes {
		waitFor(t, n+" monitored", func() bool { return g.monitorState(n).State == mode.StateConnected })
	}
}

func (g *monRig) talker() string {
	if tk := g.m.Status().Talker; tk != nil {
		return tk.Target
	}
	return ""
}

func (g *monRig) hang() uint32 {
	if h := g.m.Status().Hang; h != nil {
		return h.TG
	}
	return 0
}

func (g *monRig) linked(node string) func() bool {
	return func() bool {
		st := g.m.Status()
		return st.State == mode.StateConnected && st.Target != nil && st.Target.ID == node
	}
}

// drainRecv counts the frames queued for the radio.
func (g *monRig) drainRecv() int {
	n := 0
	for {
		select {
		case <-g.m.Recv():
			n++
		default:
			return n
		}
	}
}

func neverSent(t *testing.T, l *fakeLink) {
	t.Helper()
	sent, keys, _ := l.counts()
	for _, k := range keys {
		if k {
			t.Errorf("node %s was keyed", l.node)
		}
	}
	if sent != 0 {
		t.Errorf("node %s was sent %d frames", l.node, sent)
	}
}

func TestMonitorSettings(t *testing.T) {
	for _, tt := range []struct{ key, val, want string }{
		{KeyMonitor, "2000,2001 2002", ""},
		{KeyMonitor, "2000,2000,2001,2002", ""},
		{KeyMonitor, "2000,2001,2002,2003", "at most 3"},
		{KeyMonitor, "1999", "is this node"},
		{KeyMonitor, "N0CALL", "not a node number"},
		{KeyCallHang, "301", "0 to 300"},
		{KeyCallHang, "0", ""},
		{KeyTuneHold, "-1", "0 to 1440"},
	} {
		err := Spec().Check(mode.Settings{Values: map[string]string{KeyNode: "1999", tt.key: tt.val}})
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s=%s: %v, want %q", tt.key, tt.val, err, tt.want)
		}
	}
}

// One call plays at a time; after it only its node does, for the hang; the
// other node's call, still going, is heard when the hang ends.
func TestMonitorFirstCallWinsAndHang(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a, b := g.to(t, "2000", 1), g.to(t, "2001", 1)
	if st := g.m.Status(); st.State != mode.StateReady || st.Target != nil || g.m.TxLinked() {
		t.Fatalf("monitoring only: %+v", st)
	}
	a.key(true)
	a.say(15)
	waitFor(t, "2000 talks", func() bool { return g.talker() == "2000" })
	waitFor(t, "its audio", func() bool { return len(g.m.Recv()) == 15 })
	b.key(true)
	b.say(20)
	waitFor(t, "2001 is read", func() bool { return len(b.recv) == 0 })
	if g.talker() != "2000" || len(g.m.Recv()) != 15 {
		t.Fatalf("2001 cut in: talker %s, %d frames", g.talker(), len(g.m.Recv()))
	}
	a.key(false)
	waitFor(t, "the hang", func() bool { return g.hang() == 2000 })
	b.say(5)
	waitFor(t, "2001 is read", func() bool { return len(b.recv) == 0 })
	if g.talker() != "" {
		t.Fatal("2001 plays during the hang of 2000")
	}
	if !g.m.TxLinked() || g.m.HangTarget(0) == nil || g.m.HangTarget(0).ID != "2000" {
		t.Fatal("a keyup has nowhere to go during the hang")
	}
	g.clk.add(10 * time.Second)
	if g.m.TxLinked() || g.hang() != 0 {
		t.Fatal("the hang does not end")
	}
	b.say(1)
	waitFor(t, "2001 talks", func() bool { return g.talker() == "2001" })
	neverSent(t, a)
	neverSent(t, b)
}

// A kerchunk starts no hang, a carrier without a voice takes no channel, and
// a hub that stays keyed in silence loses it.
func TestMonitorSpeechOnly(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a, b := g.to(t, "2000", 1), g.to(t, "2001", 1)
	a.key(true)
	a.recv <- audio.Frame{}
	b.key(true)
	b.say(monitorMinSpeech - 1)
	waitFor(t, "2001 talks", func() bool { return g.talker() == "2001" })
	b.key(false)
	waitFor(t, "2001 is quiet", func() bool { return g.talker() == "" })
	if g.hang() != 0 || g.m.LastHeard() != nil {
		t.Fatal("a kerchunk started the hang")
	}
	a.say(1)
	waitFor(t, "2000 talks", func() bool { return g.talker() == "2000" })
	g.clk.add(monitorStale)
	b.key(true)
	b.say(1)
	waitFor(t, "2001 takes over", func() bool { return g.talker() == "2001" })
}

// A keyup during the hang takes the monitor's call over: no new call, nothing
// lost, and the other monitors are silent.
func TestMonitorKeyupDuringHang(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a, b := g.to(t, "2000", 1), g.to(t, "2001", 1)
	a.call(20)
	waitFor(t, "the hang", func() bool { return g.hang() == 2000 })
	g.drainRecv()
	for range 5 {
		g.m.Send(loud())
	}
	waitFor(t, "linked", g.linked("2000"))
	g.m.Send(loud())
	waitFor(t, "keyed with all the audio", func() bool {
		sent, keys, _ := a.counts()
		return sent == 6 && len(keys) > 0 && keys[len(keys)-1]
	})
	g.m.EndTx()
	waitFor(t, "unkeyed", func() bool { _, keys, _ := a.counts(); return !keys[len(keys)-1] })
	b.call(20)
	waitFor(t, "2001 is read", func() bool { return len(b.recv) == 0 && len(b.events) == 0 })
	if g.talker() != "" || g.drainRecv() != 0 {
		t.Fatal("2001 plays while 2000 is linked")
	}
	if g.calls() != 2 {
		t.Fatalf("%d calls placed, want 2", g.calls())
	}
	if d := g.m.Status().Detail; !strings.Contains(d, "hang 15 min") {
		t.Errorf("detail %q", d)
	}
	neverSent(t, b)

	// Disconnect: the same call is a monitor again, and unkeyed.
	if err := g.m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.up(t, "2000")
	if _, keys, hung := a.counts(); hung || keys[len(keys)-1] {
		t.Fatalf("after disconnect: hung up %v, keys %v", hung, keys)
	}
	if g.m.TxLinked() {
		t.Fatal("a keyup still goes somewhere after disconnect")
	}
	sent, _, _ := a.counts()
	g.m.Send(loud())
	g.m.EndTx()
	a.call(3)
	waitFor(t, "2000 is heard", func() bool { return g.drainRecv() > 0 })
	if now, _, _ := a.counts(); now != sent || g.calls() != 2 {
		t.Fatalf("sent %d more frames, %d calls", now-sent, g.calls())
	}
	g.mu2.Lock()
	defer g.mu2.Unlock()
	if len(g.tunes) != 1 || g.tunes[0] != "2000" {
		t.Errorf("retunes %q", g.tunes)
	}
}

// A transmission that started with nowhere to go is not connected in
// mid-sentence by a hang that starts meanwhile; the next one is.
func TestMonitorKeyupBeforeHang(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a := g.to(t, "2000", 1)
	g.m.Send(loud())
	a.call(20)
	waitFor(t, "the hang", func() bool { return g.hang() == 2000 })
	g.m.Send(loud())
	time.Sleep(20 * time.Millisecond)
	if g.m.Status().Target != nil || g.m.TxLinked() {
		t.Fatal("connected in mid-transmission")
	}
	neverSent(t, a)
	g.m.EndTx()
	g.m.Send(loud())
	waitFor(t, "linked", g.linked("2000"))
}

// Without the hang a keyup goes nowhere, whatever plays or played.
func TestMonitorListenOnly(t *testing.T) {
	g := newMonitors(t, map[string]string{KeyCallHang: "0", KeyMonitor: "2000"}, nil)
	g.start(t)
	g.up(t, "2000")
	a := g.to(t, "2000", 1)
	a.key(true)
	a.say(20)
	waitFor(t, "2000 talks", func() bool { return g.talker() == "2000" })
	g.m.Send(loud())
	a.key(false)
	waitFor(t, "remembered", func() bool { return g.m.LastHeard() != nil })
	g.m.Send(loud())
	g.m.EndTx()
	g.m.OfferHang(*g.m.LastHeard())
	g.m.Send(loud())
	g.m.EndTx()
	time.Sleep(20 * time.Millisecond)
	if st := g.m.Status(); st.Target != nil || g.m.TxLinked() || st.Hang != nil {
		t.Fatalf("a keyup connected: %+v", st)
	}
	if g.m.LastHeard() == nil {
		t.Error("the node is not named the second time")
	}
	neverSent(t, a)
}

// The offer after "not linked, last node" starts the hang once for each call,
// and the memory ends.
func TestMonitorOfferHang(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a := g.to(t, "2000", 1)
	a.call(20)
	waitFor(t, "the hang", func() bool { return g.hang() == 2000 })
	g.clk.add(time.Minute)
	last := g.m.LastHeard()
	if last == nil || last.ID != "2000" || g.m.TxLinked() {
		t.Fatalf("last heard %+v", last)
	}
	g.m.OfferHang(mode.Target{ID: "2001"})
	if g.hang() != 0 {
		t.Fatal("offered a node that was not the last")
	}
	g.m.OfferHang(*last)
	if g.hang() != 2000 || !g.m.TxLinked() {
		t.Fatal("the offer started no hang")
	}
	g.clk.add(time.Minute)
	if g.m.LastHeard() != nil {
		t.Fatal("offered twice for one call")
	}
	a.call(20)
	waitFor(t, "heard again", func() bool { return g.m.LastHeard() != nil })
	g.clk.add(mode.LastHeardFor)
	if g.m.LastHeard() != nil {
		t.Fatal("remembered for too long")
	}
}

// A link to a monitored node ends after the tune hold with no voice, and its
// call is a monitor again; one to another node stays.
func TestMonitorTuneHold(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a := g.to(t, "2000", 1)
	if err := g.m.Connect(context.Background(), mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked", g.linked("2000"))
	g.clk.add(14 * time.Minute)
	a.call(20) // a voice holds it
	waitFor(t, "heard", func() bool { return g.drainRecv() > 0 && len(a.recv) == 0 && len(a.events) == 0 })
	g.clk.add(14 * time.Minute)
	a.call(3) // a kerchunk does not
	time.Sleep(30 * time.Millisecond)
	if !g.linked("2000")() {
		t.Fatal("the tune ended early")
	}
	g.clk.add(time.Minute)
	waitFor(t, "tune ended", func() bool { return g.m.Status().Target == nil })
	g.up(t, "2000")
	if _, _, hung := a.counts(); hung {
		t.Fatal("the call was hung up")
	}
	waitFor(t, "the node was told", func() bool {
		g.mu2.Lock()
		defer g.mu2.Unlock()
		return len(g.tunes) == 1 && g.tunes[0] == ""
	})
	if err := g.m.Connect(context.Background(), mode.Target{ID: "2005"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked", g.linked("2005"))
	g.clk.add(24 * time.Hour)
	time.Sleep(30 * time.Millisecond)
	if !g.linked("2005")() {
		t.Fatal("a node that is not monitored was left")
	}
}

// Nobody hears the monitors while another node is linked or the mode is in
// the background: they hang up after a while and come back.
func TestMonitorGrace(t *testing.T) {
	for _, how := range []string{"linked", "background"} {
		t.Run(how, func(t *testing.T) {
			g := newMonitors(t, map[string]string{KeyMonitor: "2000"}, func(o *Options) { o.MonitorGrace = 30 * time.Millisecond })
			g.start(t)
			g.up(t, "2000")
			a := g.to(t, "2000", 1)
			if how == "linked" {
				_ = g.m.Connect(context.Background(), mode.Target{ID: "2005"})
			} else {
				g.m.SetMuted(true)
			}
			waitFor(t, "hung up", func() bool { _, _, hung := a.counts(); return hung })
			waitFor(t, "idle", func() bool { return g.monitorState("2000").State == mode.StateIdle })
			n := g.calls()
			time.Sleep(20 * time.Millisecond)
			if g.calls() != n {
				t.Fatal("called again while nobody hears it")
			}
			if how == "linked" {
				_ = g.m.Disconnect(context.Background())
			} else {
				g.m.SetMuted(false)
			}
			g.to(t, "2000", 2)
			g.up(t, "2000")
		})
	}
}

// Started in the background, it calls nobody.
func TestMonitorStartsInBackground(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.m.SetMuted(true)
	g.start(t)
	time.Sleep(30 * time.Millisecond)
	if g.calls() != 0 {
		t.Fatal("called while in the background")
	}
	g.m.SetMuted(false)
	g.up(t, "2000", "2001")
}

// A far node that ends the link is left alone; one that refuses, or a lost
// call, is tried again.
func TestMonitorFarEnd(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		settled time.Duration
		again   bool
	}{
		{"disconnected", iax2.ErrDisconnected, time.Nanosecond, false},
		{"hung up", iax2.ErrHungUp, time.Nanosecond, false},
		{"refused at once", iax2.ErrHungUp, time.Hour, true},
		{"timeout", iax2.ErrTimeout, time.Hour, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newMonitors(t, map[string]string{KeyMonitor: "2000"}, func(o *Options) {
				o.MonitorSettled, o.MonitorRefusedWait = tt.settled, 20*time.Millisecond
			})
			g.start(t)
			g.up(t, "2000")
			g.to(t, "2000", 1).end(tt.err)
			if tt.again {
				g.to(t, "2000", 2)
				g.up(t, "2000")
				return
			}
			waitFor(t, "ended", func() bool { return g.monitorState("2000").Error != "" })
			time.Sleep(40 * time.Millisecond)
			if g.calls() != 1 || g.monitorState("2000").State != mode.StateIdle {
				t.Fatalf("%d calls, %+v", g.calls(), g.monitorState("2000"))
			}
			// The operator's connect calls it again.
			_ = g.m.Connect(context.Background(), mode.Target{ID: "2000"})
			waitFor(t, "linked", g.linked("2000"))
			_ = g.m.Disconnect(context.Background())
			g.up(t, "2000")
			if g.calls() != 2 {
				t.Fatalf("%d calls", g.calls())
			}
		})
	}
}

// Audio of a keyup for one node never goes to another.
func TestMonitorKeyupLosesToConnect(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	a := g.to(t, "2000", 1)
	a.call(20)
	waitFor(t, "the hang", func() bool { return g.hang() == 2000 })
	g.m.opMu.Lock() // another operation is under way
	g.m.Send(loud())
	g.m.connectLocked(mode.Target{ID: "2005"})
	g.m.opMu.Unlock()
	waitFor(t, "linked", g.linked("2005"))
	time.Sleep(20 * time.Millisecond)
	if !g.linked("2005")() {
		t.Fatal("the keyup undid the connect")
	}
	neverSent(t, a)
	neverSent(t, g.to(t, "2005", 1))
}

// Status reports name the monitors as links that only receive, and incoming
// links are taken while monitoring.
func TestMonitorStatsAndAdmit(t *testing.T) {
	g := newMonitors(t, nil, nil)
	g.start(t)
	g.up(t, "2000", "2001")
	_ = g.m.Connect(context.Background(), mode.Target{ID: "2000"})
	waitFor(t, "linked", g.linked("2000"))
	want := []statpost.Link{{Node: "2000", Mode: statpost.ModeTransceive}, {Node: "2001", Mode: statpost.ModeMonitor}}
	waitFor(t, "links", func() bool { return fmt.Sprint(g.m.statLinks()) == fmt.Sprint(want) })
	if g.m.admit(iax2.Caller{}) == nil {
		t.Error("admitted while linked")
	}
	_ = g.m.Disconnect(context.Background())
	if err := g.m.admit(iax2.Caller{}); err != nil {
		t.Errorf("monitoring only: %v", err)
	}
	if err := g.m.Stop(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"2000", "2001"} {
		if _, _, hung := g.to(t, n, 1).counts(); !hung {
			t.Errorf("%s still up after Stop", n)
		}
	}
	if len(g.m.Status().Monitors) != 0 {
		t.Error("monitors shown while stopped")
	}
}
