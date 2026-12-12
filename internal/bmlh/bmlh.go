// Package bmlh follows BrandMeister's public last-heard feed (the one the
// brandmeister.network "Last Heard" page shows) and reports which of a set
// of talkgroups have a group call in progress right now.
//
// The feed is Socket.IO (Engine.IO 4) over a websocket at
// wss://api.brandmeister.network/lh/. After the Engine.IO open packet the
// client connects to the default namespace ("40") and joins rooms: one
// "dst_<TG>" per talkgroup followed (42["join","dst_91"]), as the
// brandmeister.network page does when its filter is "Destination ID
// equal"; the room "everything" would be the whole network, about 15 calls
// a second. The server then sends
// 42["mqtt",{"topic":"LH","payload":"<json>"}] for each call in a joined
// room. The payload's Event is "Session-Start", then
// "Session-Update" every 2 to 3 seconds while the call lasts, then
// "Session-Stop" (sent more than once). Topic "LH-Startup" replays recent
// finished calls on join and is ignored. The server pings ("2") every 25 s;
// the client answers "3".
//
// Read only: nothing here sends anything to BrandMeister but the joins.
package bmlh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// DefaultURL is BrandMeister's last-heard feed.
const DefaultURL = "wss://api.brandmeister.network/lh/?EIO=4&transport=websocket"

// Expire is how long a call stays active without a Session-Update or
// Session-Stop (a lost Stop must not keep the dot on for ever).
const Expire = 15 * time.Second

// event is the part of an LH payload the tracker reads.
type event struct {
	Event         string   `json:"Event"`
	SessionID     string   `json:"SessionID"`
	DestinationID int64    `json:"DestinationID"`
	CallTypes     []string `json:"CallTypes"`
}

// Followable reports whether calls to tg say anything about that talkgroup
// being busy: not TG 8 (regional) or 9 (local), which every repeater
// carries on its own, 4000 (disconnect) or 9990 (parrot, a private call).
func Followable(tg int64) bool {
	return tg > 0 && tg != 8 && tg != 9 && tg != 4000 && tg != 9990
}

// Tracker is the call state, without the network: feed it LH payloads.
// Not safe for concurrent use; Feed serializes it.
type Tracker struct {
	want     map[int64]bool
	sessions map[string]session // in-progress group calls to wanted TGs
}

type session struct {
	tg   int64
	seen time.Time
}

// NewTracker follows no talkgroup until SetWant.
func NewTracker() *Tracker {
	return &Tracker{want: map[int64]bool{}, sessions: map[string]session{}}
}

// SetWant sets the talkgroups to follow (those not Followable are left out)
// and forgets calls to others.
// It reports whether Active changed.
func (t *Tracker) SetWant(tgs []int64) bool {
	before := t.Active()
	t.want = make(map[int64]bool, len(tgs))
	for _, tg := range tgs {
		if Followable(tg) {
			t.want[tg] = true
		}
	}
	for id, s := range t.sessions {
		if !t.want[s.tg] {
			delete(t.sessions, id)
		}
	}
	return !slices.Equal(before, t.Active())
}

// Handle applies one LH payload at time now and reports whether Active
// changed.
func (t *Tracker) Handle(payload []byte, now time.Time) bool {
	var e event
	if json.Unmarshal(payload, &e) != nil || e.SessionID == "" {
		return false
	}
	if !t.want[e.DestinationID] || !slices.Contains(e.CallTypes, "Group") {
		return false
	}
	before := t.Active()
	switch e.Event {
	case "Session-Start", "Session-Update":
		t.sessions[e.SessionID] = session{tg: e.DestinationID, seen: now}
	case "Session-Stop":
		delete(t.sessions, e.SessionID)
	default:
		return false
	}
	return !slices.Equal(before, t.Active())
}

// Expire drops calls not heard of for Expire and reports whether Active
// changed.
func (t *Tracker) Expire(now time.Time) bool {
	before := t.Active()
	for id, s := range t.sessions {
		if now.Sub(s.seen) >= Expire {
			delete(t.sessions, id)
		}
	}
	return !slices.Equal(before, t.Active())
}

// Clear forgets every call (the feed was lost) and reports whether Active
// changed.
func (t *Tracker) Clear() bool {
	had := len(t.sessions) > 0
	clear(t.sessions)
	return had
}

// Want is the sorted list of talkgroups followed.
func (t *Tracker) Want() []int64 {
	out := make([]int64, 0, len(t.want))
	for tg := range t.want {
		out = append(out, tg)
	}
	slices.Sort(out)
	return out
}

// Active is the sorted list of followed talkgroups with a call in progress.
func (t *Tracker) Active() []int64 {
	out := []int64{}
	for _, s := range t.sessions {
		if !slices.Contains(out, s.tg) {
			out = append(out, s.tg)
		}
	}
	slices.Sort(out)
	return out
}

// State is what the feed knows: Followed, the talkgroups whose rooms the
// live connection has joined (empty while disconnected), and Active, those
// with a group call in progress. Both sorted, never nil.
type State struct {
	Followed []int64
	Active   []int64
}

func (s State) equal(o State) bool {
	return slices.Equal(s.Followed, o.Followed) && slices.Equal(s.Active, o.Active)
}

