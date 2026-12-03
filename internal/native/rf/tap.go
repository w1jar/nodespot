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

// The leveler decides on speech, not on time: the first moments of a call are
// often key-up silence and breath, and the decoder's gain recursion starts at
// 0, so the first frames read far too low.
const (
	// LevelSkipFrames is how many of a call's first voice frames the reading
	// leaves out while the gain recursion settles (0.1 s).
	LevelSkipFrames = 5
	// LevelSpeechFrames is how many speech frames (voice frames within
	// dmr.ActiveWindowDb of the call's loudest, after the skipped ones) the
	// first decision waits for (about 1 s), and the number of further speech
	// frames between the later ones.
	LevelSpeechFrames = 50
)

// LevelRequest asks the leveler for the correction of one network call, from
// what the endpoint read of the call so far.
type LevelRequest struct {
	Slot  int
	Call  uint64 // the mode's call id
	SrcID uint32
	TG    uint32
	// ActivePowDb is the power mean of the call's speech frames so far on the
	// gain index scale (dmr.GainReading.FramesPowDb), dB.
	ActivePowDb float64
	// SpeechFrames is how many speech frames that mean covers.
	SpeechFrames int
}

// SetLeveler sets f to decide the level correction of the calls the net tap
// sees (the same calls: never the echo talkgroup, a parrot, the Bridge or
// the radio's own ID). Frames go out as they are until the call has
// LevelSpeechFrames speech frames; f then gets the reading over the whole call
// so far and returns a correction in dB (positive raises, 0 leaves the call),
// which applies to the frames that follow through network.VoiceFrame.GainDb.
// f is asked again after every LevelSpeechFrames further speech frames, and its
// last answer stands. A call with no speech is never asked. f runs in the
// endpoint's loop with its lock held: it must return at once, never block and
// never call the endpoint. A nil f removes the leveler.
func (e *Endpoint) SetLeveler(f func(LevelRequest) float64) {
	e.mu.Lock()
	e.leveler = f
	e.mu.Unlock()
}

// levelFrame feeds one frame of the slot's tapped network call to its level
// meter and, whenever the call has enough new speech, asks the leveler.
// Erasure, tone and silence frames, and frames far below the call's loudest,
// are not speech (dmr.GainMeter).
func (e *Endpoint) levelFrame(s *slot, data []byte) {
	if e.leveler == nil || !s.netTapOn || e.cfg.Codec != network.CodecAMBE {
		return
	}
	if id := s.netHdr.SrcID; id != 0 && id == e.radioSrc {
		return // the radio heard back (a parrot echo), not another station
	}
	if s.lvlMeter == nil {
		s.lvlMeter = &dmr.GainMeter{SkipVoice: LevelSkipFrames}
		s.lvlNext, s.lvlCheck = LevelSpeechFrames, LevelSpeechFrames
	}
	s.lvlMeter.Add(dmr.AMBE(data))
	// Reading the meter is O(call length): only look when the voice frames
	// could have reached the next mark.
	if s.lvlMeter.VoiceFrames() < s.lvlCheck {
		return
	}
	r := s.lvlMeter.Result()
	if r.ActiveFrames < s.lvlNext {
		// At least that many more voice frames are needed.
		s.lvlCheck = s.lvlMeter.VoiceFrames() + s.lvlNext - r.ActiveFrames
		return
	}
	s.lvlNext = r.ActiveFrames + LevelSpeechFrames
	s.lvlCheck = s.lvlMeter.VoiceFrames() + LevelSpeechFrames
	db := e.leveler(LevelRequest{Slot: s.n, Call: s.netCall, SrcID: s.netHdr.SrcID, TG: s.netHdr.TG,
		ActivePowDb: r.FramesPowDb, SpeechFrames: r.ActiveFrames})
	if !math.IsNaN(db) && !math.IsInf(db, 0) {
		s.levelDb = db
	}
}
