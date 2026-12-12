package node

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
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
// or has no duplex hat (Split timeslots counts: the mode runs on one slot of
// it, logged in as a simplex hotspot).
//
// The expiry check (bmExpiryStep) and the reads after a tune and a key-up
// (bmKeyStep) run on the same loop, on a simplex hat too (the periodic fetch
// above stays duplex-only). The mode learns the profile from every fetch,
// whoever asked (bmState), so its status line has the facts on any hat.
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
	// bmKeyReread is how long after an RF key-up the profile is read again,
	// so BrandMeister's own expiry has caught up.
	bmKeyReread = 20 * time.Second
	// bmTuneEvery and bmTuneFor pace the reads after a tune: BrandMeister
	// may take a minute to list the talkgroup, so the profile is read at
	// once (past the cache) and again every bmTuneEvery until it lists the
	// talkgroup, for at most bmTuneFor.
	bmTuneEvery = 10 * time.Second
	bmTuneFor   = 2 * time.Minute
)

// bmKeeper is the state of one BrandMeister instance's background fetch.
type bmKeeper struct {
	logged bool // the mode was logged in at the last step

	// The expiry check, per BrandMeister slot being watched.
	exp map[int]*bmExpWatch

	// The re-read after a key-up: the last key-up seen per BrandMeister slot,
	// and when the one pending re-read is due (zero: none).
	keyed  map[int]time.Time
	tgs    map[int]int // the talkgroup of each keyed entry
	reread time.Time

	// The follow-up after a tune, per BrandMeister slot.
	follow map[int]*bmFollow

	// The move of the statics to the slots of the login type (bmStaticsStep):
	// when it is due (zero: not), whether a failure was logged since the
	// login, and whether an API key was set at the last step.
	syncDue    time.Time
	syncWarned bool
	hadKey     bool
}

