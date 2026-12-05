package rf

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/xmode"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Reserved numbers of a DMR radio talking to a YSF or NXDN reflector
// (Reflector).
const (
	DefaultDialPrefix = 7    // prefix + a 5-digit reflector number links that reflector
	DefaultUnlinkTG   = 4000 // a call to it unlinks the reflector
	DefaultListenTG   = 7    // the talkgroup reflector calls reach the radio on until the radio keys one
	EchoTG            = 9990 // the echo test: a network's, never a reflector's
	// DialDigits is how many digits of a dialed talkgroup are the
	// reflector number: prefix 7 and reflector 12345 dial TG 712345.
	DialDigits = 5
	dialBase   = 100000
	// MaxDialPrefix is the largest dial prefix whose every reflector number
	// (prefix*100000+99999) fits in 24 bits: 166 (167 would reach 16799999).
	MaxDialPrefix = (0xFFFFFF - (dialBase - 1)) / dialBase
)

// ErrNoReflector is returned for an RF call while no reflector is linked and
// the call does not link one.
var ErrNoReflector = errors.New("rf: no reflector is linked")

// ReflectorConfig configures a Reflector.
type ReflectorConfig struct {
	// Mode is the YSF or NXDN mode.
	Mode mode.FrameMode
	// Slot is the DMR slot reflector calls reach the radio on.
	Slot int
	// DialPrefix and UnlinkTG are the reserved talkgroups (0 takes the
	// defaults DefaultDialPrefix and DefaultUnlinkTG).
	DialPrefix, UnlinkTG uint32
	// Link links Mode to a reflector number ("12345"), Unlink drops the
	// link. Both are needed.
	Link   func(ref string) error
	Unlink func() error
	// CallOf names a DMR ID's callsign ("" unknown), for a call to the
	// reflector; IDOf is the reverse, for a reflector call sent to the
	// radio (0 unknown: StationID is used).
	CallOf    func(id uint32) string
	IDOf      func(call string) uint32
	StationID uint32
	// ZeroFallback makes a caller with no DMR ID carry source ID 0 instead
	// of StationID.
	ZeroFallback bool
	Logger       *slog.Logger
}

// Reflector makes a YSF or NXDN mode usable from a DMR radio, with no
// vocoder. The radio's calls are DMR group calls, whatever talkgroup they
// are to: each goes to the reflector the mode is linked to, with the DMR
// header mapped (xmode.ToReflector). A call to the dial prefix (7) and a
// five-digit number links that reflector first, and a call to the unlink
// talkgroup (4000) unlinks it. Both are settings of the mode.
// Private calls and the echo test are not passed on.
//
// The other way, the calls of the reflector reach the radio as DMR group
// calls on the mode's slot, to the talkgroup the radio last keyed
// (xmode.FromReflector). The frames of both directions are the 49-bit
// AMBE+2 frames the modem and the YSF and NXDN clients already exchange
// (see package xmode), so nothing is decoded. A voice frame that is not
// AMBE+2 (a YSF Voice FR call carries IMBE) cannot be repacked without a
// vocoder: it is skipped, with a log line, and a call with no AMBE+2 frame
// never reaches the radio.
//
// The mode.Mode methods (Name, Status, Connect...) are the mode's own.
type Reflector struct {
	mode.FrameMode
	c   ReflectorConfig
	log *slog.Logger
	out chan mode.FrameEvent

	mu       sync.Mutex
	on       bool
	stop     chan struct{}
	done     chan struct{}
	listenTG uint32
	lost     uint64
}

// NewReflector returns the Reflector of c.
func NewReflector(c ReflectorConfig) *Reflector {
	if c.DialPrefix == 0 {
		c.DialPrefix = DefaultDialPrefix
	}
	if c.UnlinkTG == 0 {
		c.UnlinkTG = DefaultUnlinkTG
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	return &Reflector{FrameMode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512)}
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

func sameRef(a, b string) bool {
	a, b = strings.TrimLeft(strings.TrimSpace(a), "0"), strings.TrimLeft(strings.TrimSpace(b), "0")
	return a != "" && strings.EqualFold(a, b)
}

// Linked is the reflector the mode is linked to, or "".
func (r *Reflector) Linked() string {
	if t := r.c.Mode.Status().Target; t != nil {
		return t.ID
	}
	return ""
}

// RecvFrames carries the reflector's calls as DMR calls.
func (r *Reflector) RecvFrames() <-chan mode.FrameEvent { return r.out }

// SetFrames switches the mode to coded frames and starts mapping its calls
// (on), or stops.
func (r *Reflector) SetFrames(on bool) {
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
		r.c.Mode.SetFrames(false)
		return
	}
	r.stop, r.done = make(chan struct{}), make(chan struct{})
	stop, done := r.stop, r.done
	r.mu.Unlock()
	r.c.Mode.SetFrames(true)
	drain(r.c.Mode.RecvFrames())
	go r.pump(stop, done)
}

// rxCall is the reflector call being mapped.
type rxCall struct {
	id      uint64
	hdr     network.CallHeader
	started bool // the DMR header has been passed on
	skipped int  // frames that are not AMBE+2
}

