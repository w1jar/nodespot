package node

import (
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// 48 kHz audio (docs/OPUS.md). An AllStar link with Opus carries the full
// bandwidth. The node keeps working on 8 kHz frames, made from the 48 kHz ones
// with the filter the sound chip's audio always went through, and carries the
// 48 kHz audio beside them in one audio.Sound, through the same queues and the
// same gain and AGC calls, to what can use it: Listen, the browser's
// microphone, and a USB sound device with no radio behind it
// (Advanced.WideAudio). An SA818 or K4H818 gets it up to a limit the owner
// picks (RadioConfig.FMAudioHz, fmwide.go). Everything decided from the audio
// (squelch of silence, DTMF, the meters) is decided from the 8 kHz side.
//
// Any other transmitter, and these two until a limit is picked, only ever gets
// the 8 kHz audio, with the filters, pre-emphasis and levels it always had:
// with WideAudio on the node does not key the device's PTT line (setPTT), and
// playAir sends no 48 kHz audio while that line is keyed.

// setRadioWide runs the sound device at 48 kHz while p asks for it: both ways
// with WideAudio, only to the radio with FMAudioHz. Called with mu.
func (e *Engine) setRadioWide(p stepParams) {
	if r, ok := e.o.Radio.(radio.WideRadio); ok {
		r.SetWide(p.wideAudio, p.wideAudio || p.fmAudio != 0)
	}
}

// playAir sends one frame to the radio: net is the network's audio as the
// radio gets it (wide: the same at 48 kHz, or nil) and out what the node adds.
// A device at 48 kHz gets all its audio that way, through one converter, so
// there is no step in the sound where a call begins or ends; but never while
// its PTT line is keyed, unless that keys a radio module with FMAudioHz set.
// Called with mu.
func (e *Engine) playAir(net *audio.Frame, wide *audio.Wide, out *audio.Frame, p stepParams) {
	all := audio.Sound{PCM: *net}
	if p.fmAudio != 0 || p.wideAudio && !e.o.Radio.PTT() {
		all.Wide = wide
		all.Mix(out, e.sx.airUp)
		all.Wide = e.sx.airUp.Wide(all)
		if p.fmAudio != 0 {
			e.sx.fm.air(all.Wide, p.fmAudio)
		}
	} else {
		mix(&all.PCM, out)
	}
	e.o.Radio.Play(all)
}
