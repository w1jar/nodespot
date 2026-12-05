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
	e.followDone(s)
	if e.netTap != nil {
		e.netTap(NetTapEvent{Slot: s.n, Call: s.netCall, Mode: s.m.Name(), Src: s.netHdr.Src, SrcID: stationHdr(s.m, s.netHdr).SrcID, TG: s.netHdr.TG,
			RadioID: e.radioSrc, Measure: s.netMeasure, End: true})
	}
}

// A Bridge call's leveler decides on speech, not on time: the first moments of
// a call are often key-up silence and breath, and the decoder's gain recursion
// starts at 0, so the first frames read far too low. It may cut a call that is
// already very hot early, decides once, refines once and then holds the level
// for the rest of the call. (Other network calls are followed instead, see
// SetLevelFollow and Follower.)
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

// SetLeveler sets f to decide the level correction of the Bridge's calls
// (AllStar, EchoLink, P25, M17, analog: NetTapEvent.Measure, LevelRequest.Bridge).
// Frames go out as they are until the call has LevelEarlyFrames speech frames;
// f then gets the readings over the call so far and returns a correction in dB
// (positive raises, 0 leaves the call), which applies to the frames that follow
// through network.VoiceFrame.GainDb. f is asked an early question first, at
// LevelEarlyFrames speech frames (LevelRequest.Early), and once more at
// LevelSettleFrames speech frames, and its answer then stands for the rest of
// the call. A call with no speech is never asked. Every other network call is
// leveled by SetLevelFollow. f runs in the endpoint's loop with its lock held:
// it must return at once, never block and never call the endpoint. A nil f
// removes the leveler.
func (e *Endpoint) SetLeveler(f func(LevelRequest) float64) {
	e.mu.Lock()
	e.leveler = f
	e.mu.Unlock()
}

// LevelStart names a tapped network call at its header, for SetLevelFollow.
type LevelStart struct {
	Slot int
	Call uint64 // the mode's call id
	Mode string // the mode's name (see LevelRequest)
	Src  string // the talker's callsign (YSF)
	// SrcID is the talker's DMR or NXDN ID.
	SrcID uint32
	TG    uint32
}

