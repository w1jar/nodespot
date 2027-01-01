// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"testing"
)

// call makes n superframes of voice whose slow data blocks are block(sf, k),
// k from 0 to 9, each 6 bytes before scrambling.
func textCall(n int, block func(sf, k int) [6]byte) [][]byte {
	var out [][]byte
	for i := range n * SuperFrame {
		f := NullFrame(i)
		if p := i % SuperFrame; p != 0 {
			b := block(i/SuperFrame, (p-1)/2)
			d := b[:3]
			if p%2 == 0 {
				d = b[3:]
			}
			putSlow(f[AMBELen:], d[0], d[1], d[2])
		}
		out = append(out, f[:])
	}
	return out
}

// readTexts reads the messages of a call as a radio does, with the
// superframe each was whole in.
func readTexts(fs [][]byte) (texts []string, at []int) {
	var m [TextLen]byte
	mask := 0
	for i := 0; i+1 < len(fs); i++ {
		p := i % SuperFrame
		if p%2 == 0 {
			continue
		}
		var b [6]byte
		for j := range 3 {
			b[j] = fs[i][AMBELen+j] ^ Scrambler[j]
			b[3+j] = fs[i+1][AMBELen+j] ^ Scrambler[j]
		}
		if b[0]&0xFC != 0x40 {
			continue
		}
		k := int(b[0] & 3)
		copy(m[k*5:], b[1:])
		if mask |= 1 << k; mask == 15 {
			texts, at, mask = append(texts, string(m[:])), append(at, i/SuperFrame), 0
		}
	}
	return
}

var fill = func(int, int) [6]byte { return [6]byte{0x66, 0x66, 0x66, 0x66, 0x66, 0x66} }
var hdr = func(_, k int) [6]byte {
	if k == 9 {
		return fill(0, 0)
	}
	return [6]byte{0x55, 1, 2, 3, 4, 5}
}

func runText(fs [][]byte, s string) [][]byte {
	var t TextFiller
	t.Set(s)
	for i, f := range fs {
		t.Frame(f, i%SuperFrame)
	}
	return fs
}

func TestTextFiller(t *testing.T) {
	const want = "Sam, Ohio           "
	for name, b := range map[string]func(int, int) [6]byte{"filler": fill, "header": hdr} {
		in := textCall(25, b)
		got := runText(textCall(25, b), "Sam, Ohio")
		texts, at := readTexts(got)
		if len(texts) != 3 || texts[0] != want || at[0] != 0 || at[1] != 10 || at[2] != 20 {
			t.Errorf("%s: %q at %v", name, texts, at)
		}
		for i := range in {
			if !bytes.Equal(in[i][:AMBELen], got[i][:AMBELen]) || IsSync(in[i]) != IsSync(got[i]) {
				t.Fatalf("%s: voice or sync of frame %d changed", name, i)
			}
			if sf := i / SuperFrame; sf != 0 && sf != 10 && sf != 20 && !bytes.Equal(in[i], got[i]) {
				t.Fatalf("%s: frame %d changed", name, i)
			}
		}
	}
	// Zeros without scrambling, as transcoders send.
	z := textCall(3, fill)
	for i, f := range z {
		if i%SuperFrame != 0 {
			copy(f[AMBELen:], []byte{0, 0, 0})
		}
	}
	if texts, _ := readTexts(runText(z, "Sam, Ohio")); len(texts) != 1 || texts[0] != want {
		t.Errorf("zeros: %q", texts)
	}
	if texts, _ := readTexts(runText(textCall(5, fill), "")); len(texts) != 0 {
		t.Errorf("no message set: %q", texts)
	}
}

// The message takes the place of the caller's own, wherever that is sent; with
// none set the caller's stays.
func TestTextFillerReplacesOwn(t *testing.T) {
	for name, at := range map[string]int{"first": 0, "last": 5} {
		own := func(sf, k int) [6]byte {
			if k >= at && k < at+textParts {
				return [6]byte{0x40 | byte(k-at), 'h', 'e', 'l', 'l', 'o'}
			}
			return hdr(sf, k)
		}
		texts, _ := readTexts(runText(textCall(25, own), "Sam, Ohio"))
		if len(texts) < 25 {
			t.Errorf("%s: %d messages", name, len(texts))
		}
		for i, s := range texts {
			if s != "Sam, Ohio           " {
				t.Fatalf("%s: message %d is %q", name, i, s)
			}
		}
		in, got := textCall(15, own), runText(textCall(15, own), "")
		for i := range in {
			if !bytes.Equal(in[i], got[i]) {
				t.Fatalf("%s: frame %d changed with no message set", name, i)
			}
		}

		// The name is found in the middle of the call, and of a part.
		var x TextFiller
		fs := textCall(6, own)
		for i, f := range fs {
			if i == 2*SuperFrame+2*at+4 {
				x.Set("Sam, Ohio")
			}
			x.Frame(f, i%SuperFrame)
		}
		texts, _ = readTexts(fs[3*SuperFrame:])
		if len(texts) < 3 {
			t.Errorf("%s: %d messages after a late start", name, len(texts))
		}
		for _, s := range texts {
			if s != "Sam, Ohio           " {
				t.Errorf("%s: %q after a late start", name, s)
			}
		}
	}
}

// A caller's position is never changed.
func TestTextFillerLeavesPosition(t *testing.T) {
	gps := func(sf, k int) [6]byte {
		if k < 7 {
			return [6]byte{0x35, '$', '$', 'P', 'Q', 'R'}
		}
		return fill(sf, k)
	}
	in, got := textCall(4, gps), runText(textCall(4, gps), "Sam, Ohio")
	for i := range in {
		if p := i % SuperFrame; p < 15 && !bytes.Equal(in[i], got[i]) {
			t.Fatalf("frame %d of a position changed", i)
		}
	}
	if texts, _ := readTexts(got); len(texts) != 1 || texts[0] != "Sam, Ohio           " {
		t.Errorf("beside a position: %q", texts)
	}
}

// A part cut in two by a sync frame is sent again whole, and nothing is
// written before the first sync frame.
func TestTextFillerSync(t *testing.T) {
	var x TextFiller
	x.Set("0123456789abcdefghijKLM")
	for i := 3; i < 21; i++ {
		f := NullFrame(i)
		w := f
		if x.Frame(f[:], i); f != w {
			t.Fatalf("frame %d changed before the first sync", i)
		}
	}
	var fs [][]byte
	put := func(i int) {
		f := NullFrame(i)
		x.Frame(f[:], i%SuperFrame)
		fs = append(fs, f[:])
	}
	for i := range 4 {
		put(i) // sync, part 0, half of part 1
	}
	n := len(fs)
	for i := range 21 {
		put(i)
	}
	if b := fs[n+1][AMBELen] ^ Scrambler[0]; b != 0x41 {
		t.Errorf("after the sync part %#x, want 0x41 again", b)
	}
}
