package node

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

// The TGIF statics are optional: with a TGIF API token among the TGIF mode's
// settings (dv.KeyTGIFToken, a secret the web app never sees) the node reads
// the hotspot's static talkgroups from the TGIF Static Talkgroups API and
// the Talkgroups list shows them locked; its lock buttons add and remove
// them through the same API. Without a token nothing here runs.
//
// TGIF is asked as little as it can be, and never on a timer:
//   - one GET right after each TGIF login (tgifKeepStep), and one when a
//     token is saved while the mode is logged in;
//   - one GET when the operator asks for a refresh (TGIFCard with refresh,
//     at most one per tgifRefreshMin);
//   - a write only on the operator's lock or unlock, whose answer carries the
//     new list, so no GET follows it;
//   - a failed GET (rate limit, outage, no network) is tried again after a
//     growing wait with jitter (tgifBackoff); any other refusal is shown and
//     waits for the operator.
// The device is never taken from a request: it is the ID the TGIF login
// sends (dv.TGIFDeviceID). The calls work only while the hotspot is logged
// in to TGIF, so the card says so and the lock buttons stay off until then.
// The 4000 group-call unlink of the TGIF mode is unrelated: the API does not
// touch dynamic talkgroups.

// Actions of TGIFAction.
const (
	TGIFAddStatic    = "add_static"
	TGIFRemoveStatic = "remove_static"
)

// Pacing of the TGIF calls.
const (
	// tgifRefreshMin is the shortest time between two reads asked for by the
	// operator.
	tgifRefreshMin = 30 * time.Second
	// tgifBackoffBase and tgifBackoffMax bound the wait after a failed read.
	tgifBackoffBase = 30 * time.Second
	tgifBackoffMax  = 15 * time.Minute
	tgifKeepTick    = 3 * time.Second
)

// TGIFState is the TGIF statics card: what TGIF said of the hotspot's static
// talkgroups the last time it was asked, and whether the hotspot can be
// changed now (never the token).
type TGIFState struct {
	// DeviceID is the hotspot's ID on TGIF (0 when it cannot be known).
	DeviceID uint32 `json:"deviceId,omitempty"`
	// Duplex is true when the hat's two slots go to TGIF.
	Duplex bool `json:"duplex"`
	// TokenSet tells whether an API token is saved. Without one the card is empty and
	// the Talkgroups list behaves as it always did.
	TokenSet bool `json:"tokenSet"`
	// LoggedIn is true while the TGIF mode is logged in; TGIF takes a change only then.
	LoggedIn bool `json:"loggedIn"`
	// Known is true when the statics were read (the list below is TGIF's).
	Known bool `json:"known"`
	// Enabled is false when static talkgroups are turned off for the hotspot on TGIF.
	Enabled     bool `json:"enabled"`
	Limit       int  `json:"limit,omitempty"`
	SupportsTS1 bool `json:"supportsTs1"`
	SupportsTS2 bool `json:"supportsTs2"`
	// Statics are the static talkgroups, each on its slot.
	Statics []tgifapi.Membership `json:"statics"`
	// FetchedAt is when TGIF last said it.
	FetchedAt time.Time `json:"fetchedAt,omitempty"`
	// Error says why TGIF or the setup cannot be read.
	Error string `json:"error,omitempty"`
}

// tgifCache holds the last TGIF answer for one device and token.
type tgifCache struct {
	call sync.Mutex // serializes the calls to TGIF
	mu   sync.Mutex // guards the fields below
	id   uint32
	// token is the token the answer was read with (kept to see that it changed).
	token string
	have  bool
	res   tgifapi.Statics
	at    time.Time
	err   string
	// attempted: a read was tried since the last login (or token change).
	attempted bool
	fails     int
	retryAt   time.Time // a failed read is retried at this time (zero: not)
	// lastAsk is when a read last went to TGIF.
	lastAsk time.Time
}

// forLocked makes the cache the one of t: a different device or token
// forgets the old answer. Called with mu.
func (c *tgifCache) forLocked(t tgifTarget) {
	if c.id == t.id && c.token == t.token {
		return
	}
	c.id, c.token, c.have, c.res, c.at, c.err = t.id, t.token, false, tgifapi.Statics{}, time.Time{}, ""
	c.attempted, c.fails, c.retryAt, c.lastAsk = false, 0, time.Time{}, time.Time{}
}

// tgifJitter spreads a wait by up to +-25% (tests replace it).
var tgifJitter = func(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.75 + rand.Float64()*0.5))
}

