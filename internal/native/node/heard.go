package node

import (
	"slices"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// HeardMax is how many calls the last-heard list keeps.
const HeardMax = 200

// heardLog is the last-heard list, newest first, in one format for every
// mode. A call that is still going has a zero End.
type heardLog struct {
	mu    sync.Mutex
	calls []mode.Heard // oldest first
}

// start records that t started talking on m.
func (h *heardLog) start(m string, t mode.Talker) { h.startSlot(m, -1, t) }

// startSlot is start for a mode with a call per slot: slot (1 or 2) ends
// only the open call on that slot; -1 ends m's open call whatever its slot.
func (h *heardLog) startSlot(m string, slot int, t mode.Talker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.open(m, slot); i >= 0 {
		c := &h.calls[i]
		if c.Callsign == t.Callsign && c.ID == t.ID {
			// The same talker again (an update): refresh the details.
			c.Name, c.Place, c.Target, c.Via, c.Slot = t.Name, t.Place, t.Target, t.Via, t.Slot
			return
		}
		h.finish(i, t.Since)
	}
	h.calls = append(h.calls, mode.Heard{
		Mode: m, Callsign: t.Callsign, Name: t.Name, Place: t.Place,
		ID: t.ID, Target: t.Target, Via: t.Via, Slot: t.Slot, Start: t.Since,
	})
	if len(h.calls) > HeardMax {
		h.calls = append([]mode.Heard(nil), h.calls[len(h.calls)-HeardMax:]...)
	}
}

// update replaces the details of m's call that started at start.
func (h *heardLog) update(m string, start time.Time, t mode.Talker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		c := &h.calls[i]
		if c.Mode == m && c.Start.Equal(start) {
			c.Callsign, c.Name, c.Place, c.Target, c.ID = t.Callsign, t.Name, t.Place, t.Target, t.ID
			return
		}
	}
}

// endAt closes m's open call that started at start.
func (h *heardLog) endAt(m string, start, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if c := h.calls[i]; c.Mode == m && c.End.IsZero() && c.Start.Equal(start) {
			h.finish(i, at)
			return
		}
	}
}

// add lists a finished call, in start order.
func (h *heardLog) add(c mode.Heard) {
	h.mu.Lock()
	defer h.mu.Unlock()
	i := len(h.calls)
	for i > 0 && h.calls[i-1].Start.After(c.Start) {
		i--
	}
	h.calls = slices.Insert(h.calls, i, c)
	if len(h.calls) > HeardMax {
		h.calls = append([]mode.Heard(nil), h.calls[len(h.calls)-HeardMax:]...)
	}
}

// end closes m's open calls.
func (h *heardLog) end(m string, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := h.open(m, -1); i >= 0; i = h.open(m, -1) {
		h.finish(i, at)
	}
}

// endSlot closes m's open call on slot (any slot with -1).
func (h *heardLog) endSlot(m string, slot int, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.open(m, slot); i >= 0 {
		h.finish(i, at)
	}
}

// dropOpen removes m's open call on slot (any slot with -1) when t is its
// talker: a call that is listed again from another start.
func (h *heardLog) dropOpen(m string, slot int, t mode.Talker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.open(m, slot); i >= 0 && h.calls[i].Callsign == t.Callsign && h.calls[i].ID == t.ID {
		h.calls = slices.Delete(h.calls, i, i+1)
	}
}

// open is the index of m's newest open call on slot (any slot with -1).
func (h *heardLog) open(m string, slot int) int {
	for i := len(h.calls) - 1; i >= 0; i-- {
		if h.calls[i].Mode == m && h.calls[i].End.IsZero() && (slot < 0 || h.calls[i].Slot == slot) {
			return i
		}
	}
	return -1
}

func (h *heardLog) finish(i int, at time.Time) {
	c := &h.calls[i]
	if at.Before(c.Start) {
		at = c.Start
	}
	c.End = at
	c.Duration = at.Sub(c.Start)
}

