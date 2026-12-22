package rf

import (
	"log/slog"
	"strings"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// ReaddressConfig configures a Readdress.
type ReaddressConfig struct {
	// Mode is the DMR network.
	Mode mode.FrameMode
	// Air is the radio: YSF or NXDN.
	Air HatAir
	// TalkTG is the talk-through talkgroup (0: none), the one a call reaches
	// the radio on when its own does not fit (HatAir.MaxTG).
	TalkTG uint32
	// StationID is the node's own ID on the radio's side (NXDN), 0 when it
	// has none; StationCall its callsign.
	StationID   uint32
	StationCall string
	// CallOf names the ID of the radio's side (NXDN), DMRID gives a
	// callsign's DMR ID, and AirID its ID on the radio's side (NXDN).
	// Each answers ""/0 for unknown and may be nil.
	CallOf func(id uint32) string
	DMRID  func(call string) uint32
	AirID  func(call string) uint32
	Logger *slog.Logger
}

// Readdress is a DMR network as a YSF or NXDN radio reaches it. The voice
// frames are the same AMBE+2 frames in all three and pass as they are; only
// who calls whom is said differently. A YSF radio sends a callsign and no
// talkgroup, an NXDN radio 16-bit IDs that are not DMR IDs and talkgroups up
// to 65535.
//
// To the network a call carries the DMR ID of the radio's callsign, or the
// node's own (source 0: the mode fills it in), never an NXDN ID. To the
// radio a call carries the caller's callsign (YSF), or the caller's NXDN ID
// or else the node's (NXDN), with the DMR ID kept in OrigID. A talkgroup that
// does not fit is shown as the talk-through talkgroup, and the radio's call
// to that goes to the talkgroup tuned now.
type Readdress struct {
	mode.FrameMode
	c    ReaddressConfig
	log  *slog.Logger
	out  chan mode.FrameEvent
	mu   sync.Mutex
	on   bool
	stop chan struct{}
	done chan struct{}
	lost uint64
}

// NewReaddress returns the Readdress of c.
func NewReaddress(c ReaddressConfig) *Readdress {
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	return &Readdress{FrameMode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512)}
}

// LoopGuardExempt is the network's.
func (r *Readdress) LoopGuardExempt() bool { return loopExempt(r.FrameMode) }

// RecvFrames carries the network's calls, addressed for the radio.
func (r *Readdress) RecvFrames() <-chan mode.FrameEvent { return r.out }

// SetFrames switches the mode to coded frames (on) or back.
func (r *Readdress) SetFrames(on bool) {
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
	drain(r.out)
	go func() {
		defer close(done)
		ch := r.c.Mode.RecvFrames()
		for {
			select {
			case <-stop:
				return
			case ev := <-ch:
				if ev.Kind == mode.FrameHeader {
					ev.Header = r.toRadio(ev.Header)
				}
				r.push(ev)
			}
		}
	}()
}

func (r *Readdress) push(ev mode.FrameEvent) {
	select {
	case r.out <- ev:
	default:
		r.mu.Lock()
		r.lost++
		lost := r.lost
		r.mu.Unlock()
		if lost == 1 || lost%100 == 0 {
			r.log.Warn("rf: radio queue full, frames lost", "mode", r.c.Mode.Name(), "lost", lost)
		}
	}
}

// toRadio is the header of the network call h as the radio is sent it.
func (r *Readdress) toRadio(h network.CallHeader) network.CallHeader {
	a := r.c.Air
	if tg := a.fitTG(h.TG, r.c.TalkTG); tg != h.TG {
		// A private call to a DMR ID the radio cannot have is a call it
		// must hear all the same.
		h.TG, h.Private = tg, false
	}
	if a.OwnIDs {
		h.OrigID = h.SrcID
		id := uint32(0)
		if call := a.callsign(h.Src, h.SrcID); call != "" && r.c.AirID != nil {
			id = r.c.AirID(StationCall(call))
		}
		if h.SrcID = id; id == 0 {
			h.SrcID, h.LoopExempt = r.c.StationID, true
		}
		return h
	}
	h.Src = a.airSrc(h.Src, h.SrcID)
	return h
}

// SendHeader starts an RF call on the network, under the DMR ID of the
// radio's callsign.
func (r *Readdress) SendHeader(h network.CallHeader) error {
	a := r.c.Air
	call := ""
	if a.OwnIDs {
		if h.SrcID != 0 && r.c.CallOf != nil {
			call = r.c.CallOf(h.SrcID)
		}
	} else {
		call = h.Callsign()
	}
	id := uint32(0)
	// The operator's own callsign is the node's own DMR ID: a callsign may
	// have several, and the setting says which.
	if c := StationCall(call); c != "" && c != StationCall(r.c.StationCall) && r.c.DMRID != nil {
		id = r.c.DMRID(c)
	}
	h.Src, h.SrcID = strings.TrimSpace(call), id
	if t := r.c.Mode.Status().Target; t != nil && !h.Private && h.TG != 0 {
		if tuned := tgOf(t.ID); a.fitTG(tuned, r.c.TalkTG) != tuned && h.TG == a.fitTG(tuned, r.c.TalkTG) {
			h.TG = 0 // the talkgroup tuned now, which the radio cannot say
		}
	}
	return r.c.Mode.SendHeader(h)
}
