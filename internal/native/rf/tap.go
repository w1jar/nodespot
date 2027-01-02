package rf

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	imbecodec "github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/native/audio"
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
	// Decoded is set for a call the Bridge decodes for its mode: PCM is the
	// frame's audio, nil when it did not decode. It must not be decoded again
	// on the same vocoder: a decoder builds each frame on the one before, so
	// a second copy of the frames in between spoils the audio of both.
	Decoded bool
	PCM     *audio.Frame
}

// SetTap sets f to see a copy of every RF voice frame and call end that is
// passed on (or shown with no mode), for a listener that measures the audio.
// It is not given the calls the radio makes to the node itself (mode
// switches), nor frames after a TX timeout. f runs in the endpoint's loop
// with its lock held: it must return at once, never block and never call
// the endpoint. A nil f removes the tap. The calls of a Bridge with a Decoded
// hook do not come here: the Bridge gives them to its hook, decoded.
func (e *Endpoint) SetTap(f func(TapEvent)) {
	e.mu.Lock()
	e.tap = f
	e.mu.Unlock()
}

// tapRF gives ev, of an RF call to m, to the tap. Called with mu.
func (e *Endpoint) tapRF(m mode.FrameMode, ev TapEvent) {
	if b, ok := unshared(m).(*Bridge); e.tap == nil || ok && b.c.Decoded != nil {
		return
	}
	e.tap(ev)
}

