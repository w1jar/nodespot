package rf

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	imbecodec "github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
)

// ParrotConfig configures a Parrot.
type ParrotConfig struct {
	// Mode is the Parrot (echo test) mode the radio reaches. Its audio path
	// is not used: the Parrot carries the radio's frames itself.
	Mode mode.Mode
	// MaxFrames caps one recording; frames after the cap are not recorded
	// (the echo test's MaxFrames).
	MaxFrames int
	// Delay is the pause between the end of the radio's call and the playback.
	Delay time.Duration
	// StationID is the source ID of the playback: the node's own DMR (or, on
	// an NXDN hat, NXDN) ID, as for any network call it transmits on the hat
	// (0: the radio's ID). It may equal the radio's: the Parrot is exempt
	// from the loop guard.
	StationID uint32
	// Callsign is the name of the playback in the heard list.
	Callsign string
	// Src is the source callsign of the playback on the air (default
	// Callsign). A YSF or D-Star radio is sent it: the node's callsign. The
	// other hats send StationID.
	Src string
	// Air is the codec of the frames the radio carries: network.CodecAMBE
	// (the zero value: DMR, YSF, NXDN), network.CodecIMBE (P25) or
	// network.CodecDStar. D-Star frames have no software vocoder, so they
	// are only replayed as they came, whatever Codec says, and SendAudio
	// does nothing.
	Air network.Codec
	// WebTG is the talkgroup SendAudio's playback goes to. FollowTG sends it
	// to the talkgroup of the radio's last group call instead, once there is
	// one: a radio that is not DMR has no echo talkgroup. With neither it is
	// EchoTG.
	WebTG    uint32
	FollowTG bool
	// Codec is the echo test's codec setting. Plain (or empty) replays the
	// frames as they came. Any other codec is a transcoding test: each frame
	// is decoded to audio, the audio goes through the codec and is encoded
	// again (for the radio's own codec, ambe or on P25 imbe, that one decode
	// and encode is the test).
	Codec string
	// AMBE is the software AMBE vocoder of a transcoding test. Without it,
	// or when it fails, the frames play back as recorded. It also codes the
	// node's own audio (SendAudio) for the radio: without it that audio is
	// not played back. On P25 only the ambe test uses it: the IMBE coder is
	// built in.
	AMBE vocoder.AMBE
	// Tick is the playback interval (default audio.FrameDuration, the DMR
	// frame rate). A negative Tick runs no goroutine: the caller calls Step.
	Tick   time.Duration
	Now    func() time.Time
	Logger *slog.Logger
}

type parrotPhase int

const (
	parrotIdle parrotPhase = iota
	parrotRecording
	parrotWaiting
	parrotPlaying
)

// Parrot makes the Parrot usable from the hat's radio with no vocoder. It is a
// mode.FrameMode of the radio's codec (ParrotConfig.Air), like Bridge: the RF
// endpoint links it to a slot, hands it the radio's call, and takes the
// playback from RecvFrames.
//
// A radio call is recorded as it comes: its header and voice frames, in order.
// After the call ends and Delay has passed, the same frames are played back
// at the frame rate as a call to the same talkgroup on the same slot, from
// StationID (Src on YSF and D-Star). The recording is capped at MaxFrames.
//
// A key-up while the playback runs is ignored (the call is consumed). A
// key-up while the recording waits for its delay replaces it, as the analog
// Parrot does.
//
// The mode.Mode methods (Name, Status, Connect...) are the mode's own.
type Parrot struct {
	mode.Mode
	c   ParrotConfig
	log *slog.Logger
	out chan mode.FrameEvent

	mu     sync.Mutex
	on     bool
	ph     parrotPhase
	hdr    network.CallHeader
	rec    [][]byte
	play   [][]byte // the playback: rec, or rec after the codec
	ready  bool     // out is set
	warned bool
	gen    uint64 // bumped by each new recording and by stop
	cancel context.CancelFunc
	wg     sync.WaitGroup
	endAt  time.Time
	pos    int
	start  time.Time // the playback's first frame is due here
	call   uint64
	ids    uint64
	capped bool
	lastTG uint32 // the talkgroup of the radio's last group call
	// pcm is the recording of the node's own audio (SendAudio); audio is
	// set while the recording is that, not a radio call.
	pcm   []audio.Frame
	audio bool
	stop  chan struct{}
	done  chan struct{}
}

