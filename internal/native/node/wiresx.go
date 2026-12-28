package node

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Wires-X is the dial plan of a YSF radio on the hat. The radio asks the node
// for its rooms and connects to one by its 5-digit number; a room number is
// read like a DTMF command (dtmfParse): a mode's code switches to that mode,
// the unlink code unlinks, and any other number is linked in the active mode
// (a YSF or NXDN reflector, a talkgroup, a node).
//
// A favorite whose own number has no place in five digits, or is a code of
// the dial plan, gets a number of its own from 80000 up (see wxFavorites).
//
// Anyone who can key the hat can link within the active mode, as with every
// other radio; switching modes is for the station's own callsign and those of
// the DMR IDs of the dial plan.

// The times of an answer, from the command. Variables for tests. A radio
// (the DM-32) stops waiting 6 s after it sent the command.
var (
	// wxReplyAfter gives the radio time to be back on receive.
	wxReplyAfter = time.Second
	// wxDecide is how long a link may take to be made. After it no answer is
	// sent: the radio asks what the node is linked to (Find node) by itself.
	wxDecide = 4300 * time.Millisecond
)

const (
	// wxSwitched is how long after a switch to a mode's code Find node still
	// answers with that code as the room, so that a radio that missed the
	// answer to its connect finds the room it asked for.
	wxSwitched = 15 * time.Second

	// wxMaxRoom is the largest room number, and the numbers of favorites that
	// need one start at wxStandIn. No talkgroup list and no reflector list
	// uses the 80000s for more than a few entries.
	wxMaxRoom  = 99999
	wxStandIn  = 80000
	wxStandIns = 10000

	wxNodeName = "NODESPOT"
)

// DialRoom is a target of a mode as a radio's list of rooms shows it.
type DialRoom struct {
	ID   string // the target ID
	Name string
	Desc string
}

// wiresXRF is what the engine needs of the RF endpoint for Wires-X.
type wiresXRF interface {
	SetWiresX(func(token uint64, r wiresx.Request))
	WiresXReply(ctx context.Context, token uint64, frames [][]byte) error
}

var _ wiresXRF = (*rf.Endpoint)(nil)

// wxEngine is the engine's Wires-X state. Guarded by Engine.mu.
type wxEngine struct {
	seq byte // the number of the next answer
	// code is the mode a radio switched to with its code, until until.
	code  string
	until time.Time
}

// wiresXRequest is the RF endpoint's hook (see rf.Endpoint.SetWiresX): the
// command is run and answered on another goroutine.
func (e *Engine) wiresXRequest(token uint64, r wiresx.Request) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.wiresXRun(token, r)
	}()
}

func (e *Engine) wiresXRun(token uint64, r wiresx.Request) {
	link, ok := e.o.RF.(wiresXRF)
	if !ok {
		return
	}
	after, late := time.NewTimer(wxReplyAfter), time.NewTimer(wxDecide)
	defer after.Stop()
	defer late.Stop()
	// The work goes on when the answer is given up: the link may still come up.
	msg := make(chan []byte, 1)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		msg <- e.wiresXAnswer(r)
	}()
	var frames [][]byte
	select {
	case m := <-msg:
		if m != nil {
			frames = wiresx.Frames(m, e.wxNode(""), r.DGID)
			select {
			case <-after.C:
			case <-e.ctx.Done():
				frames = nil
			}
		}
	case <-late.C:
	case <-e.ctx.Done():
	}
	// With no frames the slot is only freed.
	err := link.WiresXReply(e.ctx, token, frames)
	switch {
	case err == nil && frames == nil && e.ctx.Err() == nil:
		e.log.Info("rf: Wires-X "+r.Kind.String()+" not answered yet: the radio will ask again", "from", r.Source)
	case errors.Is(err, rf.ErrWiresXGone):
		e.log.Debug("rf: Wires-X "+r.Kind.String()+" was overtaken", "from", r.Source)
	case err != nil && e.ctx.Err() == nil:
		e.log.Warn("rf: Wires-X "+r.Kind.String()+" not answered: "+err.Error(), "from", r.Source)
	}
}

// wiresXAnswer runs a command and returns the answer, nil for none.
func (e *Engine) wiresXAnswer(r wiresx.Request) []byte {
	switch r.Kind {
	case wiresx.Find:
		return e.wxFind()
	case wiresx.Connect:
		return e.wxConnect(r)
	case wiresx.Disconnect:
		return e.wxDisconnect(r)
	case wiresx.List, wiresx.Search, wiresx.Category:
		return e.wxList(r)
	}
	return nil
}

