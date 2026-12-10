package node

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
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

	// AudioHeaderLen is the size of the header of a message.
	AudioHeaderLen = 4
	// AudioFrameLen is the payload of an AudioRX message.
	AudioFrameLen = audio.FrameSamples * 2
	// maxAudioPayload bounds what a reader accepts.
	maxAudioPayload = 1024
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
	b = append(b, AudioRX, slot, 0, 0)
	binary.LittleEndian.PutUint16(b[len(b)-2:], AudioFrameLen)
	for _, s := range f {
		b = binary.LittleEndian.AppendUint16(b, uint16(s))
	}
	return b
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

// DecodeAudioFrame reads the samples of an AudioRX payload.
func DecodeAudioFrame(p []byte) (audio.Frame, error) {
	var f audio.Frame
	if len(p) != AudioFrameLen {
		return f, fmt.Errorf("audio frame of %d bytes", len(p))
	}
	for i := range f {
		f[i] = int16(binary.LittleEndian.Uint16(p[2*i:]))
	}
	return f, nil
}

// ServeAudio accepts audio connections on ln until ctx ends. Each connection
// is a listener: it receives AudioRX messages until it closes. More than
// MaxListeners at once are refused.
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
	// The peer sends nothing: a read that ends means it went away.
	gone := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, c); close(gone) }()
	buf := make([]byte, 0, AudioHeaderLen+AudioFrameLen)
	for {
		select {
		case <-ctx.Done():
			return
		case <-gone:
			return
		case <-l.Done:
			return
		case lf := <-l.C:
			buf = AppendAudioFrame(buf[:0], lf.Slot, &lf.PCM)
			_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}
}

// AudioStream is a connection to the node's audio socket.
type AudioStream struct {
	c   net.Conn
	buf []byte
}

// Next returns the next frame the node hears and its slot.
func (a *AudioStream) Next() (slot byte, payload []byte, err error) {
	for {
		var typ byte
		typ, slot, a.buf, err = ReadAudioMessage(a.c, a.buf)
		if err != nil {
			return 0, nil, err
		}
		if typ == AudioRX && len(a.buf) == AudioFrameLen {
			return slot, a.buf, nil
		}
	}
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
