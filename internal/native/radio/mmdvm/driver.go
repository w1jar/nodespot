package mmdvm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// DefaultBaud is the UART speed of MMDVM_HS hats. Full-size MMDVM boards
// default to 460800.
const DefaultBaud = 115200

// Timing defaults, the same as other hotspot software's.
const (
	DefaultStatusInterval  = 250 * time.Millisecond
	DefaultInactivity      = 2 * time.Second
	DefaultBootWait        = 2 * time.Second
	DefaultVersionAttempts = 6
	DefaultVersionRetry    = 1500 * time.Millisecond
	DefaultReplyTimeout    = 300 * time.Millisecond // 30 reads of 10 ms
	DefaultPlayout         = 10 * time.Millisecond
	DefaultTXHang          = 4 * time.Second
	// StallTimeout is how long a slot may hold queued bursts without the
	// modem taking one before its transmission is dropped; with TXHang it
	// also bounds a transmission left open with nothing to send.
	StallTimeout       = 2 * time.Second
	DefaultTXTimeout   = 180 * time.Second // the same as advanced.txTimeoutS
	DefaultReopenDelay = 2 * time.Second
	DefaultRXTimeout   = 500 * time.Millisecond
	// DefaultQueueLen is the bursts queued per slot (18 s of voice): a call
	// held for its level, or queued behind the one still playing on its slot,
	// waits here and is paced out (see MaxLead).
	DefaultQueueLen    = 300
	DefaultSimplexSlot = 2
	// BurstDuration is how long one DMR burst of a slot plays: three 20 ms
	// AMBE frames.
	BurstDuration = 60 * time.Millisecond
	// DefaultMaxLead is how far ahead of the air a slot's bursts are written
	// to the modem at most (six bursts): the rest wait in the driver's queue,
	// so a backlog is paced out at the air rate instead of filling the
	// modem's buffer, and the time a burst goes on the air is known.
	DefaultMaxLead = 6 * BurstDuration
	// DefaultDrainWait is how long after the modeled end of a slot's
	// buffer the driver waits for a status reply that reports the buffer
	// empty before it goes by the model alone (see Settings.DrainWait).
	DefaultDrainWait = time.Second
)

// Errors from the transmit methods.
var (
	ErrTXInhibited = errors.New("mmdvm: transmit is not allowed")
	ErrNotOpen     = errors.New("mmdvm: the modem is not open")
	ErrNoCall      = errors.New("mmdvm: no such transmission")
	ErrBadSlot     = errors.New("mmdvm: no such slot")
	ErrBadFrame    = errors.New("mmdvm: need a 7-byte AMBE frame")
	ErrNoAnswer    = errors.New("mmdvm: the modem stopped answering")
	ErrClosed      = errors.New("mmdvm: driver closed")
	// ErrBusy is returned by SendCWID when the modem is not idle (a call is
	// queued or on the air, one is being received, or a CW ID is playing).
	ErrBusy = errors.New("mmdvm: the modem is busy")
	// ErrBadCWID is returned by SendCWID for an empty text.
	ErrBadCWID = errors.New("mmdvm: no CW ID text")
)

// CW ID timing: how long to wait for the modem to report its CW state after
// SEND_CWID (it is polled every StatusInterval), and the longest a CW ID may
// hold the transmit path.
const (
	cwSeenWait = 2 * time.Second
	cwMaxTime  = 2 * time.Minute
	// cwReplyWait is how long SendCWID waits for the transmit loop to take
	// the request.
	cwReplyWait = 2 * time.Second
)

// errReopen ends a session when Reopen is called.
var errReopen = errors.New("mmdvm: reopen asked")

// Settings configure a [Driver]. Zero durations and counts take the
// defaults above.
type Settings struct {
	// Port is the serial device; Baud its speed (default 115200).
	Port string
	Baud int
	// Open opens the modem link instead of the serial port (tests, the
	// fake modem). Close on the returned link must end a Read in progress.
	Open func() (io.ReadWriteCloser, error)

	// Modem is the SET_CONFIG content. DMR is always enabled and the
	// initial mode is always idle; Modem.Duplex picks duplex (both slots)
	// or simplex.
	Modem Config
	// Freq is sent with SET_FREQ; it is skipped when both frequencies are 0.
	Freq Freq
	// AllowTX lets the node transmit. Without it StartTX fails and the
	// duplex downlink is never started.
	AllowTX bool
	// VoiceLevelDb lowers the level of the DMR or P25 voice the hat
	// transmits, in dB (-24 to 0; 0 leaves frames as received). Only the gain
	// field of each frame is rewritten. SetVoiceLevelDb changes it.
	VoiceLevelDb int
	// SimplexSlot is the slot number a simplex modem's one slot has
	// (default 2).
	SimplexSlot int
	// MarkSlot marks the calls a simplex modem transmits as direct mode
	// TS1 or TS2 (1 or 2: the TDMA sync patterns of that slot) instead of
	// the MS-sourced sync, which has no timeslot (0). SetMarkSlot changes
	// it. A duplex modem ignores it. Receive is not affected.
	MarkSlot int
	// DetectOnly only identifies and watches the modem: GET_VERSION, then
	// status polls. SET_FREQ and SET_CONFIG are not sent, nothing is sent
	// at shutdown, and AllowTX is forced off, so the modem never keys up.
	DetectOnly bool
	// RXOnly receives in simplex and never transmits: SET_FREQ with RF
	// power 0, SET_CONFIG in simplex with only the hat's mode (Hat), SET_MODE to it. AllowTX is
	// forced off, Modem.Duplex is forced off (a duplex modem hears nothing
	// from a radio until it transmits), and a write filter drops every
	// voice, DMR_START and DMR_SHORTLC frame, so no transmit byte ever
	// reaches the port, whatever calls the driver gets.
	RXOnly bool
	// RXMonitor, when set, sees every received air frame (with the bit
	// errors the FEC corrected), call start, call end and lost signal, for
	// tools such as the RX offset calibration. It is called with the
	// driver's receive lock held, so it must return quickly and never call
	// back into the driver. It changes nothing about how calls are handled.
	RXMonitor func(RXEvent)

	// Hat is the mode the hat runs: ModeDMR (the default), or ModeDStar,
	// ModeYSF, ModeNXDN or ModeP25. A hat mode is simplex only, enables just that
	// mode in SET_CONFIG and switches the modem to it at start-up. The
	// node's software refuses D-Star.
	Hat byte
	// P25NAC is the P25 network access code, used as given: 0 is a real
	// NAC, not "unset" (the node config fills in DefaultP25NAC, 0x293,
	// when none is set; 0xF7E receives any). NXDNRAN is the NXDN radio access number, 0 to 63.
	P25NAC  uint16
	NXDNRAN int
	// Callsign is the station callsign. The D-Star hat takes only calls
	// whose RPT1 is this callsign, and puts it in RPT1 and RPT2 of what it
	// transmits.
	Callsign string

	StatusInterval  time.Duration
	Inactivity      time.Duration // no status reply this long: close and reopen
	BootWait        time.Duration // wait after opening, before GET_VERSION
	VersionAttempts int
	VersionRetry    time.Duration
	ReplyTimeout    time.Duration // wait for a reply or an ACK
	Playout         time.Duration // transmit tick: at most one burst per slot
	TXHang          time.Duration // duplex downlink kept on after the last activity
	StallTimeout    time.Duration // queued bursts the modem takes none of this long: drop (default StallTimeout)
	// TXTimeout is the longest one transmission may last. A transmission
	// that runs longer is ended with a terminator and the rest of its audio
	// is dropped, so a stuck network call cannot hold the hat keyed. It is a
	// backstop behind the endpoint's own TX timeout.
	TXTimeout   time.Duration
	ReopenDelay time.Duration
	RXTimeout   time.Duration // a received call with no burst this long ends
	QueueLen    int
	// MaxLead bounds how much audio of a slot the modem holds ahead of the
	// air (default DefaultMaxLead). DMR only.
	MaxLead time.Duration
	// CallGap is the least idle time left on a slot between a call and the
	// next one (0: none). A call's header waits until the slot's buffer has
	// been reported empty (or the model says it has played out) for
	// CallGap, whether the call was queued behind the previous one or
	// started while that one was still playing on the hat; the modem fills
	// the slot with idle bursts meanwhile, so the radios see the channel go
	// idle between callers. A call that finds the slot idle for CallGap
	// already is not held. SetAirTiming changes it.
	CallGap time.Duration
	// RadioDelay is added to the air events (AirOn, AirOff): how long a
	// radio takes to play the audio it receives (0: none). SetAirTiming
	// changes it.
	RadioDelay time.Duration
	// DrainWait bounds the wait for a status reply that reports a slot's
	// buffer empty after a call's terminator (default DefaultDrainWait,
	// counted from the modeled end): past it the model is used for the
	// call's AirOff and the gap to the next call.
	DrainWait time.Duration

	Logger *slog.Logger
}

func (s *Settings) defaults() {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&s.StatusInterval, DefaultStatusInterval)
	def(&s.Inactivity, DefaultInactivity)
	def(&s.BootWait, DefaultBootWait)
	def(&s.VersionRetry, DefaultVersionRetry)
	def(&s.ReplyTimeout, DefaultReplyTimeout)
	def(&s.Playout, DefaultPlayout)
	def(&s.TXHang, DefaultTXHang)
	def(&s.StallTimeout, StallTimeout)
	def(&s.TXTimeout, DefaultTXTimeout)
	def(&s.ReopenDelay, DefaultReopenDelay)
	def(&s.RXTimeout, DefaultRXTimeout)
	def(&s.MaxLead, DefaultMaxLead)
	def(&s.DrainWait, DefaultDrainWait)
	s.CallGap, s.RadioDelay = max(s.CallGap, 0), max(s.RadioDelay, 0)
	if s.VersionAttempts <= 0 {
		s.VersionAttempts = DefaultVersionAttempts
	}
	if s.QueueLen <= 0 {
		s.QueueLen = DefaultQueueLen
	}
	if s.SimplexSlot != 1 {
		s.SimplexSlot = DefaultSimplexSlot
	}
	if s.Baud == 0 {
		s.Baud = DefaultBaud
	}
	if s.Open == nil {
		port, baud := s.Port, s.Baud
		s.Open = func() (io.ReadWriteCloser, error) { return OpenSerial(port, baud) }
	}
	if s.Logger == nil {
		s.Logger = slog.New(slog.DiscardHandler)
	}
	if !IsHatMode(s.Hat) {
		s.Hat = ModeDMR
	}
	s.Modem.Modes = Modes{DMR: s.Hat == ModeDMR, DStar: s.Hat == ModeDStar, YSF: s.Hat == ModeYSF,
		P25: s.Hat == ModeP25, NXDN: s.Hat == ModeNXDN}
	if s.Hat != ModeDMR {
		s.Modem.Duplex = false
		s.Modem.Modes.DMR = false
	}
	s.P25NAC &= 0xFFF // 0 is a real NAC: the caller fills in DefaultP25NAC
	s.NXDNRAN &= 0x3F
	s.Modem.InitialMode = ModeIdle
	if s.DetectOnly {
		s.AllowTX = false
		s.RXOnly = false
	}
	if s.RXOnly {
		s.AllowTX = false
		s.Modem.Duplex = false
		s.Freq.Power = 0
	}
}

