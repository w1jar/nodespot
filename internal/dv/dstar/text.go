// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

// TextLen is the most characters of a D-Star message.
const TextLen = 20

const (
	textParts  = 4  // blocks of 5 characters
	textRepeat = 10 // superframes (4.2 s) from one sending to the next
)

// TextFiller puts a message in the slow data of a call, for the display of
// the radio that hears it. It replaces the caller's own message, and else uses
// the room of filler and of the repeated radio header; a position or any other
// data stays as it is. With no message set, the call is not changed.
//
// Slow data comes in blocks of 6 bytes, over two frames: a type byte and 5
// bytes of data. Types 0x40 to 0x43 are the parts of the message, 0x5n the
// repeated header (n bytes), 0x66 filler.
type TextFiller struct {
	msg  [TextLen]byte
	on   bool
	sync bool // a sync frame was seen: positions are known
	n    int  // superframes since then
	part int  // the next part to send
	half bool // the first frame of part is out
	next int  // the superframe of the next sending
}

// Set sets the message for the rest of the call, cut to TextLen; "" for none.
func (t *TextFiller) Set(s string) {
	var m [TextLen]byte
	for i := range m {
		m[i] = ' '
	}
	copy(m[:], s)
	if t.on == (s != "") && t.msg == m {
		return
	}
	t.msg, t.on, t.part, t.half, t.next = m, s != "", 0, false, 0
}

// Frame takes the call's next frame, for position pos of the superframe, and
// writes the message in it when it has room.
func (t *TextFiller) Frame(f []byte, pos int) {
	if len(f) != FrameLen {
		return
	}
	slow := f[AMBELen:]
	switch {
	case IsSync(f):
		if t.sync {
			t.n++
		}
		t.sync, t.half = true, false
	case !t.sync || pos%SuperFrame == 0:
	case pos%2 == 1:
		t.half = false
		if !t.on {
			return
		}
		// Every part of the caller's message makes way for one of this, also
		// between two sendings: a radio would show a mix of both.
		typ := slow[0] ^ Scrambler[0]
		own := typ >= 0x40 && typ < 0x40+textParts
		if !own && (t.part == 0 && t.n < t.next || !freeSlow(slow)) {
			return
		}
		d := t.msg[t.part*5:]
		putSlow(slow, 0x40|byte(t.part), d[0], d[1])
		t.half = true
	case t.half:
		d := t.msg[t.part*5:]
		putSlow(slow, d[2], d[3], d[4])
		t.half = false
		if t.part++; t.part == textParts {
			t.part, t.next = 0, t.n+textRepeat
		}
	}
}

func putSlow(slow []byte, a, b, c byte) {
	slow[0], slow[1], slow[2] = a^Scrambler[0], b^Scrambler[1], c^Scrambler[2]
}

// freeSlow reports whether the first 3 bytes of a block begin one that says
// nothing: filler, the repeated header, or the zeros some transcoders send
// without scrambling.
func freeSlow(slow []byte) bool {
	if [SlowLen]byte(slow) == NullSlow || [SlowLen]byte(slow) == [SlowLen]byte{} {
		return true
	}
	typ := slow[0] ^ Scrambler[0]
	return typ >= 0x51 && typ <= 0x55
}
