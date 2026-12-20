package ambe3000

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

const (
	// DefaultTimeout is how long a frame may take: the chip answers in a few
	// milliseconds, the serial line takes about 7 ms for a speech packet at
	// 460800 baud (14 at 230400).
	DefaultTimeout = 100 * time.Millisecond
	// DefaultBaud is the ThumbDV's speed; some sticks run at 230400. 115200
	// is too slow: a speech packet would take 28 ms of a 20 ms frame.
	DefaultBaud = 460800
	// DefaultPort is AMBEserver's UDP port.
	DefaultPort = "2460"

	// resetWait is how long the chip may take to answer a reset with ready;
	// controlWait any other control packet.
	resetWait   = 1500 * time.Millisecond
	controlWait = 500 * time.Millisecond
	// reopenAfter consecutive failed frames close the link; the next frame
	// opens it again and resets the chip.
	reopenAfter = 5
	// downBackoff is the first gap between attempts to open the link while
	// the vocoder is down; it doubles with each attempt, up to recoverMax,
	// until a frame works again.
	downBackoff = time.Second
	// recoverMax is the longest gap between attempts while the vocoder is
	// down.
	recoverMax = 10 * time.Second
	// recoverPoll is how often recover looks whether an attempt has ended.
	recoverPoll = 250 * time.Millisecond
	// syncZeros, sent to a stick before its reset, is longer than the
	// longest packet.
	syncZeros = 350
)

// ErrDown is returned (with silence) while the vocoder is down: the chip
// could not be opened or set up, or stopped answering.
var ErrDown = errors.New("ambe3000: the AMBE vocoder is down")

// ErrStarting is returned (with silence) while the link is being opened and
// the chip set up, in the background.
var ErrStarting = errors.New("ambe3000: the AMBE vocoder is starting")

var errClosed = errors.New("ambe3000: link closed")

// Config says where the chip is: Device (a serial port, such as
// /dev/ttyUSB0) at Baud, or Server, an AMBEserver's host:port (the port
// defaults to 2460). Exactly one of Device and Server is set.
type Config struct {
	Device  string
	Baud    int
	Server  string
	Timeout time.Duration
}

// Where is the chip's place for logs and the UI: the device or the server.
func (c Config) Where() string {
	if c.Device != "" {
		return c.Device
	}
	return c.Server
}

// Normalized is c with the defaults filled in (the timeout, the baud, the
// server's port).
func (c Config) Normalized() Config {
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	if c.Device != "" && c.Baud == 0 {
		c.Baud = DefaultBaud
	}
	if c.Server != "" {
		if _, _, err := net.SplitHostPort(c.Server); err != nil {
			c.Server = net.JoinHostPort(strings.Trim(c.Server, "[]"), DefaultPort)
		}
	}
	return c
}

// Info is what the chip says about itself after a reset.
type Info struct {
	ProdID  string
	Version string
}

// Client is a vocoder.AMBE on an AMBE-3000. It opens the link and sets the
// chip up on first use, and again after it failed.
type Client struct {
	// OnChange, if set before first use, is called when the down state
	// flips (from a request's goroutine or the one opening the link).
	OnChange func(down bool)
	// Log, if set before first use, gets one line per link change (opened
	// with the chip's product ID, failed, closed), a summary per call and
	// the problems as they happen, at most one line of a kind every
	// problemEvery (usage.go).
	Log func(msg string, args ...any)
	// Debug, if set before first use, gets every rate change and every
	// problem, with its timings: for a node run with -debug.
	Debug func(msg string, args ...any)

	mu         sync.Mutex // guards cfg, cur, opening, gen, lastTry, info, tries, lastErr, closed, recovering, quit
	cfg        Config
	cur        *session
	opening    bool
	gen        int // changed by Reconfigure and Close: an open under an older one is dropped
	lastTry    time.Time
	info       Info
	tries      int           // open attempts finished
	lastErr    error         // why the last one failed
	closed     bool          // Close was called: nothing is opened again
	recovering bool          // recover runs
	quit       chan struct{} // closed by Close: recover stops

	enc sync.Mutex // one encode in flight
	dec sync.Mutex // one decode in flight
	// rmu is the chip's rate: a frame holds it for reading while it is in
	// flight at the session's rate; a rate change holds it for writing, so
	// it waits for the frames at the old rate and none starts meanwhile.
	rmu sync.RWMutex

	// testGap, set by tests, runs between a frame's rate check and its send.
	testGap func()
	// testStarting, set by tests, runs in WaitReady after the link was not
	// ready, before it looks at how the opening went.
	testStarting func()

	frames   atomic.Uint64
	timeouts atomic.Uint64
	down     atomic.Bool
	// consec counts the frames failed since the last one that worked; a
	// reset does not clear it, only a frame does.
	consec atomic.Int64
	// gap is the gap between attempts to open the link while down (0 is
	// downBackoff); a frame that works clears it.
	gap atomic.Int64

	use usage // for the logs: what the chip did since the last summary
}

