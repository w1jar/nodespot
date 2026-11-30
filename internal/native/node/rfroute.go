package node

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// rfState is how the engine has the RF endpoint's slots wired. Guarded by
// opMu, except for the fields ModemInfo reads, which are under mu.
type rfState struct {
	// companion is the reflector mode (YSF or NXDN) a DMR network slot
	// reaches reflectors through, started beside the active mode; nil when
	// none is needed.
	companion *instance
	// key is the wiring last linked: syncRF relinks only when it changes.
	key string
	// slots are the per-slot routes, by endpoint slot number (under mu).
	slots map[int]rfSlot
}

// rfSlot is one slot's route.
type rfSlot struct {
	dest   string // the destination with "selected" resolved; "" none
	live   bool   // RF calls pass on this slot now
	router *rf.Router
	warn   []string
}

// ModemSlot is the status of one RF slot: where its calls go and who has
// it now.
type ModemSlot struct {
	Slot int `json:"slot"`
	// Dest is the slot's destination (a mode name, "" none) and Live is
	// true when its calls pass now (its destination is the active mode).
	Dest string `json:"dest,omitempty"`
	Live bool   `json:"live"`
	// Owner is the mode the slot is with now ("" free) and OwnerUntil when
	// it is free again.
	Owner      string    `json:"owner,omitempty"`
	OwnerUntil time.Time `json:"ownerUntil,omitempty"`
	// Reflector is the linked reflector, ReflectorMode its mode ("ysf",
	// "nxdn") and LinkTG the talkgroup its calls reach the radio on.
	Reflector     string `json:"reflector,omitempty"`
	ReflectorMode string `json:"reflectorMode,omitempty"`
	LinkTG        uint32 `json:"linkTg,omitempty"`
	// Dropped counts network calls dropped because the slot was busy with
	// the other source; LastDrop says what the last one was.
	Dropped    uint64    `json:"dropped,omitempty"`
	LastDrop   string    `json:"lastDrop,omitempty"`
	LastDropAt time.Time `json:"lastDropAt,omitempty"`
	// Warnings are the slot's setting warnings (reserved numbers that may
	// be real talkgroups).
	Warnings []string `json:"warnings,omitempty"`
}

// dmrHat is true when the modem runs DMR.
func (e *Engine) dmrHat() bool {
	return e.o.ModemConfig.HatMode == "" || e.o.ModemConfig.HatMode == HatDMR
}

// envFor is the environment of mode name under c: env, plus RFBothSlots
// when the mode is a DMR network that both slots of a duplex hat go to.
func (e *Engine) envFor(c *Config, name string) mode.Env {
	env := e.env(c)
	env.RFBothSlots = e.bothSlots(c, name, env)
	return env
}

// hatFor is the MMDVM hat's details for the Homebrew login: set when the
// radio preset is mmdvm and a receive frequency is configured. The
// frequencies are the configured ones, without the board offsets; a simplex
// hat (or no transmit frequency) transmits on the receive frequency.
func (e *Engine) hatFor(c *Config) mode.Hat {
	r := c.Station.Radio
	if radio.Canonical(radio.Preset(r.Preset)) != radio.PresetMMDVM {
		return mode.Hat{}
	}
	s := r.MMDVM.Resolved()
	if s.RXFreqHz == 0 {
		return mode.Hat{}
	}
	h := mode.Hat{Set: true, RXHz: s.RXFreqHz, TXHz: s.TXFreqHz, ColorCode: s.ColorCode, PowerPct: -1}
	if !s.Duplex || h.TXHz == 0 {
		h.TXHz = h.RXHz
	}
	if r.MMDVM != nil && r.MMDVM.RFPower != nil {
		h.PowerPct = min(max(s.RFPower, 0), 99)
	}
	return h
}

func (e *Engine) bothSlots(c *Config, name string, env mode.Env) bool {
	if name == mode.BM && mode.BMConnection(env, c.Modes[name]) != mode.ConnHomebrew {
		return false // Rewind carries one talkgroup on one slot
	}
	if e.o.RF == nil || !IsDMRNet(name) || !e.dmrHat() || len(e.o.RF.Slots()) != 2 {
		return false
	}
	for _, s := range c.Station.Radio.MMDVM.Resolved().Slots {
		if s.Dest != name && s.Dest != SlotSelected {
			return false
		}
	}
	return true
}

