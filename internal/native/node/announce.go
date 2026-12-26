package node

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// After a mode switch the node says the new mode's name on the air (a short
// spoken clip, see internal/native/prompts). Every switch that changes the
// active mode asks for it once: Select (the web UI's Make active and the
// schedules) and a mode switch from a DMR radio. Start, a config reload and a
// mode's own restart do not. The setting is the dial plan's Announce.

// announceWait is how long an announcement waits for the channel to be free
// before it is skipped. A variable for tests.
var announceWait = 5 * time.Second

// holdWait is how long a notice or announcement waits for the slot: base plus
// the RF hang and the rf package's guard after the radio's own call, which
// these calls wait out before they key.
func (e *Engine) holdWait(base time.Duration) time.Duration {
	e.mu.Lock()
	h := e.cfg.Station.Advanced.Hang()
	e.mu.Unlock()
	return base + h + rf.NoticeGuard
}

// radioReply is where a mode switch from a DMR radio is answered: the slot of
// the call, the mode's code (the call's source) and the caller's ID.
type radioReply struct {
	slot     int
	code, id uint32
}

// announcer is an RF link that can transmit a call of its own (rf.Endpoint).
type announcer interface {
	Announce(ctx context.Context, a rf.Announcement) error
}

// silentFrame reports whether a PCM frame is silent (every sample is zero or
// nearly so).
func silentFrame(f *audio.Frame) bool {
	for _, v := range f {
		if v > 8 || v < -8 {
			return false
		}
	}
	return true
}

// hatRadio is true when the radio is the MMDVM hat (an RF link), false for a
// sound-chip radio.
func (e *Engine) hatRadio() bool { return e.o.RF != nil }

// announceOn reports whether the setting is on.
func (e *Engine) announceOn() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.DialPlan.AnnounceOn()
}

// announceSwitch asks for the spoken name of mode name after a switch to it.
// For a switch from a radio r says where the radio is answered, and the
// result tells whether the announcement is its answer (true: no silent
// confirmation is needed; it falls back to one itself when it cannot play).
// It never blocks: the clip plays on another goroutine, or in the audio step.
func (e *Engine) announceSwitch(name string, r *radioReply) bool {
	return e.speak(name, []string{prompts.ModePrefix + name}, r)
}

// speak plays the clip composed of tokens (see prompts.Compose) as
// announcement name, with the same rules and result as announceSwitch.
func (e *Engine) speak(name string, tokens []string, r *radioReply) bool {
	return e.speakThen(name, tokens, r, nil)
}

// speakThen is speak with a func that is called, on its own goroutine, once a
// sound-chip radio has sent the whole clip. It is not called for a clip that
// was cut short or not played, nor on a hat.
func (e *Engine) speakThen(name string, tokens []string, r *radioReply, then func()) bool {
	if !e.announceOn() {
		return false
	}
	if e.hatRadio() {
		// No link phrase on a hat: the mode's name is all that is said.
		var kept []string
		for _, t := range tokens {
			if strings.HasPrefix(t, prompts.ModePrefix) {
				kept = append(kept, t)
			}
		}
		tokens = kept
	}
	frames := prompts.Compose(tokens...)
	if len(frames) == 0 {
		return false
	}
	if h := e.annTokens; h != nil {
		h(tokens)
	}
	if h := e.annHook; h != nil {
		h(name, r)
		return r != nil
	}
	return e.play(name, frames, r, then)
}

// play sends the clip on the air: through the hat's vocoder, or the sound
// chip's audio step.
func (e *Engine) play(name string, frames []audio.Frame, r *radioReply, then func()) bool {
	switch {
	case e.o.RF == nil:
		e.queueSoundChip(name, frames, then)
		return false
	case !e.dmrHat():
		e.annSkipOnce.Do(func() {
			e.log.Info("announce: not played: the mode name is spoken on an MMDVM hat in DMR mode or a sound-chip radio only", "hat", e.o.ModemConfig.HatMode)
		})
		return false
	}
	if _, ok := e.o.RF.(announcer); !ok {
		return false
	}
	if r != nil {
		// The caller's goroutine is the switch's own, off opMu and the engine loop.
		e.playHat(name, frames, r, nil)
		return true
	}
	in := e.announceHost(name) // in Split, the slot of the mode it names
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.playHat(name, frames, nil, in)
	}()
	return false
}

