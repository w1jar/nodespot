package node

import (
	"slices"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

// notLinkedRig is an analog node on AllStar with nothing linked and the
// announcement on; its log has what was said.
func notLinkedRig(t *testing.T, set func(*Config)) (*rig, *tokenLog) {
	t.Helper()
	cfg := quietConfig()
	cfg.DialPlan = mode.DialPlan{}
	cfg.Station.Active = &Selection{Mode: mode.AllStar}
	if set != nil {
		set(cfg)
	}
	g := newRig(t, cfg)
	l := &tokenLog{}
	l.hook(g.e)
	g.fake(mode.AllStar).SetTxLinked(false)
	g.run(100 * time.Millisecond)
	return g, l
}

// over transmits speech for d, then unkeys.
func (g *rig) over(d time.Duration) {
	g.key()
	g.voice(int(d / (20 * time.Millisecond)))
	g.unkey()
}

// waitCount waits until n announcements were made (each comes from its own
// goroutine) and checks that no other follows.
func (l *tokenLog) waitCount(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 600 && len(l.all()) < n; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if got := l.all(); len(got) != n {
		t.Fatalf("said %d times, want %d: %v", len(got), n, got)
	}
}

func TestNotLinkedSaidOnce(t *testing.T) {
	g, l := notLinkedRig(t, nil)
	evs, stop := g.e.Subscribe()
	defer stop()
	g.key()
	g.voice(100)
	if st := g.e.Status().Radio; !st.RxActive || !st.RxNotLinked {
		t.Fatalf("keyed: %+v", st)
	}
	if len(l.all()) != 0 || len(g.r.Played()) != 0 {
		t.Fatal("said while the station was still transmitting")
	}
	g.unkey()
	if st := g.e.Status().Radio; st.RxActive || st.RxNotLinked {
		t.Fatalf("unkeyed: %+v", st)
	}
	l.waitFor(t, prompts.WordNotLinked)
	// The clip is queued a moment after it is logged: step until it played.
	for i := 0; i < 50 && len(g.r.Played()) == 0; i++ {
		g.run(100 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	g.run(5 * time.Second)
	if len(g.r.Played()) == 0 || g.e.Status().Radio.PTT {
		t.Errorf("played %d frames, PTT %v", len(g.r.Played()), g.e.Status().Radio.PTT)
	}
	l.waitCount(t, 1)
	// "Not linked" comes before "receiving" and leaves after it, so a tile
	// never says that the audio goes somewhere.
	var got []string
	for len(evs) > 0 {
		if ev := <-evs; ev.On != nil && (ev.Kind == EventRx || ev.Kind == EventNotLinked) {
			s := string(ev.Kind) + " off"
			if *ev.On {
				s = string(ev.Kind) + " on"
			}
			got = append(got, s)
		}
	}
	want := []string{"notlinked on", "rx on", "rx off", "notlinked off"}
	if len(got) != len(want) {
		t.Fatalf("events %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events %v, want %v", got, want)
		}
	}
}

func TestNotLinkedStaysQuiet(t *testing.T) {
	const long = 2 * time.Second
	t.Run("linked", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		g.fake(mode.AllStar).SetTxLinked(true)
		g.key()
		g.voice(100)
		if g.e.Status().Radio.RxNotLinked {
			t.Error("rxNotLinked while linked")
		}
		g.unkey()
		l.none(t)
	})
	t.Run("linked for part of it", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		f := g.fake(mode.AllStar)
		f.SetTxLinked(true)
		g.key()
		g.voice(50)
		f.SetTxLinked(false)
		g.voice(50)
		if !g.e.Status().Radio.RxNotLinked {
			t.Error("the tile does not follow a link lost while talking")
		}
		g.unkey()
		l.none(t)
	})
	t.Run("short", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		g.over(500 * time.Millisecond)
		l.none(t)
	})
	t.Run("no sound", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		g.key()
		g.silence(100)
		g.unkey()
		l.none(t)
	})
	t.Run("announcements off", func(t *testing.T) {
		g, l := notLinkedRig(t, func(c *Config) { c.DialPlan.Announce = off() })
		g.over(long)
		l.none(t)
	})
	t.Run("DTMF command", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		g.key()
		g.voice(60)
		g.dial("*4#") // no such command: nothing else is said either
		g.unkey()
		time.Sleep(150 * time.Millisecond)
		for _, s := range l.all() {
			if s[0] == prompts.WordNotLinked {
				t.Error("said after a command")
			}
		}
	})
	t.Run("no mode", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		g.sel("", nil)
		g.over(long)
		if g.e.Status().Radio.RxNotLinked {
			t.Error("rxNotLinked with no mode")
		}
		l.none(t)
	})
}

