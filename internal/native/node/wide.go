package node

import (
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/dtmf"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// 48 kHz audio (docs/OPUS.md). An AllStar link with Opus carries the full
// bandwidth. The node keeps working on 8 kHz frames, made from the 48 kHz ones
// with the filter the sound chip's audio always went through, and carries the
// 48 kHz frame beside them (*audio.Wide, nil when there is none) to what can
// use it: Listen, the browser's microphone, and a USB sound device with no
// radio behind it (Advanced.WideAudio). Everything decided from the audio
// (levels, squelch of silence, DTMF, the meters) is decided from the 8 kHz
// frame.
//
// A transmitter only ever gets the 8 kHz audio, with the filters, pre-emphasis
// and levels it always had: with WideAudio on the node does not key the
// device's PTT line (setPTT), and playAir sends no 48 kHz audio while that line
// is keyed.

// wideAudio is the 48 kHz side of the step: the twins of the AGCs the 8 kHz
// frames go through. Guarded by Engine.mu.
type wideAudio struct {
	netDown *audio.Down // the network's 48 kHz audio to 8 kHz
	netAGC  *audio.AGC
	// airUp and listenUp raise what the node adds (tones, the ID, messages) to
	// 48 kHz, and for the radio all other audio while it plays at 48 kHz.
	airUp, listenUp *audio.Up

	rfAGC  *audio.AGC
	rfHold [dtmf.MinFrames]*audio.Wide // rfHold's frames
}

func newWideAudio() wideAudio {
	return wideAudio{
		netDown: audio.NewDown(), netAGC: audio.NewAGC(),
		airUp: audio.NewUp(), listenUp: audio.NewUp(),
		rfAGC: audio.NewAGC(),
	}
}

// netEnd and rfStart start the next call afresh.
func (w *wideAudio) netEnd() {
	w.netDown.Reset()
	w.netAGC.Reset()
	w.listenUp.Reset()
}

func (w *wideAudio) rfStart() {
	w.rfAGC.Reset()
	w.rfHold = [len(w.rfHold)]*audio.Wide{}
}

// wideRadioLocked is the sound device when it runs at 48 kHz (WideAudio), else
// nil.
// Called with mu.
func (e *Engine) wideRadioLocked(p stepParams) radio.WideRadio {
	r, ok := e.o.Radio.(radio.WideRadio)
	if !ok {
		return nil
	}
	r.SetWide(p.wideAudio)
	if !p.wideAudio {
		return nil
	}
	return r
}

// setNetWide tells the active mode whether Step takes its 48 kHz audio: not
// while its audio goes to a hat (rf.Bridge takes 8 kHz), when m is nil. Called
// with mu.
func (e *Engine) setNetWide(m mode.Mode) {
	if e.active == nil {
		return
	}
	if w, ok := e.active.m.(mode.WideMode); ok {
		w.SetWide(m != nil && e.o.RF == nil)
	}
}

// netWide is m's queue of 48 kHz audio, nil when it has none.
func netWide(m mode.Mode) <-chan audio.Wide {
	if w, ok := m.(mode.WideMode); ok {
		return w.RecvWide()
	}
	return nil
}

// netQueued is how many frames of m's audio wait to be played.
func netQueued(m mode.Mode) int { return len(m.Recv()) + len(netWide(m)) }

// netDrain drops the audio m has waiting and returns how many frames it was.
func netDrain(m mode.Mode) int { return drain(m.Recv()) + drain(netWide(m)) }

// netNext takes the next frame of m's audio, with its 48 kHz side when it has
// one. Called with mu.
func (e *Engine) netNext(m mode.Mode) (f audio.Frame, w *audio.Wide, ok bool) {
	select {
	case f = <-m.Recv():
		return f, nil, true
	default:
	}
	select {
	case wf := <-netWide(m):
		return e.sx.wide.netDown.Frame(&wf), &wf, true
	default:
		return f, nil, false
	}
}

// addWide mixes the 8 kHz frame b into a, through up.
func addWide(a *audio.Wide, b *audio.Frame, up *audio.Up) {
	w := up.Frame(b)
	mixSamples(a[:], w[:])
}

// playAir sends one frame to the radio: out is what the node adds, net the
// network's audio and w the same at 48 kHz (nil: none). A device at 48 kHz (r)
// gets all of it that way, through one converter, so there is no step in the
// sound where a call begins or ends; but never while its PTT line is keyed.
func (e *Engine) playAir(r radio.WideRadio, out, net *audio.Frame, w *audio.Wide) {
	all := *out
	mix(&all, net)
	if r == nil || e.o.Radio.PTT() {
		e.o.Radio.Play(all)
		return
	}
	fr := radio.WideFrame{Frame: all}
	if w != nil {
		fr.Wide = *w
		addWide(&fr.Wide, out, e.sx.wide.airUp)
	} else {
		addWide(&fr.Wide, &all, e.sx.wide.airUp)
	}
	r.PlayWide(fr)
}

// sendRF gives m one frame of the radio's audio, at 48 kHz when there is that
// and the link takes it.
func sendRF(m mode.Mode, f audio.Frame, w *audio.Wide) {
	if w != nil {
		if wm, ok := m.(mode.WideMode); ok && wm.WideTx() {
			wm.SendWide(*w)
			return
		}
	}
	m.Send(f)
}
