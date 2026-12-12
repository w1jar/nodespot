package mode

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Buffer sizes of the channels Base owns.
const (
	RecvBuffer  = 50 // one second of audio
	EventBuffer = 64
)

// Base holds what every mode keeps the same way: the Recv and Events
// channels and the State, Target, Detail, Error and Talker parts of Status.
// A mode embeds it and calls its setters; Base sends the matching events.
// The zero value is not usable: call Init.
type Base struct {
	name  string
	title string
	now   func() time.Time

	recv   chan audio.Frame
	events chan Event
	// overflow counts frames Deliver dropped because the queue was full.
	overflow atomic.Uint64
	// muted: the mode runs in the background (not the active mode), so
	// received audio is dropped (SetMuted).
	muted atomic.Bool

	mu sync.Mutex
	st Status
	// talkers is the current talker per slot (key 0 unless SetSlotTalkers),
	// lastKey the key of the one that started last.
	talkers  map[int]*Talker
	lastKey  int
	slotTalk bool
}

// Init prepares b for the named mode.
func (b *Base) Init(name, title string, now func() time.Time) {
	b.InitBuffer(name, title, now, RecvBuffer)
}

// InitBuffer is Init with a Recv queue of recv frames, for a mode whose
// network may send audio in bursts faster than real time (the EchoLink
// echo test plays a recording back): the queue holds a burst for the
// radio instead of dropping it.
func (b *Base) InitBuffer(name, title string, now func() time.Time, recv int) {
	if now == nil {
		now = time.Now
	}
	if recv <= 0 {
		recv = RecvBuffer
	}
	b.name, b.title, b.now = name, title, now
	b.recv = make(chan audio.Frame, recv)
	b.events = make(chan Event, EventBuffer)
	b.st = Status{Mode: name, Title: title, State: StateIdle, Since: now()}
}

// Name is the mode's name.
func (b *Base) Name() string { return b.name }

// Retitler is a mode whose title can change while it runs (a renamed DMR+
// connection).
type Retitler interface{ SetTitle(title string) }

// SetTitle changes the title the status shows.
func (b *Base) SetTitle(title string) {
	b.mu.Lock()
	b.title = title
	b.st.Title = title
	b.mu.Unlock()
}

// Recv carries network audio for the radio.
func (b *Base) Recv() <-chan audio.Frame { return b.recv }

// Events carries the mode's events.
func (b *Base) Events() <-chan Event { return b.events }

// Now is the mode's clock.
func (b *Base) Now() time.Time { return b.now() }

// Deliver queues one frame for the radio, dropping the oldest frame when
// the node is not keeping up. Dropped frames are counted (Overflow).
func (b *Base) Deliver(f audio.Frame) {
	if b.muted.Load() {
		return // in the background: nobody plays it
	}
	select {
	case b.recv <- f:
		return
	default:
	}
	select {
	case <-b.recv:
		b.overflow.Add(1)
	default:
	}
	select {
	case b.recv <- f:
	default:
		b.overflow.Add(1)
	}
}

// Overflow is how many frames Deliver has dropped because the queue for
// the radio was full, over the life of the mode.
func (b *Base) Overflow() uint64 { return b.overflow.Load() }

// Emit sends ev, filling Mode and At, dropping it when nobody reads.
func (b *Base) Emit(ev Event) {
	ev.Mode = b.name
	if ev.At.IsZero() {
		ev.At = b.now()
	}
	select {
	case b.events <- ev:
	default:
	}
}

// SetState records a state change. err may be "" (it clears the error,
// except for StateError which keeps the last one when err is "").
func (b *Base) SetState(s State, detail, err string) {
	b.mu.Lock()
	changed := b.st.State != s || b.st.Detail != detail || (err != "" && b.st.Error != err)
	if b.st.State != s {
		b.st.Since = b.now()
	}
	b.st.State = s
	b.st.Detail = detail
	if err != "" || s != StateError {
		b.st.Error = err
	}
	var tgt *Target
	if b.st.Target != nil {
		t := *b.st.Target
		tgt = &t
	}
	b.mu.Unlock()
	if changed {
		b.Emit(Event{Kind: EventState, State: s, Target: tgt, Text: detail, Err: err})
	}
	if err != "" {
		b.Emit(Event{Kind: EventError, Err: err})
	}
}