var _ mode.FrameMode = (*Parrot)(nil)

var (
	errNoVocoder   = errors.New("no software AMBE vocoder")
	errVocoderDown = errors.New("the AMBE vocoder does not answer")
)

// NewParrot returns the Parrot of c.
func NewParrot(c ParrotConfig) *Parrot {
	if c.Tick == 0 {
		c.Tick = audio.FrameDuration
	}
	if c.MaxFrames <= 0 {
		c.MaxFrames = 3000
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	if c.Codec == "" || c.Air == network.CodecDStar {
		c.Codec = echotest.CodecPlain
	}
	if c.Src == "" {
		c.Src = c.Callsign
	}
	if c.WebTG == 0 && !c.FollowTG {
		c.WebTG = EchoTG
	}
	return &Parrot{Mode: c.Mode, c: c, log: c.Logger, out: make(chan mode.FrameEvent, 512)}
}

// Codec is the codec of the Parrot.
func (p *Parrot) Codec() string { return p.c.Codec }

func (p *Parrot) passthrough() bool { return p.c.Codec == echotest.CodecPlain }

// ownCodec is the echo test codec the radio's frames carry: decoding and
// encoding them is that test.
func (p *Parrot) ownCodec() string {
	if p.c.Air == network.CodecIMBE {
		return echotest.CodecIMBE
	}
	return echotest.CodecAMBE
}

// shower is what the Parrot needs of its mode to show talkers and status: the
// mode.Base methods.
type shower interface {
	TalkStart(mode.Talker)
	TalkEnd()
	SetState(s mode.State, detail, err string)
}

// show runs fns on the mode (when it can show) after the lock is released.
func (p *Parrot) show(fns []func(shower)) {
	sh, ok := p.c.Mode.(shower)
	if !ok {
		return
	}
	for _, f := range fns {
		f(sh)
	}
}

func status(text string) func(shower) {
	return func(s shower) { s.SetState(mode.StateConnected, text, "") }
}

// LoopGuardExempt is true: the playback is not a loop, whatever ID it carries.
func (p *Parrot) LoopGuardExempt() bool { return true }

// FrameCodec is what the radio carries.
func (p *Parrot) FrameCodec() (network.Codec, bool) { return p.c.Air, true }

// RecvFrames carries the playback as a call of the radio's own mode.
func (p *Parrot) RecvFrames() <-chan mode.FrameEvent { return p.out }

// SetFrames starts the Parrot (on) or stops it, dropping any recording.
func (p *Parrot) SetFrames(on bool) {
	p.mu.Lock()
	if p.on == on {
		p.mu.Unlock()
		return
	}
	p.on = on
	if !on {
		stop, done := p.stop, p.done
		p.stop, p.done = nil, nil
		was := p.ph != parrotIdle
		p.resetLocked()
		p.mu.Unlock()
		if stop != nil {
			close(stop)
			<-done
		}
		p.wg.Wait()
		if was {
			p.show([]func(shower){func(s shower) { s.TalkEnd() }})
		}
		return
	}
	p.resetLocked()
	drain(p.out)
	if p.c.Tick > 0 {
		p.stop, p.done = make(chan struct{}), make(chan struct{})
		go p.run(p.stop, p.done, p.c.Tick)
	}
	p.mu.Unlock()
}

func (p *Parrot) resetLocked() {
	p.ph, p.rec, p.pos, p.call, p.capped = parrotIdle, nil, 0, 0, false
	p.pcm, p.audio = nil, false
	p.play, p.ready = nil, false
	p.gen++
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

func (p *Parrot) run(stop, done chan struct{}, d time.Duration) {
	defer close(done)
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			p.Step(p.c.Now())
		}
	}
}

