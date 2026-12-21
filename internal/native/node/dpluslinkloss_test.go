package node

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	dstarnet "github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Review of dda88a1e, finding 1: the browser's push-to-talk said "tx" with
// no link to write to. Keyed on a refused, busy or unanswered login it
// went on, the AMBE chip coding every frame for nothing; a link dropped by
// the reflector or the watchdog left it on too, even after a relink. Now
// it is refused at the key-up ("mode") before anything is coded, and a
// link lost under it ends it ("mode") even when the link comes back. A
// receive-only link still says "readonly". All on loopback: REF050 is a
// name only.

// webTransmitting reports whether o's push-to-talk is on.
func webTransmitting(e *Engine, o *WebOwner) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.web.owner == o
}

// refFrames counts the DPlus voice frames (not headers, not ends) that
// reached r.
func refFrames(r *webREF) int {
	n := 0
	for _, p := range r.sent() {
		if v, ok := dstar.ParseDPlus(p); ok && !v.HasHeader && !v.Last {
			n++
		}
	}
	return n
}

// push gives the browser's push-to-talk k frames of speech, one per step.
func push(g *rig, o *WebOwner, k int) {
	f := dstarSpeech()
	for i := 0; i < k; i++ {
		g.e.WebFrame(o, 0, f)
		g.step(1)
	}
}

// lastState is the last state o was told, or "" with none.
func lastState(o *WebOwner) WebState {
	var st WebState
	for {
		select {
		case s := <-o.C:
			st = s
		default:
			return st
		}
	}
}

func TestDPlusWebTxRefusedNotLinked(t *testing.T) {
	for _, tc := range []struct {
		answer string
		state  mode.State
	}{
		{"FAIL", mode.StateError},
		{"BUSY", mode.StateError},
		{"", mode.StateConnecting}, // no answer: the login is pending
	} {
		name := tc.answer
		if name == "" {
			name = "pending"
		}
		t.Run(name, func(t *testing.T) {
			g, r, chip := dplusRigTuned(t, tc.answer, true, nil)
			waitFor(t, func() bool { return r.loggedIn() && g.e.dstarState() == tc.state })
			o := NewWebOwner()
			wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyMode)
			push(g, o, 60)
			g.e.WebUnkey(o)
			time.Sleep(200 * time.Millisecond)
			if n := chip.Encodes.Load(); n != 0 {
				t.Fatalf("%d frames coded", n)
			}
			if v := r.sent(); len(v) != 0 {
				t.Fatalf("%d voice packets reached the reflector", len(v))
			}
		})
	}
}

// startTalking keys the browser up on a read/write link and waits for its
// frames to reach the reflector.
func startTalking(t *testing.T, g *rig, r *webREF) *WebOwner {
	t.Helper()
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	push(g, o, 20)
	waitFor(t, func() bool { return refFrames(r) > 0 })
	return o
}

// afterLoss checks that the push-to-talk ended "mode" once the link was
// lost: more audio from the browser is not coded and sends nothing.
func afterLoss(t *testing.T, g *rig, r *webREF, chip interface{ Load() int64 }, o *WebOwner) {
	t.Helper()
	time.Sleep(100 * time.Millisecond) // frames queued before the loss
	coded, sent := chip.Load(), len(r.sent())
	push(g, o, 60)
	time.Sleep(300 * time.Millisecond)
	if webTransmitting(g.e, o) {
		t.Fatal("the push-to-talk is still on")
	}
	if st := lastState(o); st.PTT != WebEnded || st.Why != WebWhyMode {
		t.Fatalf("told %+v, want ended/mode", st)
	}
	if n := chip.Load() - coded; n != 0 {
		t.Fatalf("%d more frames coded after the link was lost", n)
	}
	if n := len(r.sent()) - sent; n != 0 {
		t.Fatalf("%d more voice packets after the link was lost", n)
	}
}

func TestDPlusWebTxEndsOnKick(t *testing.T) {
	g, r, chip := dplusRig(t, "OKRW", true)
	o := startTalking(t, g, r)
	r.send(dstar.DPlusUnlink())
	waitFor(t, func() bool { return g.e.dstarState() == mode.StateError })
	afterLoss(t, g, r, &chip.Encodes, o)
	wantWeb(t, g.e.WebKey(NewWebOwner(), 0), WebDenied, WebWhyMode)
}

// The watchdog drops the link and the login is answered OKRO: the old
// push-to-talk ends, and a new press is refused "readonly".
func TestDPlusWebTxEndsOnWatchdog(t *testing.T) {
	g, r, chip := dplusRigTuned(t, "OKRW", true, map[string]string{dstarnet.OptTimeoutMS: "400"})
	alive := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		// the reflector's keepalives, until it goes quiet
		defer close(stopped)
		tk := time.NewTicker(50 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-alive:
				return
			case <-tk.C:
				if r.loggedIn() {
					r.send(dstar.DPlusPoll())
				}
			}
		}
	}()
	waitFor(t, func() bool { return r.loggedIn() && g.e.dstarState() == mode.StateConnected })
	o := startTalking(t, g, r)
	r.setAnswer("OKRO")
	close(alive)
	<-stopped
	waitFor(t, func() bool { return r.loginCount() >= 2 && g.e.dstarState() == mode.StateConnected })
	afterLoss(t, g, r, &chip.Encodes, o)
	wantWeb(t, g.e.WebKey(NewWebOwner(), 0), WebDenied, WebWhyRO)
}