// wxSeq is the sequence number of an answer.
func (e *Engine) wxSeq() byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.wx.seq++
	return e.wx.seq
}

// wxNode is the node as its answers name it.
func (e *Engine) wxNode(desc string) wiresx.Node {
	c := e.Config()
	call := strings.ToUpper(strings.TrimSpace(c.Station.Callsign))
	h := e.hatFor(c)
	return wiresx.Node{ID: wiresx.NodeID(call), Call: call, Name: wxNodeName, Desc: desc, RXHz: h.RXHz, TXHz: h.TXHz}
}

// wxTitle is the name of mode name.
func (e *Engine) wxTitle(name string) string {
	e.mu.Lock()
	conns := slices.Clone(e.cfg.Connections)
	e.mu.Unlock()
	for _, m := range mode.PlanModesFor(conns) {
		if m.Name == name {
			return m.Title
		}
	}
	return name
}

// wxMaySwitch reports whether the radio with callsign call may switch modes:
// it is the station's own callsign or that of a DMR ID of the dial plan.
func (e *Engine) wxMaySwitch(call string) bool {
	if call = rf.StationCall(call); call == "" {
		return false
	}
	e.mu.Lock()
	own, ids := e.cfg.Station.Callsign, slices.Clone(e.cfg.DialPlan.SwitchIDs)
	e.mu.Unlock()
	if call == rf.StationCall(own) {
		return true
	}
	if e.o.Callers == nil {
		return false
	}
	return slices.ContainsFunc(ids, func(id uint32) bool {
		p, ok := e.o.Callers(id, "")
		return ok && rf.StationCall(p.Callsign) == call
	})
}

// wxRoom is a room of the list and what it stands for: a target of the active
// mode, or a mode (code).
type wxRoom struct {
	num  uint32 // the room number
	own  uint32 // the target's own number, num when the radio can ask for it
	id   string // the target ID, "" for a mode
	name string
	desc string
	// dgid is set for a YSF reflector with a DG-ID: own is then the number of
	// the reflector without it, another target.
	dgid bool
}

func (r wxRoom) room() wiresx.Room {
	return wiresx.Room{ID: fmt.Sprintf("%05d", r.num), Name: r.name, Desc: r.desc}
}

func (r wxRoom) matches(text string) bool {
	for _, s := range []string{r.name, r.desc, r.id, fmt.Sprintf("%05d", r.num)} {
		if strings.Contains(strings.ToUpper(s), text) {
			return true
		}
	}
	return false
}

// wxNumber is the number of target id of mode name, 0 when it has none. That
// of a YSF reflector with a DG-ID is the reflector's (see wxFavorites).
func wxNumber(name, id string) uint32 {
	if IsDMRNet(name) {
		n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 32)
		if err != nil || n > mode.DialTGMax {
			return 0
		}
		return uint32(n)
	}
	n, _ := mode.TargetTG(name, id)
	return n
}

// wxLabel is the name of a target that has none.
func wxLabel(name, id string) string {
	if IsDMRNet(name) || name == mode.P25 {
		return "TG " + id
	}
	return id
}

// wxCode reports whether a room number is one of the dial plan's codes.
func wxCode(p mode.DialPlan, n uint32) bool {
	if n == p.Unlink() {
		return true
	}
	_, ok := p.ModeOfCode(n)
	return ok && p.SwitchOn()
}

// wxFavorites are the favorites of mode name that have a number. One whose
// number is longer than a room number, or a code of the dial plan p, gets
// another: 80000 plus its last four digits (talkgroup 310997 is room 80997),
// or the next free one. So does a YSF reflector with a DG-ID, whose own number
// is the reflector without it. The numbers depend on the set of favorites only, not
// on their order, so a radio can keep one in a channel.
func (e *Engine) wxFavorites(p mode.DialPlan, name string) []wxRoom {
	if e.o.Favorites == nil {
		return nil
	}
	var out []wxRoom
	used := map[uint32]bool{}
	seen := map[string]bool{}
	for _, f := range e.o.Favorites(name) {
		n := wxNumber(name, f.ID)
		key := strconv.FormatUint(uint64(n), 10)
		dgid := 0
		if name == mode.YSF {
			_, dgid = mode.SplitDGID(f.ID)
			key = mode.JoinDGID(key, dgid)
		}
		if n == 0 || seen[key] {
			continue
		}
		seen[key] = true
		r := wxRoom{own: n, id: f.ID, name: f.Name, desc: "Favorite", dgid: dgid != 0}
		if r.name == "" {
			r.name = wxLabel(name, f.ID)
		}
		if n <= wxMaxRoom && !wxCode(p, n) && !r.dgid {
			r.num, used[n] = n, true
		}
		out = append(out, r)
	}
	var need []*wxRoom
	for i := range out {
		if out[i].num == 0 {
			need = append(need, &out[i])
		}
	}
	slices.SortFunc(need, func(a, b *wxRoom) int { return cmp.Or(cmp.Compare(a.own, b.own), cmp.Compare(a.id, b.id)) })
	for _, r := range need {
		for i := uint32(0); i < wxStandIns; i++ {
			if n := wxStandIn + (r.own+i)%wxStandIns; !used[n] && !wxCode(p, n) {
				r.num, used[n] = n, true
				r.desc = wxLabel(name, r.id) // the number it is known by
				break
			}
		}
	}
	return slices.DeleteFunc(out, func(r wxRoom) bool { return r.num == 0 })
}

