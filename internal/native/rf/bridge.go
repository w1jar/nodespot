package rf

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	imbecodec "github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// StartFailLimit is how many encodes in a row must fail at the start of a call
// from the mode before the Bridge gives up on the call (the software AMBE
// vocoder is not answering): no call is keyed, rather than keying the
// radio on silence. A frame counts as encoded only when the vocoder coded it
// (vocoder.EncodeChecked): the silence it puts in place of a frame it did not
// answer in time is a failure. The radio's call starts with the first frame
// coded. A failure later in a call is filled with silence.
const StartFailLimit = 5

// Pacing of the audio and the end of a call from the mode. A call from the
// mode ends when no audio has come for QuietGap and the mode no longer says
// it is talking, or for MaxGap whatever it says.
const (
	QuietGap = 100 * time.Millisecond
	MaxGap   = 500 * time.Millisecond
)

// BridgeConfig configures a Bridge.
type BridgeConfig struct {
	// Mode is the mode the radio reaches through audio: one with no voice
	// frames (ASL, EchoLink), or one whose frames are not the radio's and
	// which codes the audio itself (P25 and M17; on a P25 radio the DMR
	// networks, YSF and NXDN). The mode is not used as a mode.FrameMode
	// here: the Bridge uses its Send and Recv.
	Mode mode.Mode
	// Air is the radio.
	Air HatAir
	// AMBE is the software AMBE vocoder: it decodes the radio's frames to
	// audio and encodes the mode's audio to frames. A P25 radio does not
	// need it: the IMBE coder is built in.
	AMBE vocoder.AMBE
	// Slot is the DMR slot the mode's calls reach the radio on.
	Slot int
	// UnlinkTG is the talkgroup a private call to unlinks the mode (0 takes
	// DefaultUnlinkTG). A group call to it links the target of that number
	// like any other, unless Air.GroupUnlink.
	UnlinkTG uint32
	// TalkTG is the talk-through talkgroup (0: none): a group call to it
	// talks on what the mode is linked to now and never links (see
	// mode.DialPlan.TalkTG).
	TalkTG uint32
	// Target maps a dialed number (the talkgroup of a group call) to the
	// target to link (mode.DialTarget,
	// with a reflector list's address when the mode needs one).
	Target func(n uint32) (mode.Target, error)
	// Link links Mode to a target, Unlink drops the link. Both are needed.
	Link   func(t mode.Target) error
	Unlink func() error
	// CallOf names the callsign of a radio's ID ("" unknown), to report an RF
	// call's talker when the radio sent only its ID (all but a YSF radio do);
	// IDOf is the reverse, for a call from the mode sent to the radio (0
	// unknown: the talker's own ID, else StationID).
	CallOf    func(id uint32) string
	IDOf      func(call string) uint32
	StationID uint32
	// ZeroFallback makes a caller with no ID of their own carry source ID 0
	// instead of StationID (LoopExempt is set either way).
	ZeroFallback bool
	// Pace is the time between audio frames sent to the mode (default 20 ms,
	// the frame length: the radio's frames come in bursts of three).
	Pace time.Duration
	// OnTalk, when set, receives a talk start and a talk end event (Mode the
	// mode's name, Talker Via "rf") for each RF call passed to the mode, so
	// the radio's own call shows in Now calling and Last heard under the
	// mode. The mode reports no talker for audio it is sent. It is called
	// with the RF endpoint's lock held: it must not call the endpoint.
	OnTalk func(mode.Event)
	// Tap, when set, receives the audio of both directions as the Bridge
	// handles it (the radio's calls after the AGC, the mode's audio on its way
	// to the radio), for listening in the browser. It is called from the
	// audio pumps and must not block.
	Tap func(f *audio.Frame)
	// Decoded, when set, receives every AMBE+2 frame of the radio's calls with
	// the audio the Bridge decoded from it, before any gain, and the end of
	// each call (see TapEvent.Decoded). Sent receives the same calls' audio as
	// the mode gets it. Both are called from the audio pump and must not block.
	Decoded func(TapEvent)
	Sent    func(f *audio.Frame)
	// Levels are the audio levels of the Bridge (see Levels); SetLevels
	// changes them while it runs.
	Levels Levels
	Now    func() time.Time
	Logger *slog.Logger
}