// SendHeader starts recording the radio's call, replacing one that waits for
// its playback. While the playback runs the call is consumed and not recorded.
func (p *Parrot) SendHeader(h network.CallHeader) error {
	p.mu.Lock()
	if !p.on {
		p.mu.Unlock()
		return mode.ErrCallConsumed
	}
	if p.ph == parrotPlaying {
		p.mu.Unlock()
		p.log.Info("rf: RF call not recorded: the Parrot is playing back", "src", h.SrcID, "tg", h.TG)
		return mode.ErrCallConsumed
	}
	p.resetLocked() // drops a recording that waits, and its coding
	p.ph, p.hdr = parrotRecording, h
	if !h.Private && h.TG != 0 {
		p.lastTG = h.TG
	}
	p.mu.Unlock()
	// The radio is the talker, as for an RF call on a DMR network.
	tgt := h.Room
	if tgt == "" && h.TG != 0 {
		tgt = strconv.FormatUint(uint64(h.TG), 10)
	}
	t := mode.Talker{Callsign: h.Callsign(), ID: h.SrcID, Target: tgt, Via: "rf", Slot: h.Slot, Since: p.c.Now()}
	p.show([]func(shower){
		func(s shower) { s.TalkEnd() }, // a replaced recording's talker
		func(s shower) { s.TalkStart(t) },
		status(echotest.StatusRecording),
	})
	return nil
}

// SendFrame records one voice frame of the radio's call. It never blocks.
func (p *Parrot) SendFrame(f network.VoiceFrame) error {
	if len(f.Data) != frameLen(p.c.Air) {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ph != parrotRecording {
		return nil
	}
	if len(p.rec) >= p.c.MaxFrames {
		if !p.capped {
			p.capped = true
			p.log.Info("rf: the Parrot recording is full: the rest of the call is not recorded", "frames", p.c.MaxFrames)
		}
		return nil
	}
	p.rec = append(p.rec, append([]byte(nil), f.Data...))
	return nil
}

// EndFrames ends the recording; the playback follows after the delay.
func (p *Parrot) EndFrames() error {
	p.mu.Lock()
	if p.ph != parrotRecording {
		p.mu.Unlock()
		return nil
	}
	if len(p.rec) == 0 {
		p.ph = parrotIdle
		p.mu.Unlock()
		p.show([]func(shower){func(s shower) { s.TalkEnd() }, status(echotest.ReadyText(p.c.Codec))})
		return nil
	}
	p.ph, p.endAt = parrotWaiting, p.c.Now()
	text := echotest.RecordedText(time.Duration(len(p.rec))*audio.FrameDuration, p.c.Codec)
	if p.passthrough() {
		p.play, p.ready = p.rec, true
	} else {
		ctx, cancel := context.WithCancel(context.Background())
		p.cancel = cancel
		p.wg.Add(1)
		go p.transcode(ctx, p.gen, p.rec)
	}
	p.mu.Unlock()
	p.show([]func(shower){func(s shower) { s.TalkEnd() }, status(text)})
	return nil
}

// SendAudio records one 20 ms frame of the node's own audio (the browser's
// push-to-talk) as a call on slot, as a radio call is recorded: after
// EndAudio and the delay it plays back to the radio as a call to WebTG (see
// FollowTG) on slot, from StationID. A radio call takes over from it; while
// the playback runs the audio is not recorded. It never blocks. A D-Star
// Parrot has nothing to code the audio with and ignores it.
func (p *Parrot) SendAudio(slot int, f audio.Frame) {
	if p.c.Air == network.CodecDStar {
		return
	}
	var after []func(shower)
	p.mu.Lock()
	if !p.on || p.ph == parrotPlaying || p.ph == parrotRecording && !p.audio {
		p.mu.Unlock()
		return
	}
	if p.ph != parrotRecording {
		p.resetLocked() // drops a recording that waits, and its coding
		p.ph, p.audio = parrotRecording, true
		tg := p.c.WebTG
		if p.c.FollowTG && p.lastTG != 0 {
			tg = p.lastTG
		}
		p.hdr = network.CallHeader{Src: p.c.Callsign, SrcID: p.c.StationID, TG: tg, Slot: slot}
		p.pcm = make([]audio.Frame, 0, 256)
		after = append(after, status(echotest.StatusRecording))
	}
	if len(p.pcm) < p.c.MaxFrames {
		p.pcm = append(p.pcm, f)
	} else if !p.capped {
		p.capped = true
		p.log.Info("rf: the Parrot recording is full: the rest of the call is not recorded", "frames", p.c.MaxFrames)
	}
	p.mu.Unlock()
	p.show(after)
}

// EndAudio ends the recording of the node's own audio: it is coded for the
// radio (through the codec of a transcoding test) and plays back after the
// delay.
func (p *Parrot) EndAudio() {
	p.mu.Lock()
	if p.ph != parrotRecording || !p.audio {
		p.mu.Unlock()
		return
	}
	if len(p.pcm) == 0 {
		p.resetLocked()
		p.mu.Unlock()
		p.show([]func(shower){status(echotest.ReadyText(p.c.Codec))})
		return
	}
	pcm := p.pcm
	p.pcm = nil
	p.ph, p.endAt = parrotWaiting, p.c.Now()
	text := echotest.RecordedText(time.Duration(len(pcm))*audio.FrameDuration, p.c.Codec)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.wg.Add(1)
	go p.encode(ctx, p.gen, pcm)
	p.mu.Unlock()
	p.show([]func(shower){status(text)})
}

// encode runs the node's audio through the codec (none for plain and the
// radio's own: its encode is that test) and encodes it for the radio. When the
// vocoder fails there is nothing to play back.
func (p *Parrot) encode(ctx context.Context, gen uint64, pcm []audio.Frame) {
	defer p.wg.Done()
	out, err := p.encodeFrames(ctx, pcm)
	if ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	if err != nil {
		p.resetLocked()
		p.mu.Unlock()
		p.log.Warn("rf: the AMBE vocoder failed; the Parrot cannot play back the browser's audio (is the vocoder installed and running, or the AMBE chip answering?)", "err", err)
		p.show([]func(shower){status(echotest.ReadyText(p.c.Codec))})
		return
	}
	p.play, p.ready = out, true
	p.mu.Unlock()
}

func (p *Parrot) encodeFrames(ctx context.Context, pcm []audio.Frame) ([][]byte, error) {
	if err := p.needAMBE(); err != nil {
		return nil, err
	}
	pcm, err := p.code(ctx, pcm)
	if err != nil {
		return nil, err
	}
	return p.toAir(ctx, pcm)
}

// needAMBE is errNoVocoder when the job needs the AMBE vocoder and there is
// none: always for AMBE frames, on P25 for the ambe test only.
func (p *Parrot) needAMBE() error {
	if p.c.AMBE == nil && (p.c.Air != network.CodecIMBE || p.c.Codec == echotest.CodecAMBE) {
		return errNoVocoder
	}
	return nil
}

// parrotMaxFailed is how many frames of the ambe test on a P25 radio may fail
// before the vocoder counts as down.
const parrotMaxFailed = 5

// code runs pcm through the codec of a transcoding test. Plain and the
// radio's own codec leave it alone. The count never changes.
func (p *Parrot) code(ctx context.Context, pcm []audio.Frame) ([]audio.Frame, error) {
	if p.passthrough() || p.c.Codec == p.ownCodec() {
		return pcm, nil
	}
	limit := -1
	if p.c.Codec == echotest.CodecAMBE {
		limit = parrotMaxFailed
	}
	out, _ := echotest.CodeFramesLimit(ctx, p.c.Codec, p.c.AMBE, pcm, limit)
	if len(out) != len(pcm) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errVocoderDown
	}
	return out, nil
}