// wxModes are the codes of the modes that are set up, as rooms.
func (e *Engine) wxModes(p mode.DialPlan) []wxRoom {
	if !p.SwitchOn() {
		return nil
	}
	ready := map[string]bool{}
	for _, m := range e.Modes() {
		ready[m.Name] = m.Configured
	}
	e.mu.Lock()
	conns := slices.Clone(e.cfg.Connections)
	e.mu.Unlock()
	var out []wxRoom
	for _, m := range mode.PlanModesFor(conns) {
		if c := p.Code(m.Name); ready[m.Name] && c != 0 && c <= wxMaxRoom {
			out = append(out, wxRoom{num: c, own: c, name: m.Title, desc: "Mode"})
		}
	}
	return out
}

// wxRooms is the list of rooms: the favorites of the active mode in (nil for
// none), the modes for a radio that may switch, and the mode's own list.
func (e *Engine) wxRooms(in *instance, maySwitch bool) []wxRoom {
	p := e.DialPlan()
	var out []wxRoom
	if in != nil {
		out = e.wxFavorites(p, in.name)
	}
	taken := map[uint32]bool{}
	for _, r := range out {
		taken[r.num] = true
		if !r.dgid {
			taken[r.own] = true
		}
	}
	if maySwitch {
		out = append(out, e.wxModes(p)...)
	}
	if in == nil {
		return out
	}
	var list []DialRoom
	for _, t := range in.settings.Reflectors {
		list = append(list, DialRoom{ID: t.ID, Name: t.Name})
	}
	if e.o.Rooms != nil {
		list = append(list, e.o.Rooms(in.name)...)
	}
	// Letters of an M17 designator can share their digits with another's: the
	// number of such a room cannot be dialed.
	ids := map[uint32]string{}
	twice := map[uint32]bool{}
	id := func(t DialRoom) string {
		if in.name == mode.M17 && len(strings.Fields(t.ID)) == 1 {
			return t.ID + " A"
		}
		return t.ID
	}
	if in.name == mode.M17 {
		for _, t := range list {
			n := wxNumber(in.name, id(t))
			if o, ok := ids[n]; ok && !strings.EqualFold(o, id(t)) {
				twice[n] = true
			}
			ids[n] = id(t)
		}
	}
	title := e.wxTitle(in.name)
	for _, t := range list {
		r := wxRoom{id: id(t), name: t.Name, desc: t.Desc}
		r.num = wxNumber(in.name, r.id)
		if r.num == 0 || r.num > wxMaxRoom || taken[r.num] || twice[r.num] || wxCode(p, r.num) {
			continue
		}
		taken[r.num], r.own = true, r.num
		if r.name == "" {
			r.name = wxLabel(in.name, t.ID)
		}
		if r.desc == "" {
			r.desc = title
		}
		out = append(out, r)
	}
	return out
}

// wxList answers a list, search or category request.
func (e *Engine) wxList(r wiresx.Request) []byte {
	all := e.wxRooms(e.activeInstance(), e.wxMaySwitch(r.Source))
	switch r.Kind {
	case wiresx.Search:
		if text := strings.ToUpper(strings.TrimSpace(r.Text)); text != "" {
			all = slices.DeleteFunc(all, func(x wxRoom) bool { return !x.matches(text) })
		}
	case wiresx.Category:
		var got []wxRoom
		for _, id := range r.IDs {
			if i := slices.IndexFunc(all, func(x wxRoom) bool { return fmt.Sprintf("%05d", x.num) == id }); i >= 0 {
				got = append(got, all[i])
			}
		}
		all = got
	}
	all = all[:min(len(all), wiresx.MaxRooms)]
	var page []wiresx.Room
	for i := max(r.Start, 0); i < len(all) && len(page) < wiresx.PageLen; i++ {
		page = append(page, all[i].room())
	}
	e.log.Info(fmt.Sprintf("rf: Wires-X %s: %d rooms, %d sent", r.Kind, len(all), len(page)), "from", r.Source, "text", r.Text, "start", r.Start+1)
	return wiresx.ListReply(e.wxSeq(), e.wxNode(""), r.Kind == wiresx.Search, page, len(all))
}

