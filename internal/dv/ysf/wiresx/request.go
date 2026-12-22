// SPDX-License-Identifier: GPL-3.0-or-later

// Package wiresx is the Wires-X control protocol between a YSF radio and its
// node: the commands a radio sends as Data FR transmissions ("Find node",
// connect to a room, disconnect, list and search the rooms) and the node's
// answers, as YSF frames.
//
// The message layouts follow YSFGateway's WiresX.cpp (G4KLX YSFClients, GPL
// version 2 or later). They were checked against the radio side of the
// Open25-DM32 firmware too.
//
// A message is one or more blocks of Data FR frames between a header and a
// terminator. In every block FN 0 carries callsigns only, FN 1 carries 20
// bytes in its second half, and FN 2 to 7 carry 40 bytes each. A message
// ends with 0x03 and an 8-bit sum of everything up to and including it.
package wiresx

import (
	"strings"

	air "github.com/w1jar/nodespot/internal/dv/ysf"
)

// Kind is what a radio asks for.
type Kind int

const (
	// Find is "Find node" (DX): what the node is and what it is linked to.
	Find Kind = iota + 1
	Connect
	Disconnect
	// List asks for a page of all rooms, Search for a page of those that
	// match a text, Category for the rooms with the given numbers.
	List
	Search
	Category
)

func (k Kind) String() string {
	switch k {
	case Find:
		return "find node"
	case Connect:
		return "connect"
	case Disconnect:
		return "disconnect"
	case List:
		return "list"
	case Search:
		return "search"
	case Category:
		return "category"
	}
	return "unknown"
}

// Request is a radio's command.
type Request struct {
	Kind   Kind
	Source string // the radio's callsign as sent, "" when it was not read
	DGID   uint8  // the DG-ID it was sent with; the answer carries the same
	Room   string // Connect: the 5-digit room number
	Start  int    // List and Search: the first entry wanted, from 0
	Text   string // Search: the text
	IDs    []string
}

const (
	etx = 0x03
	// firstLen is what the first block's FN 1 carries, frameLen what every
	// frame after FN 1 does.
	firstLen = 20
	frameLen = 40
	// maxIDs is how many rooms a page of a list has.
	maxIDs = 20
)

// Collector puts a radio's command together from the frames of one
// transmission.
type Collector struct {
	src  string
	next uint8 // the frame number expected now, 0 before FN 0 or 1
	ft   uint8
	buf  []byte
}

// Reset forgets the transmission.
func (c *Collector) Reset() { *c = Collector{} }

// Source is the callsign the transmission carried so far, "" when none was
// read.
func (c *Collector) Source() string { return c.src }

// Frame takes a frame with a good FICH: a header, or a Data FR
// communications frame. ok is true when it completes a command. A command
// with a frame missing or damaged is dropped.
func (c *Collector) Frame(f air.FICH, frame []byte) (req Request, ok bool) {
	if len(frame) != air.FrameLen || f.DT != air.DTDataFRMode {
		return req, false
	}
	switch f.FI {
	case air.FIHeader:
		c.next, c.buf = 0, nil
		c.source(frame)
		return req, false
	case air.FICommunications:
	default:
		return req, false
	}
	if f.BN != 0 || f.FT == 0 || f.FN > f.FT { // commands fit in one block
		c.next, c.buf = 0, nil
		return req, false
	}
	switch {
	case f.FN == 0:
		c.next, c.buf = 1, nil
		c.source(frame)
		return req, false
	case f.FN == 1:
		_, _, d2, good := air.ReadCSD(frame)
		if !good {
			c.next, c.buf = 0, nil
			return req, false
		}
		c.buf, c.ft = append([]byte(nil), d2[:]...), f.FT
	default:
		d1, good1, d2, good2 := air.ReadCSD(frame)
		if c.buf == nil || f.FN != c.next || f.FT != c.ft || !good1 || !good2 {
			c.next, c.buf = 0, nil
			return req, false
		}
		c.buf = append(append(c.buf, d1[:]...), d2[:]...)
	}
	c.next = f.FN + 1
	if f.FN != f.FT {
		return req, false
	}
	msg := c.buf
	c.next, c.buf = 0, nil
	if req, ok = parse(msg); ok {
		req.Source, req.DGID = c.src, f.DGID
	}
	return req, ok
}

func (c *Collector) source(frame []byte) {
	if d1, ok, _, _ := air.ReadCSD(frame); ok {
		if s := strings.Trim(string(d1[air.CallsignLen:]), " \x00*"); s != "" {
			c.src = s
		}
	}
}

// message is the text of msg before its end marker, false when no end
// marker has a matching sum after it.
func message(msg []byte) ([]byte, bool) {
	for i := len(msg) - 2; i >= 4; i-- {
		if msg[i] == etx && msg[i+1] == sum(msg[:i+1]) {
			return msg[:i], true
		}
	}
	return nil, false
}

func sum(b []byte) (s byte) {
	for _, v := range b {
		s += v
	}
	return s
}

func parse(msg []byte) (r Request, ok bool) {
	m, ok := message(msg)
	if !ok || m[1] != 0x5D || m[3] != 0x5F {
		return r, false
	}
	var data []byte // from byte 5, after a byte that means nothing here
	if len(m) > 5 {
		data = m[5:]
	}
	switch m[2] {
	case 0x71:
		r.Kind = Find
		return r, true
	case 0x2A:
		r.Kind = Disconnect
		return r, true
	case 0x23:
		if len(data) < 5 || !digits(data[:5]) {
			return r, false
		}
		r.Kind, r.Room = Connect, string(data[:5])
		return r, true
	case 0x66:
		if len(data) < 5 || !digits(data[:5]) {
			return r, false
		}
		if r.Start = number(data[2:5]); r.Start > 0 {
			r.Start-- // the radio counts from 1
		}
		switch string(data[:2]) {
		case "01":
			r.Kind = List
			return r, true
		case "11":
			r.Kind = Search
			r.Text = strings.TrimSpace(printable(string(data[5:min(len(data), 5+16)])))
			return r, true
		}
	case 0x67:
		if len(data) < 2 || !digits(data[:2]) {
			return r, false
		}
		n := min(number(data[:2]), maxIDs)
		data = data[2:]
		for ; n > 0 && len(data) >= 5; n-- {
			if digits(data[:5]) {
				r.IDs = append(r.IDs, string(data[:5]))
			}
			data = data[5:]
		}
		r.Kind = Category
		return r, true
	}
	return r, false
}

func digits(b []byte) bool {
	for _, c := range b {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func number(b []byte) (n int) {
	for _, c := range b {
		n = 10*n + int(c-'0')
	}
	return n
}

// printable is s with what a radio cannot show as a space.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return ' '
		}
		return r
	}, s)
}
