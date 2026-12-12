package api

import (
	"context"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmlh"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// fakeBMFeed is a bmFeed with no network: Run blocks until its context ends.
type fakeBMFeed struct {
	mu       sync.Mutex
	want     []int64
	running  bool
	started  int
	onChange func(bmlh.State)
}

func (f *fakeBMFeed) SetWant(tgs []int64) {
	f.mu.Lock()
	f.want = append([]int64(nil), tgs...)
	f.mu.Unlock()
}

func (f *fakeBMFeed) Run(ctx context.Context) {
	f.mu.Lock()
	f.running = true
	f.started++
	f.mu.Unlock()
	<-ctx.Done()
	f.mu.Lock()
	f.running = false
	f.mu.Unlock()
	f.onChange(bmlh.State{}) // like the real feed: clear on the way out
}

func (f *fakeBMFeed) state() (running bool, want []int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running, append([]int64(nil), f.want...)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func lastFrame(c *client) string {
	last := ""
	for {
		select {
		case m := <-c.ch:
			last = string(m.all)
		default:
			return last
		}
	}
}

func TestBMFeedFollowsModeAndFavorites(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(Deps{Store: db, Logger: log.New(io.Discard, "", 0)})
	var fe *fakeBMFeed
	s.bm.newFeed = func(on func(bmlh.State)) bmFeed {
		fe = &fakeBMFeed{onChange: on}
		return fe
	}
	t.Cleanup(s.Shutdown)
	setMode := func(active string, running bool, bg ...string) {
		var background []node.BackgroundStatus
		for _, m := range bg {
			background = append(background, node.BackgroundStatus{Mode: m})
		}
		s.nw.mu.Lock()
		s.nw.st = node.Status{Active: active, Background: background}
		s.nw.running = running
		s.nw.mu.Unlock()
		s.broadcastNodeStatus()
	}
	running := func() bool {
		if fe == nil {
			return false
		}
		r, _ := fe.state()
		return r
	}

	// BrandMeister active but no favorite: no feed.
	setMode(mode.BM, true)
	if fe != nil {
		t.Fatal("feed started with no favorites")
	}
	// A favorite that can not be followed does not start it either.
	if _, err := db.AddFavorite("bm", "9", "Local", ""); err != nil {
		t.Fatal(err)
	}
	s.broadcastFavorites()
	if fe != nil {
		t.Fatal("feed started for TG 9")
	}
	if _, err := db.AddFavorite("bm", "91", "Worldwide", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddFavorite("allstar", "1999", "Hub", ""); err != nil {
		t.Fatal(err)
	}
	c := s.hub.add()
	defer s.hub.remove(c)
	s.broadcastFavorites()
	waitFor(t, "feed running", running)
	if _, w := fe.state(); len(w) != 1 || w[0] != 91 {
		t.Fatalf("want %v", w)
	}

	// The feed joins its rooms, then reports a call: each is broadcast; a
	// new client gets the state on connect.
	fe.onChange(bmlh.State{Followed: []int64{91}})
	if got := lastFrame(c); !strings.Contains(got, "event: bmactive") || !strings.Contains(got, `{"followed":[91],"tgs":[]}`) {
		t.Fatalf("broadcast followed: %q", got)
	}
	fe.onChange(bmlh.State{Followed: []int64{91}, Active: []int64{91}})
	if got := lastFrame(c); !strings.Contains(got, `{"followed":[91],"tgs":[91]}`) {
		t.Fatalf("broadcast: %q", got)
	}
	if got := string(s.bmActiveFrame()); !strings.Contains(got, `{"followed":[91],"tgs":[91]}`) {
		t.Fatalf("initial frame: %q", got)
	}

	// Another mode: the feed stops and the list is cleared and broadcast.
	first := fe
	setMode(mode.AllStar, true)
	waitFor(t, "feed stopped", func() bool { r, _ := first.state(); return !r })
	if got := lastFrame(c); !strings.Contains(got, `{"followed":[],"tgs":[]}`) {
		t.Fatalf("after stop: %q", got)
	}
	if got := string(s.bmActiveFrame()); !strings.Contains(got, `{"followed":[],"tgs":[]}`) {
		t.Fatalf("initial frame when stopped: %q", got)
	}

	// BrandMeister in the background of another active mode: the feed runs;
	// with the background emptied it stops again.
	setMode(mode.AllStar, true, mode.BM)
	waitFor(t, "feed running in background", func() bool { return fe != first && running() })
	bg := fe
	setMode(mode.AllStar, true)
	waitFor(t, "feed stopped without background", func() bool { r, _ := bg.state(); return !r })

	// Back to BrandMeister: a new feed; node down: stopped again.
	setMode(mode.BM, true)
	waitFor(t, "feed restarted", func() bool { return fe != bg && running() })
	second := fe
	setMode(mode.BM, false)
	waitFor(t, "stopped with node down", func() bool { r, _ := second.state(); return !r })

	// Back up; deleting the last bm favorites stops it.
	setMode(mode.BM, true)
	waitFor(t, "feed restarted again", func() bool { return fe != second && running() })
	third := fe
	favs, _ := db.ListFavorites("bm")
	for _, f := range favs {
		_ = db.DeleteFavorite(f.ID)
	}
	s.broadcastFavorites()
	waitFor(t, "stopped without favorites", func() bool { r, _ := third.state(); return !r })

	// Shutdown stops a running feed and keeps it stopped.
	if _, err := db.AddFavorite("bm", "91", "", ""); err != nil {
		t.Fatal(err)
	}
	s.broadcastFavorites()
	waitFor(t, "feed again", func() bool { return fe != third && running() })
	fourth := fe
	s.Shutdown()
	waitFor(t, "stopped at shutdown", func() bool { r, _ := fourth.state(); return !r })
	s.broadcastFavorites()
	if fe != fourth {
		t.Fatal("feed started after shutdown")
	}
}
