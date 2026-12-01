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
// With a talkgroup per slot (both slots of a duplex hat) each linked slot is
// watched on its own, one fetch serves both, and an expired slot is unlinked
// alone.
const (
	bmExpiryGrace = 30 * time.Second
	bmKeepEvery   = 5 * time.Minute
	bmKeepRetry   = time.Minute
	bmKeepTick    = 5 * time.Second
)

// bmKeeper is the state of one BrandMeister instance's background fetch.
type bmKeeper struct {
	logged bool // the mode was logged in at the last step

	// The expiry check, per BrandMeister slot being watched.
	exp map[int]*bmExpWatch
}

// bmExpWatch is the expiry check of one slot: the talkgroup being watched
// and the earliest time of the next fetch.
type bmExpWatch struct {
	tg   int
	next time.Time
}

// bmExpirer is the BrandMeister mode's expiry of its dynamic talkgroup
// (dv.Mode.BMExpiry).
type bmExpirer interface {
	BMExpiry() (dv.Expiry, bool)
}

// bmSlotExpirer is the expiry of every linked slot of a mode with a
// talkgroup per slot (dv.Mode.BMExpiries).
type bmSlotExpirer interface {
	BMExpiries() []dv.Expiry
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
		k.exp = nil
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

// bmSlotExpiry is the expiry of a linked group talkgroup and the
// BrandMeister slot it is on (slot is the mode's slot too with a talkgroup
// per slot, else 0).
type bmSlotExpiry struct {
	x           dv.Expiry
	bslot, slot int
}

// bmExpiriesOf is the expiry of every group talkgroup in is connected to:
// one per linked slot with a talkgroup per slot, else at most one.
func (e *Engine) bmExpiriesOf(in *instance) []bmSlotExpiry {
	if _, per := perSlot(in); per {
		ex, ok := in.m.(bmSlotExpirer)
		if !ok {
			return nil
		}
		var out []bmSlotExpiry
		for _, x := range ex.BMExpiries() {
			if _, _, bslot, ok := e.bmGroupOn(in, x.Slot); ok {
				out = append(out, bmSlotExpiry{x: x, bslot: bslot, slot: x.Slot})
			}
		}
		return out
	}
	ex, isEx := in.m.(bmExpirer)
	if !isEx {
		return nil
	}
	_, _, slot, ok := e.bmGroup(in)
	if !ok {
		return nil
	}
	x, ok := ex.BMExpiry()
	if !ok {
		return nil
	}
	return []bmSlotExpiry{{x: x, bslot: slot}}
}

// bmExpiryStep looks at whether a connected dynamic talkgroup has expired
// and is gone from BrandMeister's profile, and unlinks it quietly when so
// (only its slot, with a talkgroup per slot).
func (e *Engine) bmExpiryStep(ctx context.Context, in *instance, k *bmKeeper) {
	xs := e.bmExpiriesOf(in)
	if len(xs) == 0 {
		k.exp = nil
		return
	}
	now := e.o.Now()
	watched := map[int]*bmExpWatch{}
	var due []bmSlotExpiry
	for _, se := range xs {
		w := k.exp[se.bslot]
		if w == nil || w.tg != se.x.TG {
			w = &bmExpWatch{tg: se.x.TG}
		}
		watched[se.bslot] = w
		at := se.x.At.Add(bmExpiryGrace)
		if w.next.After(at) {
			at = w.next
		}
		if !now.Before(at) {
			due = append(due, se)
		}
	}
	k.exp = watched
	if len(due) == 0 {
		return
	}
	// Whatever the answer, not again within a minute (BrandMeister is asked
	// at most once a minute); a moved expiry waits for its own time.
	for _, w := range watched {
		w.next = now.Add(bmKeepRetry)
	}
	e.bm.invalidate()
	st := e.bmState(ctx, true)
	c := &e.bm
	c.mu.Lock()
	fetched := c.profileOK && st.Error == ""
	c.mu.Unlock()
	if !fetched {
		return
	}
	var gone []bmSlotExpiry
next:
	for _, se := range due {
		for _, s := range st.Subscriptions {
			if s.Talkgroup == se.x.TG && s.Slot == se.bslot {
				continue next
			}
		}
		gone = append(gone, se)
	}
	if len(gone) == 0 {
		return
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.ctx.Err() != nil {
		return
	}
	now = e.o.Now()
	for _, se := range gone {
		// Still the same talkgroup and slot, expired, and no key-up or tune
		// since the planned expiry.
		still := false
		for _, y := range e.bmExpiriesOf(in) {
			if y.bslot == se.bslot && y.x.TG == se.x.TG && !y.x.Keyed.After(se.x.At) && !y.x.At.After(now) {
				still = true
			}
		}
		if !still {
			continue
		}
		var err error
		if se.slot != 0 {
			err = e.bmUnlinkSlotLocked(ctx, in, se.slot)
		} else {
			err = e.bmUnlinkLocked(ctx, in)
		}
		if err != nil {
			if err != errNoQuiet {
				e.log.Warn("BrandMeister: could not disconnect an expired talkgroup", "err", err)
			}
			continue
		}
		e.log.Info("BrandMeister: TG " + strconv.Itoa(se.x.TG) + " expired on " + bmSlotName(se.bslot) + "; disconnected")
	}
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
