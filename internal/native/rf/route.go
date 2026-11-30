package rf

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/xmode"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Reserved numbers of a slot's routing (Route).
const (
	DefaultReflectorTG = 7    // a call to it goes to the reflector chosen in the UI
	DefaultDialPrefix  = 7    // prefix + a 5-digit reflector number links that reflector
	DefaultUnlinkTG    = 4000 // a call to it unlinks the reflector
	DefaultStick       = 15 * time.Second
	EchoTG             = 9990 // the echo test (Parrot): always the DMR network's
	// DialDigits is how many digits of a dialed talkgroup are the
	// reflector number: prefix 7 and reflector 12345 dial TG 712345.
	DialDigits = 5
	dialBase   = 100000
)

// Routing errors.
var (
	ErrNoReflector = errors.New("rf: no reflector is chosen for this slot")
	ErrSlotBusy    = errors.New("rf: the network is carrying a call from the other slot")
)

// Route says where the calls of one slot go: to a DMR network, to a YSF or
// NXDN reflector, or to both, split by talkgroup (see Router).
type Route struct {
	Slot int
	// Net is the slot's DMR network; nil on a slot that sends every call
	// to the reflector.
	Net mode.FrameMode
	// Refl is the YSF or NXDN mode the slot reaches reflectors through,
	// nil when it has none.
	Refl mode.FrameMode
	// Reflector is the reflector chosen in the UI (its number): a call to
	// ReflectorTG links it, and a reflector slot links it at start.
	Reflector string
	// ReflectorTG, DialPrefix and UnlinkTG are the reserved talkgroups of
	// a DMR network slot; 0 turns one off.
	ReflectorTG, DialPrefix, UnlinkTG uint32
	// Stick is how long the slot stays with the source of its last frame
	// (default DefaultStick).
	Stick time.Duration
	// Link links Refl to a reflector number ("12345"), Unlink drops the
	// link. Both are needed with Refl.
	Link   func(ref string) error
	Unlink func() error
	// CallOf names a DMR ID's callsign ("" unknown), for a call to a
	// reflector; IDOf is the reverse, for a reflector call sent to the
	// radio (0 unknown: StationID is used).
	CallOf    func(id uint32) string
	IDOf      func(call string) uint32
	StationID uint32
	Now       func() time.Time
	Logger    *slog.Logger
}

type source int

const (
	srcNone source = iota
	srcNet
	srcRefl
)

type inCall struct {
	in, out uint64
	drop    bool
}

// Router is the mode.FrameMode linked to one slot. It sends each RF call
// to the slot's DMR network or reflector by its talkgroup, links and
// unlinks reflectors from the radio, and merges the calls of both into one
// stream for the slot. The first call takes the slot: while the slot is
// owned (until Stick after its last frame, RF or network), calls from the
// other source are dropped, counted and logged. An RF key-up always takes
// the slot for the source it goes to.
//
// The mode.Mode methods (Name, Status, Connect...) are those of the slot's
// DMR network, or of the reflector mode on a reflector slot.
type Router struct {
	mode.FrameMode
	r   Route
	log *slog.Logger
	out chan mode.FrameEvent

	mu      sync.Mutex
	on      bool
	stop    chan struct{}
	done    chan struct{}
	ids     uint64
	owner   source
	until   time.Time
	linkTG  uint32
	tx      mode.FrameMode
	calls   [3]inCall
	dropped uint64
	lost    uint64
	last    string
	lastAt  time.Time
}

