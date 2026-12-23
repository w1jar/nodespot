package node

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// Background modes. A mode switched away from keeps running, connected and
// tuned, so its calls still show (the mode chip, Last heard) while another
// mode is the active one. Only the active mode reaches the radio, the
// vocoders and the listeners: a background mode's received audio is dropped
// before any vocoder or codec sees it (mode.Muter). Selecting it again plays
// its next frame, a call already in progress included. Powering the active
// mode off (selecting none) stops it; Parrot always stops when left. Split
// keeps no background modes, and neither does a node set to one mode at a
// time (Station.OneMode: SingleMode, or a 32-bit board by default; the old behavior). The set is saved in the tune file and started
// again at boot.

// keepsBackground reports whether old, being switched away from to in, stays
// running in the background. Called with opMu.
func (e *Engine) keepsBackground(old, in *instance, split bool) bool {
	if split || e.singleMode() || old == nil || in == nil || old == in || !old.running || old.name == mode.EchoTest {
		return false
	}
	_, ok := old.m.(mode.Muter)
	return ok
}

// singleMode reports whether the node runs one mode at a time
// (Station.SingleMode): no mode stays in the background.
func (e *Engine) singleMode() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg != nil && e.cfg.Station.OneMode()
}

// toBackground drops in's received audio from now on: it is no longer
// selected but keeps running. Called with opMu, after in is off the radio.
func (e *Engine) toBackground(in *instance) {
	in.m.(mode.Muter).SetMuted(true)
	in.bg.Store(true)
}

// fromBackground plays in's audio again. Called with opMu once in is
// selected and linked to the radio (syncRF), so a call in progress reaches
// the radio as a whole call (dv.Mode.SetMuted).
func (e *Engine) fromBackground(in *instance) {
	in.bg.Store(false)
	e.adoptCalls(in) // before its audio plays: the radio keys for it
	if m, ok := in.m.(mode.Muter); ok {
		m.SetMuted(false)
	}
}

// adoptCalls hands the air view the network calls in progress of in, just
// out of the background: their talk events came while in was in the
// background, so the view never saw them, and on a radio that decides the
// air the call would play without ever showing as talking. Each call's
// open Last heard entry is dropped; the view lists the call again, from
// when it goes on the air (or, if it never does, as heard). Called with
// opMu, once in is the active mode.
func (e *Engine) adoptCalls(in *instance) {
	st := in.m.Status()
	talkers := st.Talkers
	if len(talkers) == 0 && st.Talker != nil {
		talkers = []mode.Talker{*st.Talker}
	}
	if len(talkers) == 0 {
		return
	}
	e.mu.Lock()
	gov, keyed := e.airGovOfLocked(in), e.sx.ptt
	e.mu.Unlock()
	if gov == airNone {
		return // the mode's own talkers show as they are
	}
	_, per := perSlot(in)
	now := e.now()
	for _, t := range talkers {
		if t.Via != "" {
			continue // an RF or local talker is not the network's
		}
		if s := in.slot.Load(); s != 0 {
			t.Slot = int(s) // Split: the mode's radio slot (as pump)
		}
		slot := -1
		if per && (t.Slot == 1 || t.Slot == 2) {
			slot = t.Slot
		}
		e.heard.dropOpen(in.name, slot, t)
		e.air.take(in.name, slot, mode.Event{Kind: mode.EventTalkStart, Mode: in.name, At: now, Talker: &t}, gov, keyed, now)
	}
}

// startBackground starts mode n in the background on its remembered
// targets, unless it runs already. Called with opMu.
func (e *Engine) startBackground(ctx context.Context, n string) error {
	in, err := e.instanceFor(n)
	if err != nil {
		return err
	}
	e.mu.Lock()
	host := e.isHostLocked(in)
	e.mu.Unlock()
	if host || in.running {
		return nil
	}
	mu, ok := in.m.(mode.Muter)
	if !ok || n == mode.EchoTest {
		return fmt.Errorf("%s does not run in the background", n)
	}
	mu.SetMuted(true) // before Start: nothing it receives plays
	in.bg.Store(true)
	if err := e.startMode(ctx, in); err != nil {
		in.bg.Store(false)
		mu.SetMuted(false)
		return fmt.Errorf("starting %s: %w", n, err)
	}
	in.running = true
	if startsOpen(in) {
		return nil // nothing tuned: the statics play (muted, in the background)
	}
	t := e.lastTarget(n)
	e.connectOtherSlots(ctx, in)
	if t = e.withSlot(in, t); t != nil {
		if err := in.m.Connect(ctx, *t); err != nil {
			e.logf(e.now(), "connecting %s: %v", n, err) // it runs anyway, as an active mode would
		}
	}
	return nil
}

