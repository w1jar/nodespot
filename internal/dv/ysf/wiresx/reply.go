// SPDX-License-Identifier: GPL-3.0-or-later

package wiresx

import (
	"fmt"
	"strings"

	air "github.com/w1jar/nodespot/internal/dv/ysf"
)

// PageLen is how many rooms one list reply holds, MaxRooms how many a list
// may have in all (its counters have three digits).
const (
	PageLen  = maxIDs
	MaxRooms = 999
)

// Node is the node as its answers name it.
type Node struct {
	ID   string // 5 digits, see NodeID
	Call string // up to 10 characters
	Name string // up to 14 characters
	Desc string // up to 14 characters
	// RXHz and TXHz are the node's frequencies; Find node shows them.
	RXHz, TXHz uint32
}

// Room is a room (a reflector, a talkgroup, a node) as a radio sees it.
type Room struct {
	ID    string // 5 digits
	Name  string // up to 16 characters
	Desc  string // up to 14 characters
	Count int    // stations connected, 0 when not known
}

// State is the link state an answer carries.
type State byte

const (
	Offline   State = '0' // or refused
	Busy      State = '1'
	NotLinked State = '2'
	Linked    State = '3'
)

// NodeID is the 5-digit number of a node named name. It is only a label:
// YSF nodes make theirs from their name the same way.
func NodeID(name string) string {
	var h uint32
	for i := 0; i < len(name); i++ {
		h += uint32(name[i])
		h += h << 10
		h ^= h >> 6
	}
	h += h << 3
	h ^= h >> 11
	h += h << 15
	return fmt.Sprintf("%05d", h%100000)
}

// spaces is n spaces.
func spaces(n int) []byte { return []byte(strings.Repeat(" ", n)) }

// put writes s at m[at:at+n], cut or padded with spaces.
func put(m []byte, at, n int, s string) {
	copy(m[at:at+n], spaces(n))
	s = printable(s)
	copy(m[at:at+n], s[:min(len(s), n)])
}

// finish adds the sequence number, the end marker and the sum.
func finish(m []byte, seq byte) []byte {
	m[0] = seq
	m = append(m, etx)
	if sum(m) == etx {
		// A sum that looks like the end marker would hide the real one from
		// a radio that searches from the end.
		m[0]++
	}
	return append(m, sum(m))
}

// status fills what the Find node, connect and disconnect answers share.
func status(m []byte, op byte, n Node, st State, r *Room) {
	copy(m[1:], []byte{0x5D, op, 0x5F, 0x26})
	put(m, 5, 5, n.ID)
	put(m, 10, 10, n.Call)
	put(m, 20, 14, n.Name)
	m[34], m[35] = '1', byte(st)
	put(m, 57, 3, "000")
	if r != nil {
		put(m, 36, 5, r.ID)
		put(m, 41, 16, strings.ToUpper(r.Name))
		put(m, 57, 3, fmt.Sprintf("%03d", min(max(r.Count, 0), 999)))
		put(m, 70, 14, r.Desc)
	}
}

// FindReply answers Find node. r is the room linked or being linked, nil
// for none.
func FindReply(seq byte, n Node, st State, r *Room) []byte {
	m := spaces(127)
	status(m, 0x51, n, st, r)
	if r == nil {
		put(m, 70, 14, n.Desc)
	}
	put(m, 84, 23, freqText(n))
	return finish(m, seq)
}

// freqText is the node's frequency as Find node carries it: what the node
// sends on, and the offset to what it listens on.
func freqText(n Node) string {
	tx, rx := n.TXHz, n.RXHz
	if tx == 0 {
		tx = rx
	}
	off, sign := rx-tx, '+'
	if tx >= rx {
		off, sign = tx-rx, '-'
	}
	khz := (tx%1000000 + 500) / 1000
	mhz := tx / 1000000
	if khz == 1000 {
		mhz, khz = mhz+1, 0
	}
	return fmt.Sprintf("%05d.%03d000%c%03d.%06d", mhz, khz, sign, off/1000000, off%1000000)
}

// ConnectReply answers a connect: r is the room linked, nil when it was
// refused.
func ConnectReply(seq byte, n Node, r *Room) []byte {
	m := spaces(89)
	if r == nil {
		status(m, 0x41, n, Offline, nil)
	} else {
		status(m, 0x41, n, Linked, r)
		put(m, 84, 5, "00000")
	}
	return finish(m, seq)
}

// DisconnectReply answers a disconnect.
func DisconnectReply(seq byte, n Node) []byte {
	m := spaces(89)
	status(m, 0x41, n, NotLinked, nil)
	return finish(m, seq)
}