// Driver runs an MMDVM modem as a [radio.DigitalRadio] for DMR.
//
// Receive: DMR_DATA bursts are parsed with [dmr.RX] into call headers (from
// the voice LC header or, for late entry, the embedded LC), AMBE frames and
// ends (terminator, DMR_LOST, or RXTimeout of silence).
//
// Transmit: StartTX, WriteVoice and EndTX build bursts with [dmr.TX]
// (BS-sourced sync on a duplex modem, MS-sourced on a simplex one, or direct mode TS1 or TS2 with MarkSlot) into a
// queue per slot. The session writes at most one burst per slot every
// Playout tick, and only while the free space the modem last reported is
// above 1, counting it down per burst. A status reply resets the count to
// the reported space less the bursts written after its GET_STATUS went out,
// which the reply cannot include yet.
type Driver struct {
	s      Settings
	log    *slog.Logger
	duplex bool
	mark   atomic.Int32 // simplex mark slot (Settings.MarkSlot)

	closeOnce sync.Once
	closed    chan struct{}
	kick      chan struct{}
	reopen    chan struct{}
	retuneCh  chan retuneReq

	mu       sync.Mutex
	st       radio.ModemStatus
	open     bool
	proto    int
	space    [2]int
	written  [2]uint64   // bursts written per slot, this session
	polls    [][2]uint64 // written at each GET_STATUS still unanswered
	tx       [2]txSlot
	slotAb   [2]bool // DMR_ABORT for this slot is due
	started  bool    // duplex downlink on
	stallOff bool    // a cutoff ended a transmission: the next downlink off is a stall
	lastAct  time.Time
	abort    bool // Abort called: send the abort sequence
	wake     bool // RX on a stopped duplex downlink: start it
	running  bool

	// fifoEnd is when the bursts written to the modem for each slot will
	// have played (the past when its buffer is empty); it paces the writes
	// (Settings.MaxLead) and times the air events and the gap.
	// Each write adds BurstDuration (hatFrameTime on a hat mode, which uses
	// index 1 and is not paced); each status reply resets it from the
	// hat's own fill once the slot's empty size is known (see fillSyncLocked):
	// the hat holds what it reports, which is often more than the writes
	// alone say (a duplex hat starts its downlink late). modelEnd is the
	// same end from the writes alone, for the "tx done" comparison.
	fifoEnd  [2]time.Time
	modelEnd [2]time.Time
	// fillN and fillW are each slot's fill at the last status reply and
	// the slot's write count then (fillSyncLocked).
	// fillMoved is when it last fell or took new bursts.
	fillN     [2]int
	fillW     [2]uint64
	fillMoved [2]time.Time
	// airQ holds the transmissions whose AirOn or AirOff is still due;
	// airFn receives them (see SetAirFunc).
	airQ  []*txStat
	airFn func(radio.AirEvent)
	// spaceCap is the most free space a status reply reported for each
	// slot this session: the size of its empty buffer. drainAt is when a
	// status reply, asked after the slot's last write, reported the slot's
	// buffer empty (zero until one has since that write). They time the
	// AirOff of a call from the hat's own playout and the gap to the next
	// call (Settings.CallGap). lastOwn is the transmission of the last burst
	// written per slot.
	spaceCap [2]int
	drainAt  [2]time.Time
	lastOwn  [2]*txStat

	rxMu sync.Mutex // RX state and every Sink call
	rx   [2]rxSlot
	sink network.Sink
	ids  uint64
	// rxCall is the call being received, for the status; lastRX the last
	// one that ended.
	rxCall *radio.RXCall
	lastRX *radio.RXCall

	blocked atomic.Uint64 // transmit frames the RXOnly write filter dropped

	// Hat modes (YSF, NXDN, P25): the translator, and its transmit queue
	// of modem frames under mu, each with the transmission it belongs to
	// (hqOwn). hatStat is the open call's. hatDropped counts YSF Voice FR
	// frames dropped.
	hat     hatCodec
	hq      [][]byte
	hqOwn   []*txStat
	hatStat *txStat
	hatCall uint64
	// hatStart is when hatCall began, hatCut is set once the TX timeout ended
	// it (the rest of its voice is dropped), and hatMoved is when the queue
	// last moved: it was empty, or the modem had room for a frame.
	hatStart   time.Time
	hatCut     bool
	hatMoved   time.Time
	hatDropped atomic.Uint64
	// hatGain changes the level of the AMBE+2 voice of the YSF or NXDN call
	// on the air (nil for P25, whose IMBE frames are shifted one by one, and
	// with no call); hatCapped is set once the deep-cut cap was logged for
	// the call.
	hatGain   *dmr.GainAdjuster
	hatCapped bool

	// ser is the serial passthrough to the hat's own port (serial.go).
	ser serialPass

	// cwq is a SEND_CWID request the transmit loop has not taken yet; cw is
	// the CW ID in progress (see SendCWID).
	cwq *cwReq
	cw  cwState
}

// cwReq is a SendCWID call waiting for the transmit loop: res gets the
// outcome of writing it.
type cwReq struct {
	frame []byte
	res   chan error
}

// cwState is the CW ID the modem is sending. While on, no call is written to
// the modem: its bursts wait in the queue. It ends when the modem reported its
// CW state (98) and left it, or never entered it, or NAKed the command.
type cwState struct {
	on      bool
	since   time.Time
	seen    bool // a status reply reported the CW state
	failed  bool // the modem NAKed SEND_CWID
	restore bool // the mode set at start-up must be set again after it
}

// maxTotalCutDb limits the receive level plus the per-frame correction of a
// DMR, YSF or NXDN call: deeper cuts fall in the coarse low end of the AMBE gain table.
const maxTotalCutDb = -24.0

// capCut limits a total level shift to maxTotalCutDb and says whether it did.
// Past that cut the AMBE gain table is too coarse and quiet frames waver.
func capCut(db float64) (float64, bool) {
	if db < maxTotalCutDb {
		return maxTotalCutDb, true
	}
	return db, false
}

type txSlot struct {
	call  uint64
	tx    *dmr.TX
	queue []dmr.Burst
	// meta says, per queued burst (parallel to queue), what voice it holds.
	meta []burstMeta
	// partSilent is the meta of the voice burst being built: whether all
	// its frames so far are silent.
	partSilent bool
	start      time.Time
	// cut is true once the TX timeout ended the transmission: further
	// voice for the call is dropped until EndTX.
	cut bool
	// gain changes the level of the call's voice frames (nil: unchanged).
	// The receive level (Settings.VoiceLevelDb) is read again for each
	// frame, so a change applies mid-call.
	gain   *dmr.GainAdjuster
	capped bool // the deep-cut cap was logged for this call
	// stat counts the transmission being built; own is the stat of each
	// queued burst (parallel to queue; nil for a burst no one counts), and
	// since is when the queue last became non-empty or took a burst.
	stat  *txStat
	own   []*txStat
	since time.Time
}

// burstMeta is what the driver knows of a queued burst's voice: whether it is
// a voice burst, whether all three of its frames are silent
// (network.VoiceFrame.Silent).
type burstMeta struct {
	voice, silent bool
}

// txStat counts one transmission for its "tx done" log line. A burst belongs
// to the transmission that queued it, so a replaced or cut call is still
// counted after the next one starts.
type txStat struct {
	slot     int
	src, dst uint32
	private  bool
	start    time.Time
	last     time.Time // the last burst written
	bursts   int       // queued, headers and terminator included
	written  int       // sent to the modem
	closed   bool      // no more bursts will be queued
	logged   bool
	reason   string

	// The air events of the transmission (see SetAirFunc): call is its
	// StartTX call; onAt is when its first burst goes on the air (set once it
	// is written) and offAt when its terminator has played (set once that is
	// written, or at once when the transmission is dropped).
	call            uint64
	onAt, offAt     time.Time
	onSent, offSent bool
	offDue          bool
	// offPend: the terminator has been written and the AirOff waits for a
	// status reply that reports the slot's buffer empty; offModel is when
	// the model says the terminator has played and offW the slot's write
	// count after it (a later write means the next call followed at once).
	offPend  bool
	offModel time.Time
	offW     uint64
	// offPure is the AirOff by the writes alone and offFill the hat's last
	// reported fill while the AirOff is pending (-1: none yet). "tx done"
	// is logged once the AirOff is settled (logPend until then).
	offPure time.Time
	offFill int
	logPend bool
}

type rxSlot struct {
	rx     *dmr.RX
	active bool
	call   uint64
	lc     dmr.LC
	seq    uint32
	last   time.Time
	// since is when the call began; q counts its DMR voice bursts.
	since time.Time
	q     rfCount
}

var _ radio.DigitalRadio = (*Driver)(nil)

// New returns a driver; Run opens the modem.
func New(s Settings) *Driver {
	s.defaults()
	d := &Driver{s: s, log: s.Logger, duplex: s.Modem.Duplex,
		closed: make(chan struct{}), kick: make(chan struct{}, 1), reopen: make(chan struct{}, 1),
		retuneCh: make(chan retuneReq, 4)}
	d.st.Duplex = d.duplex
	d.SetMarkSlot(s.MarkSlot)
	d.st.Receive = s.RXOnly
	d.st.TXAllowed = s.AllowTX
	for i := range d.rx {
		d.rx[i].rx = dmr.NewRX()
		d.rx[i].q = newRFCount()
	}
	d.hat = newHat(&d.s, d.log, &d.hatDropped)
	return d
}

