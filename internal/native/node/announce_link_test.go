package node

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

func words(s string) []string { return strings.Fields(s) }

func TestLinkWords(t *testing.T) {
	cases := []struct {
		mode string
		t    *mode.Target
		want []string
	}{
		{mode.BM, &mode.Target{ID: "91"}, words("linked_to talkgroup 9 1")},
		{mode.TGIF, &mode.Target{ID: "9"}, words("linked_to talkgroup 9")},
		{mode.DMR, &mode.Target{ID: "262"}, words("linked_to talkgroup 2 6 2")},
		{mode.P25, &mode.Target{ID: "10100"}, words("linked_to talkgroup 1 0 1 0 0")},
		{mode.YSF, &mode.Target{ID: "12345", Name: "Example"}, words("linked_to reflector 1 2 3 4 5")},
		{mode.YSF, &mode.Target{ID: "12345#22"}, words("linked_to reflector 1 2 3 4 5")},
		{mode.NXDN, &mode.Target{ID: "20"}, words("linked_to reflector 2 0")},
		{mode.AllStar, &mode.Target{ID: "1997"}, words("linked_to node 1 9 9 7")},
		{mode.EchoLink, &mode.Target{ID: "123456"}, words("linked_to node 1 2 3 4 5 6")},
		{mode.M17, &mode.Target{ID: "M17-XXX B"}, words("linked_to reflector m17 x x x module b")},
		{mode.M17, &mode.Target{ID: "M17-123 C"}, words("linked_to reflector m17 1 2 3 module c")},
		{mode.M17, &mode.Target{ID: "m17-abc"}, words("linked_to reflector m17 a b c")},
		{mode.M17, &mode.Target{ID: "M17-X_Y B"}, words("linked_to reflector m17 x y module b")},
		// Nothing to say.
		{mode.YSF, &mode.Target{ID: "FCS00123"}, nil},
		{mode.BM, &mode.Target{ID: "91", Private: true}, nil},
		{mode.BM, &mode.Target{ID: ""}, nil},
		{mode.AllStar, &mode.Target{ID: "W1AW"}, nil},
		{mode.AllStar, &mode.Target{ID: "1997", Incoming: true}, nil},
		{mode.M17, &mode.Target{ID: "M17-"}, nil},
		{mode.EchoTest, &mode.Target{ID: "91"}, nil},
		{mode.BM, nil, nil},
	}
	for _, c := range cases {
		if got := LinkWords(c.mode, c.t); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %+v: %v, want %v", c.mode, c.t, got, c.want)
		}
	}
	if got := UnlinkWords(); !reflect.DeepEqual(got, []string{"unlinked"}) {
		t.Errorf("unlink: %v", got)
	}
	// Every word the phrases use has a clip.
	for _, c := range cases {
		for _, w := range LinkWords(c.mode, c.t) {
			if len(prompts.Word(w)) == 0 {
				t.Errorf("no clip for %q", w)
			}
		}
	}
}

// tokenLog records the words of the announcements.
type tokenLog struct {
	mu  sync.Mutex
	got [][]string
}

func (l *tokenLog) hook(e *Engine) {
	e.annTokens = func(tok []string) {
		l.mu.Lock()
		l.got = append(l.got, append([]string(nil), tok...))
		l.mu.Unlock()
	}
}

func (l *tokenLog) all() [][]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]string(nil), l.got...)
}