// A transmission cut by the receive timeout is answered once, when the
// station unkeys and not while it still transmits.
func TestNotLinkedAfterReceiveTimeout(t *testing.T) {
	g, l := notLinkedRig(t, func(c *Config) { c.Station.Advanced.TxTimeoutS = 30 })
	g.key()
	g.voice(int(35 * time.Second / (20 * time.Millisecond)))
	if !g.e.Status().Radio.RxLocked {
		t.Fatal("no receive timeout")
	}
	l.none(t)
	g.unkey()
	l.waitCount(t, 1)
}

// Two nodes on one frequency hear each other's announcement: after
// notLinkedMax in a row the node stops answering, until the frequency was
// quiet for notLinkedQuiet or something was linked.
func TestNotLinkedDoesNotLoop(t *testing.T) {
	g, l := notLinkedRig(t, nil)
	next := func(want int) {
		t.Helper()
		g.over(2 * time.Second)
		l.waitCount(t, want)
		g.run(5 * time.Second)
	}
	for i := 1; i <= 8; i++ {
		next(min(i, notLinkedMax))
	}
	g.run(notLinkedQuiet)
	n := notLinkedMax
	for i := 1; i <= 5; i++ {
		next(n + min(i, notLinkedMax))
	}
	n += notLinkedMax
	f := g.fake(mode.AllStar)
	f.SetTxLinked(true)
	next(n)
	f.SetTxLinked(false)
	next(n + 1)
}

// With a node or talkgroup heard lately the clip names it, and its call hang
// is offered once the whole clip has been sent, not when it is cut.
func TestNotLinkedLastHeard(t *testing.T) {
	t.Run("said and offered", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		f := g.fake(mode.AllStar)
		f.SetLastHeard(&mode.Target{ID: "2001"})
		g.over(2 * time.Second)
		l.waitFor(t, prompts.WordNotLinkedLast, prompts.WordNode, "2", "0", "0", "1")
		for i := 0; i < 50 && len(g.r.Played()) == 0; i++ {
			g.run(100 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
		if len(f.Offers()) != 0 {
			t.Fatal("offered before the clip ended")
		}
		g.run(8 * time.Second)
		for i := 0; i < 600 && len(f.Offers()) == 0; i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if o := f.Offers(); len(o) != 1 || o[0].ID != "2001" {
			t.Fatalf("offers %+v", o)
		}
	})
	t.Run("cut", func(t *testing.T) {
		g, l := notLinkedRig(t, nil)
		f := g.fake(mode.AllStar)
		f.SetLastHeard(&mode.Target{ID: "2001"})
		g.over(2 * time.Second)
		l.waitFor(t, prompts.WordNotLinkedLast, prompts.WordNode, "2", "0", "0", "1")
		for i := 0; i < 50 && len(g.r.Played()) == 0; i++ {
			g.run(100 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
		f.Key("N1CALL", frame(1000), frame(1000)) // a call from the network
		g.run(time.Second)
		f.Unkey()
		g.run(8 * time.Second)
		time.Sleep(50 * time.Millisecond)
		if o := f.Offers(); len(o) != 0 {
			t.Fatalf("offered after a cut clip: %+v", o)
		}
	})
}

func TestLastHeardWords(t *testing.T) {
	for _, tt := range []struct {
		name, id string
		want     []string
	}{
		{mode.AllStar, "2001", []string{prompts.WordNotLinkedLast, prompts.WordNode, "2", "0", "0", "1"}},
		{mode.BM, "91", []string{prompts.WordNotLinkedLast, prompts.WordTalkgroup, "9", "1"}},
	} {
		if got := lastHeardWords(tt.name, &mode.Target{ID: tt.id}); !slices.Equal(got, tt.want) {
			t.Errorf("%s %s: %v", tt.name, tt.id, got)
		}
	}
}