// wxModeRoom is mode name as a room, under its code.
func (e *Engine) wxModeRoom(p mode.DialPlan, name string) wiresx.Room {
	r := wxRoom{num: p.Code(name), name: e.wxTitle(name), desc: "Mode"}
	if r.num > wxMaxRoom {
		r.num = 0
	}
	return r.room()
}

// wxTargetRoom is target t of mode name as a room: under the number a radio
// connects to it with, or the mode's code when it has none.
func (e *Engine) wxTargetRoom(name string, t *mode.Target) wiresx.Room {
	p := e.DialPlan()
	title := e.wxTitle(name)
	n, dgid := wxNumber(name, t.ID), 0
	if name == mode.YSF {
		_, dgid = mode.SplitDGID(t.ID)
	}
	if n != 0 {
		for _, f := range e.wxFavorites(p, name) {
			if f.own == n && f.dgid == (dgid != 0) && (!f.dgid || f.id == t.ID) {
				f.desc = title
				return f.room()
			}
		}
	}
	r := wxRoom{num: n, name: t.Name, desc: title}
	if r.name == "" && IsDMRNet(name) && e.o.TGName != nil {
		r.name = e.o.TGName(name, t.ID)
	}
	if r.name == "" {
		r.name = wxLabel(name, t.ID)
	}
	if n == 0 || n > wxMaxRoom || wxCode(p, n) {
		r.name = wxLabel(name, t.ID)
		r.num = 0
		if c := p.Code(name); c <= wxMaxRoom {
			r.num = c
		}
	}
	return r.room()
}

// wxLinkState is the state of the link to target id for a radio.
func wxLinkState(st mode.Status, id string) wiresx.State {
	s, ok := linkState(st, id)
	switch {
	case !ok, s == mode.StateIdle, s == mode.StateError, s == mode.StateReady && st.Error != "":
		return wiresx.NotLinked
	case s == mode.StateConnected:
		return wiresx.Linked
	}
	return wiresx.Busy
}

// wxFind answers Find node: what the node is linked to.
func (e *Engine) wxFind() []byte {
	in := e.activeInstance()
	if in == nil {
		return wiresx.FindReply(e.wxSeq(), e.wxNode("No mode"), wiresx.NotLinked, nil)
	}
	node := e.wxNode(e.wxTitle(in.name))
	e.mu.Lock()
	switched := e.wx.code == in.name && e.now().Before(e.wx.until)
	e.mu.Unlock()
	if switched || in.name == mode.EchoTest { // the Parrot has no targets
		r := e.wxModeRoom(e.DialPlan(), in.name)
		return wiresx.FindReply(e.wxSeq(), node, wiresx.Linked, &r)
	}
	st := in.m.Status()
	if st.Target == nil {
		return wiresx.FindReply(e.wxSeq(), node, wiresx.NotLinked, nil)
	}
	state := wxLinkState(st, st.Target.ID)
	if state == wiresx.NotLinked {
		return wiresx.FindReply(e.wxSeq(), node, state, nil)
	}
	r := e.wxTargetRoom(in.name, st.Target)
	return wiresx.FindReply(e.wxSeq(), node, state, &r)
}

// setWXCode remembers that a radio switched to mode name by its code; "" when
// it asked for something else since.
func (e *Engine) setWXCode(name string) {
	e.mu.Lock()
	e.wx.code, e.wx.until = name, e.now().Add(wxSwitched)
	e.mu.Unlock()
}

// wxConnect answers a connect to a room: a mode's code, the unlink code or a
// number of the active mode.
func (e *Engine) wxConnect(r wiresx.Request) []byte {
	refused := func(why string) []byte {
		e.log.Info("rf: Wires-X connect to "+r.Room+" refused: "+why, "from", r.Source)
		return wiresx.ConnectReply(e.wxSeq(), e.wxNode(""), nil)
	}
	v, err := strconv.ParseUint(r.Room, 10, 32)
	if err != nil || v == 0 {
		return refused("not a room number")
	}
	n, p := uint32(v), e.DialPlan()
	if name, ok := p.ModeOfCode(n); ok && p.SwitchOn() {
		if !e.wxMaySwitch(r.Source) {
			return refused("this callsign may not switch modes")
		}
		if err := e.wxSwitch(name); err != nil {
			return refused(err.Error())
		}
		e.log.Info(fmt.Sprintf("rf: mode switch to %s by Wires-X room %s", name, r.Room), "from", r.Source)
		room := e.wxModeRoom(p, name)
		if in := e.activeInstance(); in != nil && in.name == name {
			if t := in.m.Status().Target; t != nil {
				room.Desc = e.wxTargetRoom(name, t).Name
			}
		}
		return wiresx.ConnectReply(e.wxSeq(), e.wxNode(""), &room)
	}
	if n == p.Unlink() {
		return e.wxDisconnect(r)
	}
	e.setWXCode("")
	return e.wxLink(p, n, r, refused)
}

