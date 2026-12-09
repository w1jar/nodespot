package rf

import (
	"testing"
	"time"
)

// sentTally adds up the NetSentEvents (they run in the endpoint's loop: read it
// after h.sync).
type sentTally struct{ sent, dropped, silent int }

func (s *sentTally) fn(ev NetSentEvent) {
	if ev.Sent {
		s.sent += ev.N
		if ev.Silent {
			s.silent += ev.N
		}
	} else {
		s.dropped += ev.N
	}
}

// With the leveler off the frames go straight to the radio: each tapped frame
// is reported sent as it is written, none dropped.
func TestNetSentLevelingOff(t *testing.T) {
	h := start(t, 2, Config{})
	h.m[1].name = "bm"
	var tl sentTally
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetNetSent(tl.fn)
	h.netCallOn(20, src, 91)
	if tl.sent != DefaultPrebuffer || tl.dropped != 0 {
		t.Fatalf("sent %d dropped %d, want %d and 0", tl.sent, tl.dropped, DefaultPrebuffer)
	}
}

// While the leveler holds a call nothing is reported; when the hold ends every
// held frame is reported sent, one per frame written to the radio.
func TestNetSentHeldThenReleased(t *testing.T) {
	h, f := holdRig(t, Config{})
	var tl sentTally
	h.e.SetNetSent(tl.fn)
	h.holdHeader(70)
	h.holdFrames(70, 0, 20, fLoud)
	h.sync()
	if tl.sent != 0 || tl.dropped != 0 {
		t.Fatalf("sent %d dropped %d while held", tl.sent, tl.dropped)
	}
	f.set(FollowPoll{Release: true, Have: true, Db: -9})
	h.clk.add(300 * time.Millisecond)
	h.holdFrames(70, 20, 1, fLoud)
	recv(t, h.r.starts, "StartTX")
	h.gotWrites(21)
	h.sync()
	if tl.sent != 21 || tl.dropped != 0 {
		t.Fatalf("sent %d dropped %d, want 21 and 0", tl.sent, tl.dropped)
	}
}

// The speech gate drops a followed call's leading silence: those frames are
// reported dropped, the rest sent, and the totals equal the frames tapped.
func TestNetSentSpeechGateDrops(t *testing.T) {
	h, f := holdRig(t, Config{})
	f.begin, f.known, f.knownD = false, true, 0
	var tl sentTally
	h.e.SetNetSent(tl.fn)
	h.holdHeader(72)
	h.holdFrames(72, 0, 5, fSilence)
	h.holdFrames(72, 5, DefaultPrebuffer, fLoud)
	recv(t, h.r.starts, "StartTX")
	h.gotWrites(DefaultPrebuffer)
	h.sync()
	if tl.sent != DefaultPrebuffer || tl.dropped != 5 {
		t.Fatalf("sent %d dropped %d, want %d and 5", tl.sent, tl.dropped, DefaultPrebuffer)
	}
}

// A call that ends while its frames are still prebuffered and never goes on the
// air (the mode went away) reports them dropped.
func TestNetSentPrebufferDroppedAtEnd(t *testing.T) {
	h := start(t, 2, Config{Prebuffer: 10})
	h.m[1].name = "bm"
	var tl sentTally
	h.e.SetNetTap(func(NetTapEvent) {})
	h.e.SetNetSent(tl.fn)
	h.m[1].header(30, src)
	for i := 0; i < 4; i++ {
		h.m[1].frame(30, i)
	}
	h.sync()
	if !h.e.do(h.ctx, func() { h.e.endNet(h.e.slots[1], h.e.cfg.Now(), false) }) {
		t.Fatal("not running")
	}
	if tl.sent != 0 || tl.dropped != 4 {
		t.Fatalf("sent %d dropped %d, want 0 and 4", tl.sent, tl.dropped)
	}
}

// A frame the leveler marks silent (a followed call's frame that is not speech,
// after speech began) is reported sent with Silent set; speech frames are not.
func TestNetSentSilentFlag(t *testing.T) {
	h, f := holdRig(t, Config{})
	f.begin, f.known, f.knownD = false, true, 0
	var tl sentTally
	h.e.SetNetSent(tl.fn)
	h.holdHeader(73)
	h.holdFrames(73, 0, DefaultPrebuffer, fLoud)
	recv(t, h.r.starts, "StartTX")
	h.gotWrites(DefaultPrebuffer)
	h.holdFrames(73, DefaultPrebuffer, 4, fSilence) // a pause inside the call
	h.holdFrames(73, DefaultPrebuffer+4, 2, fLoud)
	var silent int
	for _, w := range h.gotWrites(6) {
		if w.Silent {
			silent++
		}
	}
	h.sync()
	if silent != 4 || tl.silent != 4 || tl.sent != DefaultPrebuffer+6 {
		t.Fatalf("radio got %d silent, events %d silent of %d sent; want 4 and 4 of %d", silent, tl.silent, tl.sent, DefaultPrebuffer+6)
	}
}
