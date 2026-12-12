package node

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// A talkgroup per slot. A DMR mode on both slots of a duplex hat (dv.Mode
// with PerSlot) keeps one group talkgroup linked on each slot: a tune
// changes its own slot only, a disconnect can name a slot, and the node
// remembers both slots' targets (Tune.Slots). Every other mode keeps one
// target, as before.

// slotMode is a mode with a target per slot (dv.Mode).
type slotMode interface {
	// PerSlot reports whether the mode keeps a target per slot now.
	PerSlot() bool
	// DisconnectSlot drops one slot's link; the last one is a disconnect.
	DisconnectSlot(ctx context.Context, slot int) error
	// DisconnectQuietSlot is DisconnectSlot without telling the network
	// (after BrandMeister's API cleared the slot); dv.ErrNoQuietDisconnect
	// when the network cannot.
	DisconnectQuietSlot(ctx context.Context, slot int) error
}

// perSlot is in's mode when it keeps a target per slot.
func perSlot(in *instance) (slotMode, bool) {
	if in == nil {
		return nil, false
	}
	s, ok := in.m.(slotMode)
	if !ok || !s.PerSlot() {
		return nil, false
	}
	return s, true
}

// tunedSlots is the target of every linked slot in st, ordered by slot.
func tunedSlots(st mode.Status) []mode.Target {
	var out []mode.Target
	for _, ss := range st.Slots {
		if ss.Target != nil {
			t := *ss.Target
			t.Slot = ss.Slot
			out = append(out, t)
		}
	}
	return out
}

// slotTarget is the target linked on slot in st, or nil.
func slotTarget(st mode.Status, slot int) *mode.Target {
	for _, ss := range st.Slots {
		if ss.Slot == slot && ss.Target != nil {
			t := *ss.Target
			t.Slot = slot
			return &t
		}
	}
	return nil
}

// mergeSlots is prior with the slots of tuned replaced or added, ordered by
// slot: a slot that is no longer linked keeps its last target.
func mergeSlots(prior, tuned []mode.Target) []mode.Target {
	var by [3]*mode.Target
	for _, group := range [][]mode.Target{prior, tuned} {
		for _, t := range group {
			if t.Slot == 1 || t.Slot == 2 {
				c := t
				by[t.Slot] = &c
			}
		}
	}
	var out []mode.Target
	for _, t := range by[1:] {
		if t != nil {
			out = append(out, *t)
		}
	}
	return out
}

// offSlots is the slots of tu that stay remembered but are not linked on
// purpose: the mode does not come back to them on activation.
func (tu Tune) offSlots() []int {
	var out []int
	for _, t := range tu.Slots {
		if tu.Unlinked || tu.slotOff(t.Slot) {
			out = append(out, t.Slot)
		}
	}
	return out
}

// slotOff reports whether slot is listed in Off.
func (tu Tune) slotOff(slot int) bool {
	for _, s := range tu.Off {
		if s == slot {
			return true
		}
	}
	return false
}

// tuneWithSlots is the tune to remember after a change on a mode with a
// target per slot: tuned (the slots linked now) over what prior remembered,
// so a slot that is not linked keeps its last target and the other slot's
// memory is never lost. A remembered slot that is not linked now is Off when
// off says so.
func tuneWithSlots(prior Tune, tuned []mode.Target, target *mode.Target, off func(slot int) bool) Tune {
	tu := Tune{Target: cloneTarget(target), Slots: mergeSlots(prior.Slots, tuned)}
	if tu.Target == nil {
		tu.Target = cloneTarget(prior.Target)
	}
	if len(tuned) > 0 {
		if lastTuned := tuned[len(tuned)-1]; tu.Target == nil || !isTuned(tuned, tu.Target.Slot) {
			tu.Target = cloneTarget(&lastTuned)
		}
	} else {
		tu.Unlinked = true
	}
	for _, t := range tu.Slots {
		if !isTuned(tuned, t.Slot) && off(t.Slot) {
			tu.Off = append(tu.Off, t.Slot)
		}
	}
	if tu.Unlinked {
		tu.Off = nil
	}
	return tu
}

