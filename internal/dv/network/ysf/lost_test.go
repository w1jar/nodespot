package ysf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/ysf"
)

func TestRXLostFrames(t *testing.T) {
	_, ref, s := start(t)
	s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
	ref.send(headerPacket(air.FIHeader, "N0CALL", false))
	send := func(fn, count int, bad bool) {
		p := commPacket(uint8(fn), 0)
		p[34] = byte(count&0x7F) << 1
		if bad { // the FICH cannot be read
			for i := 5; i < 30; i++ {
				p[hdrLen+i] ^= 0xA5
			}
		}
		ref.send(p)
	}
	for i, c := range []struct {
		fn, count int
		bad       bool
		want      network.Step
	}{
		{5, 126, false, network.Step{}},
		{6, 127, false, network.Step{}},
		{1, 1, false, network.Step{Lost: 1}}, // the first of the cycle is lost, over the counter's wrap
		{2, 2, true, network.Step{}},         // unreadable: nothing is made of it
		{3, 3, false, network.Step{}},
		{6, 6, false, network.Step{Lost: 2}},
		{2, 7, false, network.Step{Jump: true}},
	} {
		send(c.fn, c.count, c.bad)
		for j := range 5 {
			f := s.wait(t, kind("voice"), waitLong).f
			if (f.Pkt != nil) != (j == 0) {
				t.Fatalf("frame %d.%d: info %+v", i, j, f.Pkt)
			}
			if j == 0 && (f.Pkt.Step != c.want || f.Pkt.LostFrames != 5*c.want.Lost) {
				t.Errorf("frame %d: %+v, want %+v", i, *f.Pkt, c.want)
			}
		}
	}
}