// bmFollow is the follow-up reads after a tune of one slot: the profile is
// read at once, then every bmTuneEvery until it lists the tuned talkgroup or
// bmTuneFor has passed.
type bmFollow struct {
	tg    int
	until time.Time
	next  time.Time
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
	active := e.isHostLocked(in)
	e.mu.Unlock()
	st := in.m.Status().State
	logged := active && (st == mode.StateReady || st == mode.StateConnected)
	login := logged && !k.logged
	k.logged = logged
	if logged {
		e.bmStaticsStep(ctx, k, login)
		e.bmExpiryStep(ctx, in, k)
		e.bmKeyStep(ctx, in, k, login)
		// A call that was not played (neither tuned nor static on its
		// slot): read the profile again, through the cache, in case a static
		// was added elsewhere (on BrandMeister's website).
		if w, ok := in.m.(interface{ BMWantFacts() bool }); ok && w.BMWantFacts() {
			e.bmState(ctx, false)
		}
	} else {
		k.syncDue, k.hadKey = time.Time{}, false
		k.exp, k.keyed, k.tgs, k.reread, k.follow = nil, nil, nil, time.Time{}, nil
	}
	// Both slots of a duplex hat, or Split: there the mode logs in as a
	// simplex hotspot (one talkgroup on BrandMeister's SimplexSlot), so the
	// device is not duplex as BrandMeister sees it, and its facts carry no
	// slot to match.
	if !logged || !(in.env.RFBothSlots || in.env.RFSplit) {
		return
	}
	t, err := e.bmTarget()
	if err != nil || (!t.duplex && !in.env.RFSplit) {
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

// bmKeyStep schedules one background profile re-read bmKeyReread after a new
// RF key-up on the connected talkgroup (the key-ups of one burst share the
// pending one), and does it when due. The read goes through the card's cache,
// so it never comes within the cache lifetime of the last fetch: when the
// cache is too fresh the re-read waits until it has run out.
//
// A tune to a talkgroup (a new one, or one the mode was not on), on any hat,
// is read at once past the cache, and again every bmTuneEvery until the
// profile lists the talkgroup on its slot or bmTuneFor has passed
// (bmTuneStep); a newer tune of the slot replaces the follow-up. A tune seen
// in the step of the login is the baseline, not a tune (the login fetches).
func (e *Engine) bmKeyStep(ctx context.Context, in *instance, k *bmKeeper, login bool) {
	now := e.o.Now()
	xs := e.bmExpiriesOf(in)
	// A slot that is not connected to a dynamic talkgroup any more is
	// forgotten, so the next tune on it is seen as one.
	for bs := range k.keyed {
		found := false
		for _, se := range xs {
			found = found || se.bslot == bs
		}
		if !found {
			delete(k.keyed, bs)
			delete(k.tgs, bs)
		}
	}
	for _, se := range xs {
		prev, seen := k.keyed[se.bslot]
		prevTG := k.tgs[se.bslot]
		if !se.x.Keyed.After(prev) {
			continue
		}
		if k.keyed == nil {
			k.keyed, k.tgs = map[int]time.Time{}, map[int]int{}
		}
		k.keyed[se.bslot], k.tgs[se.bslot] = se.x.Keyed, se.x.TG
		// A tune, to another talkgroup or from not being connected, is not a
		// key-up, but BrandMeister changes the profile after it just the same.
		if !login && (!seen || prevTG != se.x.TG) {
			if k.follow == nil {
				k.follow = map[int]*bmFollow{}
			}
			k.follow[se.bslot] = &bmFollow{tg: se.x.TG, until: now.Add(bmTuneFor), next: now}
			continue
		}
		// The first one seen on a slot at the login is the baseline; later
		// ones are key-ups.
		if seen && k.reread.IsZero() {
			k.reread = now.Add(bmKeyReread)
		}
	}
	// A slot no longer connected has nothing to follow.
	for bs := range k.follow {
		if _, ok := k.keyed[bs]; !ok {
			delete(k.follow, bs)
		}
	}
	if e.bmTuneStep(ctx, k, now) {
		return // a fresh read serves the key-up re-read too
	}
	if k.reread.IsZero() || now.Before(k.reread) {
		return
	}
	t, err := e.bmTarget()
	if err != nil {
		k.reread = time.Time{}
		return
	}
	c := &e.bm
	c.mu.Lock()
	if c.id == t.id && !c.at.IsZero() {
		if next := c.at.Add(c.ttl); now.Before(next) {
			c.mu.Unlock()
			k.reread = next // rate limited: defer, do not drop
			return
		}
	}
	c.mu.Unlock()
	k.reread = time.Time{}
	e.bmState(ctx, false)
}

// bmTuneStep reads the profile past the cache when a tune follow-up is due,
// and ends the follow-ups the fresh profile satisfies or whose time is up.
// It reports whether it read.
func (e *Engine) bmTuneStep(ctx context.Context, k *bmKeeper, now time.Time) bool {
	due := false
	for bs, f := range k.follow {
		if !now.Before(f.until) {
			delete(k.follow, bs)
			continue
		}
		due = due || !now.Before(f.next)
	}
	if !due {
		return false
	}
	e.bm.invalidate()
	st := e.bmState(ctx, false)
	now = e.o.Now()
	for bs, f := range k.follow {
		if st.Error == "" && bmListed(st.Subscriptions, f.tg, bs) {
			delete(k.follow, bs)
			continue
		}
		f.next = now.Add(bmTuneEvery)
	}
	k.reread = time.Time{}
	return true
}

// bmListed is true when subs list talkgroup tg on BrandMeister slot bslot
// (a subscription without a slot, as an auto-static has, is on any), of any
// kind.
func bmListed(subs []bmapi.Subscription, tg, bslot int) bool {
	for _, s := range subs {
		if s.Talkgroup == tg && (s.Slot == 0 || bslot == 0 || s.Slot == bslot) {
			return true
		}
	}
	return false
}
