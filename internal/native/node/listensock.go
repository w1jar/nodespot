package node

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// The audio socket carries binary messages between the node and the web
// server (the control socket stays line-delimited JSON): a type byte, a slot
// byte, the payload length (uint16, little-endian) and the payload.
const (
	// DefaultAudioSocket is the audio socket, next to the control socket.
	DefaultAudioSocket = "/run/nodespot-node/audio.sock"

	// AudioRX is a 20 ms frame of what the node hears: 160 little-endian
	// int16 samples at 8 kHz. Slot is 0 (single-slot radio) or 1 or 2.
	AudioRX byte = 0x01
	// AudioTX is 20 ms of the browser's push-to-talk audio for its
	// transmission on slot (web server to node), in the same format; it also
	// keeps the transmission alive (webDeadMan).
	AudioTX byte = 0x02
	// AudioKey asks to transmit from the tile of slot (web server to node;
	// no payload, or one byte of flags: KeyNoLevel). The node answers with an
	// AudioState.
	AudioKey byte = 0x03
	// AudioUnkey ends the transmission (web server to node; no payload).
	AudioUnkey byte = 0x04
	// AudioState is a WebState as JSON (node to web server): the
	// transmission's state, after a key or unkey, about once a second while
	// transmitting, and when the node ends it.
	AudioState byte = 0x05
	// AudioWide says this connection takes AudioRXWide (web server to node; no
	// payload). Without it all audio comes as AudioRX.
	AudioWide byte = 0x06
	// AudioRXWide is AudioRX at 48 kHz: 960 samples. It is sent instead of
	// AudioRX for audio that came that way (docs/OPUS.md).
	AudioRXWide byte = 0x07
	// AudioTXWide is AudioTX at 48 kHz, for a transmission whose AudioState
	// says rate 48000.
	AudioTXWide byte = 0x08

	// KeyNoLevel is the flag of an AudioKey for audio whose level the operator
	// set by hand: the node's AGC leaves this transmission alone. Unknown
	// flags are ignored.
	KeyNoLevel byte = 0x01

	// AudioHeaderLen is the size of the header of a message.
	AudioHeaderLen = 4
	// AudioFrameLen is the payload of an AudioRX or AudioTX message.
	AudioFrameLen = audio.FrameSamples * 2
	// AudioWideLen is the payload of an AudioRXWide or AudioTXWide message.
	AudioWideLen = audio.WideSamples * 2
	// maxAudioPayload bounds what a reader accepts.
	maxAudioPayload = 2048
)

// AudioSocketFor is the audio socket that goes with the control socket at
// control: in the same directory.
func AudioSocketFor(control string) string {
	if control == "" {
		return DefaultAudioSocket
	}
	return filepath.Join(filepath.Dir(control), "audio.sock")
}

// AppendAudioFrame appends the AudioRX message of f to b.
func AppendAudioFrame(b []byte, slot uint8, f *audio.Frame) []byte {
	return appendSamples(b, AudioRX, slot, f[:])
}

// AppendAudioWide appends the AudioRXWide message of w to b.
func AppendAudioWide(b []byte, slot uint8, w *audio.Wide) []byte {
	return appendSamples(b, AudioRXWide, slot, w[:])
}

func appendSamples(b []byte, typ, slot byte, x []int16) []byte {
	b = append(b, typ, slot, 0, 0)
	binary.LittleEndian.PutUint16(b[len(b)-2:], uint16(2*len(x)))
	for _, s := range x {
		b = binary.LittleEndian.AppendUint16(b, uint16(s))
	}
	return b
}

// AppendAudioMessage appends a message of type typ with payload p to b.
func AppendAudioMessage(b []byte, typ, slot byte, p []byte) []byte {
	b = append(b, typ, slot, 0, 0)
	binary.LittleEndian.PutUint16(b[len(b)-2:], uint16(len(p)))
	return append(b, p...)
}

// ReadAudioMessage reads one message. It returns the type, the slot and the
// payload (valid until the next call with the same buf; buf may be nil).
func ReadAudioMessage(r io.Reader, buf []byte) (typ, slot byte, payload []byte, err error) {
	var h [AudioHeaderLen]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return
	}
	n := int(binary.LittleEndian.Uint16(h[2:]))
	if n > maxAudioPayload {
		return 0, 0, nil, fmt.Errorf("audio message of %d bytes", n)
	}
	if cap(buf) < n {
		buf = make([]byte, n)
	}
	payload = buf[:n]
	if _, err = io.ReadFull(r, payload); err != nil {
		return
	}
	return h[0], h[1], payload, nil
}

// DecodeAudioFrame reads the samples of an AudioRX or AudioTX payload.
func DecodeAudioFrame(p []byte) (audio.Frame, error) {
	var f audio.Frame
	return f, decodeSamples(f[:], p)
}

// DecodeAudioWide reads the samples of an AudioRXWide or AudioTXWide payload.
func DecodeAudioWide(p []byte) (*audio.Wide, error) {
	w := new(audio.Wide)
	return w, decodeSamples(w[:], p)
}

