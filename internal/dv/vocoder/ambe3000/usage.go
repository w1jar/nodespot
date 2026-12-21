package ambe3000

import (
	"encoding/hex"
	"fmt"
	"math"
	"sync"
	"time"
)

// Logging for people testing a chip the developers do not have: a line
// per call, a line per kind of problem as it happens (at most one every
// problemEvery, with a count), and with the node's -debug flag every rate
// change and every problem with its timings. Nothing per frame at Info.

const (
	// callIdle ends a call for the summary: the chip unused this long.
	callIdle = 2 * time.Second
	// problemEvery is the least gap between two Info lines of one kind of
	// problem; the line counts the ones in between.
	problemEvery = 10 * time.Second
)

// usage counts what the chip was asked since the last summary.
type usage struct {
	mu       sync.Mutex
	idle     time.Duration // callIdle; tests set it
	every    time.Duration // problemEvery; tests set it
	where    string
	last     time.Time // the last use
	timer    *time.Timer
	encodes  int
	decodes  int
	timeouts int
	damaged  int
	late     int
	rates    int
	ansN     int
	ansSum   time.Duration
	ansMax   time.Duration
	problems map[string]*throttle
}

type throttle struct {
	last time.Time
	held int // since the last line
}

func (c *Client) debugf(msg string, args ...any) {
	if c.Debug != nil {
		c.Debug(msg, args...)
	}
}

// used (u.mu held) marks a use of the chip at where, and arms the summary.
func (c *Client) used(where string) {
	u := &c.use
	u.last = time.Now()
	u.where = where
	if u.timer == nil {
		u.timer = time.AfterFunc(u.idleFor(), c.useIdle)
	}
}

func (u *usage) idleFor() time.Duration {
	if u.idle > 0 {
		return u.idle
	}
	return callIdle
}

// answered counts a frame the chip coded: an encode (enc) or a decode, and
// how long its answer took.
func (c *Client) answered(where string, enc bool, took time.Duration) {
	u := &c.use
	u.mu.Lock()
	defer u.mu.Unlock()
	c.used(where)
	if enc {
		u.encodes++
	} else {
		u.decodes++
	}
	u.ansN++
	u.ansSum += took
	u.ansMax = max(u.ansMax, took)
}

// rateChanged counts a rate change the chip took.
func (c *Client) rateChanged(where string, r rate, took time.Duration) {
	u := &c.use
	u.mu.Lock()
	c.used(where)
	u.rates++
	u.mu.Unlock()
	c.debugf("AMBE vocoder rate change", "rate", r.String(), "took_ms", ms(took), "at", where)
}

// Problems, by kind.
const (
	probTimeout = "AMBE vocoder answer timed out"
	probDamaged = "AMBE vocoder answer damaged"
	probLate    = "AMBE vocoder late or stray answer"
)

// problem logs a problem of kind msg: at Info at most once every
// problemEvery with the count since the last line, at Debug every time.
func (c *Client) problem(where, msg string, args ...any) {
	u := &c.use
	u.mu.Lock()
	c.used(where)
	switch msg {
	case probTimeout:
		u.timeouts++
	case probDamaged:
		u.damaged++
	case probLate:
		u.late++
	}
	if u.problems == nil {
		u.problems = map[string]*throttle{}
	}
	t := u.problems[msg]
	if t == nil {
		t = &throttle{}
		u.problems[msg] = t
	}
	t.held++
	every := u.every
	if every <= 0 {
		every = problemEvery
	}
	now := time.Now()
	var count int
	if t.last.IsZero() || now.Sub(t.last) >= every {
		count, t.held, t.last = t.held, 0, now
	}
	u.mu.Unlock()
	args = append(args, "at", where)
	c.debugf(msg, args...)
	if count > 0 {
		c.logf(msg, append([]any{"count", count, "per", every.String()}, args...)...)
	}
}

// useIdle runs callIdle after a use: it writes the summary once the chip
// has been idle that long, or waits again.
func (c *Client) useIdle() {
	u := &c.use
	u.mu.Lock()
	if left := u.idleFor() - time.Since(u.last); left > 0 {
		u.timer = time.AfterFunc(left, c.useIdle)
		u.mu.Unlock()
		return
	}
	u.timer = nil
	args := c.summaryLocked()
	u.mu.Unlock()
	if args != nil {
		c.logf("AMBE vocoder call summary", args...)
	}
}

// flushUse writes the summary of what was used and not reported (Close).
func (c *Client) flushUse() {
	u := &c.use
	u.mu.Lock()
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	args := c.summaryLocked()
	u.mu.Unlock()
	if args != nil {
		c.logf("AMBE vocoder call summary", args...)
	}
}

// summaryLocked (u.mu held) is the summary's fields, and starts the count
// again; nil when nothing was used.
func (c *Client) summaryLocked() []any {
	u := &c.use
	if u.encodes+u.decodes+u.timeouts+u.damaged+u.late+u.rates == 0 {
		return nil
	}
	var avg time.Duration
	if u.ansN > 0 {
		avg = u.ansSum / time.Duration(u.ansN)
	}
	args := []any{
		"encodes", u.encodes, "decodes", u.decodes, "timeouts", u.timeouts,
		"damaged", u.damaged, "late", u.late,
		"answer_avg_ms", ms(avg), "answer_max_ms", ms(u.ansMax),
		"rate_switches", u.rates, "at", u.where,
	}
	u.encodes, u.decodes, u.timeouts, u.damaged, u.late, u.rates = 0, 0, 0, 0, 0, 0
	u.ansN, u.ansSum, u.ansMax = 0, 0, 0
	return args
}

// ms is d in milliseconds, to a tenth.
func ms(d time.Duration) float64 {
	return math.Round(float64(d)/float64(time.Millisecond)*10) / 10
}

// hexHead is the first bytes of packet p in hex, for a log line: its start
// byte, length and type.
func hexHead(p []byte) string {
	if len(p) > 8 {
		p = p[:8]
	}
	return hex.EncodeToString(p)
}

// transport is how the chip is reached, for the startup line.
func transport(cfg Config) string {
	if cfg.Device != "" {
		return fmt.Sprintf("serial %s at %d baud", cfg.Device, cfg.Baud)
	}
	return "UDP " + cfg.Server
}
