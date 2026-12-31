// Package softchip is an AMBE-3000 chip in software: a byte stream that takes
// the chip's packets and answers them, with the coding of voice left to a
// Vocoder, and D-Star's to package ambe2400. Clients see no difference to a
// stick, but for the rates: it works only at the two that DMR and its
// relatives use, and at D-Star's.
package softchip

import (
	"encoding/binary"
	"io"
	"math"
	"sync"

	"github.com/w1jar/nodespot/internal/ambeserver/ambe2"
	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
	"github.com/w1jar/nodespot/internal/dv/ambe2400"
)

// Samples is the length of a voice frame: 20 ms.
const Samples = 160

// PCM is a frame of voice samples.
type PCM [Samples]int16

// Vocoder codes the voice of DMR and its relatives.
type Vocoder interface {
	Encode(*PCM) (ambe2.Frame, error)
	Decode(ambe2.Frame) (*PCM, error)
	Close() error

	// Over is closed when the vocoder has ended by itself. Err then says why.
	Over() <-chan struct{}
	Err() error
}

// What the chip calls itself.
const (
	Product = "AMBE3000 software"
	Version = "md380-emu"
)

// How the coded voice looks at a rate.
type format int

const (
	fec   format = iota // 72 bits, with error correction
	noFEC               // 49 bits
	dstar               // D-Star's 72 bits, with its error correction
)

func (f format) bits() int {
	if f == noFEC {
		return 49
	}
	return 72
}

// dstarGain brings D-Star's decoder to the level that a chip plays at.
var dstarGain = math.Pow(10, ambe2400.HeadroomDb/20)

// Chip implements io.ReadWriteCloser.
type Chip struct {
	vocoder Vocoder
	split   dv3k.Splitter
	in      chan []byte
	done    chan struct{}
	close   func() error

	r *io.PipeReader
	w *io.PipeWriter

	// The state that a reset sets.
	format          format
	muted           bool // the rate asked for was refused
	parity          bool
	inGain, outGain float64
	enc             *ambe2400.Encoder // these two for dstar only
	dec             *ambe2400.Decoder
}

// New is a chip that has just been powered on.
func New(v Vocoder) *Chip {
	c := &Chip{vocoder: v, in: make(chan []byte, 64), done: make(chan struct{})}
	c.r, c.w = io.Pipe()
	c.close = sync.OnceValue(func() error {
		close(c.done)
		c.r.Close()
		return v.Close()
	})
	c.reset()
	go c.work()
	return c
}

func (c *Chip) reset() {
	c.setFormat(fec)
	c.parity, c.inGain, c.outGain = true, 1, 1
}

// setFormat makes the chip work at another rate. D-Star's voice starts afresh
// then, but not when a client only says the same rate again.
func (c *Chip) setFormat(f format) {
	c.muted = false
	if c.format == f {
		return
	}
	c.format = f
	c.forget(true, true)
}

// forget makes D-Star's coder, decoder or both start afresh.
func (c *Chip) forget(coder, decoder bool) {
	if c.format != dstar {
		c.enc, c.dec = nil, nil
		return
	}
	if coder {
		c.enc = ambe2400.NewEncoder()
	}
	if decoder {
		c.dec = ambe2400.NewDecoder()
	}
}

// Write takes packets. Like the chip, it loses them when they come faster
// than it can work.
func (c *Chip) Write(b []byte) (int, error) {
	for _, p := range c.split.Feed(b) {
		select {
		case <-c.done:
			return 0, io.ErrClosedPipe
		case c.in <- p:
		default:
		}
	}
	return len(b), nil
}

// Read gives the answers. It fails when the vocoder has failed.
func (c *Chip) Read(b []byte) (int, error) { return c.r.Read(b) }

func (c *Chip) Close() error { return c.close() }

func (c *Chip) work() {
	for {
		select {
		case <-c.done:
			return
		case <-c.vocoder.Over():
			c.w.CloseWithError(c.vocoder.Err())
			return
		case p := <-c.in:
			typ, body, err := c.answer(p)
			if err != nil {
				c.w.CloseWithError(err)
				return
			}
			if len(body) == 0 {
				continue
			}
			out := dv3k.New(typ, body...)
			if c.parity {
				out = dv3k.NewParity(typ, body...)
			}
			if _, err := c.w.Write(out); err != nil {
				return
			}
		}
	}
}

// answer does what p asks. An empty body is no answer.
func (c *Chip) answer(p []byte) (typ byte, body []byte, err error) {
	fields, ok := dv3k.Parse(p)
	if !ok {
		return 0, nil, nil // damaged
	}
	switch p[3] {
	case dv3k.Speech:
		if c.muted {
			return 0, nil, nil
		}
		pcm := &PCM{}
		for _, f := range fields {
			if f.ID == dv3k.FieldSpeechData {
				pcm = samples(f.Data)
			}
		}
		c.amplify(pcm, c.inGain)
		if c.format == dstar {
			f := c.enc.Encode((*[Samples]int16)(pcm))
			return dv3k.Channel, append([]byte{dv3k.FieldChannelData, byte(dstar.bits())}, f[:]...), nil
		}
		frame, err := c.vocoder.Encode(pcm)
		if err != nil {
			return 0, nil, err
		}
		return dv3k.Channel, c.channelData(frame), nil
	case dv3k.Channel:
		if c.muted {
			return 0, nil, nil
		}
		var data []byte
		n := Samples
		for _, f := range fields {
			switch f.ID {
			case dv3k.FieldChannelData, dv3k.FieldSoftBits:
				data = c.hardBits(f)
			case dv3k.FieldSamples:
				n = int(f.Data[0])
			}
		}
		if c.format == dstar {
			frame := ambe2400.Silence
			if data != nil {
				frame = [ambe2400.FrameBytes]byte(data)
			}
			pcm := PCM(c.dec.Decode(&frame))
			c.amplify(&pcm, dstarGain*c.outGain)
			return dv3k.Speech, speechData(&pcm, n), nil
		}
		pcm, err := c.vocoder.Decode(c.frame(data))
		if err != nil {
			return 0, nil, err
		}
		c.amplify(pcm, c.outGain)
		return dv3k.Speech, speechData(pcm, n), nil
	default:
		for _, f := range fields {
			if f.ID == dv3k.FieldReset || f.ID == dv3k.FieldSoftReset {
				c.reset()
				return dv3k.Control, []byte{dv3k.FieldReady}, nil
			}
			body = append(body, c.control(f)...)
		}
		return dv3k.Control, body, nil
	}
}

