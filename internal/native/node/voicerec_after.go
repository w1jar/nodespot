package node

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	ambecfg "github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/audio"
)

// The recorder's "after" files are a transmission as the other end hears it:
// the frames of an "encode" recording, decoded when the transmission is over.
// A decoder keeps the state of the call it plays, and a call must not wait for
// the recorder. So it is decoded on a software encoder of this machine that the
// node does not use, as the default settings have with one call at a time. If
// there is none, the node's own encoder does it, from the start again each time
// a call has used it in between. Either way only while no call is coded.
const (
	recAfterIdle   = time.Second // without a coded frame: no call is on
	recAfterWarm   = 5           // silent frames before the recording, for the decoder's state
	recAfterFrame  = 500 * time.Millisecond
	recAfterFails  = 10              // frames in a row that fail: this decoder does not work
	recAfterGiveUp = 3 * time.Minute // after the recorder is off
	// recAfterKeep is how long the spare encoder is kept after a recording, so
	// that the next one does not wait for the AMBE server to give it out again.
	recAfterKeep = 30 * time.Second
)

var (
	errVocoderBusy = errors.New("the vocoder is in use")
	errRecDropped  = errors.New("the recording is no longer wanted")
)

// voiceRecJob is a recording to decode.
type voiceRecJob struct {
	slot    int
	start   time.Time
	frames  [][vocoder.AMBEBytes]byte
	noSpare bool // the spare encoder did not work
}

// job is the first recording to decode, nil if there is none. Those that did
// not get their turn in time are given up.
func (r *voiceRec) job(now time.Time) *voiceRecJob {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.todo) == 0 {
		return nil
	}
	if !r.on.Load() && now.Sub(r.offAt) > recAfterGiveUp {
		r.todo = nil
		r.note = "The sound after the vocoder is missing in some recordings: the vocoder was in use."
		return nil
	}
	return r.todo[0]
}

// wanted reports whether j is still to be decoded: Delete drops it.
func (r *voiceRec) wanted(j *voiceRecJob) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.todo, j)
}

// decoded ends j and saves t, what came of it. With nil there is a note.
func (r *voiceRec) decoded(j *voiceRecJob, t *voiceRecTalk) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.Index(r.todo, j)
	if i < 0 {
		return
	}
	r.todo = slices.Delete(r.todo, i, i+1)
	if t == nil {
		r.note = "The sound after the vocoder is missing in some recordings: no vocoder decoded it."
		return
	}
	r.save(t)
}

// decodeRecordings is the worker that makes the "after" files.
func (e *Engine) decodeRecordings(ctx context.Context) {
	t := time.NewTicker(voiceRecIdle / 4)
	defer t.Stop()
	var spare *ambe3000.Client
	var used time.Time
	drop := func() {
		if spare != nil {
			_ = spare.Close()
			spare = nil
		}
	}
	defer drop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			j := e.voiceRec.job(now)
			if j == nil || !e.vocoderIdle() {
				// Not kept either when the node has come to use it itself.
				if spare != nil && (now.Sub(used) > recAfterKeep || spare.Config().Where() != e.spareVocoder()) {
					drop()
				}
				continue
			}
			at := e.spareVocoder()
			if j.noSpare {
				at = ""
			}
			if spare != nil && spare.Config().Where() != at {
				drop()
			}
			if spare == nil && at != "" {
				spare = ambe3000.New(ambe3000.Config{Server: at})
			}
			e.decodeRecording(ctx, j, spare)
			used = time.Now()
		}
	}
}

// vocoderIdle reports whether no call is being coded.
func (e *Engine) vocoderIdle() bool {
	return time.Since(time.Unix(0, e.vocUsed.Load())) >= recAfterIdle
}

// spareVocoder is the place of a software encoder of this machine that the
// node does not use now, "" if there is none.
func (e *Engine) spareVocoder() string {
	if e.o.AMBE != nil {
		return ""
	}
	two := e.twoSlots()
	e.mu.Lock()
	a := e.cfg.Station.Advanced
	e.mu.Unlock()
	first, second := e.encoderPlaces(a)
	for _, c := range e.localAMBE().Channels() {
		at := net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port))
		if c.Type == ambecfg.Software && at != first.at && (!two || at != second.at) {
			return at
		}
	}
	return ""
}