func decodeSamples(x []int16, p []byte) error {
	if len(p) != 2*len(x) {
		return fmt.Errorf("audio frame of %d bytes", len(p))
	}
	for i := range x {
		x[i] = int16(binary.LittleEndian.Uint16(p[2*i:]))
	}
	return nil
}

// ServeAudio accepts audio connections on ln until ctx ends. Each connection
// is a listener: it receives AudioRX messages until it closes. It may also
// transmit from the browser (AudioKey, AudioTX, AudioUnkey; AudioState
// answers): its transmission ends when it closes. More than MaxListeners at
// once are refused.
func (s *Server) ServeAudio(ctx context.Context, ln net.Listener) error {
	go func() { <-ctx.Done(); ln.Close() }()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return fmt.Errorf("audio socket: %w", err)
		}
		uid, err := peerUID(c)
		if err != nil || !s.allow(uid) {
			s.log.Warn("audio: refused a connection", "uid", uid, "err", err)
			c.Close()
			continue
		}
		l, ok := s.e.Listen().Add()
		if !ok {
			s.log.Warn("audio: too many listeners")
			c.Close()
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.audioConn(ctx, c, l) }()
	}
}

func (s *Server) audioConn(ctx context.Context, c net.Conn, l *Listener) {
	defer c.Close()
	defer l.Close()
	o := NewWebOwner()
	// However the connection ends, its transmission ends with it.
	defer s.e.WebRelease(o)
	// The reader: the peer's push-to-talk. A read that ends means it went away.
	gone := make(chan struct{})
	var wide atomic.Bool // the peer takes AudioRXWide
	go func() {
		defer close(gone)
		defer s.e.WebRelease(o) // at once, not when the writer notices
		var buf []byte
		for {
			typ, slot, p, err := ReadAudioMessage(c, buf)
			if err != nil {
				return
			}
			buf = p[:0]
			switch typ {
			case AudioKey:
				if len(p) > 0 && p[0]&KeyNoLevel != 0 {
					s.e.WebKeyNoLevel(o, int(slot))
				} else {
					s.e.WebKey(o, int(slot))
				}
			case AudioUnkey:
				s.e.WebUnkey(o)
			case AudioTX:
				if f, err := DecodeAudioFrame(p); err == nil {
					s.e.WebFrame(o, int(slot), f)
				}
			case AudioTXWide:
				if w, err := DecodeAudioWide(p); err == nil {
					s.e.WebFrameWide(o, int(slot), w)
				}
			case AudioWide:
				wide.Store(true)
			}
		}
	}()
	buf := make([]byte, 0, AudioHeaderLen+AudioFrameLen)
	write := func() bool {
		_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		_, err := c.Write(buf)
		return err == nil
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-gone:
			return
		case <-l.Done:
			return
		case st := <-o.C:
			j, err := json.Marshal(st)
			if err != nil {
				continue
			}
			buf = AppendAudioMessage(buf[:0], AudioState, byte(st.Slot), j)
			if !write() {
				return
			}
		case lf := <-l.C:
			if lf.Wide != nil && wide.Load() {
				buf = AppendAudioWide(buf[:0], lf.Slot, lf.Wide)
			} else {
				buf = AppendAudioFrame(buf[:0], lf.Slot, &lf.PCM)
			}
			if !write() {
				return
			}
		}
	}
}

// AudioStream is a connection to the node's audio socket.
type AudioStream struct {
	c   net.Conn
	buf []byte
	wmu sync.Mutex // serializes Send
	wb  []byte
}

// Next returns the next message from the node: an AudioRX frame (what the node
// hears; AudioRXWide too once AudioWide was sent) or an AudioState (JSON); other messages are skipped. The payload is
// valid until the next call.
func (a *AudioStream) Next() (typ, slot byte, payload []byte, err error) {
	for {
		typ, slot, a.buf, err = ReadAudioMessage(a.c, a.buf)
		if err != nil {
			return 0, 0, nil, err
		}
		switch {
		case typ == AudioRX && len(a.buf) == AudioFrameLen, typ == AudioRXWide && len(a.buf) == AudioWideLen, typ == AudioState:
			return typ, slot, a.buf, nil
		}
	}
}

// Send sends a message to the node: AudioKey (no payload or the flags),
// AudioUnkey or AudioWide (no payload), AudioTX (an AudioFrameLen payload) or
// AudioTXWide (AudioWideLen). It may be called while Next waits.
func (a *AudioStream) Send(typ, slot byte, payload []byte) error {
	if len(payload) > maxAudioPayload {
		return fmt.Errorf("audio message of %d bytes", len(payload))
	}
	a.wmu.Lock()
	defer a.wmu.Unlock()
	a.wb = AppendAudioMessage(a.wb[:0], typ, slot, payload)
	_ = a.c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err := a.c.Write(a.wb)
	return err
}

// Close ends the stream.
func (a *AudioStream) Close() error { return a.c.Close() }

// OpenAudio connects to the node's audio socket. The node refuses a
// connection beyond its limit by closing it, which Next reports as an error.
func (c *Client) OpenAudio(ctx context.Context) (*AudioStream, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", AudioSocketFor(c.path))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return &AudioStream{c: conn}, nil
}