// ListReply answers a list (search false), search or category request:
// page is the rooms from the entry asked for (up to PageLen are sent),
// total how many there are in all. With no rooms the answer says so.
func ListReply(seq byte, n Node, search bool, page []Room, total int) []byte {
	page = page[:min(len(page), PageLen)]
	head := func(m []byte, kind string) {
		copy(m[1:], []byte{0x5D, 0x46, 0x5F, 0x26})
		put(m, 5, 2, kind)
		put(m, 7, 5, n.ID)
		put(m, 12, 10, n.Call)
		m[28] = 0x0D
	}
	if len(page) == 0 {
		m := spaces(29)
		head(m, "01")
		put(m, 22, 6, "100000")
		return finish(m, seq)
	}
	const first, entry = 29, 50
	m := spaces(first + PageLen*entry)
	kind, mark := "21", byte('5')
	if search {
		kind, mark = "02", '1'
	}
	head(m, kind)
	total = min(max(total, len(page)), MaxRooms)
	// The first counter is the page's length, full or not.
	if search {
		put(m, 22, 6, fmt.Sprintf("1%02d%03d", PageLen, total))
	} else {
		put(m, 22, 6, fmt.Sprintf("%03d%03d", PageLen, total))
	}
	for i := 0; i < PageLen; i++ {
		e := m[first+i*entry:][:entry]
		e[entry-1] = 0x0D
		if i >= len(page) {
			continue // the page keeps its full length: Yaesu radios expect it
		}
		r := page[i]
		e[0] = mark
		put(e, 1, 5, r.ID)
		put(e, 6, 16, strings.ToUpper(r.Name))
		put(e, 22, 3, fmt.Sprintf("%03d", min(max(r.Count, 0), 999)))
		put(e, 35, 14, r.Desc)
	}
	return finish(m, seq)
}

// blockLen is what a full first block holds, laterLen what the ones after
// it do (they start with a zero byte).
const (
	blockLen = firstLen + 6*frameLen
	laterLen = blockLen - 1
	maxLen   = blockLen + 3*laterLen
)

// Frames is message msg from node n as air frames, with the DG-ID the radio
// asked with. A message longer than four blocks gives nil.
func Frames(msg []byte, n Node, dgid uint8) [][]byte {
	if len(msg) == 0 || len(msg) > maxLen {
		return nil
	}
	var blocks [][]byte
	for i := 0; len(msg) > 0; i++ {
		size, b := blockLen, []byte(nil)
		if i > 0 {
			size, b = laterLen, []byte{0}
		}
		k := min(size, len(msg))
		blocks = append(blocks, append(b, msg[:k]...))
		msg = msg[k:]
	}
	total := func(i int) uint8 { // the number of block i's last frame
		if i < len(blocks)-1 {
			return 7
		}
		return uint8(max(1, 1+(len(blocks[i])-firstLen+frameLen-1)/frameLen))
	}

	var c1, c2, c3 [20]byte
	put(c1[:], 0, 10, "**********")
	put(c1[:], 10, 10, n.Call)
	put(c2[:], 0, 20, "")
	put(c2[:], 0, 10, n.Call)
	put(c3[:], 0, 20, "")
	put(c3[:], 0, 5, n.ID)
	put(c3[:], 15, 5, n.ID)

	f := air.FICH{CS: 2, MR: 2, VoIP: true, DT: air.DTDataFRMode, DGID: dgid, BT: uint8(len(blocks) - 1)}
	var out [][]byte
	send := func(d1, d2 [20]byte) {
		fr := make([]byte, air.FrameLen)
		copy(fr, air.Sync[:])
		f.Encode(fr)
		air.WriteCSD(fr, d1, d2)
		out = append(out, fr)
	}
	f.FI, f.FT = air.FIHeader, total(0)
	send(c1, c2)
	f.FI = air.FICommunications
	for i, b := range blocks {
		f.BN, f.FT = uint8(i), total(i)
		b = append(b, make([]byte, blockLen-len(b))...) // zeros fill the last frame
		for f.FN = 0; f.FN <= f.FT; f.FN++ {
			switch f.FN {
			case 0:
				send(c1, c2)
			case 1:
				send(c3, [20]byte(b[:20]))
			default:
				d := b[firstLen+int(f.FN-2)*frameLen:]
				send([20]byte(d[:20]), [20]byte(d[20:40]))
			}
		}
	}
	f.FI, f.FN = air.FITerminator, f.FT
	send(c1, c2)
	return out
}
