package rf

import (
	"math"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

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

// NetTapEvent is a copy of what a DMR network sent to the radio on one call:
// a voice frame, or the end of the call. Only frames that came from a real
// DMR network as they are (BrandMeister, TGIF, DMR+) are copied: never audio
// the node encoded itself (the Bridge, announcements, test tones), the
// Parrot's replay, a reflector's frames, nor a call to an echo or parrot
// talkgroup.
type NetTapEvent struct {
	Slot  int
	Call  uint64 // the mode's call id
	SrcID uint32 // the talker's DMR ID
	TG    uint32 // the call's talkgroup (or the target ID of a private call)
	// RadioID is the source ID of the radio's last RF call (0 when none
	// yet): a call from it is an echo of the radio itself.
	RadioID uint32
	// End marks the end of the call (Frame is then unset).
	End   bool
	Frame [dmr.AMBELen]byte
}

// SetNetTap sets f to see a copy of the frames of every call a DMR network
// sends to the radio (see NetTapEvent), for a listener that measures the
// level of other stations. The frame still goes to the radio untouched. f
// runs in the endpoint's loop with its lock held: it must return at once,
// never block and never call the endpoint. A nil f removes the tap.
func (e *Endpoint) SetNetTap(f func(NetTapEvent)) {
	e.mu.Lock()
	e.netTap = f
	e.mu.Unlock()
}

// netTapped reports whether the network call h on mode m is a real station's
// call passed through as it is: m is a DMR network (not the Bridge, Reflector
// or Parrot, which carry other modes' or the node's own audio) and the call
// is not to the echo talkgroup nor to a target named like a parrot.
func netTapped(m mode.FrameMode, h network.CallHeader) bool {
	if m == nil || h.TG == EchoTG {
		return false
	}
	switch m.Name() {
	case mode.BM, mode.DMR, mode.TGIF:
	default:
		return false
	}
	return !IsParrotTarget(m.Name(), m.Status().Target)
}

// netTapEnd sends the end of the slot's tapped call, once.
func (e *Endpoint) netTapEnd(s *slot) {
	if !s.netTapOn {
		return
	}
	s.netTapOn = false
	if e.netTap != nil {
		e.netTap(NetTapEvent{Slot: s.n, Call: s.netCall, SrcID: s.netHdr.SrcID, TG: s.netHdr.TG, RadioID: e.radioSrc, End: true})
	}
}

// LevelFrames is how many voice frames of a tapped network call the endpoint
// passes unchanged and measures (0.5 s) before it asks the leveler for the
// call's correction.
const LevelFrames = 25

// LevelRequest asks the leveler for the correction of one network call: what
// the endpoint read from the call's first LevelFrames frames.
type LevelRequest struct {
	Slot  int
	Call  uint64 // the mode's call id
	SrcID uint32
	TG    uint32
	// ActivePowDb is the power mean of the call's voice frames so far on the
	// gain index scale (dmr.GainReading.FramesPowDb), dB.
	ActivePowDb float64
}

// SetLeveler sets f to decide the level correction of the calls the net tap
// sees (the same calls: never the echo talkgroup, a parrot, the Bridge or
// the radio's own ID). The first LevelFrames frames of a call go out as they
// are; f then gets the reading and returns a correction in dB (positive
// raises, 0 leaves the call), which applies to the rest of the call through
// network.VoiceFrame.GainDb. A call with no voice frame to read is not
// asked. f runs in the endpoint's loop with its lock held: it must return at
// once, never block and never call the endpoint. A nil f removes the leveler.
func (e *Endpoint) SetLeveler(f func(LevelRequest) float64) {
	e.mu.Lock()
	e.leveler = f
	e.mu.Unlock()
}

// levelFrame feeds one frame of the slot's tapped network call to its level
// meter and, at LevelFrames, latches the correction.
func (e *Endpoint) levelFrame(s *slot, data []byte) {
	if e.leveler == nil || !s.netTapOn || s.lvlDone || e.cfg.Codec != network.CodecAMBE {
		return
	}
	if s.lvlMeter == nil {
		s.lvlMeter = &dmr.GainMeter{}
	}
	s.lvlMeter.Add(dmr.AMBE(data))
	if s.lvlFrames++; s.lvlFrames < LevelFrames {
		return
	}
	r := s.lvlMeter.Result()
	s.lvlMeter, s.lvlDone = nil, true
	if r.ActiveFrames == 0 {
		return
	}
	db := e.leveler(LevelRequest{Slot: s.n, Call: s.netCall, SrcID: s.netHdr.SrcID, TG: s.netHdr.TG, ActivePowDb: r.FramesPowDb})
	if !math.IsNaN(db) && !math.IsInf(db, 0) {
		s.levelDb = db
	}
}