// tgifBackoff is the wait after the n-th failed read in a row (n >= 1).
func tgifBackoff(n int, retryAfter time.Duration) time.Duration {
	d := tgifBackoffBase
	for i := 1; i < n && d < tgifBackoffMax; i++ {
		d *= 2
	}
	d = tgifJitter(min(d, tgifBackoffMax))
	return max(d, retryAfter)
}

// tgifTarget is the TGIF mode's device, with the API token.
type tgifTarget struct {
	id     uint32
	token  string
	duplex bool
	logged bool
}

func (e *Engine) tgifTarget() (tgifTarget, error) {
	e.mu.Lock()
	c := e.cfg
	s, saved := c.Modes[mode.TGIF]
	env := e.envFor(c, mode.TGIF)
	in := e.modes[mode.TGIF]
	active := e.isHostLocked(in)
	e.mu.Unlock()
	if !saved {
		return tgifTarget{}, errors.New("save the TGIF settings first")
	}
	t := tgifTarget{token: strings.TrimSpace(s.Get(dv.KeyTGIFToken, "")), duplex: env.RFBothSlots}
	if active && in != nil {
		st := in.m.Status().State
		t.logged = st == mode.StateReady || st == mode.StateConnected
	}
	id, err := dv.TGIFDeviceID(env, s)
	if err != nil {
		return t, err
	}
	t.id = id
	return t, nil
}

func (e *Engine) tgifClient() *tgifapi.Client {
	if e.o.TGIFAPI != nil {
		return e.o.TGIFAPI
	}
	return tgifapi.New("dev")
}

// TGIFCard returns the card. It never asks TGIF unless refresh is set (and
// then only when the mode is logged in, a token is saved and the last read
// was tgifRefreshMin ago or more).
func (e *Engine) TGIFCard(ctx context.Context, refresh bool) TGIFState {
	t, err := e.tgifTarget()
	if err == nil && refresh && t.token != "" && t.logged {
		c := &e.tgif
		c.mu.Lock()
		c.forLocked(t)
		due := c.lastAsk.IsZero() || e.o.Now().Sub(c.lastAsk) >= tgifRefreshMin
		c.mu.Unlock()
		if due {
			e.tgifFetch(ctx, t)
		}
	}
	return e.tgifState(t, err)
}

// tgifState is the card from the cache, for target t (terr: why it has none).
func (e *Engine) tgifState(t tgifTarget, terr error) TGIFState {
	st := TGIFState{Statics: []tgifapi.Membership{}, DeviceID: t.id, Duplex: t.duplex, TokenSet: t.token != "", LoggedIn: t.logged}
	if terr != nil {
		st.Error = terr.Error()
		return st
	}
	c := &e.tgif
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.id != t.id || c.token != t.token {
		return st
	}
	if c.have {
		st.Known, st.Enabled, st.Limit = true, c.res.Enabled, c.res.Limit
		st.SupportsTS1, st.SupportsTS2 = c.res.SupportsTS1, c.res.SupportsTS2
		st.Statics = append(st.Statics, c.res.Memberships...)
		st.FetchedAt = c.at
	}
	st.Error = c.err
	return st
}

