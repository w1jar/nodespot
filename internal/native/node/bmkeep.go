package node

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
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
//
// The expiry check (bmExpiryStep) runs on the same loop, on a simplex hat too
// (the periodic fetch above stays duplex-only).
// While the mode is connected over Homebrew to a group talkgroup, BrandMeister
// drops it when it expires (the mode's BMExpiry). A little after that time
// (bmExpiryGrace) the node reads a fresh profile; if the talkgroup is not on
// the slot any more, the mode is set to not connected without telling
// BrandMeister anything, like an RF TG 4000 key-up. A talkgroup that is still
// listed, a static, a failed fetch, or a key-up since leaves it connected.
const (
	bmExpiryGrace = 30 * time.Second
	bmKeepEvery   = 5 * time.Minute
	bmKeepRetry   = time.Minute
	bmKeepTick    = 5 * time.Second
)

// bmKeeper is the state of one BrandMeister instance's background fetch.
type bmKeeper struct {
	logged bool // the mode was logged in at the last step

	// The expiry check: the talkgroup and slot being watched, and the
	// earliest time of the next fetch.
	expTG, expSlot int
	expNext        time.Time
}

// bmExpirer is the BrandMeister mode's expiry of its dynamic talkgroup
// (dv.Mode.BMExpiry).
type bmExpirer interface {
	BMExpiry() (dv.Expiry, bool)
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
	if logged {
		e.bmExpiryStep(ctx, in, k)
	} else {
		k.expTG, k.expNext = 0, time.Time{}
	}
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

// bmExpiryOf is the expiry of the group talkgroup in is connected to, and the
// BrandMeister slot it is on.
func (e *Engine) bmExpiryOf(in *instance) (x dv.Expiry, slot int, ok bool) {
	ex, isEx := in.m.(bmExpirer)
	if !isEx {
		return
	}
	_, _, slot, ok = e.bmGroup(in)
	if !ok {
		return
	}
	if x, ok = ex.BMExpiry(); !ok {
		return
	}
	return x, slot, true
}

// bmExpiryStep looks at whether the connected dynamic talkgroup has expired
// and is gone from BrandMeister's profile, and unlinks the mode quietly when
// so.
func (e *Engine) bmExpiryStep(ctx context.Context, in *instance, k *bmKeeper) {
	x, slot, ok := e.bmExpiryOf(in)
	if !ok {
		k.expTG, k.expNext = 0, time.Time{}
		return
	}
	if x.TG != k.expTG || slot != k.expSlot {
		k.expTG, k.expSlot, k.expNext = x.TG, slot, time.Time{}
	}
	now := e.o.Now()
	due := x.At.Add(bmExpiryGrace)
	if k.expNext.After(due) {
		due = k.expNext
	}
	if now.Before(due) {
		return
	}
	// Whatever the answer, not again within a minute (BrandMeister is asked
	// at most once a minute); a moved expiry waits for its own time.
	k.expNext = now.Add(bmKeepRetry)
	e.bm.invalidate()
	st := e.bmState(ctx, true)
	c := &e.bm
	c.mu.Lock()
	fetched := c.profileOK && st.Error == ""
	c.mu.Unlock()
	if !fetched {
		return
	}
	for _, s := range st.Subscriptions {
		if s.Talkgroup == x.TG && s.Slot == slot {
			return
		}
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.ctx.Err() != nil {
		return
	}
	// Still the same talkgroup and slot, expired, and no key-up or tune
	// since the planned expiry.
	y, yslot, ok := e.bmExpiryOf(in)
	if !ok || y.TG != x.TG || yslot != slot || y.Keyed.After(x.At) || y.At.After(e.o.Now()) {
		return
	}
	if err := e.bmUnlinkLocked(ctx, in); err != nil {
		if err != errNoQuiet {
			e.log.Warn("BrandMeister: could not disconnect an expired talkgroup", "err", err)
		}
		return
	}
	e.log.Info("BrandMeister: TG " + strconv.Itoa(x.TG) + " expired on " + bmSlotName(slot) + "; disconnected")
}

// errNoQuiet is returned by bmUnlinkLocked when the mode cannot disconnect
// quietly.
var errNoQuiet = errors.New("the mode cannot disconnect quietly")

// bmUnlinkLocked disconnects in without the TG 4000 kerchunk and keeps the
// tune for Last and Reconnect, as after an RF unlink. Called with opMu.
func (e *Engine) bmUnlinkLocked(ctx context.Context, in *instance) error {
	q, ok := in.m.(quietDisconnecter)
	if !ok {
		return errNoQuiet
	}
	if err := q.DisconnectQuiet(ctx); err != nil {
		return err
	}
	e.retunedLocked(in, nil)
	return nil
}