// Bridge makes any mode usable from the hat's radio as audio, by decoding the
// radio's voice frames (AMBE+2 with the software AMBE vocoder, or P25's IMBE)
// and encoding the mode's audio to them. It is a mode.FrameMode of the
// radio's codec, so the RF endpoint links it to a slot like a mode that
// carries the frames; the mode itself is not touched.
//
// A group call to talkgroup N dials the target numbered N (no prefix):
// the mode is linked to it first, unless it already is, and the call talks on
// it. A call with no talkgroup (a YSF radio sends none) talks on what is
// linked. A private call to the unlink talkgroup unlinks the mode. Other
// private calls and the echo test are not passed on.
//
// The other way, the mode's audio reaches the radio as a group call on
// Slot, to the talkgroup of the target the mode is linked to (the number
// dialed to link it; see mode.LinkedTG), whether it was linked from the
// radio or elsewhere. A call from the mode starts
// with its first audio frame and ends after a short gap, as the mode has no
// call boundaries of its own for audio.
//
// A digital mode codes the audio a second time (IMBE, Codec2, AMBE): the call passes through two vocoders, which loses audio quality.
// The Bridge does not know or care; the node warns the operator.
//
// The mode.Mode methods (Name, Status, Connect...) are the mode's own.
type Bridge struct {
	mode.Mode
	c   BridgeConfig
	log *slog.Logger
	out chan mode.FrameEvent

	mu     sync.Mutex
	on     bool
	cancel context.CancelFunc
	done   chan struct{}
	jobs   chan bridgeJob
	ids    uint64
	lost   uint64
	voc    uint64       // vocoder failures
	txCall bool         // an RF call is passing to the mode
	rfSrc  uint32       // the ID of the radio whose call is passing
	rfSlot int          // the slot it is on
	talker *mode.Talker // the RF call shown as a talker, nil when none
	lv     Levels
}

// Levels are the audio levels of a Bridge, the node's analog audio settings
// (Settings > Sound > Levels). ToRadio is the mode's audio sent to the radio
// (the analog network to radio direction), FromRadio the radio's audio sent
// to the mode. Each has an AGC (on or off, with its target and maximum gain)
// and a static gain in dB applied before it, as on the analog path. A zero AGC target or maximum gain
// takes the default (-22 dBFS, 18 dB).
type Levels struct {
	ToRadioAGC      bool
	ToRadioParams   audio.AGCParams
	ToRadioGainDb   float64
	FromRadioAGC    bool
	FromRadioParams audio.AGCParams
	FromRadioGainDb float64
	// HatOffsetDb is the makeup gain of a radio on a hat: real DMR radios put
	// less level into their AMBE than the node's vocoder path expects. The
	// radio's audio gets +HatOffsetDb before FromRadioGainDb and the AGC, and
	// the mode's audio gets -HatOffsetDb just before it is encoded (after the
	// AGC), so it reaches the radio at the level real DMR stations have. It
	// is clamped to 0..MaxHatOffsetDb, and a call keeps the value it started
	// with: a change applies from the next call. The hat leveler trims what
	// is left after this fixed makeup, so it only has to be close. A P25
	// (IMBE) radio's own audio gets no makeup: only the AMBE+2 radios were
	// measured to need it, and 13 dB on a loud one would clip.
	HatOffsetDb float64
}

// MaxHatOffsetDb is the largest Levels.HatOffsetDb.
const MaxHatOffsetDb = 24

// ClampHatOffset limits a hat makeup gain to 0..MaxHatOffsetDb.
func ClampHatOffset(db float64) float64 {
	if db != db { // NaN
		return 0
	}
	return min(max(db, 0), MaxHatOffsetDb)
}

