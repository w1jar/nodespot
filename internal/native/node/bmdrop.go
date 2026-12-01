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

// Clearing the old slot's dynamic talkgroups when the operator tunes
// elsewhere or disconnects, on BrandMeister over Homebrew with an API key.
// It is the card's "Drop dynamics" (BMAction), done silently through the
// API: a TG 4000 kerchunk would also work, but BrandMeister answers it with
// a spoken "not linked". Without a key, over Rewind, or when nothing is
// linked, nothing of this happens and a tune or disconnect works as before.

// bmDropTimeout bounds the API call of a drop; a tune does not wait longer.
const bmDropTimeout = 10 * time.Second

// quietDisconnecter is the BrandMeister mode's way to unlink without a
// kerchunk (dv.Mode.DisconnectQuiet).
type quietDisconnecter interface {
	DisconnectQuiet(ctx context.Context) error
}

// bmLinked is the slot BrandMeister holds in's current talkgroup on, when
// the BrandMeister mode is active, running, linked to a group talkgroup, on
// the Homebrew connection with an API key. The slot is bmapi.SimplexSlot on a
// simplex hat, else the target's slot (1 or 2).
func (e *Engine) bmLinked(in *instance) (t bmTarget, cur mode.Target, slot int, ok bool) {
	if in == nil || in.name != mode.BM || !in.running {
		return
	}
	e.mu.Lock()
	active := e.active == in
	e.mu.Unlock()
	if !active {
		return
	}
	st := in.m.Status()
	if st.State != mode.StateConnected || st.Target == nil {
		return
	}
	cur = *st.Target
	if tg, err := strconv.Atoi(cur.ID); err != nil || tg < 1 || cur.Private || cur.Incoming || cur.App {
		return
	}
	t, err := e.bmTarget()
	if err != nil || t.key == "" {
		return
	}
	slot, ok = bmSlotOf(t, cur)
	return t, cur, slot, ok
}

// bmSlotOf is the BrandMeister slot of target c on device t.
func bmSlotOf(t bmTarget, c mode.Target) (int, bool) {
	if !t.duplex {
		return bmapi.SimplexSlot, true
	}
	if c.Slot == 1 || c.Slot == 2 {
		return c.Slot, true
	}
	return 0, false
}

// bmDrop drops the dynamic talkgroups of slot through the API, bounded by
// bmDropTimeout, and tells the mode and the card on success.
func (e *Engine) bmDrop(ctx context.Context, t bmTarget, slot int) bool {
	dctx, cancel := context.WithTimeout(ctx, bmDropTimeout)
	defer cancel()
	err := e.bmClient().DropDynamicGroups(dctx, t.key, t.id, slot)
	e.bm.invalidate()
	if err != nil {
		e.log.Warn("BrandMeister: could not drop dynamics through the API", "slot", slot, "err", err)
		return false
	}
	e.bmTell(func(h bmHooks) { h.BMDropped(slot) })
	e.log.Info("BrandMeister: dropped dynamics on " + bmSlotName(slot) + " through the API")
	return true
}

func bmSlotName(slot int) string {
	if slot == 1 || slot == 2 {
		return "TS" + strconv.Itoa(slot)
	}
	return "the hotspot's slot"
}

// bmBeforeTune is called by a tune of the active mode in to t, before the
// mode connects. When the BrandMeister mode is linked to a different
// talkgroup or slot, it drops the old slot's dynamics and returns the
// target to verify afterwards; otherwise (or when the drop failed) nil.
func (e *Engine) bmBeforeTune(ctx context.Context, in *instance, t *mode.Target) *bmVerify {
	bt, cur, slot, ok := e.bmLinked(in)
	if !ok || t == nil {
		return nil
	}
	nslot, nok := bmSlotOf(bt, *t)
	if !nok || (cur.ID == t.ID && cur.Slot == t.Slot && cur.Private == t.Private) {
		return nil
	}
	if !e.bmDrop(ctx, bt, slot) {
		return nil
	}
	tg, err := strconv.Atoi(t.ID)
	if err != nil || t.Private {
		return nil
	}
	return &bmVerify{in: in, t: *t, tg: tg, slot: nslot}
}

// bmVerify is a tune to check once BrandMeister has settled.
type bmVerify struct {
	in   *instance
	t    mode.Target
	tg   int
	slot int
}

// bmVerifyTune runs after the tune. After BMRefetchDelay it reads a fresh
// profile, and when the mode still targets the talkgroup and BrandMeister
// does not list it on the slot (the drop may have raced the link), it links
// once more. It never blocks a select and ends with the engine.
func (e *Engine) bmVerifyTune(v *bmVerify) {
	d := e.o.BMRefetchDelay
	if d <= 0 {
		d = 5 * time.Second
	}
	select {
	case <-e.ctx.Done():
		return
	case <-time.After(d):
	}
	same := func() bool {
		st := v.in.m.Status()
		return v.in.running && st.State == mode.StateConnected && st.Target != nil &&
			st.Target.ID == v.t.ID && st.Target.Slot == v.t.Slot && !st.Target.Private
	}
	if !same() {
		return
	}
	e.bm.invalidate()
	fctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	st := e.bmState(fctx, true)
	cancel()
	e.bm.mu.Lock()
	ok := e.bm.profileOK && st.Error == ""
	e.bm.mu.Unlock()
	if !ok {
		return
	}
	for _, s := range st.Subscriptions {
		if s.Talkgroup == v.tg && s.Slot == v.slot {
			return
		}
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.ctx.Err() != nil || !same() {
		return
	}
	e.log.Info("BrandMeister: TG " + v.t.ID + " is not subscribed after the tune; linking it again")
	if err := v.in.m.Connect(e.ctx, v.t); err != nil {
		e.log.Warn("BrandMeister: linking again failed", "err", err)
	}
}

// bmQuietDisconnect disconnects in without the TG 4000 kerchunk when the
// BrandMeister API cleared the linked slot. It returns false, having changed
// nothing in the mode, when the usual Disconnect has to be used.
func (e *Engine) bmQuietDisconnect(ctx context.Context, in *instance) (bool, error) {
	q, ok := in.m.(quietDisconnecter)
	if !ok {
		return false, nil
	}
	bt, _, slot, ok := e.bmLinked(in)
	if !ok || !e.bmDrop(ctx, bt, slot) {
		return false, nil
	}
	err := q.DisconnectQuiet(ctx)
	if errors.Is(err, dv.ErrNoQuietDisconnect) {
		return false, nil
	}
	return true, err
}
