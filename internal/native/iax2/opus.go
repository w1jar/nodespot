package iax2

import (
	"errors"
	"fmt"
	"math"
	"time"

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
	// opusMaxLoss is how many lost samples in a row are concealed (100 ms);
	// then silence.
	opusMaxLoss = 5 * audio.WideSamples

	// Opus is placed and concealed in pieces of 10 ms.
	pieceMS      = frameMS / 2
	pieceSamples = audio.WideSamples / 2
)

// packet is one 20 ms entry of the jitter buffer.
type packet struct {
	pcm  Frame        // ulaw, decoded
	opus [2]opusPiece // its two halves, when it came as Opus
	wide bool         // it came as Opus
}

// opusPiece is 10 ms of an Opus packet: where in the decoded packet they are.
// Every piece has the bytes of the whole packet, so it does not matter which
// of them comes too late. No data: the piece is missing.
type opusPiece struct {
	data []byte
	from int // in samples
}

// putOpus puts an Opus packet of the given length (a multiple of 10 ms) in jb
// and returns how many entries it began. Timestamps are rounded to the 10 ms
// grid of what is playing, as some senders are a millisecond or two off.
func putOpus(jb *JitterBuffer[packet], ts int64, data []byte, samples int, now time.Time) int {
	jb.measure(ts, now)
	base := ts
	if jb.playing {
		base = jb.next
	} else if len(jb.buf) > 0 {
		base = jb.minTS()
	}
	n := 0
	at := int64(math.Round(float64(ts-base) / pieceMS))
	for from := 0; from < samples; {
		half := at & 1
		key := base + (at-half)*pieceMS
		p, exists := jb.buf[key]
		if !exists {
			p.wide = true
			n++
		}
		for ; half < 2 && from < samples; half++ {
			if p.wide && p.opus[half].data == nil {
				p.opus[half] = opusPiece{data, from}
			}
			from += pieceSamples
			at++
		}
		if exists {
			jb.buf[key] = p
		} else {
			jb.put(key, p, now)
		}
	}
	return n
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
	up  *audio.Up // for audio that came at 8 kHz
	pcm []float32
	buf []byte
}

func newOpusTx() (*opusTx, error) {
	enc, err := opus.NewEncoder(opus.WithBitrate(opusBitrate))
	if err != nil {
		return nil, fmt.Errorf("iax2: opus encoder: %w", err)
	}
	return &opusTx{enc: enc, up: audio.NewUp(), pcm: make([]float32, audio.WideSamples), buf: make([]byte, opusMaxPacket)}, nil
}

// encode returns the packet of snd in a slice of its own (a full frame keeps it
// until it is acknowledged).
func (o *opusTx) encode(snd audio.Sound) ([]byte, error) {
	for i, s := range o.up.Wide(snd) {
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
	down *audio.Down // what was decoded to 8 kHz
	last []byte      // the packet decoded last
	pcm  [opusMaxSamples]int16
	n    int // samples of last in pcm, 0 when it did not decode
	loss int // lost samples in a row
	any  bool
}

func newOpusRx() (*opusRx, error) {
	dec, err := opus.NewDecoderWithOutput(audio.WideRate, 1)
	if err != nil {
		return nil, fmt.Errorf("iax2: opus decoder: %w", err)
	}
	return &opusRx{dec: dec, down: audio.NewDown()}, nil
}

// play returns the 20 ms p stands for, concealed where its packet is missing
// or bad (ok false).
func (o *opusRx) play(p packet) (w audio.Wide, ok bool) {
	ok = true
	for i, piece := range p.opus {
		if !o.piece(piece, w[i*pieceSamples:(i+1)*pieceSamples]) {
			ok = false
		}
	}
	return w, ok
}

// piece fills out with 10 ms. A packet is decoded once, at the first of its
// pieces that is played. The decoder conceals in steps of 10 ms because it
// fades a little at each: a long gap dies away.
func (o *opusRx) piece(p opusPiece, out []int16) bool {
	if len(p.data) > 0 && (len(o.last) != len(p.data) || &o.last[0] != &p.data[0]) {
		o.last, o.n = p.data, 0
		if n, err := o.dec.DecodeToInt16(p.data, o.pcm[:]); err == nil && n > 0 {
			o.n, o.any = n, true
		}
	}
	if len(p.data) > 0 && p.from+len(out) <= o.n {
		copy(out, o.pcm[p.from:])
		o.loss = 0
		return true
	}
	if o.loss += len(out); o.any && o.loss <= opusMaxLoss {
		if err := o.dec.DecodePLC(out); err != nil {
			clear(out)
		}
	}
	return false
}