func (l Levels) normal() Levels {
	fix := func(p audio.AGCParams) audio.AGCParams {
		if p.TargetDb == 0 {
			p.TargetDb = audio.DefaultTargetDb
		}
		if p.MaxGainDb == 0 {
			p.MaxGainDb = audio.DefaultMaxGainDb
		}
		return p.Clamp()
	}
	l.ToRadioParams, l.FromRadioParams = fix(l.ToRadioParams), fix(l.FromRadioParams)
	l.HatOffsetDb = ClampHatOffset(l.HatOffsetDb)
	return l
}

type bridgeJob struct {
	data []byte // a voice frame; nil ends the call
	call uint64
	src  uint32 // the radio's ID
	slot int    // the slot it calls on
}

// NewBridge returns the Bridge of c.
func NewBridge(c BridgeConfig) *Bridge {
	if c.UnlinkTG == 0 {
		c.UnlinkTG = DefaultUnlinkTG
	}
	if c.Pace <= 0 {
		c.Pace = audio.FrameDuration
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	b := &Bridge{Mode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512), jobs: make(chan bridgeJob, 512)}
	b.SetLevels(c.Levels)
	return b
}

// SetLevels changes the audio levels while the Bridge runs.
func (b *Bridge) SetLevels(l Levels) {
	l = l.normal()
	b.mu.Lock()
	b.lv = l
	b.mu.Unlock()
}

func (b *Bridge) levels() Levels {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lv
}

// FrameCodec is what the radio carries.
func (b *Bridge) FrameCodec() (network.Codec, bool) { return b.c.Air.Codec, true }

func (b *Bridge) imbe() bool { return b.c.Air.Codec == network.CodecIMBE }

// RecvFrames carries the mode's calls as the radio's.
func (b *Bridge) RecvFrames() <-chan mode.FrameEvent { return b.out }

// Linked is the target the mode is linked to, or "".
func (b *Bridge) Linked() string {
	if t := b.c.Mode.Status().Target; t != nil {
		return t.ID
	}
	return ""
}

// SetFrames starts passing audio between the mode and the radio (on), or
// stops.
func (b *Bridge) SetFrames(on bool) {
	b.mu.Lock()
	if b.on == on {
		b.mu.Unlock()
		return
	}
	b.on = on
	if !on {
		cancel, done := b.cancel, b.done
		tx := b.txCall
		b.txCall = false
		b.mu.Unlock()
		cancel()
		<-done
		if tx {
			b.c.Mode.EndTx()
		}
		b.talkEnd()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel, b.done = cancel, make(chan struct{})
	done := b.done
	b.mu.Unlock()
	drainAudio(b.c.Mode.Recv())
	drain(b.out)
	for len(b.jobs) > 0 {
		<-b.jobs
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); b.txPump(ctx) }()
	go func() { defer wg.Done(); b.rxPump(ctx) }()
	go func() { wg.Wait(); close(done) }()
}

func drainAudio(ch <-chan audio.Sound) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// vocoderFailed counts a vocoder failure and logs the first and every
// hundredth.
func (b *Bridge) vocoderFailed(op string, err error) {
	b.mu.Lock()
	b.voc++
	n := b.voc
	b.mu.Unlock()
	if errors.Is(err, vocoder.ErrPinned) {
		if n == 1 || n%100 == 0 {
			b.log.Info("rf: the AMBE vocoder is pinned to the other timeslot; the frame is not sent",
				"mode", b.c.Mode.Name(), "op", op, "frames", n)
		}
		return
	}
	if n == 1 || n%100 == 0 {
		b.log.Warn("rf: the AMBE vocoder failed; the frame is replaced (is the vocoder installed and running, or the AMBE chip answering?)",
			"mode", b.c.Mode.Name(), "op", op, "failures", n, "err", err)
	}
}