// Feed connects to the last-heard feed and keeps a Tracker up to date.
type Feed struct {
	URL       string
	UserAgent string
	// OnChange is called with the state each time it changes (on joining,
	// on each call starting or ending, and with empty lists when the feed
	// is lost). Calls are serialized and in order; it must not call back
	// into the Feed.
	OnChange func(State)
	// Logf, if set, logs connection problems.
	Logf func(format string, args ...any)

	mu     sync.Mutex
	t      *Tracker
	joined []int64       // rooms joined on the live connection
	rejoin chan struct{} // the followed talkgroups changed
}

// NewFeed follows no talkgroup until SetWant.
func NewFeed(userAgent string, onChange func(State)) *Feed {
	return &Feed{URL: DefaultURL, UserAgent: userAgent, OnChange: onChange,
		t: NewTracker(), rejoin: make(chan struct{}, 1)}
}

// SetWant sets the talkgroups to follow; safe to call at any time. When
// the set changes, Run reconnects to join the new rooms (the feed has no
// documented "leave"). With none, Run stays disconnected.
func (f *Feed) SetWant(tgs []int64) {
	var changed bool
	f.apply(func() {
		before := f.t.Want()
		f.t.SetWant(tgs)
		changed = !slices.Equal(before, f.t.Want())
	})
	if changed {
		select {
		case f.rejoin <- struct{}{}:
		default:
		}
	}
}

func (f *Feed) want() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t.Want()
}

var errRejoin = errors.New("talkgroups changed")

// state is the current State (f.mu held): a joined room counts only while
// still wanted (SetWant may have dropped it before the rejoin).
func (f *Feed) state() State {
	st := State{Followed: []int64{}, Active: f.t.Active()}
	for _, tg := range f.joined {
		if f.t.want[tg] {
			st.Followed = append(st.Followed, tg)
		}
	}
	return st
}

// apply runs fn under the lock and, if the State changed, reports it while
// still holding the lock so OnChange sees changes in order.
func (f *Feed) apply(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := f.state()
	fn()
	if after := f.state(); !after.equal(before) && f.OnChange != nil {
		f.OnChange(after)
	}
}

// Run connects and reconnects (backing off up to a minute) until ctx ends.
// On return the state has been cleared.
func (f *Feed) Run(ctx context.Context) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		tgs := f.want()
		if len(tgs) == 0 {
			select {
			case <-ctx.Done():
			case <-f.rejoin:
			}
			continue
		}
		select { // this connection joins tgs: an older change is covered
		case <-f.rejoin:
		default:
		}
		start := time.Now()
		err := f.session(ctx, tgs)
		if err == errRejoin {
			// Calls on kept talkgroups stay, and so do their rooms until
			// the new connection joins (no grey flash); SetWant dropped
			// the rest.
			continue
		}
		f.apply(func() { f.t.Clear(); f.joined = nil })
		if ctx.Err() != nil {
			return
		}
		if f.Logf != nil {
			f.Logf("brandmeister last heard: %v", err)
		}
		if time.Since(start) > time.Minute {
			backoff = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

// session runs one websocket connection until it fails or ctx ends.
func (f *Feed) session(ctx context.Context, tgs []int64) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	dctx, dcancel := context.WithTimeout(ctx, 20*time.Second)
	h := http.Header{}
	if f.UserAgent != "" {
		h.Set("User-Agent", f.UserAgent)
	}
	c, _, err := websocket.Dial(dctx, f.URL, &websocket.DialOptions{HTTPHeader: h})
	dcancel()
	if err != nil {
		return err
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	// Expire calls whose Stop got lost, even while the feed is quiet, and
	// end this connection when the talkgroups change.
	go func() {
		tk := time.NewTicker(2 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-f.rejoin:
				cancel(errRejoin)
				return
			case now := <-tk.C:
				f.apply(func() { f.t.Expire(now) })
			}
		}
	}()

	send := func(s string) error {
		wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
		defer wcancel()
		return c.Write(wctx, websocket.MessageText, []byte(s))
	}
	for {
		// The server pings every 25 s and sends calls far more often:
		// a minute of silence means the connection is dead.
		rctx, rcancel := context.WithTimeout(ctx, time.Minute)
		_, b, err := c.Read(rctx)
		rcancel()
		if err != nil {
			if context.Cause(ctx) == errRejoin {
				return errRejoin
			}
			return err
		}
		s := string(b)
		switch {
		case s == "2": // Engine.IO ping
			err = send("3")
		case strings.HasPrefix(s, "0"): // Engine.IO open
			err = send("40")
		case strings.HasPrefix(s, "40"): // namespace connected
			for _, tg := range tgs {
				if err = send(`42["join","dst_` + strconv.FormatInt(tg, 10) + `"]`); err != nil {
					break
				}
			}
			if err == nil {
				f.apply(func() { f.joined = slices.Clone(tgs) })
			}
		case strings.HasPrefix(s, "41"), s == "1": // disconnect / close
			return errors.New("closed by server")
		case strings.HasPrefix(s, "42"):
			f.message(b[2:])
		}
		if err != nil {
			return err
		}
	}
}

// message handles a Socket.IO event array: ["mqtt",{"topic","payload"}].
func (f *Feed) message(b []byte) {
	var arr []json.RawMessage
	if json.Unmarshal(b, &arr) != nil || len(arr) < 2 || string(arr[0]) != `"mqtt"` {
		return
	}
	var m struct {
		Topic   string `json:"topic"`
		Payload string `json:"payload"`
	}
	if json.Unmarshal(arr[1], &m) != nil || m.Topic != "LH" {
		return
	}
	f.apply(func() { f.t.Handle([]byte(m.Payload), time.Now()) })
}
