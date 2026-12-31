package rf

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/xmode"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Reserved numbers of a radio talking to a YSF or NXDN reflector
// (Reflector).
const (
	DefaultUnlinkTG = mode.DefaultUnlinkTG // a private call to it unlinks the reflector
	EchoTG          = mode.EchoTG          // the echo test: a network's, never a reflector's
)

// ReflectorConfig configures a Reflector.
type ReflectorConfig struct {
	// Mode is the YSF or NXDN mode.
	Mode mode.FrameMode
	// Air is the radio.
	Air HatAir
	// Slot is the slot reflector calls reach the radio on.
	Slot int
	// UnlinkTG is the talkgroup a private call to unlinks the reflector (0
	// takes DefaultUnlinkTG). A group call to it links the reflector of that
	// number like any other, unless Air.GroupUnlink.
	UnlinkTG uint32
	// TalkTG is the talk-through talkgroup (0: none): a group call to it
	// talks on the reflector linked now and never links (see
	// mode.DialPlan.TalkTG).
	TalkTG uint32
	// Link links Mode to a reflector number ("12345"), Unlink drops the
	// link. Both are needed.
	Link   func(ref string) error
	Unlink func() error
	// CallOf names the callsign of a radio's ID ("" unknown), for a call to
	// the reflector from a radio that sends no callsign; IDOf is the
	// reverse, for a reflector call sent to the radio (0 unknown: StationID
	// is used).
	CallOf    func(id uint32) string
	IDOf      func(call string) uint32
	StationID uint32
	// ZeroFallback makes a caller with no ID carry source ID 0 instead
	// of StationID.
	ZeroFallback bool
	Logger       *slog.Logger
}

// Reflector makes a YSF or NXDN mode usable from a radio of another mode
// with the same AMBE+2 voice frames (DMR, and NXDN for YSF or YSF for NXDN),
// with no vocoder. A group call to talkgroup N (1 to 99999) is a dial of
// reflector N, which is linked first unless it already is, and the call goes
// to it with the header mapped (xmode.ToReflector). A call with no talkgroup
// (a YSF radio sends none) goes to the reflector linked now. A private call
// to the unlink talkgroup (4000, a setting of the dial plan) unlinks the
// reflector. Other private calls and the echo test are not passed on.
//
// The other way, the calls of the reflector reach the radio as group
// calls on the mode's slot, to the talkgroup of the linked reflector's number
// (xmode.FromReflector; see mode.ReceiveTG), whether it was linked from the
// radio or from the web app. The frames of both directions are the 49-bit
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

	mu   sync.Mutex
	on   bool
	stop chan struct{}
	done chan struct{}
	lost uint64
}

// NewReflector returns the Reflector of c.
func NewReflector(c ReflectorConfig) *Reflector {
	if c.UnlinkTG == 0 {
		c.UnlinkTG = DefaultUnlinkTG
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	return &Reflector{FrameMode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512)}
}

// Dialed is the reflector number a group call to talkgroup tg dials, or "":
// the number itself, 1 to 99999 (mode.DialDigits of the mode).
func Dialed(name string, tg uint32) string {
	if d := mode.DialDigits(name); d == 0 || tg == 0 || uint64(tg) >= pow10(d) {
		return ""
	}
	return strconv.FormatUint(uint64(tg), 10)
}

func pow10(n int) uint64 {
	p := uint64(1)
	for ; n > 0; n-- {
		p *= 10
	}
	return p
}

// sameRef reports whether linked is the target a radio dialed. The number it
// dials names no DG-ID, so it is the YSF reflector linked with any.
func sameRef(dialed, linked string) bool {
	a, b := dialed, linked
	if _, n := mode.SplitDGID(a); n == 0 {
		b, _ = mode.SplitDGID(b)
	}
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

// RecvFrames carries the reflector's calls as the radio's.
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
	started bool // the header has been passed on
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

// fromReflector maps one event of the reflector mode. The header is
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
				r.log.Info("rf: reflector voice frame not passed to the "+r.c.Air.name()+" radio: it is not AMBE+2 "+
					"(a YSF Voice FR call is IMBE) and repacking it needs a vocoder", "mode", r.c.Mode.Name(), "from", c.hdr.Callsign())
			}
			return
		}
		if !c.started {
			c.started = true
			r.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: c.id, Header: r.toRadio(c.hdr)})
		}
		r.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: c.id, Frame: f})
	case mode.FrameEnd:
		if ev.Call != c.id || c.id == 0 {
			return
		}
		if c.started {
			r.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: c.id})
		} else if c.skipped > 0 {
			r.log.Info("rf: reflector call not passed to the "+r.c.Air.name()+" radio: it had no AMBE+2 frames", "mode", r.c.Mode.Name(), "from", c.hdr.Callsign())
		}
		*c = rxCall{}
	}
}