// txPump turns the radio's frames into audio for the mode, paced at the
// frame rate behind the vocoder.
func (b *Bridge) txPump(ctx context.Context) {
	var next time.Time
	var fill audio.Concealer // for the frames that do not decode
	agc := audio.NewAGC()    // levels the radio's audio; reset at the end of each call
	var offset float64       // the hat makeup gain of the call under way
	newCall := true          // the next frame starts a call
	var imbe *imbecodec.Decoder
	var tapped TapEvent // the call Decoded is told of (Call 0: none)
	decoded := func(j bridgeJob, pcm *audio.Frame) {
		if b.c.Decoded == nil {
			return
		}
		ev := TapEvent{Slot: j.slot, Call: j.call, SrcID: j.src, Decoded: true}
		tapped = ev
		copy(ev.Frame[:], j.data)
		if pcm != nil {
			f := *pcm
			ev.PCM = &f
		}
		b.c.Decoded(ev)
	}
	for {
		var j bridgeJob
		select {
		case <-ctx.Done():
			return
		case j = <-b.jobs:
		}
		if j.data == nil {
			b.c.Mode.EndTx()
			if tapped.Call != 0 {
				tapped.End = true
				b.c.Decoded(tapped)
				tapped = TapEvent{}
			}
			next = time.Time{}
			agc.Reset()
			fill.Reset()
			newCall = true
			continue
		}
		var pcm [vocoder.PCMSamples]int16
		if b.imbe() {
			if newCall {
				imbe = imbecodec.NewDecoder()
			}
			f := [p25.IMBELen]byte(j.data)
			pcm = imbe.Decode(&f)
		} else {
			var f [vocoder.AMBEBytes]byte
			copy(f[:], j.data)
			var err error
			if pcm, err = b.c.AMBE.Decode(ctx, f); err != nil {
				if ctx.Err() != nil {
					return
				}
				b.vocoderFailed("decode", err)
				decoded(j, nil)
				if errors.Is(err, vocoder.ErrPinned) {
					// The chip codes the other timeslot's call: this one is not
					// sent, rather than keying the network with dead air.
					continue
				}
				fill.Missing((*audio.Frame)(&pcm))
			} else {
				decoded(j, (*audio.Frame)(&pcm))
				fill.Good((*audio.Frame)(&pcm))
			}
		}
		if now := b.c.Now(); next.After(now) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
		} else {
			next = now
		}
		next = next.Add(b.c.Pace)
		out := audio.Frame(pcm)
		lv := b.levels()
		if newCall {
			offset, newCall = lv.HatOffsetDb, false
			if b.imbe() {
				offset = 0
			}
		}
		audio.ApplyGain(&out, offset)
		audio.ApplyGain(&out, lv.FromRadioGainDb)
		if lv.FromRadioAGC {
			agc.Process(&out, lv.FromRadioParams)
		}
		if b.c.Tap != nil {
			b.c.Tap(&out)
		}
		if b.c.Sent != nil {
			b.c.Sent(&out)
		}
		b.c.Mode.Send(out)
	}
}

