// SPDX-License-Identifier: GPL-3.0-or-later

package wiresx

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	air "github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx/wxtest"
)

var node = Node{ID: "12345", Call: "N0CALL", Name: "NODESPOT", Desc: "Not linked",
	RXHz: 434000000, TXHz: 439000000}

func collect(t *testing.T, frames [][]byte) []Request {
	t.Helper()
	var c Collector
	var got []Request
	for i, fr := range frames {
		f, ok := air.DecodeFICH(fr)
		if !ok {
			t.Fatalf("frame %d: bad FICH", i)
		}
		if r, ok := c.Frame(f, fr); ok {
			got = append(got, r)
		}
	}
	return got
}

func TestRequests(t *testing.T) {
	for _, c := range []struct {
		name, data string
		op         byte
		want       Request
	}{
		{"find", "", 0x71, Request{Kind: Find}},
		{"disconnect", "", 0x2A, Request{Kind: Disconnect}},
		{"connect", " 00007", 0x23, Request{Kind: Connect, Room: "00007"}},
		{"list", " 01001     ", 0x66, Request{Kind: List}},
		{"list from 21", " 01021     ", 0x66, Request{Kind: List, Start: 20}},
		{"search", " 11001AMERICA         ", 0x66, Request{Kind: Search, Text: "AMERICA"}},
		{"category", " 020000709004", 0x67, Request{Kind: Category, IDs: []string{"00007", "09004"}}},
	} {
		for seq := 0; seq < 256; seq++ { // every sum, the end marker's value included
			got := collect(t, wxtest.Command("N0CALL", 7, byte(seq), c.op, c.data))
			c.want.Source, c.want.DGID = "N0CALL", 7
			if len(got) != 1 || fmt.Sprint(got[0]) != fmt.Sprint(c.want) {
				t.Fatalf("%s, sequence %d: %+v, want %+v", c.name, seq, got, c.want)
			}
		}
	}
}

