package bm

import (
	"sync/atomic"
	"testing"
)

// Lost packets of a call are seen from the server's numbers; the numbers of
// other packets, and those that went by between two calls, are not taken for
// a loss.
func TestRXLostPackets(t *testing.T) {
	m, _, s := login(t)
	to := m.lastAddr()
	lc := voiceHeaderLC(false, 91, testOther)
	audio := func() { m.reply(to, typAudio, flagRealTime1, cat(frames(3, 1))) }
	skip := func(n uint32) { atomic.AddUint32(&m.sseq, n) }
	for range 2 {
		m.reply(to, typVoiceHeader, flagRealTime1, lc)
		skip(2)
		audio()
		audio()
		m.reply(to, typKeepAlive, 0, nil)                               // with a number of the same counter
		m.conn.WriteToUDP(marshal(typKeepAlive, 0, 1_000_000, nil), to) // with one of its own
		m.conn.WriteToUDP(marshal(typKeepAlive, 0, 3, nil), to)
		audio()
		skip(2)
		audio()
		skip(500)
		audio()
		audio()
		m.reply(to, typTerminator, flagRealTime1, lc)
		skip(4)
	}
	waitFor(t, "end", func() bool { return s.nEnds() == 2 })
	want := []int{0, 0, 0, 2, 0, 0, 0, 0, 0, 2, 0, 0}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.frames) != 3*len(want) {
		t.Fatalf("%d frames", len(s.frames))
	}
	for i, w := range want {
		if p := s.frames[3*i].Pkt; p == nil || p.Lost != w || p.LostFrames != 3*w {
			t.Errorf("packet %d: %+v, want %d lost", i, p, w)
		}
	}
}
