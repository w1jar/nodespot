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
// a spoken "not linked". The same API drop clears an idle slot at login
// (bmDropNetSlot). Without a key the mode sends a call to TG 4000 on
// stop and at login instead (internal/native/mode/dv), and nothing of this
// happens; over Rewind, or when nothing is linked, a tune or disconnect works
// as before. Static talkgroups are not touched by the API drop or by 4000.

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
	return e.bmGroupStatus(in, pick)
}

// bmGroupStatus is bmGroupFor for a mode that is still running but may
// already be off its slot (one that is being stopped).
func (e *Engine) bmGroupStatus(in *instance, pick func(mode.Status) *mode.Target) (t bmTarget, cur mode.Target, slot int, ok bool) {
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

// bmNoAPIWhy says, for the log, why an unlink of the BrandMeister target
// pick chooses cannot go through the API: the reasons bmGroupFor and a
// missing key give. It is "" when the API can be used.
func (e *Engine) bmNoAPIWhy(in *instance, pick func(mode.Status) *mode.Target) string {
	if in == nil || in.name != mode.BM || !in.running {
		return "the mode is not running"
	}
	e.mu.Lock()
	active := e.isHostLocked(in)
	e.mu.Unlock()
	if !active {
		return "the mode is not on the radio"
	}
	st := in.m.Status()
	tg := pick(st)
	switch {
	case tg == nil:
		return "nothing is linked there in the node's status (state " + string(st.State) + ")"
	case st.State != mode.StateConnected:
		return "the mode is " + string(st.State) + ", not connected"
	case tg.Private:
		return "the target is a private call"
	case tg.Incoming:
		return "the target is an incoming call"
	case tg.App:
		return "the target is an app"
	}
	if n, err := strconv.Atoi(tg.ID); err != nil || n < 1 {
		return "the target " + strconv.Quote(tg.ID) + " is not a talkgroup"
	}
	t, err := e.bmTarget()
	if err != nil {
		return err.Error()
	}
	if t.key == "" {
		return "no API key"
	}
	if _, ok := bmSlotOf(t, *tg); !ok {
		return "the target has no timeslot"
	}
	return ""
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
	if !ok {
		if in.name == mode.BM {
			why := e.bmNoAPIWhy(in, func(st mode.Status) *mode.Target { return st.Target })
			e.log.Info("BrandMeister: unlinking with a call to TG 4000, not the API", "why", why)
		}
		return false, nil
	}
	if !e.bmDrop(ctx, bt, slot) {
		e.log.Info("BrandMeister: unlinking with a call to TG 4000, the API drop failed")
		return false, nil
	}
	err := q.DisconnectQuiet(ctx)
	if errors.Is(err, dv.ErrNoQuietDisconnect) {
		e.log.Info("BrandMeister: unlinking with a call to TG 4000 as well, the connection cannot unlink quietly")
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

// bmDropNetSlot is Env.BMDropDynamics: the BrandMeister mode's login drops
// the dynamics of an idle network slot (1 or 2) through the API. Quiet and
// best effort; false without a key or on failure. A simplex hat has one
// BrandMeister slot whatever the network slot.
func (e *Engine) bmDropNetSlot(ctx context.Context, slot int) bool {
	t, err := e.bmTarget()
	if err != nil || t.key == "" {
		return false
	}
	if !t.duplex {
		slot = bmapi.SimplexSlot
	} else if slot != 1 && slot != 2 {
		return false
	}
	return e.bmDrop(ctx, t, slot)
}

// bmStopDropTimeout bounds the drop of a clean shutdown, which must not wait
// long for BrandMeister.
const bmStopDropTimeout = 3 * time.Second

// bmDropOnStop drops the dynamic talkgroups BrandMeister still holds for in
// through the API, when in is the BrandMeister mode, running and linked, on
// the Homebrew connection with an API key: stopping the mode only logs out,
// and the master keeps the dynamics (the card would show them linked while
// nothing is). It drops each linked slot of a mode with a talkgroup per slot,
// else the one linked slot. Quiet: nothing is sent over the air, and a
// failure is only logged. Called with opMu before the mode is stopped: it
// reads the linked slots now and drops them in the background, both at once,
// so a switch to another mode does not wait for BrandMeister's API; the
// BrandMeister mode does not start again before they end (startMode). A
// Timeslots switch drops through quietDropBM first, which forgets the target,
// so nothing is dropped twice.
func (e *Engine) bmDropOnStop(ctx context.Context, in *instance) {
	if in == nil || in.name != mode.BM || !in.running {
		return
	}
	type drop struct {
		t    bmTarget
		slot int
	}
	var drops []drop
	add := func(t bmTarget, slot int) {
		if t.key == "" {
			return
		}
		for _, d := range drops {
			if d.slot == slot {
				return
			}
		}
		drops = append(drops, drop{t, slot})
	}
	if _, per := perSlot(in); per {
		for _, tg := range tunedSlots(in.m.Status()) {
			slot := tg.Slot
			if t, _, bslot, ok := e.bmGroupStatus(in, func(st mode.Status) *mode.Target { return slotTarget(st, slot) }); ok {
				add(t, bslot)
			}
		}
	} else if t, _, bslot, ok := e.bmGroupStatus(in, func(st mode.Status) *mode.Target { return st.Target }); ok {
		add(t, bslot)
	}
	// The switch's own context ends with its request; the drops outlive it.
	ctx = context.WithoutCancel(ctx)
	for _, d := range drops {
		e.bmStopDrops.Add(1)
		go func() {
			defer e.bmStopDrops.Done()
			dctx, cancel := context.WithTimeout(ctx, bmStopDropTimeout)
			defer cancel()
			e.bmDrop(dctx, d.t, d.slot)
		}()
	}
}

// bmDropHostsOnStop is bmDropOnStop for the modes on both slots, for a clean
// shutdown. Called with opMu.
func (e *Engine) bmDropHostsOnStop() {
	e.mu.Lock()
	hosts := []*instance{e.active, e.active1}
	e.mu.Unlock()
	for _, in := range hosts {
		e.bmDropOnStop(context.Background(), in)
	}
	e.bmStopDrops.Wait()
}
