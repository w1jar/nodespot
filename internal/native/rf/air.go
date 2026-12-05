package rf

import (
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// AirKind says what an AirEvent reports.
type AirKind int

// Air event kinds.
const (
	// AirOn: the network call's first burst is on the air.
	AirOn AirKind = iota + 1
	// AirOff: the call has finished playing on the air (its terminator has
	// played out of the radio's buffer).
	AirOff
	// AirDrift: Drift is how far the call's audio plays behind the network
	// now (a test readout; only from a radio that reports its air).
	AirDrift
	// AirSilent: a followed call ended with no speech frame: it never keyed
	// the radio (shown as "no audio").
	AirSilent
	// AirSkip: the call will never be on the air (the slot was busy, a loop,
	// the radio refused it, or the radio's own call took the slot).
	AirSkip
)

// AirEvent reports what happened on the air to one network call of a slot.
type AirEvent struct {
	Kind AirKind
	Slot int
	// Mode is the name of the mode the call came from, Hdr its header as the
	// network sent it.
	Mode string
	Hdr  network.CallHeader
	At   time.Time
	// Drift is how far the audio plays behind the network (AirOn, AirDrift;
	// 0 when unknown).
	Drift time.Duration
}

// airCall is a transmission the radio reports on, by its call id.
type airCall struct {
	slot  int
	mode  string
	hdr   network.CallHeader
	since time.Time
}

// airState is the endpoint's air reporting. It has its own lock: a radio
// reports from its own goroutine, and the handler is called without the
// endpoint's lock when the radio reports.
type airState struct {
	mu    sync.Mutex
	fn    func(AirEvent)
	radio bool // the radio reports its own air (radio.AirReporter)
	calls map[uint64]airCall
}

// SetAirHandler sets f to be told when the network calls sent to the radio are
// on the air and when they have finished playing (see AirEvent). With a radio
// that knows its own playout (radio.AirReporter, the MMDVM driver on DMR)
// the events follow what it plays: AirOn when the first burst goes on the air
// behind what the radio's buffer already holds, AirOff when the terminator has
// played out, and AirDrift with how far the air is behind the network. With
// any other radio AirOn is when the transmission starts and AirOff when it
// ends. f may be called from the endpoint's loop with its lock held, or from
// the radio's goroutine: it must return at once and never call the endpoint.
// A nil f removes it.
func (e *Endpoint) SetAirHandler(f func(AirEvent)) {
	e.air.mu.Lock()
	e.air.fn = f
	e.air.mu.Unlock()
}

// ReportsAir reports whether the endpoint sends network calls to the radio at
// all (not a receive-only endpoint), so SetAirHandler events will come.
func (e *Endpoint) ReportsAir() bool { return !e.cfg.ReceiveOnly }

// initAir hooks the radio's own air reports, when it has them.
func (e *Endpoint) initAir() {
	ar, ok := e.r.(radio.AirReporter)
	if !ok || !ar.ReportsAir() {
		return
	}
	e.air.radio = true
	e.air.calls = map[uint64]airCall{}
	ar.SetAirFunc(e.onRadioAir)
}

func (s *slot) modeName() string {
	if s.m == nil {
		return ""
	}
	return s.m.Name()
}

// airEmit passes ev to the handler.
func (e *Endpoint) airEmit(ev AirEvent) {
	e.air.mu.Lock()
	f := e.air.fn
	e.air.mu.Unlock()
	if f != nil {
		f(ev)
	}
}

// airSkip reports a network call that will not be on the air.
func (e *Endpoint) airSkip(s *slot, h network.CallHeader, now time.Time) {
	e.airEmit(AirEvent{Kind: AirSkip, Slot: s.n, Mode: s.modeName(), Hdr: h, At: now})
}

// airStart is called when the slot's network transmission (s.txCall) starts.
func (e *Endpoint) airStart(s *slot, now time.Time) {
	if e.air.radio {
		e.air.mu.Lock()
		for id, c := range e.air.calls {
			if now.Sub(c.since) > time.Hour {
				delete(e.air.calls, id) // never reported (cut before it played)
			}
		}
		e.air.calls[s.txCall] = airCall{slot: s.n, mode: s.modeName(), hdr: s.netHdr, since: now}
		e.air.mu.Unlock()
		return
	}
	e.airEmit(AirEvent{Kind: AirOn, Slot: s.n, Mode: s.modeName(), Hdr: s.netHdr, At: now})
}

// airStop is called when the slot's network transmission is ended.
func (e *Endpoint) airStop(s *slot, now time.Time) {
	if e.air.radio || s.txCall == 0 {
		return
	}
	e.airEmit(AirEvent{Kind: AirOff, Slot: s.n, Mode: s.modeName(), Hdr: s.netHdr, At: now})
}

// onRadioAir maps a radio's air event to the network call it belongs to.
// Transmissions that are not network calls (announcements, notices) are not
// reported.
func (e *Endpoint) onRadioAir(ev radio.AirEvent) {
	e.air.mu.Lock()
	c, ok := e.air.calls[ev.Call]
	if ok && ev.Kind == radio.AirOff {
		delete(e.air.calls, ev.Call)
	}
	f := e.air.fn
	e.air.mu.Unlock()
	if !ok || f == nil {
		return
	}
	out := AirEvent{Slot: c.slot, Mode: c.mode, Hdr: c.hdr, At: ev.At, Drift: ev.Drift}
	switch ev.Kind {
	case radio.AirOn:
		out.Kind = AirOn
	case radio.AirOff:
		out.Kind = AirOff
	case radio.AirDrift:
		out.Kind = AirDrift
	default:
		return
	}
	f(out)
}
