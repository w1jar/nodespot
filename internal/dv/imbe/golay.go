// SPDX-License-Identifier: GPL-3.0-or-later

package imbe

// The Golay code for D-Star (internal/dv/ambe2400), which has the same one.

// GolayEncode is the Golay(23,12) code word of the 12 bits u, data first.
func GolayEncode(u uint32) uint32 { return golay23Encode(u) }

// GolayDecode corrects up to three errors in a Golay(23,12) code word and
// returns its 12 data bits and the number of errors corrected.
func GolayDecode(cw uint32) (uint32, int) { return golay23Decode(cw) }