// NetTapEvent is a copy of what a network sent to the radio on one call: a
// voice frame, or the end of the call. Only frames that came from a real
// network as they are are copied: a DMR network (BrandMeister, TGIF, DMR+),
// the YSF, NXDN or P25 mode on its own hat, or a YSF or NXDN
// reflector's calls through a Reflector to another hat (Mode is then the
// reflector's mode, Src its callsign and SrcID the caller's NXDN ID, 0 on
// YSF: never the DMR ID the Reflector maps it to). Never audio the node
// encoded itself (the Bridge, announcements, test tones). A parrot's playback
// (the Parrot mode, an echo or parrot target) is copied, marked Echo.
type NetTapEvent struct {
	Slot int
	Call uint64 // the mode's call id
	// Mode is the mode's name (mode.BM, mode.DMR, mode.TGIF, mode.YSF,
	// mode.NXDN or mode.P25).
	Mode  string
	Src   string // the talker's callsign, as the network sent it (YSF)
	SrcID uint32 // the talker's DMR or NXDN ID (0 on YSF)
	TG    uint32 // the call's talkgroup (or the target ID of a private call)
	// RadioID is the source ID of the radio's last RF call (0 when none
	// yet): a call from it is an echo of the radio itself.
	RadioID uint32
	// Echo is set when the call is the radio heard back: from the radio's
	// own ID, or on YSF from its own callsign, or it is a parrot's or the
	// echo talkgroup's playback. Not another station: not leveled, but heard.
	Echo bool
	// End marks the end of the call (no frame is then set).
	End bool
	// Codec says which frame is set: Frame (AMBE+2) or, on a P25 hat
	// (network.CodecIMBE), IMBE.
	Codec network.Codec
	Frame [dmr.AMBELen]byte
	IMBE  [p25.IMBELen]byte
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

// NetSentEvent tells what became of tapped network voice frames (NetTapEvent)
// after the leveler and the prebuffer: N frames of the call were handed to the
// radio for transmission (Sent), or were discarded and will never be sent (the
// leveler's speech gate dropped them, the prebuffer was dropped, the radio
// refused the call, the TX timeout cut it, the radio rejected the frame). The
// events come in the order of the tapped frames, so the n-th tapped frame of a
// call is sent or dropped by the n-th frame the events account for. Silence
// the endpoint adds itself (fill) is not a tapped frame and is never counted.
// A listener uses it to play the call in step with the radio.
type NetSentEvent struct {
	Slot int
	Call uint64 // the mode's call id, as in NetTapEvent
	Sent bool   // true: handed to the radio; false: discarded
	N    int
	// Silent is set on a sent frame the leveler marked silent: the radio gets
	// it as silence, so a listener should hear silence too.
	Silent bool
}

// SetNetSent sets f to see NetSentEvents. f runs in the endpoint's loop with
// its lock held: it must return at once, never block and never call the
// endpoint. A nil f removes it.
func (e *Endpoint) SetNetSent(f func(NetSentEvent)) {
	e.mu.Lock()
	e.netSent = f
	e.mu.Unlock()
}

// netSentEmit reports n tapped frames of the slot's call as sent or dropped.
func (e *Endpoint) netSentEmit(s *slot, sent bool, n int, silent ...bool) {
	if n > 0 && e.netSent != nil {
		e.netSent(NetSentEvent{Slot: s.n, Call: s.netCall, Sent: sent, N: n, Silent: sent && len(silent) > 0 && silent[0]})
	}
}

// discardPre drops the prebuffered frames of the slot's call, telling the
// listener the tapped ones will never be sent.
func (e *Endpoint) discardPre(s *slot) {
	n := 0
	for _, q := range s.pre {
		if q.tapped {
			n++
		}
	}
	s.pre = nil
	e.netSentEmit(s, false, n)
}

// SetEchoRoom sets f, which says whether the Beacon (QSO One) mode m is tuned
// to an echo room for the call h: a room whose favorite name or a setting
// makes it one (the target's own name is checked here). QSO One sends its app
// users' calls under the radio's own DMR ID too, so on Beacon such a call is
// the radio heard back only in an echo room. f runs with the endpoint's lock
// held: it must return at once and never call the endpoint. With no f (nil),
// only a target named like an echo room is one.
func (e *Endpoint) SetEchoRoom(f func(m mode.FrameMode, h network.CallHeader) bool) {
	e.mu.Lock()
	e.echoRoom = f
	e.mu.Unlock()
}

// BeaconAir is how the header of a Beacon (QSO One) call is shown to the radio
// (SetBeaconAir). Only the header the radio gets changes: the loop guard, the
// leveler, the tap and the last-heard list keep the call as the network sent it.
type BeaconAir struct {
	// OwnID is the node's own DMR ID on the network (0: unknown, only the
	// radio's last RF source ID is taken as the node's own).
	OwnID uint32
	// ZeroAppID sends a call under the own ID that is not an echo (QSO One
	// sends its app users' calls so) to the radio with source ID 0.
	ZeroAppID bool
	// ShowRoom shows a group call to TG 9 (ctl.BeaconTalkTG) on the number of
	// the room the mode is tuned to; with no room it stays TG 9.
	ShowRoom bool
}

// SetBeaconAir sets how a Beacon call's header is shown to the radio. It
// applies from the next call.
func (e *Endpoint) SetBeaconAir(a BeaconAir) {
	e.mu.Lock()
	e.beaconAir = a
	e.mu.Unlock()
}

// airHeader is the header h to put on the air for the network call orig on
// mode m: h as it is, but a Beacon call may show source ID 0 (an app user, not
// an echo) and the tuned room instead of TG 9 (see BeaconAir). The echo
// decision is made on orig, the call as the network sent it.
func (e *Endpoint) airHeader(m mode.FrameMode, orig, h network.CallHeader) network.CallHeader {
	a := e.beaconAir
	if mode.BaseOf(m.Name()) != mode.Beacon || !a.ZeroAppID && !a.ShowRoom {
		return h
	}
	if a.ZeroAppID && h.SrcID != 0 && (h.SrcID == a.OwnID || h.SrcID == e.radioSrc) &&
		!(IsParrotTarget(m.Name(), m.Status().Target) || e.echoRoom != nil && e.echoRoom(m, orig)) {
		h.SrcID = 0
	}
	if a.ShowRoom && !h.Private && h.TG == ctl.BeaconTalkTG {
		if t := m.Status().Target; t != nil {
			if id, err := strconv.ParseUint(strings.TrimSpace(t.ID), 10, 32); err == nil && id != 0 && fitsRadio(m, uint32(id)) {
				h.TG = uint32(id)
			}
		}
	}
	return h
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

// radioHeardBack reports whether the network call h on mode m
// is from the radio itself (its last RF call's ID, or on YSF its callsign),
// an echo and not another station.
func (e *Endpoint) radioHeardBack(m mode.FrameMode, h network.CallHeader) bool {
	if parrotCall(m, h) {
		return true
	}
	if m.Name() == mode.YSF {
		c := StationCall(h.Src)
		return c != "" && c == e.radioCall
	}
	switch r := unshared(m).(type) {
	case *Reflector:
		return false // SrcID is the radio's side here, and the reflector's ID is not the radio's
	case *Readdress:
		if r.c.Air.Calls {
			if c := StationCall(h.Src); c == "" || c != e.radioCall {
				return false
			}
		} else if h.LoopExempt || h.SrcID == 0 || h.SrcID != e.radioSrc {
			return false // LoopExempt: the node's ID, for a caller with none
		}
	default:
		if h.SrcID == 0 || h.SrcID != e.radioSrc {
			return false
		}
	}
	if mode.BaseOf(m.Name()) == mode.Beacon {
		// QSO One puts the radio's own ID on its app users' calls too: an echo
		// only in an echo room.
		return IsParrotTarget(m.Name(), m.Status().Target) || e.echoRoom != nil && e.echoRoom(m, h)
	}
	return true
}

// stationHdr is the header h of a call on m as the leveler names its talker:
// as it is, but for a Reflector call, whose SrcID is an ID of the radio's
// side (or the node's own when the caller has none), it is the caller's ID on
// the reflector's side (CallHeader.OrigID; 0 on YSF), and for a Readdress
// call to an NXDN radio it is the caller's DMR ID, so the station is the
// original one.
func stationHdr(m mode.FrameMode, h network.CallHeader) network.CallHeader {
	switch r := unshared(m).(type) {
	case *Reflector:
		h.SrcID = h.OrigID
	case *Readdress:
		if r.c.Air.OwnIDs {
			h.SrcID = h.OrigID
		}
	}
	return h
}

// netTapped reports whether the network call h on mode m is copied to the net
// tap: a real station's call passed through as it is: m is a DMR network on a hat with the same frames, the YSF,
// NXDN or P25 mode on its own hat, or a Reflector, which carries a YSF or NXDN
// reflector's real AMBE+2 frames to a radio of another mode. Never a Bridge,
// which carries audio the node encoded itself: its AGC levels that, and it has
// a tap of its own for the listeners. The Parrot mode's playback (rf.Parrot)
// is copied too, marked Echo (see parrotCall); its recording phase is an RF call, never
// tapped here. A call to the DMR echo talkgroup
// or to a target named like a parrot (YSF reflector 22022, NXDN talkgroup 10)
// is copied too, marked Echo (see parrotCall): the leveler skips it, but a
// listener hears the playback. A Reflector call's talker is the original YSF
// or NXDN station (stationHdr).
func netTapped(m mode.FrameMode, h network.CallHeader) bool {
	if m == nil {
		return false
	}
	if _, ok := unshared(m).(*Bridge); ok {
		return false
	}
	switch mode.BaseOf(m.Name()) {
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon, mode.YSF, mode.NXDN, mode.P25, mode.EchoTest:
		return true
	}
	return false
}

// parrotCall reports whether the network call h on mode m is a parrot's or
// the DMR echo talkgroup's playback: the radio heard back by design, never
// another station.
func parrotCall(m mode.FrameMode, h network.CallHeader) bool {
	switch mode.BaseOf(m.Name()) {
	case mode.EchoTest:
		return true // the Parrot mode's own playback (rf.Parrot)
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon:
		if h.TG == EchoTG {
			return true
		}
	}
	return IsParrotTarget(m.Name(), m.Status().Target)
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
			RadioID: e.radioSrc, End: true})
	}
}