// toRadio is the header of the reflector call h as the radio is sent it.
func (r *Reflector) toRadio(h network.CallHeader) network.CallHeader {
	a := r.c.Air
	call := h.Src
	if a.NameID != nil {
		call = a.callsign(h.Src, h.SrcID)
	}
	id := uint32(0)
	if r.c.IDOf != nil {
		id = r.c.IDOf(call)
	}
	own := id == 0
	if own && !r.c.ZeroFallback {
		id = r.c.StationID
	}
	tg := r.airTG()
	out := xmode.FromReflector(h, id, tg, r.c.Slot)
	out.Src = a.airSrc(h.Src, h.SrcID)
	// The node's own NXDN ID is often the radio's too: not its echo.
	out.LoopExempt = own && a.OwnIDs
	return out
}

// airTG is the talkgroup the linked reflector's calls reach the radio on.
func (r *Reflector) airTG() uint32 {
	return r.c.Air.fitTG(mode.LinkedTG(r.c.Mode.Name(), r.c.Mode.Status().Target), r.c.TalkTG)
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

// SendHeader starts an RF call. A group call to talkgroup N links reflector
// N unless it is linked already, and the call goes to it; a group call to the
// talk-through talkgroup (TalkTG) goes to the reflector linked now and links
// nothing (with nothing linked it is not passed on), as does a call with no
// talkgroup. A private call to the unlink talkgroup unlinks the reflector and is consumed
// (mode.ErrCallConsumed), as is any other private call and the echo test
// (logged). A number that is not a reflector number, or one the node cannot
// link, is logged and its error returned: the call is not passed on.
func (r *Reflector) SendHeader(h network.CallHeader) error {
	name := r.c.Mode.Name()
	if linkChanged(r.c.Mode, h) {
		return mode.ErrLinkChanged
	}
	linked := r.Linked()
	unlink := r.c.Air.unlinks(h, r.c.UnlinkTG)
	if h.Private && !unlink {
		r.log.Info("rf: RF call not passed to the "+name+" reflector: of the private calls only the unlink call is taken",
			"src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	if unlink {
		if linked != "" {
			r.log.Info("rf: "+name+" reflector unlinked from RF (call to "+strconv.Itoa(int(h.TG))+")", "reflector", linked)
			if err := r.c.Unlink(); err != nil {
				return err
			}
		}
		return mode.ErrCallConsumed
	}
	if h.TG == EchoTG {
		r.log.Info("rf: RF call not passed to the "+name+" reflector: the echo test is a DMR network's", "src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	if h.TG == 0 || h.TG == r.c.TalkTG || mode.TalksOnLinked(r.c.Mode.Status().Target, h.TG, r.airTG()) {
		// The talk-through talkgroup talks on what is linked now (from the
		// radio or the web app) and never relinks. So does TG 99 while a
		// reflector with no number is heard on it.
		if linked == "" {
			r.log.Info("rf: RF call not passed to the "+name+" reflector: nothing is linked ("+talkText(h.TG)+" talks on what is linked; link a reflector in the web app or dial its number)", "tg", h.TG)
			return mode.ErrUnlinkedCall
		}
	} else {
		ref := Dialed(name, h.TG)
		if ref == "" {
			err := fmt.Errorf("TG %d is not a %s reflector number (1 to 99999)", h.TG, strings.ToUpper(name))
			r.log.Warn("rf: RF call not passed on: "+err.Error(), "tg", h.TG)
			return err
		}
		if !sameRef(ref, linked) {
			r.log.Info("rf: "+name+" reflector linked from RF", "reflector", ref, "tg", h.TG)
			if err := r.c.Link(ref); err != nil {
				r.log.Warn("rf: RF call not passed on: could not link the "+name+" reflector", "reflector", ref, "err", err)
				return err
			}
		}
	}
	call := h.Callsign() // a YSF radio sends it
	if call == "" && r.c.CallOf != nil {
		call = r.c.CallOf(h.SrcID)
	}
	return r.c.Mode.SendHeader(xmode.ToReflector(h, call))
}

// SendFrame passes an RF frame to the reflector.
func (r *Reflector) SendFrame(f network.VoiceFrame) error { return r.c.Mode.SendFrame(f) }

// EndFrames ends the RF call.
func (r *Reflector) EndFrames() error { return r.c.Mode.EndFrames() }