// setRF gives the RF call of DMR ID src that began at since its quality q,
// and returns the row. The row is the newest call via RF from src that
// began within rfMatch of since (the mode lists it a moment after the hat
// decoded it).
func (h *heardLog) setRF(src uint32, since time.Time, q radio.RFQuality) (mode.Heard, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		c := &h.calls[i]
		d := c.Start.Sub(since)
		if c.Via != "rf" || c.ID != src || d < -rfMatch || d > rfMatch {
			continue
		}
		ber, loss := q.BER, q.Loss
		c.BER, c.Loss = &ber, &loss
		return *c, true
	}
	return mode.Heard{}, false
}

// rfMatch is how far apart the hat's start of a call and its row may be.
const rfMatch = 3 * time.Second

// list returns up to n calls, newest first (all when n <= 0).
func (h *heardLog) list(n int) []mode.Heard {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n <= 0 || n > len(h.calls) {
		n = len(h.calls)
	}
	out := make([]mode.Heard, 0, n)
	for i := len(h.calls) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, h.calls[i])
	}
	return out
}

// EventKind says what a node Event reports.
type EventKind string

// Node event kinds.
const (
	EventMode EventKind = "mode" // Mode carries an event from a mode
	EventPTT  EventKind = "ptt"  // On: the transmitter keyed or unkeyed
	EventCOS  EventKind = "cos"  // On: a local signal opened or closed the squelch
	// EventRx: On: a local transmission started or stopped going to the
	// active mode (Status.Radio.RxActive).
	EventRx EventKind = "rx"
	// EventNotLinked: On: the local transmission started or stopped going
	// nowhere, with nothing linked (Status.Radio.RxNotLinked).
	EventNotLinked EventKind = "notlinked"
	EventSelect    EventKind = "select" // Text: the active mode changed (empty: idle)
	EventID        EventKind = "id"     // Text: the station ID started (why)
	EventConfig    EventKind = "config" // the config was saved or reloaded
	EventLog       EventKind = "log"    // Text: a problem worth showing
	// EventTone: On: the transmit test tone started or ended (TestTone).
	EventTone EventKind = "tone"
	// EventLevel: a DMR radio on a hat finished a transmission that was
	// measured (Status.Radio.LastRx, HatTrend); the status is worth re-reading.
	EventLevel EventKind = "level"
	// EventHeard: Heard is a network call that never reached the radio (the
	// slot was busy, or it had no audio: Heard.NoAudio), now in the last-heard
	// list.
	EventHeard EventKind = "heard"
	// EventTGIF: the TGIF statics card changed (a read finished, or a lock or
	// unlock answered); the card is worth reading again.
	EventTGIF EventKind = "tgif"
	// EventModem: the MMDVM hat's modem state changed (Text: the new
	// Status.Radio.Modem); the status is worth re-reading.
	EventModem EventKind = "modem"
	// EventRFQuality: the quality of an RF call on the MMDVM hat changed
	// (Status.Radio.RFQuality, once a second during the call), or, with
	// Text "call", a call ended and its row in the last-heard list has its
	// BER and loss.
	EventRFQuality EventKind = "rfquality"
	// EventVocoder: the AMBE chip went down or up or was set up, or its pin moved or was
	// released (Status.Vocoder); the status is worth re-reading.
	EventVocoder EventKind = "vocoder"
)

// Event is what a control subscriber receives.
type Event struct {
	Kind EventKind   `json:"kind"`
	At   time.Time   `json:"at"`
	Mode *mode.Event `json:"mode,omitempty"`
	// Background: Mode (or Heard) is from a mode running in the background,
	// not the active mode: its call is not on the air.
	Background bool  `json:"background,omitempty"`
	On         *bool `json:"on,omitempty"`
	// Heard is the call of EventHeard.
	Heard *mode.Heard `json:"heard,omitempty"`
	Text  string      `json:"text,omitempty"`
}

// hub fans events out to subscribers. A slow subscriber loses events
// rather than holding the node up.
type hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func (h *hub) subscribe() chan Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	c := make(chan Event, 128)
	h.subs[c] = struct{}{}
	return c
}

func (h *hub) unsubscribe(c chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, c)
}

func (h *hub) publish(ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- ev:
		default:
		}
	}
}
