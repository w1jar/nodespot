package vocoder

import "github.com/w1jar/nodespot/internal/dv/ambe2400"

// AMBE2400 is the software D-Star vocoder: an encoder and a decoder of
// internal/dv/ambe2400 behind the DStarCodec interface.
type AMBE2400 struct {
	enc *ambe2400.Encoder
	dec *ambe2400.Decoder
}

// NewAMBE2400 returns a D-Star codec in its initial state.
func NewAMBE2400() *AMBE2400 {
	return &AMBE2400{enc: ambe2400.NewEncoder(), dec: ambe2400.NewDecoder()}
}

// Encode encodes 20 ms of PCM into one 9-byte frame.
func (c *AMBE2400) Encode(pcm *[PCMSamples]int16) [DStarBytes]byte { return c.enc.Encode(pcm) }

// Decode decodes one 9-byte frame into 20 ms of PCM, DStarHeadroomDb under
// its level.
func (c *AMBE2400) Decode(f *[DStarBytes]byte) [PCMSamples]int16 { return c.dec.Decode(f) }