// SetNote records the status note ("" clears it) and tells the subscribers
// when it changed.
func (b *Base) SetNote(note string) {
	b.mu.Lock()
	changed := b.st.Note != note
	b.st.Note = note
	s, detail := b.st.State, b.st.Detail
	var tgt *Target
	if b.st.Target != nil {
		t := *b.st.Target
		tgt = &t
	}
	b.mu.Unlock()
	if changed {
		b.Emit(Event{Kind: EventState, State: s, Target: tgt, Text: detail})
	}
}

// SetTarget records the target (nil = none).
func (b *Base) SetTarget(t *Target) {
	b.mu.Lock()
	if t == nil {
		b.st.Target = nil
	} else {
		c := *t
		b.st.Target = &c
	}
	b.mu.Unlock()
}

// SetLinks records the far side's link or member list.
func (b *Base) SetLinks(l []string) {
	b.mu.Lock()
	b.st.Links = append([]string(nil), l...)
	b.mu.Unlock()
}

// SetScanNodes records the scan links (nil: none).
func (b *Base) SetScanNodes(l []ScanNode) {
	b.mu.Lock()
	b.st.Scan = append([]ScanNode(nil), l...)
	b.mu.Unlock()
}

// SetRegistration records the AllStar registration.
func (b *Base) SetRegistration(r *Registration) {
	b.mu.Lock()
	b.st.Registration = r
	b.mu.Unlock()
}

// SetRefusedOut records the last link refused while the AllStar registration
// was new (nil clears it).
func (b *Base) SetRefusedOut(r *RefusedOut) {
	b.mu.Lock()
	b.st.RefusedOut = r
	b.mu.Unlock()
}

// SetInbound records the incoming link listener's state (nil: turned off).
func (b *Base) SetInbound(in *Inbound) {
	b.mu.Lock()
	b.st.Inbound = in
	b.mu.Unlock()
}

// UpdateInbound changes the listener's state in place, if there is one.
func (b *Base) UpdateInbound(f func(*Inbound)) {
	b.mu.Lock()
	if b.st.Inbound != nil {
		in := *b.st.Inbound
		f(&in)
		b.st.Inbound = &in
	}
	b.mu.Unlock()
}

// SetLinkStats records the counters of the current link (nil clears them).
func (b *Base) SetLinkStats(l *LinkStats) {
	b.mu.Lock()
	b.st.Link = l
	b.mu.Unlock()
}

// SetLevels records the level report of the last recording (nil clears it).
func (b *Base) SetLevels(r *audio.Report) {
	b.mu.Lock()
	if r == nil {
		b.st.Levels = nil
	} else {
		c := *r
		c.Warnings = append([]string(nil), r.Warnings...)
		b.st.Levels = &c
	}
	b.mu.Unlock()
}

// SetSlotTalkers makes the talkers per slot (on) or one for the mode (off,
// the default). With it on, a talker is kept per Talker.Slot, so two calls
// on the two slots of a duplex hat show at once (Status.Talkers): a
// TalkStart replaces only the talker of its own slot, and TalkEndSlot ends
// one slot's talker.
func (b *Base) SetSlotTalkers(on bool) {
	b.mu.Lock()
	b.slotTalk = on
	b.mu.Unlock()
}

// talkKey is the key of t in talkers: its slot with slot talkers on, else 0.
func (b *Base) talkKey(slot int) int {
	if b.slotTalk && (slot == 1 || slot == 2) {
		return slot
	}
	return 0
}

// current is the talker shown as Status.Talker: the one that started last.
// Called with mu.
func (b *Base) current() *Talker {
	if t := b.talkers[b.lastKey]; t != nil {
		return t
	}
	var out *Talker
	for _, t := range b.talkers {
		if out == nil || t.Since.After(out.Since) {
			out = t
		}
	}
	return out
}