// NewRouter returns the router of r. r.Net or r.Refl must be set.
func NewRouter(r Route) *Router {
	if r.Stick <= 0 {
		r.Stick = DefaultStick
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.Logger == nil {
		r.Logger = slog.New(slog.DiscardHandler)
	}
	primary := r.Net
	if primary == nil {
		primary = r.Refl
	}
	return &Router{FrameMode: primary, r: r, log: r.Logger, out: make(chan mode.FrameEvent, 512)}
}

// Route is the routing the router was built with.
func (r *Router) Route() Route { return r.r }

// RecvFrames carries the calls of both sources, as one stream.
func (r *Router) RecvFrames() <-chan mode.FrameEvent { return r.out }

// SetFrames switches the slot's modes to coded frames and starts merging
// their calls (on), or stops.
func (r *Router) SetFrames(on bool) {
	r.mu.Lock()
	if r.on == on {
		r.mu.Unlock()
		return
	}
	r.on = on
	if !on {
		stop, done := r.stop, r.done
		r.mu.Unlock()
		close(stop)
		<-done
		for _, m := range r.modes() {
			m.SetFrames(false)
		}
		return
	}
	r.stop, r.done = make(chan struct{}), make(chan struct{})
	stop, done := r.stop, r.done
	r.mu.Unlock()
	var chans [3]<-chan mode.FrameEvent
	if r.r.Net != nil {
		r.r.Net.SetFrames(true)
		chans[srcNet] = r.r.Net.RecvFrames()
		drain(chans[srcNet])
	}
	if r.r.Refl != nil {
		r.r.Refl.SetFrames(true)
		chans[srcRefl] = r.r.Refl.RecvFrames()
		drain(chans[srcRefl])
	}
	go r.merge(chans, stop, done)
}

func (r *Router) modes() []mode.FrameMode {
	var out []mode.FrameMode
	for _, m := range []mode.FrameMode{r.r.Net, r.r.Refl} {
		if m != nil {
			out = append(out, m)
		}
	}
	return out
}

func (r *Router) merge(chans [3]<-chan mode.FrameEvent, stop, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case ev := <-chans[srcNet]:
			r.fromNet(srcNet, ev)
		case ev := <-chans[srcRefl]:
			r.fromNet(srcRefl, ev)
		}
	}
}

func (r *Router) name(s source) string {
	switch {
	case s == srcNet && r.r.Net != nil:
		return r.r.Net.Name()
	case s == srcRefl && r.r.Refl != nil:
		return r.r.Refl.Name()
	}
	return ""
}

func (r *Router) owned(now time.Time) bool { return r.owner != srcNone && now.Before(r.until) }

// fromNet handles one event of a network: kept, renumbered and passed to
// the slot, or dropped because the slot is the other source's.
func (r *Router) fromNet(src source, ev mode.FrameEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.r.Now()
	c := &r.calls[src]
	switch ev.Kind {
	case mode.FrameHeader:
		if r.owned(now) && r.owner != src {
			*c = inCall{in: ev.Call, drop: true}
			r.dropped++
			r.last = r.name(src) + " call from " + ev.Header.Callsign() + " dropped: slot " +
				strconv.Itoa(r.r.Slot) + " is with " + r.name(r.owner)
			r.lastAt = now
			r.log.Info("rf: "+r.last, "slot", r.r.Slot, "src", ev.Header.SrcID, "until", r.until)
			return
		}
		h := ev.Header
		if src == srcRefl {
			id := uint32(0)
			if r.r.IDOf != nil {
				id = r.r.IDOf(h.Src)
			}
			if id == 0 {
				id = r.r.StationID
			}
			h = xmode.FromReflector(h, id, r.reflTG(), r.r.Slot)
		}
		r.owner, r.until = src, now.Add(r.r.Stick)
		r.ids++
		*c = inCall{in: ev.Call, out: r.ids}
		h.Call = r.ids
		r.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: r.ids, Header: h})
	case mode.FrameVoice:
		if ev.Call != c.in || c.drop || c.out == 0 {
			return
		}
		if r.owner == src {
			r.until = now.Add(r.r.Stick)
		}
		f := ev.Frame
		f.Call = c.out
		r.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: c.out, Frame: f})
	case mode.FrameEnd:
		if ev.Call != c.in {
			return
		}
		if !c.drop && c.out != 0 {
			r.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: c.out})
		}
		*c = inCall{}
	}
}

func (r *Router) push(ev mode.FrameEvent) {
	select {
	case r.out <- ev:
	default:
		r.lost++
		if r.lost == 1 || r.lost%100 == 0 {
			r.log.Warn("rf: slot queue full, network frames lost", "slot", r.r.Slot, "lost", r.lost)
		}
	}
}