// decodeRecording decodes j on spare, or on the node's own encoder if that is
// nil or does not work. It leaves j for later when a call needs the encoder.
func (e *Engine) decodeRecording(ctx context.Context, j *voiceRecJob, spare *ambe3000.Client) {
	var t *voiceRecTalk
	err := errors.New("no vocoder")
	if spare != nil {
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err = spare.WaitReady(wait); err == nil {
			t, err = e.playRecording(ctx, j, spare, true)
		}
		cancel()
		j.noSpare = err != nil
	}
	if err != nil && ctx.Err() == nil && !errors.Is(err, errRecDropped) {
		if voc, _ := e.vocoderAt(j.slot); voc != nil {
			t, err = e.playRecording(ctx, j, voc, false)
		}
	}
	switch {
	case ctx.Err() != nil, errors.Is(err, errRecDropped), errors.Is(err, errVocoderBusy):
		return
	case err != nil:
		e.log.Warn("voice recorder: not decoded", "err", err)
	}
	e.voiceRec.decoded(j, t)
}

// playRecording decodes j on voc. When a call begins it waits if voc is its own
// (spare), and gives up with errVocoderBusy if not.
func (e *Engine) playRecording(ctx context.Context, j *voiceRecJob, voc vocoder.AMBE, spare bool) (*voiceRecTalk, error) {
	decode := func(f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
		for !e.vocoderIdle() {
			if !spare {
				return [vocoder.PCMSamples]int16{}, errVocoderBusy
			}
			if !e.voiceRec.wanted(j) {
				return [vocoder.PCMSamples]int16{}, errRecDropped
			}
			select {
			case <-ctx.Done():
				return [vocoder.PCMSamples]int16{}, ctx.Err()
			case <-time.After(audio.FrameDuration):
			}
		}
		dctx, cancel := context.WithTimeout(ctx, recAfterFrame)
		defer cancel()
		return voc.Decode(dctx, f)
	}
	for range recAfterWarm {
		_, _ = decode(vocoder.SilenceAMBE)
	}
	t := &voiceRecTalk{place: recAfter, slot: j.slot, start: j.start}
	fails := 0
	for i, f := range j.frames {
		if i%50 == 0 && !e.voiceRec.wanted(j) {
			return nil, errRecDropped
		}
		start := time.Now()
		pcm, err := decode(f)
		if errors.Is(err, errVocoderBusy) || errors.Is(err, errRecDropped) || ctx.Err() != nil {
			return nil, err
		}
		if fails++; err == nil {
			fails = 0
		}
		if fails >= recAfterFails || fails == len(j.frames) {
			return nil, err
		}
		t.add(time.Duration(i)*audio.FrameDuration, time.Since(start), err == nil, &f, (*audio.Frame)(&pcm))
	}
	by := "the node's vocoder"
	if c, ok := voc.(*ambe3000.Client); ok {
		switch info := c.Info(); info.ProdID {
		case "":
		case ambe3000.SoftwareChip:
			by = "the software vocoder"
		default:
			by = "a stick, " + info.ProdID
		}
	}
	t.head = "# the frames of the encode recording of this time, decoded afterwards by " + by + "\n"
	return t, nil
}

// add adds a frame that came at after the start.
func (t *voiceRecTalk) add(at, took time.Duration, ok bool, ambe *[vocoder.AMBEBytes]byte, pcm *audio.Frame) {
	t.frames++
	said, frame := "ok", "-"
	if !ok {
		said = "FAILED"
	}
	if ambe != nil {
		frame = fmt.Sprintf("%x", *ambe)
	}
	fmt.Fprintf(&t.txt, "%d %.1f %s %s %.1f\n", at.Milliseconds(), float64(took.Microseconds())/1000, said, frame, recDb(pcm))
	for _, s := range pcm {
		t.pcm = binary.LittleEndian.AppendUint16(t.pcm, uint16(s))
	}
}
