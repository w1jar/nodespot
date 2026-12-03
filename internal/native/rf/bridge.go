package rf

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// StartFailLimit is how many encodes in a row must fail at the start of a call
// from the mode before the Bridge gives up on the call (the software AMBE
// vocoder is not answering): no DMR call is keyed, rather than keying the
// radio on silence. A failure later in a call is filled with silence.
const StartFailLimit = 5

// ErrNoTarget is returned for an RF call while the mode is not linked and
// the call does not link it.
var ErrNoTarget = errors.New("rf: nothing is linked")

// Pacing of the audio and the end of a call from the mode. A call from the
// mode ends when no audio has come for QuietGap and the mode no longer says
// it is talking, or for MaxGap whatever it says.
const (
	QuietGap = 100 * time.Millisecond
	MaxGap   = 500 * time.Millisecond
)

// BridgeConfig configures a Bridge.
type BridgeConfig struct {
	// Mode is the mode the radio reaches through audio: ASL, EchoLink, or P25
	// or M17 (which code the audio to IMBE or Codec2 themselves). The mode
	// is not a mode.FrameMode here: the Bridge uses its Send and Recv.
	Mode mode.Mode
	// AMBE is the software AMBE vocoder: it decodes the radio's frames to
	// audio and encodes the mode's audio to frames.
	AMBE vocoder.AMBE
	// Slot is the DMR slot the mode's calls reach the radio on.
	Slot int
	// DialPrefix and UnlinkTG are the reserved talkgroups (0 takes the
	// defaults DefaultDialPrefix and DefaultUnlinkTG). DialDigits is how
	// many digits of a dialed talkgroup are the target number
	// (mode.DialDigits of the mode).
	DialPrefix, UnlinkTG uint32
	DialDigits           int
	// Target maps a dialed number to the target to link (mode.DialTarget,
	// with a reflector list's address when the mode needs one).
	Target func(n uint32) (mode.Target, error)
	// Link links Mode to a target, Unlink drops the link. Both are needed.
	Link   func(t mode.Target) error
	Unlink func() error
	// CallOf names a DMR ID's callsign ("" unknown), to report an RF call's
	// talker when the radio sent only its ID (a DMR radio does);
	// IDOf is the reverse, for a call from the mode sent to the radio (0
	// unknown: the talker's own ID, else StationID).
	CallOf    func(id uint32) string
	IDOf      func(call string) uint32
	StationID uint32
	// Pace is the time between audio frames sent to the mode (default 20 ms,
	// the frame length: the radio's frames come in bursts of three).
	Pace time.Duration
	// OnTalk, when set, receives a talk start and a talk end event (Mode the
	// mode's name, Talker Via "rf") for each RF call passed to the mode, so
	// the radio's own call shows in Now calling and Last heard under the
	// mode. The mode reports no talker for audio it is sent. It is called
	// with the RF endpoint's lock held: it must not call the endpoint.
	OnTalk func(mode.Event)
	// Levels are the audio levels of the Bridge (see Levels); SetLevels
	// changes them while it runs.
	Levels Levels
	Now    func() time.Time
	Logger *slog.Logger
}

// Bridge makes an audio mode usable from a DMR radio, by decoding the
// radio's AMBE+2 frames to audio with the software AMBE vocoder and encoding
// the mode's audio to AMBE+2 frames. It is a mode.FrameMode of codec AMBE, so
// the RF endpoint links it to a slot like any DMR network; the mode itself is
// not touched.
//
// The radio's calls are DMR group calls, whatever talkgroup they are to:
// each goes to what the mode is linked to. A call to the dial prefix and a
// number links that target first, and a call to the unlink talkgroup unlinks
// it. Private calls and the echo test are not passed on.
//
// The other way, the mode's audio reaches the radio as a DMR group call on
// Slot, to the talkgroup the radio last keyed. A call from the mode starts
// with its first audio frame and ends after a short gap, as the mode has no
// call boundaries of its own for audio.
//
// With P25 and M17 the audio is coded a second time inside the mode (IMBE or
// Codec2): the call passes through two vocoders, which loses audio quality.
// The Bridge does not know or care; the node warns the operator.
//
// The mode.Mode methods (Name, Status, Connect...) are the mode's own.
type Bridge struct {
	mode.Mode
	c   BridgeConfig
	log *slog.Logger
	out chan mode.FrameEvent

	mu       sync.Mutex
	on       bool
	cancel   context.CancelFunc
	done     chan struct{}
	jobs     chan bridgeJob
	listenTG uint32
	ids      uint64
	lost     uint64
	voc      uint64       // vocoder failures
	txCall   bool         // an RF call is passing to the mode
	talker   *mode.Talker // the RF call shown as a talker, nil when none
	lv       Levels
}

