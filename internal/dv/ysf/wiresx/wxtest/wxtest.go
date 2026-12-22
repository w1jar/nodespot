// SPDX-License-Identifier: GPL-3.0-or-later

// Package wxtest makes the Wires-X transmissions of a radio, for tests.
package wxtest

import (
	air "github.com/w1jar/nodespot/internal/dv/ysf"
)

const (
	etx      = 0x03
	firstLen = 20 // bytes of the command in the frame with FN 1
	frameLen = 40 // and in each later one
)

// Command is a radio's transmission of a command: header, FN 0, FN 1 and up,
// terminator. op is the command's own byte (0x71 find, 0x23 connect, 0x2A
// disconnect, 0x66 list or search, 0x67 category).
func Command(src string, dgid, seq byte, op byte, data string) [][]byte {
	m := append([]byte{seq, 0x5D, op, 0x5F}, []byte(data)...)
	m = append(m, etx)
	if sum(m) == etx {
		m[0]++
	}
	m = append(m, sum(m))
	ft := 1
	for firstLen+(ft-1)*frameLen < len(m) {
		ft++
	}
	m = append(m, make([]byte, firstLen+(ft-1)*frameLen-len(m))...)
	c1, c2 := field("**********"), field("")
	copy(c1[10:], src)
	f := air.FICH{CS: 2, DT: air.DTDataFRMode, FT: uint8(ft), DGID: dgid}
	var out [][]byte
	send := func(fi uint8, fn int, a, b [20]byte) {
		fr := make([]byte, air.FrameLen)
		copy(fr, air.Sync[:])
		f.FI, f.FN = fi, uint8(fn)
		f.Encode(fr)
		air.WriteCSD(fr, a, b)
		out = append(out, fr)
	}
	send(air.FIHeader, 0, c1, c2)
	send(air.FICommunications, 0, c1, c2)
	send(air.FICommunications, 1, c2, [20]byte(m[:20]))
	for fn := 2; fn <= ft; fn++ {
		d := m[20+(fn-2)*40:]
		send(air.FICommunications, fn, [20]byte(d[:20]), [20]byte(d[20:40]))
	}
	send(air.FITerminator, 0, c1, c2)
	return out
}

func field(s string) (b [20]byte) {
	for i := range b {
		b[i] = ' '
	}
	copy(b[:], s)
	return b
}

func sum(b []byte) (s byte) {
	for _, c := range b {
		s += c
	}
	return s
}
