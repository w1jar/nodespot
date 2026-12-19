// Package vocoder defines the voice codecs the engine uses and the software AMBE vocoder
// client that provides AMBE+2.
package vocoder

import "context"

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

// DStar is a vocoder that also codes D-Star's AMBE (an AMBE-3000 chip; the
// software vocoder cannot): 9-byte frames with their FEC, the voice part of a
// D-Star frame as it goes on the air. A frame that failed comes with an error
// (ErrTimeout when the chip did not answer in time) and silence PCM, or for an
// encode a zero frame, which the caller drops or replaces with D-Star's silent
// frame.
type DStar interface {
	EncodeDStar(ctx context.Context, pcm *[PCMSamples]int16) ([DStarBytes]byte, error)
	DecodeDStar(ctx context.Context, f [DStarBytes]byte) ([PCMSamples]int16, error)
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

// Stats are the vocoder client counters, summed over both directions.
type Stats struct {
	Frames   uint64 // requests answered by the software AMBE vocoder
	Timeouts uint64 // requests that timed out or failed (replaced by silence)
	Down     bool   // too many consecutive timeouts
}