func (l *tokenLog) waitFor(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, g := range l.all() {
			if reflect.DeepEqual(g, want) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("not announced: %v; got %v", want, l.all())
}

func (l *tokenLog) none(t *testing.T) {
	t.Helper()
	time.Sleep(150 * time.Millisecond)
	if g := l.all(); len(g) != 0 {
		t.Errorf("announced %v", g)
	}
}

// A dial on an analog radio is answered by what it linked to, when Announce
// is on; with it off nothing is said. The clip really goes out.
func TestDTMFDialAnnouncesLink(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	var l tokenLog
	l.hook(g.e)
	g.dialOn("*1997#")
	if !g.connectedTo(mode.AllStar, "1997") {
		t.Fatal("not linked")
	}
	l.waitFor(t, "linked_to", "node", "1", "9", "9", "7")
	for i := 0; i < 50 && len(g.r.Played()) == 0; i++ {
		g.run(time.Second)
		time.Sleep(10 * time.Millisecond)
	}
	if len(g.r.Played()) == 0 {
		t.Error("the link was not spoken")
	}
	if n := len(l.all()); n != 1 {
		t.Errorf("announced %d times", n)
	}
	// And the unlink, once the clip is over.
	g.waitClipDone(0)
	g.dialOn("*4000#")
	l.waitFor(t, "unlinked")
}

func TestDTMFDialAnnounceOff(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	var l tokenLog
	l.hook(g.e)
	g.dialOn("*1997#")
	if !g.connectedTo(mode.AllStar, "1997") {
		t.Fatal("not linked")
	}
	g.dialOn("*4000#")
	l.none(t)
	g.run(time.Second)
	if len(g.r.Played()) != 0 {
		t.Error("something was spoken with Announce off")
	}
}

// A mode's code says the mode's name and where it links, as one clip.
func TestDTMFModeSwitchSaysLink(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	var l tokenLog
	l.hook(g.e)
	if err := g.e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	before := len(g.r.Played())
	g.dialOn("*9001#") // BM, no remembered target
	if !g.waitActive(mode.BM) {
		t.Fatal("no switch")
	}
	l.waitFor(t, "mode:bm")
	g.waitClipDone(before) // the radio is keyed while it speaks; dial after
	g.dialOn("*9004#")     // back to YSF: it reconnects to 12345
	if !g.waitActive(mode.YSF) {
		t.Fatal("no switch")
	}
	l.waitFor(t, "mode:ysf", "linked_to", "reflector", "1", "2", "3", "4", "5")
}

// A link announced after the web app's Connect: never.
func TestWebConnectNotAnnounced(t *testing.T) {
	e := dtmfRig(t, mode.DialPlan{}).e // an analog radio
	var l tokenLog
	l.hook(e)
	ctx := context.Background()
	if err := e.Select(ctx, mode.AllStar, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Connect(ctx, mode.Target{ID: "1997"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.DisconnectSlotNote(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.Select(ctx, mode.AllStar, &mode.Target{ID: "1998"}); err != nil {
		t.Fatal(err)
	}
	l.none(t)
}

// A schedule's link and unlink are announced.
func TestScheduleAnnouncesLink(t *testing.T) {
	e := dtmfRig(t, mode.DialPlan{}).e // an analog radio
	var l tokenLog
	l.hook(e)
	ctx := context.Background()
	if err := e.SelectAnnounced(ctx, mode.AllStar, &mode.Target{ID: "1997"}); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "linked_to", "node", "1", "9", "9", "7") // AllStar is already active
	if err := e.SelectAnnounced(ctx, mode.AllStar, &mode.Target{ID: "1998"}); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "linked_to", "node", "1", "9", "9", "8")
	if _, err := e.DisconnectAnnounced(ctx, 0); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "unlinked")
	if n := len(l.all()); n != 3 {
		t.Errorf("announced %d times: %v", n, l.all())
	}
}

// A link that comes up later is announced when it does; one that fails is
// the mode's name only.
func TestAnnounceWaitsForTheLink(t *testing.T) {
	old := linkWait
	linkWait = 2 * time.Second
	t.Cleanup(func() { linkWait = old })
	e := dtmfRig(t, mode.DialPlan{}).e // an analog radio
	var l tokenLog
	l.hook(e)
	if err := e.Select(context.Background(), mode.AllStar, nil); err != nil {
		t.Fatal(err)
	}
	in := e.activeInstance()
	f := in.m.(*modetest.Fake)
	tgt := mode.Target{ID: "1997"}
	f.SetTarget(&tgt)
	f.SetState(mode.StateConnecting, "linking", "")
	e.announceLinked(in, true, nil)
	time.Sleep(250 * time.Millisecond)
	if g := l.all(); len(g) != 0 {
		t.Fatalf("announced before the link: %v", g)
	}
	f.SetState(mode.StateConnected, "1997", "")
	l.waitFor(t, "mode:allstar", "linked_to", "node", "1", "9", "9", "7")

	f.SetState(mode.StateConnecting, "linking", "")
	e.announceLinked(in, true, nil)
	time.Sleep(150 * time.Millisecond)
	f.SetState(mode.StateError, "", "no answer")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(l.all()) < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	if g := l.all(); len(g) != 2 || !reflect.DeepEqual(g[1], []string{"mode:allstar"}) {
		t.Errorf("failed link: %v", g)
	}

	// Never up: the name alone after the wait.
	linkWait = 300 * time.Millisecond
	f.SetState(mode.StateConnecting, "linking", "")
	e.announceLinked(in, true, nil)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(l.all()) < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	if g := l.all(); len(g) != 3 || !reflect.DeepEqual(g[2], []string{"mode:allstar"}) {
		t.Errorf("timeout: %v", g)
	}
}

// On an MMDVM hat no link is ever announced: not after a dial-prefix group
// call or the unlink talkgroup, with Announce on or off.
func TestHatDialSilent(t *testing.T) {
	for _, on := range []bool{true, false} {
		e, rfl, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, func(cfg *Config) {
			if on {
				cfg.DialPlan.Announce = nil
			}
		})
		var l tokenLog
		l.hook(e)
		if err := e.Select(context.Background(), mode.AllStar, nil); err != nil {
			t.Fatal(err)
		}
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: 1997, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		if err := rfl.at(2).SendHeader(network.CallHeader{TG: mode.DefaultUnlinkTG, Private: true, Slot: 2}); err != mode.ErrCallConsumed {
			t.Fatalf("unlink: %v", err)
		}
		l.none(t)
	}
}

// On a hat a radio's mode switch says the mode's name only, as in v1.1.1, and
// a schedule's switch says the name only and its disconnect nothing.
func TestHatAnnouncesModeNameOnly(t *testing.T) {
	e, rfl := announceEngine(t, nil)
	var l tokenLog
	l.hook(e)
	var c counter
	c.hook(e)
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(c.names()) == 1 })
	l.waitFor(t, "mode:ysf")
	ctx := context.Background()
	if err := e.SelectAnnounced(ctx, mode.AllStar, &mode.Target{ID: "1997"}); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "mode:allstar")
	if _, err := e.DisconnectAnnounced(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectAnnounced(ctx, mode.AllStar, &mode.Target{ID: "1998"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if n := len(l.all()); n != 2 {
		t.Errorf("announced %d times: %v", n, l.all())
	}
}

// waitClipDone waits for the node to play more than before frames, then for
// the clip to end and PTT to drop, so the next dial is not sent over the
// node's own audio.
func (g *rig) waitClipDone(before int) {
	for i := 0; i < 100 && len(g.r.Played()) <= before; i++ {
		g.run(50 * time.Millisecond)
	}
	for i := 0; i < 100 && g.r.PTT(); i++ {
		g.run(200 * time.Millisecond)
	}
}