// reflTG is the talkgroup a reflector call goes to the radio on: the one
// the radio linked the reflector with, else the UI's reflector talkgroup.
func (r *Router) reflTG() uint32 {
	switch {
	case r.linkTG != 0:
		return r.linkTG
	case r.r.ReflectorTG != 0:
		return r.r.ReflectorTG
	}
	return DefaultReflectorTG
}

// Linked is the reflector the slot's reflector mode is linked to, or "".
func (r *Router) Linked() string {
	if r.r.Refl == nil {
		return ""
	}
	if t := r.r.Refl.Status().Target; t != nil {
		return t.ID
	}
	return ""
}

func sameRef(a, b string) bool {
	a, b = strings.TrimLeft(strings.TrimSpace(a), "0"), strings.TrimLeft(strings.TrimSpace(b), "0")
	return a != "" && strings.EqualFold(a, b)
}

// Dial is the talkgroup that links reflector ref from a radio with the
// given prefix: prefix 7 and reflector 12345 give 712345, reflector 10 gives
// 700010. ok is false when ref is not a number of up to five digits or the
// talkgroup would not fit in 24 bits.
func Dial(prefix uint32, ref string) (tg uint32, ok bool) {
	n, err := strconv.ParseUint(strings.TrimSpace(ref), 10, 32)
	if err != nil || n == 0 || n >= dialBase || prefix == 0 {
		return 0, false
	}
	tg64 := uint64(prefix)*dialBase + n
	return uint32(tg64), tg64 <= 0xFFFFFF
}

// Dialed is the reflector number a talkgroup dials with prefix, or "".
func Dialed(prefix, tg uint32) string {
	if prefix == 0 || tg/dialBase != prefix || tg%dialBase == 0 {
		return ""
	}
	return strconv.Itoa(int(tg % dialBase))
}

type plan struct {
	to      source
	link    string
	unlink  bool
	linkTG  uint32
	consume bool
	err     error
}

// plan decides where an RF call goes. Called with r.mu held.
func (r *Router) plan(h network.CallHeader) plan {
	rt := r.r
	if rt.Refl == nil {
		return plan{to: srcNet}
	}
	linked := r.Linked()
	unlinkCall := rt.UnlinkTG != 0 && h.TG == rt.UnlinkTG && !h.Private
	if rt.Net == nil {
		// A reflector slot: every call goes to the reflector.
		switch {
		case unlinkCall:
			return plan{unlink: linked != "", consume: true}
		case linked == "" && rt.Reflector != "":
			return plan{to: srcRefl, link: rt.Reflector}
		}
		return plan{to: srcRefl}
	}
	switch {
	case h.Private || h.TG == EchoTG:
		// The echo test and private calls (a network's status and control
		// numbers) are the network's.
		return plan{to: srcNet}
	case rt.ReflectorTG != 0 && h.TG == rt.ReflectorTG:
		ref := rt.Reflector
		if ref == "" {
			ref = linked
		}
		if ref == "" {
			return plan{err: ErrNoReflector}
		}
		p := plan{to: srcRefl, linkTG: rt.ReflectorTG}
		if !sameRef(ref, linked) {
			p.link = ref
		}
		return p
	case Dialed(rt.DialPrefix, h.TG) != "":
		ref := Dialed(rt.DialPrefix, h.TG)
		p := plan{to: srcRefl, linkTG: h.TG}
		if !sameRef(ref, linked) {
			p.link = ref
		}
		return p
	case unlinkCall && linked != "":
		return plan{unlink: true, consume: true}
	case linked != "" && r.linkTG != 0 && h.TG == r.linkTG:
		return plan{to: srcRefl, linkTG: r.linkTG}
	}
	return plan{to: srcNet}
}

