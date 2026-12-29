package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
)

const (
	// partialWait is how long the rest of a packet from the chip may take.
	partialWait = 250 * time.Millisecond

	resetWait   = 1500 * time.Millisecond
	controlWait = 500 * time.Millisecond
	writeWait   = time.Second

	// syncZeros is longer than any packet: it ends one that the chip is
	// still waiting to see the end of. The chip skips zeros between packets.
	syncZeros = dv3k.MaxFields + 8
)

// chip is the open port with a reader on it.
type chip struct {
	port    io.ReadWriteCloser
	packets chan []byte
	failed  chan error // gets the reader's error
	soft    bool       // resets are packetMode
}

// packetMode resets an AMBE-3000 as an AMBE server needs it, whatever its
// pins say: speech and coded voice in packets on the UART, not a codec for
// the speech, and no DTX. Some boards start in codec mode. These are the first
// four bits of the configuration; the rest stays with the pins.
var packetMode = []byte{dv3k.FieldSoftReset, 0x05, 0, 0, 0x0F, 0, 0}

// softResets is the packets of a client with packetMode in place of its plain
// resets, which would leave the mode to the pins again. The chip's answer is
// the same.
func softResets(data []byte) []byte {
	var out []byte
	for _, p := range dv3k.Split(data) {
		id, _, _ := dv3k.ControlField(p)
		fields, ok := dv3k.Parse(p)
		if id != dv3k.FieldReset || p[3] != dv3k.Control || !ok {
			out = append(out, p...)
			continue
		}
		rest := join(fields[1:])
		body := append(slices.Clone(packetMode), rest...)
		if len(p) > 4+1+len(rest) { // it has a parity field
			out = append(out, dv3k.NewParity(dv3k.Control, body...)...)
		} else {
			out = append(out, dv3k.New(dv3k.Control, body...)...)
		}
	}
	return out
}

func (c *chip) write(p []byte) error {
	if d, ok := c.port.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = d.SetWriteDeadline(time.Now().Add(writeWait))
	}
	if _, err := c.port.Write(p); err != nil {
		return fmt.Errorf("write to the chip: %w", err)
	}
	return nil
}

// read cuts what the chip sends into packets until the port fails or done is
// closed.
func (c *chip) read(done <-chan struct{}) {
	var split dv3k.Splitter
	var lastRead time.Time
	buf := make([]byte, 1024)
	for {
		n, err := c.port.Read(buf)
		if err != nil {
			c.failed <- fmt.Errorf("read from the chip: %w", err)
			return
		}
		var ps [][]byte
		// Lost bytes leave a packet that never ends. Without this it would
		// take the packets after it for its own.
		for split.Partial() && time.Since(lastRead) > partialWait {
			ps = append(ps, split.Discard()...)
		}
		lastRead = time.Now()
		ps = append(ps, split.Feed(buf[:n])...)
		for _, p := range ps {
			select {
			case c.packets <- p:
			case <-done:
				return
			}
		}
	}
}

// setup resets the chip and turns its parity fields off. That is how clients
// written for an AMBEserver expect to find it.
func (c *chip) setup(ctx context.Context) error {
	reset := []byte{dv3k.FieldReset}
	if c.soft {
		reset = packetMode
	}
	if _, err := c.ask(ctx, dv3k.New(dv3k.Control, reset...), resetWait, dv3k.FieldReady); err != nil {
		return fmt.Errorf("reset the chip: %w", err)
	}
	// After a reset the chip wants parity until it is told otherwise.
	if _, err := c.ask(ctx, dv3k.NewParity(dv3k.Control, dv3k.FieldParityMode, 0), controlWait, dv3k.FieldParityMode); err != nil {
		return fmt.Errorf("turn the chip's parity off: %w", err)
	}
	return nil
}

// setPacketMode sets the chip up again, in packet mode. A chip that does not
// take that gets the plain reset, as before; why says so then.
func (c *chip) setPacketMode(ctx context.Context) (why, err error) {
	c.soft = true
	if why = c.setup(ctx); why == nil || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.soft = false
	// It may still wait for the end of the packet.
	if err := c.write(make([]byte, syncZeros)); err != nil {
		return why, err
	}
	return why, c.setup(ctx)
}

// about asks the chip about itself, by the IDs of the fields for that.
func (c *chip) about(ctx context.Context, info map[byte][]byte, ids ...byte) {
	for _, id := range ids {
		if b, err := c.ask(ctx, dv3k.New(dv3k.Control, id), controlWait, id); err == nil {
			info[id] = b
		}
	}
}

// identity is the chip's name and version, for people.
func identity(info map[byte][]byte) string {
	var out []string
	for _, id := range []byte{dv3k.FieldProductID, dv3k.FieldVersion} {
		b, ok := info[id]
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(string(b), "\x00")
		name = strings.Map(func(r rune) rune {
			if r > '~' || r < ' ' {
				return '?'
			}
			return r
		}, name)
		out = append(out, strings.TrimSpace(name))
	}
	if len(out) == 0 {
		return "it does not say what it is"
	}
	return strings.Join(out, " ")
}

// channels sets up the channels of a chip that has several. It fails if one
// does not answer.
func (c *chip) channels(ctx context.Context) error {
	for n := range Channels {
		// The answer may or may not start with the channel.
		if _, err := c.ask(ctx, forChannel(n, dv3k.Control, restore), controlWait, dv3k.FieldChannel0+byte(n), restore[0]); err != nil {
			return fmt.Errorf("channel %d: %w", n+1, err)
		}
	}
	return nil
}

// ask sends a control packet and waits for the control packet that starts
// with one of the fields want. Anything else that comes meanwhile is dropped.
func (c *chip) ask(ctx context.Context, req []byte, wait time.Duration, want ...byte) ([]byte, error) {
	if err := c.write(req); err != nil {
		return nil, err
	}
	timeout := time.After(wait)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-c.failed:
			return nil, err
		case p := <-c.packets:
			if id, data, ok := dv3k.ControlField(p); ok && slices.Contains(want, id) {
				return data, nil
			}
		case <-timeout:
			return nil, errors.New("no answer")
		}
	}
}