// hatCall is the call the announcement goes out as on a DMR hat.
func (e *Engine) hatCall(r *radioReply, in *instance) (a rf.Announcement, ok bool) {
	if r != nil {
		// A private call from the mode's code to the caller.
		return rf.Announcement{Slot: r.slot, Src: r.code, Dst: r.id, Private: true}, true
	}
	if in == nil || e.o.RF == nil {
		return a, false
	}
	e.mu.Lock()
	station, plan, split := e.cfg.Station.DMRID, e.cfg.DialPlan, e.splitFor(e.cfg)
	e.mu.Unlock()
	return e.hatCallFor(in, station, plan, split)
}

// hatCallFor is hatCall for the active mode in, with the station's DMR ID and
// dial plan and Split state (splitFor of the config) as read under mu. It
// takes no lock, so callers may hold mu.
func (e *Engine) hatCallFor(in *instance, station uint32, plan mode.DialPlan, split bool) (a rf.Announcement, ok bool) {
	if in == nil || e.o.RF == nil {
		return a, false
	}
	slots := e.o.RF.Slots()
	if len(slots) == 0 {
		return a, false
	}
	// The mode's own timeslot, as syncRF links it.
	slot := slots[len(slots)-1]
	for _, s := range slots {
		if s == e.radioSlot(in) {
			slot = s
		}
	}
	if last := e.radioLast.Load(); last != nil && len(slots) == 2 && !split {
		slot = (*last)() // the slot the radio last used (see rf.ShareAny)
	}
	a.Slot = slot
	src := station
	if src == 0 {
		src = plan.Code(in.name)
	}
	a.Src = src
	// A group call to the talkgroup the mode is linked to; a mode with no
	// talkgroup (a reflector or a node) is told by a private call to the
	// station's own ID, which the station's radio shows.
	if t := in.m.Status().Target; t != nil && IsDMRNet(in.name) && !t.Private {
		if tg, err := strconv.ParseUint(t.ID, 10, 32); err == nil && tg > 0 {
			a.Dst = uint32(tg)
			return a, true
		}
	}
	if station == 0 {
		return a, false
	}
	a.Src, a.Dst, a.Private = plan.Code(in.name), station, true
	return a, true
}

func (e *Engine) dialPlan() mode.DialPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.DialPlan
}

// announceLeadIn is how many frames of silence (18 frames, 360 ms) start a hat
// announcement, so the radio can lock on before the mode name begins.
const announceLeadIn = 18

// playHat sends the clip through the software AMBE vocoder as a call on the
// hat, waiting up to announceWait for the slot to be free. For a switch from a
// radio (r set) it is the answer, and a silent notice goes instead when the
// clip cannot be played.
func (e *Engine) playHat(name string, frames []audio.Frame, r *radioReply, in *instance) {
	fallback := func() {
		if r != nil {
			e.confirmSwitch(r.slot, r.code, r.id)
		}
	}
	a, ok := e.hatCall(r, in)
	if !ok {
		e.log.Info("announce: not played: no call to send it on", "mode", name)
		return
	}
	ann := e.o.RF.(announcer)
	var silent int
	var err error
	if a.Frames, silent, err = e.hatEncode(e.ctx, a.Slot, frames); err != nil {
		if e.ctx.Err() == nil {
			if errors.Is(err, errVocoderSilent) {
				e.log.Info("announce: not played: the AMBE vocoder did not answer in time", "mode", name)
			} else {
				e.log.Info("announce: not played: the AMBE vocoder failed: " + err.Error())
			}
		}
		fallback()
		return
	}
	if err := e.sendAnnounce(ann, name, a, silent, nil); err != nil && !errors.Is(err, rf.ErrNoticeBusy) && e.ctx.Err() == nil {
		e.log.Info("announce: not played: " + err.Error())
		fallback()
	}
}

