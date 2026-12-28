package node

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Split runs a different mode on each timeslot of a duplex DMR hat: one
// mode per slot (its "host"), each one logged in as a simplex hotspot. In
// Duplex (Split off) e.active is the only host, as it always was.

// ErrOtherSlot is returned when a mode is asked to run on one timeslot while
// it already runs on the other one.
var ErrOtherSlot = errors.New("the mode runs on the other timeslot")

// ErrBeaconSlot is returned when Beacon is asked to run on TS1 in Split: Beacon is timeslot 2 only.
var ErrBeaconSlot = errors.New("Beacon runs on timeslot 2 only")

// otherSlotError wraps ErrOtherSlot with the mode and its slot.
func otherSlotError(name string, slot int) error {
	return fmt.Errorf("%s is on TS%d: %w", name, slot, ErrOtherSlot)
}

// splitFor reports whether c runs in Split on this node: Split is set in the
// MMDVM settings, the hat runs DMR and the RF endpoint has both slots.
// It takes no lock.
func (e *Engine) splitFor(c *Config) bool {
	return c != nil && c.Station.Radio.splitSet() && e.o.RF != nil && len(e.o.RF.Slots()) == 2 && e.dmrHat()
}

// splitOn is splitFor of the saved config.
func (e *Engine) splitOn() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.splitFor(e.cfg)
}

// duplexHat reports whether the RF endpoint is a DMR hat with both
// timeslots, Split or not. It takes no lock.
func (e *Engine) duplexHat() bool {
	return e.o.RF != nil && len(e.o.RF.Slots()) == 2 && e.dmrHat()
}

// hostRef is where the host of slot is kept: active1 for TS1, active for
// TS2 and for 0 (Duplex). Called with mu.
func (e *Engine) hostRef(slot int) **instance {
	if slot == 1 {
		return &e.active1
	}
	return &e.active
}

// isHostLocked reports whether in is selected on any slot. Called with mu.
func (e *Engine) isHostLocked(in *instance) bool {
	return in != nil && (e.active == in || e.active1 == in)
}

// hostSlotLocked is the slot mode name is selected on in Split (1 or 2), 0
// when it is not. Called with mu.
func (e *Engine) hostSlotLocked(name string) int {
	switch {
	case e.active1 != nil && e.active1.name == name:
		return 1
	case e.active != nil && e.active.name == name && e.splitFor(e.cfg):
		return 2
	}
	return 0
}

// hostsChangedLocked follows a change of active1 in ts1. Called with mu.
func (e *Engine) hostsChangedLocked() { e.ts1.Store(e.active1) }

// hostFor is the mode selected on slot: in Duplex (or slot 0) the active
// mode.
func (e *Engine) hostFor(slot int) *instance {
	e.mu.Lock()
	defer e.mu.Unlock()
	if slot == 1 && e.splitFor(e.cfg) {
		return e.active1
	}
	return e.active
}

// pickSlotLocked is the slot a selection of in on slot goes to. In Duplex it
// is 0. In Split, slot 0 means the slot in already runs on, else TS2; a mode
// already on the other slot is refused. Called with mu.
func (e *Engine) pickSlotLocked(slot int, in *instance) (int, error) {
	if !e.splitFor(e.cfg) {
		return 0, nil
	}
	have := 0
	if in != nil {
		if in.name == mode.Beacon {
			if slot == 1 {
				return 0, ErrBeaconSlot
			}
			return 2, nil // Beacon is timeslot 2 only, whatever slot it was on before
		}
		have = e.hostSlotLocked(in.name)
	}
	switch {
	case slot != 1 && slot != 2:
		if have != 0 {
			return have, nil
		}
		return 2, nil
	case have != 0 && have != slot:
		return 0, otherSlotError(in.name, have)
	}
	return slot, nil
}

// SelectSlot is Select on one timeslot in Split (1 or 2; 0 picks the slot
// the mode runs on, else TS2). In Duplex the slot is ignored.
func (e *Engine) SelectSlot(ctx context.Context, slot int, n string, t *mode.Target) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	return e.selectOnLocked(ctx, slot, n, t, true)
}

// ConnectSlot connects the mode on slot to t (Connect for slot 0).
func (e *Engine) ConnectSlot(ctx context.Context, slot int, t mode.Target) error {
	in := e.hostFor(slot)
	if in == nil && slot != 2 {
		in = e.hostFor(1) // Split, slot 0: the only mode selected
	}
	if in == nil {
		if slot == 1 || slot == 2 {
			return fmt.Errorf("no mode is active on TS%d: select one first", slot)
		}
		return errors.New("no mode is active: select one first")
	}
	return e.SelectSlot(ctx, slot, in.name, &t)
}

// persistOn saves the selection of slot: ActiveTS1 for TS1, Active
// otherwise. Called with opMu.
func (e *Engine) persistOn(slot int, sel *Selection) error {
	if slot != 1 {
		return e.persistActive(sel)
	}
	e.mu.Lock()
	if reflect.DeepEqual(e.cfg.Station.ActiveTS1, sel) {
		e.mu.Unlock()
		return nil
	}
	c := e.cfg.Clone()
	c.Station.ActiveTS1 = sel
	e.mu.Unlock()
	return e.commit(c, false)
}

