// Package calib is the logic of "nodespot-node calibrate": it measures the
// bit errors of received digital voice while the receive frequency is trimmed,
// so the owner can find the receive offset of each mode that suits the board's crystal
// and the radios. It
// receives only: the driver it uses runs in receive-only mode (RF power 0,
// transmit frames filtered out), and nothing here builds a transmit frame.
package calib

import (
	"math"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// What BER means here. "Burst" is one received air frame: a DMR burst, a YSF
// or NXDN frame, a P25 LDU ([Mode].Frame). Part of its voice bits have
// forward error correction, and the driver reports how many of those it
// corrected (RXEvent.FECErrors of FECBits); errors in the others cannot be
// seen. A DMR voice burst, for one, carries three AMBE frames of 72 bits, 47
// of them protected: C0 (a Golay 24,12 codeword, 24 bits) and C1 (Golay
// 23,12, 23 bits). The BER shown is
//
//	corrected bit errors / protected bits
//
// so it is the bit error rate of the protected bits only, and an estimate of
// the channel quality, not of the whole burst. An AMBE frame whose C0 cannot
// be corrected counts as 10 errors (the decoder's convention), so a very bad
// signal reads lower than its true error rate; the figure saturates.
const (
	// RollingWindow is the span of the rolling BER.
	RollingWindow = time.Second
	// CallTimeout ends a call whose bursts stop without a terminator or
	// a lost signal, when the driver has not already ended it.
	CallTimeout = 500 * time.Millisecond
)

// CallResult is one finished call.
type CallResult struct {
	Start   time.Time
	Offset  int // the RX offset in force when the call began
	Changed bool
	Src     uint32
	Dst     uint32
	HaveID  bool
	Private bool
	// Bursts counts every burst of the call, VoiceBursts the voice ones.
	Bursts, VoiceBursts int
	// Errs are the corrected bit errors in the voice bursts, of the Bits
	// their FEC protects.
	Errs, Bits int
	// Unusable are voice bursts too damaged to use ([Mode].Unusable);
	// Missing the bursts the timing says never arrived.
	Unusable, Missing int
	// Lost is true when the call ended with a lost signal.
	Lost bool
	// Duration is the air time of the received bursts.
	Duration time.Duration
}

// BER is the bit error rate of the call as a fraction (0.032 is 3.2%), and
// false when it had no voice.
func (c CallResult) BER() (float64, bool) {
	return ratio(c.Errs, c.Bits)
}

// ratio is errs of bits, and false with no bits.
func ratio(errs, bits int) (float64, bool) {
	if bits == 0 {
		return 0, false
	}
	return float64(errs) / float64(bits), true
}

// LostFraction is the share of the call's bursts that were unusable or
// missing, 0 to 1.
func (c CallResult) LostFraction() float64 {
	n := c.VoiceBursts + c.Missing
	if n == 0 {
		return 1
	}
	return float64(c.Unusable+c.Missing) / float64(n)
}

// Usable reports whether a sweep step may use the call: at least min of air
// time, and not mostly lost bursts.
func (c CallResult) Usable(min time.Duration) bool {
	_, ok := c.BER()
	return ok && c.Duration >= min && !c.Changed && c.LostFraction() <= 0.5
}

type liveCall struct {
	CallResult
	first, last time.Time
}

type rollPoint struct {
	t          time.Time
	errs, bits int
}

// Tracker turns the driver's RX events into calls and error rates. Its
// Observe method is the driver's RXMonitor.
type Tracker struct {
	mode    Mode
	mu      sync.Mutex
	offset  int
	cur     *liveCall
	frames  uint64
	lost    uint64
	roll    []rollPoint
	last    *CallResult
	history []CallResult
	calls   chan CallResult
	meter   Meter
	since   time.Time
}

// Meter counts the voice bursts heard since [Tracker.ResetMeter]: the
// automatic search reads it to score one offset.
type Meter struct {
	// Voice, Errs, Bits and Unusable count the voice bursts from the
	// reset's since on, their corrected bit errors, the bits their FEC
	// protects and the bursts too damaged to use.
	Voice, Errs, Bits, Unusable int
	// Bursts counts the bursts of any kind from since on.
	Bursts int
	// Last is the time of the last burst of any kind, before since too.
	Last time.Time
}

// BER is the bit error rate of the metered bursts, false with none.
func (m Meter) BER() (float64, bool) {
	return ratio(m.Errs, m.Bits)
}

// ResetMeter starts a new count: voice bursts from since on are counted.
// Last is kept.
func (t *Tracker) ResetMeter(since time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.meter = Meter{Last: t.meter.Last}
	t.since = since
}

// Meter returns the count since the last reset.
func (t *Tracker) Meter() Meter {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.meter
}

// NewTracker returns a tracker of the mode m for the given starting offset.
func NewTracker(m Mode, offset int) *Tracker {
	return &Tracker{mode: m, offset: offset, calls: make(chan CallResult, 64)}
}

// Calls delivers every finished call. A reader that falls far behind loses
// the oldest.
func (t *Tracker) Calls() <-chan CallResult { return t.calls }

// SetOffset records the offset now in force. A call in progress is marked
// as changed, which keeps it out of a sweep.
func (t *Tracker) SetOffset(off int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.offset = off
	if t.cur != nil {
		t.cur.Changed = true
	}
	t.roll = nil
}

// Observe handles one driver event.
func (t *Tracker) Observe(e mmdvm.RXEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch e.Kind {
	case mmdvm.RXBurst:
		t.frames++
		frame := t.mode.Frame
		unusable := e.Voice && float64(e.FECErrors) >= t.mode.Unusable*float64(e.FECBits)
		c := t.cur
		if c == nil {
			c = &liveCall{first: e.Time}
			c.Start, c.Offset = e.Time, t.offset
			t.cur = c
		} else if gap := e.Time.Sub(c.last); gap > frame*3/2 && !c.last.IsZero() {
			c.Missing += int(gap/frame) - 1
		}
		c.last = e.Time
		c.Bursts++
		t.meter.Last = e.Time
		if !e.Time.Before(t.since) {
			t.meter.Bursts++
		}
		if e.Voice && !e.Time.Before(t.since) {
			t.meter.Voice++
			t.meter.Errs += e.FECErrors
			t.meter.Bits += e.FECBits
			if unusable {
				t.meter.Unusable++
			}
		}
		if e.Voice {
			c.VoiceBursts++
			c.Errs += e.FECErrors
			c.Bits += e.FECBits
			if unusable {
				c.Unusable++
			}
			t.roll = append(t.roll, rollPoint{e.Time, e.FECErrors, e.FECBits})
			t.trim(e.Time)
		}
	case mmdvm.RXCallStart:
		if t.cur == nil {
			t.cur = &liveCall{first: e.Time, last: e.Time}
			t.cur.Start, t.cur.Offset = e.Time, t.offset
		}
		t.cur.Src, t.cur.Dst, t.cur.Private, t.cur.HaveID = e.Src, e.Dst, e.Private, true
	case mmdvm.RXLost:
		t.lost++
		if t.cur != nil {
			t.cur.Lost = true
			t.finish()
		}
	case mmdvm.RXCallEnd:
		t.finish()
	}
}

// Tick ends a call that has gone silent. Call it from a timer.
func (t *Tracker) Tick(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur != nil && now.Sub(t.cur.last) > CallTimeout {
		t.finish()
	}
	t.trim(now)
}

func (t *Tracker) trim(now time.Time) {
	i := 0
	for i < len(t.roll) && now.Sub(t.roll[i].t) > RollingWindow {
		i++
	}
	t.roll = t.roll[i:]
}

// finish closes the current call. The lock is held.
func (t *Tracker) finish() {
	c := t.cur
	if c == nil {
		return
	}
	t.cur = nil
	if c.Bursts == 0 {
		return
	}
	c.Duration = time.Duration(c.Bursts) * t.mode.Frame
	r := c.CallResult
	t.last = &r
	t.history = append(t.history, r)
	if len(t.history) > 50 {
		t.history = t.history[1:]
	}
	select {
	case t.calls <- r:
	default:
		select {
		case <-t.calls:
		default:
		}
		select {
		case t.calls <- r:
		default:
		}
	}
}

// Snapshot is what the display shows.
type Snapshot struct {
	Offset int
	Frames uint64
	Lost   uint64
	// Live is the call in progress, if any.
	Live *CallResult
	// Rolling is the BER over the last second, when RollingOK.
	Rolling   float64
	RollingOK bool
	Last      *CallResult
}

// Snapshot returns the state at now.
func (t *Tracker) Snapshot(now time.Time) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trim(now)
	s := Snapshot{Offset: t.offset, Frames: t.frames, Lost: t.lost}
	if t.cur != nil {
		c := t.cur.CallResult
		c.Duration = time.Duration(c.Bursts) * t.mode.Frame
		s.Live = &c
	}
	errs, bits := 0, 0
	for _, p := range t.roll {
		errs, bits = errs+p.errs, bits+p.bits
	}
	s.Rolling, s.RollingOK = ratio(errs, bits)
	if t.last != nil {
		l := *t.last
		s.Last = &l
	}
	return s
}

// History returns the last finished calls, oldest first.
func (t *Tracker) History() []CallResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]CallResult(nil), t.history...)
}

// Percent formats a BER fraction as "3.2%".
func Percent(f float64) string {
	if math.IsNaN(f) {
		return "-"
	}
	return fmtPct(f)
}