// syncRF links the RF endpoint's slots to match the active mode in and the
// slot destinations. Called with opMu (Close calls it with nil).
func (e *Engine) syncRF(in *instance) { e.syncRFWith(in, true) }

// syncRFWith is syncRF; with companion false no reflector mode is started
// (applyModes uses it while modes are being rebuilt).
func (e *Engine) syncRFWith(in *instance, companion bool) {
	if e.o.RF == nil {
		return
	}
	slots := e.o.RF.Slots()
	if len(slots) == 0 {
		return
	}
	if !e.dmrHat() {
		e.syncRFOne(in, slots[len(slots)-1])
		return
	}
	e.mu.Lock()
	set := e.cfg.Station.Radio.MMDVM.Resolved().Slots
	e.mu.Unlock()
	active := ""
	var fm mode.FrameMode
	if in != nil {
		active = in.name
		fm, _ = in.m.(mode.FrameMode)
	}

	// Each endpoint slot uses the settings of its number; a simplex hat
	// has only slot 2.
	plans := make([]rfPlan, 0, len(slots))
	var notes []string
	var live []int
	for _, n := range slots {
		if n < 1 || n > 2 {
			continue
		}
		p := rfPlan{n: n, s: set[n-1]}
		switch p.s.Dest {
		case SlotSelected:
			p.dest = active
		case SlotNone, "":
		default:
			p.dest = p.s.Dest
		}
		switch {
		case p.dest == "":
		case p.dest != active:
			notes = append(notes, fmt.Sprintf("Slot %d goes to %s, which is not the active mode: its RF calls are dropped until %s is selected.", n, modeTitle(p.dest), modeTitle(p.dest)))
		case fm == nil:
			notes = append(notes, fmt.Sprintf("Slot %d goes to %s, which does not carry %s frames: its RF calls are dropped.", n, modeTitle(p.dest), e.o.ModemConfig.RFFrames()))
		case !IsDMRNet(p.dest) && !IsReflectorMode(p.dest):
			notes = append(notes, fmt.Sprintf("Slot %d goes to %s, which cannot take RF calls from a DMR radio: its RF calls are dropped.", n, modeTitle(p.dest)))
		default:
			p.live = true
			p.refl = p.s.ReflMode(p.dest)
			live = append(live, n)
		}
		plans = append(plans, p)
	}
	if active != "" && len(live) == 0 && !slotDest(plans, active) {
		notes = append(notes, "RF calls are not passed to "+modeTitle(active)+": it is not any slot's destination. Set a slot to it in the modem settings.")
	}

	// One companion reflector mode, for the first live DMR slot that has
	// one; another slot asking for a different one gets none.
	want := ""
	if companion {
		for _, p := range plans {
			if p.live && IsDMRNet(p.dest) && p.refl != "" {
				want = p.refl
				break
			}
		}
	}
	comp := e.rf.companion
	if comp != nil && (want == "" || comp.name != want || !e.isBuilt(comp)) {
		if comp != in && comp.running && e.isBuilt(comp) {
			e.stopMode(comp)
		}
		comp = nil
	}
	if want != "" && comp == nil {
		ci, err := e.instanceFor(want)
		if err == nil && !ci.running {
			if err = ci.m.Start(e.ctx); err == nil {
				ci.running = true
			}
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("Reflector calls cannot use %s: %v.", modeTitle(want), err))
		} else {
			comp = ci
		}
	}
	var cfm mode.FrameMode
	if comp != nil {
		if cfm, _ = comp.m.(mode.FrameMode); cfm == nil {
			comp = nil
		}
	}
	e.mu.Lock()
	e.rf.companion = comp
	e.mu.Unlock()

	// The wiring key: relink only when it changed.
	var kb strings.Builder
	fmt.Fprintf(&kb, "%p|%p", in, comp)
	for _, p := range plans {
		fmt.Fprintf(&kb, "|%d:%s:%t:%s:%+v", p.n, p.dest, p.live, p.refl, p.s)
	}
	key := kb.String()

	if key != e.rf.key {
		for _, n := range slots {
			_ = e.o.RF.Link(n, nil)
		}
		views := map[int]mode.FrameMode{}
		var shareSlots []int
		for _, p := range plans {
			if p.live && IsDMRNet(p.dest) {
				shareSlots = append(shareSlots, p.n)
			}
		}
		if len(shareSlots) == 2 {
			for i, v := range rf.Share(fm, shareSlots) {
				views[shareSlots[i]] = v
			}
		} else if len(shareSlots) == 1 {
			views[shareSlots[0]] = fm
		}
		routes := map[int]rfSlot{}
		for _, p := range plans {
			rs := rfSlot{dest: p.dest, live: p.live, warn: p.s.SlotWarnings(p.dest)}
			if p.live {
				r := e.route(p.n, p.s, in, comp)
				if IsDMRNet(p.dest) {
					r.Net = views[p.n]
					if p.refl != "" && (comp == nil || comp.name != p.refl) {
						r.Refl, r.Link, r.Unlink = nil, nil, nil
						if comp != nil {
							notes = append(notes, fmt.Sprintf("Slot %d cannot reach %s reflectors while the other slot uses %s: one reflector mode at a time.", p.n, modeTitle(p.refl), modeTitle(comp.name)))
						}
					}
				} else {
					r.Refl, r.Link, r.Unlink = fm, e.linker(in), e.unlinker(in)
				}
				rs.router = rf.NewRouter(r)
				if err := e.o.RF.Link(p.n, rs.router); err != nil {
					notes = append(notes, fmt.Sprintf("Slot %d: %v.", p.n, err))
					rs.router, rs.live = nil, false
				}
			}
			routes[p.n] = rs
		}
		e.mu.Lock()
		e.rf.slots = routes
		e.mu.Unlock()
		e.rf.key = key
		// A slot with a reflector chosen links it at once, so its calls
		// reach the radio before anyone keys up.
		for _, rs := range routes {
			if rs.router == nil {
				continue
			}
			rt := rs.router.Route()
			if rt.Refl != nil && rt.Link != nil && rt.Reflector != "" && rs.router.Linked() == "" {
				if err := rt.Link(rt.Reflector); err != nil {
					e.log.Warn("rf: linking reflector", "slot", rt.Slot, "reflector", rt.Reflector, "err", err)
				}
			}
		}
	} else {
		e.mu.Lock()
		for _, p := range plans {
			if rs, ok := e.rf.slots[p.n]; ok && rs.router == nil && p.live {
				notes = append(notes, fmt.Sprintf("Slot %d could not be linked.", p.n))
			}
		}
		e.mu.Unlock()
	}

	blocked, pick := "", "select BrandMeister, TGIF or another DMR network"
	if active != "" && len(live) == 0 {
		blocked = active
	}
	if u, ok := e.o.RF.(interface{ SetUnlinked(blocked, hint string) }); ok {
		u.SetUnlinked(blocked, pick)
	}
	e.setRFNote(strings.Join(notes, " "))
}