func TestBadRequests(t *testing.T) {
	search := wxtest.Command("N0CALL", 0, 1, 0x66, " 11001AMERICA         ")
	if len(search) != 5 {
		t.Fatalf("%d frames", len(search))
	}
	drop := func(i int) [][]byte { return append(append([][]byte{}, search[:i]...), search[i+1:]...) }
	if got := collect(t, drop(2)); len(got) != 0 {
		t.Errorf("without FN 1: %+v", got)
	}
	if got := collect(t, drop(3)); len(got) != 0 {
		t.Errorf("without FN 2: %+v", got)
	}
	if got := collect(t, drop(0)); len(got) != 1 || got[0].Source != "N0CALL" {
		t.Errorf("without the header: %+v", got)
	}
	bad := wxtest.Command("N0CALL", 0, 1, 0x23, " 00007")
	for i := range bad[2][air.PayloadOff:] {
		bad[2][air.PayloadOff+i] ^= 0x5A
	}
	if got := collect(t, bad); len(got) != 0 {
		t.Errorf("damaged: %+v", got)
	}
	for name, fr := range map[string][][]byte{
		"letters as a room": wxtest.Command("N0CALL", 0, 1, 0x23, " 0A007"),
		"short room":        wxtest.Command("N0CALL", 0, 1, 0x23, " 007"),
		"unknown command":   wxtest.Command("N0CALL", 0, 1, 0x33, ""),
		"unknown list":      wxtest.Command("N0CALL", 0, 1, 0x66, " 77001     "),
	} {
		if got := collect(t, fr); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, m := range [][]byte{nil, {3}, {3, 3}, bytes.Repeat([]byte{3}, 20), make([]byte, 60)} {
		if r, ok := parse(m); ok {
			t.Errorf("% x: %+v", m, r)
		}
	}
}

// receive puts an answer together as strictly as the Open25-DM32 firmware
// does: every frame in order, FT 7 in every block but the last, one DG-ID,
// more than one block for lists only, and nothing but zeros or spaces after
// the sum.
func receive(t *testing.T, frames [][]byte, dgid uint8) []byte {
	t.Helper()
	var msg []byte
	bn, fn, bt := 0, 0, -1
	for i, fr := range frames {
		f, ok := air.DecodeFICH(fr)
		if !ok || !bytes.Equal(fr[:air.SyncLen], air.Sync[:]) {
			t.Fatalf("frame %d: no sync or FICH", i)
		}
		if f.DT != air.DTDataFRMode || f.DGID != dgid {
			t.Fatalf("frame %d: %+v", i, f)
		}
		d1, ok1, d2, ok2 := air.ReadCSD(fr)
		if !ok1 || !ok2 {
			t.Fatalf("frame %d: bad data", i)
		}
		switch i {
		case 0:
			if f.FI != air.FIHeader {
				t.Fatalf("first frame %+v", f)
			}
			bt = int(f.BT)
			continue
		case len(frames) - 1:
			if f.FI != air.FITerminator {
				t.Fatalf("last frame %+v", f)
			}
			continue
		}
		if f.FI != air.FICommunications || int(f.BN) != bn || int(f.FN) != fn || int(f.BT) != bt ||
			bn > bt || bt > 3 || f.FT < 1 || f.FN > f.FT || (bn < bt && f.FT != 7) {
			t.Fatalf("frame %d: %+v, want block %d of %d, frame %d", i, f, bn, bt, fn)
		}
		switch fn {
		case 0:
			if s := string(d1[:]); s != "**********N0CALL    " {
				t.Fatalf("frame %d: callsigns %q", i, s)
			}
		case 1:
			if bn == 0 {
				msg = append(msg, d2[:]...)
			} else {
				if d2[0] != 0 {
					t.Fatalf("frame %d: block starts with %#x", i, d2[0])
				}
				msg = append(msg, d2[1:]...)
			}
		default:
			msg = append(append(msg, d1[:]...), d2[:]...)
		}
		if fn++; fn > int(f.FT) {
			bn, fn = bn+1, 0
		}
	}
	if bn != bt+1 || fn != 0 {
		t.Fatalf("ended in block %d, frame %d of %d blocks", bn, fn, bt+1)
	}
	end := bytes.LastIndexByte(msg, etx)
	if end < 4 || end+1 >= len(msg) || msg[end+1] != sum(msg[:end+1]) {
		t.Fatalf("no end marker with a good sum: % x", msg)
	}
	if rest := bytes.Trim(msg[end+2:], "\x00 "); len(rest) > 0 {
		t.Fatalf("after the sum: % x", rest)
	}
	if bt > 0 && msg[2] != 0x46 {
		t.Fatalf("%d blocks for command %#x", bt+1, msg[2])
	}
	return msg[:end]
}

func TestStatusReplies(t *testing.T) {
	room := &Room{ID: "00007", Name: "Test room with a long name", Desc: "Somewhere", Count: 12}
	for seq := 0; seq < 256; seq++ {
		m := receive(t, Frames(FindReply(byte(seq), node, Linked, room), node, 5), 5)
		if len(m) != 127 || string(m[1:5]) != "\x5D\x51\x5F\x26" ||
			string(m[5:36]) != "12345N0CALL    NODESPOT      13" ||
			string(m[36:60]) != "00007TEST ROOM WITH A012" || string(m[70:84]) != "Somewhere     " ||
			string(m[84:107]) != "00439.000000-005.000000" {
			t.Fatalf("find: %q", m)
		}
		m = receive(t, Frames(ConnectReply(byte(seq), node, room), node, 0), 0)
		if len(m) != 89 || m[2] != 0x41 || m[35] != '3' || string(m[36:41]) != "00007" || string(m[84:89]) != "00000" {
			t.Fatalf("connect: %q", m)
		}
		m = receive(t, Frames(ConnectReply(byte(seq), node, nil), node, 0), 0)
		if len(m) != 89 || m[2] != 0x41 || m[35] != '0' || string(m[36:41]) != "     " {
			t.Fatalf("refused: %q", m)
		}
		m = receive(t, Frames(DisconnectReply(byte(seq), node), node, 0), 0)
		if len(m) != 89 || m[2] != 0x41 || m[35] != '2' || string(m[57:60]) != "000" {
			t.Fatalf("disconnect: %q", m)
		}
	}
	m := receive(t, Frames(FindReply(1, node, NotLinked, nil), node, 0), 0)
	if m[35] != '2' || string(m[36:60]) != strings.Repeat(" ", 21)+"000" {
		t.Errorf("not linked: %q", m)
	}
}

func TestListReplies(t *testing.T) {
	var rooms []Room
	for i := 1; i <= 45; i++ {
		rooms = append(rooms, Room{ID: fmt.Sprintf("%05d", i), Name: fmt.Sprintf("Room %d", i), Desc: "é", Count: i})
	}
	for _, search := range []bool{false, true} {
		for start := 0; start < len(rooms); start += PageLen {
			page := rooms[start:]
			for seq := 0; seq < 256; seq += 5 {
				m := receive(t, Frames(ListReply(byte(seq), node, search, page, len(rooms)), node, 3), 3)
				kind := map[bool]string{false: "21", true: "02"}[search]
				if len(m) != 1029 || m[2] != 0x46 || string(m[5:7]) != kind || string(m[7:12]) != "12345" || string(m[25:28]) != "045" {
					t.Fatalf("head: %q", m[:29])
				}
				n := 0
				for i := 29; i < len(m) && m[i+1] != ' '; i += 50 {
					want := fmt.Sprintf("%05d%-16s%03d", start+n+1, fmt.Sprintf("ROOM %d", start+n+1), start+n+1)
					if got := string(m[i+1 : i+25]); got != want || m[i+49] != 0x0D {
						t.Fatalf("entry %d: %q, want %q", n, got, want)
					}
					n++
				}
				if want := min(PageLen, len(page)); n != want {
					t.Fatalf("from %d: %d entries, want %d", start, n, want)
				}
			}
		}
	}
	m := receive(t, Frames(ListReply(9, node, true, nil, 0), node, 0), 0)
	if len(m) != 29 || string(m[5:7]) != "01" || string(m[22:28]) != "100000" {
		t.Errorf("nothing found: %q", m)
	}
}

func TestFrames(t *testing.T) {
	for n, want := range map[int]int{1: 4, 20: 4, 21: 5, 260: 10, 261: 12, maxLen: 34, maxLen + 1: 0} {
		if got := len(Frames(make([]byte, n), node, 0)); got != want {
			t.Errorf("%d bytes: %d frames, want %d", n, got, want)
		}
	}
	if id := NodeID("N0CALL"); len(id) != 5 || id != NodeID("N0CALL") || id == NodeID("N0CALM") {
		t.Errorf("node ID %q", id)
	}
	for f, want := range map[Node]string{
		{RXHz: 434100000}:                  "00434.100000-000.000000",
		{RXHz: 439000000, TXHz: 434000000}: "00434.000000+005.000000",
		{RXHz: 433999900, TXHz: 433999900}: "00434.000000-000.000000",
	} {
		if got := freqText(f); got != want {
			t.Errorf("%+v: %q, want %q", f, got, want)
		}
	}
}