// toPCM decodes the radio's frames to audio.
func (p *Parrot) toPCM(ctx context.Context, rec [][]byte) ([]audio.Frame, error) {
	pcm := make([]audio.Frame, len(rec))
	if p.c.Air == network.CodecIMBE {
		d := imbecodec.NewDecoder()
		for i, b := range rec {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			f := [vocoder.IMBEBytes]byte(b)
			pcm[i] = audio.Frame(d.Decode(&f))
		}
		return pcm, nil
	}
	for i, b := range rec {
		a, err := p.c.AMBE.Decode(ctx, [vocoder.AMBEBytes]byte(b))
		if err != nil && !errors.Is(err, vocoder.ErrTimeout) { // a timed out frame replays as silence
			return nil, err
		}
		pcm[i] = audio.Frame(a)
	}
	return pcm, nil
}

// toAir encodes audio as frames for the radio.
func (p *Parrot) toAir(ctx context.Context, pcm []audio.Frame) ([][]byte, error) {
	out := make([][]byte, len(pcm))
	if p.c.Air == network.CodecIMBE {
		c := imbecodec.NewEncoder()
		for i := range pcm {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			a := [vocoder.PCMSamples]int16(pcm[i])
			b := c.Encode(&a)
			out[i] = b[:]
		}
		return out, nil
	}
	for i := range pcm {
		a := [vocoder.PCMSamples]int16(pcm[i])
		b, err := p.c.AMBE.Encode(ctx, &a)
		if err != nil {
			return nil, err
		}
		out[i] = b[:]
	}
	return out, nil
}

