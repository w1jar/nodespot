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
	// DefaultTimeout is the longest a frame may take: a stick answers in
	// about 10 ms (7 of them the serial line at 460800 baud, 14 at 230400),
	// and Wi-Fi adds a few. Once the client knows how long answers take, it
	// waits less for a lost one (waiter.patience).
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
	// resetAgain is when a reset over the network is sent again: the packet
	// can be lost, and nodespot's AMBE server does not give a client's
	// encoder to another UDP port, which a link opened again has, until the
	// one before has been quiet for 200 ms. resetSettle is then the wait for
	// the answer to the other one: while a chip resets it takes no packets.
	resetAgain  = 250 * time.Millisecond
	resetSettle = 100 * time.Millisecond
	// reopenAfter consecutive failed frames close the link; the next frame
	// opens it again and resets the chip. A frame given up on before
	// Config.Timeout counts only as the part of it that was waited, here
	// and in vocoder.DownAfter.
	reopenAfter = 5
	// rateAgain is how long the chip may answer no frame before the next one
	// is preceded by its rate again (Client.rateAgain): longer than the gaps
	// between the frames of a call, shorter than a server takes to restart.
	// rateAgainAck is how long the chip's answer to that may still come.
	rateAgain    = 300 * time.Millisecond
	rateAgainAck = time.Second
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
	// OnReady, if set before first use, is called when the chip was set up on
	// a new link: Info is new. The first time there is no OnChange.
	OnReady func()
	// Log, if set before first use, gets one line per link change (opened
	// with the chip's product ID, failed, closed), a summary per call and
	// the problems as they happen, at most one line of a kind every
	// problemEvery (usage.go).
	Log func(msg string, args ...any)
	// Debug, if set before first use, gets every rate change and every
	// problem, with its timings: for a node run with -debug.
	Debug func(msg string, args ...any)

	mu  sync.Mutex // guards cfg, cur, opening, gen, lastTry, info, tries, lastErr, closed, recovering, quit, addr
	cfg Config
	// addr is where cfg.Server answered last, nil after it did not or the
	// place changed: a link opened again in a call does not wait for a name
	// lookup, which can take seconds.
	addr       *net.UDPAddr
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
	// consec counts the frames failed since the last one that worked, in
	// parts of a frame (wholeFrame); a reset does not clear it, only a frame
	// does.
	consec atomic.Int64
	// gap is the gap between attempts to open the link while down (0 is
	// downBackoff); a frame that works clears it.
	gap atomic.Int64

	use usage // for the logs: what the chip did since the last summary
}

// SoftwareChip is the product ID that the software encoder of nodespot's AMBE
// server gives. It codes D-Star too (since 1.9.8), for other programs, but no
// D-Star frame goes to it from here: the node has the same codec built in,
// which needs no network, and which both timeslots can use at once.
const SoftwareChip = "AMBE3000 software"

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
// link, or is no chip but the software encoder of nodespot's AMBE server
// (vocoder.ErrUnsupported); nil otherwise (no link, or not refused).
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
		c.cur, c.addr = nil, nil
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
			c.sayRateAgain(s, r)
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
			c.failedOn(s, wholeFrame)
			return nil, nil, err
		}
		if err != nil {
			c.failed(wholeFrame)
			return nil, nil, err
		}
		// Look again: the link may have been reopened (at the DMR rate)
		// meanwhile.
	}
}

// sayRateAgain sends the chip its rate r once more if it has answered no
// frame for rateAgain: at the start of a call, and after an outage. A server
// that restarted meanwhile has a chip at the rate it was built with, which
// may answer every frame, so that nothing would look wrong but the sound. The
// frame that comes next does not wait for the answer, which read throws away:
// the chip takes its packets in order. Called with rmu held for reading.
func (c *Client) sayRateAgain(s *session, r rate) {
	now, at := sinceStart(), s.heard.Load()
	if now-at < int64(rateAgain) || !s.heard.CompareAndSwap(at, now) {
		return
	}
	s.rateDue.Store(now + int64(rateAgainAck))
	if err := s.l.write(controlPacket(append([]byte{fieldRateP}, r.payload()...)...)); err != nil {
		s.rateDue.Store(0) // the frame's own write fails too, and is counted
		return
	}
	_ = s.sendECMode() // with the rate: what forgot one forgot the other
	c.debugf("AMBE vocoder rate set again", "rate", r.String(), "at", s.where)
}

var started = time.Now()

