package mmdvm

import (
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
)

// voice feeds bursts with sequences seqs, 60 ms apart from t0, each with errs errors.
func voice(c *rfCount, t0 time.Time, errs int, seqs ...int) time.Time {
	for _, s := range seqs {
		ft := dmr.FrameVoice
		if s == 0 {
			ft = dmr.FrameVoiceSync
		}
		c.burst(ft, uint8(s), errs, t0)
		t0 = t0.Add(burstTime)
	}
	return t0
}

func TestRFCountClean(t *testing.T) {
	c := newRFCount()
	t0 := time.Unix(1000, 0)
	if c.quality() != nil {
		t.Fatal("quality with no voice")
	}
	c.burst(dmr.FrameDataSync, uint8(dmr.DataVoiceLCHeader), 0, t0)
	voice(&c, t0.Add(burstTime), 2, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5)
	q := c.quality()
	if q.Bursts != 12 || q.Loss != 0 {
		t.Errorf("quality %+v", q)
	}
	if want := 2.0 / VoiceBurstFECBits; math.Abs(q.BER-want) > 1e-12 {
		t.Errorf("BER %v, want %v", q.BER, want)
	}
}

func TestRFCountMissing(t *testing.T) {
	c := newRFCount()
	t0 := time.Unix(1000, 0)
	// A header, then B, C and D (A missing), then A again (E and F missing).
	c.burst(dmr.FrameDataSync, uint8(dmr.DataVoiceLCHeader), 0, t0)
	at := voice(&c, t0.Add(2*burstTime), 0, 1, 2, 3)
	voice(&c, at.Add(2*burstTime), 0, 0)
	if c.missing != 3 || c.voice != 4 {
		t.Errorf("missing %d voice %d, want 3 and 4", c.missing, c.voice)
	}
	q := c.quality()
	if want := 3.0 / 7; math.Abs(q.Loss-want) > 1e-12 {
		t.Errorf("loss %v, want %v", q.Loss, want)
	}
}

func TestRFCountLongGap(t *testing.T) {
	c := newRFCount()
	t0 := time.Unix(1000, 0)
	at := voice(&c, t0, 0, 0, 1)
	// 20 bursts' time with nothing, then C: 20 missing by time, not by sequence.
	voice(&c, at.Add(20*burstTime), 0, 2)
	if c.missing != 20 {
		t.Errorf("missing %d, want 20", c.missing)
	}
}

func TestRFCountUnusable(t *testing.T) {
	c := newRFCount()
	voice(&c, time.Unix(1000, 0), UnusableBurstErrs, 0, 1)
	voice(&c, time.Unix(1000, 0).Add(2*burstTime), 0, 2, 3)
	if q := c.quality(); q.Loss != 0.5 {
		t.Errorf("loss %v, want 0.5", q.Loss)
	}
}