// rfPlan is what syncRF works out for one slot.
type rfPlan struct {
	n    int
	s    SlotSettings
	dest string // the destination with "selected" resolved; "" none
	live bool
	refl string // the reflector mode the slot reaches, "" none
}

// slotDest reports whether some slot goes to mode name.
func slotDest(plans []rfPlan, name string) bool {
	for _, p := range plans {
		if p.dest == name {
			return true
		}
	}
	return false
}

// syncRFOne is the RF path of a modem that runs YSF, NXDN or P25: the
// active mode on the modem's one slot, when it carries the modem's frames.
func (e *Engine) syncRFOne(in *instance, slot int) {
	note := ""
	var fm mode.FrameMode
	frames := e.o.ModemConfig.RFFrames()
	pick := "select a mode that carries the same voice frames"
	hint := " " + strings.ToUpper(pick[:1]) + pick[1:] + "."
	if in != nil {
		var ok bool
		if fm, ok = in.m.(mode.FrameMode); !ok {
			note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames." + hint
			fm = nil
		}
	}
	if err := e.o.RF.Link(slot, fm); err != nil && in != nil && note == "" {
		note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames (" + err.Error() + ")." + hint
	}
	blocked := ""
	if in != nil && fm == nil {
		blocked = in.name
	}
	if u, ok := e.o.RF.(interface{ SetUnlinked(blocked, hint string) }); ok {
		u.SetUnlinked(blocked, pick)
	}
	e.setRFNote(note)
}

func (e *Engine) setRFNote(note string) {
	e.mu.Lock()
	changed := e.rfNote != note
	e.rfNote = note
	e.mu.Unlock()
	if note != "" && changed {
		e.log.Info("rf: " + note)
	}
}

