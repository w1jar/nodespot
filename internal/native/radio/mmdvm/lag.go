package mmdvm

import (
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
)

// The slot lag readout (TEST READOUT, to be removed once the field tests are
// done): per slot, how far the audio on the air is behind the network, and
// the peak over the last ten minutes. To remove it, delete this file and
// lag_test.go, the Driver's lag field, the d.lag[i].aired call and the
// lagTickLocked call in playout, lag_ms in "mmdvm: tx done", the Lag field of
// radio.ModemStatus (and radio.SlotLag), and in the node and the web the
// airLag readout (internal/native/node/airlag.go, RadioStatus.AirLag,
// slotLagText in web/src/lib/nowcalling.ts and its use in Dashboard.svelte).

const (
	// lagWindow is how far back the peak looks, in lagBuckets buckets.
	lagWindow  = 10 * time.Minute
	lagBuckets = 60
	// lagLogEvery is how often a slot with a lag or a peak logs it.
	lagLogEvery = time.Minute
	// lagAiredMax bounds the voice bursts remembered per slot (the modem
	// holds MaxLead of them ahead of the air).
	lagAiredMax = 64
)

// airedBurst is a voice burst written to the modem: when it goes on the air
// (by the model) and when its first frame arrived from the network.
type airedBurst struct {
	onAir, at time.Time
}

// slotLag is one slot's lag readout.
type slotLag struct {
	// written holds the voice bursts written that have not finished playing
	// (the first may be the one on the air).
	written []airedBurst
	// peak holds the most lag per lagWindow/lagBuckets of time.
	peak [lagBuckets]struct {
		n   int64 // the bucket's number (Unix time / bucket length)
		max time.Duration
	}
	logAt time.Time // the last "mmdvm: slot lag" line
}

// aired notes a voice burst written to the modem.
func (l *slotLag) aired(onAir, at time.Time) {
	if len(l.written) >= lagAiredMax {
		l.written = l.written[1:]
	}
	l.written = append(l.written, airedBurst{onAir: onAir, at: at})
}

// bucket is the peak bucket number of t.
func bucket(t time.Time) int64 { return t.UnixNano() / int64(lagWindow/lagBuckets) }

// note records lag v at now for the peak.
func (l *slotLag) note(now time.Time, v time.Duration) {
	n := bucket(now)
	b := &l.peak[n%lagBuckets]
	if b.n != n {
		b.n, b.max = n, 0
	}
	b.max = max(b.max, v)
}

// peakAt is the most lag over the lagWindow before now.
func (l *slotLag) peakAt(now time.Time) time.Duration {
	n := bucket(now)
	var m time.Duration
	for _, b := range l.peak {
		if b.n > n-lagBuckets && b.n <= n {
			m = max(m, b.max)
		}
	}
	return m
}

// lagLocked is how far the audio of slot i is behind the network at now: the
// network arrival of the voice burst on the air, or else of the next one to
// go on the air (written, or still in the driver's queue: a backlog or a
// call held behind the previous one counts), against now. 0 with no voice
// playing or waiting. It is recorded for the peak. Called with d.mu held.
func (d *Driver) lagLocked(i int, now time.Time) time.Duration {
	l := &d.lag[i]
	for len(l.written) > 0 && !now.Before(l.written[0].onAir.Add(BurstDuration)) {
		l.written = l.written[1:] // played
	}
	var at time.Time
	if len(l.written) > 0 {
		at = l.written[0].at // on the air now, or the next to be
	} else {
		t := &d.tx[i]
		for k, m := range t.meta {
			if m.voice && !m.at.IsZero() && t.own[k] != nil {
				at = m.at
				break
			}
		}
	}
	var v time.Duration
	if !at.IsZero() {
		v = max(now.Sub(at), 0)
	}
	l.note(now, v)
	return v
}

// lagTickLocked updates the lag readout of every slot and logs, once a
// minute, each slot whose lag or peak is above 0. Called with d.mu held.
func (d *Driver) lagTickLocked(now time.Time) {
	for i := range d.lag {
		if !d.duplex && i != 1 {
			continue
		}
		v := d.lagLocked(i, now)
		l := &d.lag[i]
		if now.Sub(l.logAt) < lagLogEvery {
			continue
		}
		if p := l.peakAt(now); v > 0 || p > 0 {
			l.logAt = now
			d.log.Info("mmdvm: slot lag", "slot", d.slotNumber(i), "lag_ms", v.Milliseconds(), "peak10m_ms", p.Milliseconds())
		}
	}
}

// lagStatusLocked is the lag readout of the slots with a lag or a peak.
// Called with d.mu held.
func (d *Driver) lagStatusLocked(now time.Time) []radio.SlotLag {
	if d.hat != nil || !d.s.AllowTX {
		return nil
	}
	var out []radio.SlotLag
	for i := range d.lag {
		if !d.duplex && i != 1 {
			continue
		}
		v := d.lagLocked(i, now)
		if p := d.lag[i].peakAt(now); v > 0 || p > 0 {
			out = append(out, radio.SlotLag{Slot: d.slotNumber(i), LagMs: v.Milliseconds(), PeakMs: p.Milliseconds()})
		}
	}
	return out
}