// LevelStart names a tapped network call at its header, for SetLevelFollow.
type LevelStart struct {
	Slot int
	Call uint64 // the mode's call id
	Mode string // the mode's name
	Src  string // the talker's callsign (YSF)
	// SrcID is the talker's DMR or NXDN ID.
	SrcID uint32
	TG    uint32
}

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
// SetLeveler): the calls of a DMR network, the YSF, NXDN or P25 mode on
// its own hat, or a Reflector's. It is one loop with two parts, run in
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
	lv     float64 // the gain index level (gainReader), dB
	speech bool
	// read is set for a frame the follower read (followFrame): only then does
	// speech say anything (a frame that is not speech is silent).
	read bool
	// tapped is set when the net tap copied the frame (a NetSentEvent follows).
	tapped bool
	// at is when the frame came from the network (zero for the node's own
	// silence).
	at time.Time
}

// gainReader reads the gain index level of a call's frames, one by one: AMBE+2
// (dmr.GainMeter) or P25's IMBE (imbe.GainLevel), on the same scale.
type gainReader struct {
	codec network.Codec
	ambe  dmr.GainMeter
}

// read is the level (dB) of the call's next frame, and whether it is a voice
// frame.
func (g *gainReader) read(data []byte) (lv float64, voice bool) {
	if g.codec == network.CodecIMBE {
		return imbecodec.GainLevel([p25.IMBELen]byte(data))
	}
	g.ambe.Add(dmr.AMBE(data))
	return g.ambe.LastLevel()
}

// followFrame reads one frame of a followed call (its gain index level, whether
// it is a speech frame) and polls the meter for the correction to follow.
func (e *Endpoint) followFrame(s *slot, data []byte) qframe {
	lv, voice := s.gm.read(data)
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

// fitsRadio reports whether the radio m is linked to can be sent talkgroup tg.
func fitsRadio(m mode.FrameMode, tg uint32) bool {
	r, ok := unshared(m).(*Readdress)
	return !ok || r.c.Air.fitTG(tg, r.c.TalkTG) == tg
}
