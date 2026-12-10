package rf

import (
	"errors"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// ErrSlotBusy is returned for an RF call on a slot while the network is
// carrying an RF call from the other slot (one connection, one call at a time).
var ErrSlotBusy = errors.New("rf: the network is carrying a call from the other slot")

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

	// any is the mode's one slot when the radio's calls on either slot go to
	// it (ShareAny), 0 for a network that runs on both slots (Share). last
	// is the slot the radio last transmitted on, where network calls go.
	any, last int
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

// ShareAny links m, a mode that runs on the one slot modeSlot, so that the
// radio's calls on either slot of a duplex hat reach it as calls on modeSlot
// (the header's Slot is rewritten; whatever the mode does with the slot, it
// does as for its own). The mode carries one call at a time: while an RF call
// from one slot is up, or a network call is being delivered to the other, an
// RF call from the other slot is refused with ErrSlotBusy (the endpoint logs
// it and drops the call). Network calls go to the slot the radio last
// transmitted on (modeSlot until it has), so a radio on the other slot hears
// the answers. last reports that slot.
func ShareAny(m mode.FrameMode, slots []int, modeSlot int) (views []mode.FrameMode, last func() int) {
	s := &shared{m: m, calls: map[uint64]*slotView{}, any: modeSlot, last: modeSlot}
	views = make([]mode.FrameMode, len(slots))
	for i, n := range slots {
		v := &slotView{FrameMode: m, s: s, slot: n, out: make(chan mode.FrameEvent, 512)}
		s.views = append(s.views, v)
		views[i] = v
	}
	return views, func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.last
	}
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
				if s.any != 0 {
					v = s.view(s.last)
				} else {
					v = s.view(ev.Header.Slot)
				}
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

// LoopGuardExempt is the shared mode's.
func (v *slotView) LoopGuardExempt() bool { return loopExempt(v.FrameMode) }

func (v *slotView) SendHeader(h network.CallHeader) error {
	s := v.s
	s.mu.Lock()
	if s.tx != nil && s.tx != v {
		s.mu.Unlock()
		return ErrSlotBusy
	}
	if s.any != 0 {
		// One mode, one call at a time: a network call being delivered to the
		// other slot's view is busy too.
		for _, o := range s.calls {
			if o != v {
				s.mu.Unlock()
				return ErrSlotBusy
			}
		}
		s.last = v.slot
		h.Slot = s.any
	} else {
		h.Slot = v.slot
	}
	s.tx = v
	s.mu.Unlock()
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

// AnyOf is the mode behind a view made by ShareAny; ok is false for a view of
// Share (a network on both slots).
func (v *slotView) AnyOf() (mode.FrameMode, bool) { return v.FrameMode, v.s.any != 0 }

// unshared is the mode behind m when m is a view made by Share or ShareAny,
// else m itself. A check for a concrete mode type (a *Reflector) must look at
// this, as a duplex hat hands out the views, not the modes.
func unshared(m mode.FrameMode) mode.FrameMode {
	if v, ok := m.(*slotView); ok {
		return v.FrameMode
	}
	return m
}
