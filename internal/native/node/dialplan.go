package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// dialSnap is the part of the config the RF path reads without the engine's
// locks (it runs inside the RF endpoint's loop): the dial plan, the station's
// DMR ID, and whether the hat speaks DMR.
type dialSnap struct {
	plan    mode.DialPlan
	station uint32
	dmr     bool
}

// publishDial makes c's dial plan the one the RF path sees.
func (e *Engine) publishDial(c *Config) {
	e.dial.Store(&dialSnap{plan: c.DialPlan, station: c.Station.DMRID, dmr: e.dmrHat()})
}

// DialPlan returns the saved dial plan.
func (e *Engine) DialPlan() mode.DialPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Clone().DialPlan
}

// SaveDialPlan checks p, saves it and applies it: the active mode's unlink
// talkgroup changes at once.
func (e *Engine) SaveDialPlan(p mode.DialPlan) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	in := e.active
	e.mu.Unlock()
	old := c.DialPlan
	c.DialPlan = p.Compact()
	for _, cn := range c.Connections {
		// A plan sent without a connection's code keeps the code it has.
		if _, set := c.DialPlan.Codes[cn.ID]; !set && old.Codes[cn.ID] != 0 {
			if c.DialPlan.Codes == nil {
				c.DialPlan.Codes = map[string]uint32{}
			}
			c.DialPlan.Codes[cn.ID] = old.Codes[cn.ID]
		}
	}
	if errs := c.DialPlan.ValidateFor(c.Connections); len(errs) > 0 {
		out := make([]error, len(errs))
		for i, er := range errs {
			out[i] = er
		}
		return errors.Join(out...)
	}
	if err := e.commit(c, false); err != nil {
		return err
	}
	e.syncRF(in) // the radio's unlink talkgroup is read when the mode is linked
	return nil
}

// unlinkTG is the talkgroup a private call to which unlinks a dialing mode
// for the hat's radio (from an NXDN or P25 radio a group call does too).
func (e *Engine) unlinkTG() uint32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.DialPlan.Unlink()
}

// talkTG is the talk-through talkgroup of the dialing modes (0: off).
func (e *Engine) talkTG() uint32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.DialPlan.Talk()
}

// noticeWait is how long a notice waits for the slot to be free, on top of the RF hang (holdWait).
const noticeWait = 3 * time.Second

// modeSwitchRequest is the RF endpoint's hook (see rf.Endpoint.SetModeSwitch):
// it sees the header of every RF call before the active mode does. A private
// call to a mode code from an ID that may switch is the radio asking for that
// mode: it is swallowed and the switch is made on another goroutine. From any
// other ID it is swallowed and refused. Anything else (a group call, a private
// call to another number, the echo test included) is not its business.
func (e *Engine) modeSwitchRequest(h network.CallHeader) bool {
	d := e.dial.Load()
	if d == nil || !d.dmr || !h.Private || !d.plan.SwitchOn() {
		return false
	}
	name, ok := d.plan.ModeOfCode(h.TG)
	if !ok {
		return false
	}
	if !d.plan.MaySwitch(h.SrcID, d.station) {
		e.log.Info(fmt.Sprintf("rf: mode switch refused for ID %d: not allowed", h.SrcID), "code", h.TG)
		return true
	}
	slot, code, id := h.Slot, h.TG, h.SrcID
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.switchFromRadio(name, slot, code, id)
	}()
	return true
}

// switchFromRadio makes mode name the active mode as "Make active" does
// (Select with no target: the mode reconnects to the target it remembers,
// unless it was disconnected on purpose; in Split a mode that runs on the
// other slot is moved to the caller's slot), then tells the radio by a short
// private call from the code to the caller. A mode that is already active is
// left as it is and only confirmed.
func (e *Engine) switchFromRadio(name string, slot int, code, id uint32) {
	e.opMu.Lock()
	on := 0 // the slot whose mode changes: in Split the caller's
	if e.splitOn() {
		on = slot
	}
	cur := ""
	if a := e.hostFor(on); a != nil {
		cur = a.name
	}
	var err error
	if name == mode.Beacon && on == 1 {
		err = ErrBeaconSlot // Beacon is TS2 only: refuse before anything moves
	} else if cur != name {
		// In Split a mode code on a slot always wins: a mode that runs on the
		// other slot is moved, so that slot goes idle.
		e.mu.Lock()
		other := e.hostSlotLocked(name)
		e.mu.Unlock()
		if on != 0 && other != 0 && other != on {
			err = e.selectOnLocked(e.ctx, other, "", nil, true)
		}
		if err == nil {
			err = e.selectOnLocked(e.ctx, on, name, nil, true)
		}
	}
	e.opMu.Unlock()
	if errors.Is(err, ErrOtherSlot) || errors.Is(err, ErrBeaconSlot) {
		// Like a switch from an ID that may not switch: no reply.
		e.log.Info(fmt.Sprintf("rf: mode switch to %s by %d refused: %v", name, id, err), "slot", slot, "code", code)
		return
	}
	if err != nil {
		e.log.Warn(fmt.Sprintf("rf: mode switch to %s by %d failed: %v", name, id, err))
		if cur != name && e.hostFor(on) == nil {
			return
		}
	}
	e.log.Info(fmt.Sprintf("rf: mode switch to %s by %d", name, id), "slot", slot, "code", code)
	// A switch that changed the mode is answered by the spoken name of the
	// mode; one that did not, or when it cannot be spoken, by the silent notice.
	if in := e.hostFor(on); cur != name && in != nil && in.name == name && e.announceLinked(in, true, &radioReply{slot: slot, code: code, id: id}) {
		return
	}
	e.confirmSwitch(slot, code, id)
}