// control is the answer to one field of a control packet.
func (c *Chip) control(f dv3k.Field) []byte {
	status := byte(dv3k.Accepted)
	switch f.ID {
	case dv3k.FieldRateT:
		switch f.Data[0] {
		case dv3k.RateTFEC:
			c.setFormat(fec)
		case dv3k.RateTNoFEC:
			c.setFormat(noFEC)
		default:
			c.muted, status = true, dv3k.Refused
		}
	case dv3k.FieldRateP:
		switch dv3k.RateP(f.Data) {
		case dv3k.RateFEC:
			c.setFormat(fec)
		case dv3k.RateNoFEC:
			c.setFormat(noFEC)
		case dv3k.RateDStar:
			c.setFormat(dstar)
		default:
			c.muted, status = true, dv3k.Refused
		}
	case dv3k.FieldInit:
		// The other vocoder has no such command: it goes on as it was.
		c.forget(f.Data[0]&1 != 0, f.Data[0]&2 != 0)
	case dv3k.FieldParityMode:
		c.parity = f.Data[0] != 0
	case dv3k.FieldGain:
		c.inGain, c.outGain = factor(f.Data[0]), factor(f.Data[1])
	case dv3k.FieldProductID:
		return append([]byte{f.ID}, Product+"\x00"...)
	case dv3k.FieldVersion:
		return append([]byte{f.ID}, Version+"\x00"...)
	case dv3k.FieldGetCfg, dv3k.FieldReadCfg:
		return []byte{f.ID, 0, 0, 0}
	case dv3k.FieldHalt:
		return nil
	case dv3k.FieldCompand, dv3k.FieldChannelFmt, dv3k.FieldSpeechFmt:
		// Other forms of the data: only the usual one is there.
		for _, b := range f.Data {
			if b != 0 {
				status = dv3k.Refused
			}
		}
	case dv3k.FieldChannel0, dv3k.FieldECMode, dv3k.FieldDCMode, dv3k.FieldLowPower,
		dv3k.FieldDiscard, dv3k.FieldDelayNUS, dv3k.FieldDelayNNS:
		// Nothing here depends on them, or they only fine-tune the chip.
	default:
		status = dv3k.Refused
	}
	return []byte{f.ID, status}
}

// channelData is the field with a coded frame, not D-Star's.
func (c *Chip) channelData(f ambe2.Frame) []byte {
	out := []byte{dv3k.FieldChannelData, byte(c.format.bits())}
	if c.format == noFEC {
		b := ambe2.Shuffle(f)
		return append(out, b[:]...)
	}
	b := ambe2.Protect(f)
	return append(out, b[:]...)
}

// hardBits is the coded frame in a field as the rate has it, 7 or 9 bytes; nil
// if it is another rate's.
func (c *Chip) hardBits(f dv3k.Field) []byte {
	n := int(f.Data[0])
	if n != c.format.bits() {
		return nil
	}
	b := f.Data[1:]
	if f.ID == dv3k.FieldSoftBits {
		// Two bits in a byte, each with how sure the receiver was of it. The
		// top bit of the four is the bit itself.
		hard := make([]byte, 9)
		for i := range n {
			hard[i/8] |= b[i/2] >> (7 - 4*(i%2)) & 1 << (7 - i%8)
		}
		b = hard
	}
	return b[:(n+7)/8]
}

// frame reads what hardBits gives, not D-Star's; silence if it cannot be read.
func (c *Chip) frame(b []byte) ambe2.Frame {
	if b == nil {
		return ambe2.Silence
	}
	if c.format == noFEC {
		return ambe2.Unshuffle([7]byte(b))
	}
	out, ok := ambe2.Recover([9]byte(b))
	if !ok {
		return ambe2.Silence
	}
	return out
}

// samples reads the speech data field: 156 to 164 samples, made 160.
func samples(data []byte) *PCM {
	var pcm PCM
	b := data[1:]
	for i := range pcm {
		if len(b) >= 2 {
			pcm[i] = int16(binary.BigEndian.Uint16(b))
			b = b[2:]
		} else if i > 0 {
			pcm[i] = pcm[i-1]
		}
	}
	return &pcm
}

// speechData is the field with n samples.
func speechData(pcm *PCM, n int) []byte {
	if n < 156 || n > 164 {
		n = Samples
	}
	out := make([]byte, 0, 2+2*n)
	out = append(out, dv3k.FieldSpeechData, byte(n))
	for i := range n {
		out = binary.BigEndian.AppendUint16(out, uint16(pcm[min(i, Samples-1)]))
	}
	return out
}

// factor is a gain in dB, from -90 to 90, as a factor.
func factor(db byte) float64 {
	return math.Pow(10, float64(max(-90, min(90, int8(db))))/20)
}

func (c *Chip) amplify(pcm *PCM, by float64) {
	if by == 1 {
		return
	}
	for i, v := range pcm {
		pcm[i] = int16(max(math.MinInt16, min(math.MaxInt16, math.Round(float64(v)*by))))
	}
}