// SendHeader starts an RF call on the source its talkgroup picks (see
// Router). A call to the unlink talkgroup while a reflector is linked
// unlinks it and is consumed.
func (r *Router) SendHeader(h network.CallHeader) error {
	r.mu.Lock()
	p := r.plan(h)
	r.mu.Unlock()
	if p.err != nil {
		r.log.Info("rf: RF call to the reflector talkgroup not passed on: no reflector is chosen", "slot", r.r.Slot, "tg", h.TG)
		return p.err
	}
	if p.unlink {
		r.log.Info("rf: reflector unlinked from RF", "slot", r.r.Slot, "reflector", r.Linked(), "tg", h.TG)
		if r.r.Unlink != nil {
			if err := r.r.Unlink(); err != nil {
				return err
			}
		}
		r.mu.Lock()
		r.linkTG = 0
		r.mu.Unlock()
	}
	if p.link != "" {
		r.log.Info("rf: reflector linked from RF", "slot", r.r.Slot, "reflector", p.link, "tg", h.TG)
		if r.r.Link == nil {
			return ErrNoReflector
		}
		if err := r.r.Link(p.link); err != nil {
			return err
		}
	}
	if p.consume {
		return mode.ErrCallConsumed
	}
	r.mu.Lock()
	now := r.r.Now()
	if p.linkTG != 0 {
		r.linkTG = p.linkTG
	}
	m := r.r.Net
	hh := h
	if p.to == srcRefl {
		m = r.r.Refl
		call := ""
		if r.r.CallOf != nil {
			call = r.r.CallOf(h.SrcID)
		}
		hh = xmode.ToReflector(h, call)
	}
	if r.owned(now) && r.owner != p.to {
		r.log.Info("rf: RF call takes the slot", "slot", r.r.Slot, "from", r.name(r.owner), "to", r.name(p.to))
	}
	r.owner, r.until, r.tx = p.to, now.Add(r.r.Stick), m
	r.mu.Unlock()
	err := m.SendHeader(hh)
	if err != nil {
		r.mu.Lock()
		r.tx = nil
		r.mu.Unlock()
	}
	return err
}

// SendFrame passes an RF frame to the source the call went to.
func (r *Router) SendFrame(f network.VoiceFrame) error {
	r.mu.Lock()
	m := r.tx
	if m != nil {
		r.until = r.r.Now().Add(r.r.Stick)
	}
	r.mu.Unlock()
	if m == nil {
		return ErrNoFrames
	}
	return m.SendFrame(f)
}

// EndFrames ends the RF call.
func (r *Router) EndFrames() error {
	r.mu.Lock()
	m := r.tx
	r.tx = nil
	r.mu.Unlock()
	if m == nil {
		return nil
	}
	return m.EndFrames()
}

// RouteStatus is a snapshot of a router, for the modem card.
type RouteStatus struct {
	Slot int `json:"slot"`
	// Owner is the mode the slot is with now, "" when it is free; Until is
	// when it is free again (with no further frames).
	Owner string    `json:"owner,omitempty"`
	Until time.Time `json:"until,omitempty"`
	// Reflector is the linked reflector, ReflectorMode its mode, LinkTG
	// the talkgroup reflector calls go to the radio on.
	Reflector     string `json:"reflector,omitempty"`
	ReflectorMode string `json:"reflectorMode,omitempty"`
	LinkTG        uint32 `json:"linkTg,omitempty"`
	// Dropped counts network calls dropped because the slot was the other
	// source's; LastDrop says what the last one was.
	Dropped    uint64    `json:"dropped"`
	LastDrop   string    `json:"lastDrop,omitempty"`
	LastDropAt time.Time `json:"lastDropAt,omitempty"`
	// Lost counts network frames lost to a full queue.
	Lost uint64 `json:"lost"`
}

// RouteStatus reports the router.
func (r *Router) RouteStatus() RouteStatus {
	linked := r.Linked()
	r.mu.Lock()
	defer r.mu.Unlock()
	st := RouteStatus{Slot: r.r.Slot, Reflector: linked, Dropped: r.dropped, LastDrop: r.last, LastDropAt: r.lastAt, Lost: r.lost}
	if r.r.Refl != nil {
		st.ReflectorMode = r.r.Refl.Name()
		if linked != "" {
			st.LinkTG = r.reflTG()
		}
	}
	if now := r.r.Now(); r.owned(now) {
		st.Owner, st.Until = r.name(r.owner), r.until
	}
	return st
}

// ---- one network on both slots ----