// rxPump turns the mode's audio into calls for the radio.
func (b *Bridge) rxPump(ctx context.Context) {
	ch := b.c.Mode.Recv()
	tick := time.NewTicker(audio.FrameDuration)
	defer tick.Stop()
	var call uint64 // the radio's call, 0 until the first frame is encoded
	var last time.Time
	var active bool       // audio is coming from the mode
	var failed int        // consecutive encode failures before the call started
	var firstErr error    // the first of them
	var pending [][]byte  // the frames of those, to send as silence if the vocoder recovers
	var abandoned bool    // the vocoder never answered at the start: no call
	var offset float64    // the hat makeup gain of the call under way
	agc := audio.NewAGC() // levels the mode's audio; reset for each call
	var imbe *imbecodec.Encoder
	end := func() {
		if call != 0 {
			b.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: call})
		}
		call, active, failed, firstErr, pending, abandoned = 0, false, 0, nil, nil, false
	}
	voice := func(call uint64, data []byte) {
		b.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: call,
			Frame: network.VoiceFrame{Call: call, Codec: b.c.Air.Codec, Data: data}})
	}
	for {
		select {
		case <-ctx.Done():
			end()
			return
		case s := <-ch:
			f := s.PCM // a hat codes 8 kHz audio
			now := b.c.Now()
			if active && now.Sub(last) >= MaxGap {
				end()
			}
			last = now
			if !active {
				active = true
				agc.Reset()
				offset = b.levels().HatOffsetDb
				if b.imbe() {
					imbe = imbecodec.NewEncoder()
				}
			}
			if abandoned {
				continue
			}
			lv := b.levels()
			audio.ApplyGain(&f, lv.ToRadioGainDb)
			if lv.ToRadioAGC {
				agc.Process(&f, lv.ToRadioParams)
			}
			if b.c.Tap != nil {
				b.c.Tap(&f)
			}
			audio.ApplyGain(&f, -offset)
			pcm := [vocoder.PCMSamples]int16(f)
			if b.imbe() {
				// Built in: it never fails.
				if call == 0 {
					call = b.startCall()
				}
				fr := imbe.Encode((*[160]int16)(&pcm))
				voice(call, fr[:])
				continue
			}
			// A frame the vocoder did not code comes back as silence with
			// no error (a timeout): coded tells it from silent speech.
			ambe, coded, err := vocoder.EncodeChecked(ctx, b.c.AMBE, &pcm)
			if err != nil && ctx.Err() != nil {
				end()
				return
			}
			if !coded {
				if call == 0 {
					// Not keyed yet: wait to see whether the vocoder answers
					// at all before keying the radio on silence.
					if err == nil {
						err = vocoder.ErrTimeout
					}
					if failed == 0 {
						firstErr = err
					}
					failed++
					if failed >= StartFailLimit {
						b.vocoderFailed("encode", firstErr)
						b.log.Warn("rf: the AMBE vocoder is not answering; the call from "+b.c.Mode.Name()+
							" is not passed to the radio (is the vocoder installed and running, or the AMBE chip answering?)",
							"mode", b.c.Mode.Name(), "err", firstErr)
						abandoned, pending = true, nil
						continue
					}
					pending = append(pending, vocoder.SilenceAMBE[:])
					continue
				}
				// In a call: silence in its place, and the call goes on.
				if err != nil {
					b.vocoderFailed("encode", err)
				}
				ambe = vocoder.SilenceAMBE
			}
			if call == 0 {
				call = b.startCall()
				if failed > 0 {
					b.vocoderFailed("encode", firstErr)
				}
				for _, p := range pending {
					voice(call, p)
				}
				pending = nil
			}
			voice(call, ambe[:])
		case <-tick.C:
			if !active {
				continue
			}
			if gap := b.c.Now().Sub(last); gap >= MaxGap || (gap >= QuietGap && !b.c.Mode.Talking() && len(ch) == 0) {
				end()
			}
		}
	}
}

// startCall pushes the header of a call from the mode and returns its id.
func (b *Bridge) startCall() uint64 {
	var t mode.Talker
	if p := b.c.Mode.Status().Talker; p != nil {
		t = *p
	}
	b.mu.Lock()
	b.ids++
	id := b.ids
	b.mu.Unlock()
	a := b.c.Air
	call, src := a.callsign(t.Callsign, t.ID), t.ID
	if a.OwnIDs {
		src = 0
	}
	if src == 0 && b.c.IDOf != nil && call != "" {
		src = b.c.IDOf(call)
	}
	// A call with no ID of its own carries the node's. That is often the
	// radio's ID too, so the loop guard must not take it for the radio's
	// echo; a call with a real ID stays guarded.
	fallback := src == 0
	if fallback {
		src = b.c.StationID
		if b.c.ZeroFallback {
			src = 0
		}
	}
	b.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: id, Header: network.CallHeader{
		Call: id, Src: a.airSrc(t.Callsign, t.ID), SrcID: src, TG: a.fitTG(b.receiveTG(t), b.c.TalkTG), Slot: b.c.Slot, LoopExempt: fallback}})
	return id
}