// rfNoteText is why RF calls are dropped now, or "".
func (e *Engine) rfNoteText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rfNote
}

// isBuilt reports whether in is still one of the built modes.
func (e *Engine) isBuilt(in *instance) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modes[in.name] == in
}

// route is the base route of slot n: the reserved talkgroups, the stick
// time and, with a companion reflector mode, how to link it.
func (e *Engine) route(n int, s SlotSettings, in, comp *instance) rf.Route {
	r := rf.Route{Slot: n, Reflector: s.Reflector, ReflectorTG: uint32(s.ReflectorTG), DialPrefix: uint32(s.DialPrefix),
		UnlinkTG: uint32(s.UnlinkTG), Stick: time.Duration(s.StickS) * time.Second, Now: e.o.Now, Logger: e.log}
	e.mu.Lock()
	r.StationID = e.cfg.Station.DMRID
	e.mu.Unlock()
	if look := e.o.Callers; look != nil {
		r.CallOf = func(id uint32) string {
			if p, ok := look(id, ""); ok {
				return p.Callsign
			}
			return ""
		}
	}
	r.IDOf = e.o.CallerID
	if comp != nil {
		if cfm, ok := comp.m.(mode.FrameMode); ok {
			r.Refl, r.Link, r.Unlink = cfm, e.linker(comp), e.unlinker(comp)
		}
	}
	return r
}

// linker links reflector mode in to a reflector number.
func (e *Engine) linker(in *instance) func(string) error {
	return func(ref string) error {
		t, ok := e.reflectorTarget(in, ref)
		if !ok {
			return fmt.Errorf("%s reflector %s is not in the reflector list", modeTitle(in.name), ref)
		}
		return in.m.Connect(e.ctx, t)
	}
}

func (e *Engine) unlinker(in *instance) func() error {
	return func() error { return in.m.Disconnect(e.ctx) }
}

// reflectorTarget finds reflector ref of mode in: in the mode's own
// reflector list, else in the downloaded host lists (Options.Reflectors).
func (e *Engine) reflectorTarget(in *instance, ref string) (mode.Target, bool) {
	want := strings.TrimLeft(strings.TrimSpace(ref), "0")
	if want == "" {
		return mode.Target{}, false
	}
	for _, t := range in.settings.Reflectors {
		if strings.EqualFold(strings.TrimLeft(strings.TrimSpace(t.ID), "0"), want) {
			return t, true
		}
	}
	if e.o.Reflectors == nil {
		return mode.Target{}, false
	}
	id := want
	if in.name == mode.YSF {
		if n, err := strconv.Atoi(want); err == nil {
			id = fmt.Sprintf("%05d", n)
		}
	}
	t, ok := e.o.Reflectors(in.name, id)
	if ok && t.ID == "" {
		t.ID = id
	}
	return t, ok
}

// rfSlots reports the RF slots, for the modem card and the status.
func (e *Engine) rfSlots() []ModemSlot {
	e.mu.Lock()
	routes := make(map[int]rfSlot, len(e.rf.slots))
	for n, rs := range e.rf.slots {
		routes[n] = rs
	}
	e.mu.Unlock()
	if len(routes) == 0 {
		return nil
	}
	out := make([]ModemSlot, 0, len(routes))
	for n := 1; n <= 2; n++ {
		rs, ok := routes[n]
		if !ok {
			continue
		}
		ms := ModemSlot{Slot: n, Dest: rs.dest, Live: rs.live && rs.router != nil, Warnings: rs.warn}
		if rs.router != nil {
			st := rs.router.RouteStatus()
			ms.Owner, ms.OwnerUntil = st.Owner, st.Until
			ms.Reflector, ms.ReflectorMode, ms.LinkTG = st.Reflector, st.ReflectorMode, st.LinkTG
			ms.Dropped, ms.LastDrop, ms.LastDropAt = st.Dropped, st.LastDrop, st.LastDropAt
		}
		out = append(out, ms)
	}
	return out
}

// modeTitle is a mode's name for the notes.
func modeTitle(n string) string {
	switch n {
	case mode.BM:
		return "BrandMeister"
	case mode.TGIF:
		return "TGIF"
	case mode.DMR:
		return "the DMR network"
	case mode.YSF:
		return "YSF"
	case mode.NXDN:
		return "NXDN"
	}
	if s, ok := mode.Lookup(n); ok && s.Title != "" {
		return s.Title
	}
	return n
}
