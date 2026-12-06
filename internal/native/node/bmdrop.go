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
	t, cur, slot, ok = e.bmGroup(in)
	if !ok || t.key == "" {
		return t, cur, 0, false
	}
	return t, cur, slot, true
}

// bmGroup is bmLinked without the API key: the profile is public.
func (e *Engine) bmGroup(in *instance) (t bmTarget, cur mode.Target, slot int, ok bool) {
	return e.bmGroupFor(in, func(st mode.Status) *mode.Target { return st.Target })
}

// bmGroupOn is bmGroup for the target linked on one slot of a mode with a
// talkgroup per slot (the mode's single target otherwise).
func (e *Engine) bmGroupOn(in *instance, slot int) (t bmTarget, cur mode.Target, bslot int, ok bool) {
	if _, per := perSlot(in); !per {
		return e.bmGroup(in)
	}
	return e.bmGroupFor(in, func(st mode.Status) *mode.Target { return slotTarget(st, slot) })
}

// bmGroupFor is bmGroup for the target pick chooses from the status.
func (e *Engine) bmGroupFor(in *instance, pick func(mode.Status) *mode.Target) (t bmTarget, cur mode.Target, slot int, ok bool) {
	if in == nil || in.name != mode.BM || !in.running {
		return
	}
	e.mu.Lock()
	active := e.isHostLocked(in)
	e.mu.Unlock()
	if !active {
		return
	}
	st := in.m.Status()
	tg := pick(st)
	if st.State != mode.StateConnected || tg == nil {
		return
	}
	cur = *tg
	if tg, err := strconv.Atoi(cur.ID); err != nil || tg < 1 || cur.Private || cur.Incoming || cur.App {
		return
	}
	t, err := e.bmTarget()
	if err != nil {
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
// talkgroup or slot, it drops the old slot's dynamics through the API. A
// mode with a talkgroup per slot drops only the slot being retuned, when
// that slot is linked to a different talkgroup: the other slot stays.
func (e *Engine) bmBeforeTune(ctx context.Context, in *instance, t *mode.Target) {
	if _, per := perSlot(in); per && t != nil {
		bt, cur, slot, ok := e.bmGroupOn(in, t.Slot)
		if ok && bt.key != "" && (cur.ID != t.ID || cur.Private != t.Private) {
			e.bmDrop(ctx, bt, slot)
		}
		return
	}
	bt, cur, slot, ok := e.bmLinked(in)
	if !ok || t == nil {
		return
	}
	if _, nok := bmSlotOf(bt, *t); !nok || (cur.ID == t.ID && cur.Slot == t.Slot && cur.Private == t.Private) {
		return
	}
	e.bmDrop(ctx, bt, slot)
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

// quietDropBM drops the BrandMeister dynamics of every selected mode through
// the API, quietly (see bmQuietDisconnect), before a Duplex/Split switch
// stops them. Best effort: it does nothing without an API key. Called with
// opMu.
func (e *Engine) quietDropBM() {
	e.mu.Lock()
	hosts := []*instance{e.active, e.active1}
	e.mu.Unlock()
	for _, in := range hosts {
		if in == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), bmDropTimeout)
		if _, err := e.bmQuietDisconnect(ctx, in); err != nil {
			e.log.Warn("BrandMeister: quiet disconnect before the Split switch failed", "err", err)
		}
		cancel()
	}
}
