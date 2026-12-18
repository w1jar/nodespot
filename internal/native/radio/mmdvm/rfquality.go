package mmdvm

import (
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The quality of a received DMR call, as Pi-Star and MMDVMHost report it.
//
// BER: a voice burst carries three AMBE frames; of each, 47 bits are FEC
// protected (C0, Golay 24,12, and C1, Golay 23,12) and the decoder reports
// how many it corrected. BER is corrected errors / (voice bursts *
// VoiceBurstFECBits): the error rate of the protected bits, an estimate of
// the channel. A frame whose C0 cannot be corrected counts as 10 errors, so
// a very bad signal saturates.
//
// Loss: the share of voice bursts that never arrived (a gap in the A-F
// voice sequence, or in time for a gap longer than a superframe) or were
// unusable (UnusableBurstErrs or more errors: three uncorrectable frames).
const (
	// VoiceBurstFECBits is the FEC-protected bits in one voice burst.
	VoiceBurstFECBits = 3 * (24 + 23)
	// UnusableBurstErrs is the errors from which a voice burst counts as lost.
	UnusableBurstErrs = 30
	burstTime         = 60 * time.Millisecond
	superframe        = 6
)

// rfCount counts the voice bursts of one slot's call.
type rfCount struct {
	voice, errs, unusable, missing int
	// seq is the voice sequence of the last burst (0 = A ... 5 = F), -1
	// when nothing is expected; at the time of that burst.
	seq int
	at  time.Time
}

func newRFCount() rfCount { return rfCount{seq: -1} }

// burst counts one burst of frame type ft with sequence or data type v.
func (c *rfCount) burst(ft dmr.FrameType, v uint8, fecErrs int, now time.Time) {
	switch ft {
	case dmr.FrameDataSync:
		if dmr.DataType(v&0x0F) == dmr.DataVoiceLCHeader {
			c.seq, c.at = superframe-1, now // voice burst A comes next
		}
		return
	case dmr.FrameVoiceSync, dmr.FrameVoice:
	default:
		return
	}
	seq := 0
	if ft == dmr.FrameVoice {
		seq = int(v)
	}
	if c.seq >= 0 {
		gap := now.Sub(c.at)
		if gap > (superframe-1)*burstTime+burstTime/2 {
			// Longer than a superframe: the sequence wraps, so go by time.
			c.missing += max(0, int((gap+burstTime/2)/burstTime)-1)
		} else {
			c.missing += (seq - (c.seq+1)%superframe + superframe) % superframe
		}
	}
	c.seq, c.at = seq, now
	c.voice++
	c.errs += fecErrs
	if fecErrs >= UnusableBurstErrs {
		c.unusable++
	}
}

// quality is the count so far, nil with no voice.
func (c *rfCount) quality() *radio.RFQuality {
	if c.voice == 0 {
		return nil
	}
	return &radio.RFQuality{
		Bursts: c.voice,
		BER:    float64(c.errs) / float64(c.voice*VoiceBurstFECBits),
		Loss:   float64(c.unusable+c.missing) / float64(c.voice+c.missing),
	}
}