// directSlot is the TXConfig.DirectSlot of the calls sent: the mark slot on
// a simplex modem, else 0.
func (d *Driver) directSlot() int {
	if d.duplex {
		return 0
	}
	return int(d.mark.Load())
}

// SetMarkSlot changes the slot a simplex modem marks its calls with (see
// Settings.MarkSlot: 1, 2, or 0 for the MS sync). It applies from the next
// call and does nothing on a duplex modem.
func (d *Driver) SetMarkSlot(slot int) {
	if slot < 0 || slot > 2 {
		slot = 0
	}
	d.mark.Store(int32(slot))
}

// Slots is 2 for a duplex modem and 1 for a simplex one.
func (d *Driver) Slots() int {
	if d.duplex {
		return 2
	}
	return 1
}

// slotIndex maps a call's slot to a queue: slot-1 on a duplex modem, the
// one queue (index 1, DMR_DATA2) on a simplex one.
func (d *Driver) slotIndex(slot int) (int, bool) {
	if !d.duplex {
		return 1, true
	}
	if slot != 1 && slot != 2 {
		return 0, false
	}
	return slot - 1, true
}

// slotNumber is the slot a received burst on queue i is reported as.
func (d *Driver) slotNumber(i int) int {
	if !d.duplex {
		return d.s.SimplexSlot
	}
	return i + 1
}

// Status is a snapshot of the modem.
func (d *Driver) Status() radio.ModemStatus {
	d.mu.Lock()
	st := d.st
	d.mu.Unlock()
	d.rxMu.Lock()
	if d.rxCall != nil {
		c := *d.rxCall
		for i := range d.rx {
			if d.rx[i].active && d.slotNumber(i) == c.Slot {
				c.Quality = d.rx[i].q.quality()
			}
		}
		st.RXCall = &c
	}
	if d.lastRX != nil {
		c := *d.lastRX
		st.LastRXCall = &c
	}
	d.rxMu.Unlock()
	return st
}

// HatDropped counts the YSF Voice FR frames dropped because the node carries
// DN (AMBE+2) voice only.
func (d *Driver) HatDropped() uint64 { return d.hatDropped.Load() }

// BlockedTX counts the transmit frames the receive-only write filter
// dropped. It stays 0 unless something asked the driver to transmit.
func (d *Driver) BlockedTX() uint64 { return d.blocked.Load() }

// Close stops Run. It does not wait for Run to return.
func (d *Driver) Close() error {
	d.closeOnce.Do(func() { close(d.closed) })
	return nil
}

// Reopen closes the modem and opens it again at once (a "reset" from the
// UI). It does nothing when Run is not running.
func (d *Driver) Reopen() {
	select {
	case d.reopen <- struct{}{}:
	default:
	}
}