// receiveTG is the talkgroup of a call from talker t: the number that dials
// what is linked (mode.LinkedTG). On a DMR network it is the talkgroup the
// call is on, which may be another (a static one); a Beacon room's calls are
// all on TG 9, so there it is the room.
func (b *Bridge) receiveTG(t mode.Talker) uint32 {
	name := b.c.Mode.Name()
	if !dmrNet(name) {
		return mode.LinkedTG(name, b.c.Mode.Status().Target)
	}
	if tg := tgOf(t.Target); tg != 0 && mode.BaseOf(name) != mode.Beacon {
		return tg
	}
	if tg := tgOf(b.Linked()); tg != 0 {
		return tg
	}
	return mode.FallbackTG
}

// talksThrough reports whether a group call to tg talks on what is linked and
// dials nothing: one with no talkgroup, one to the talk-through talkgroup,
// on Beacon one to the talkgroup its rooms talk on, and one that answers a
// target on the talkgroup its calls arrive on (mode.TalksOnLinked).
func (b *Bridge) talksThrough(tg uint32) bool {
	name := b.c.Mode.Name()
	if tg == 0 || tg == b.c.TalkTG || mode.BaseOf(name) == mode.Beacon && tg == ctl.BeaconTalkTG {
		return true
	}
	if dmrNet(name) {
		return false // a talkgroup is its own number
	}
	t := b.c.Mode.Status().Target
	return mode.TalksOnLinked(t, tg, b.c.Air.fitTG(mode.LinkedTG(name, t), b.c.TalkTG))
}

func (b *Bridge) push(ev mode.FrameEvent) {
	select {
	case b.out <- ev:
	default:
		b.mu.Lock()
		b.lost++
		lost := b.lost
		b.mu.Unlock()
		if lost == 1 || lost%100 == 0 {
			b.log.Warn("rf: radio queue full, frames lost", "mode", b.c.Mode.Name(), "lost", lost)
		}
	}
}

