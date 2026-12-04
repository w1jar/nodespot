package rf

import (
	"math"
	"strings"
	"time"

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

// NetTapEvent is a copy of what a network sent to the radio on one call: a
// voice frame, or the end of the call. Only frames that came from a real
// network as they are are copied: a DMR network (BrandMeister, TGIF, DMR+) on
// a DMR hat, the YSF or NXDN mode on a YSF or NXDN hat, or a YSF or NXDN
// reflector's calls through a Reflector to a DMR hat (Mode is then the
// reflector's mode, Src its callsign and SrcID the caller's NXDN ID, 0 on
// YSF: never the DMR ID the Reflector maps it to). Never audio the node
// encoded itself (the Bridge, announcements, test tones), the Parrot's
// replay, nor a call to an echo or parrot target. The one exception is a
// Bridge call, copied with Measure set: its audio is the node's own, so the
// station memory never knows it (see LevelRequest.Bridge).
type NetTapEvent struct {
	Slot int
	Call uint64 // the mode's call id
	// Mode is the mode's name (mode.BM, mode.DMR, mode.TGIF, mode.YSF or
	// mode.NXDN).
	Mode  string
	Src   string // the talker's callsign, as the network sent it (YSF)
	SrcID uint32 // the talker's DMR or NXDN ID (0 on YSF)
	TG    uint32 // the call's talkgroup (or the target ID of a private call)
	// RadioID is the source ID of the radio's last RF call (0 when none
	// yet): a call from it is an echo of the radio itself.
	RadioID uint32
	// Echo is set when the call is the radio heard back: from the radio's
	// own ID, or on YSF from its own callsign.
	Echo bool
	// Measure is set for a call that came through the Bridge (AllStar,
	// EchoLink, P25, M17, analog): audio the node encoded itself. The leveler
	// levels it like any call, but it has no talker, so it is not kept as
	// another station's (Mode is then the linked mode's name, the IDs are the
	// node's own and Echo is never set).
	Measure bool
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

// StationCall is the key of a callsign for the leveler: trimmed, upper case,
// without a portable or SSID part ("/P", "-7"), "" when nothing is left.
func StationCall(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	if i := strings.IndexAny(call, "-/ "); i > 0 {
		call = call[:i]
	}
	return call
}

// levelKnown reports whether the call header h names a station for mode m:
// a callsign on YSF, an ID on the others.
func levelKnown(name string, h network.CallHeader) bool {
	if name == mode.YSF {
		return StationCall(h.Src) != ""
	}
	return h.SrcID != 0
}

// radioHeardBack reports whether the network call h on mode m
// is from the radio itself (its last RF call's ID, or on YSF its callsign),
// an echo and not another station.
func (e *Endpoint) radioHeardBack(m mode.FrameMode, h network.CallHeader) bool {
	if m.Name() == mode.YSF {
		c := StationCall(h.Src)
		return c != "" && c == e.radioCall
	}
	if _, repacked := m.(*Reflector); repacked {
		return false // SrcID is a DMR ID here, and the NXDN ID is not the radio's
	}
	return h.SrcID != 0 && h.SrcID == e.radioSrc
}

// measureOnly is implemented by the Bridge: the audio of its calls is the
// node's own, so the net tap marks it (NetTapEvent.Measure, LevelRequest.Bridge)
// and the node levels it without a station memory.
type measureOnly interface{ MeasureOnly() bool }

// isMeasureOnly reports whether m is a mode whose network calls come from the
// node's own vocoder path (the Bridge): leveled with no talker identity.
func isMeasureOnly(m mode.FrameMode) bool {
	b, ok := m.(measureOnly)
	return ok && b.MeasureOnly()
}

// stationHdr is the header h of a call on m as the leveler names its talker:
// as it is, but for a Reflector call, whose SrcID is a DMR ID (or the node's
// own when the caller has none), it is the caller's ID on the YSF or NXDN side
// (CallHeader.OrigID; 0 on YSF), so the station is the original one.
func stationHdr(m mode.FrameMode, h network.CallHeader) network.CallHeader {
	if _, repacked := m.(*Reflector); repacked {
		h.SrcID = h.OrigID
	}
	return h
}

// netTapped reports whether the network call h on mode m is copied to the net
// tap: a Bridge call (see isMeasureOnly), or a real station's
// call passed through as it is: m is a DMR network on a DMR hat, the YSF or
// NXDN mode on a YSF or NXDN hat, or a Reflector, which carries a YSF or NXDN
// reflector's real AMBE+2 frames to a DMR hat as a DMR call (not the Bridge or
// Parrot, which carry the node's own audio), and the call is not to the DMR
// echo talkgroup nor to a target named like a parrot (YSF reflector 22022,
// NXDN talkgroup 10). A Reflector call's talker is the original YSF or NXDN
// station (stationHdr).
func netTapped(m mode.FrameMode, h network.CallHeader) bool {
	if m == nil {
		return false
	}
	if isMeasureOnly(m) {
		// The Bridge's own audio; not a call to a parrot.
		return !IsParrotTarget(m.Name(), m.Status().Target)
	}
	switch m.Name() {
	case mode.BM, mode.DMR, mode.TGIF:
		if h.TG == EchoTG {
			return false
		}
	case mode.YSF, mode.NXDN:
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
		e.netTap(NetTapEvent{Slot: s.n, Call: s.netCall, Mode: s.m.Name(), Src: s.netHdr.Src, SrcID: stationHdr(s.m, s.netHdr).SrcID, TG: s.netHdr.TG,
			RadioID: e.radioSrc, Measure: s.netMeasure, End: true})
	}
}

// The leveler decides on speech, not on time: the first moments of a call are
// often key-up silence and breath, and the decoder's gain recursion starts at
// 0, so the first frames read far too low. It may cut a call that is already
// very hot early, decides once, refines once and then holds the level for the
// rest of the call.
const (
	// LevelSkipFrames is how many of a call's first voice frames the reading
	// leaves out while the gain recursion settles (0.1 s).
	LevelSkipFrames = 5
	// LevelEarlyFrames is how many speech frames the early look waits for
	// (about 0.5 s, 0.6 s into the call with LevelSkipFrames): a call that
	// already reads very hot is cut then, see LevelRequest.Early. It counts
	// speech frames the same way as the other marks (GainReading.MedianFrames,
	// after the skipped ones) and is well below LevelSpeechFrames.
	LevelEarlyFrames = 25
	// LevelSpeechFrames is how many speech frames (voice frames above
	// dmr.SpeechFloorDb, after the skipped ones) the first decision waits for
	// (about 1 s).
	LevelSpeechFrames = 50
	// LevelSettleFrames is how many speech frames the one refinement waits for
	// (about 3 s). After it the correction is locked: the leveler is not
	// asked again in that call.
	LevelSettleFrames = 150
)

// LevelRequest asks the leveler for the correction of one network call, from
// what the endpoint read of the call so far.
type LevelRequest struct {
	Slot int
	Call uint64 // the mode's call id
	// Mode is the mode's name (mode.BM, mode.DMR, mode.TGIF, mode.YSF or
	// mode.NXDN), Src the callsign the network sent (YSF).
	Mode  string
	Src   string
	SrcID uint32
	TG    uint32
	// ActivePowDb is the power mean of the call's loudest-window frames so far
	// on the gain index scale (dmr.GainReading.FramesPowDb), dB.
	ActivePowDb float64
	// MedianDb is the median level of the call's speech frames so far on the
	// same scale (dmr.GainReading.MedianDb), dB.
	MedianDb float64
	// SpeechFrames is how many speech frames MedianDb covers
	// (LevelEarlyFrames at the early question, LevelSpeechFrames at the first,
	// LevelSettleFrames at the last).
	SpeechFrames int
	// Early is set for the early question (LevelEarlyFrames): not a decision.
	// The answer is the call's correction so far (a cut only for a call that
	// is already very hot), and the first decision still follows at
	// LevelSpeechFrames.
	Early bool
	// Bridge is set for a call that came through the Bridge: Mode is the
	// linked mode's name, Src, SrcID and TG are the node's own and mean no
	// talker.
	Bridge bool
}

// SetLeveler sets f to decide the level correction of the calls the net tap
// sees (the same calls: never the echo talkgroup, a parrot or the radio's own
// ID or callsign; the Bridge's calls are included, see LevelRequest.Bridge). Frames go out as they are until the call has
// LevelEarlyFrames speech frames; f then gets the readings over the call so
// far and returns a correction in dB (positive raises, 0 leaves the call),
// which applies to the frames that follow through network.VoiceFrame.GainDb.
// f is asked an early question first, at LevelEarlyFrames speech frames
// (LevelRequest.Early), and once more at LevelSettleFrames speech frames, and
// its answer then stands for the rest of the call. A call with no speech is never asked.
// f runs in the endpoint's loop with its lock held: it must return at once,
// never block and never call the endpoint. A nil f removes the leveler.
func (e *Endpoint) SetLeveler(f func(LevelRequest) float64) {
	e.mu.Lock()
	e.leveler = f
	e.mu.Unlock()
}

// LevelStart names a tapped network call at its header, for SetLevelStart.
type LevelStart struct {
	Slot int
	Call uint64 // the mode's call id
	Mode string // the mode's name (see LevelRequest)
	Src  string // the talker's callsign (YSF)
	// SrcID is the talker's DMR or NXDN ID.
	SrcID uint32
	TG    uint32
}

// SetLevelStart sets f to give a tapped network call its correction at the
// call header, before its first frame, from what the leveler remembers of the
// talker (its callsign on YSF, its ID otherwise): it returns the correction in
// dB and true, or false when the talker is not remembered. The call is then leveled from its first frame
// and the leveler's later answers (see SetLeveler) are still asked for, so
// the call is measured, but a leveler that answers with the same correction
// keeps it for the whole call. It is asked for the same calls as the leveler
// (never the radio's own ID or callsign). f runs in the endpoint's loop with its lock
// held: it must return at once, never block and never call the endpoint. A
// nil f removes it.
func (e *Endpoint) SetLevelStart(f func(LevelStart) (float64, bool)) {
	e.mu.Lock()
	e.levelStart = f
	e.mu.Unlock()
}

// levelFrame feeds one frame of the slot's tapped network call to its level
// meter and asks the leveler at the early, the first and the settle mark. Erasure, tone
// and silence frames, and frames below dmr.SpeechFloorDb, are not speech
// (dmr.GainMeter). Once the leveler has answered the second time the call is
// no longer measured. A Bridge call (netMeasure) is asked about like any
// other, marked LevelRequest.Bridge; it is never "heard back".
//
// It reports whether the frame is a speech frame (LevelMarks.Speech), false
// when the call is not measured: the hold starts at the first one.
func (e *Endpoint) levelFrame(s *slot, data []byte) (speech bool) {
	if e.leveler == nil || !s.netTapOn || s.marks.Done() || e.cfg.Codec != network.CodecAMBE {
		return false
	}
	if !s.netMeasure && e.radioHeardBack(s.m, s.netHdr) {
		return false // the radio heard back (a parrot echo), not another station
	}
	q, ask := s.marks.Add(data)
	speech = s.marks.Speech()
	if !ask {
		return speech
	}
	db := e.leveler(LevelRequest{Slot: s.n, Call: s.netCall, Mode: s.m.Name(), Src: s.netHdr.Src, SrcID: stationHdr(s.m, s.netHdr).SrcID, TG: s.netHdr.TG,
		ActivePowDb: q.ActivePowDb, MedianDb: q.MedianDb, SpeechFrames: q.SpeechFrames, Bridge: s.netMeasure, Early: q.Early})
	if !math.IsNaN(db) && !math.IsInf(db, 0) {
		s.setLevel(db)
	}
	return speech
}

// LevelQuestion is what a call's marks (LevelMarks) read when one is reached:
// the readings of a LevelRequest.
type LevelQuestion struct {
	ActivePowDb, MedianDb float64
	SpeechFrames          int
	Early                 bool
}

// LevelMarks decides when the leveler is asked about one call: it reads the
// call's frames through a gain meter and says, at the early, the first and
// the settle mark, that a question is due (the early mark is not a decision,
// see LevelRequest.Early). It is the endpoint's own bookkeeping and also what
// a replay of a recorded call runs, so both ask at the same frames. The zero
// value is ready; a new call needs a new one.
type LevelMarks struct {
	meter *dmr.GainMeter
	next  int // the speech-frame count that triggers the next question
	check int // the voice-frame count at which the meter is next read
	done  bool
}

func (m *LevelMarks) start() {
	if m.meter == nil {
		m.meter = &dmr.GainMeter{SkipVoice: LevelSkipFrames}
		m.next, m.check = LevelEarlyFrames, LevelEarlyFrames
	}
}

// Done reports whether the last question (the settle mark) was asked: the
// correction is locked.
func (m *LevelMarks) Done() bool { return m.done }

// SkipTo makes the next question the one at speech frames at least n: a call
// whose level was decided by a hold skips the early and first marks.
func (m *LevelMarks) SkipTo(n int) {
	m.start()
	m.next = max(m.next, n)
	m.check = max(m.check, n)
}

// Speech reports whether the frame Add was last given is a speech frame (a
// voice frame above dmr.SpeechFloorDb), the gain index's cheap test for the
// first word of a call.
func (m *LevelMarks) Speech() bool { return m.meter != nil && m.meter.LastSpeech() }

// Add feeds one AMBE+2 frame of the call and returns the question the frame
// makes due, if any. Erasure, tone and silence frames, and frames below
// dmr.SpeechFloorDb, are not speech (dmr.GainMeter).
func (m *LevelMarks) Add(data []byte) (LevelQuestion, bool) {
	if m.done {
		return LevelQuestion{}, false
	}
	m.start()
	m.meter.Add(dmr.AMBE(data))
	// Reading the meter is O(call length): only look when the voice frames
	// could have reached the next mark.
	if m.meter.VoiceFrames() < m.check {
		return LevelQuestion{}, false
	}
	r := m.meter.Result()
	if r.MedianFrames < m.next {
		// At least that many more voice frames are needed.
		m.check = m.meter.VoiceFrames() + m.next - r.MedianFrames
		return LevelQuestion{}, false
	}
	early := m.next == LevelEarlyFrames
	switch m.next {
	case LevelEarlyFrames:
		m.next = LevelSpeechFrames
		m.check = m.meter.VoiceFrames() + LevelSpeechFrames - r.MedianFrames
	case LevelSpeechFrames:
		m.next = LevelSettleFrames
		m.check = m.meter.VoiceFrames() + LevelSettleFrames - r.MedianFrames
	default:
		m.done = true
	}
	return LevelQuestion{ActivePowDb: r.FramesPowDb, MedianDb: r.MedianDb, SpeechFrames: r.MedianFrames, Early: early}, true
}

// LevelRampFrames is how many frames (about 0.5 s) a change of the correction
// takes to reach its new value once the call is on the air: the gain moves in
// equal steps in dB instead of jumping. The first correction of a call that
// was held, and a remembered one, apply at once: nothing has played yet.
const LevelRampFrames = 25

// LevelRamp is the gain a call carries on its way to the radio: it follows
// the correction the leveler wants (Set) in equal steps of dB, one per frame
// written (Step), so a change once the call is on the air is eased in. The
// endpoint's slots and a replay of a recorded call both use it.
type LevelRamp struct {
	levelDb  float64 // the correction wanted now
	gainDb   float64 // what the frames carry (network.VoiceFrame.GainDb)
	rampStep float64 // dB per frame while gainDb is moving to levelDb
}

// Want is the correction the leveler wants now, Gain what the frames carry.
func (r *LevelRamp) Want() float64 { return r.levelDb }
func (r *LevelRamp) Gain() float64 { return r.gainDb }

// Set sets the correction the call wants. Before the call is on the air
// (onAir false) the frames carry it at once; once frames have gone out it is
// reached in frames steps (Step), also when a change comes while the last one
// is still under way.
func (r *LevelRamp) Set(db float64, onAir bool, frames int) {
	r.levelDb = db
	if !onAir || frames <= 0 {
		r.gainDb, r.rampStep = db, 0
		return
	}
	r.rampStep = math.Abs(db-r.gainDb) / float64(frames)
}

// Release puts the call on the air: nothing has been played yet, so the
// frames start at the correction as it is now, with no ramp.
func (r *LevelRamp) Release() { r.gainDb, r.rampStep = r.levelDb, 0 }

// Step moves the gain one frame toward the correction.
func (r *LevelRamp) Step() {
	d := r.levelDb - r.gainDb
	if d == 0 {
		return
	}
	if r.rampStep <= 0 || math.Abs(d) <= r.rampStep {
		r.gainDb = r.levelDb
		return
	}
	r.gainDb += math.Copysign(r.rampStep, d)
}

// setLevel sets the correction the call wants (see LevelRamp.Set): the
// frames carry it at once while the call is not on the air.
func (s *slot) setLevel(db float64) {
	s.ramp.Set(db, s.state == StateNet && s.txFrames > 0, LevelRampFrames)
}

// stepGain moves the gain one frame toward the correction.
func (s *slot) stepGain() { s.ramp.Step() }

// LevelHold lets the leveler hold back the speech of a new station's network
// call until it knows the call's level from decoded audio, so the first words
// are not played at full level before a decision. The call's leading silence
// (key-up before the first word) is not held: it keys the radio and plays as
// usual, and the hold starts at the first speech frame (LevelMarks.Speech). The three functions run in the
// endpoint's loop with its lock held: they must return at once, never block
// and never call the endpoint. The decision comes from another goroutine (the
// meter that decodes the call), so the endpoint never waits on it: it polls
// on every voice frame of the call and every housekeeping tick (20 ms),
// whatever frames arrive, and the answer is a value the meter published under
// its own lock.
type LevelHold struct {
	// Begin is asked at the header of a tapped, leveled call whose station
	// has no remembered level (SetLevelStart said no, or is not set; never a
	// Bridge call, an own, echo or parrot call). It returns true to hold the
	// call: from its first speech frame its frames are queued and not played
	// (a call that opens with speech stays unkeyed, one that keyed on leading
	// silence stays keyed and is fed silence). False plays the call as before,
	// leveled from the gain index estimate.
	Begin func(LevelStart) bool
	// Poll is asked while the call's speech is held: Ready with the correction when
	// the decision is made, Fallback when it will not come (the decoder
	// failed or fell behind), neither to keep waiting.
	Poll func(slot int, call uint64) HoldPoll
	// Done, if set, is told when the hold ends, however it ends, with how
	// long it lasted (from the call's first speech frame; 0 when the call
	// ended before any).
	Done func(slot int, call uint64, held time.Duration)
}

// HoldPoll is the answer of LevelHold.Poll.
type HoldPoll struct {
	Ready    bool
	Db       float64 // the correction, with Ready
	Fallback bool
}

// SetLevelHold sets h to hold new stations' calls for a decision from decoded
// audio (see LevelHold). A held call keeps its speech off the air, with all
// its frames queued in order, until the decision is Ready (the frames then all
// go out at that correction from the first, and the early and first questions
// of SetLeveler are skipped: the call is decided), until Poll says Fallback,
// until Config.LevelHoldMax has passed since its first speech frame, or until the
// call ends or stalls; then it plays at the correction the gain index
// estimate gave so far (the early mark, and the first decision, still ask
// SetLeveler while the call is held), 0 if none. Calls that are not held
// start as usual after Config.Prebuffer frames. A nil h removes the hold.
func (e *Endpoint) SetLevelHold(h *LevelHold) {
	e.mu.Lock()
	e.levelHold = h
	e.mu.Unlock()
}

// holdCheck polls the held call and ends the hold when the decision is ready,
// will not come, the limit has passed, or force is set (the call ends or
// stalls).
func (e *Endpoint) holdCheck(s *slot, now time.Time, force bool) {
	if !s.hold || s.holdStart.IsZero() && !force {
		return // not held, or no speech yet: the call plays its leading silence
	}
	var p HoldPoll
	if e.levelHold != nil && e.levelHold.Poll != nil {
		p = e.levelHold.Poll(s.n, s.netCall)
	} else {
		p.Fallback = true
	}
	switch {
	case p.Ready && !math.IsNaN(p.Db) && !math.IsInf(p.Db, 0):
		e.holdEnd(s, now, "decoded")
		// Nothing has played yet: the correction applies to every held frame.
		s.setLevel(p.Db)
		s.marks.SkipTo(LevelSettleFrames)
	case p.Ready, p.Fallback:
		e.holdEnd(s, now, "fallback")
	case force:
		e.holdEnd(s, now, "ended")
	case !s.holdStart.IsZero() && now.Sub(s.holdStart) >= e.cfg.LevelHoldMax:
		e.holdEnd(s, now, "timeout")
	}
	if !s.hold && s.state == StateNet {
		e.playHeld(s)
	}
}

// holding reports whether the call's speech is being held: its first speech
// frame has come and the hold has not ended.
func (s *slot) holding() bool { return s.hold && !s.holdStart.IsZero() }

// playHeld writes the speech queued during a hold on a keyed call, in order,
// at the correction as it is now: nothing of the speech has played, so there
// is no ramp. (An unkeyed call's queue is its prebuffer, written by startNetTX.)
func (e *Endpoint) playHeld(s *slot) {
	s.ramp.Release()
	q := s.held
	s.held = nil
	for _, d := range q {
		e.write(s, d)
	}
}

// holdEnd ends the hold of the call and tells the hold how long it lasted.
func (e *Endpoint) holdEnd(s *slot, now time.Time, why string) {
	s.hold = false
	var held time.Duration
	if !s.holdStart.IsZero() {
		held = now.Sub(s.holdStart)
	}
	if e.levelHold != nil && e.levelHold.Done != nil {
		e.levelHold.Done(s.n, s.netCall, held)
	}
	e.log.Debug("rf: held call released", "slot", s.n, "src", s.netHdr.SrcID, "why", why, "held", held.Round(time.Millisecond), "frames", len(s.pre))
}