func (d *Driver) poke() {
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

// ---- CW ID ----

// SendCWID has the modem send call in Morse (SEND_CWID). It is for a quiet
// moment only: it returns ErrBusy, sending nothing, unless the modem is idle,
// as MMDVMHost does: no call queued or on the air (nor the duplex downlink on
// for one), no RF call being received and no CW ID already playing. A call
// that arrives while the CW ID plays waits in the queue until the modem
// reports it done, and goes on the air after it. The modem's ACK is not
// waited for; a NAK is logged and counted. It returns once the command is
// written. The driver must allow transmit.
func (d *Driver) SendCWID(call string) error {
	if !d.s.AllowTX {
		return ErrTXInhibited
	}
	if call == "" {
		return ErrBadCWID
	}
	d.rxMu.Lock()
	rxBusy := d.rxCall != nil
	d.rxMu.Unlock()
	d.mu.Lock()
	if !d.open {
		d.mu.Unlock()
		return ErrNotOpen
	}
	if rxBusy || !d.idleLocked(time.Now()) {
		d.mu.Unlock()
		return ErrBusy
	}
	r := &cwReq{frame: CWID(call), res: make(chan error, 1)}
	d.cwq = r
	d.mu.Unlock()
	d.poke()
	t := time.NewTimer(cwReplyWait)
	defer t.Stop()
	select {
	case err := <-r.res:
		return err
	case <-t.C:
	}
	d.mu.Lock()
	if d.cwq == r {
		d.cwq = nil
		d.mu.Unlock()
		return ErrBusy
	}
	d.mu.Unlock()
	return <-r.res // the transmit loop has it: it always answers
}

// CWIDIdle reports whether SendCWID would be accepted now.
func (d *Driver) CWIDIdle() bool {
	d.rxMu.Lock()
	rxBusy := d.rxCall != nil
	d.rxMu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.s.AllowTX && d.open && !rxBusy && d.idleLocked(time.Now())
}

// idleLocked is true when the modem is idle in the sense of MMDVMHost: nothing
// queued or written lately, no transmission, no duplex downlink, not in a state
// of its own (CW, lockout, error). Called with d.mu held.
func (d *Driver) idleLocked(now time.Time) bool {
	if d.abort || d.started || d.cw.on || d.cwq != nil || d.st.TX || len(d.hq) > 0 || (d.hatCall != 0 && !d.hatCut) || len(d.airQ) > 0 {
		return false
	}
	switch d.st.Mode {
	case ModeCW, 99, 100: // CW, lockout, error
		return false
	}
	for i := range d.tx {
		if len(d.tx[i].queue) > 0 || !d.txDoneLocked(i) || d.fifoEnd[i].After(now) {
			return false
		}
	}
	return now.Sub(d.lastAct) > d.s.TXHang
}

// cwStartLocked turns a taken request into the CW ID in progress and returns
// the frames to write. A modem whose mode was set at start-up (a simplex or
// hat modem listens in its mode) is set idle first, as SEND_CWID needs, and
// back afterwards. Called with d.mu held.
func (d *Driver) cwStartLocked(now time.Time, r *cwReq) [][]byte {
	var out [][]byte
	restore := d.s.RXOnly || !d.duplex || d.hat != nil
	if restore {
		out = append(out, SetMode(ModeIdle))
	}
	out = append(out, r.frame)
	d.cw = cwState{on: true, since: now, restore: restore}
	d.lastAct = now
	return out
}

// cwStepLocked ends the CW ID in progress when it is over and returns the
// frames to write. Called with d.mu held.
func (d *Driver) cwStepLocked(now time.Time) [][]byte {
	c := &d.cw
	if !c.on {
		return nil
	}
	if d.st.Mode == ModeCW {
		c.seen = true
	}
	over := c.failed || (c.seen && d.st.Mode != ModeCW) ||
		(!c.seen && now.Sub(c.since) > cwSeenWait) || now.Sub(c.since) > cwMaxTime
	if !over {
		return nil
	}
	var out [][]byte
	if c.restore {
		out = append(out, SetMode(d.s.Hat)) // a call queued since goes out now
	}
	d.cw = cwState{}
	d.lastAct = now
	return out
}

// cwNAK notes that the modem refused SEND_CWID.
func (d *Driver) cwNAK(err error) {
	d.mu.Lock()
	if d.cw.on {
		d.cw.failed = true
	}
	d.mu.Unlock()
	d.log.Warn("mmdvm: the modem refused the CW ID", "err", err)
}

// ---- transmit ----

// StartTX starts a transmission on h.Slot (any slot on a simplex modem).
// A transmission already on the slot is ended first.
func (d *Driver) StartTX(h network.CallHeader) error {
	if !d.s.AllowTX {
		return ErrTXInhibited
	}
	i, ok := d.slotIndex(h.Slot)
	if !ok {
		return ErrBadSlot
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.open {
		return ErrNotOpen
	}
	if d.hat != nil {
		if d.hatCall != 0 && !d.hatCut {
			d.queueHatLocked(d.hatStat, d.hat.txEnd())
			d.finishStatLocked(d.hatStat, "replaced", false)
		}
		d.hatCall, d.hatStart, d.hatCut = h.Call, time.Now(), false
		d.hatStat = &txStat{slot: 1, src: h.SrcID, dst: h.TG, private: h.Private, start: d.hatStart, call: h.Call,
			offFill: -1}
		d.hatCapped = false
		d.hatGain = nil
		if d.hat.codec() == network.CodecAMBE {
			// YSF and NXDN carry the same AMBE+2 frames as DMR, so the same
			// gain rewrite levels them. The DMR receive level (VoiceLevelDb)
			// is a DMR setting: the base shift is 0.
			d.hatGain = dmr.NewGainShift(0)
		}
		d.queueHatLocked(d.hatStat, d.hat.txStart(h))
		return nil
	}
	t := &d.tx[i]
	if t.tx != nil && !t.cut {
		d.queueLocked(i, t.stat, t.tx.End())
		d.finishStatLocked(t.stat, "replaced", false)
	}
	t.call, t.cut, t.capped, t.start = h.Call, false, false, time.Now()
	t.stat = &txStat{slot: i, src: h.SrcID, dst: h.TG, private: h.Private, start: t.start, call: h.Call,
		offFill: -1}
	t.partSilent = false
	t.tx = dmr.NewTX(dmr.TXConfig{Src: h.SrcID, Dst: h.TG, Private: h.Private,
		CC: d.s.Modem.ColorCode, MSSync: !d.duplex, DirectSlot: d.directSlot()})
	// One adjuster per call carries the receive level and any per-frame
	// shift (network.VoiceFrame.GainDb); it tracks the call from its first
	// frame, so the shift can change mid-call. WriteVoice sets the shift
	// from the current receive level for every frame.
	t.gain = dmr.NewGainShift(float64(min(d.s.VoiceLevelDb, 0)))
	d.queueLocked(i, t.stat, t.tx.Start())
	return nil
}

// SetTXText sets the text a D-Star hat sends with transmission call (see
// radio.TextSender).
func (d *Driver) SetTXText(call uint64, text string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	h, ok := d.hat.(*dstarHat)
	if !ok || call == 0 || d.hatCall != call || d.hatCut {
		return false
	}
	h.setText(text)
	return true
}

// WriteVoice adds one AMBE frame to the transmission f.Call.
func (d *Driver) WriteVoice(f network.VoiceFrame) error {
	if d.hat != nil {
		if len(f.Data) != d.hat.size() || f.Codec != d.hat.codec() {
			return ErrBadFrame
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.hatCall == 0 || d.hatCall != f.Call {
			return ErrNoCall
		}
		if d.hatCut {
			return nil
		}
		data := f.Data
		wantDb := f.GainDb
		if f.Codec == network.CodecIMBE {
			wantDb += float64(min(d.s.VoiceLevelDb, 0))
		}
		shift, capped := capCut(wantDb)
		if capped && !d.hatCapped {
			d.hatCapped = true
			d.log.Debug("mmdvm: level cut limited", "hat", d.s.Hat, "wantDb", wantDb, "limitDb", maxTotalCutDb)
		}
		switch {
		case d.hatGain != nil && len(data) == dmr.AMBELen:
			var a dmr.AMBE
			copy(a[:], data)
			d.hatGain.SetShift(shift)
			a = d.hatGain.Adjust(a)
			data = a[:]
		case f.Codec == network.CodecIMBE:
			v := imbe.ShiftGain([11]byte(data), shift)
			data = v[:]
		}
		d.queueHatLocked(d.hatStat, d.hat.txVoice(data))
		return nil
	}
	if len(f.Data) != dmr.AMBELen {
		return ErrBadFrame
	}
	var a dmr.AMBE
	copy(a[:], f.Data)
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.tx {
		if t := &d.tx[i]; t.tx != nil && t.call == f.Call {
			if !t.cut {
				if t.gain != nil {
					wantDb := float64(min(d.s.VoiceLevelDb, 0)) + f.GainDb
					shift, capped := capCut(wantDb)
					if capped && !t.capped {
						t.capped = true
						d.log.Debug("mmdvm: level cut limited", "slot", d.slotNumber(i),
							"wantDb", wantDb, "limitDb", maxTotalCutDb)
					}
					t.gain.SetShift(shift)
					a = t.gain.Adjust(a)
				}
				if t.tx.Partial() == 0 {
					t.partSilent = true
				}
				t.partSilent = t.partSilent && f.Silent
				d.queueMetaLocked(i, t.stat, t.tx.Write(a), burstMeta{voice: true, silent: t.partSilent})
			}
			return nil
		}
	}
	return ErrNoCall
}

// EndTX ends the transmission on slot: the last burst is padded with
// silence and the terminator follows.
func (d *Driver) EndTX(slot int) error {
	i, ok := d.slotIndex(slot)
	if !ok {
		return ErrBadSlot
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hat != nil {
		if d.hatCall == 0 {
			return ErrNoCall
		}
		if !d.hatCut {
			d.queueHatLocked(d.hatStat, d.hat.txEnd())
			d.finishStatLocked(d.hatStat, "ended", false)
		}
		d.hatCall, d.hatCut, d.hatStat = 0, false, nil
		return nil
	}
	t := &d.tx[i]
	if t.tx == nil {
		return ErrNoCall
	}
	if !t.cut {
		d.dropTrailingSilenceLocked(i)
		d.queueLocked(i, t.stat, t.tx.End())
		d.finishStatLocked(t.stat, "ended", false)
	}
	t.tx, t.call, t.cut, t.stat = nil, 0, false, nil
	return nil
}

// SendYSF transmits ready YSF frames, header and terminator included, as a
// transmission of its own (radio.YSFSender). It goes behind what is queued,
// and is refused with ErrBusy while a call is open or the queue has no room.
func (d *Driver) SendYSF(call uint64, frames [][]byte) error {
	if !d.s.AllowTX {
		return ErrTXInhibited
	}
	if d.hat == nil || d.s.Hat != ModeYSF || len(frames) == 0 {
		return ErrBadFrame
	}
	out := make([][]byte, len(frames))
	for i, f := range frames {
		var err error
		if out[i], err = YSFData(f); err != nil {
			return err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.open {
		return ErrNotOpen
	}
	if (d.hatCall != 0 && !d.hatCut) || len(d.hq)+len(out) > d.s.QueueLen {
		return ErrBusy
	}
	st := &txStat{slot: 1, start: time.Now(), call: call, offFill: -1}
	d.queueHatLocked(st, out)
	d.finishStatLocked(st, "ended", false)
	return nil
}

// dropTrailingSilenceLocked drops the silent end of the transmission on slot
// i that has not been written to the modem yet: its silent voice bursts at
// the end of the queue and a silent partial burst, so the hat unkeys at the
// last speech instead of playing the call's trailing silence. Only frames
// marked network.VoiceFrame.Silent count, and only at the very end: a burst
// with any other frame, and everything before it, is kept, so a pause
// between words is never shortened. The dropped bursts give their place in
// the superframe back (dmr.TX.Rewind). Called with d.mu held, before the
// terminator is queued.
func (d *Driver) dropTrailingSilenceLocked(i int) {
	t := &d.tx[i]
	if t.tx == nil || t.stat == nil || (t.tx.Partial() > 0 && !t.partSilent) {
		return
	}
	n := 0
	for k := len(t.queue) - 1; k >= 0; k-- {
		m := t.meta[k]
		if t.own[k] != t.stat || !m.voice || !m.silent {
			break
		}
		n++
	}
	part := t.tx.Partial()
	if n == 0 && part == 0 {
		return
	}
	keep := len(t.queue) - n
	t.queue, t.own, t.meta = t.queue[:keep], t.own[:keep], t.meta[:keep]
	t.stat.bursts -= n
	t.tx.Rewind(n, true)
	d.log.Debug("mmdvm: trailing silence dropped", "slot", d.slotNumber(i), "bursts", n, "frames", part)
}

// AbortSlot cuts the transmission on slot short: the bursts still queued for
// it are dropped, a duplex modem is told DMR_ABORT for the slot, and the
// terminator follows at once, so the radios hear the call end and the
// transmitter does not play out seconds of stale audio. The other slot is
// not touched. It is used when the mode behind a call goes away, mid-call or
// while a call that has ended is still queued. The hat modes have no abort
// command: what the modem already holds (about a second) plays out before the
// terminator.
func (d *Driver) AbortSlot(slot int) error {
	i, ok := d.slotIndex(slot)
	if !ok {
		return ErrBadSlot
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hat != nil {
		open := d.hatCall != 0 && !d.hatCut
		cut := len(d.hq) > 0
		// The call the modem has part of stays on the air until the
		// terminator has played; the others end here.
		var playing *txStat
		if d.open && (open || cut) {
			for _, st := range append(d.hqOwn, d.hatStat) {
				if st != nil && st.written > 0 && !st.logged {
					playing = st
					break
				}
			}
		}
		d.dropHatLocked(playing)
		if d.open && (open || cut) {
			if playing != nil {
				playing.bursts = playing.written
			}
			d.queueHatLocked(playing, d.hat.txEnd())
			d.finishStatLocked(playing, "aborted", false)
		}
		return nil
	}
	d.abortSlotLocked(i, "aborted")
	d.poke()
	return nil
}

// abortSlotLocked is AbortSlot with d.mu held; reason is the one logged in
// the slot's "tx done" lines.
func (d *Driver) abortSlotLocked(i int, reason string) {
	t := &d.tx[i]
	var end []dmr.TXFrame
	if t.tx != nil && !t.cut {
		end = t.tx.End()
	}
	if last, ok := t.queuedEnd(); ok {
		end = []dmr.TXFrame{{Burst: last}}
	}
	had := len(t.queue) > 0 || t.tx != nil
	d.dropSlotLocked(i, reason)
	*t = txSlot{}
	if had && d.open && !d.s.DetectOnly {
		d.slotAb[i] = d.duplex
		if d.duplex {
			// DMR_ABORT empties the modem's buffer now; the gap to the
			// next call counts from here.
			now := time.Now()
			d.fifoEnd[i], d.modelEnd[i] = now, now
		}
		d.lastOwn[i] = nil
		d.queueLocked(i, nil, end)
	}
}

// queuedEnd is the terminator still queued for the transmission the modem has
// part of, when that one has already ended (EndTX, the TX timeout, or a newer
// call queued behind it).
func (t *txSlot) queuedEnd() (dmr.Burst, bool) {
	if len(t.own) == 0 {
		return dmr.Burst{}, false
	}
	st := t.own[0]
	if st == nil || st.written == 0 || (st == t.stat && !t.cut) {
		return dmr.Burst{}, false
	}
	k := 0
	for k+1 < len(t.own) && t.own[k+1] == st {
		k++
	}
	if t.meta[k].voice {
		return dmr.Burst{}, false // the queue was full: it never got one
	}
	return t.queue[k], true
}

// dropSlotLocked logs the transmissions of slot i that have not finished
// (the caller then clears the slot).
func (d *Driver) dropSlotLocked(i int, reason string) {
	t := &d.tx[i]
	d.finishStatLocked(t.stat, reason, true)
	for _, st := range t.own {
		d.finishStatLocked(st, reason, true)
	}
}

// finishStatLocked closes st with reason (the first reason stays unless
// force) and logs it once everything it queued has been written, or at once
// with force.
func (d *Driver) finishStatLocked(st *txStat, reason string, force bool) {
	if st == nil || st.logged {
		return
	}
	if !st.closed || force {
		st.closed, st.reason = true, reason
	}
	if !force && st.written < st.bursts {
		return
	}
	st.logged = true
	d.airEndLocked(st, force)
	if st.offPend {
		st.logPend = true // logged once airOffLocked settles the AirOff
		return
	}
	d.logDoneLocked(st)
}

// logDoneLocked logs the "tx done" line of st. Called with d.mu.
func (d *Driver) logDoneLocked(st *txStat) {
	st.logPend = false
	var dur int64
	if !st.last.IsZero() {
		dur = st.last.Sub(st.start).Milliseconds()
	}
	d.log.Info("mmdvm: tx done", "slot", d.slotNumber(st.slot), "src", st.src, "dst", st.dst,
		"private", st.private, "bursts", st.bursts, "written", st.written, "dur", dur,
		"reason", st.reason)
}

// ---- air events ----

// SetAirFunc sets f to receive the air events of the transmissions (see
// radio.AirReporter): AirOn when a transmission's first burst is on the air,
// AirOff when its terminator has played (or at once when it is dropped). AirOn comes from the bursts written
// and BurstDuration per burst (hatFrameTime per frame on a hat mode), moved
// out by the hat's reported fill (fillSyncLocked). AirOff waits for the hat: once the terminator
// is written, for a status reply that reports the slot's buffer empty (never
// before the model's end); when none does within DrainWait of the model's
// end, or the next call follows on the slot at once, the model's end is used.
// Both are delayed by RadioDelay, the radio's own playout. f is called from
// the session's goroutine without the driver's locks held. A nil f stops the
// events.
func (d *Driver) SetAirFunc(f func(radio.AirEvent)) {
	d.mu.Lock()
	d.airFn = f
	d.mu.Unlock()
}

// ReportsAir is true: the transmissions of every hat mode are timed.
func (d *Driver) ReportsAir() bool { return true }

// SetAirTiming changes Settings.CallGap and Settings.RadioDelay (below 0 is
// 0). It applies at once: to the next call's gap and the air events not
// reported yet.
func (d *Driver) SetAirTiming(callGap, radioDelay time.Duration) {
	d.mu.Lock()
	d.s.CallGap, d.s.RadioDelay = max(callGap, 0), max(radioDelay, 0)
	d.mu.Unlock()
	d.poke()
}

// gapWaitLocked reports whether the first burst of st must still wait on
// slot i for Settings.CallGap: until the slot's buffer has been empty that
// long, by the hat's status (or by the model when the hat does not report
// it). It holds any call that would follow the slot's previous one sooner,
// queued behind it or started while it still played; a slot idle that long
// already holds nothing.
func (d *Driver) gapWaitLocked(i int, st *txStat, now time.Time) bool {
	if st == nil || st.written > 0 || st == d.lastOwn[i] || d.s.CallGap <= 0 {
		return false
	}
	end := d.fifoEnd[i]
	switch {
	case !d.drainAt[i].IsZero():
		end = later(d.drainAt[i], end)
	case d.spaceCap[i] > 0 && d.lastOwn[i] != nil:
		// Not reported empty yet: wait for the hat, up to DrainWait past
		// the end by the writes alone (a hat that stopped playing keeps
		// reporting a fill).
		bound := d.modelEnd[i].Add(d.s.DrainWait)
		if now.Before(bound) {
			return true
		}
		if end.After(bound) {
			end = bound
		}
	}
	return now.Before(end.Add(d.s.CallGap))
}

// fillSyncLocked moves each slot's modeled end out to the fill the hat
// reports, once its empty size (spaceCap) is known: the hat holds
// spaceCap - space bursts (space already less the bursts written since the
// status was asked), so its buffer plays out that many BurstDurations from
// now. A duplex hat keys its downlink some time after the first burst and
// can hold twice MaxLead by the writes alone; pacing, the AirOff fallback,
// and the gap all go by what it reports instead. The bursts the model still
// had waiting move with the end (an AirOn not reported yet), and a pending
// AirOff follows the fill while the hat plays it down. Called with d.mu after noteDrainLocked.
func (d *Driver) fillSyncLocked(now time.Time) {
	unit := BurstDuration
	if d.hat != nil {
		unit = hatUnitTime(d.s.Hat)
	}
	for i := range d.fifoEnd {
		if d.spaceCap[i] <= 0 || d.slotAb[i] || (!d.duplex && i != 1) {
			continue
		}
		n := max(d.spaceCap[i]-d.space[i], 0)
		// A fill that neither fell nor took new bursts since the last
		// reply means the hat is not playing the slot (yet). It still
		// holds the writes back, but the slot is cut as stuck once that
		// lasts (playout) and the gap and AirOff do not wait on it past
		// DrainWait.
		if n < d.fillN[i] || d.written[i] != d.fillW[i] {
			d.fillMoved[i] = now
		}
		d.fillN[i], d.fillW[i] = n, d.written[i]
		if n == 0 {
			continue // empty: drainAt's to say when
		}
		// The model starts each burst as soon as it is written, the
		// earliest it can play: the hat can only be later, so its fill
		// moves the end out, never in (an empty slot is drainAt's to say).
		end := now.Add(time.Duration(n) * unit)
		if !end.After(d.fifoEnd[i]) {
			continue
		}
		shift := end.Sub(d.fifoEnd[i])
		if d.fifoEnd[i].IsZero() {
			shift = 0
		}
		d.fifoEnd[i] = end
		for _, st := range d.airQ {
			if st.slot != i {
				continue
			}
			if shift > 0 && !st.onSent && st.onAt.After(now) {
				st.onAt = st.onAt.Add(shift)
			}
			// While the hat plays the call down, its AirOff follows the
			// fill; a fill that stops falling (a hat that never reports
			// the slot empty) leaves it where it was.
			if st.offPend && d.written[i] == st.offW && (st.offFill < 0 || n < st.offFill) {
				st.offModel, st.offFill = later(end, st.onAt), n
			}
		}
	}
}

// airEndLocked schedules the AirOff of st, which has written its last burst
// (force false: it plays out with the modem's buffer) or was dropped (force:
// off now; one that never reached the air reports nothing).
func (d *Driver) airEndLocked(st *txStat, force bool) {
	if st.offDue {
		return
	}
	if st.onAt.IsZero() {
		st.offDue, st.onSent, st.offSent = true, true, true // never on the air: nothing to report
		return
	}
	st.offDue = true
	if force {
		st.offPend = false
		st.offAt = time.Now()
		st.offPure = later(d.modelEnd[st.slot], st.onAt)
		if !st.onSent {
			st.onSent, st.offSent = true, true // dropped before it played: nothing to report
			return
		}
		return
	}
	st.offModel = later(d.fifoEnd[st.slot], st.onAt)
	st.offPure = later(d.modelEnd[st.slot], st.onAt)
	st.offW = d.written[st.slot]
	st.offPend = true
}

// airOffLocked settles the AirOff time of st, whose terminator has been
// written, once the hat says its buffer is empty: the status reply's time
// (never before the model's end), or the model's end (which follows the
// hat's reported fill) when the next call was written behind it at once,
// the hat never said so within DrainWait, or the hat reports no space at
// all. RadioDelay is added. The "tx done" line waiting for it is logged.
// Called with d.mu.
func (d *Driver) airOffLocked(st *txStat, now time.Time) {
	i := st.slot
	var at time.Time
	switch {
	case d.written[i] != st.offW, d.spaceCap[i] <= 0, !now.Before(later(st.offModel, st.offPure).Add(d.s.DrainWait)) && d.drainAt[i].IsZero():
		at = st.offModel
	case !d.drainAt[i].IsZero():
		at = later(d.drainAt[i], st.offModel)
	default:
		return // waiting for the hat
	}
	st.offPend = false
	st.offAt = at.Add(d.s.RadioDelay)
	if st.logPend {
		d.logDoneLocked(st)
	}
}

// airDueLocked moves the air events due by now from airQ to evs.
func (d *Driver) airDueLocked(now time.Time, evs []radio.AirEvent) []radio.AirEvent {
	if len(d.airQ) == 0 {
		return evs
	}
	keep := d.airQ[:0]
	for _, st := range d.airQ {
		if on := st.onAt.Add(d.s.RadioDelay); !st.onSent && !st.onAt.IsZero() && !now.Before(on) {
			st.onSent = true
			evs = append(evs, radio.AirEvent{Kind: radio.AirOn, Slot: d.slotNumber(st.slot), Call: st.call, At: on})
		}
		if st.offPend {
			d.airOffLocked(st, now)
		}
		if st.offDue && !st.offPend && st.onSent && !st.offSent && !now.Before(st.offAt) {
			st.offSent = true
			evs = append(evs, radio.AirEvent{Kind: radio.AirOff, Slot: d.slotNumber(st.slot), Call: st.call, At: st.offAt})
		}
		if !(st.offDue && st.offSent) {
			keep = append(keep, st)
		}
	}
	clear(d.airQ[len(keep):])
	d.airQ = keep
	return evs
}

// emitAir hands evs to the air function, without d.mu held.
func (d *Driver) emitAir(evs []radio.AirEvent) {
	if len(evs) == 0 {
		return
	}
	d.mu.Lock()
	f := d.airFn
	d.mu.Unlock()
	if f == nil {
		return
	}
	for _, ev := range evs {
		f(ev)
	}
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Abort drops every queued burst and stops the transmitter: DMR_ABORT for
// both slots and DMR_START 0 on a duplex modem, then SET_MODE idle.
func (d *Driver) Abort() {
	d.mu.Lock()
	for i := range d.tx {
		d.dropSlotLocked(i, "aborted")
		d.tx[i] = txSlot{}
	}
	d.slotAb = [2]bool{}
	d.dropHatLocked(nil)
	d.abort = d.open && !d.s.DetectOnly
	d.mu.Unlock()
	d.poke()
}

// queueLocked queues bursts that carry no voice of their own (headers, the
// terminator).
func (d *Driver) queueLocked(i int, st *txStat, fs []dmr.TXFrame) {
	d.queueMetaLocked(i, st, fs, burstMeta{})
}

// dropHatLocked forgets the hat mode's transmission and what is queued for it.
// The dropped transmissions are over at once, but for keep, whose end the
// caller queues.
func (d *Driver) dropHatLocked(keep *txStat) {
	for _, st := range append(d.hqOwn, d.hatStat) {
		if st != keep {
			d.finishStatLocked(st, "aborted", true)
		}
	}
	d.hq, d.hqOwn, d.hatStat, d.hatCall, d.hatCut = nil, nil, nil, 0, false
}

// queueHatLocked queues modem frames of a hat mode for the transmission st
// (nil: none, a terminator behind a dropped call).
func (d *Driver) queueHatLocked(st *txStat, fs [][]byte) {
	if len(d.hq) == 0 {
		d.hatMoved = time.Now()
	}
	for _, f := range fs {
		if len(d.hq) >= d.s.QueueLen {
			d.st.Dropped++
			continue
		}
		d.hq, d.hqOwn = append(d.hq, f), append(d.hqOwn, st)
		if st != nil {
			st.bursts++
		}
	}
	if len(fs) > 0 {
		d.poke()
	}
}

// queueMetaLocked queues the bursts of st on slot i, each with meta m.
func (d *Driver) queueMetaLocked(i int, st *txStat, fs []dmr.TXFrame, m burstMeta) {
	t := &d.tx[i]
	for _, f := range fs {
		if len(t.queue) >= d.s.QueueLen {
			d.st.Dropped++
			continue
		}
		if len(t.queue) == 0 {
			t.since = time.Now()
		}
		t.queue = append(t.queue, f.Burst)
		t.own = append(t.own, st)
		t.meta = append(t.meta, m)
		if st != nil {
			st.bursts++
		}
	}
	if len(fs) > 0 {
		d.poke()
	}
}

// ---- run ----

// Run opens the modem, configures it and serves it until ctx ends or Close
// is called. A modem that cannot be opened, refuses its configuration or
// stops answering is closed and opened again after ReopenDelay.
func (d *Driver) Run(ctx context.Context, sink network.Sink) error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return errors.New("mmdvm: already running")
	}
	d.running = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.running = false
		d.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-d.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	d.rxMu.Lock()
	d.sink = sink
	d.rxMu.Unlock()
	select { // a Reopen from before Run has nothing to reopen
	case <-d.reopen:
	default:
	}
	for {
		err := d.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		d.mu.Lock()
		d.st.Reopens++
		d.st.NotFound = errors.Is(err, fs.ErrNotExist)
		if errors.Is(err, errReopen) {
			d.st.Error = ""
		} else {
			d.st.Error = err.Error()
		}
		d.mu.Unlock()
		if errors.Is(err, errReopen) {
			d.log.Info("mmdvm: reopening the modem")
			continue
		}
		d.log.Warn("mmdvm: modem closed", "err", err)
		t := time.NewTimer(d.s.ReopenDelay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-d.reopen:
		case <-t.C:
		}
		t.Stop()
	}
}

// session is one open of the modem.
func (d *Driver) session(ctx context.Context) error {
	port, err := d.s.Open()
	if err != nil {
		return err
	}
	frames := make(chan Frame, 64)
	rdErr := make(chan error, 1)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		d.reader(port, frames, rdErr, done)
	}()
	defer func() {
		d.mu.Lock()
		d.open, d.started, d.abort, d.wake = false, false, false, false
		d.slotAb = [2]bool{}
		d.space = [2]int{}
		d.written = [2]uint64{}
		d.polls = nil
		for i := range d.tx {
			d.dropSlotLocked(i, "aborted")
			d.tx[i] = txSlot{}
		}
		d.fifoEnd, d.modelEnd = [2]time.Time{}, [2]time.Time{}
		d.fillN, d.fillW, d.fillMoved = [2]int{}, [2]uint64{}, [2]time.Time{}
		d.spaceCap, d.drainAt, d.lastOwn = [2]int{}, [2]time.Time{}, [2]*txStat{}
		d.dropHatLocked(nil)
		d.cw = cwState{}
		if r := d.cwq; r != nil {
			d.cwq = nil
			r.res <- ErrNotOpen
		}
		d.st.Open, d.st.TX = false, false
		evs := d.airDueLocked(time.Now(), nil)
		d.mu.Unlock()
		d.emitAir(evs)
		d.serialClear()
		close(done)
		_ = port.Close()
		wg.Wait()
		d.endAllRX()
	}()

	w := &writer{port: port, rxOnly: d.s.RXOnly, blocked: &d.blocked, log: d.log}
	if err := d.startup(ctx, w, frames, rdErr); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	now := time.Now()
	d.mu.Lock()
	d.open = true
	d.st.Open = true
	d.st.NotFound = false
	d.st.Error = ""
	d.st.LastStatus = now
	d.mu.Unlock()
	d.log.Info("mmdvm: modem ready", "protocol", d.proto, "description", d.st.Description,
		"duplex", d.duplex, "detectOnly", d.s.DetectOnly)

	statusT := time.NewTicker(d.s.StatusInterval)
	defer statusT.Stop()
	playT := time.NewTicker(d.s.Playout)
	defer playT.Stop()
	lastStatus := now
	if err := d.poll(w); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			d.shutdown(w, frames, rdErr)
			return ctx.Err()
		case <-d.reopen:
			d.shutdown(w, frames, rdErr)
			return errReopen
		case r := <-d.retuneCh:
			if err := d.doRetune(ctx, w, frames, rdErr, r); err != nil {
				return err
			}
		case err := <-rdErr:
			return err
		case f := <-frames:
			if f.Cmd == CmdGetStatus {
				lastStatus = time.Now()
			}
			d.onFrame(f)
		case <-statusT.C:
			if time.Since(lastStatus) > d.s.Inactivity {
				return ErrNoAnswer
			}
			if err := d.poll(w); err != nil {
				return err
			}
		case <-playT.C:
			if err := d.playout(w); err != nil {
				return err
			}
		case <-d.kick:
			if err := d.playout(w); err != nil {
				return err
			}
		}
	}
}

// poll sends GET_STATUS, noting how many bursts had been written by then.
func (d *Driver) poll(w *writer) error {
	d.mu.Lock()
	if len(d.polls) < 16 {
		d.polls = append(d.polls, d.written)
	}
	d.mu.Unlock()
	return w.write(GetStatus())
}

type writer struct {
	port io.Writer
	// rxOnly drops every frame that can make the modem transmit.
	rxOnly  bool
	blocked *atomic.Uint64
	log     *slog.Logger
}

// txCommand is true for the commands that carry or start a transmission.
func txCommand(cmd byte) bool {
	switch cmd {
	case CmdDMRData1, CmdDMRData2, CmdDMRStart, CmdDMRShortLC,
		CmdDStarHeader, CmdDStarData, CmdDStarEOT,
		CmdYSFData, CmdNXDNData, CmdP25Hdr, CmdP25LDU:
		return true
	}
	return false
}

func (w *writer) write(b ...[]byte) error {
	for _, f := range b {
		if w.rxOnly && len(f) > 2 && txCommand(f[2]) {
			w.blocked.Add(1)
			w.log.Warn("mmdvm: receive-only: transmit frame dropped", "cmd", CommandName(f[2]))
			continue
		}
		if _, err := w.port.Write(f); err != nil {
			return fmt.Errorf("mmdvm: write: %w", err)
		}
	}
	return nil
}

// reader decodes the link. Received DMR goes to the sink at once; every
// other frame goes to the session.
func (d *Driver) reader(port io.Reader, frames chan<- Frame, rdErr chan<- error, done <-chan struct{}) {
	var dec Decoder
	buf := make([]byte, 512)
	for {
		n, err := port.Read(buf)
		if n > 0 {
			dec.Feed(buf[:n], func(f Frame) {
				switch f.Cmd {
				case CmdDMRData1, CmdDMRData2, CmdDMRLost1, CmdDMRLost2:
					d.onRX(f)
				case CmdDStarHeader, CmdDStarData, CmdDStarLost, CmdDStarEOT,
					CmdYSFData, CmdYSFLost, CmdNXDNData, CmdNXDNLost, CmdP25Hdr, CmdP25LDU, CmdP25Lost:
					d.onHatRX(f)
				case CmdDebug1, CmdDebug2, CmdDebug3, CmdDebug4, CmdDebug5, CmdDebugDump:
					d.log.Debug("mmdvm: modem debug", "text", cleanText(f.Payload))
				default:
					select {
					case frames <- f:
					case <-done:
					}
				}
			})
		}
		if err != nil {
			select {
			case rdErr <- fmt.Errorf("mmdvm: read: %w", err):
			default:
			}
			return
		}
	}
}

// startup runs GET_VERSION, SET_FREQ and SET_CONFIG.
func (d *Driver) startup(ctx context.Context, w *writer, frames <-chan Frame, rdErr <-chan error) error {
	if err := sleepCtx(ctx, d.s.BootWait); err != nil {
		return err
	}
	var v Version
	var verr error
	for attempt := 0; attempt < d.s.VersionAttempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, d.s.VersionRetry); err != nil {
				return err
			}
		}
		if err := w.write(GetVersion()); err != nil {
			return err
		}
		f, err := d.await(ctx, frames, rdErr, CmdGetVersion)
		if err != nil {
			verr = err
			if errors.Is(err, errTimeout) {
				continue
			}
			return err
		}
		v, verr = ParseVersion(f.Payload)
		break
	}
	if verr != nil {
		if errors.Is(verr, errTimeout) {
			return errors.New("mmdvm: the modem does not answer GET_VERSION")
		}
		return verr
	}
	if !v.Has(d.s.Hat) {
		return fmt.Errorf("mmdvm: the modem (%s) has no %s", v.Description, ModeName(d.s.Hat))
	}
	b := ParseBoard(v.Description)
	d.mu.Lock()
	d.proto = v.Protocol
	d.st.Protocol, d.st.Description = v.Protocol, v.Description
	d.st.Board, d.st.Firmware, d.st.BuildDate = b.Name, b.Version, b.BuildDate
	d.st.DuplexCapable = b.DuplexCapable
	d.mu.Unlock()

	if d.s.DetectOnly {
		return nil
	}
	if d.s.Freq.RX != 0 || d.s.Freq.TX != 0 {
		if err := d.command(ctx, w, frames, rdErr, SetFreq(d.s.Freq)); err != nil {
			var nak *NAKError
			if errors.As(err, &nak) {
				return fmt.Errorf("%w (%s)", err, FreqHint())
			}
			return err
		}
	}
	cfg, err := SetConfig(v.Protocol, d.s.Modem)
	if err != nil {
		return err
	}
	if err := d.command(ctx, w, frames, rdErr, cfg); err != nil {
		return err
	}
	if d.s.RXOnly || !d.duplex || d.hat != nil {
		// Receive needs the mode: the modem starts idle and a simplex
		// modem only listens in its (DMR or hat) mode.
		return d.command(ctx, w, frames, rdErr, SetMode(d.s.Hat))
	}
	return nil
}

