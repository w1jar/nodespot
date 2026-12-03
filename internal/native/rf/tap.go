package rf

import "github.com/w1jar/nodespot/internal/dv/dmr"

// TapEvent is a copy of what the radio sent on one RF call: a voice frame,
// or the end of the call. The tap only measures; the frame still goes to the
// linked mode untouched and at the same time.
type TapEvent struct {
	Slot  int
	Call  uint64 // the radio's call id
	SrcID uint32
	// End marks the end of the call (Frame is then unset).
	End   bool
	Frame [dmr.AMBELen]byte
}

// SetTap sets f to see a copy of every RF voice frame and call end that is
// passed on (or shown with no mode), for a listener that measures the audio.
// It is not given the calls the radio makes to the node itself (mode
// switches), nor frames after a TX timeout. f runs in the endpoint's loop
// with its lock held: it must return at once, never block and never call
// the endpoint. A nil f removes the tap.
func (e *Endpoint) SetTap(f func(TapEvent)) {
	e.mu.Lock()
	e.tap = f
	e.mu.Unlock()
}