// tgifFetch reads the statics from TGIF into the cache. A failed read keeps
// the old list, says why and, when asking again later may work, schedules it.
func (e *Engine) tgifFetch(ctx context.Context, t tgifTarget) {
	c := &e.tgif
	c.call.Lock()
	defer c.call.Unlock()
	c.mu.Lock()
	c.forLocked(t)
	c.attempted, c.retryAt, c.lastAsk = true, time.Time{}, e.o.Now()
	c.mu.Unlock()
	res, err := e.tgifClient().Get(ctx, t.token, t.id)
	var tell []tgifapi.Membership
	defer func() { // after the unlock
		if tell != nil {
			e.tgifTell(tell)
		}
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.id != t.id || c.token != t.token {
		return // changed while asking
	}
	// Whatever the answer, the card changed (the list, or the error): tell the
	// web app, which cannot know when this read, made without it, is over.
	defer e.hub.publish(Event{Kind: EventTGIF, At: e.now()})
	if err != nil {
		c.err = err.Error()
		var te *tgifapi.Error
		if errors.As(err, &te) && te.Retryable {
			c.fails++
			c.retryAt = e.o.Now().Add(tgifBackoff(c.fails, te.RetryAfter))
		} else {
			c.fails = 0
		}
		e.log.Warn("TGIF: could not read the static talkgroups", "err", c.err)
		return
	}
	c.have, c.res, c.at, c.err, c.fails = true, res, e.o.Now(), "", 0
	tell = append([]tgifapi.Membership{}, res.Memberships...)
}

// TGIFAction adds or removes a static talkgroup through TGIF and returns the
// new card. It needs the API token and a logged in TGIF mode.
func (e *Engine) TGIFAction(ctx context.Context, action string, slot, group int) (TGIFState, error) {
	t, err := e.tgifTarget()
	if err != nil {
		return TGIFState{}, err
	}
	if action != TGIFAddStatic && action != TGIFRemoveStatic {
		return TGIFState{}, fmt.Errorf("unknown TGIF action %q", action)
	}
	if err := tgifapi.CheckSlot(slot); err != nil {
		return TGIFState{}, err
	}
	if action == TGIFAddStatic {
		if err := tgifapi.CheckGroup(group); err != nil {
			return TGIFState{}, err
		}
	} else if group < 1 || group > tgifapi.MaxGroup {
		return TGIFState{}, fmt.Errorf("a talkgroup is a number from 1 to %d", tgifapi.MaxGroup)
	}
	if t.token == "" {
		return TGIFState{}, errors.New("add a TGIF API token in the TGIF settings first")
	}
	if !t.logged {
		return TGIFState{}, errors.New("TGIF is not logged in: connect the TGIF mode first, then change the static talkgroups")
	}
	c := &e.tgif
	c.call.Lock()
	defer c.call.Unlock()
	c.mu.Lock()
	c.forLocked(t)
	if c.have && !c.res.Supports(slot) {
		c.mu.Unlock()
		return TGIFState{}, fmt.Errorf("TGIF has no static talkgroups on TS%d for this hotspot", slot)
	}
	c.mu.Unlock()
	cl := e.tgifClient()
	var ch tgifapi.Change
	if action == TGIFAddStatic {
		ch, err = cl.Add(ctx, t.token, t.id, slot, group)
	} else {
		ch, err = cl.Remove(ctx, t.token, t.id, slot, group)
	}
	if err != nil {
		return TGIFState{}, err
	}
	var tell []tgifapi.Membership
	c.mu.Lock()
	if c.id == t.id && c.token == t.token {
		// The answer is TGIF's new list; the limits stay as the last read said.
		if !c.have {
			c.res = tgifapi.Statics{Device: t.id, Enabled: true, SupportsTS1: true, SupportsTS2: true}
		}
		c.res.Memberships = ch.Memberships
		c.have, c.at, c.err, c.attempted, c.fails, c.retryAt = true, e.o.Now(), "", true, 0, time.Time{}
		tell = append([]tgifapi.Membership{}, ch.Memberships...)
	}
	c.mu.Unlock()
	if tell != nil {
		e.tgifTell(tell)
	}
	e.hub.publish(Event{Kind: EventTGIF, At: e.now()})
	return e.tgifState(t, nil), nil
}

// ---- The read after a login.

// tgifKeeper is the state of one TGIF instance's login watch.
type tgifKeeper struct {
	logged bool
}

// tgifKeepLoop watches the TGIF mode in until ctx ends (the instance is
// closed). The tick only looks at the mode's own state; TGIF is asked by
// tgifKeepStep when a read is due.
func (e *Engine) tgifKeepLoop(ctx context.Context, in *instance) {
	tick := e.o.TGIFKeepTick
	if tick <= 0 {
		tick = tgifKeepTick
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	var k tgifKeeper
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			e.tgifKeepStep(fctx, &k)
			cancel()
		}
	}
}

// tgifKeepStep reads the statics when one is due: at a new login, when a
// token was saved or changed since the last read, or when a failed read's
// backoff is over. It never reads otherwise.
func (e *Engine) tgifKeepStep(ctx context.Context, k *tgifKeeper) {
	t, err := e.tgifTarget()
	login := t.logged && !k.logged
	k.logged = t.logged
	if err != nil || t.token == "" || !t.logged {
		return
	}
	c := &e.tgif
	c.mu.Lock()
	c.forLocked(t)
	if login {
		c.attempted, c.fails, c.retryAt = false, 0, time.Time{}
	}
	due := !c.attempted || (!c.retryAt.IsZero() && !e.o.Now().Before(c.retryAt))
	c.mu.Unlock()
	if due {
		e.tgifFetch(ctx, t)
	}
}

// tgifHooks is what the TGIF mode (dv.Mode) accepts of the card: the statics
// TGIF lists for the hotspot.
type tgifHooks interface {
	TGIFStatics(l []tgifapi.Membership)
}

// tgifTell tells the TGIF mode, when it is built, the statics l.
func (e *Engine) tgifTell(l []tgifapi.Membership) {
	e.mu.Lock()
	in := e.modes[mode.TGIF]
	e.mu.Unlock()
	if in == nil {
		return
	}
	if h, ok := in.m.(tgifHooks); ok {
		h.TGIFStatics(l)
	}
}