var errTimeout = errors.New("mmdvm: no reply")

// command writes a command that the modem ACKs and waits for the ACK.
func (d *Driver) command(ctx context.Context, w *writer, frames <-chan Frame, rdErr <-chan error, b []byte) error {
	cmd := b[2]
	if err := w.write(b); err != nil {
		return err
	}
	if _, err := d.await(ctx, frames, rdErr, cmd); err != nil {
		if errors.Is(err, errTimeout) {
			return fmt.Errorf("mmdvm: no answer to %s", CommandName(cmd))
		}
		return err
	}
	return nil
}

// await waits ReplyTimeout for the reply to cmd: the frame of that command,
// or an ACK or NAK of it.
func (d *Driver) await(ctx context.Context, frames <-chan Frame, rdErr <-chan error, cmd byte) (Frame, error) {
	t := time.NewTimer(d.s.ReplyTimeout)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case err := <-rdErr:
			return Frame{}, err
		case <-t.C:
			return Frame{}, errTimeout
		case f := <-frames:
			switch f.Cmd {
			case cmd:
				return f, nil
			case CmdACK, CmdNAK:
				if acked, err := ParseAck(f); acked == cmd {
					if err != nil {
						d.countNAK(err)
					}
					return f, err
				}
			}
			d.onFrame(f)
		}
	}
}