// persistInstance saves in as the selection of the slot it runs on.
// Called with opMu.
func (e *Engine) persistInstance(in *instance) error {
	return e.persistOn(int(in.slot.Load()), &Selection{Mode: in.name})
}

// stopAllLocked stops the modes on both slots and in the background, and
// unlinks the radio. Called with opMu.
func (e *Engine) stopAllLocked() {
	e.stopAllBackground()
	e.mu.Lock()
	hosts := []*instance{e.active, e.active1}
	e.active, e.active1 = nil, nil
	e.hostsChangedLocked()
	e.resetRadioLocked()
	e.since, e.since1 = e.now(), e.now()
	e.mu.Unlock()
	e.syncRF(nil)
	for _, in := range hosts {
		if in == nil {
			continue
		}
		in.slot.Store(0)
		e.stopMode(in)
		e.heard.end(in.name, e.now())
	}
}

// syncSplit links each slot of the RF endpoint to the mode selected on it,
// like syncRF does for the one mode in Duplex. Both slots may carry calls
// at once. Called with opMu.
func (e *Engine) syncSplit() {
	if !e.rfSplit {
		// From Duplex: start from an unlinked radio.
		for _, n := range e.o.RF.Slots() {
			_ = e.o.RF.Link(n, nil)
		}
		e.rfKey, e.rfKey1 = "", ""
		e.bridgeRF.Store(nil)
		e.bridgeRF1.Store(nil)
		e.rfSplit = true
	}
	e.listenSlots.Store(true) // a tile per slot, each with its own mode
	e.mu.Lock()
	hosts := map[int]*instance{1: e.active1, 2: e.active}
	e.mu.Unlock()
	pick := "select BrandMeister, TGIF or another DMR network"
	var notes []string
	blocked, linked := "", false
	for _, s := range []int{1, 2} {
		in := hosts[s]
		key, br := &e.rfKey, &e.bridgeRF
		if s == 1 {
			key, br = &e.rfKey1, &e.bridgeRF1
		}
		have, note := e.linkSlot(s, in, key, br)
		linked = linked || have
		if note != "" {
			notes = append(notes, note+" "+strings.ToUpper(pick[:1])+pick[1:]+".")
		}
		if in != nil && !have && blocked == "" {
			blocked = in.name
		}
	}
	// Audio modes reach the DMR radio only: the analog path stays off.
	e.bridged.Store(true)
	e.airLinked.Store(e.airRF && linked)
	if u, ok := e.o.RF.(interface{ SetUnlinked(blocked, hint string) }); ok {
		u.SetUnlinked(blocked, pick)
	}
	e.setRFNote(strings.Join(notes, " "))
}

// linkSlot links slot s to mode in (nil: none) when what it needs changed,
// as recorded in key. It reports whether a mode is linked and, when in
// cannot take RF calls, why.
func (e *Engine) linkSlot(s int, in *instance, key *string, br *atomic.Pointer[rf.Bridge]) (bool, string) {
	note := ""
	var fm mode.FrameMode
	bridge := in != nil && e.bridgedRadio(in.name)
	parrot := in != nil && e.parrotRadio(in.name)
	switch {
	case in == nil || bridge || parrot:
	case e.offRadio(in):
		note = fmt.Sprintf("RF calls on TS%d are not passed to %s: it is for the browser only, never on the radio.", s, in.name)
	default:
		var ok bool
		if fm, ok = in.m.(mode.FrameMode); !ok {
			note = fmt.Sprintf("RF calls on TS%d are not passed to %s: it does not carry DMR frames.", s, in.name)
			fm = nil
		}
	}
	have := fm != nil || bridge || parrot // Split is a DMR hat: no rf.Readdress
	refl := fm != nil && e.reflectorRadio(in.name)
	k := ""
	if have {
		k = fmt.Sprintf("split|%p|%t|%t|%t", in, refl, bridge, parrot)
		if refl || bridge {
			k += fmt.Sprintf("|%d", e.unlinkTG())
		}
	}
	if k != "" && k == *key {
		return have, note
	}
	_ = e.o.RF.Link(s, nil)
	br.Store(nil)
	switch {
	case refl:
		fm = e.reflector(in, fm, s)
	case bridge:
		fm = e.bridge(in, s)
	case parrot:
		fm = e.parrot(in)
	}
	*key = k
	if fm != nil {
		if err := e.o.RF.Link(s, fm); err != nil {
			*key = ""
			have = false
			if note == "" {
				note = fmt.Sprintf("RF calls on TS%d are not passed to %s (%v).", s, in.name, err)
			}
		}
	}
	return have, note
}

// announceHost is the mode an announcement of name is about: name may carry
// a "link:" or "unlink:" prefix. It falls back to the mode on TS2.
func (e *Engine) announceHost(name string) *instance {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active1 != nil && e.active1.name == name {
		return e.active1
	}
	return e.active
}

// SlotStatus is the state of one timeslot in Split.
type SlotStatus struct {
	Slot   int          `json:"slot"`
	Active string       `json:"active,omitempty"`
	Since  time.Time    `json:"since,omitempty"`
	Mode   *mode.Status `json:"mode,omitempty"`
}
