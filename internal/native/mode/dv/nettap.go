package dv

import "github.com/w1jar/nodespot/internal/dv/network"

// TEST ONLY, to be removed before 1.8.0: the tap of the D-Star test recorder
// (internal/native/node/dstarrec.go).

// NetTap gets every received call as the network gave it: its header (h), a
// frame (f) or its end (the call's network ID). It must not block or change
// what it gets.
type NetTap func(h *network.CallHeader, f *network.VoiceFrame, end uint64)

// SetNetTap sets the tap.
func (m *Mode) SetNetTap(t NetTap) { m.netTap.Store(&t) }

func (m *Mode) tapNet(ev *netEvent) {
	t := m.netTap.Load()
	switch {
	case t == nil:
	case ev.hdr != nil, ev.frame != nil:
		(*t)(ev.hdr, ev.frame, 0)
	case ev.end:
		(*t)(nil, nil, ev.call)
	}
}