// sendAnnounce puts a on the air, waiting up to announceWait for the slot to be
// free (rf.ErrNoticeBusy when it was not: logged). old, when set, tells that a
// waited too long to still be said, and is dropped. silent is for the log.
func (e *Engine) sendAnnounce(ann announcer, name string, a rf.Announcement, silent int, old func() bool) error {
	var stats rf.AnnounceStats
	a.Stats = &stats
	deadline := time.Now().Add(e.holdWait(announceWait))
	for {
		if old != nil && old() {
			e.log.Debug("announce: dropped: no longer news", "mode", name)
			return nil
		}
		err := ann.Announce(e.ctx, a)
		if !errors.Is(err, rf.ErrNoticeBusy) {
			if err == nil {
				e.log.Info("announce: sent "+name, "slot", a.Slot, "src", a.Src, "dst", a.Dst, "private", a.Private,
					"frames", len(a.Frames), "silent_frames", silent, "write_errors", stats.WriteErrors)
			}
			return err
		}
		if time.Now().After(deadline) {
			e.log.Info("announce: skipped: the channel is busy", "mode", name, "slot", a.Slot)
			return err
		}
		select {
		case <-e.ctx.Done():
			return e.ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// errVocoderSilent is hatEncode's error when the vocoder answered most of the
// clip's voiced frames with SilenceAMBE: the vocoder client's answer to a
// timeout, with no error.
var errVocoderSilent = errors.New("the AMBE vocoder did not answer in time")

// hatEncode encodes frames with the software AMBE vocoder for a call on the
// hat on slot, after announceLeadIn frames of silence. silent is how many voiced
// frames came back as SilenceAMBE.
func (e *Engine) hatEncode(ctx context.Context, slot int, frames []audio.Frame) (out [][]byte, silent int, err error) {
	voc := e.vocoderFor(slot)
	out = make([][]byte, 0, announceLeadIn+len(frames))
	for range announceLeadIn {
		silence := vocoder.SilenceAMBE
		out = append(out, silence[:])
	}
	voiced := 0 // clip frames that were not silent
	for i := range frames {
		pcm := [vocoder.PCMSamples]int16(frames[i])
		b, err := voc.Encode(ctx, &pcm)
		if err != nil {
			return nil, silent, err
		}
		if !silentFrame(&frames[i]) {
			voiced++
			if b == vocoder.SilenceAMBE {
				silent++
			}
		}
		out = append(out, b[:])
	}
	if silent*2 > len(frames) && voiced > 0 {
		return nil, silent, errVocoderSilent
	}
	return out, silent, nil
}

// frameSource plays frames as an audio.Source.
type frameSource struct {
	f []audio.Frame
	i int
}

// Next implements audio.Source.
func (s *frameSource) Next(f *audio.Frame) bool {
	if s.i >= len(s.f) {
		return false
	}
	*f = s.f[s.i]
	s.i++
	return true
}

// queueSoundChip hands the clip to the audio step, which keys the radio for it
// as it does for the station ID once the channel is free.
func (e *Engine) queueSoundChip(name string, frames []audio.Frame, then func()) {
	if e.o.RadioAbsent {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := &e.sx
	if s.ann != nil {
		e.log.Info("announce: replaced a clip that had not played", "mode", name)
	}
	clip := newClipSource(&frameSource{f: frames}, e.stepParamsLocked())
	s.ann, s.annGo, s.annLimit, s.annMode, s.annThen = clip, false, e.now().Add(announceWait), name, then
}