// Levels are the audio levels of a Bridge, the node's analog audio settings
// (Settings > Station > Audio). ToRadio is the mode's audio sent to the radio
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
	// HatOffsetDb is the makeup gain of a DMR radio on a hat: real radios put
	// less level into their AMBE than the node's vocoder path expects. The
	// radio's audio gets +HatOffsetDb before FromRadioGainDb and the AGC, and
	// the mode's audio gets -HatOffsetDb just before it is encoded (after the
	// AGC), so it reaches the radio at the level real DMR stations have. It
	// is clamped to 0..MaxHatOffsetDb, and a call keeps the value it started
	// with: a change applies from the next call.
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
	data []byte // an AMBE frame; nil ends the call
	call uint64
}

// NewBridge returns the Bridge of c.
func NewBridge(c BridgeConfig) *Bridge {
	if c.DialPrefix == 0 {
		c.DialPrefix = DefaultDialPrefix
	}
	if c.UnlinkTG == 0 {
		c.UnlinkTG = DefaultUnlinkTG
	}
	if c.DialDigits == 0 {
		c.DialDigits = DialDigits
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

// FrameCodec is AMBE+2: what the radio carries.
func (b *Bridge) FrameCodec() (network.Codec, bool) { return network.CodecAMBE, true }

// RecvFrames carries the mode's calls as DMR calls.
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

func drainAudio(ch <-chan audio.Frame) {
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
	if n == 1 || n%100 == 0 {
		b.log.Warn("rf: software AMBE vocoder failed; the frame is replaced by silence (is the vocoder installed and running?)",
			"mode", b.c.Mode.Name(), "op", op, "failures", n, "err", err)
	}
}

// txPump turns the radio's frames into audio for the mode, paced at the
// frame rate behind the vocoder.
func (b *Bridge) txPump(ctx context.Context) {
	var next time.Time
	agc := audio.NewAGC() // levels the radio's audio; reset at the end of each call
	var offset float64    // the hat makeup gain of the call under way
	newCall := true       // the next frame starts a call
	for {
		var j bridgeJob
		select {
		case <-ctx.Done():
			return
		case j = <-b.jobs:
		}
		if j.data == nil {
			b.c.Mode.EndTx()
			next = time.Time{}
			agc.Reset()
			newCall = true
			continue
		}
		var f [vocoder.AMBEBytes]byte
		copy(f[:], j.data)
		pcm, err := b.c.AMBE.Decode(ctx, f)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.vocoderFailed("decode", err)
			pcm = [vocoder.PCMSamples]int16{}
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
		}
		audio.ApplyGain(&out, offset)
		audio.ApplyGain(&out, lv.FromRadioGainDb)
		if lv.FromRadioAGC {
			agc.Process(&out, lv.FromRadioParams)
		}
		b.c.Mode.Send(out)
	}
}

// rxPump turns the mode's audio into DMR calls for the radio.
func (b *Bridge) rxPump(ctx context.Context) {
	ch := b.c.Mode.Recv()
	tick := time.NewTicker(audio.FrameDuration)
	defer tick.Stop()
	var call uint64 // the DMR call, 0 until the first frame is encoded
	var last time.Time
	var active bool       // audio is coming from the mode
	var failed int        // consecutive encode failures before the DMR call started
	var firstErr error    // the first of them
	var pending [][]byte  // the frames of those, to send as silence if the vocoder recovers
	var abandoned bool    // the vocoder never answered at the start: no DMR call
	var offset float64    // the hat makeup gain of the call under way
	agc := audio.NewAGC() // levels the mode's audio; reset for each call
	end := func() {
		if call != 0 {
			b.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: call})
		}
		call, active, failed, firstErr, pending, abandoned = 0, false, 0, nil, nil, false
	}
	voice := func(call uint64, data []byte) {
		b.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: call,
			Frame: network.VoiceFrame{Call: call, Codec: network.CodecAMBE, Data: data}})
	}
	for {
		select {
		case <-ctx.Done():
			end()
			return
		case f := <-ch:
			now := b.c.Now()
			if active && now.Sub(last) >= MaxGap {
				end()
			}
			last = now
			if !active {
				active = true
				agc.Reset()
				offset = b.levels().HatOffsetDb
			}
			if abandoned {
				continue
			}
			lv := b.levels()
			audio.ApplyGain(&f, lv.ToRadioGainDb)
			if lv.ToRadioAGC {
				agc.Process(&f, lv.ToRadioParams)
			}
			audio.ApplyGain(&f, -offset)
			pcm := [vocoder.PCMSamples]int16(f)
			ambe, err := b.c.AMBE.Encode(ctx, &pcm)
			if err != nil {
				if ctx.Err() != nil {
					end()
					return
				}
				if call == 0 {
					// Not keyed yet: wait to see whether the vocoder answers
					// at all before keying the radio on silence.
					if failed == 0 {
						firstErr = err
					}
					failed++
					if failed >= StartFailLimit {
						b.vocoderFailed("encode", firstErr)
						b.log.Warn("rf: the software AMBE vocoder is not answering; the call from "+b.c.Mode.Name()+
							" is not passed to the radio (is the vocoder installed and running?)",
							"mode", b.c.Mode.Name(), "err", firstErr)
						abandoned, pending = true, nil
						continue
					}
					pending = append(pending, vocoder.SilenceAMBE[:])
					continue
				}
				b.vocoderFailed("encode", err)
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

// startCall pushes the DMR header of a call from the mode and returns its id.
func (b *Bridge) startCall() uint64 {
	var t mode.Talker
	if p := b.c.Mode.Status().Talker; p != nil {
		t = *p
	}
	b.mu.Lock()
	b.ids++
	id := b.ids
	tg := b.listenTG
	b.mu.Unlock()
	if tg == 0 {
		tg = DefaultListenTG
	}
	src := t.ID
	if src == 0 && b.c.IDOf != nil && t.Callsign != "" {
		src = b.c.IDOf(t.Callsign)
	}
	// A call with no ID of its own carries the node's. That is often the
	// radio's ID too, so the loop guard must not take it for the radio's
	// echo; a call with a real ID stays guarded.
	fallback := src == 0
	if fallback {
		src = b.c.StationID
	}
	b.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: id, Header: network.CallHeader{
		Call: id, Src: t.Callsign, SrcID: src, TG: tg, Slot: b.c.Slot, LoopExempt: fallback}})
	return id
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

// SendHeader starts an RF call: a DMR group call on any talkgroup goes to
// what the mode is linked to. A call to the dial prefix and a number links
// that target first, and a call to the unlink talkgroup unlinks it and is
// consumed (mode.ErrCallConsumed). A private call and the echo test are
// logged and consumed too. With nothing linked the call is refused with
// ErrNoTarget.
func (b *Bridge) SendHeader(h network.CallHeader) error {
	name := b.c.Mode.Name()
	if h.Private || h.TG == EchoTG {
		b.log.Info("rf: RF call not passed to "+name+": private calls and the echo test stay on a DMR network",
			"src", h.SrcID, "tg", h.TG, "private", h.Private)
		return mode.ErrCallConsumed
	}
	linked := b.Linked()
	if h.TG == b.c.UnlinkTG {
		if linked != "" {
			b.log.Info("rf: "+name+" unlinked from RF (TG "+strconv.Itoa(int(h.TG))+")", "target", linked)
			if err := b.c.Unlink(); err != nil {
				return err
			}
		}
		b.mu.Lock()
		b.listenTG = 0
		b.mu.Unlock()
		return mode.ErrCallConsumed
	}
	if n := mode.DialedNumber(b.c.DialPrefix, b.c.DialDigits, h.TG); n != 0 {
		// What is linked now decides, not what was dialed last: the target
		// may have been changed in the web app since.
		t, err := b.c.Target(n)
		if err != nil {
			b.log.Warn("rf: RF call not passed on: could not link "+name, "tg", h.TG, "err", err)
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(t.ID), linked) {
			b.log.Info("rf: "+name+" linked from RF", "target", t.ID, "tg", h.TG)
			if err := b.c.Link(t); err != nil {
				b.log.Warn("rf: RF call not passed on: could not link "+name, "target", t.ID, "err", err)
				return err
			}
		}
	} else if linked == "" {
		b.log.Info("rf: RF call not passed on: nothing is linked in "+name+" (link a target in the web app, or dial "+
			strconv.Itoa(int(b.c.DialPrefix))+" and its number)", "tg", h.TG)
		return ErrNoTarget
	}
	b.mu.Lock()
	b.listenTG = h.TG
	b.txCall = true
	b.mu.Unlock()
	b.talkStart(h)
	return nil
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
	if len(f.Data) != dmr.AMBELen {
		return nil
	}
	select {
	case b.jobs <- bridgeJob{data: append([]byte(nil), f.Data...), call: f.Call}:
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