// sinceStart is a monotonic clock for atomics.
func sinceStart() int64 { return int64(time.Since(started)) }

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
	clean := false
	switch w.ask(r) {
	case goAhead:
	case goAheadClean:
		clean = true
	case answerDue:
		// An answer of the other rate may still come: this one is not sent,
		// lest that answer be taken for its own. Not a failure of the link.
		c.timeouts.Add(1)
		c.problem(s.where, probTimeout, "kind", kindOf(want), "why", "an answer of the other rate is still owed; not sent")
		return errTimeout
	case answerOverdue:
		// Lost, or later still: the link is reopened, with a reset, and the
		// answer can come only on the old one.
		c.timeouts.Add(1)
		c.reopen(s, "AMBE vocoder answer lost before a rate change, reopening")
		return errTimeout
	}
	sent := time.Now()
	if err := s.l.write(req); err != nil {
		w.giveUp()
		c.debugf("AMBE vocoder write failed", "kind", kindOf(want), "at", s.where, "err", err)
		c.failedOn(s, wholeFrame)
		return err
	}
	c.mu.Lock()
	timeout := c.cfg.Timeout
	c.mu.Unlock()
	patience := w.patience(timeout)
	t := time.NewTimer(patience)
	defer t.Stop()
	select {
	case p := <-w.ch:
		took := time.Since(sent)
		if clean {
			w.took(took)
		}
		if err := take(p); err != nil {
			c.problem(s.where, probDamaged, "kind", kindOf(want), "head", hexHead(p), "len", len(p), "after_ms", ms(took), "err", err)
			c.failedOn(s, wholeFrame)
			return err
		}
		c.answered(s.where, want == typeChannel, took)
		s.heard.Store(sinceStart())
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
		c.problem(s.where, probTimeout, "kind", kindOf(want), "waited_ms", ms(patience))
		c.failedOn(s, int64(wholeFrame*patience/timeout))
		return errTimeout
	case <-ctx.Done():
		w.giveUp()
		return ctx.Err()
	case <-s.done:
		c.failedOn(s, wholeFrame)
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

// wholeFrame is a failed frame that was waited for as long as Config.Timeout,
// or failed for another reason than its wait.
const wholeFrame = 1000

// failed counts a failed frame, as part of a wholeFrame.
func (c *Client) failed(part int64) {
	c.timeouts.Add(1)
	if c.consec.Add(part) >= vocoder.DownAfter*wholeFrame {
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
			go c.openBackground(c.cfg, c.gen, c.addr)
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

// failedOn counts a failed frame on s, as part of a wholeFrame, and closes s
// after reopenAfter in a row. A new link, which starts with a reset, is opened
// at once, so it is ready for the next frame if there is a pause first.
func (c *Client) failedOn(s *session, part int64) {
	c.failed(part)
	if s.fails.Add(part) < reopenAfter*wholeFrame {
		return
	}
	c.reopen(s, "AMBE vocoder not answering, reopening")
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
		go c.openBackground(c.cfg, c.gen, c.addr)
	}
	if down {
		return nil, ErrDown
	}
	return nil, ErrStarting
}

// openBackground opens the link of cfg (at, if not nil, is the address of its
// server) and sets the chip up; a failure puts the vocoder down.
func (c *Client) openBackground(cfg Config, gen int, at *net.UDPAddr) {
	began := time.Now()
	s, info, err := open(cfg, at, func(why string, p []byte) {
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
		c.addr = nil // after a failure the name is looked up again
		if err == nil {
			if info.ProdID == SoftwareChip {
				s.refused(rateIsDStar) // as if it had: see SoftwareChip
			}
			c.cur, c.info = s, info
			if u, ok := s.l.(*udpLink); ok {
				c.addr = u.to
			}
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
		c.logf("AMBE vocoder ready", "at", cfg.Where(), "transport", transport(cfg), "chip", info.ProdID, "version", info.Version, "reset_ms", ms(s.resetTook), "open_ms", ms(time.Since(began)))
		// Up, so that a frame (a PTT refused while down among them) tries
		// the chip; the failed frames are not forgotten until one works,
		// so a chip that answers its reset but keeps failing frames goes
		// down again at the next failure, and is reset no faster than
		// nextGap allows.
		if c.down.CompareAndSwap(true, false) && c.OnChange != nil {
			c.OnChange(false)
		}
		if c.OnReady != nil {
			c.OnReady()
		}
	}
}

// waiter is where the reader puts the answers of one kind (to encodes, to
// decodes), and what it knows of the requests they answer. One request waits
// at a time.
//
// The chip's packets carry no request number: an answer is known only by its
// kind and by its place, since the chip answers in order. When a request
// gives up waiting (its patience, or its caller's context) its answer may
// still come, late, or never (a dropped datagram), and the next request goes
// out without knowing which.
//
// So the next answer to come goes to the request that waits then. If it was
// the late one, that request gets the frame before its own: the voice is one
// frame behind where it was, after the frame of silence the one given up on
// got, so nothing of it is lost. The answer left over at the end comes when
// no request waits, in the pause before the next frame, and is thrown away;
// from there on each request gets its own again. If the answer was lost,
// every later one is right at once. A late or a lost answer thus costs one
// frame.
//
// Between a DMR and a D-Star frame that would not do: they are answered
// alike, and one read as the other is noise. A request at another rate than
// the answers still due is not sent until they have come, or, lateFor after
// the last was given up on, only on a new link: an answer that comes even
// later comes on the closed one (UDP: the old socket) or, on a serial port,
// before the new link's reset is answered, and is thrown away.
type waiter struct {
	ch    chan []byte
	least time.Duration              // the least a request waits (patience); set before the reader starts
	stray func(why string, p []byte) // an answer thrown away, for the logs; set before the reader starts

	mu      sync.Mutex
	waiting bool      // a request waits for the next answer
	due     int       // requests sent whose answer has not come (it may be lost)
	rate    rate      // the rate of those requests
	until   time.Time // when the answer last given up on is taken as lost

	// How long answers take: the average and the mean deviation, over the
	// first few and then a running one.
	n        int
	avg, dev time.Duration
	backoff  int // answers given up on since the last one measured
}

const (
	// lateFor is how long the answer of a request that gave up may still
	// come, for a request at the other rate.
	lateFor = 250 * time.Millisecond
	// minPatience is the least an encode waits: less than the three frames a
	// call is ahead on the radio (rf.DefaultPrebuffer), more than answers
	// over Wi-Fi often take.
	minPatience = 50 * time.Millisecond
	// decodePatience is the least a decode waits. On the owner's Wi-Fi most
	// answers that missed 50 ms came soon after, and what plays them holds
	// more than this (the node's prebufRemote, the browser's buffer).
	decodePatience = 80 * time.Millisecond
	// measured is how many answers are measured before patience goes by
	// them.
	measured = 10
)

// put is the reader's: the answer goes to the request that waits, or is
// thrown away when none does.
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
	due := w.due > 0
	if due {
		w.due--
	}
	switch {
	case w.waiting:
		w.waiting = false
		w.ch <- p // there is room: one answer for each request that waits
		return ""
	case due:
		return "the answer of a request that gave up"
	default:
		return "an answer to nothing"
	}
}

// giveUp is a request's that stops waiting. An answer that came at the same
// moment is dropped.
func (w *waiter) giveUp() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waiting = false
	select {
	case <-w.ch:
		return
	default:
	}
	w.until = time.Now().Add(lateFor)
	w.backoff++
}

// readiness is whether a request may go out on a link (waiter.ask).
type readiness int

const (
	goAhead       readiness = iota
	goAheadClean            // the next answer is this request's, so its time can be measured
	answerDue               // an answer of the other rate is owed: wait
	answerOverdue           // it is owed for lateFor: the link must not be used at another rate
)

// ask is a request's at rate r that is about to be sent and will wait for
// its answer, unless ask says it must not be.
func (w *waiter) ask(r rate) readiness {
	w.mu.Lock()
	defer w.mu.Unlock()
	overdue := !time.Now().Before(w.until)
	if w.due > 0 && w.rate != r {
		if overdue {
			return answerOverdue
		}
		return answerDue
	}
	clean := w.due == 0 || overdue
	w.due++
	w.rate, w.waiting = r, true
	if clean {
		return goAheadClean
	}
	return goAhead
}

// took notes how long an answer took.
func (w *waiter) took(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.backoff = 0
	w.n = min(w.n+1, measured)
	off := (d - w.avg).Abs()
	if w.n == 1 {
		off = 0
	}
	w.avg += (d - w.avg) / time.Duration(w.n)
	w.dev += (off - w.dev) / time.Duration(w.n)
}

// patience is how long a request waits for its answer, limit at most: well
// over what answers have taken, so that a lost one holds the call up no
// longer than it must. It doubles with each answer given up on, in case they
// only got slower.
func (w *waiter) patience(limit time.Duration) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.n < measured {
		return limit
	}
	d := max(w.avg+4*w.dev, w.least)
	for range min(w.backoff, 10) {
		d *= 2
	}
	return min(d, limit)
}

// session is one open link with its reader.
type session struct {
	l     link
	where string
	ctl   chan []byte   // answers to control packets
	chn   waiter        // answers to encodes (channel packets)
	spc   waiter        // answers to decodes (speech packets)
	fails atomic.Int64  // failed frames in a row, in parts of a wholeFrame
	rate  atomic.Int32  // the chip's rate (a rate); changed under Client.rmu
	nope  atomic.Uint32 // the rates the chip refused on this link (a bit per rate)
	// heard is when the chip last answered a frame or took a rate, or was
	// sent its rate again; rateDue is until when an answer to the latter is
	// read's to throw away, 0 for none (both sinceStart).
	heard, rateDue atomic.Int64
	// tookDStar is whether the chip took the D-Star rate on this link (for
	// the one log line that says so).
	tookDStar atomic.Bool
	resetTook time.Duration // how long the chip took to answer its reset
	done      chan struct{} // closed when the reader stops
	err       error         // why the reader stopped; read after done
	once      sync.Once
}

// refuses reports whether the chip refused rate r on this link, or is not to
// be asked for it (SoftwareChip).
func (s *session) refuses(r rate) bool { return s.nope.Load()&(1<<uint(r)) != 0 }

// refused notes that the chip refused rate r on this link; it reports
// whether that is news.
func (s *session) refused(r rate) bool {
	bit := uint32(1) << uint(r)
	return s.nope.Or(bit)&bit == 0
}

// waiter is where the answers of type typ go, encodes' or decodes'.
func (s *session) waiter(typ byte) *waiter {
	if typ == typeChannel {
		return &s.chn
	}
	return &s.spc
}

// open opens the link of cfg, starts its reader and sets the chip up:
// reset, product ID, version, the DMR rate (D-Star frames switch it).
// at, if not nil, is the address of cfg.Server, which is then not looked up.
// stray, if not nil, is told of every encode or decode answer thrown away.
func open(cfg Config, at *net.UDPAddr, stray func(why string, p []byte)) (*session, Info, error) {
	var l link
	var err error
	if cfg.Device != "" {
		l, err = openSerial(cfg.Device, cfg.Baud)
	} else if cfg.Server != "" {
		l, err = dialUDP(cfg.Server, at)
	} else {
		err = errors.New("no AMBE device or server set")
	}
	if err != nil {
		return nil, Info{}, err
	}
	s := &session{l: l, where: cfg.Where(), ctl: make(chan []byte, 4), done: make(chan struct{})}
	s.chn.ch, s.spc.ch = make(chan []byte, 1), make(chan []byte, 1)
	s.chn.stray, s.spc.stray = stray, stray
	s.chn.least, s.spc.least = minPatience, decodePatience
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
	if err := s.reset(); err != nil {
		return info, fmt.Errorf("reset: %w", err)
	}
	if b, err := s.control(controlWait, fieldProdID, fieldProdID); err == nil {
		info.ProdID = cstring(b)
	}
	if b, err := s.control(controlWait, fieldVersion, fieldVersion); err == nil {
		info.Version = cstring(b)
	}
	s.rate.Store(-1) // none yet
	if err := s.setRate(rateIsDMR); err != nil {
		return info, err
	}
	return info, s.sendECMode()
}

// sendECMode sets the encoder's modes (ecMode). Nothing waits for the answer,
// which read throws away: a server that does not know the field still codes.
func (s *session) sendECMode() error {
	return s.l.write(controlPacket(append([]byte{fieldECMode}, ecMode...)...))
}

// reset resets the chip and waits for it.
func (s *session) reset() error {
	each := resetWait
	if _, ok := s.l.(*udpLink); ok {
		each = resetAgain
	}
	for n, end := 0, time.Now().Add(resetWait); ; n++ {
		asked := time.Now()
		_, err := s.control(min(each, time.Until(end)), fieldReady, fieldReset)
		if err == nil {
			s.resetTook = time.Since(asked)
			if n > 0 {
				time.Sleep(resetSettle)
			}
			return nil
		}
		if !errors.Is(err, errTimeout) || !time.Now().Before(end) {
			return err
		}
	}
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
	s.heard.Store(sinceStart())
	return nil
}

// control sends a control packet and waits for the control packet that
// starts with field want; it returns that field's data.
func (s *session) control(wait time.Duration, want byte, body ...byte) ([]byte, error) {
	for len(s.ctl) > 0 {
		<-s.ctl
	}
	if err := s.l.write(controlPacket(body...)); err != nil {
		return nil, err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case p := <-s.ctl:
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
			if p[3] != typeControl {
				s.waiter(p[3]).put(p)
				continue
			}
			if p[hdrLen] == fieldECMode {
				continue // sendECMode's: nobody waits for it
			}
			if s.rateDue.Load() > sinceStart() {
				if b, err := payload(p); err == nil && len(b) > 0 && b[0] == fieldRateP {
					s.rateDue.Store(0) // not the answer to a rate change that waits for its own
					continue
				}
			}
			select {
			case s.ctl <- p:
			default: // nobody reads them: drop it
			}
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