// New returns a client for the chip cfg names. Nothing is opened yet.
func New(cfg Config) *Client { return &Client{cfg: cfg.Normalized()} }

// Start opens the link and sets the chip up in the background, if it is not
// open or opening, so the first call does not wait for the reset.
func (c *Client) Start() { _, _ = c.session() }

// Config is the client's configuration.
func (c *Client) Config() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// DStarRefused is the error a D-Star frame would get at once, without
// asking the chip, because the chip refused the D-Star rate on the open
// link (vocoder.ErrUnsupported); nil otherwise (no link, or not refused).
// It only looks: it opens nothing and sends nothing.
func (c *Client) DStarRefused() error {
	c.mu.Lock()
	s := c.cur
	c.mu.Unlock()
	if s != nil && s.refuses(rateIsDStar) {
		return unsupported(rateIsDStar)
	}
	return nil
}

// Info is what the chip said at the last reset (empty before one).
func (c *Client) Info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// Reconfigure changes the chip's place and the timeout (a settings change).
// A changed place closes the link; the next frame opens the new one.
func (c *Client) Reconfigure(cfg Config) {
	cfg = cfg.Normalized()
	c.mu.Lock()
	moved := cfg.Device != c.cfg.Device || cfg.Baud != c.cfg.Baud || cfg.Server != c.cfg.Server
	c.cfg = cfg
	s := c.cur
	if moved {
		c.cur = nil
		c.info = Info{}
		c.gen++
		c.lastTry = time.Time{}
		c.gap.Store(0)
	}
	c.mu.Unlock()
	if moved && s != nil {
		s.close()
	}
}

// Close closes the link for good: every request after it fails.
func (c *Client) Close() error {
	c.mu.Lock()
	s := c.cur
	c.cur = nil
	c.gen++
	if !c.closed && c.quit != nil {
		close(c.quit)
	}
	c.closed = true
	c.mu.Unlock()
	if s != nil {
		s.close()
	}
	c.flushUse()
	return nil
}

