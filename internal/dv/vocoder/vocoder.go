// Package vocoder defines the voice codecs the engine uses and the software AMBE vocoder
// client that provides AMBE+2.
package vocoder

import (
	"context"

	"github.com/w1jar/nodespot/internal/dv/ambe2400"
)

const (
	PCMSamples = 160 // 20 ms at 8 kHz
	AMBEBytes  = 7   // AMBE+2 49 bits
	IMBEBytes  = 11  // IMBE 88 bits
	C2Bytes    = 8   // Codec2 3200, 64 bits
	DStarBytes = 9   // D-Star AMBE 2400 with its FEC, 72 bits as on the air
)

// AMBE is the AMBE+2 vocoder (DMR, YSF, NXDN).
type AMBE interface {
	Encode(ctx context.Context, pcm *[PCMSamples]int16) ([AMBEBytes]byte, error)
	Decode(ctx context.Context, f [AMBEBytes]byte) ([PCMSamples]int16, error)
}

// DStar is an AMBE vocoder that also codes D-Star's AMBE (an AMBE-3000 chip;
// without one D-Star has DStarCodec): 9-byte frames with their FEC, the voice
// part of a D-Star frame as it goes on the air. A frame that failed comes with an error
// (ErrTimeout when the chip did not answer in time) and silence PCM, or for an
// encode a zero frame, which the caller drops or replaces with D-Star's silent
// frame.
type DStar interface {
	EncodeDStar(ctx context.Context, pcm *[PCMSamples]int16) ([DStarBytes]byte, error)
	DecodeDStar(ctx context.Context, f [DStarBytes]byte) ([PCMSamples]int16, error)
}

// DStarRefuser is a DStar that can turn out not to code D-Star after all, as
// the software encoder of an AMBE server does: DStarRefused is then the error
// its frames get (ErrUnsupported), and nil as long as that is not known.
type DStarRefuser interface {
	DStarRefused() error
}

// IMBE is implemented by internal/dv/imbe (pure Go, stateful, not safe for
// concurrent use: one instance per direction and call).
// Bit packing: u0..u7 vectors (12,12,12,12,11,11,11,7 bits) MSB-first.
type IMBE interface {
	Encode(pcm *[PCMSamples]int16) [IMBEBytes]byte
	Decode(f *[IMBEBytes]byte) [PCMSamples]int16
}

// Codec2 is a Codec2 3200 coder (M17): 8 kHz, 160 samples in, 8 bytes out,
// the same frame size the bridge uses, so no resampling. Stateful and not
// safe for concurrent use: one instance per direction and call.
type Codec2 interface {
	Encode(pcm *[PCMSamples]int16) [C2Bytes]byte
	Decode(f *[C2Bytes]byte) [PCMSamples]int16
}

// DStarCodec is a D-Star coder in software (AMBE2400), with the frames of
// DStar. Stateful and not safe for concurrent use: one instance per direction
// and call.
type DStarCodec interface {
	Encode(pcm *[PCMSamples]int16) [DStarBytes]byte
	// Decode plays a frame DStarHeadroomDb under its level.
	Decode(f *[DStarBytes]byte) [PCMSamples]int16
}

// DStarHeadroomDb is how far under its level DStarCodec decodes a call, so
// that a loud one does not clip.
const DStarHeadroomDb = ambe2400.HeadroomDb

// slotKey is the context key of WithSlot.
type slotKey struct{}

// WithSlot is ctx carrying the DMR timeslot (1 or 2) of the call a frame
// belongs to, for a vocoder that one timeslot holds at a time (the AMBE-3000
// chip's pin): a mode with a call on each slot of a duplex hat codes each
// call on its own slot. SlotOf reads it.
func WithSlot(ctx context.Context, slot int) context.Context {
	return context.WithValue(ctx, slotKey{}, slot)
}

// SlotOf is the timeslot WithSlot put on ctx, 0 when there is none.
func SlotOf(ctx context.Context) int {
	s, _ := ctx.Value(slotKey{}).(int)
	return s
}

// SilenceAMBE is the AMBE+2 frame that decodes to silence; it replaces a
// frame whose encode timed out.
var SilenceAMBE = [AMBEBytes]byte{0xf8, 0x01, 0xa9, 0x9f, 0x8c, 0xe0, 0x80}

// CheckedAMBE is an AMBE vocoder that tells a frame it coded from the
// SilenceAMBE its Encode returns, with no error, for a frame it did not
// answer (MD380).
type CheckedAMBE interface {
	EncodeChecked(ctx context.Context, pcm *[PCMSamples]int16) (f [AMBEBytes]byte, coded bool, err error)
}

// SelfRecovering is a vocoder that finds out by itself when it answers again
// after it went down (Stats.Down): the AMBE-3000 client reopens its link in
// the background. The software vocoder (MD380) is not: its Down clears only
// with a frame that works, so a caller that waits for it tries it with a
// frame now and then.
type SelfRecovering interface {
	RecoversItself()
}

// EncodeChecked encodes pcm with a and reports whether the vocoder coded it.
// coded is false when f is silence in place of a frame the vocoder did not
// answer (a timeout, an error, or the vocoder down), so a caller can tell a
// vocoder that is not answering from speech that is silent: a frame the
// vocoder coded from silence is coded. A vocoder that is not a CheckedAMBE
// coded the frame when Encode returned no error.
func EncodeChecked(ctx context.Context, a AMBE, pcm *[PCMSamples]int16) (f [AMBEBytes]byte, coded bool, err error) {
	if c, ok := a.(CheckedAMBE); ok {
		return c.EncodeChecked(ctx, pcm)
	}
	f, err = a.Encode(ctx, pcm)
	return f, err == nil, err
}

// Stats are the vocoder client counters, summed over both directions.
type Stats struct {
	Frames   uint64 // requests answered by the software AMBE vocoder
	Timeouts uint64 // requests that timed out or failed (replaced by silence)
	Down     bool   // too many consecutive timeouts
}