func isTuned(tuned []mode.Target, slot int) bool {
	for _, t := range tuned {
		if t.Slot == slot {
			return true
		}
	}
	return false
}

// rememberSlotsLocked saves what a mode with a target per slot is linked to
// now. Both slots' last targets are kept, whichever is linked: an unlinked
// slot stays remembered (for Last and Reconnect) but is not come back to on
// activation, as after an explicit disconnect. Called with opMu.
func (e *Engine) rememberSlotsLocked(in *instance) {
	st := in.m.Status()
	prior, _ := e.tuneOf(in.name)
	tu := tuneWithSlots(prior, tunedSlots(st), st.Target, func(int) bool { return true })
	if err := e.setTune(in.name, tu); err != nil {
		e.logf(e.now(), "saving the tune of %s: %v", in.name, err)
	}
}

// retunedSlot is retuned for a change the mode made itself on one slot (an
// RF call on that slot). Slot 0 is the mode's single target.
func (e *Engine) retunedSlot(in *instance, slot int, t *mode.Target) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if _, ok := perSlot(in); !ok || slot == 0 {
		e.retunedLocked(in, t)
		return
	}
	e.mu.Lock()
	cur := e.modes[in.name] == in
	e.mu.Unlock()
	if !cur {
		return
	}
	now := slotTarget(in.m.Status(), slot)
	if (t == nil && now == nil) || (t != nil && now != nil && now.ID == t.ID) {
		e.rememberSlotsLocked(in)
	}
}

// Disconnect drops the active mode's link (every slot's). The mode stays
// active.
func (e *Engine) Disconnect(ctx context.Context) error { return e.DisconnectSlot(ctx, 0) }

// DisconnectAnnounced is DisconnectSlotNote for an unlink the node announces
// by voice ("unlinked", a schedule's): said once the mode has no link left.
// DisconnectSlotNote, which the web app and the API use, never does.
func (e *Engine) DisconnectAnnounced(ctx context.Context, slot int) (string, error) {
	// In Split every slot asked about is announced on its own: slot 0 covers
	// both hosts.
	var hosts []*instance
	if e.splitOn() && slot == 0 {
		hosts = []*instance{e.hostFor(2), e.hostFor(1)}
	} else {
		hosts = []*instance{e.hostFor(slot)}
	}
	var linked []*instance
	for _, in := range hosts {
		if in != nil && in.m.Status().Target != nil {
			linked = append(linked, in)
		}
	}
	note, err := e.DisconnectSlotNote(ctx, slot)
	if err == nil {
		for _, in := range linked {
			if in.m.Status().Target == nil {
				e.announceUnlinked(in, false, nil) // never blocks
			}
		}
	}
	return note, err
}

// DisconnectSlot drops the active mode's link on slot (1 or 2), or every
// link with slot 0. On a mode with a talkgroup per slot the other slot stays
// linked; dropping the last one is a disconnect. On BrandMeister with an API
// key, a slot's dynamics are dropped through the API and the slot unlinked
// without the TG 4000 kerchunk; otherwise TG 4000 goes out on that slot. On
// a mode with one target, slot must be the target's (or 0).
func (e *Engine) DisconnectSlot(ctx context.Context, slot int) error {
	_, err := e.DisconnectSlotNote(ctx, slot)
	return err
}

