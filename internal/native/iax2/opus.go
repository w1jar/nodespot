package iax2

import (
	"errors"
	"fmt"

	"github.com/pion/opus"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Opus on an AllStar link (docs/OPUS.md): 48 kHz mono, one raw Opus packet per
// voice frame, 20 ms each as app_rpt sends them. The codec is picked when the
// call is set up; what we receive goes by the subclass of the last voice full
// frame, so a peer may send ulaw on an Opus call and the other way round.

const (
	// opusBitrate is what we send: as much as ulaw, so a link never needs
	// more than it did.
	opusBitrate = 64000
	// opusMaxPacket bounds a packet we send (RFC 6716: 1275 bytes a frame).
	opusMaxPacket = 1275
	// opusMaxSamples is the longest packet, 120 ms.
	opusMaxSamples = 6 * audio.WideSamples
	// opusMaxLoss is how many lost frames in a row are concealed; then
	// silence.
	opusMaxLoss = 5
)

// packet is one 20 ms entry of the jitter buffer.
type packet struct {
	pcm  Frame  // ulaw, decoded
	opus []byte // an Opus packet, else nil
	// part is which 20 ms of its Opus packet the entry stands for: a longer
	// packet fills several, and only part 0 carries the bytes.
	part int
	wide bool // it came as Opus
}

// halve conceals a lost entry: ulaw repeats the last frame at half level once
// and is silent after that; Opus is concealed by its decoder (opusRx).
func halve(last packet, run int) packet {
	if last.wide {
		return packet{wide: true}
	}
	var p packet
	if run == 1 {
		for i, s := range last.pcm {
			p.pcm[i] = s / 2
		}
	}
	return p
}

// opusSamples is the length of an Opus packet in samples at 48 kHz (RFC 6716
// section 3), or 0 when it is not a valid one.
func opusSamples(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	var frame int
	switch c := int(b[0] >> 3); {
	case c < 12: // SILK
		frame = []int{480, 960, 1920, 2880}[c&3]
	case c < 16: // hybrid
		frame = 480 << (c & 1)
	default: // CELT
		frame = 120 << (c & 3)
	}
	n := 1
	switch b[0] & 3 {
	case 1, 2:
		n = 2
	case 3:
		if len(b) < 2 {
			return 0
		}
		n = int(b[1] & 0x3f)
	}
	if n*frame > opusMaxSamples {
		return 0
	}
	return n * frame
}

// opusTx encodes what we send. Owned by the call's loop.
type opusTx struct {
	enc *opus.Encoder
	pcm []float32
	buf []byte
}

func newOpusTx() (*opusTx, error) {
	enc, err := opus.NewEncoder(opus.WithBitrate(opusBitrate))
	if err != nil {
		return nil, fmt.Errorf("iax2: opus encoder: %w", err)
	}
	return &opusTx{enc: enc, pcm: make([]float32, audio.WideSamples), buf: make([]byte, opusMaxPacket)}, nil
}

// encode returns the packet of w in a slice of its own (a full frame keeps it
// until it is acknowledged).
func (o *opusTx) encode(w *audio.Wide) ([]byte, error) {
	for i, s := range w {
		o.pcm[i] = float32(s) / 32768
	}
	n, err := o.enc.EncodeFloat32(o.pcm, o.buf)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return nil, errors.New("iax2: empty opus packet")
	}
	return append([]byte(nil), o.buf[:n]...), nil
}

// opusRx decodes what we play. Owned by the call's loop.
type opusRx struct {
	dec  opus.Decoder
	pcm  [opusMaxSamples]int16
	n    int // samples of the last packet in pcm, 0 when it did not decode
	loss int // lost frames in a row
	any  bool
}

func newOpusRx() (*opusRx, error) {
	dec, err := opus.NewDecoderWithOutput(audio.WideRate, 1)
	if err != nil {
		return nil, fmt.Errorf("iax2: opus decoder: %w", err)
	}
	return &opusRx{dec: dec}, nil
}

// play returns the 20 ms p stands for, concealed when its packet is missing or
// bad (ok false).
func (o *opusRx) play(p packet) (w audio.Wide, ok bool) {
	if p.opus != nil {
		o.n = 0
		if n, err := o.dec.DecodeToInt16(p.opus, o.pcm[:]); err == nil && n > 0 {
			o.n, o.any = n, true
		}
	}
	if from := p.part * audio.WideSamples; (p.opus != nil || p.part > 0) && from+audio.WideSamples <= o.n {
		copy(w[:], o.pcm[from:])
		o.loss = 0
		return w, true
	}
	if o.loss++; o.any && o.loss <= opusMaxLoss {
		if err := o.dec.DecodePLC(w[:]); err != nil {
			w = audio.Wide{}
		}
	}
	return w, false
}