// levelFrame feeds one frame of the slot's tapped Bridge call to its level
// meter and asks the leveler at the early, the first and the settle mark.
// Erasure, tone and silence frames, and frames below dmr.SpeechFloorDb, are not
// speech (dmr.GainMeter). Once the leveler has answered the second time the
// call is no longer measured. Other calls are followed (followFrame).
func (e *Endpoint) levelFrame(s *slot, data []byte) {
	if e.leveler == nil || !s.netTapOn || !s.netMeasure || s.marks.Done() || e.cfg.Codec != network.CodecAMBE {
		return
	}
	q, ask := s.marks.Add(data)
	if !ask {
		return
	}
	db := e.leveler(LevelRequest{Slot: s.n, Call: s.netCall, Mode: s.m.Name(), Src: s.netHdr.Src, SrcID: stationHdr(s.m, s.netHdr).SrcID, TG: s.netHdr.TG,
		ActivePowDb: q.ActivePowDb, MedianDb: q.MedianDb, SpeechFrames: q.SpeechFrames, Bridge: true, Early: q.Early})
	if !math.IsNaN(db) && !math.IsInf(db, 0) {
		s.setLevel(db)
	}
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
// was held apply at once: nothing has played yet.
const LevelRampFrames = 25

// LevelRamp is the gain a call carries on its way to the radio: it follows
// the correction the leveler wants (Set) in equal steps of dB, one per frame
// written (Step), so a change once the call is on the air is eased in. The
// endpoint's slots use it for a Bridge call (any other call has a Follower).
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

// FollowBegin is the answer of LevelFollow.Begin.
type FollowBegin struct {
	// Follow is set to level the call (false plays it untouched).
	Follow bool
	// Known is set for a station the meter remembers: the call starts at Db, the
	// correction of its remembered level, with no hold. Otherwise the call
	// starts at 0 (or is held first, with Hold).
	Known bool
	Db    float64
	// Hold holds the call's speech, from its first speech frame, until Poll says
	// Release (no time limit) or the call ends.
	Hold bool
	// Params are the follower's numbers for the call (the limiter's reference
	// needs the call's target and gap).
	Params FollowParams
}

// FollowPoll is the answer of LevelFollow.Poll.
type FollowPoll struct {
	// Have is set when Db is a correction to follow, from the decoded audio.
	// Without it the follower holds the correction it has.
	Have bool
	Db   float64
	// Stop is set when the decoder failed or fell behind: the call is not
	// leveled, and the follower stays at the correction it has now (a
	// remembered station's, else 0 dB). It comes with Release.
	Stop bool
	// Release ends a hold: the call has enough decoded speech, or the decoder
	// will not decide (it failed, or fell behind: Stop).
	Release bool
}

// FollowDone is what LevelFollow.Done is told when a followed call ends.
type FollowDone struct {
	// Held is how long the call was held, from its first speech frame (0 when it
	// was not held, or ended before any speech).
	Held time.Duration
	// Stats are what the follower and limiter did.
	Stats FollowStats
}

// LevelFollow levels the network calls the net tap sees, but a Bridge's (see
// SetLeveler): the calls of a DMR network on a DMR hat, the YSF or NXDN mode on
// a YSF or NXDN hat, or a Reflector's. It is one loop with two parts, run in
// the endpoint for every frame it writes (Follower):
//
//   - a slow follower: the meter that decodes the call publishes the correction
//     it wants (FollowPoll) and the endpoint moves the call's applied correction
//     toward it at FollowRateDb per frame, so the call settles at one level
//     gradually;
//   - a fast limiter: a frame whose gain index level is more than LimitThreshDb
//     above the call's running level (the power mean of its last LimitRefFrames
//     speech frames, on the same scale, so the gain index bias cancels) is cut
//     by the excess, at once, and the cut releases over LimitReleaseFrames. The
//     limiter works on the frames released from a hold too.
//
// The decision comes from another goroutine (the meter that decodes the call),
// so the endpoint never waits on it: it polls on every voice frame of the call
// and every housekeeping tick (20 ms) while the call is held, and the answer is
// a value the meter published under its own lock. The three functions run in
// the endpoint's loop with its lock held: they must return at once, never
// block and never call the endpoint.
//
// The speech gate: a followed call's leading silence (key-up, breath, every
// frame before its first speech frame, a voice frame above dmr.SpeechFloorDb on
// the gain index scale) is dropped, and the radio is not keyed until that
// frame. A call with no speech frame never keys the radio (an AirSilent event
// reports it). From the first speech frame on nothing is dropped: pauses
// between words play as they came. Frames that carry no speech are marked
// (network.VoiceFrame.Silent), so the radio can drop the ones still queued when
// the call ends.
//
// A new station's speech is held from its first speech frame (all its frames
// queued in order, nothing on the air) until Poll says Release, with no time
// limit, or the call ends or stalls; the call then starts at the correction
// Poll gave (0 if the decoder failed or fell behind; at the end, the decoded
// level so far, or 0 with nothing) and its queue is handed to the
// radio, which paces it onto the air at the real-time rate. A remembered
// station is not held: it keys on its first speech frame at its remembered
// correction.
type LevelFollow struct {
	// Begin is asked at the header of a tapped network call (never a Bridge call,
	// nor the radio's own, echo or parrot call).
	Begin func(LevelStart) FollowBegin
	// Poll gives the meter's latest word on the call. last is set when the hold is
	// ending without a Release (the call ended or stalled): the best correction
	// there is, from the decoded speech so far (none: 0).
	Poll func(slot int, call uint64, last bool) FollowPoll
	// Done, if set, is told once when the call's tap ends, before the tap's end
	// event, with what the call's follower did.
	Done func(slot int, call uint64, d FollowDone)
}

// SetLevelFollow sets f to level the network calls the net tap sees (see
// LevelFollow). A nil f removes it. Calls already on the air keep their state.
func (e *Endpoint) SetLevelFollow(f *LevelFollow) {
	e.mu.Lock()
	e.levelFollow = f
	e.mu.Unlock()
}

// qframe is a frame of a network call on its way to the radio, with the gain
// index reading the limiter needs (queued frames keep it, so a held frame is
// limited by its own level when it is finally written).
type qframe struct {
	d      []byte
	lv     float64 // the gain index level (dmr.GainMeter), dB
	speech bool
	// read is set for a frame the follower read (followFrame): only then does
	// speech say anything (a frame that is not speech is silent).
	read bool
	// at is when the frame came from the network (zero for the node's own
	// silence).
	at time.Time
}

// followFrame reads one frame of a followed call (its gain index level, whether
// it is a speech frame) and polls the meter for the correction to follow.
func (e *Endpoint) followFrame(s *slot, data []byte) qframe {
	s.gm.Add(dmr.AMBE(data))
	lv, voice := s.gm.LastLevel()
	if !s.hold {
		e.followPoll(s, false)
	}
	return qframe{d: data, lv: lv, speech: voice && lv > dmr.SpeechFloorDb, read: true}
}

// followPoll asks the meter for the call's wanted correction and passes it to
// the follower.
func (e *Endpoint) followPoll(s *slot, last bool) FollowPoll {
	var p FollowPoll
	if e.levelFollow != nil && e.levelFollow.Poll != nil {
		p = e.levelFollow.Poll(s.n, s.netCall, last)
	} else {
		p.Release = true
	}
	switch {
	case p.Stop:
		s.fol.Freeze() // not leveled: the gain stays where it is
	case p.Have && !math.IsNaN(p.Db) && !math.IsInf(p.Db, 0):
		s.fol.Want(p.Db)
	}
	return p
}

// followDone tells the hook what a followed call did, once.
func (e *Endpoint) followDone(s *slot) {
	if s.fol == nil || s.folDone {
		return
	}
	s.folDone = true
	if e.levelFollow != nil && e.levelFollow.Done != nil {
		e.levelFollow.Done(s.n, s.netCall, FollowDone{Held: s.heldFor, Stats: s.fol.Stats()})
	}
}

// holdCheck polls the held call and ends the hold when the meter says Release
// (it has HatHoldSpeech of decoded speech, or it failed or fell behind: Stop), or
// force is set (the call ends or stalls). There is no time limit: a new
// station is held until its level is known.
func (e *Endpoint) holdCheck(s *slot, now time.Time, force bool) {
	if !s.hold || s.holdStart.IsZero() && !force {
		return // not held, or no speech yet: nothing is queued
	}
	p := e.followPoll(s, false)
	why := ""
	switch {
	case p.Release && p.Stop:
		why = "failed"
	case p.Release:
		why = "decoded"
	case force:
		why = "ended"
	default:
		return
	}
	if !p.Release {
		e.followPoll(s, true) // the best correction there is
	}
	e.holdEnd(s, now, why)
	s.fol.Jump() // nothing has played yet: the call starts at the correction
}

// holding reports whether the call's speech is being held: its first speech
// frame has come and the hold has not ended.
func (s *slot) holding() bool { return s.hold && !s.holdStart.IsZero() }

// holdEnd ends the hold of the call.
func (e *Endpoint) holdEnd(s *slot, now time.Time, why string) {
	s.hold = false
	if !s.holdStart.IsZero() {
		s.heldFor = now.Sub(s.holdStart)
	}
	e.log.Debug("rf: held call released", "slot", s.n, "src", s.netHdr.SrcID, "why", why, "held", s.heldFor.Round(time.Millisecond), "frames", len(s.pre))
}