// transcode runs the recording through the codec and hands the result to
// Step; when the vocoder fails the recording plays back as it is.
func (p *Parrot) transcode(ctx context.Context, gen uint64, rec [][]byte) {
	defer p.wg.Done()
	out, err := p.transcodeFrames(ctx, rec)
	if ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	if err != nil {
		if !p.warned {
			p.log.Warn("rf: the AMBE vocoder failed; the Parrot plays back as recorded (is the vocoder installed and running, or the AMBE chip answering?)",
				"codec", p.c.Codec, "err", err)
		}
		p.warned = true
		out = rec
	}
	p.play, p.ready = out, true
	p.mu.Unlock()
}

// transcodeFrames decodes every frame to audio, runs the audio through the
// codec (the radio's own codec is the decode and encode itself) and encodes
// it again. The count never changes.
func (p *Parrot) transcodeFrames(ctx context.Context, rec [][]byte) ([][]byte, error) {
	if err := p.needAMBE(); err != nil {
		return nil, err
	}
	pcm, err := p.toPCM(ctx, rec)
	if err != nil {
		return nil, err
	}
	if pcm, err = p.code(ctx, pcm); err != nil {
		return nil, err
	}
	return p.toAir(ctx, pcm)
}

// Step moves the Parrot on at now: it starts the playback once the delay has
// passed, and sends the frames that are due, one per frame time. The ticker
// calls it every Tick.
func (p *Parrot) Step(now time.Time) {
	var after []func(shower)
	p.mu.Lock()
	p.step(now, &after)
	p.mu.Unlock()
	p.show(after)
}

func (p *Parrot) step(now time.Time, after *[]func(shower)) {
	if !p.on {
		return
	}
	if p.ph == parrotWaiting && p.ready && !now.Before(p.endAt.Add(p.c.Delay)) {
		p.ids++
		p.call = p.ids
		p.ph, p.pos, p.start = parrotPlaying, 0, now
		h := p.hdr
		h.Call, h.Src, h.Suffix, h.Keyed = p.call, p.c.Src, "", time.Time{}
		if p.c.StationID != 0 {
			h.SrcID = p.c.StationID // else the radio's own ID stays
		}
		p.push(mode.FrameEvent{Kind: mode.FrameHeader, Call: p.call, Header: h})
		// The playback is a network talker named for the Parrot.
		t := mode.Talker{Callsign: p.c.Callsign, Slot: h.Slot, Since: now}
		if h.TG != 0 {
			t.Target = strconv.FormatUint(uint64(h.TG), 10)
		}
		*after = append(*after, func(s shower) { s.TalkStart(t) }, status(echotest.StatusPlaying))
	}
	if p.ph != parrotPlaying {
		return
	}
	due := int(now.Sub(p.start)/audio.FrameDuration) + 1
	for p.pos < len(p.play) && p.pos < due && len(p.out) < cap(p.out)-1 {
		p.push(mode.FrameEvent{Kind: mode.FrameVoice, Call: p.call,
			Frame: network.VoiceFrame{Call: p.call, Codec: p.c.Air, Data: p.play[p.pos]}})
		p.pos++
	}
	if p.pos >= len(p.play) {
		p.push(mode.FrameEvent{Kind: mode.FrameEnd, Call: p.call})
		p.resetLocked()
		*after = append(*after, func(s shower) { s.TalkEnd() }, status(echotest.ReadyText(p.c.Codec)))
	}
}

// push queues ev for the endpoint; it never blocks.
func (p *Parrot) push(ev mode.FrameEvent) {
	select {
	case p.out <- ev:
	default:
		p.log.Warn("rf: Parrot queue full, an event was lost", "kind", ev.Kind)
	}
}