// stopBackground stops in, a background mode. Called with opMu.
func (e *Engine) stopBackground(in *instance) {
	e.stopMode(in)
	in.bg.Store(false)
	if m, ok := in.m.(mode.Muter); ok {
		m.SetMuted(false)
	}
	e.heard.end(in.name, e.now())
}

// StopBackground stops mode n when it runs in the background (a mode taken
// off the Dashboard's mode row), and saves that it no longer does, so it does
// not start again at boot. The active mode, and a mode that is not running,
// are left as they are.
func (e *Engine) StopBackground(n string) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	in := e.modeNamed(n)
	if in == nil || !in.bg.Load() {
		return
	}
	e.stopBackground(in)
	e.saveBackground()
}

// backgroundLocked lists the modes running in the background, by name.
// Called with mu.
func (e *Engine) backgroundLocked() []*instance {
	var out []*instance
	for _, in := range e.modes {
		if in.bg.Load() {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// stopAllBackground stops every background mode and saves that none runs
// (Split, which keeps none). Called with opMu.
func (e *Engine) stopAllBackground() {
	e.mu.Lock()
	bg := e.backgroundLocked()
	e.mu.Unlock()
	for _, in := range bg {
		e.stopBackground(in)
	}
	e.saveBackground()
}

// restoreBackground starts the saved background modes (at boot, or when the
// config is loaded again). Split starts none. A mode that fails is logged;
// it stays saved until the set next changes. Called with opMu.
func (e *Engine) restoreBackground(ctx context.Context) {
	e.mu.Lock()
	names := append([]string(nil), e.bgSaved...)
	split := e.splitFor(e.cfg)
	single := e.cfg != nil && e.cfg.Station.OneMode()
	e.mu.Unlock()
	if single && len(names) > 0 {
		e.saveBackground() // one mode at a time: the saved set is dropped
	}
	if split || single {
		return
	}
	for _, n := range names {
		if err := e.startBackground(ctx, n); err != nil {
			e.logf(e.now(), "starting %s in the background: %v", n, err)
		}
	}
}

// saveBackground saves the modes now running in the background, when they
// changed. A failure is logged: the modes run anyway. Called with opMu.
func (e *Engine) saveBackground() {
	e.mu.Lock()
	var names []string
	for _, in := range e.backgroundLocked() {
		names = append(names, in.name)
	}
	same := slices.Equal(names, e.bgSaved)
	e.bgSaved = names
	e.mu.Unlock()
	if same {
		return
	}
	if err := e.saveTunes(); err != nil {
		e.logf(e.now(), "saving the background modes: %v", err)
	}
}

// Background lists the modes running in the background, by name.
func (e *Engine) Background() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, in := range e.backgroundLocked() {
		out = append(out, in.name)
	}
	return out
}

// linkedTo reports whether st is connected (or connecting) to t: on t's
// slot with a target per slot, else as the mode's target.
func linkedTo(st mode.Status, t *mode.Target) bool {
	switch st.State {
	case mode.StateConnected, mode.StateConnecting:
	default:
		return false
	}
	on := st.Target
	if t.Slot != 0 && len(st.Slots) > 0 {
		on = slotTarget(st, t.Slot)
	} else if on != nil && t.Slot != on.Slot {
		return false // the same talkgroup on the other slot is another link
	}
	return on != nil && strings.EqualFold(on.ID, t.ID)
}

// linkDowner is a mode whose master can drop the link of a tuned target
// while the mode stays tuned (dv.Mode on IPSC3).
type linkDowner interface {
	LinkDown(t mode.Target) bool
}

// linkDown reports whether m is tuned to t but its link is down, so
// picking t again has to dial it (an IPSC3 tune links it again).
func linkDown(m mode.Mode, t *mode.Target) bool {
	ld, ok := m.(linkDowner)
	return ok && t != nil && ld.LinkDown(*t)
}
