package node

import (
	"context"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// Keeping the BrandMeister statics known. The BrandMeister mode blocks a
// call or tune of a talkgroup on the wrong slot when it knows that the
// talkgroup is static on the other one (dv.Mode.BMFacts), so while the mode
// runs over Homebrew on a duplex hat the node reads the device profile in
// the background. The profile needs no API key. The fetch goes through the
// card's cache (bmState), so the two share their answers and BrandMeister is
// asked at most once a minute (bmCacheTTL).
//
// A fetch is due when the mode has just logged in, then every bmKeepEvery
// (bmKeepRetry after a failed one). A successful add-static, remove-static or
// drop action fetches at once, in BMAction. Nothing is fetched when the
// BrandMeister mode is not the active one, is not logged in, runs over Rewind,
// or has no duplex hat.
const (
	bmKeepEvery = 5 * time.Minute
	bmKeepRetry = time.Minute
	bmKeepTick  = 5 * time.Second
)

// bmKeeper is the state of one BrandMeister instance's background fetch.
type bmKeeper struct {
	logged bool // the mode was logged in at the last step
}

// bmKeepLoop runs the background fetch of in (the BrandMeister mode) until
// ctx ends, which is when the instance is closed.
func (e *Engine) bmKeepLoop(ctx context.Context, in *instance) {
	tick := e.o.BMKeepTick
	if tick <= 0 {
		tick = bmKeepTick
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	var k bmKeeper
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			e.bmKeepStep(fctx, in, &k)
			cancel()
		}
	}
}

// bmKeepStep fetches the profile when one is due.
func (e *Engine) bmKeepStep(ctx context.Context, in *instance, k *bmKeeper) {
	e.mu.Lock()
	active := e.active == in
	e.mu.Unlock()
	st := in.m.Status().State
	logged := active && (st == mode.StateReady || st == mode.StateConnected)
	login := logged && !k.logged
	k.logged = logged
	if !logged || !in.env.RFBothSlots {
		return
	}
	t, err := e.bmTarget()
	if err != nil || !t.duplex {
		return
	}
	c := &e.bm
	c.mu.Lock()
	known := c.id == t.id && !c.at.IsZero()
	before := c.at
	age := e.o.Now().Sub(c.at)
	failed := c.err != ""
	c.mu.Unlock()
	if !(login || !known || (failed && age >= bmKeepRetry) || (!failed && age >= bmKeepEvery)) {
		return
	}
	e.bmState(ctx, false) // fetches only when the cache has run out
	if !login {
		return
	}
	// A new login: the mode may be a new instance that has not been told yet,
	// and the cache served the answer, which told the old one (a fetch has
	// told this one already).
	c.mu.Lock()
	if c.profileOK && c.id == t.id && c.at.Equal(before) {
		subs, at := c.subs, c.at
		c.mu.Unlock()
		e.bmTell(func(h bmHooks) { h.BMFacts(subs, at) })
		return
	}
	c.mu.Unlock()
}

// bmRefetch fetches the profile again some seconds after a tune dropped
// dynamic talkgroups, as after a card action (BMAction), so the card and the
// mode's status line show what BrandMeister now holds. It ends with ctx.
func (e *Engine) bmRefetch(ctx context.Context) {
	d := e.o.BMRefetchDelay
	if d <= 0 {
		d = 5 * time.Second
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(d):
	}
	if t, err := e.bmTarget(); err != nil || !t.duplex {
		return
	}
	e.bm.invalidate()
	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	e.bmState(fctx, true)
}
