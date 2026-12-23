package rf

import (
	"context"
	"errors"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// A YSF radio's Wires-X command is a data transmission: it goes to no
// network and shows no talker (rfData). The command in it is given to the
// engine, which answers within a few seconds; until the answer is out the
// slot is kept for it, and a network call that begins meanwhile goes on the
// air after it.

const (
	// wxDataHold is how long a data transmission may go on with nothing
	// heard from the radio driver, which reports its end but none of its
	// frames.
	wxDataHold = 5 * time.Second
	// wxWait is how long the slot is kept for an answer. A radio stops
	// waiting for one sooner (the DM-32 after 6 s).
	wxWait = 9 * time.Second
	// wxFrame is a YSF frame on the air, wxModem what a hat takes to begin
	// and to play out.
	wxFrame = 100 * time.Millisecond
	wxModem = 300 * time.Millisecond
	// wxAfter keeps the network off the air for a moment after an answer:
	// the radio may send its next command.
	wxAfter = time.Second
)

// Errors of WiresXReply.
var (
	// ErrWiresXGone: the command is no longer the slot's (the radio sent
	// another one, or keyed up, or too much time passed).
	ErrWiresXGone  = errors.New("rf: the Wires-X command is no longer waiting for an answer")
	errNoYSFSender = errors.New("rf: the radio cannot send YSF frames")
)

// wxState is a slot's Wires-X command.
type wxState struct {
	token uint64    // names the command being answered, 0 for none
	until time.Time // when the slot is free again at the latest
	air   bool      // the answer is on the air
	// late is a network call that waits for the answer to be out.
	late *lateCall
}

type lateCall struct {
	call uint64
	hdr  network.CallHeader
}

func (k rfSink) WiresX(call uint64, r wiresx.Request) {
	k.push(rfEvent{wx: &r, call: call})
}

// SetWiresX sets f to receive the Wires-X commands of a YSF radio. Every
// command must be answered or given up with WiresXReply and its token. f is
// called with the endpoint's lock held in the endpoint's loop: it must be
// quick and must not call the endpoint. Nil: commands are ignored.
func (e *Endpoint) SetWiresX(f func(token uint64, r wiresx.Request)) {
	e.mu.Lock()
	e.wiresX = f
	e.mu.Unlock()
}

// rfData takes a data transmission of the radio: the slot is the radio's
// until it ends, and nothing is passed on.
func (e *Endpoint) rfData(s *slot, h network.CallHeader, now time.Time) {
	switch {
	case s.state == StateRF && s.rfCall == h.Call, s.state == StateNet, s.annCall != 0, s.wx.air:
		return // a command in it is still taken, see wxCommand
	case s.state == StateRF:
		e.endRF(s, now, false)
	case s.state == StatePending:
		e.dropNet(s)
	}
	s.state, s.since = StateRF, now
	s.rfCall, s.rfHdr, s.rfStart, s.rfLast = h.Call, h, now, now.Add(wxDataHold)
	s.rfCut, s.rfNet, s.rfBare, s.netStalled = false, false, false, false
	s.over = Over{N: s.over.N + 1, On: true}
	e.snap(s)
}

// wxCommand takes a command heard in the radio's call.
func (e *Endpoint) wxCommand(call uint64, r wiresx.Request, now time.Time) {
	s := e.slots[len(e.slots)-1] // a YSF hat has one slot
	if e.wiresX == nil || e.cfg.ReceiveOnly || s.annCall != 0 || s.wx.air {
		return
	}
	switch s.state {
	case StateRF:
		if s.rfCall != call {
			return
		}
		if s.rfNet && !s.rfCut && s.m != nil {
			_ = s.m.EndFrames() // it began like a voice call
		}
		if s.rfBare {
			e.bareTalk(s, false, now)
		}
		s.rfNet, s.rfBare = false, false
	case StatePending, StateNet:
		// The operator wants something else than this call. What is left of
		// it comes back after the answer.
		late := &lateCall{call: s.netCall, hdr: s.netHdr}
		e.endNet(s, now, false)
		s.netCall, s.wx.late = 0, late
	}
	if s.state != StateRF {
		s.state, s.hangRF, s.since, s.until = StateHang, true, now, now.Add(e.cfg.Hang)
	}
	// Not a transmission for the network, however it began.
	s.over = Over{N: s.over.N + 1, On: s.state == StateRF}
	e.ids++
	s.wx.token, s.wx.until, s.wx.air = e.ids, now.Add(wxWait), false
	e.snap(s)
	e.wiresX(s.wx.token, r)
}

// WiresXReply transmits frames, the answer to command token, and returns
// once they are queued. With no frames the command is given up: the radio
// gets no answer and the slot is free again. It waits for no hang time: the
// radio is listening for the answer.
func (e *Endpoint) WiresXReply(ctx context.Context, token uint64, frames [][]byte) error {
	err := ErrNotRunning
	e.do(ctx, func() { err = e.wxReply(token, frames) })
	return err
}

func (e *Endpoint) wxReply(token uint64, frames [][]byte) error {
	s := e.slots[len(e.slots)-1]
	if token == 0 || s.wx.token != token || s.wx.air {
		return ErrWiresXGone
	}
	now := e.cfg.Now()
	if len(frames) == 0 {
		e.wxDone(s, now)
		return nil
	}
	if s.state == StateRF {
		e.wxDone(s, now)
		return ErrWiresXGone
	}
	tx, ok := e.r.(radio.YSFSender)
	if !ok {
		e.wxDone(s, now)
		return errNoYSFSender
	}
	e.ids++
	if err := tx.SendYSF(e.ids, frames); err != nil {
		s.st.Errors++
		e.wxDone(s, now)
		return err
	}
	e.txAt = now
	s.netQueued = false
	s.wx.air = true
	s.wx.until = now.Add(time.Duration(len(frames))*wxFrame + wxModem)
	s.state, s.hangRF, s.since, s.until = StateHang, false, now, s.wx.until
	e.snap(s)
	return nil
}

// wxDone frees the slot from the command: its answer is out, or none comes.
func (e *Endpoint) wxDone(s *slot, now time.Time) {
	air := s.wx.air
	s.wx.token, s.wx.air = 0, false
	if air && s.state != StateRF {
		s.state, s.hangRF, s.since, s.until = StateHang, true, now, now.Add(wxAfter)
		e.snap(s)
	}
}

// wxLate puts network call call on the air if it has waited for an answer
// that is out now.
func (e *Endpoint) wxLate(s *slot, call uint64, now time.Time) {
	l := s.wx.late
	if l == nil || l.call != call || s.wx.token != 0 || (s.state != StateIdle && s.state != StateHang) {
		return
	}
	s.wx.late = nil
	e.netHeader(s, l.call, l.hdr, now)
}