// wxSwitch makes mode name the active mode, as a switch from a DMR radio does.
func (e *Engine) wxSwitch(name string) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.activeModeName() != name {
		if err := e.selectLocked(e.ctx, name, nil, true); err != nil && e.activeModeName() != name {
			return err
		} else if err != nil {
			e.log.Warn(fmt.Sprintf("rf: mode switch to %s: %v", name, err))
		}
	}
	e.setWXCode(name)
	return nil
}

// wxTarget is the target of mode in with room number n.
func (e *Engine) wxTarget(p mode.DialPlan, in *instance, n uint32) (mode.Target, error) {
	for _, f := range e.wxFavorites(p, in.name) {
		if f.num != n {
			continue
		}
		if in.name != mode.M17 && !f.dgid {
			n = f.own
			break
		}
		// The number of an M17 module can stand for several reflectors, and
		// a DG-ID is not in the number; the favorite says which.
		if t, ok := in.settings.Reflector(f.id); ok {
			return t, nil
		}
		t := mode.Target{ID: f.id}
		if e.o.Reflectors != nil {
			if r, ok := e.o.Reflectors(in.name, f.id); ok {
				t = r
				t.ID = f.id
			}
		}
		return t, nil
	}
	return e.dialResolve(in, n)
}

// wxLink links the active mode to room number n and waits for the link. The
// answer is nil when the command was overtaken or the node stops.
func (e *Engine) wxLink(p mode.DialPlan, n uint32, r wiresx.Request, refused func(string) []byte) []byte {
	e.opMu.Lock()
	in := e.activeInstance()
	if in == nil {
		e.opMu.Unlock()
		return refused("no mode is active")
	}
	t, err := e.wxTarget(p, in, n)
	if err == nil {
		// A dynamic talkgroup is tuned again, which keeps it linked.
		if IsDMRNet(in.name) || wxLinkState(in.m.Status(), t.ID) != wiresx.Linked {
			err = e.selectLocked(e.ctx, in.name, &t, true)
		}
	}
	id := t.ID
	if now := in.m.Status().Target; now != nil {
		id = now.ID
	}
	e.opMu.Unlock()
	if err != nil {
		return refused(err.Error())
	}
	e.log.Info(fmt.Sprintf("rf: %s tuned to %s by Wires-X room %s", in.name, id, r.Room), "from", r.Source)
	deadline := time.Now().Add(linkWait)
	for {
		st := in.m.Status()
		switch wxLinkState(st, id) {
		case wiresx.Linked:
			to := mode.Target{ID: id, Name: t.Name}
			if to.Name == "" && st.Target != nil {
				to.Name = st.Target.Name
			}
			room := e.wxTargetRoom(in.name, &to)
			room.ID = r.Room // the radio checks that it is the one it asked for
			return wiresx.ConnectReply(e.wxSeq(), e.wxNode(""), &room)
		case wiresx.NotLinked:
			return refused(cmp.Or(st.Error, "the link failed"))
		}
		if time.Now().After(deadline) {
			return nil
		}
		select {
		case <-e.ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// wxDisconnect unlinks the active mode. A radio that asks for it with nothing
// linked gets the same answer.
func (e *Engine) wxDisconnect(r wiresx.Request) []byte {
	e.setWXCode("")
	in := e.activeInstance()
	if in != nil && in.m.Status().Target != nil {
		if err := e.Disconnect(e.ctx); err != nil {
			e.log.Warn(fmt.Sprintf("rf: unlink of %s by Wires-X failed: %v", in.name, err), "from", r.Source)
			return wiresx.ConnectReply(e.wxSeq(), e.wxNode(""), nil)
		}
		e.log.Info(fmt.Sprintf("rf: %s unlinked by Wires-X", in.name), "from", r.Source)
	}
	return wiresx.DisconnectReply(e.wxSeq(), e.wxNode(""))
}