// WaitReady opens the link and sets the chip up if needed, and waits until
// it is ready, an attempt to open it failed (the error) or ctx ends.
func (c *Client) WaitReady(ctx context.Context) error {
	c.mu.Lock()
	start := c.tries
	c.mu.Unlock()
	for {
		_, err := c.session()
		if err == nil {
			return nil
		}
		if errors.Is(err, errClosed) {
			return err
		}
		if c.testStarting != nil {
			c.testStarting()
		}
		// The link, the attempts and their error are read together: an
		// open that worked since session answered is ready, not down.
		c.mu.Lock()
		cur, tries, opening, lastErr := c.cur, c.tries, c.opening, c.lastErr
		c.mu.Unlock()
		if cur != nil {
			return nil
		}
		if tries > start && !opening && lastErr != nil {
			return fmt.Errorf("%w: %v", ErrDown, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Stats returns the counters.
func (c *Client) Stats() vocoder.Stats {
	return vocoder.Stats{Frames: c.frames.Load(), Timeouts: c.timeouts.Load(), Down: c.down.Load()}
}

// Encode converts PCM to an AMBE+2 frame. On a timeout it returns
// vocoder.SilenceAMBE and a nil error (the timeout is counted in Stats), as
// the software vocoder's client does; EncodeChecked tells that silence from
// a coded frame.
func (c *Client) Encode(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	f, _, err := c.EncodeChecked(ctx, pcm)
	if errors.Is(err, vocoder.ErrTimeout) {
		err = nil
	}
	return f, err
}

// EncodeChecked is Encode that also reports whether the chip coded the frame
// (vocoder.CheckedAMBE): coded is false, with vocoder.SilenceAMBE, for a
// frame it did not code, and the error is vocoder.ErrTimeout when it did not
// answer in time.
func (c *Client) EncodeChecked(ctx context.Context, pcm *[vocoder.PCMSamples]int16) (f [vocoder.AMBEBytes]byte, coded bool, err error) {
	c.enc.Lock()
	defer c.enc.Unlock()
	var f72 [9]byte
	err = c.roundTrip(ctx, rateIsDMR, typeChannel, speechPacket(pcm), func(p []byte) (err error) {
		f72, err = parseChannel(p)
		return err
	})
	if err != nil {
		if errors.Is(err, errTimeout) {
			err = vocoder.ErrTimeout
		}
		return vocoder.SilenceAMBE, false, err
	}
	f, _ = dmr.DecodeAMBE(f72)
	return f, true, nil
}

// RecoversItself implements vocoder.SelfRecovering: while down the client
// reopens its link in the background (recover), and a frame that works
// clears Down.
func (c *Client) RecoversItself() {}

var (
	_ vocoder.AMBE           = (*Client)(nil)
	_ vocoder.DStar          = (*Client)(nil)
	_ vocoder.CheckedAMBE    = (*Client)(nil)
	_ vocoder.SelfRecovering = (*Client)(nil)
)

// Decode converts an AMBE+2 frame to PCM. On a timeout it returns silence
// and vocoder.ErrTimeout (counted in Stats).
func (c *Client) Decode(ctx context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	c.dec.Lock()
	defer c.dec.Unlock()
	f72 := [9]byte(dmr.EncodeAMBE(dmr.AMBE(f)))
	return c.decode(ctx, rateIsDMR, &f72)
}

// decode converts f72 at rate r to PCM (Decode, DecodeDStar).
func (c *Client) decode(ctx context.Context, r rate, f72 *[9]byte) ([vocoder.PCMSamples]int16, error) {
	var pcm [vocoder.PCMSamples]int16
	err := c.roundTrip(ctx, r, typeSpeech, channelPacket(f72), func(p []byte) (err error) {
		pcm, err = parseSpeech(p)
		return err
	})
	if err != nil {
		if errors.Is(err, errTimeout) {
			err = vocoder.ErrTimeout
		}
		return [vocoder.PCMSamples]int16{}, err
	}
	return pcm, nil
}

// EncodeDStar converts PCM to a D-Star AMBE frame (vocoder.DStar), with the
// chip at the D-Star rate. On a timeout it returns a zero frame and
// vocoder.ErrTimeout (counted in Stats).
func (c *Client) EncodeDStar(ctx context.Context, pcm *[vocoder.PCMSamples]int16) ([vocoder.DStarBytes]byte, error) {
	c.enc.Lock()
	defer c.enc.Unlock()
	var f [vocoder.DStarBytes]byte
	err := c.roundTrip(ctx, rateIsDStar, typeChannel, speechPacket(pcm), func(p []byte) (err error) {
		f, err = parseChannel(p)
		return err
	})
	if err != nil {
		if errors.Is(err, errTimeout) {
			err = vocoder.ErrTimeout
		}
		return [vocoder.DStarBytes]byte{}, err
	}
	return f, nil
}

// DecodeDStar converts a D-Star AMBE frame to PCM (vocoder.DStar), with the
// chip at the D-Star rate. On a timeout it returns silence and
// vocoder.ErrTimeout (counted in Stats).
func (c *Client) DecodeDStar(ctx context.Context, f [vocoder.DStarBytes]byte) ([vocoder.PCMSamples]int16, error) {
	c.dec.Lock()
	defer c.dec.Unlock()
	return c.decode(ctx, rateIsDStar, &f)
}

var errTimeout = errors.New("ambe3000: no answer in time")

// errRefused is a rate change the chip answered with an error status.
var errRefused = errors.New("the chip refused it")

// unsupported is the error of a frame at rate r, which the chip refused.
func unsupported(r rate) error {
	return fmt.Errorf("%w (the %s rate)", vocoder.ErrUnsupported, r)
}

// sessionAt is the open link with the chip at rate r, switching the rate
// first when it is another; unlock ends the frame's hold on the rate.
func (c *Client) sessionAt(r rate) (s *session, unlock func(), err error) {
	for {
		c.rmu.RLock()
		s, err = c.session()
		if err != nil {
			c.rmu.RUnlock()
			return nil, nil, err
		}
		if rate(s.rate.Load()) == r {
			return s, c.rmu.RUnlock, nil
		}
		c.rmu.RUnlock()
		if s.refuses(r) {
			return nil, nil, unsupported(r)
		}
		c.rmu.Lock()
		if s.refuses(r) {
			// Another frame asked meanwhile and the chip refused: the rate
			// is asked once per link, however many frames wait for it.
			c.rmu.Unlock()
			return nil, nil, unsupported(r)
		}
		asked := time.Now()
		err = s.setRate(r)
		took := time.Since(asked)
		if err == nil {
			c.rateChanged(s.where, r, took)
			if r == rateIsDStar && s.tookDStar.CompareAndSwap(false, true) {
				c.logf("AMBE vocoder takes the D-Star rate", "at", s.where, "took_ms", ms(took))
			}
		} else {
			c.debugf("AMBE vocoder rate change failed", "rate", r.String(), "took_ms", ms(took), "at", s.where, "err", err)
		}
		if err != nil && !errors.Is(err, errRefused) {
			// No answer (or no link): the chip may have taken the rate or
			// not, and its answer may still come. Every rate change is
			// answered the same way (field 0x0A, status 0), so a late
			// answer would confirm the next change, whatever the chip did
			// with it. The link is dropped while no frame uses it (rmu is
			// held): the next frame opens a new one, whose reset puts the
			// chip at a known rate, and the late answer goes to the old
			// link (or, on a serial port, comes before the reset's own).
			c.drop(s, err)
		}
		// A chip that refuses the D-Star rate does not code D-Star: not a
		// failure of the link (no reset, no down), and not asked again on
		// this link, so every frame of a D-Star call fails at once
		// (vocoder.ErrUnsupported) while DMR frames go on. A new link (a
		// reset) asks once more. The refusal is noted before rmu is let go,
		// so a frame waiting for it finds it (above) and does not ask again.
		news := errors.Is(err, errRefused) && r != rateIsDMR && s.refused(r)
		c.rmu.Unlock()
		if errors.Is(err, errRefused) && r != rateIsDMR {
			if news {
				c.logf("AMBE vocoder refuses the rate; it is not used for it", "rate", r.String(), "at", s.where, "err", err)
			}
			return nil, nil, fmt.Errorf("%w: %w", unsupported(r), err)
		}
		if errors.Is(err, errRefused) {
			// The DMR rate, which the chip took when the link opened: a
			// chip that refuses it now is not working, and a reset puts it
			// right.
			c.failedOn(s)
			return nil, nil, err
		}
		if err != nil {
			c.failed()
			return nil, nil, err
		}
		// Look again: the link may have been reopened (at the DMR rate)
		// meanwhile.
	}
}

// roundTrip sends req with the chip at rate r, waits for the packet of type
// want that answers it and hands it to take, which reads it. Only an answer
// take reads is a frame that worked: one it cannot read (damaged: the
// parity, the length) fails like one that never came, so damage that goes
// on reopens the link and puts the vocoder down. A failure is counted.
func (c *Client) roundTrip(ctx context.Context, r rate, want byte, req []byte, take func([]byte) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, unlock, err := c.sessionAt(r)
	if err != nil {
		return err
	}
	defer unlock()
	if c.testGap != nil {
		c.testGap()
	}
	w := s.waiter(want)
	switch w.ready() {
	case answerDue:
		// An earlier request's answer may still come: this one is not sent,
		// lest that answer be taken for its own. Not a failure of the link.
		c.timeouts.Add(1)
		c.problem(s.where, probTimeout, "kind", kindOf(want), "why", "an earlier answer is still owed; not sent")
		return errTimeout
	case answerOverdue:
		// Lost, or later still: the link is reopened, with a reset, and the
		// answer can come only on the old one.
		c.timeouts.Add(1)
		c.reopen(s, "AMBE vocoder answer lost, reopening")
		return errTimeout
	}
	sent := time.Now()
	if err := s.l.write(req); err != nil {
		c.debugf("AMBE vocoder write failed", "kind", kindOf(want), "at", s.where, "err", err)
		c.failedOn(s)
		return err
	}
	c.mu.Lock()
	timeout := c.cfg.Timeout
	c.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case p := <-w.ch:
		took := time.Since(sent)
		if err := take(p); err != nil {
			c.problem(s.where, probDamaged, "kind", kindOf(want), "head", hexHead(p), "len", len(p), "after_ms", ms(took), "err", err)
			c.failedOn(s)
			return err
		}
		c.answered(s.where, want == typeChannel, took)
		s.fails.Store(0)
		c.frames.Add(1)
		c.consec.Store(0)
		c.gap.Store(0)
		if c.down.CompareAndSwap(true, false) && c.OnChange != nil {
			c.OnChange(false)
		}
		return nil
	case <-t.C:
		w.giveUp()
		c.problem(s.where, probTimeout, "kind", kindOf(want), "waited_ms", ms(timeout))
		c.failedOn(s)
		return errTimeout
	case <-ctx.Done():
		w.giveUp()
		return ctx.Err()
	case <-s.done:
		c.failedOn(s)
		return errClosed
	}
}

// nextGap is the gap before the next attempt to open the link while down.
func (c *Client) nextGap() time.Duration {
	g := time.Duration(c.gap.Load())
	if g <= 0 {
		g = downBackoff
	}
	return g
}

// tried (mu held, down) doubles the gap after an attempt starts.
func (c *Client) tried() {
	c.gap.Store(int64(min(2*c.nextGap(), recoverMax)))
}

// watch waits for s's reader to stop. A link that ends on its own (a stick
// pulled out) puts the vocoder down at once, idle or not; the next frame
// opens it again. A link the client closed is no longer current: nothing to do.
func (c *Client) watch(s *session) {
	<-s.done
	c.mu.Lock()
	lost := c.cur == s
	if lost {
		c.cur = nil
		c.lastTry = time.Now()
		c.lastErr = fmt.Errorf("link lost: %w", s.err)
	}
	c.mu.Unlock()
	if !lost {
		return
	}
	s.close()
	c.logf("AMBE vocoder link lost", "at", s.where, "err", s.err)
	c.setDown()
}

// failed counts a failed frame.
func (c *Client) failed() {
	c.timeouts.Add(1)
	if c.consec.Add(1) >= vocoder.DownAfter {
		c.setDown()
	}
}

// setDown puts the vocoder down, and starts recover.
func (c *Client) setDown() {
	if c.down.CompareAndSwap(false, true) && c.OnChange != nil {
		c.OnChange(true)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.recovering || c.closed {
		return
	}
	if c.quit == nil {
		c.quit = make(chan struct{})
	}
	c.recovering = true
	go c.recover(c.quit)
}

// recover tries to open the link and reset the chip while the vocoder is
// down, until it is up again or the client is closed: an attempt starts a
// gap (nextGap) after the last one ended. Without it only a frame would try (session), and a node whose
// only use of the chip is a browser's PTT, refused while the vocoder is
// down, would not see the chip come back. An open link whose frames keep
// failing (down, and still current) is closed first: the reset of a new one
// is the test.
func (c *Client) recover(quit chan struct{}) {
	t := time.NewTimer(c.nextGap())
	defer t.Stop()
	for {
		select {
		case <-quit:
			return
		case <-t.C:
		}
		c.mu.Lock()
		if c.closed || !c.down.Load() {
			c.recovering = false
			c.mu.Unlock()
			return
		}
		next := time.Until(c.lastTry.Add(c.nextGap()))
		var stale *session
		switch {
		case c.opening:
			next = recoverPoll // look again once it may have ended
		case next <= 0:
			stale, c.cur = c.cur, nil
			c.opening = true
			c.lastTry = time.Now()
			go c.openBackground(c.cfg, c.gen)
			c.tried()
			next = recoverPoll
		}
		c.mu.Unlock()
		if stale != nil {
			stale.close()
		}
		t.Reset(next)
	}
}

// failedOn counts a failed frame on s and closes s after reopenAfter in a
// row, so the next frame starts again from a reset.
func (c *Client) failedOn(s *session) {
	c.failed()
	if s.fails.Add(1) < reopenAfter {
		return
	}
	c.mu.Lock()
	if c.cur == s {
		c.cur = nil
	}
	c.mu.Unlock()
	s.close()
	c.logf("AMBE vocoder not answering, reopening", "at", s.where)
}

// drop closes s at once, so the next frame opens the link again.
func (c *Client) drop(s *session, why error) {
	c.mu.Lock()
	if c.cur == s {
		c.cur = nil
	}
	c.mu.Unlock()
	s.close()
	c.logf("AMBE vocoder rate change not answered, reopening", "at", s.where, "err", why)
}

// reopen closes s, if it is still the link, and starts opening a new one at
// once, so the frames after it wait only for the reset.
func (c *Client) reopen(s *session, msg string) {
	c.mu.Lock()
	cur := c.cur == s
	if cur {
		c.cur = nil
	}
	c.mu.Unlock()
	if !cur {
		return
	}
	s.close()
	c.logf(msg, "at", s.where)
	c.Start()
}

func (c *Client) logf(msg string, args ...any) {
	if c.Log != nil {
		c.Log(msg, args...)
	}
}

// session is the open link. With none it starts opening one in the
// background (while down, not before nextGap) and answers ErrStarting, or
// ErrDown while down: a frame never waits for a reset.
func (c *Client) session() (*session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil {
		return c.cur, nil
	}
	if c.closed {
		return nil, errClosed
	}
	down := c.down.Load()
	if !c.opening && (!down || time.Since(c.lastTry) >= c.nextGap()) {
		c.opening = true
		c.lastTry = time.Now()
		if down {
			c.tried()
		}
		go c.openBackground(c.cfg, c.gen)
	}
	if down {
		return nil, ErrDown
	}
	return nil, ErrStarting
}

// openBackground opens the link of cfg and sets the chip up; a failure puts
// the vocoder down.
func (c *Client) openBackground(cfg Config, gen int) {
	s, info, err := open(cfg, func(why string, p []byte) {
		c.problem(cfg.Where(), probLate, "why", why, "head", hexHead(p), "len", len(p))
	})
	c.mu.Lock()
	stale := gen != c.gen
	c.opening = false
	c.lastTry = time.Now() // the backoff runs from the end of an attempt
	prev := c.lastErr
	if !stale {
		c.tries++
		c.lastErr = err
		if err == nil {
			c.cur, c.info = s, info
		}
	}
	c.mu.Unlock()
	switch {
	case stale:
		if s != nil {
			s.close()
		}
	case err != nil:
		// recover tries again every few seconds while the chip is missing:
		// one line until something changes.
		if prev == nil || prev.Error() != err.Error() {
			c.logf("AMBE vocoder failed to start", "at", cfg.Where(), "err", err)
		}
		c.setDown()
	default:
		go c.watch(s)
		c.logf("AMBE vocoder ready", "at", cfg.Where(), "transport", transport(cfg), "chip", info.ProdID, "version", info.Version, "reset_ms", ms(s.resetTook))
		// Up, so that a frame (a PTT refused while down among them) tries
		// the chip; the failed frames are not forgotten until one works,
		// so a chip that answers its reset but keeps failing frames goes
		// down again at the next failure, and is reset no faster than
		// nextGap allows.
		if c.down.CompareAndSwap(true, false) && c.OnChange != nil {
			c.OnChange(false)
		}
	}
}

// waiter is where the reader puts the answers of one kind. The chip's
// packets carry no request number, so an answer is known only by its kind,
// and a DMR and a D-Star encode (or decode) are answered alike. When a
// request gives up waiting (its timeout, or its caller's context), its
// answer is owed: no other request of that kind goes out until it comes,
// and is thrown away. Meanwhile the requests of that kind fail at once
// (ready), so nothing that comes can be taken for theirs. An answer still
// owed lateFor after the request gave up may be lost (a dropped datagram)
// or only later still, which cannot be told apart: the link is no longer
// used (ready answers lost, and roundTrip reopens it), so that the answer,
// if it ever comes, comes on the closed link (UDP: the old socket) or, on
// a serial port, before the new link's reset is answered (the chip answers
// in order), and is thrown away. Either way it is never taken for another
// request's.
type waiter struct {
	ch    chan []byte
	stray func(why string, p []byte) // an answer thrown away, for the logs; set before the reader starts
	mu    sync.Mutex
	owed  bool      // a request gave up: its answer may still come
	until time.Time // when the owed answer is taken as lost
}

// lateFor is how long an abandoned request's answer is waited for.
const lateFor = 250 * time.Millisecond

// put is the reader's: the answer goes to the request waiting for it, or is
// thrown away when it is the one a request gave up on.
func (w *waiter) put(p []byte) {
	why := w.putLocked(p)
	if why != "" && w.stray != nil {
		w.stray(why, p)
	}
}

// putLocked is put's work; it says why an answer was thrown away ("" when
// it was not).
func (w *waiter) putLocked(p []byte) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.owed {
		w.owed = false
		return "the answer of a request that gave up"
	}
	select {
	case w.ch <- p:
		return ""
	default: // nobody waits (an answer to nothing): drop it
		return "an answer nobody waits for"
	}
}

// giveUp is a request's that stops waiting: an answer already there is
// dropped, else the next one to come is owed (until lateFor).
func (w *waiter) giveUp() {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.ch:
	default:
		w.owed, w.until = true, time.Now().Add(lateFor)
	}
}

// readiness is whether a request may go out on a link (waiter.ready).
type readiness int

const (
	goAhead       readiness = iota
	answerDue               // an answer is owed: wait
	answerOverdue           // owed for lateFor: the link must not be used again
)

// ready reports whether a request of w's kind may go out now: not while an
// answer is owed, and never again on this link once it is overdue. It drops
// an answer nobody asked for.
func (w *waiter) ready() readiness {
	var stray [][]byte
	defer func() {
		if w.stray != nil {
			for _, p := range stray {
				w.stray("an answer to nothing", p)
			}
		}
	}()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.owed {
		if time.Now().Before(w.until) {
			return answerDue
		}
		return answerOverdue
	}
	for {
		select {
		case p := <-w.ch:
			stray = append(stray, p)
		default:
			return goAhead
		}
	}
}

// session is one open link with its reader.
type session struct {
	l     link
	where string
	ctl   waiter
	chn   waiter // answers to encodes (channel packets)
	spc   waiter // answers to decodes (speech packets)
	fails atomic.Int32
	rate  atomic.Int32  // the chip's rate (a rate); changed under Client.rmu
	nope  atomic.Uint32 // the rates the chip refused on this link (a bit per rate)
	// tookDStar is whether the chip took the D-Star rate on this link (for
	// the one log line that says so).
	tookDStar atomic.Bool
	resetTook time.Duration // how long the chip took to answer its reset
	done      chan struct{} // closed when the reader stops
	err       error         // why the reader stopped; read after done
	once      sync.Once
}

// refuses reports whether the chip refused rate r on this link.
func (s *session) refuses(r rate) bool { return s.nope.Load()&(1<<uint(r)) != 0 }

// refused notes that the chip refused rate r on this link; it reports
// whether that is news.
func (s *session) refused(r rate) bool {
	bit := uint32(1) << uint(r)
	return s.nope.Or(bit)&bit == 0
}

func (s *session) waiter(typ byte) *waiter {
	switch typ {
	case typeChannel:
		return &s.chn
	case typeSpeech:
		return &s.spc
	}
	return &s.ctl
}

// open opens the link of cfg, starts its reader and sets the chip up:
// reset, product ID, version, the DMR rate (D-Star frames switch it).
// stray, if not nil, is told of every encode or decode answer thrown away.
func open(cfg Config, stray func(why string, p []byte)) (*session, Info, error) {
	var l link
	var err error
	if cfg.Device != "" {
		l, err = openSerial(cfg.Device, cfg.Baud)
	} else if cfg.Server != "" {
		l, err = dialUDP(cfg.Server)
	} else {
		err = errors.New("no AMBE device or server set")
	}
	if err != nil {
		return nil, Info{}, err
	}
	s := &session{l: l, where: cfg.Where(), done: make(chan struct{})}
	for _, w := range []*waiter{&s.ctl, &s.chn, &s.spc} {
		w.ch = make(chan []byte, 4)
	}
	s.chn.stray, s.spc.stray = stray, stray
	go s.read()
	if cfg.Device != "" {
		// A stick left mid-packet by an earlier run reads the reset as the
		// rest of that packet: zeros finish it first (the chip skips zeros
		// between packets).
		if err := l.write(make([]byte, syncZeros)); err != nil {
			s.close()
			return nil, Info{}, err
		}
	}
	info, err := s.setup()
	if err != nil {
		s.close()
		return nil, Info{}, err
	}
	return s, info, nil
}

func (s *session) setup() (Info, error) {
	var info Info
	asked := time.Now()
	if _, err := s.control(resetWait, fieldReady, fieldReset); err != nil {
		return info, fmt.Errorf("reset: %w", err)
	}
	s.resetTook = time.Since(asked)
	if b, err := s.control(controlWait, fieldProdID, fieldProdID); err == nil {
		info.ProdID = cstring(b)
	}
	if b, err := s.control(controlWait, fieldVersion, fieldVersion); err == nil {
		info.Version = cstring(b)
	}
	s.rate.Store(-1) // none yet
	return info, s.setRate(rateIsDMR)
}

// setRate sets the chip's rate to r, unless it is r already. A chip that
// fails to change it keeps no rate it could be trusted with, so the session
// keeps none either: after a refusal (errRefused) the next frame tries
// again; after no answer the caller drops the session (sessionAt), since
// a late answer cannot be told from the next one.
func (s *session) setRate(r rate) error {
	if rate(s.rate.Load()) == r {
		return nil
	}
	s.rate.Store(-1)
	b, err := s.control(controlWait, fieldRateP, append([]byte{fieldRateP}, r.payload()...)...)
	if err != nil {
		return fmt.Errorf("set the %s rate: %w", r, err)
	}
	if len(b) < 1 || b[0] != 0 {
		return fmt.Errorf("set the %s rate: %w (%x)", r, errRefused, b)
	}
	s.rate.Store(int32(r))
	return nil
}

// control sends a control packet and waits for the control packet that
// starts with field want; it returns that field's data.
func (s *session) control(wait time.Duration, want byte, body ...byte) ([]byte, error) {
	for len(s.ctl.ch) > 0 {
		<-s.ctl.ch
	}
	if err := s.l.write(controlPacket(body...)); err != nil {
		return nil, err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case p := <-s.ctl.ch:
			b, err := payload(p)
			if err != nil || len(b) == 0 || b[0] != want {
				continue // another control packet (a ready after a reset): not ours
			}
			return b[1:], nil
		case <-t.C:
			return nil, errTimeout
		case <-s.done:
			return nil, errClosed
		}
	}
}

// read hands the link's packets to their waiters until the link closes.
func (s *session) read() {
	defer close(s.done)
	var sp splitter
	buf := make([]byte, 2048)
	for {
		n, err := s.l.read(buf)
		if err != nil {
			s.err = err
			return
		}
		if n == 0 {
			continue
		}
		for _, p := range sp.feed(buf[:n]) {
			s.waiter(p[3]).put(p)
		}
	}
}

// close closes the link and waits a little for the reader to stop, so a
// link opened next on the same port does not lose bytes to it.
func (s *session) close() {
	s.once.Do(func() {
		_ = s.l.close()
		select {
		case <-s.done:
		case <-time.After(500 * time.Millisecond):
		}
	})
}

// kindOf names the request whose answer is of type want, for the logs.
func kindOf(want byte) string {
	if want == typeChannel {
		return "encode"
	}
	return "decode"
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}
