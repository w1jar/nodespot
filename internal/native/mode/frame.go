package mode

import (
	"errors"
	"fmt"

	"github.com/w1jar/nodespot/internal/native/audio"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// FrameKind says what a FrameEvent carries.
type FrameKind int

// Frame event kinds.
const (
	FrameHeader FrameKind = iota + 1 // a network call starts (Header)
	FrameVoice                       // one voice frame of it (Frame)
	FrameEnd                         // it ended (Call)
)

// FrameEvent is one step of a network call delivered as coded frames.
// Call is the mode's own id of the call: Header.Call and Frame.Call carry
// the same value.
type FrameEvent struct {
	Kind   FrameKind
	Call   uint64
	Header network.CallHeader
	Frame  network.VoiceFrame
}

// FrameMode is a Mode that can also carry a network's coded voice frames
// as they are, with no vocoder in the path: a digital radio (an MMDVM
// modem) hands DMR AMBE straight to a DMR network and back. The audio
// methods of Mode keep working; a caller uses one path or the other for a
// call, not both.
type FrameMode interface {
	Mode
	// FrameCodec is the codec of the network's frames, and false when the
	// mode is not started.
	FrameCodec() (network.Codec, bool)
	// SetFrames switches received calls between decoded audio (Recv, the
	// default) and coded frames (RecvFrames). Display events (talk start
	// and end) are sent either way.
	SetFrames(on bool)
	// RecvFrames carries received calls while SetFrames(true). The channel
	// stays the same for the life of the Mode; events are dropped when it
	// is full.
	RecvFrames() <-chan FrameEvent
	// SendHeader starts a transmission of coded frames, ending one already
	// under way. The mode fills in what the network needs from its own
	// link (slot, room); h.Src, h.SrcID, h.TG and h.Private are used when
	// set. h.Call is ignored, and so is h.Slot unless the mode runs on both
	// slots of the radio (Env.RFBothSlots).
	SendHeader(h network.CallHeader) error
	// SendFrame is one coded frame of the transmission. f.Codec must be
	// FrameCodec; f.Call and f.Seq are ignored (the mode numbers frames
	// itself). It never blocks.
	SendFrame(f network.VoiceFrame) error
	// EndFrames ends the transmission behind the frames already queued.
	EndFrames() error
}

// ErrCallConsumed is returned by SendHeader when the mode took the call
// for itself and passes nothing on (an RF call to the unlink talkgroup).
// It is not a failure: the caller drops the call's frames quietly.
var ErrCallConsumed = errors.New("mode: call consumed, not passed on")

// ErrNothingLinked is what an error of SendHeader matches (errors.Is) when the
// call goes nowhere because the mode has nothing linked to send it to, or its
// link is not up. The node tells a radio that cannot see it.
var ErrNothingLinked = errors.New("mode: nothing is linked")

// ErrUnlinkedCall is ErrNothingLinked as a quiet refusal, like
// ErrCallConsumed: the mode has said so in the log itself.
var ErrUnlinkedCall = fmt.Errorf("%w: %w", ErrCallConsumed, ErrNothingLinked)

// ErrLinkChanged is returned by SendHeader for an RF call keyed up before
// the mode's link last changed (network.CallHeader.Keyed): it goes to the
// link it was keyed on or nowhere. Like ErrCallConsumed (which it wraps)
// it is not a failure, and the call's frames are dropped quietly.
var ErrLinkChanged = fmt.Errorf("mode: the link changed after the radio keyed up: %w", ErrCallConsumed)

// Retuner is a Mode that can change its own target, as when an RF call
// keys a talkgroup other than the tuned one. The node sets the callback
// so that such a change is remembered like one made from the UI.
type Retuner interface {
	// OnRetune sets f, called after the mode retuned itself from RF with
	// the new target, or with nil after it unlinked. f must not block.
	OnRetune(f func(t *Target))
}

// SlotRetuner is a Retuner that keeps one target per slot (a DMR mode on
// both slots of a duplex hat). The node prefers it to OnRetune.
type SlotRetuner interface {
	// OnSlotRetune sets f, called after the mode retuned slot (1 or 2; 0
	// when the mode has one target) from RF with the slot's new target, or
	// with nil after the slot unlinked. f must not block.
	OnSlotRetune(f func(slot int, t *Target))
}

// OpenStarter is a Mode that starts with nothing tuned when StartsOpen
// is true: activating it does not reconnect the remembered targets (they
// stay for display and Reconnect). BrandMeister over Homebrew and DMR+
// start Open, so the statics play (docs/DMR_STATICS.md).
type OpenStarter interface{ StartsOpen() bool }

// SlotBlockedError is a tune the mode refuses because of the slot (a
// talkgroup that is static on the other slot, or a slot that is switched
// off). Its text is the message for the operator, shown as it is.
type SlotBlockedError struct{ Msg string }

func (e *SlotBlockedError) Error() string { return e.Msg }

// ListenHeadroomDb is how far under its level a ListenTapper hands over its
// audio, on the tap and on Recv (Headroomer), so that a loud call does not
// clip before it is leveled.
const ListenHeadroomDb = vocoder.DStarHeadroomDb

// ListenTapper is a FrameMode that can decode its calls for the browser's
// Listen only: D-Star, on a node with no analog radio. A hat of another mode
// never plays it (PlayOnly), and a D-Star hat plays the frames and has no
// decoded copy to tap (its leveler decodes only DMR, YSF and NXDN). With a tap
// set the decoded audio never goes to Recv. With none (a node with an analog
// radio) it goes to Recv, as that of the other modes, and Listen hears what
// the radio transmits.
type ListenTapper interface {
	// SetListenTap sets where the decoded audio of a call (the FrameEvent.Call
	// id) goes, and want, which says whether anybody listens: with nobody,
	// nothing is decoded and the vocoder is left alone. tap must not block.
	// Nil tap: every call is decoded to Recv. Either way the audio is
	// ListenHeadroomDb under its level.
	SetListenTap(tap func(call uint64, f *audio.Frame), want func() bool)
}

// PlayOnly is a mode the node's analog radio plays but never talks to: D-Star
// (docs/MMDVM-DSTAR.md). The radio's audio is not sent to it, and its calls are
// never coded again for an MMDVM hat: only a hat of its own mode gets them, as
// they came.
type PlayOnly interface {
	PlayOnly() bool
}

// NetQuality counts what reached a mode of its network's voice, since it was
// made.
type NetQuality struct {
	// Counted: the network numbers its packets and the mode follows them (DMR,
	// YSF and D-Star); without it only Frames counts.
	Counted bool
	// Frames is the voice frames that came in, of 20 ms.
	Frames uint64
	// Lost is the packets that never came, Filled the frames made up for them,
	// Stale those overtaken or sent twice, and Jumps the holes in the voice
	// that were there before the network numbered it.
	Lost, Filled, Stale, Jumps uint64
	// BitErrs is the bit errors the voice came with from the caller's radio.
	BitErrs uint64
}

// NetQualityer is a mode that counts its network's voice (NetQuality).
type NetQualityer interface {
	NetQuality() NetQuality
}

// Headroomer is a mode whose audio on Recv is under its level by
// RecvHeadroomDb, which the node makes up for when it levels it.
type Headroomer interface {
	RecvHeadroomDb() float64
}