// TalkStart records that t started talking. A talker already marked (on
// t's slot, with slot talkers on) is ended first when it is someone else;
// the same talker only updates.
func (b *Base) TalkStart(t Talker) {
	if t.Since.IsZero() {
		t.Since = b.now()
	}
	b.mu.Lock()
	k := b.talkKey(t.Slot)
	prev := b.talkers[k]
	if prev != nil && prev.Callsign == t.Callsign && prev.ID == t.ID && prev.Target == t.Target {
		// Same talker: fill in details that arrived late.
		if t.Name != "" {
			prev.Name = t.Name
		}
		if t.Place != "" {
			prev.Place = t.Place
		}
		b.mu.Unlock()
		return
	}
	c := t
	if b.talkers == nil {
		b.talkers = map[int]*Talker{}
	}
	b.talkers[k] = &c
	b.lastKey = k
	b.mu.Unlock()
	if prev != nil {
		p := *prev
		b.Emit(Event{Kind: EventTalkEnd, Talker: &p})
	}
	e := t
	b.Emit(Event{Kind: EventTalkStart, Talker: &e})
}

// UpdateTalker fills in name and place of the current talker (EchoLink
// sends them after the audio starts). It emits a fresh TalkStart so the UI
// and last-heard list pick them up.
func (b *Base) UpdateTalker(callsign, name, place string) {
	b.mu.Lock()
	t := b.current()
	if t == nil || (callsign != "" && t.Callsign != callsign) {
		b.mu.Unlock()
		return
	}
	if t.Name == name && t.Place == place {
		b.mu.Unlock()
		return
	}
	if name != "" {
		t.Name = name
	}
	if place != "" {
		t.Place = place
	}
	c := *t
	b.mu.Unlock()
	b.Emit(Event{Kind: EventTalkStart, Talker: &c})
}

// TalkEnd records that the current talkers stopped (every slot's, with
// slot talkers on).
func (b *Base) TalkEnd() {
	b.mu.Lock()
	prev := b.talkers
	b.talkers = nil
	b.mu.Unlock()
	for _, k := range []int{0, 1, 2} {
		if t := prev[k]; t != nil {
			b.Emit(Event{Kind: EventTalkEnd, Talker: t})
		}
	}
}

// TalkEndSlot records that the talker of slot stopped. With slot talkers
// off it is TalkEnd.
func (b *Base) TalkEndSlot(slot int) {
	b.mu.Lock()
	k := b.talkKey(slot)
	prev := b.talkers[k]
	delete(b.talkers, k)
	b.mu.Unlock()
	if prev != nil {
		b.Emit(Event{Kind: EventTalkEnd, Talker: prev})
	}
}

// Talker returns the current talker, or nil.
func (b *Base) Talker() *Talker {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.current()
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// SlotTalker returns the current talker of slot (slot talkers on), or nil.
func (b *Base) SlotTalker(slot int) *Talker {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.talkers[b.talkKey(slot)]
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// Talking reports whether someone is talking.
func (b *Base) Talking() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.talkers) > 0
}

// State returns the current state.
func (b *Base) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st.State
}

// Status returns a snapshot.
func (b *Base) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.st
	if st.Target != nil {
		t := *st.Target
		st.Target = &t
	}
	if t := b.current(); t != nil {
		c := *t
		st.Talker = &c
	}
	if b.slotTalk && len(b.talkers) > 0 {
		for _, k := range []int{0, 1, 2} {
			if t := b.talkers[k]; t != nil {
				st.Talkers = append(st.Talkers, *t)
			}
		}
	}
	if st.Registration != nil {
		r := *st.Registration
		st.Registration = &r
	}
	if st.Link != nil {
		l := *st.Link
		st.Link = &l
	}
	if st.Inbound != nil {
		in := *st.Inbound
		if in.LastRefused != nil {
			r := *in.LastRefused
			in.LastRefused = &r
		}
		st.Inbound = &in
	}
	st.Links = append([]string(nil), st.Links...)
	if st.Scan != nil {
		st.Scan = append([]ScanNode(nil), st.Scan...)
	}
	if st.Levels != nil {
		r := *st.Levels
		r.Warnings = append([]string(nil), r.Warnings...)
		st.Levels = &r
	}
	return st
}

// SetMuted puts the mode in the background (on) or brings it back: while
// muted, received audio is dropped (Deliver) and talk events still come.
// Queued audio is dropped either way, so nothing from before the change
// plays after it.
func (b *Base) SetMuted(on bool) {
	b.muted.Store(on)
	b.Flush()
}

// Muted reports whether the mode runs in the background (SetMuted).
func (b *Base) Muted() bool { return b.muted.Load() }

// Flush drops queued audio (after a disconnect).
func (b *Base) Flush() {
	for {
		select {
		case <-b.recv:
		default:
			return
		}
	}
}