// SendHeader starts an RF call. A group call to talkgroup N links the target
// numbered N (b.c.Target) unless it is linked already, and talks on it; a
// group call to the talk-through talkgroup (b.c.TalkTG) talks on what is
// linked now and links nothing (with nothing linked it is not passed on), as
// does a call with no talkgroup. A private call to the unlink talkgroup unlinks the mode and is consumed
// (mode.ErrCallConsumed), as is any other private call and the echo test
// (logged). A number that is no target of the mode (b.c.Target fails) is
// logged and its error returned: the call is not passed on.
func (b *Bridge) SendHeader(h network.CallHeader) error {
	name := b.c.Mode.Name()
	if linkChanged(b.c.Mode, h) {
		return mode.ErrLinkChanged
	}
	linked := b.Linked()
	unlink := b.c.Air.unlinks(h, b.c.UnlinkTG)
	if h.Private && !unlink {
		b.log.Info("rf: RF call not passed to "+name+": of the private calls only the unlink call is taken",
			"src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	if unlink {
		if linked != "" {
			b.log.Info("rf: "+name+" unlinked from RF (call to "+strconv.Itoa(int(h.TG))+")", "target", linked)
			if err := b.c.Unlink(); err != nil {
				return err
			}
		}
		return mode.ErrCallConsumed
	}
	if h.TG == EchoTG {
		b.log.Info("rf: RF call not passed to "+name+": the echo test is not passed on from a "+b.c.Air.name()+" radio", "src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	if b.talksThrough(h.TG) {
		// The talk-through talkgroup talks on what is linked now (from the
		// radio or the web app) and never relinks.
		if linked == "" {
			b.log.Info("rf: RF call not passed to "+name+": nothing is linked ("+talkText(h.TG)+" talks on what is linked; link a target in the web app or dial its number)", "tg", h.TG)
			return mode.ErrUnlinkedCall
		}
	} else {
		// What is linked now decides, not what was dialed last: the target
		// may have been changed in the web app since.
		t, err := b.c.Target(h.TG)
		if err != nil {
			b.log.Warn("rf: RF call not passed on: could not link "+name, "tg", h.TG, "err", err)
			return err
		}
		if !sameRef(t.ID, linked) {
			b.log.Info("rf: "+name+" linked from RF", "target", t.ID, "tg", h.TG)
			if err := b.c.Link(t); err != nil {
				b.log.Warn("rf: RF call not passed on: could not link "+name, "target", t.ID, "err", err)
				return err
			}
		}
	}
	b.mu.Lock()
	b.txCall, b.rfSrc, b.rfSlot = true, h.SrcID, h.Slot
	b.mu.Unlock()
	b.talkStart(h)
	return nil
}

// talkText names a call that talks on what is linked, for the log.
func talkText(tg uint32) string {
	if tg == 0 {
		return "a call with no talkgroup"
	}
	return "TG " + strconv.FormatUint(uint64(tg), 10)
}

// talkStart reports the RF call h as a talker of the mode (OnTalk): the
// radio's callsign and DMR ID, the talkgroup, Via "rf" and the slot. A call
// still shown (one that never ended) ends first.
func (b *Bridge) talkStart(h network.CallHeader) {
	if b.c.OnTalk == nil {
		return
	}
	b.talkEnd()
	tgt := h.Room
	if tgt == "" && h.TG != 0 {
		tgt = strconv.FormatUint(uint64(h.TG), 10)
	}
	now := b.c.Now()
	call := h.Callsign()
	if call == "" && b.c.CallOf != nil && h.SrcID != 0 {
		call = b.c.CallOf(h.SrcID)
	}
	t := mode.Talker{Callsign: call, ID: h.SrcID, Target: tgt, Via: "rf", Slot: h.Slot, Since: now}
	b.mu.Lock()
	b.talker = &t
	b.mu.Unlock()
	b.c.OnTalk(mode.Event{Kind: mode.EventTalkStart, Mode: b.c.Mode.Name(), At: now, Talker: &t})
}

// talkEnd ends the talker talkStart reported, if any.
func (b *Bridge) talkEnd() {
	b.mu.Lock()
	t := b.talker
	b.talker = nil
	b.mu.Unlock()
	if t == nil || b.c.OnTalk == nil {
		return
	}
	b.c.OnTalk(mode.Event{Kind: mode.EventTalkEnd, Mode: b.c.Mode.Name(), At: b.c.Now(), Talker: t})
}

// SendFrame passes an RF frame to the vocoder queue. It never blocks: a
// frame that does not fit is dropped.
func (b *Bridge) SendFrame(f network.VoiceFrame) error {
	if len(f.Data) != frameLen(b.c.Air.Codec) {
		return nil
	}
	b.mu.Lock()
	src, slot := b.rfSrc, b.rfSlot
	b.mu.Unlock()
	select {
	case b.jobs <- bridgeJob{data: append([]byte(nil), f.Data...), call: f.Call, src: src, slot: slot}:
	default:
		b.mu.Lock()
		b.lost++
		b.mu.Unlock()
	}
	return nil
}

// EndFrames ends the RF call behind the frames already queued.
func (b *Bridge) EndFrames() error {
	b.mu.Lock()
	b.txCall = false
	b.mu.Unlock()
	b.talkEnd()
	// The end goes behind the frames already queued, so none arrives after
	// it. A full queue (the vocoder is far behind) gives up its oldest
	// frame for the end rather than blocking the RF goroutine.
	for range cap(b.jobs) + 1 {
		select {
		case b.jobs <- bridgeJob{}:
			return nil
		default:
		}
		select {
		case <-b.jobs:
			b.mu.Lock()
			b.lost++
			b.mu.Unlock()
		default:
		}
	}
	b.c.Mode.EndTx()
	return nil
}