// shared is a DMR network that runs on both slots of the radio: one
// connection whose calls are split by slot.
type shared struct {
	m     mode.FrameMode
	mu    sync.Mutex
	views []*slotView
	refs  int
	stop  chan struct{}
	done  chan struct{}
	calls map[uint64]*slotView
	tx    *slotView
}

// slotView is one slot's side of a shared network.
type slotView struct {
	mode.FrameMode
	s    *shared
	slot int
	on   bool
	out  chan mode.FrameEvent
}

// Share splits m, a DMR network that runs on both slots (Env.RFBothSlots),
// into one FrameMode per slot. Network calls go to the slot they arrive on
// (a network that sends no slot, BrandMeister's, uses the last one); an RF
// call goes out on its own slot. The network carries one RF call at a time:
// while one slot's call is up, the other slot's is refused with ErrSlotBusy.
func Share(m mode.FrameMode, slots []int) []mode.FrameMode {
	s := &shared{m: m, calls: map[uint64]*slotView{}}
	out := make([]mode.FrameMode, len(slots))
	for i, n := range slots {
		v := &slotView{FrameMode: m, s: s, slot: n, out: make(chan mode.FrameEvent, 512)}
		s.views = append(s.views, v)
		out[i] = v
	}
	return out
}

func (v *slotView) RecvFrames() <-chan mode.FrameEvent { return v.out }

func (v *slotView) SetFrames(on bool) {
	s := v.s
	s.mu.Lock()
	if v.on == on {
		s.mu.Unlock()
		return
	}
	v.on = on
	if on {
		s.refs++
		if s.refs == 1 {
			s.stop, s.done = make(chan struct{}), make(chan struct{})
			stop, done := s.stop, s.done
			s.mu.Unlock()
			s.m.SetFrames(true)
			drain(s.m.RecvFrames())
			go s.demux(stop, done)
			return
		}
		s.mu.Unlock()
		return
	}
	s.refs--
	if s.tx == v {
		s.tx = nil
	}
	if s.refs > 0 {
		s.mu.Unlock()
		return
	}
	stop, done := s.stop, s.done
	s.mu.Unlock()
	close(stop)
	<-done
	s.m.SetFrames(false)
}

func (s *shared) view(slot int) *slotView {
	for _, v := range s.views {
		if v.slot == slot {
			return v
		}
	}
	return s.views[len(s.views)-1]
}

func (s *shared) demux(stop, done chan struct{}) {
	defer close(done)
	ch := s.m.RecvFrames()
	for {
		select {
		case <-stop:
			return
		case ev := <-ch:
			s.mu.Lock()
			var v *slotView
			switch ev.Kind {
			case mode.FrameHeader:
				v = s.view(ev.Header.Slot)
				s.calls[ev.Call] = v
			case mode.FrameVoice:
				v = s.calls[ev.Call]
			case mode.FrameEnd:
				v = s.calls[ev.Call]
				delete(s.calls, ev.Call)
			}
			if v != nil && v.on {
				select {
				case v.out <- ev:
				default:
				}
			}
			s.mu.Unlock()
		}
	}
}

func (v *slotView) SendHeader(h network.CallHeader) error {
	s := v.s
	s.mu.Lock()
	if s.tx != nil && s.tx != v {
		s.mu.Unlock()
		return ErrSlotBusy
	}
	s.tx = v
	s.mu.Unlock()
	h.Slot = v.slot
	err := s.m.SendHeader(h)
	if err != nil {
		s.mu.Lock()
		if s.tx == v {
			s.tx = nil
		}
		s.mu.Unlock()
	}
	return err
}

func (v *slotView) SendFrame(f network.VoiceFrame) error {
	s := v.s
	s.mu.Lock()
	mine := s.tx == v
	s.mu.Unlock()
	if !mine {
		return ErrSlotBusy
	}
	return s.m.SendFrame(f)
}

func (v *slotView) EndFrames() error {
	s := v.s
	s.mu.Lock()
	mine := s.tx == v
	if mine {
		s.tx = nil
	}
	s.mu.Unlock()
	if !mine {
		return nil
	}
	return s.m.EndFrames()
}