// activeModeName is the name of the active mode, "" when none.
func (e *Engine) activeModeName() string {
	if a := e.activeInstance(); a != nil {
		return a.name
	}
	return ""
}

// activeNameLocked is activeModeName for a caller that holds mu.
func (e *Engine) activeNameLocked() string {
	if e.active == nil {
		return ""
	}
	return e.active.name
}

// confirmSwitch sends the notice that shows the code on the caller's radio.
// It waits a few seconds for the slot to be free and gives up if it is not.
func (e *Engine) confirmSwitch(slot int, code, id uint32) {
	n, ok := e.o.RF.(interface {
		PrivateNotice(ctx context.Context, slot int, src, dst uint32) error
	})
	if !ok {
		return
	}
	deadline := time.Now().Add(e.holdWait(noticeWait))
	for {
		err := n.PrivateNotice(e.ctx, slot, code, id)
		if !errors.Is(err, rf.ErrNoticeBusy) {
			if err != nil && e.ctx.Err() == nil {
				e.log.Info("rf: mode switch notice not sent: " + err.Error())
			}
			return
		}
		if time.Now().After(deadline) {
			e.log.Info("rf: mode switch notice skipped: the slot is busy", "slot", slot, "code", strconv.Itoa(int(code)))
			return
		}
		select {
		case <-e.ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// DialPlanRow is one mode of the dial plan as the web shows it, with the
// effective numbers (the defaults filled in).
type DialPlanRow struct {
	Mode        string `json:"mode"`
	Title       string `json:"title"`
	Code        uint32 `json:"code"`
	DefaultCode uint32 `json:"defaultCode"`
	// Digits is the most digits of the number dialed (a group call to the
	// target's number), 0 for a mode that is not dialed (a network, the echo
	// test).
	Digits int `json:"digits"`
}

// DialPlanInfo is the dial plan, saved and effective, for the Settings card.
type DialPlanInfo struct {
	// Plan is what is saved (defaults omitted).
	Plan mode.DialPlan `json:"plan"`
	// ModeSwitch and Unlink are the effective values.
	ModeSwitch bool `json:"modeSwitch"`
	// Announce is whether the node says the new mode's name after a switch.
	Announce bool   `json:"announce"`
	Unlink   uint32 `json:"unlinkTg"`
	// Talk is the effective talk-through talkgroup (0: off).
	Talk uint32 `json:"talkTg"`
	// StationID is the station's own DMR ID, always allowed to switch (0: unset).
	StationID uint32 `json:"stationId"`
	// DMR is true when an MMDVM hat runs DMR: the unlink talkgroup and the
	// allowed IDs have an effect only then.
	DMR bool `json:"dmr"`
	// Analog is true when the radio is a sound-chip one: the codes are keyed
	// as DTMF (see dtmfcmd.go), and nothing else of the plan applies to it.
	Analog bool `json:"analog"`
	// YSF is true when an MMDVM hat runs YSF: the radio connects to the codes,
	// the numbers and the unlink talkgroup as Wires-X rooms (see wiresx.go).
	YSF   bool          `json:"ysf"`
	Modes []DialPlanRow `json:"modes"`
}

// DialPlanInfo returns the dial plan for display.
func (e *Engine) DialPlanInfo() DialPlanInfo {
	e.mu.Lock()
	p := e.cfg.DialPlan
	id := e.cfg.Station.DMRID
	hat := radio.Canonical(radio.Preset(e.cfg.Station.Radio.Preset)) == radio.PresetMMDVM
	conns := slices.Clone(e.cfg.Connections)
	e.mu.Unlock()
	out := dialPlanInfoFor(conns, p, id, hat && e.dmrHat(), !hat && !e.o.RadioAbsent)
	out.YSF = hat && e.o.ModemConfig.HatMode == HatYSF
	return out
}

func dialPlanInfo(p mode.DialPlan, id uint32, dmr, analog bool) DialPlanInfo {
	return dialPlanInfoFor(nil, p, id, dmr, analog)
}

func dialPlanInfoFor(conns []mode.Connection, p mode.DialPlan, id uint32, dmr, analog bool) DialPlanInfo {
	out := DialPlanInfo{Plan: p, ModeSwitch: p.SwitchOn(), Announce: p.AnnounceOn(), Unlink: p.Unlink(), Talk: p.Talk(), StationID: id, DMR: dmr, Analog: analog}
	for _, m := range mode.PlanModesFor(conns) {
		r := DialPlanRow{Mode: m.Name, Title: m.Title, Code: p.Code(m.Name), DefaultCode: m.DefaultCode, Digits: mode.DialDigits(m.Name)}
		if r.DefaultCode == 0 {
			// A connection has no default code: its own is what a blank box means.
			r.DefaultCode = r.Code
		}
		out.Modes = append(out.Modes, r)
	}
	return out
}