// DisconnectSlotNote is DisconnectSlot that also returns a notice for the
// operator. On BrandMeister with an API key, a slot whose talkgroup is a
// static in the BrandMeister profile loses that static too (the profile is
// read from the cache when under a minute old); when BrandMeister refuses, or
// the profile cannot be read, the notice says so. The notice never stops the
// disconnect.
func (e *Engine) DisconnectSlotNote(ctx context.Context, slot int) (string, error) {
	if slot < 0 || slot > 2 {
		return "", fmt.Errorf("slot %d: the slot is 1 or 2 (0 or none: every slot)", slot)
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	in := e.active
	split, in1 := e.splitFor(e.cfg), e.active1
	e.mu.Unlock()
	if split {
		return "", e.disconnectSplitLocked(ctx, slot, in1, in)
	}
	if in == nil {
		return "", errors.New("no mode is active")
	}
	sm, ok := perSlot(in)
	if !ok {
		if st := in.m.Status(); slot != 0 && st.Target != nil && st.Target.Slot != 0 && st.Target.Slot != slot {
			return "", fmt.Errorf("%s is linked on TS%d, not TS%d", in.name, st.Target.Slot, slot)
		}
		return "", e.disconnectAllLocked(ctx, in)
	}
	st := in.m.Status()
	var slots []int
	for _, t := range tunedSlots(st) {
		if slot == 0 || t.Slot == slot {
			slots = append(slots, t.Slot)
		}
	}
	if slot == 0 && len(slots) == 0 {
		return "", e.disconnectAllLocked(ctx, in)
	}
	if len(slots) == 0 {
		// Success with nothing sent: say so, or an unlink that seems to do
		// nothing leaves no trace.
		e.log.Info(in.name+": nothing to unlink on TS"+strconv.Itoa(slot)+", nothing sent",
			"why", "nothing is linked there in the node's status (state "+string(st.State)+")")
	}
	var notes []string
	for _, s := range slots {
		if n := e.bmUnstaticOn(ctx, in, s); n != "" {
			notes = append(notes, n)
		}
		quiet, err := e.bmQuietDisconnectSlot(ctx, in, sm, s)
		if err == nil && !quiet {
			err = sm.DisconnectSlot(ctx, s)
		}
		if err != nil {
			return strings.Join(notes, " "), fmt.Errorf("disconnecting %s on TS%d: %w", in.name, s, err)
		}
	}
	note := strings.Join(notes, " ")
	if slot == 0 {
		kept, _ := e.tuneOf(in.name)
		kept.Unlinked = true
		return note, errors.Join(e.setTune(in.name, kept), e.persistInstance(in))
	}
	e.rememberSlotsLocked(in)
	return note, e.persistInstance(in)
}

// bmUnstaticOn removes the static that slot's linked talkgroup is in the
// BrandMeister profile, before the slot is disconnected. It does nothing (and
// returns "") without an API key, when the slot is not linked to a group
// talkgroup, or when the talkgroup is not a static on that slot (a dynamic one
// is dropped by the disconnect itself). It returns a notice when the profile
// cannot be read or BrandMeister refuses the removal. Called with opMu.
func (e *Engine) bmUnstaticOn(ctx context.Context, in *instance, slot int) string {
	t, cur, bslot, ok := e.bmGroupOn(in, slot)
	if !ok || t.key == "" {
		return ""
	}
	tg, err := strconv.Atoi(cur.ID)
	if err != nil {
		return ""
	}
	name := "TG " + cur.ID + " on " + bmSlotName(bslot)
	st := e.bmState(ctx, false)
	c := &e.bm
	c.mu.Lock()
	known := c.profileOK && c.id == t.id
	c.mu.Unlock()
	if !known {
		msg := "could not read the BrandMeister profile to check whether " + name + " is static"
		if st.Error != "" {
			msg += ": " + st.Error
		}
		e.log.Warn("BrandMeister: " + msg)
		return "Disconnected, but " + msg + "."
	}
	static := false
	for _, s := range st.Subscriptions {
		if s.Kind == bmapi.KindStatic && s.Talkgroup == tg && s.Slot == bslot {
			static = true
		}
	}
	if !static {
		return ""
	}
	dctx, cancel := context.WithTimeout(ctx, bmDropTimeout)
	defer cancel()
	err = e.bmClient().RemoveStatic(dctx, t.key, t.id, bslot, tg)
	e.bm.invalidate()
	if err != nil {
		e.log.Warn("BrandMeister: could not remove a static on disconnect", "slot", bslot, "tg", tg, "err", err)
		return "Disconnected, but " + name + " is still static: " + err.Error() + "."
	}
	e.log.Info("BrandMeister: removed static " + name + " on disconnect")
	e.bmState(dctx, true) // tell the mode the static is gone
	return ""
}

// disconnectSplitLocked is DisconnectSlot in Split: slot 1 or 2 drops the
// link of the mode on that slot, 0 the links of both. ts1 and ts2 are the
// modes on the slots. Called with opMu.
func (e *Engine) disconnectSplitLocked(ctx context.Context, slot int, ts1, ts2 *instance) error {
	hosts := []*instance{ts1, ts2}
	if slot != 0 {
		hosts = hosts[slot-1 : slot]
	}
	var errs []error
	n := 0
	for _, in := range hosts {
		if in != nil {
			n++
			errs = append(errs, e.disconnectAllLocked(ctx, in))
		}
	}
	if n == 0 {
		if slot != 0 {
			return fmt.Errorf("no mode is active on TS%d", slot)
		}
		return errors.New("no mode is active")
	}
	return errors.Join(errs...)
}

// disconnectAllLocked is the disconnect of a mode with one target. Called
// with opMu.
func (e *Engine) disconnectAllLocked(ctx context.Context, in *instance) error {
	quiet, qerr := e.bmQuietDisconnect(ctx, in)
	if qerr != nil {
		return fmt.Errorf("disconnecting %s: %w", in.name, qerr)
	}
	if !quiet {
		if err := in.m.Disconnect(ctx); err != nil {
			return fmt.Errorf("disconnecting %s: %w", in.name, err)
		}
	}
	// An explicit disconnect: keep the target for "Last" and Reconnect, but
	// do not come back to it on activation.
	kept, _ := e.tuneOf(in.name)
	kept.Unlinked = true
	return errors.Join(e.setTune(in.name, kept), e.persistInstance(in))
}

// bmQuietDisconnectSlot unlinks slot of in without the TG 4000 kerchunk
// when the BrandMeister API cleared the slot's dynamics. It returns false,
// having changed nothing in the mode, when the usual DisconnectSlot has to
// be used.
func (e *Engine) bmQuietDisconnectSlot(ctx context.Context, in *instance, sm slotMode, slot int) (bool, error) {
	bt, _, bslot, ok := e.bmGroupOn(in, slot)
	if !ok || bt.key == "" {
		if in.name == mode.BM {
			why := e.bmNoAPIWhy(in, func(st mode.Status) *mode.Target { return slotTarget(st, slot) })
			e.log.Info("BrandMeister: unlinking TS"+strconv.Itoa(slot)+" with a call to TG 4000, not the API", "why", why)
		}
		return false, nil
	}
	if !e.bmDrop(ctx, bt, bslot) {
		e.log.Info("BrandMeister: unlinking TS" + strconv.Itoa(slot) + " with a call to TG 4000, the API drop failed")
		return false, nil
	}
	err := sm.DisconnectQuietSlot(ctx, slot)
	if errors.Is(err, dv.ErrNoQuietDisconnect) {
		e.log.Info("BrandMeister: unlinking TS" + strconv.Itoa(slot) + " with a call to TG 4000 as well, the connection cannot unlink quietly")
		return false, nil
	}
	return true, err
}

// bmUnlinkSlotLocked unlinks slot of in without the kerchunk and remembers
// the other slot, as after an RF unlink of that slot. Called with opMu.
func (e *Engine) bmUnlinkSlotLocked(ctx context.Context, in *instance, slot int) error {
	sm, ok := perSlot(in)
	if !ok {
		return e.bmUnlinkLocked(ctx, in)
	}
	if err := sm.DisconnectQuietSlot(ctx, slot); err != nil {
		if errors.Is(err, dv.ErrNoQuietDisconnect) {
			return errNoQuiet
		}
		return err
	}
	e.rememberSlotsLocked(in)
	return nil
}

var (
	_ slotMode         = (*dv.Mode)(nil)
	_ bmSlotExpirer    = (*dv.Mode)(nil)
	_ mode.SlotRetuner = (*dv.Mode)(nil)
)
