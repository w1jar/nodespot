// SPDX-License-Identifier: GPL-3.0-or-later

package p25air

import "github.com/w1jar/nodespot/internal/dv/ysf"

func ysfBlock(f [11]byte) [18]byte { return ysf.InterleaveIMBE(f) }

func ysfUnblock(b [18]byte) ([11]byte, int) { return ysf.DeinterleaveIMBE(b) }