func (r *Reflector) pump(stop, done chan struct{}) {
	defer close(done)
	ch := r.c.Mode.RecvFrames()
	var c rxCall
	for {
		select {
		case <-stop:
			return
		case ev := <-ch:
			r.fromReflector(&c, ev)
		}
	}
}

// fromReflector maps one event of the reflector mode. The DMR header is
// held back until the first AMBE+2 frame, so a call with none never keys
// the radio.
func (r *Reflector) fromReflector(c *rxCall, ev mode.FrameEvent) {
	switch ev.Kind {
	case mode.FrameHeader:
		*c = rxCall{id: ev.Call, hdr: ev.Header}
	case mode.FrameVoice:
		if ev.Call != c.id || c.id == 0 {
			return
		}
		f := ev.Frame
		if f.Codec != network.CodecAMBE || len(f.Data) != dmr.AMBELen {
			c.skipped++
			if c.skipped == 1 {
				r.log.Info("rf: reflector voice frame not passed to the DMR radio: it is not AMBE+2 "+
					"(a YSF Voice FR call is IMBE) and repacking it needs a vocoder", "mode", r.c.Mode.Name(), "from", c.hdr.Callsign())
			}
			return
		}
		if !c.started {
			c.started = true
			r.mu.Lock()
			tg := r.listenTG
			r.mu.Unlock()
			if tg == 0 {
				tg = DefaultListenTG
			}
			id := uint32(0)
			if r.c.IDOf != nil {
				id = r.c.IDOf(c.hdr.Src)
			}
			if id == 0 && !r.c.ZeroFallback {
				id = r.c.StationID
			}
			h := xmode.FromReflector(c.hdr, id, tg, r.c.Slot)
			r.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: c.id, Header: h})
		}
		r.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: c.id, Frame: f})
	case mode.FrameEnd:
		if ev.Call != c.id || c.id == 0 {
			return
		}
		if c.started {
			r.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: c.id})
		} else if c.skipped > 0 {
			r.log.Info("rf: reflector call not passed to the DMR radio: it had no AMBE+2 frames", "mode", r.c.Mode.Name(), "from", c.hdr.Callsign())
		}
		*c = rxCall{}
	}
}

func (r *Reflector) push(ev mode.FrameEvent) {
	select {
	case r.out <- ev:
	default:
		r.mu.Lock()
		r.lost++
		lost := r.lost
		r.mu.Unlock()
		if lost == 1 || lost%100 == 0 {
			r.log.Warn("rf: radio queue full, reflector frames lost", "lost", lost)
		}
	}
}

// SendHeader starts an RF call: a DMR group call on any talkgroup goes to
// the reflector the mode is linked to. A call to prefix 7 and a five-digit
// number links that reflector first, and a call to TG 4000 unlinks the
// reflector and is consumed (mode.ErrCallConsumed). A private call and the
// echo test are logged and consumed too. With no reflector linked the call
// is refused with ErrNoReflector.
func (r *Reflector) SendHeader(h network.CallHeader) error {
	name := r.c.Mode.Name()
	if h.Private || h.TG == EchoTG {
		r.log.Info("rf: RF call not passed to the "+name+" reflector: private calls and the echo test stay on a DMR network",
			"src", h.SrcID, "tg", h.TG, "private", h.Private)
		return mode.ErrCallConsumed
	}
	linked := r.Linked()
	if h.TG == r.c.UnlinkTG {
		if linked != "" {
			r.log.Info("rf: "+name+" reflector unlinked from RF (TG "+strconv.Itoa(int(h.TG))+")", "reflector", linked)
			if err := r.c.Unlink(); err != nil {
				return err
			}
		}
		r.mu.Lock()
		r.listenTG = 0
		r.mu.Unlock()
		return mode.ErrCallConsumed
	}
	if ref := Dialed(r.c.DialPrefix, h.TG); ref != "" && !sameRef(ref, linked) {
		r.log.Info("rf: "+name+" reflector linked from RF", "reflector", ref, "tg", h.TG)
		if err := r.c.Link(ref); err != nil {
			r.log.Warn("rf: RF call not passed on: could not link the "+name+" reflector", "reflector", ref, "err", err)
			return err
		}
	} else if linked == "" {
		r.log.Info("rf: RF call not passed on: no "+name+" reflector is linked (link one in the web app, or dial "+
			strconv.Itoa(int(r.c.DialPrefix))+" and its number)", "tg", h.TG)
		return ErrNoReflector
	}
	r.mu.Lock()
	r.listenTG = h.TG
	r.mu.Unlock()
	call := ""
	if r.c.CallOf != nil {
		call = r.c.CallOf(h.SrcID)
	}
	return r.c.Mode.SendHeader(xmode.ToReflector(h, call))
}

// SendFrame passes an RF frame to the reflector.
func (r *Reflector) SendFrame(f network.VoiceFrame) error { return r.c.Mode.SendFrame(f) }

// EndFrames ends the RF call.
func (r *Reflector) EndFrames() error { return r.c.Mode.EndFrames() }