func sleepCtx(ctx context.Context, dur time.Duration) error {
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (d *Driver) countNAK(err error) {
	d.mu.Lock()
	d.st.NAKs++
	d.st.Error = err.Error()
	d.mu.Unlock()
}

// onFrame handles a frame outside start-up: status replies, ACKs and NAKs.
func (d *Driver) onFrame(f Frame) {
	switch f.Cmd {
	case CmdGetStatus:
		d.mu.Lock()
		defer d.mu.Unlock()
		s, err := ParseStatus(d.proto, f.Payload)
		if err != nil {
			d.log.Debug("mmdvm: bad status", "err", err)
			return
		}
		// The reply counts the bursts written before its GET_STATUS; the
		// ones written since then are not in it yet.
		since := d.written
		if len(d.polls) > 0 {
			since = d.polls[0]
			d.polls = d.polls[1:]
		}
		d.space = [2]int{s.DMRSpace1 - int(d.written[0]-since[0]), s.DMRSpace2 - int(d.written[1]-since[1])}
		raw := [2]int{s.DMRSpace1, s.DMRSpace2}
		if d.hat != nil {
			raw = [2]int{0, d.hat.space(s)} // the one queue of a hat mode
			d.space[1] = raw[1] - int(d.written[1]-since[1])
		}
		now := time.Now()
		d.noteDrainLocked(raw, since, now)
		if d.s.AllowTX {
			d.fillSyncLocked(now)
		}
		d.st.Mode = int(s.Mode)
		d.st.State = ModeName(s.Mode)
		d.st.Flags = int(s.Flags)
		if d.proto < 2 {
			d.st.Modes = ModeNames(s.EnabledModes)
		}
		if s.Flags&FlagRXOverflow != 0 && !d.st.RXOverflow {
			d.st.RXOverflows++
		}
		if s.Flags&FlagTXOverflow != 0 && !d.st.TXOverflow {
			d.st.TXOverflows++
		}
		d.st.TX = s.TX()
		d.st.ADCOverflow = s.Flags&FlagADCOverflow != 0 && d.proto >= 2
		d.st.RXOverflow = s.Flags&FlagRXOverflow != 0
		d.st.TXOverflow = s.Flags&FlagTXOverflow != 0
		d.st.Lockout = s.Flags&FlagLockout != 0 && d.proto >= 2
		d.st.DACOverflow = s.Flags&FlagDACOverflow != 0 && d.proto >= 2
		d.st.CarrierDetect = s.Flags&FlagCD != 0 && d.proto >= 2
		d.st.Space = d.space
		d.st.LastStatus = time.Now()
	case CmdSerialData:
		d.serialIn(f.Payload)
	case CmdACK:
	case CmdNAK:
		acked, err := ParseAck(f)
		if err != nil {
			d.log.Debug("mmdvm: NAK", "err", err)
			d.countNAK(err)
			if acked == CmdSendCWID {
				d.cwNAK(err)
			}
		}
	default:
		d.log.Debug("mmdvm: unexpected frame", "frame", f.String())
	}
}

// noteDrainLocked learns each slot's empty buffer size from the free space a
// status reply reports (raw) and notes when a slot's buffer is reported
// empty: the reply's GET_STATUS went out after the slot's last write
// (written then, since, is still the count) and it reports the most space
// seen. Called with d.mu.
func (d *Driver) noteDrainLocked(raw [2]int, since [2]uint64, now time.Time) {
	for i := range raw {
		d.spaceCap[i] = max(d.spaceCap[i], raw[i])
		if d.spaceCap[i] > 0 && raw[i] >= d.spaceCap[i] && d.written[i] == since[i] && d.drainAt[i].IsZero() {
			d.drainAt[i] = now
		}
	}
}

// playout sends the abort sequence, starts or stops the duplex downlink and
// writes queued bursts as the modem's free space allows.
func (d *Driver) playout(w *writer) error {
	now := time.Now()
	d.checkRXTimeout(now)

	var out [][]byte
	var evs []radio.AirEvent
	d.mu.Lock()
	d.cutTimedOutLocked(now)
	d.cutStuckHatLocked(now)
	if d.abort {
		d.abort = false
		d.slotAb = [2]bool{}
		for i := range d.tx {
			d.dropSlotLocked(i, "aborted")
			d.tx[i] = txSlot{}
		}
		d.fifoEnd, d.modelEnd = [2]time.Time{}, [2]time.Time{}
		d.lastOwn = [2]*txStat{}
		if d.duplex {
			out = append(out, DMRAbort(1), DMRAbort(2), DMRStart(false))
			if d.started {
				d.log.Info("mmdvm: duplex tx off", "reason", "abort")
			}
		}
		out = append(out, SetMode(ModeIdle))
		if d.hat != nil {
			out = append(out, SetMode(d.s.Hat))
			d.dropHatLocked(nil)
		}
		d.started, d.wake, d.stallOff = false, false, false
	}
	// A CW ID owns the modem until it is over: calls queue behind it.
	out = append(out, d.cwStepLocked(now)...)
	var cwTaken *cwReq
	if r := d.cwq; r != nil && !d.cw.on {
		d.cwq = nil
		if d.idleLocked(now) {
			cwTaken = r
			out = append(out, d.cwStartLocked(now, r)...)
		} else { // a call was queued since the request: it goes first
			r.res <- ErrBusy
		}
	}
	cwBusy := d.cw.on
	if d.hat == nil && d.s.AllowTX {
		d.cutStuckLocked(now)
	}
	if d.hat != nil && d.s.AllowTX && !cwBusy {
		for len(d.hq) > 0 && d.space[1] > hatCost(d.hq[0]) {
			f, st := d.hq[0], d.hqOwn[0]
			c, long := hatCost(f), hatFrameTime(d.s.Hat, f)
			out = append(out, f)
			d.hq, d.hqOwn = d.hq[1:], d.hqOwn[1:]
			d.space[1] -= c
			d.written[1] += uint64(c)
			d.drainAt[1] = time.Time{}
			d.lastAct, d.hatMoved = now, now
			onAir := later(d.fifoEnd[1], now) // when this frame starts to play
			d.fifoEnd[1] = onAir.Add(long)
			d.modelEnd[1] = later(d.modelEnd[1], now).Add(long)
			d.wroteLocked(st, onAir, now)
		}
	}
	queued := false
	for i := range d.tx {
		if len(d.tx[i].queue) > 0 {
			queued = true
		}
	}
	if d.duplex && d.s.AllowTX && !d.started && (queued || d.wake) && !cwBusy {
		out = append(out, SetMode(ModeDMR), DMRStart(true))
		d.started, d.stallOff = true, false
		d.lastAct = now
		d.log.Info("mmdvm: duplex tx on")
	}
	d.wake = false
	for i := range d.tx {
		if d.slotAb[i] {
			// The modem's FIFO for the slot is empty after DMR_ABORT; the
			// next status reply says how much room there is.
			d.slotAb[i] = false
			d.space[i] = 0
			out = append(out, DMRAbort(i+1))
		}
	}
	// A call whose AirOff the hat's last status reply settles is settled
	// before the next call's bursts are written behind it.
	for _, st := range d.airQ {
		if st.offPend {
			d.airOffLocked(st, now)
		}
	}
	for i := range d.tx {
		t := &d.tx[i]
		if len(t.queue) == 0 {
			continue
		}
		if d.space[i] <= 1 {
			continue
		}
		if cwBusy { // the call waits for the CW ID, and is not stuck
			t.since = now
			d.lastAct = now
			continue
		}
		lead := d.fifoEnd[i].Sub(now)+BurstDuration > d.s.MaxLead
		gap := !lead && d.gapWaitLocked(i, t.own[0], now)
		if lead || gap {
			// The modem holds MaxLead ahead of the air already (by its
			// reported fill when known), or the call waits for the gap
			// behind the previous one: the burst waits, and the slot
			// counts as moving (it is not stuck), unless only a hat
			// fill that has stopped moving holds it.
			if gap || d.modelEnd[i].Sub(now)+BurstDuration > d.s.MaxLead || now.Sub(d.fillMoved[i]) <= d.s.StallTimeout+d.s.StatusInterval {
				t.since = now
			}
			d.lastAct = now
			continue
		}
		b, st := t.queue[0], t.own[0]
		t.queue, t.own, t.meta = t.queue[1:], t.own[1:], t.meta[1:]
		t.since = now
		d.space[i]--
		d.written[i]++
		d.drainAt[i], d.lastOwn[i] = time.Time{}, st
		out = append(out, DMRData(i+1, 0, &b))
		d.lastAct = now
		onAir := later(d.fifoEnd[i], now) // when this burst starts to play
		d.fifoEnd[i] = onAir.Add(BurstDuration)
		d.modelEnd[i] = later(d.modelEnd[i], now).Add(BurstDuration)
		d.wroteLocked(st, onAir, now)
	}
	evs = d.airDueLocked(now, evs)
	if d.duplex && d.started && !queued && d.txDoneLocked(0) && d.txDoneLocked(1) && now.Sub(d.lastAct) > d.s.TXHang {
		// Back to idle as well: the modem only reports the radio's wake-up
		// call while it is idle, and it switches to DMR by itself when the
		// next burst arrives.
		out = append(out, DMRStart(false), SetMode(ModeIdle))
		d.started = false
		reason := "idle"
		if d.stallOff {
			reason = "stall"
		}
		d.stallOff = false
		d.log.Info("mmdvm: duplex tx off", "reason", reason)
	}
	if f := d.serialFrameLocked(now); f != nil {
		out = append(out, f)
	}
	d.mu.Unlock()
	err := w.write(out...)
	if cwTaken != nil {
		cwTaken.res <- err
	}
	d.emitAir(evs)
	return err
}

// wroteLocked records a burst (or hat frame) of st written to the modem now
// and on the air at onAir. Called with d.mu held.
func (d *Driver) wroteLocked(st *txStat, onAir, now time.Time) {
	if st == nil {
		return
	}
	if st.onAt.IsZero() {
		st.onAt = onAir
		d.airQ = append(d.airQ, st)
	}
	st.written++
	st.last = now
	if st.closed {
		d.finishStatLocked(st, st.reason, false)
	}
}

// txDoneLocked is true when queue i has no transmission in progress (one cut
// by the TX timeout counts as done). Called with d.mu held.
func (d *Driver) txDoneLocked(i int) bool { return d.tx[i].tx == nil || d.tx[i].cut }

// SetTXTimeout changes the longest one transmission may last (0 or less
// takes DefaultTXTimeout). It applies to transmissions already running.
func (d *Driver) SetTXTimeout(t time.Duration) {
	if t <= 0 {
		t = DefaultTXTimeout
	}
	d.mu.Lock()
	d.s.TXTimeout = t
	d.mu.Unlock()
}

// SetVoiceLevelDb changes the DMR or P25 voice level (see Settings.VoiceLevelDb).
// It applies at once, including to a call in progress: the next voice
// frame written uses the new level.
func (d *Driver) SetVoiceLevelDb(db int) {
	d.mu.Lock()
	d.s.VoiceLevelDb = db
	d.mu.Unlock()
}

// cutTimedOutLocked ends a transmission that has run longer than TXTimeout:
// the terminator is queued and the rest of the call's audio is dropped. It
// is also the place the hat's keying is bounded when the network never ends
// a call. Called with d.mu held.
func (d *Driver) cutTimedOutLocked(now time.Time) {
	if d.hatCall != 0 && !d.hatCut && now.Sub(d.hatStart) > d.s.TXTimeout {
		d.hatCut = true
		d.st.TXTimeouts++
		d.log.Warn("mmdvm: transmission cut by the TX timeout", "hat", ModeName(d.s.Hat), "timeout", d.s.TXTimeout)
		d.queueHatLocked(d.hatStat, d.hat.txEnd())
		d.finishStatLocked(d.hatStat, "cut", false)
	}
	for i := range d.tx {
		t := &d.tx[i]
		if t.tx == nil || t.cut || now.Sub(t.start) <= d.s.TXTimeout {
			continue
		}
		t.cut = true
		d.st.TXTimeouts++
		d.log.Warn("mmdvm: transmission cut by the TX timeout", "slot", d.slotNumber(i), "timeout", d.s.TXTimeout)
		d.queueLocked(i, t.stat, t.tx.End())
		d.finishStatLocked(t.stat, "cut", false)
	}
}

// cutStuckLocked is the safety cutoff of the DMR transmit path, with d.mu
// held and the modem open. A slot whose queued bursts the modem has taken
// none of for StallTimeout is dropped like AbortSlot does. On a duplex modem,
// a transmission that was started and never ended, with nothing written on
// either slot for TXHang plus StallTimeout, is ended the same way, so the
// idle check can turn the transmitter off. A call that keeps writing bursts
// moves lastAct and the slot's since, so it is never touched; a received
// call only keeps the downlink up and has no transmission to end.
func (d *Driver) cutStuckLocked(now time.Time) {
	for i := range d.tx {
		t := &d.tx[i]
		if len(t.queue) == 0 || now.Sub(t.since) <= d.s.StallTimeout {
			continue
		}
		counted := false
		for _, st := range t.own {
			counted = counted || st != nil
		}
		if !counted { // only the terminator of an earlier cutoff is left
			t.queue, t.own, t.meta = nil, nil, nil
			continue
		}
		d.log.Warn("mmdvm: modem accepted no bursts for 2s, dropping the slot's transmission",
			"slot", d.slotNumber(i), "space", d.space[i])
		d.abortSlotLocked(i, "stall")
		d.stallOff = true
	}
	if !d.duplex || !d.started || now.Sub(d.lastAct) <= d.s.TXHang+d.s.StallTimeout {
		return
	}
	for i := range d.tx {
		if d.txDoneLocked(i) {
			continue
		}
		d.log.Warn("mmdvm: transmission left open with nothing to send, ending it", "slot", d.slotNumber(i))
		d.abortSlotLocked(i, "timeout")
		d.stallOff = true
	}
}

// cutStuckHatLocked is the same cutoff for a hat mode: when the modem has had
// no room for the queued frames for StallTimeout the call is dropped and the
// modem set idle and back to its mode. A CW ID holds the queue, which is not
// a stall. Called with d.mu held.
func (d *Driver) cutStuckHatLocked(now time.Time) {
	if d.hat == nil || len(d.hq) == 0 {
		return
	}
	if d.cw.on {
		d.hatMoved = now
		return
	}
	if now.Sub(d.hatMoved) <= d.s.StallTimeout {
		return
	}
	d.log.Warn("mmdvm: modem accepted no frames, dropping the transmission",
		"hat", ModeName(d.s.Hat), "after", d.s.StallTimeout, "space", d.space[1])
	d.dropHatLocked(nil)
	d.abort = true
}

// shutdown stops transmission before the port closes. A detect-only
// driver never configured the modem and sends nothing.
// It waits (up to ReplyTimeout) for the modem's ACK of the final idle, so the
// port is not closed on a command the modem has not taken yet.
func (d *Driver) shutdown(w *writer, frames <-chan Frame, rdErr <-chan error) {
	if d.s.DetectOnly {
		return
	}
	var out [][]byte
	if d.duplex {
		out = append(out, DMRAbort(1), DMRAbort(2), DMRStart(false))
		d.log.Info("mmdvm: duplex tx off", "reason", "abort")
	}
	if len(out) > 0 {
		_ = w.write(out...)
	}
	_ = d.command(context.Background(), w, frames, rdErr, SetMode(ModeIdle))
}

// ---- receive ----

func (d *Driver) onRX(f Frame) {
	var i int
	switch f.Cmd {
	case CmdDMRData1, CmdDMRLost1:
		i = 0
	default:
		i = 1
	}
	if !d.duplex {
		i = 1 // a simplex modem reports everything on DMR_DATA2
	}
	if f.Cmd == CmdDMRLost1 || f.Cmd == CmdDMRLost2 {
		d.rxMu.Lock()
		d.monitor(RXEvent{Kind: RXLost, Slot: d.slotNumber(i), Time: time.Now()})
		d.endRXLocked(i)
		d.rxMu.Unlock()
		return
	}
	df, err := ParseDMRData(f)
	if err != nil {
		return
	}
	ft, v, err := ParseControl(df.Control)
	if err != nil {
		return
	}
	now := time.Now()
	d.mu.Lock()
	if d.duplex && d.s.AllowTX && !d.started {
		d.wake = true
	} else if d.started {
		d.lastAct = now
	}
	d.mu.Unlock()
	if d.duplex {
		d.poke()
	}

	d.rxMu.Lock()
	defer d.rxMu.Unlock()
	r := &d.rx[i]
	res := r.rx.Push(ft, v, &df.Burst)
	if !r.active && now.Sub(r.last) > time.Second {
		r.q = newRFCount() // stray bursts of long ago are not this call's
	}
	r.q.burst(ft, v, res.FECErrors, now)
	r.last = now
	d.monitor(RXEvent{Kind: RXBurst, Slot: d.slotNumber(i), Time: now, Voice: res.HasVoice,
		FECErrors: res.FECErrors, FECBits: voiceBits(res.HasVoice)})
	if res.LCValid {
		if r.active && (res.LC.Src != r.lc.Src || res.LC.Dst != r.lc.Dst || res.LC.FLCO != r.lc.FLCO) {
			d.endRXLocked(i)
		}
		if !r.active {
			d.ids++
			r.active, r.call, r.lc, r.seq, r.since = true, d.ids, res.LC, 0, now
			d.rxCall = &radio.RXCall{Slot: d.slotNumber(i), Src: res.LC.Src, Dst: res.LC.Dst,
				Private: res.LC.Private(), Since: now}
			d.monitor(RXEvent{Kind: RXCallStart, Slot: d.slotNumber(i), Time: now,
				Src: res.LC.Src, Dst: res.LC.Dst, Private: res.LC.Private()})
			d.sinkHeader(network.CallHeader{Call: r.call, Src: strconv.FormatUint(uint64(res.LC.Src), 10),
				SrcID: res.LC.Src, TG: res.LC.Dst, Slot: d.slotNumber(i), Private: res.LC.Private()})
		}
	}
	if res.HasVoice && r.active {
		for k := range res.Voice {
			d.sinkVoice(network.VoiceFrame{Call: r.call, Seq: r.seq, Codec: network.CodecAMBE,
				Data: append([]byte(nil), res.Voice[k][:]...)})
			r.seq++
		}
	}
	if res.End {
		d.endRXLocked(i) // Push has reset the parser
	}
}

func (d *Driver) sinkHeader(h network.CallHeader) {
	if d.sink != nil {
		d.sink.Header(h)
	}
}

func (d *Driver) sinkVoice(f network.VoiceFrame) {
	if d.sink != nil {
		d.sink.Voice(f)
	}
}

// endRXLocked ends the received call on queue i, if any.
func (d *Driver) endRXLocked(i int) {
	r := &d.rx[i]
	r.rx.Reset()
	q := r.q.quality()
	r.q = newRFCount()
	if d.hat != nil {
		d.hat.rxReset()
	}
	if !r.active {
		return
	}
	r.active = false
	d.rxCall = nil
	d.lastRX = &radio.RXCall{Slot: d.slotNumber(i), Src: r.lc.Src, Dst: r.lc.Dst, Private: r.lc.Private(),
		Since: r.since, End: time.Now(), Quality: q}
	d.monitor(RXEvent{Kind: RXCallEnd, Slot: d.slotNumber(i), Time: time.Now(), Src: r.lc.Src, Dst: r.lc.Dst})
	if d.sink != nil {
		d.sink.End(r.call)
	}
}

func (d *Driver) checkRXTimeout(now time.Time) {
	d.rxMu.Lock()
	defer d.rxMu.Unlock()
	// A hat holding voice for late entry starts the call when the hold
	// runs out, and ends it at once when its frames stopped for longer
	// than the receive timeout. That comes first, so a held call started
	// at the end of its hold times out in the same check.
	if t, ok := d.hat.(hatTicker); ok {
		t.tick(hatRX{d: d, now: now})
	}
	for i := range d.rx {
		if d.rx[i].active && now.Sub(d.rx[i].last) > d.s.RXTimeout {
			d.endRXLocked(i)
		}
	}
}

func (d *Driver) endAllRX() {
	d.rxMu.Lock()
	defer d.rxMu.Unlock()
	for i := range d.rx {
		d.endRXLocked(i)
	}
}
