package homebrew

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// A call with a packet that never comes, one that is overtaken, and bursts
// missing from before the master numbered them: the frames after each say so.
func TestRXLostPackets(t *testing.T) {
	m := newMaster(t)
	_, s, _, _ := start(t, ctl.ModeTGIF, m, testPW, nil)
	waitFor(t, "ok", func() bool { return s.hasLogin(ctl.LoginOK) })
	tx := dmr.NewTX(dmr.TXConfig{Src: 1234567, Dst: 1998, CC: 1})
	fs := tx.Start()
	head := len(fs)
	for i := range 3 * 16 {
		fs = append(fs, tx.Write(ambe(byte(i*7)))...)
	}
	send := func(burst int, seq int) {
		f := fs[head+burst]
		d := dmrd{Seq: byte(seq), Src: 1234567, Dst: 1998, Repeater: testRID, Slot: 2, FrameTyp: int(f.FrameType),
			DType: int(f.DTypeVSeq), Stream: 7, Payload: f.Burst}
		m.reply(d.marshal())
	}
	// burst 3 lost; 6 overtaken by 7; 10 and 11 lost before the numbering.
	want := []network.Step{{}, {}, {}, {Lost: 1}, {}, {Lost: 1}, {Stale: true}, {}, {}, {Jump: true}, {}}
	for _, p := range [][2]int{{0, 250}, {1, 251}, {2, 252}, {4, 254}, {5, 255}, {7, 1}, {6, 0}, {8, 2}, {9, 3}, {12, 4}, {13, 5}} {
		send(p[0], p[1])
	}
	waitFor(t, "voice", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.voice) == 3*len(want) })
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.voice {
		w := want[i/3]
		if f.Stale != w.Stale {
			t.Errorf("frame %d: stale %v", i, f.Stale)
		}
		if i%3 != 0 {
			if f.Pkt != nil {
				t.Errorf("frame %d has a packet's info", i)
			}
			continue
		}
		if f.Pkt == nil || f.Pkt.Step != w || f.Pkt.LostFrames != 3*w.Lost || f.Pkt.BitErrs != 0 {
			t.Errorf("packet %d: %+v, want %+v", i/3, f.Pkt, w)
		}
	}
}
