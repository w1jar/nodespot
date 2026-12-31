// Package rf is the node's RF endpoint for a digital radio (an MMDVM
// modem). It owns the radio's slots and routes calls between the radio and
// the mode linked to each slot, passing coded frames through with no
// vocoder (mode.FrameMode). It runs contention (first come first served,
// RF wins ties), the hang time, the TX timeouts, the frame timeout, the
// loop guard and a short prebuffer with silence fill for network jitter.
//
// Slot rules, per slot:
//
//   - Idle: the first call, RF or network, takes the slot.
//   - RF call: a network call on the slot is busy and dropped. The RF call
//     goes to the slot's mode (SendHeader, SendFrame, EndFrames).
//   - Network call, still prebuffering: an RF key-up wins and the network
//     call is dropped.
//   - Network call on the air: an RF key-up is busy and dropped (the
//     handheld cannot hear the network call while it transmits anyway).
//   - Hang: after a call ends the slot stays reserved for Hang for the
//     same source: RF after an RF call, the network after a network call.
//     A network call that starts during RF hang is not dropped: it waits
//     for the hang to end (an echo or parrot reply starts right after the
//     user unkeys), then goes on the air with everything it buffered. An RF
//     key-up during that wait takes the slot and drops the network call.
//   - TX timeout: an RF call longer than TXTimeout is ended on the network
//     and its remaining frames dropped; a network call longer than
//     TXTimeout is ended on the radio and the slot is held until the
//     network call ends.
//   - Unlink (the active mode changes): a network call on the air is cut
//     short with the radio's AbortSlot when it has one (the queued frames
//     are dropped and the call ends at once), otherwise ended behind its
//     queued frames; a call still prebuffering is dropped.
//   - Frame timeout: an RF call with no frame for FrameTimeout ends. A
//     network call is given NetFrameTimeout, as internet links pause longer
//     (the radio is fed silence meanwhile). A network call that ends that way
//     is remembered: if its voice resumes while the slot still hangs for it,
//     it goes back on the air with the same header.
//   - Loop guard: a network call whose source ID is that of the slot's RF
//     call that ended within LoopGuard is dropped, and so is an RF call
//     whose source ID is that of the network call the slot sent to RF
//     within LoopGuard. (While a call is up the other side is busy
//     anyway.)
//
// When Run's context ends, RF calls are ended on their networks and the
// radio's transmitter is stopped (Abort).
package rf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// Defaults.
const (
	DefaultHang         = 500 * time.Millisecond // advanced.hangMs
	DefaultTXTimeout    = 180 * time.Second      // advanced.txTimeoutS
	DefaultFrameTimeout = 300 * time.Millisecond // the DV DefaultTxTimeout
	// DefaultNetFrameTimeout is how long a network call may pause before it
	// ends on the air: internet links stall longer than DefaultFrameTimeout.
	DefaultNetFrameTimeout = 1500 * time.Millisecond
	DefaultLoopGuard       = 2 * time.Second
	DefaultPrebuffer       = 3 // AMBE frames, one burst
	DefaultSimplexSlot     = 2
)

// Errors.
var (
	ErrNoSlot   = errors.New("rf: no such slot")
	ErrLinked   = errors.New("rf: the mode is already linked to another slot")
	ErrNoFrames = errors.New("rf: the mode does not carry AMBE frames")
	ErrRunning  = errors.New("rf: already running")
)

// Config configures an Endpoint. Zero values take the defaults.
type Config struct {
	Hang         time.Duration
	TXTimeout    time.Duration
	FrameTimeout time.Duration
	// NetFrameTimeout ends a network call with no frame for this long
	// (default 1.5 s); FrameTimeout applies to RF calls.
	NetFrameTimeout time.Duration
	LoopGuard       time.Duration
	// Prebuffer is how many network frames are held before the radio
	// starts transmitting a network call.
	Prebuffer int
	// SimplexSlot is the slot number of a one-slot radio (default 2).
	SimplexSlot int
	// Codec is the codec of the frames the radio carries: network.CodecAMBE
	// (the zero value: DMR, YSF DN, NXDN), network.CodecIMBE (P25) or
	// network.CodecDStar. A
	// mode linked to a slot must carry the same codec, and network frames
	// of the other codec (YSF Voice FR) are dropped with a log line.
	Codec network.Codec
	// ReceiveOnly makes the endpoint carry RF calls to the network only:
	// network calls are not sent to the radio (they are ignored, so they
	// neither take the slot nor fail on the radio). Use it with a radio
	// that cannot transmit.
	ReceiveOnly bool
	// Tick is the housekeeping interval (20 ms).
	Tick   time.Duration
	Now    func() time.Time
	Logger *slog.Logger
}

func (c *Config) defaults() {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&c.Hang, DefaultHang)
	def(&c.TXTimeout, DefaultTXTimeout)
	def(&c.FrameTimeout, DefaultFrameTimeout)
	def(&c.NetFrameTimeout, DefaultNetFrameTimeout)
	def(&c.LoopGuard, DefaultLoopGuard)
	def(&c.Tick, audio.FrameDuration)
	if c.Prebuffer <= 0 {
		c.Prebuffer = DefaultPrebuffer
	}
	if c.SimplexSlot != 1 {
		c.SimplexSlot = DefaultSimplexSlot
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
}

// State is what a slot is doing.
type State string

// Slot states.
const (
	StateIdle    State = "idle"
	StateRF      State = "rf"      // an RF call goes to the network
	StatePending State = "pending" // a network call is prebuffering
	StateNet     State = "net"     // a network call is on the air
	StateHang    State = "hang"
)

// SlotStatus is a snapshot of one slot.
type SlotStatus struct {
	Slot  int    `json:"slot"`
	Mode  string `json:"mode,omitempty"`
	State State  `json:"state"`
	// HangRF is the side the hang is reserved for (true: after an RF call).
	HangRF bool      `json:"hangRf,omitempty"`
	SrcID  uint32    `json:"srcId,omitempty"`
	TG     uint32    `json:"tg,omitempty"`
	Since  time.Time `json:"since,omitempty"`

	Busy     uint64 `json:"busy"`     // calls dropped because the slot was in use
	Loops    uint64 `json:"loops"`    // calls dropped by the loop guard
	Timeouts uint64 `json:"timeouts"` // calls cut by the TX timeout
	Filled   uint64 `json:"filled"`   // silence frames sent for missing network frames
	Stalls   uint64 `json:"stalls"`   // network calls ended on the air because no frame arrived for NetFrameTimeout
	Errors   uint64 `json:"errors"`   // radio or mode calls that failed
	// NoMode counts RF calls heard while no mode is linked to the slot:
	// shown when no mode is selected, dropped when the selected mode cannot
	// carry them. Either way they are not passed on.
	NoMode uint64 `json:"noMode"`
	// NetSkipped counts network calls ignored because the radio only
	// receives (Config.ReceiveOnly).
	NetSkipped uint64 `json:"netSkipped"`

	// Over is the radio's transmission in progress, else its last one.
	Over Over `json:"-"`
}

// Over tells what became of a transmission of the radio.
type Over struct {
	// N counts the slot's transmissions, 0 before the first. A Wires-X
	// command heard in one counts as another.
	N  uint64
	On bool // in progress
	// Sent: the mode took it. Unlinked: it goes nowhere, as the mode has
	// nothing linked (mode.ErrNothingLinked). Neither: it is not for the
	// network, or is not passed on for another reason.
	Sent, Unlinked bool
	// Talk is how long there was voice, set when it has ended.
	Talk time.Duration
}

type rfEvent struct {
	kind  mode.FrameKind
	wx    *wiresx.Request // a Wires-X command heard in the call; kind is unset
	ds    *dstar.Command  // a D-Star link command from callsign h.Src; kind is unset
	h     network.CallHeader
	f     network.VoiceFrame
	call  uint64
	voice bool
}

type slot struct {
	n int
	m mode.FrameMode
	// linkedAt is when m took the slot: an RF call the radio keyed up
	// before it (network.CallHeader.Keyed) is not passed to m.
	linkedAt time.Time

	state  State
	since  time.Time
	hangRF bool
	until  time.Time // hang end

	// holdUntil is set while a network call that began during RF hang
	// waits for the hang to end; zero otherwise.
	holdUntil time.Time

	// quietUntil is the end of the RF hang plus NoticeGuard after the
	// radio's own call: the node's own calls (Announce, PrivateNotice)
	// do not start before it.
	quietUntil time.Time

	// RF call.
	rfCall  uint64 // the radio's call id
	rfHdr   network.CallHeader
	rfStart time.Time
	rfLast  time.Time
	rfNet   bool // the mode took the header
	rfCut   bool // TX timeout: the rest is dropped
	rfGone  uint64
	rfBare  bool // no mode is selected: the call is shown, not passed on
	// rfGain shifts the level of the RF call's AMBE+2 frames on their way to
	// the mode by the fixed outgoing level (see SetOutLevel); nil: unchanged.
	rfGain *dmr.GainAdjuster
	over   Over // see SlotStatus.Over

	// Network call.
	netCall  uint64 // the mode's call id
	netHdr   network.CallHeader
	netStart time.Time
	netLast  time.Time
	netCut   bool // TX timeout: held until the network call ends
	// netStalled is set when the network call ended on the air for lack of
	// frames (netCall and netHdr are kept): a late voice frame of the same
	// call puts it back on the air while the slot still hangs for it.
	netStalled bool
	pre        []qframe
	foreign    uint64 // network frames of the wrong codec this call
	txCall     uint64 // our call id on the radio
	txStart    time.Time
	txFrames   int

	// netQueued is set once a network call was put on the air: the radio may
	// still be playing its queue after the call ended here (a held call's
	// whole queue is written at once). Link then cuts it. The node's own
	// calls (Announce, PrivateNotice, WiresXReply) clear it: they are not
	// cut.
	netQueued bool

	// annCall is the id of the node's own announcement on the air (see
	// Announce), 0 when none: the slot is its until it ends.
	annCall uint64

	// wx is the Wires-X command being answered, and what the network does
	// meanwhile (see SetWiresX).
	wx wxState

	// netTapOn is set for a network call whose frames are copied to the
	// net tap (see SetNetTap).
	netTapOn bool
	// fol is the follower and limiter of a network call that SetLevelFollow
	// levels (nil for any other call), gm its gain index meter, folDone whether
	// Done was told, heldFor how long the call was held.
	fol     *Follower
	gm      *gainReader
	folDone bool
	heldFor time.Duration
	// spoke is set once a followed call has had its first speech frame: its
	// frames before it (the leading silence) are dropped, and the radio is not
	// keyed until it (the speech gate, see SetLevelFollow). A call that is not
	// followed, or resumed after a stall, is not gated.
	spoke bool
	// hold is set for a network call the leveler holds (see SetLevelFollow):
	// from its first speech frame (holdStart; zero before it) the call is held
	// (holding), its frames queued in pre, until the leveler decides.
	hold      bool
	holdStart time.Time
	// aired is set once the call's transmission was started on the radio (the
	// "no audio" report is for a call that never was).
	aired bool

	// Loop guard.
	lastRFSrc  uint32
	lastRFEnd  time.Time
	lastNetSrc uint32
	lastNetEnd time.Time

	st SlotStatus
}

// Endpoint is the RF endpoint of one digital radio.
type Endpoint struct {
	r   radio.DigitalRadio
	cfg Config
	log *slog.Logger

	rfEv   chan rfEvent
	relink chan struct{}
	calls  chan func()

	mu      sync.Mutex
	slots   []*slot
	running bool
	ids     uint64
	dropped uint64

	// blocked names the selected mode that cannot carry RF calls ("": none
	// is selected). unlinkedHint is advice for the log when none is.
	blocked      string
	unlinkedHint string
	onTalk       func(mode.Event)
	// modeSwitch sees the header of every RF call first (see SetModeSwitch).
	modeSwitch func(network.CallHeader) bool
	// wiresX answers the Wires-X commands of a YSF radio (see SetWiresX).
	wiresX func(token uint64, r wiresx.Request)
	// dstarCmd takes the link commands of a D-Star radio (see SetDStarCommand).
	dstarCmd func(from string, c dstar.Command)
	// callText is told of every D-Star call put on the air (see SetCallText).
	callText func(src string, set func(text string) bool)
	// tap sees a copy of the RF voice frames (see SetTap).
	tap func(TapEvent)
	// outDb is the outgoing level of the radio's own calls (see SetOutLevel).
	outDb float64
	// netTap sees a copy of the DMR network's frames to the radio (see
	// SetNetTap); radioSrc is the source ID of the radio's last RF call.
	netTap   func(NetTapEvent)
	netSent  func(NetSentEvent) // see SetNetSent
	radioSrc uint32
	// radioCall is the StationCall of the radio's last RF call's callsign
	// ("" when none yet), the radioSrc of YSF.
	radioCall string
	// echoRoom says whether a Beacon call is in an echo room (SetEchoRoom).
	echoRoom func(mode.FrameMode, network.CallHeader) bool
	// beaconAir is how a Beacon call's header is shown to the radio (SetBeaconAir).
	beaconAir BeaconAir
	// levelFollow levels the other tapped network calls (see SetLevelFollow).
	levelFollow *LevelFollow
	// air reports when the network calls are on the air (see SetAirHandler).
	air airState
	// txAt is when the endpoint last started a transmission (a network call, an
	// announcement or a notice); see Activity.
	txAt time.Time
}

// SetCallText sets f to be told of each call of the D-Star network the radio
// starts to transmit, with the caller's callsign. set gives the radio a text
// to show with that call; it returns false when the call is over. f is called
// with the endpoint's lock held: it must be quick and call set elsewhere.
func (e *Endpoint) SetCallText(f func(src string, set func(text string) bool)) {
	e.mu.Lock()
	e.callText = f
	e.mu.Unlock()
}

// SetDStarCommand sets f to receive the link and unlink commands of a D-Star
// radio, with the callsign it sent. f is called with the endpoint's lock held
// in the endpoint's loop: it must be quick and must not call the endpoint.
// Nil: commands are ignored.
func (e *Endpoint) SetDStarCommand(f func(from string, c dstar.Command)) {
	e.mu.Lock()
	e.dstarCmd = f
	e.mu.Unlock()
}

// SetModeSwitch sets f to see the header of every RF call before anything
// else does. When f returns true the call is the radio's own request (a
// private call to a mode code): it is swallowed, nothing of it reaches the
// linked mode, and it shows as no talker. f is called with the endpoint's lock
// held in the endpoint's loop: it must be quick and must not call the
// endpoint (start any work on another goroutine). A call that is not a new RF
// call (the slot is busy with the network's) never reaches f.
func (e *Endpoint) SetModeSwitch(f func(network.CallHeader) bool) {
	e.mu.Lock()
	e.modeSwitch = f
	e.mu.Unlock()
}

// SetTimers changes the hang time and the TX timeout (a value of 0 or less
// takes the default). A call on the air keeps the hang it was given; the
// TX timeout applies to calls already running too.
func (e *Endpoint) SetTimers(hang, txTimeout time.Duration) {
	if hang <= 0 {
		hang = DefaultHang
	}
	if txTimeout <= 0 {
		txTimeout = DefaultTXTimeout
	}
	e.mu.Lock()
	e.cfg.Hang, e.cfg.TXTimeout = hang, txTimeout
	e.mu.Unlock()
}

// SetUnlinked tells the endpoint why a slot has no mode. blocked is the
// selected mode that cannot carry RF calls, or "" when no mode is selected;
// hint says what to select, for the log. With no mode selected an RF call is
// reported as a talker (see SetTalkHandler) but not passed on; with a
// blocked mode it is only counted and logged.
func (e *Endpoint) SetUnlinked(blocked, hint string) {
	e.mu.Lock()
	e.blocked, e.unlinkedHint = blocked, hint
	e.mu.Unlock()
}

// SetTalkHandler sets f to receive talk start and talk end events (Mode
// mode.RFOnly) for RF calls heard while no mode is selected, so they show as
// "via RF" although nothing is sent anywhere. f is called with the
// endpoint's lock held: it must not call the endpoint.
func (e *Endpoint) SetTalkHandler(f func(mode.Event)) {
	e.mu.Lock()
	e.onTalk = f
	e.mu.Unlock()
}

// bareTalk reports the start or end of the RF call s shows with no mode.
func (e *Endpoint) bareTalk(s *slot, start bool, at time.Time) {
	if e.onTalk == nil {
		return
	}
	if !start {
		e.onTalk(mode.Event{Kind: mode.EventTalkEnd, Mode: mode.RFOnly, At: at})
		return
	}
	h := s.rfHdr
	tgt := h.Room
	if tgt == "" && h.TG != 0 {
		tgt = strconv.FormatUint(uint64(h.TG), 10)
	}
	call := h.Callsign()
	e.onTalk(mode.Event{Kind: mode.EventTalkStart, Mode: mode.RFOnly, At: at, Talker: &mode.Talker{
		Callsign: call, ID: h.SrcID, Target: tgt, Via: "rf", Slot: s.n, NoMode: true, Since: at}})
}

// New returns an endpoint for r. Its slots are 1 and 2 for a two-slot
// radio, or the one SimplexSlot.
func New(r radio.DigitalRadio, cfg Config) *Endpoint {
	cfg.defaults()
	e := &Endpoint{r: r, cfg: cfg, log: cfg.Logger,
		rfEv: make(chan rfEvent, 1024), relink: make(chan struct{}, 1), calls: make(chan func())}
	if r.Slots() >= 2 {
		e.slots = []*slot{{n: 1}, {n: 2}}
	} else {
		e.slots = []*slot{{n: cfg.SimplexSlot}}
	}
	now := cfg.Now()
	for _, s := range e.slots {
		s.state, s.since = StateIdle, now
		s.st.Slot = s.n
	}
	e.initAir()
	return e
}

// Slots lists the endpoint's slot numbers.
func (e *Endpoint) Slots() []int {
	out := make([]int, len(e.slots))
	for i, s := range e.slots {
		out[i] = s.n
	}
	return out
}

func (e *Endpoint) index(slot int) (int, bool) {
	if len(e.slots) == 1 {
		return 0, slot == 0 || slot == e.slots[0].n
	}
	if slot == 1 || slot == 2 {
		return slot - 1, true
	}
	return 0, false
}

// rfIndex maps the slot of an RF call to a slot index: a one-slot radio
// has only one.
func (e *Endpoint) rfIndex(slot int) (int, bool) {
	if len(e.slots) == 1 {
		return 0, true
	}
	return e.index(slot)
}

// Link links m to slot (nil unlinks). The mode's received calls switch to
// coded frames. A call on the slot ends first. A mode can be linked to
// one slot only, and must carry AMBE.
func (e *Endpoint) Link(slotN int, m mode.FrameMode) error {
	i, ok := e.index(slotN)
	if !ok {
		return ErrNoSlot
	}
	if m != nil {
		if c, ok := m.FrameCodec(); ok && c != e.cfg.Codec {
			return ErrNoFrames
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if m != nil {
		for j, o := range e.slots {
			if j != i && o.m == m {
				return ErrLinked
			}
		}
	}
	s := e.slots[i]
	if s.m == m {
		return nil
	}
	now := e.cfg.Now()
	// The radio's own call is not ended here: the radio is still keyed (a
	// mode switch by private call links a new mode mid-call), and the hang
	// and the notice guard must count from when it really ends. The old
	// mode's call ends, and the rest of the call is passed to no one.
	keepRF := s.state == StateRF
	keepHang := s.state == StateHang && s.hangRF
	if keepRF {
		if s.rfNet && !s.rfCut && s.m != nil {
			_ = s.m.EndFrames()
		}
		s.rfNet = false
		if s.rfBare {
			s.rfBare = false
			e.bareTalk(s, false, now)
		}
	}
	e.endNet(s, now, false)
	e.cutQueued(s)
	e.unlinkLocked(s)
	if !keepRF && !keepHang {
		s.state, s.since = StateIdle, now
	}
	if m == nil {
		e.snap(s)
		return nil
	}
	s.m = m
	s.linkedAt = now
	m.SetFrames(true)
	drain(m.RecvFrames())
	e.snap(s)
	select {
	case e.relink <- struct{}{}:
	default:
	}
	return nil
}

// drain empties ch of events left over from before.
func drain(ch <-chan mode.FrameEvent) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func (e *Endpoint) unlinkLocked(s *slot) {
	if s.m == nil {
		return
	}
	s.m.SetFrames(false)
	s.m = nil
	s.wx.late = nil
}

// Status is a snapshot of every slot.
func (e *Endpoint) Status() []SlotStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]SlotStatus, len(e.slots))
	for i, s := range e.slots {
		out[i] = s.st
	}
	return out
}

func (e *Endpoint) snap(s *slot) {
	s.st.Over = s.over
	s.st.State, s.st.Since, s.st.HangRF = s.state, s.since, s.hangRF && s.state == StateHang
	s.st.Mode = ""
	if s.m != nil {
		s.st.Mode = s.m.Name()
	}
	switch s.state {
	case StateRF:
		s.st.SrcID, s.st.TG = s.rfHdr.SrcID, s.rfHdr.TG
	case StatePending, StateNet:
		s.st.SrcID, s.st.TG = s.netHdr.SrcID, s.netHdr.TG
	default:
		s.st.SrcID, s.st.TG = 0, 0
	}
}

// rfSink is what the radio reports, queued for the loop.
type rfSink struct{ e *Endpoint }

func (k rfSink) push(ev rfEvent) {
	select {
	case k.e.rfEv <- ev:
	default:
		k.e.mu.Lock()
		k.e.dropped++
		k.e.mu.Unlock()
	}
}

func (k rfSink) Header(h network.CallHeader) {
	k.push(rfEvent{kind: mode.FrameHeader, h: h, call: h.Call})
}
func (k rfSink) Voice(f network.VoiceFrame) {
	f.Data = append([]byte(nil), f.Data...)
	k.push(rfEvent{kind: mode.FrameVoice, f: f, call: f.Call})
}
func (k rfSink) DStarCommand(from string, c dstar.Command) {
	k.push(rfEvent{ds: &c, h: network.CallHeader{Src: from}})
}
func (k rfSink) End(call uint64)              { k.push(rfEvent{kind: mode.FrameEnd, call: call}) }
func (k rfSink) Login(ctl.LoginState, string) {}

// Run runs the radio and routes calls until ctx ends. On the way out RF
// calls are ended on their networks, the radio's transmitter is stopped,
// and every slot is unlinked.
func (e *Endpoint) Run(ctx context.Context) error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return ErrRunning
	}
	e.running = true
	e.mu.Unlock()

	rctx, cancel := context.WithCancel(ctx)
	radioDone := make(chan error, 1)
	go func() { radioDone <- e.r.Run(rctx, rfSink{e}) }()
	t := time.NewTicker(e.cfg.Tick)
	defer t.Stop()

	var err error
loop:
	for {
		var net [2]<-chan mode.FrameEvent
		e.mu.Lock()
		for i, s := range e.slots {
			if s.m != nil {
				net[i] = s.m.RecvFrames()
			}
		}
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			break loop
		case err = <-radioDone:
			radioDone = nil
			if err != nil {
				err = fmt.Errorf("rf: radio: %w", err)
			}
			break loop
		case ev := <-e.rfEv:
			e.mu.Lock()
			e.onRF(ev)
			e.mu.Unlock()
		case ev := <-net[0]:
			e.mu.Lock()
			e.onNet(0, net[0], ev)
			e.mu.Unlock()
		case ev := <-net[1]:
			e.mu.Lock()
			e.onNet(1, net[1], ev)
			e.mu.Unlock()
		case <-e.relink:
		case f := <-e.calls:
			e.mu.Lock()
			e.flush(net)
			f()
			e.mu.Unlock()
		case <-t.C:
			e.mu.Lock()
			e.housekeeping()
			e.mu.Unlock()
		}
	}

	e.mu.Lock()
	now := e.cfg.Now()
	for _, s := range e.slots {
		e.endRF(s, now, false)
		e.discardPre(s)
		s.netCall, s.txCall = 0, 0
		e.unlinkLocked(s)
		s.state, s.since = StateIdle, now
		e.snap(s)
	}
	e.running = false
	e.mu.Unlock()
	e.r.Abort()
	cancel()
	if radioDone != nil {
		<-radioDone
	}
	return err
}

// flush handles every event already queued, RF and network. Called with
// e.mu held.
func (e *Endpoint) flush(net [2]<-chan mode.FrameEvent) {
	for {
		select {
		case ev := <-e.rfEv:
			e.onRF(ev)
			continue
		case ev := <-net[0]:
			e.onNet(0, net[0], ev)
			continue
		case ev := <-net[1]:
			e.onNet(1, net[1], ev)
			continue
		default:
		}
		return
	}
}

// do runs f in the loop once every queued event is handled, and waits
// for it. It reports false if the loop is not running.
func (e *Endpoint) do(ctx context.Context, f func()) bool {
	done := make(chan struct{})
	select {
	case e.calls <- func() { f(); close(done) }:
	case <-ctx.Done():
		return false
	}
	<-done
	return true
}

// ---- RF side ----

func (e *Endpoint) onRF(ev rfEvent) {
	now := e.cfg.Now()
	if ev.wx != nil {
		e.wxCommand(ev.call, *ev.wx, now)
		return
	}
	if ev.ds != nil {
		if e.dstarCmd != nil {
			e.dstarCmd(ev.h.Src, *ev.ds)
		}
		return
	}
	switch ev.kind {
	case mode.FrameHeader:
		i, ok := e.rfIndex(ev.h.Slot)
		if !ok {
			return
		}
		e.rfHeader(e.slots[i], ev.h, now)
	case mode.FrameVoice:
		for _, s := range e.slots {
			if s.state == StateRF && s.rfCall == ev.call {
				e.rfVoice(s, ev.f, now)
				return
			}
		}
	case mode.FrameEnd:
		for _, s := range e.slots {
			if s.state == StateRF && s.rfCall == ev.call {
				e.endRF(s, now, true)
				e.snap(s)
				return
			}
		}
	}
}

func (e *Endpoint) rfHeader(s *slot, h network.CallHeader, now time.Time) {
	if h.Data {
		e.rfData(s, h, now)
		return
	}
	if e.modeSwitch != nil && h.Private && !(s.state == StateRF && s.rfCall == h.Call) &&
		s.state != StateNet && !(s.state == StateHang && !s.hangRF) && e.modeSwitch(h) {
		// The radio asked the node for something: swallow the call. The slot is
		// the call's until it ends (its voice is dropped), then it hangs.
		if s.state == StateRF {
			e.endRF(s, now, false)
		} else if s.state == StatePending {
			e.dropNet(s)
		}
		s.state, s.since = StateRF, now
		s.rfCall, s.rfHdr, s.rfStart, s.rfLast = h.Call, h, now, now
		s.rfCut, s.rfNet, s.rfBare = false, false, false
		s.over = Over{N: s.over.N + 1, On: true}
		e.snap(s)
		return
	}
	if s.m == nil && e.blocked != "" {
		s.st.NoMode++
		e.log.Info("rf: RF call not passed on: "+e.blocked+" is selected but cannot carry it", "slot", s.n, "src", h.SrcID, "tg", h.TG)
		e.snap(s)
		return
	}
	src := h.SrcID
	switch {
	case s.state == StateRF && s.rfCall == h.Call:
		return
	case s.state == StateNet, s.state == StateHang && !s.hangRF:
		s.st.Busy++
		e.log.Info("rf: RF call busy: the slot is the network's", "slot", s.n, "state", s.state, "src", src)
		return
	case src != 0 && src == s.lastNetSrc && now.Sub(s.lastNetEnd) < e.cfg.LoopGuard && !loopExempt(s.m):
		s.st.Loops++
		e.log.Info("rf: dropped an RF call that is our own transmission", "slot", s.n, "src", src)
		return
	case s.state == StateRF:
		// A new RF call replaces one that never ended.
		e.endRF(s, now, false)
	case s.state == StatePending:
		// RF wins over a network call that has not reached the air.
		e.log.Info("rf: RF call takes the slot from a pending network call", "slot", s.n)
		s.st.Busy++
		e.dropNet(s)
	}
	s.state, s.since = StateRF, now
	s.rfCall, s.rfHdr, s.rfStart, s.rfLast = h.Call, h, now, now
	s.rfCut = false
	s.over = Over{N: s.over.N + 1, On: true}
	s.netStalled = false
	if src != 0 {
		e.radioSrc = src
	}
	if c := StationCall(h.Src); c != "" {
		e.radioCall = c
	}
	if s.m == nil {
		// No mode is selected: show the talker, send nothing.
		s.rfNet, s.rfBare = false, true
		s.st.NoMode++
		msg := "no mode is selected"
		if e.unlinkedHint != "" {
			msg += " (" + e.unlinkedHint + ")"
		}
		e.log.Info("rf: RF call not passed on: "+msg, "slot", s.n, "src", h.SrcID, "tg", h.TG)
		e.bareTalk(s, true, now)
		e.snap(s)
		return
	}
	if !h.Keyed.IsZero() && h.Keyed.Before(s.linkedAt) {
		// Keyed up before this mode took the slot (a call an MMDVM hat
		// held for late entry): it goes nowhere, as a mode passes on no
		// call keyed up before its link changed (mode.ErrLinkChanged).
		s.rfNet = false
		e.log.Info("rf: RF call not passed on: the slot's mode changed after the radio keyed up", "slot", s.n, "src", h.SrcID, "tg", h.TG)
		e.snap(s)
		return
	}
	s.rfNet = true
	e.log.Info("rf: RF call", "slot", s.n, "src", h.SrcID, "tg", h.TG, "private", h.Private)
	s.rfGain = e.outShift(s.m)
	hh := h
	hh.Slot = s.n
	err := s.m.SendHeader(hh)
	s.over.Sent, s.over.Unlinked = err == nil, errors.Is(err, mode.ErrNothingLinked)
	if errors.Is(err, mode.ErrCallConsumed) {
		// The mode took the call for itself (an unlink), has nothing
		// linked (mode.ErrUnlinkedCall), or its link changed after the
		// radio keyed up (mode.ErrLinkChanged): nothing is passed on.
		s.rfNet = false
	} else if err != nil {
		s.rfNet = false
		s.st.Errors++
		e.log.Warn("rf: the mode refused the RF call", "slot", s.n, "err", err)
	}
	e.snap(s)
}

func (e *Endpoint) rfVoice(s *slot, f network.VoiceFrame, now time.Time) {
	s.rfLast = now
	if s.rfCut || (!s.rfNet && !s.rfBare) {
		return
	}
	if now.Sub(s.rfStart) > e.cfg.TXTimeout {
		s.rfCut = true
		s.st.Timeouts++
		e.log.Info("rf: RF call cut by the TX timeout", "slot", s.n, "src", s.rfHdr.SrcID)
		if s.rfBare {
			s.rfBare = false
			e.bareTalk(s, false, now)
		} else {
			_ = s.m.EndFrames()
		}
		return
	}
	if e.tap != nil && len(f.Data) == dmr.AMBELen {
		ev := TapEvent{Slot: s.n, Call: s.rfCall, SrcID: s.rfHdr.SrcID}
		copy(ev.Frame[:], f.Data)
		e.tap(ev)
	}
	if s.m == nil {
		return
	}
	f.Codec = e.cfg.Codec
	if s.rfGain != nil && len(f.Data) == dmr.AMBELen {
		// The tap above has already seen the frame as the radio sent it. The
		// frame is copied: its bytes are the caller's.
		f.Data = e.shiftOut(s.rfGain, f.Data)
	}
	if err := s.m.SendFrame(f); err != nil {
		s.st.Errors++
	}
}

// endRF ends the slot's RF call; hang starts the hang time.
func (e *Endpoint) endRF(s *slot, now time.Time, hang bool) {
	if s.state != StateRF {
		return
	}
	if s.rfNet && !s.rfCut && s.m != nil {
		_ = s.m.EndFrames()
	}
	if s.rfBare {
		s.rfBare = false
		e.bareTalk(s, false, now)
	}
	if e.tap != nil {
		e.tap(TapEvent{Slot: s.n, Call: s.rfCall, SrcID: s.rfHdr.SrcID, End: true})
	}
	if s.over.On {
		s.over.On, s.over.Talk = false, max(0, s.rfLast.Sub(s.rfStart))
	}
	s.lastRFSrc, s.lastRFEnd = s.rfHdr.SrcID, now
	s.rfGone = s.rfCall
	s.rfCall = 0
	e.toHang(s, now, true, hang)
}

func (e *Endpoint) toHang(s *slot, now time.Time, rf, hang bool) {
	if rf {
		s.quietUntil = now.Add(e.cfg.Hang + NoticeGuard)
	}
	if hang {
		s.state, s.hangRF, s.until = StateHang, rf, now.Add(e.cfg.Hang)
	} else {
		s.state = StateIdle
	}
	s.since = now
}

// ---- network side ----

func (e *Endpoint) onNet(i int, from <-chan mode.FrameEvent, ev mode.FrameEvent) {
	s := e.slots[i]
	if s.m == nil || s.m.RecvFrames() != from {
		return
	}
	now := e.cfg.Now()
	switch ev.Kind {
	case mode.FrameHeader:
		s.wx.late = nil
		e.netHeader(s, ev.Call, ev.Header, now)
	case mode.FrameVoice:
		e.wxLate(s, ev.Call, now)
		if s.netStalled && s.netCall == ev.Call && s.state == StateHang && !s.hangRF && s.annCall == 0 && s.wx.token == 0 && !e.cfg.ReceiveOnly {
			e.resumeNet(s, now)
		}
		if s.netCall != ev.Call || (s.state != StatePending && s.state != StateNet) {
			return
		}
		s.netLast = now
		e.netVoice(s, ev.Frame.Codec, ev.Frame.Data, now)
	case mode.FrameEnd:
		if l := s.wx.late; l != nil && l.call == ev.Call {
			s.wx.late = nil
			e.airSkip(s, l.hdr, now)
		}
		if s.netCall != ev.Call {
			return
		}
		s.netStalled = false
		switch s.state {
		case StatePending, StateNet:
			e.endNet(s, now, true)
		}
		s.netCall = 0
		e.snap(s)
	}
}

func (e *Endpoint) netHeader(s *slot, call uint64, h network.CallHeader, now time.Time) {
	src := h.SrcID
	if e.cfg.ReceiveOnly {
		s.st.NetSkipped++
		e.snap(s)
		return
	}
	if s.wx.token != 0 {
		// The node is answering the radio: the call goes on the air after it.
		s.wx.late = &lateCall{call: call, hdr: h}
		e.log.Info("rf: network call waits for the answer to a Wires-X command", "slot", s.n, "src", src)
		return
	}
	rfHang := s.state == StateHang && s.hangRF
	switch {
	case s.state != StateIdle && s.state != StateHang, s.annCall != 0:
		s.st.Busy++
		e.log.Info("rf: network call busy", "slot", s.n, "state", s.state, "src", src)
		e.airSkip(s, h, now)
		return
	case src != 0 && src == s.lastRFSrc && now.Sub(s.lastRFEnd) < e.cfg.LoopGuard && !loopExempt(s.m) && !h.LoopExempt:
		s.st.Loops++
		e.log.Info("rf: dropped a network call from the RF talker", "slot", s.n, "src", src)
		e.airSkip(s, h, now)
		return
	}
	s.holdUntil = time.Time{}
	if rfHang {
		// Accept the call but keep it off the air until the RF hang ends.
		s.holdUntil = s.until
		e.log.Info("rf: network call waits for the RF hang to end", "slot", s.n, "src", src)
	}
	s.state, s.since = StatePending, now
	s.netCall, s.netHdr, s.netStart, s.netLast = call, h, now, now
	e.discardPre(s)
	s.netCut, s.netStalled, s.txCall, s.txFrames, s.foreign = false, false, 0, 0, 0
	s.netTapOn = e.netTap != nil && (e.cfg.Codec == network.CodecAMBE || e.cfg.Codec == network.CodecIMBE) && netTapped(s.m, h) // no D-Star
	s.hold, s.holdStart, s.heldFor, s.spoke, s.aired = false, time.Time{}, 0, false, false
	s.fol, s.gm, s.folDone = nil, nil, false
	// A call of another station is followed: it starts at its remembered
	// correction, or, a new station, is held off the air until its level is
	// known from decoded audio. A Bridge call (leveled by SetLeveler) has no
	// talker and is never followed.
	if s.netTapOn && e.levelFollow != nil && e.levelFollow.Begin != nil &&
		!e.radioHeardBack(s.m, h) {
		b := e.levelFollow.Begin(LevelStart{Slot: s.n, Call: call, Mode: s.m.Name(), Src: h.Src, SrcID: stationHdr(s.m, h).SrcID, TG: h.TG})
		if b.Follow {
			s.fol, s.gm = NewFollower(b.Params), &gainReader{codec: e.cfg.Codec}
			if b.Known && !math.IsNaN(b.Db) && !math.IsInf(b.Db, 0) {
				s.fol.Start(b.Db)
			} else {
				s.hold = b.Hold
			}
		}
	}
	e.snap(s)
}

func codecName(c network.Codec) string {
	switch c {
	case network.CodecIMBE:
		return "IMBE"
	case network.CodecDStar:
		return "D-Star"
	}
	return "AMBE+2"
}

// frameLen is the frame size of a codec in bytes.
func frameLen(c network.Codec) int {
	switch c {
	case network.CodecIMBE:
		return p25.IMBELen
	case network.CodecDStar:
		return dstar.FrameLen
	}
	return dmr.AMBELen
}

func (e *Endpoint) netVoice(s *slot, codec network.Codec, data []byte, now time.Time) {
	if codec != e.cfg.Codec {
		// A voice frame of the other codec (YSF Voice FR is IMBE; the
		// radio carries AMBE+2, or the reverse). Logged once per call.
		s.foreign++
		if s.foreign == 1 {
			e.log.Info("rf: network voice frame dropped: its codec is not the radio's "+
				"("+codecName(codec)+" frame, the radio carries "+codecName(e.cfg.Codec)+")", "slot", s.n)
		}
		return
	}
	if len(data) != frameLen(e.cfg.Codec) {
		return
	}
	q := qframe{d: data, lv: math.NaN()}
	if s.netTapOn && !s.netCut && e.netTap != nil {
		ev := NetTapEvent{Slot: s.n, Call: s.netCall, Mode: s.m.Name(), Src: s.netHdr.Src, SrcID: stationHdr(s.m, s.netHdr).SrcID, TG: s.netHdr.TG,
			RadioID: e.radioSrc, Echo: e.radioHeardBack(s.m, s.netHdr)}
		if ev.Codec = codec; codec == network.CodecIMBE {
			copy(ev.IMBE[:], data)
		} else {
			copy(ev.Frame[:], data)
		}
		e.netTap(ev)
		if s.fol != nil {
			q = e.followFrame(s, data)
		}
		q.tapped = true
	}
	q.at = now
	switch s.state {
	case StatePending:
		if s.netCut {
			return
		}
		if s.fol != nil && !s.spoke {
			// The speech gate: a followed call's leading silence (key-up,
			// breath, frames below the speech floor) is dropped, and the radio
			// is not keyed until the first speech frame. A new station's hold
			// starts on that frame too.
			if !q.speech {
				e.netSentEmit(s, false, 1)
				return
			}
			s.spoke = true
			if s.hold {
				s.holdStart = now
			}
		}
		s.pre = append(s.pre, q)
		if s.holding() {
			// A new station: its speech is held, all of it queued in order with
			// nothing on the air, until the leveler decides (or gives up).
			e.holdCheck(s, now, false)
			if s.holding() {
				return
			}
		}
		if len(s.pre) >= e.cfg.Prebuffer && !now.Before(s.holdUntil) {
			e.startNetTX(s, now)
		}
	case StateNet:
		if s.netCut {
			return
		}
		if now.Sub(s.netStart) > e.cfg.TXTimeout {
			s.netCut = true
			s.st.Timeouts++
			e.log.Info("rf: network call cut by the TX timeout", "slot", s.n, "src", s.netHdr.SrcID)
			e.netSentEmit(s, false, b2i(q.tapped))
			e.stopTX(s, false)
			return
		}
		e.write(s, q)
	}
}

// resumeNet puts a network call that ended on a stall back on the air: it
// restarts as a pending call with the same header, so the prebuffer and
// StartTX happen as for a new call. The net tap stays off for the rest of the
// call (netTapEnd already ran); the correction the call has (s.fol) is kept.
func (e *Endpoint) resumeNet(s *slot, now time.Time) {
	gap := now.Sub(s.netLast).Round(time.Millisecond)
	e.log.Info("rf: network call resumed after a stall", "slot", s.n, "src", s.netHdr.SrcID, "gap", gap)
	s.netStalled = false
	s.holdUntil = time.Time{}
	s.state, s.since = StatePending, now
	e.discardPre(s)
	s.netCut, s.txCall, s.txFrames = false, 0, 0
	// A resumed call is never held again, and not gated: its frames are no
	// longer read (the tap is off).
	s.hold, s.spoke = false, true
	e.snap(s)
}

// startNetTX puts the pending network call on the air with its prebuffer.
func (e *Endpoint) startNetTX(s *slot, now time.Time) {
	s.holdUntil = time.Time{}
	e.ids++
	s.txCall = e.ids
	h := s.netHdr
	h.Call, h.Slot = s.txCall, s.n
	h = e.airHeader(s.m, s.netHdr, h)
	if err := e.r.StartTX(h); err != nil {
		s.st.Errors++
		e.log.Warn("rf: the radio refused the network call", "slot", s.n, "err", err)
		// Keep the slot as the network's so the call stays off the air
		// and RF can still take it.
		e.discardPre(s)
		s.txCall = 0
		s.state, s.since = StatePending, now
		s.netCut = true
		e.airSkip(s, s.netHdr, now)
		s.aired = true // reported
		return
	}
	if r, ok := e.r.(radio.TextSender); ok && e.callText != nil && s.m != nil && s.m.Name() == mode.DStar {
		call := s.txCall
		e.callText(s.netHdr.Src, func(text string) bool { return r.SetTXText(call, text) })
	}
	e.txAt = now
	s.netQueued = true
	s.state, s.since = StateNet, now
	s.txStart, s.txFrames = now, 0
	s.aired = true
	e.airStart(s, now)
	// The radio paces a long queue (a held call) onto the air at the
	// real-time rate.
	pre := s.pre
	s.pre = nil
	for _, f := range pre {
		e.write(s, f)
	}
	e.snap(s)
}

// write sends one frame of the network call to the radio with the gain the
// call carries now: the follower's and limiter's for a followed call, else 0.
func (e *Endpoint) write(s *slot, q qframe) {
	s.txFrames++
	var gain float64
	if s.fol != nil {
		gain = s.fol.Frame(q.lv, q.speech)
	}
	// Only a followed call's measured frames say whether they carry speech:
	// the radio may drop the silent ones still queued at the call's end.
	silent := s.fol != nil && q.read && !q.speech
	err := e.r.WriteVoice(network.VoiceFrame{Call: s.txCall, Codec: e.cfg.Codec, Data: q.d, GainDb: gain, At: q.at, Silent: silent})
	if err != nil {
		s.st.Errors++
	}
	// The frame is on its way to the modem: a listener plays it now. Only the
	// frames the tap copied count (not the fill's silence).
	if q.tapped {
		e.netSentEmit(s, err == nil, 1, silent)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// endNet ends the slot's network call on the radio.
func (e *Endpoint) endNet(s *slot, now time.Time, hang bool) {
	tapped := s.state == StatePending || s.state == StateNet
	switch s.state {
	case StatePending:
		// A call shorter than the prebuffer still goes out when it ended
		// by itself; one cut off (hang false: the mode was unlinked) does
		// not start on the air now. A call that ends while still held for
		// the RF hang also goes out now: the hang is nearly over.
		if hang && len(s.pre) > 0 && !s.netCut {
			// Held for the leveler: decide with what is there, and play.
			e.holdCheck(s, now, true)
			e.startNetTX(s, now)
		}
	case StateNet:
	default:
		return
	}
	if tapped {
		// Frames still prebuffered or held will never be sent (before the
		// tap's end, so a listener settles them first).
		e.discardPre(s)
		// After the last frame is written: the tap's end carries what the
		// follower did.
		e.netTapEnd(s)
	}
	if s.state == StateNet && !s.netCut {
		e.stopTX(s, !hang)
	}
	if !s.aired {
		if s.fol != nil && !s.spoke && hang {
			// A followed call with no speech never keys the radio.
			e.log.Info("rf: network call had no audio, not sent to the radio", "slot", s.n, "src", s.netHdr.SrcID)
			e.airEmit(AirEvent{Kind: AirSilent, Slot: s.n, Mode: s.modeName(), Hdr: s.netHdr, At: now})
		} else {
			e.airSkip(s, s.netHdr, now)
		}
	}
	if !loopExempt(s.m) && !s.netHdr.LoopExempt {
		s.lastNetSrc, s.lastNetEnd = s.netHdr.SrcID, now
	}
	s.pre, s.txCall = nil, 0
	s.hold, s.aired = false, true // reported once
	e.toHang(s, now, false, hang)
}

// slotAborter is a radio that can cut one slot's transmission short.
type slotAborter interface{ AbortSlot(slot int) error }

// stopTX ends the slot's transmission on the radio. With cut set (the mode
// behind the call went away) a radio that can drops what is still queued
// and ends the call at once; otherwise the call ends behind its queued
// frames.
func (e *Endpoint) stopTX(s *slot, cut bool) {
	var err error
	if a, ok := e.r.(slotAborter); ok && cut {
		s.netQueued = false
		err = a.AbortSlot(s.n)
	} else {
		err = e.r.EndTX(s.n)
	}
	if err != nil {
		s.st.Errors++
	}
	e.airStop(s, e.cfg.Now())
}

// cutQueued drops what the radio still holds of a network call that has
// already ended here, when the mode behind it goes away: without it the old
// call would play on after the switch. A radio with nothing left queued
// ignores it.
func (e *Endpoint) cutQueued(s *slot) {
	if !s.netQueued {
		return
	}
	s.netQueued = false
	if a, ok := e.r.(slotAborter); ok {
		if err := a.AbortSlot(s.n); err != nil {
			s.st.Errors++
		}
	}
}

// dropNet forgets the pending network call: its frames are ignored.
func (e *Endpoint) dropNet(s *slot) {
	e.discardPre(s)
	e.netTapEnd(s)
	if !s.aired {
		e.airSkip(s, s.netHdr, e.cfg.Now())
	}
	s.holdUntil = time.Time{}
	s.hold, s.aired = false, true
	s.pre = nil
	s.txCall = 0
	s.state = StateIdle
}

// ---- housekeeping ----

func (e *Endpoint) housekeeping() {
	now := e.cfg.Now()
	for _, s := range e.slots {
		before := s.state
		if s.wx.token != 0 && !now.Before(s.wx.until) {
			e.wxDone(s, now)
		}
		switch s.state {
		case StateRF:
			if now.Sub(s.rfLast) > e.cfg.FrameTimeout {
				e.endRF(s, now, true)
			}
		case StatePending, StateNet:
			if now.Sub(s.netLast) > e.cfg.NetFrameTimeout {
				stalled := !s.netCut
				e.endNet(s, now, true)
				if stalled {
					// Keep netCall and netHdr: the call may resume.
					s.netStalled = true
					s.st.Stalls++
					e.log.Info("rf: network call stalled, ended on the air", "slot", s.n, "src", s.netHdr.SrcID, "gap", now.Sub(s.netLast).Round(time.Millisecond))
				} else {
					s.netCall = 0
				}
				break
			}
			released := false
			if s.state == StatePending && !s.netCut && s.holding() {
				// Polled here too, so a held call whose frames paused is
				// released as soon as the leveler decides.
				e.holdCheck(s, now, false)
				released = !s.hold
			}
			if s.state == StatePending && !s.netCut && !s.holding() && (released || !s.holdUntil.IsZero()) &&
				!now.Before(s.holdUntil) && len(s.pre) >= e.cfg.Prebuffer {
				e.startNetTX(s, now)
			}
			if s.state == StateNet && !s.netCut {
				e.fill(s, now)
			}
		case StateHang:
			if !now.Before(s.until) && s.annCall == 0 && s.wx.token == 0 {
				s.netStalled = false
				s.state, s.since = StateIdle, now
			}
		}
		if s.state != before {
			e.snap(s)
		}
	}
}

// fill sends silence when the network has fallen behind the air by more
// than the prebuffer, so the radio does not run dry mid-call. Every frame
// written counts in txFrames, so a call released from a hold (its whole
// queue written at once, see startNetTX) gets no fill until the network
// falls behind that queue: the call plays later by the hold time.
func (e *Endpoint) fill(s *slot, now time.Time) {
	due := int(now.Sub(s.txStart)/audio.FrameDuration) + 1
	for s.txFrames+e.cfg.Prebuffer < due {
		e.write(s, qframe{d: e.silence(), lv: math.NaN()})
		s.st.Filled++
	}
}

// silence is the codec's silence frame.
func (e *Endpoint) silence() []byte {
	switch e.cfg.Codec {
	case network.CodecIMBE:
		return p25.IMBESilence[:]
	case network.CodecDStar:
		f := dstar.NullFrame(1) // filler slow data: the hat puts the sync where it belongs
		return f[:]
	}
	return dmr.SilenceAMBE[:]
}

// LoopGuardExempt is implemented by a frame mode whose network calls are
// the radio's own calls played back (the Parrot): they carry the node's ID,
// which an operator often sets to the radio's, so the loop guard must not
// take them for a loop, and a key-up after the playback is not one either.
type LoopGuardExempt interface{ LoopGuardExempt() bool }

func loopExempt(m mode.FrameMode) bool {
	x, ok := m.(LoopGuardExempt)
	return ok && x.LoopGuardExempt()
}

// ---- notice to the radio ----

// NoticeGuard is the extra time after the RF hang before the node's own calls
// (Announce, PrivateNotice) start, so the radio is back in receive and the hat
// has left receive for the slot. A network call is held for the hang only;
// these start on their own, so they wait longer. With the default 500 ms hang
// the wait is about 1.5 s after the radio unkeys, close to the delay of a
// network parrot reply, which radios decode; a shorter wait left radios
// showing a signal but no call.
const NoticeGuard = 1 * time.Second

// ErrNoticeBusy is returned by PrivateNotice when the slot has a call.
var ErrNoticeBusy = errors.New("rf: the slot is busy")

// noticeFrames is how many silent voice frames a notice carries: one burst,
// so a radio that shows the caller of a call only once it has voice does.
const noticeFrames = 3

// PrivateNotice sends a short silent private call from src to dst on slot
// (the header, one burst of silence and the terminator), so the radio shows
// src as the caller. It is how the node answers a request made by private
// call, such as a mode switch. It sends nothing and returns ErrNoticeBusy while
// the slot has a call and, after the radio's own call, until its hang time and
// NoticeGuard have passed (callers retry). It waits for the endpoint's loop.
func (e *Endpoint) PrivateNotice(ctx context.Context, slotN int, src, dst uint32) error {
	err := ErrNotRunning
	e.do(ctx, func() { err = e.notice(slotN, src, dst) })
	return err
}

// ErrNotRunning is returned by PrivateNotice while the endpoint is not running.
var ErrNotRunning = errors.New("rf: not running")

func (e *Endpoint) notice(slotN int, src, dst uint32) error {
	i, ok := e.rfIndex(slotN)
	if !ok {
		return ErrNoSlot
	}
	if e.cfg.ReceiveOnly {
		return errors.New("rf: the radio cannot transmit")
	}
	s := e.slots[i]
	now := e.cfg.Now()
	if s.state != StateIdle && !(s.state == StateHang && s.hangRF) || s.wx.token != 0 || now.Before(s.quietUntil) {
		return ErrNoticeBusy
	}
	e.ids++
	h := network.CallHeader{Call: e.ids, Src: strconv.FormatUint(uint64(src), 10), SrcID: src, TG: dst, Private: true, Slot: s.n, LoopExempt: true}
	if err := e.r.StartTX(h); err != nil {
		return err
	}
	e.txAt = now
	silence := e.silence()
	s.netQueued = false
	for range noticeFrames {
		if err := e.r.WriteVoice(network.VoiceFrame{Call: h.Call, Codec: e.cfg.Codec, Data: silence}); err != nil {
			s.st.Errors++
		}
	}
	err := e.r.EndTX(s.n)
	// The slot is ours until the call is out and the hang time has passed.
	s.state, s.hangRF, s.since = StateHang, false, now
	s.until = now.Add(e.cfg.Hang + noticeFrames*audio.FrameDuration)
	e.snap(s)
	return err
}

// ---- announcement ----

// Announcement is a short call the node makes by itself: a spoken clip, as
// codec frames, that names the mode it just switched to.
type Announcement struct {
	Slot int
	// Src and Dst are the call's source and destination: a private call
	// from a mode code to the radio that asked, or a group call to a
	// talkgroup.
	Src, Dst uint32
	Private  bool
	// Call is the source callsign, for a radio that shows callsigns (YSF);
	// empty: Src in digits.
	Call string
	// Frames are codec frames of the endpoint's codec, one per 20 ms.
	Frames [][]byte
	// Interval is the time between frames (default audio.FrameDuration).
	Interval time.Duration
	// Stats, when set, is filled in when Announce returns.
	Stats *AnnounceStats
}

// AnnounceStats reports how an announcement went on the air.
type AnnounceStats struct {
	// WriteErrors is the slot's driver write errors during the call.
	WriteErrors int
}

// Announce transmits a on a slot of the radio, paced at the frame rate, and
// returns when it is out. It does not start while the slot has a call (it
// returns ErrNoticeBusy; after the radio's own call it waits for the hang
// time and NoticeGuard to pass, as a held network call does) and it never cuts into one: a call that begins during the
// announcement is refused as busy. It returns early, ending the call, when ctx
// ends or the slot is no longer ours. The slot hangs after it.
func (e *Endpoint) Announce(ctx context.Context, a Announcement) error {
	if len(a.Frames) == 0 {
		return errors.New("rf: nothing to announce")
	}
	err := ErrNotRunning
	var call uint64
	var errs0 uint64
	e.do(ctx, func() { errs0 = e.slotErrors(a.Slot); call, err = e.startAnnounce(a) })
	if err != nil {
		return err
	}
	if a.Stats != nil {
		defer func() {
			e.do(context.WithoutCancel(ctx), func() { a.Stats.WriteErrors = int(e.slotErrors(a.Slot) - errs0) })
		}()
	}
	// The radio's queue is short: the first burst goes at once, the rest at the frame rate.
	pre := min(e.cfg.Prebuffer, len(a.Frames))
	iv := a.Interval
	if iv <= 0 {
		iv = audio.FrameDuration
	}
	tick := time.NewTicker(iv)
	defer tick.Stop()
	i := pre
	for i < len(a.Frames) {
		select {
		case <-ctx.Done():
			e.do(context.WithoutCancel(ctx), func() { e.endAnnounce(a.Slot, call, true) })
			return ctx.Err()
		case <-tick.C:
		}
		ok := false
		e.do(ctx, func() { ok = e.writeAnnounce(a.Slot, call, a.Frames[i]) })
		if !ok {
			return errors.New("rf: the announcement was cut off")
		}
		i++
	}
	e.do(context.WithoutCancel(ctx), func() { e.endAnnounce(a.Slot, call, false) })
	return nil
}

func (e *Endpoint) slotErrors(slotN int) uint64 {
	if i, ok := e.rfIndex(slotN); ok {
		return e.slots[i].st.Errors
	}
	return 0
}

func (e *Endpoint) startAnnounce(a Announcement) (uint64, error) {
	i, ok := e.rfIndex(a.Slot)
	if !ok {
		return 0, ErrNoSlot
	}
	if e.cfg.ReceiveOnly {
		return 0, errors.New("rf: the radio cannot transmit")
	}
	s := e.slots[i]
	now := e.cfg.Now()
	if (s.state != StateIdle && !(s.state == StateHang && s.hangRF)) || s.annCall != 0 || s.wx.token != 0 || now.Before(s.quietUntil) {
		return 0, ErrNoticeBusy
	}
	e.ids++
	src := a.Call
	if src == "" {
		src = strconv.FormatUint(uint64(a.Src), 10)
	}
	h := network.CallHeader{Call: e.ids, Src: src, SrcID: a.Src, TG: a.Dst, Private: a.Private, Slot: s.n, LoopExempt: true}
	if err := e.r.StartTX(h); err != nil {
		return 0, err
	}
	e.txAt = now
	s.netQueued = false
	s.annCall = h.Call
	s.state, s.hangRF, s.since = StateHang, false, now
	s.until = now.Add(time.Duration(len(a.Frames))*audio.FrameDuration + e.cfg.Hang + time.Second)
	for _, d := range a.Frames[:min(e.cfg.Prebuffer, len(a.Frames))] {
		e.writeFrame(s, h.Call, d)
	}
	e.snap(s)
	return h.Call, nil
}

func (e *Endpoint) writeFrame(s *slot, call uint64, d []byte) {
	if err := e.r.WriteVoice(network.VoiceFrame{Call: call, Codec: e.cfg.Codec, Data: d}); err != nil {
		s.st.Errors++
	}
}

// writeAnnounce sends one more frame; false when the announcement is gone.
func (e *Endpoint) writeAnnounce(slotN int, call uint64, d []byte) bool {
	i, ok := e.rfIndex(slotN)
	if !ok || e.slots[i].annCall != call {
		return false
	}
	s := e.slots[i]
	e.writeFrame(s, call, d)
	s.until = e.cfg.Now().Add(e.cfg.Hang + time.Second) // hangs on while it plays
	return true
}

// endAnnounce ends the announcement call and starts the slot's hang.
func (e *Endpoint) endAnnounce(slotN int, call uint64, cut bool) {
	i, ok := e.rfIndex(slotN)
	if !ok || e.slots[i].annCall != call {
		return
	}
	s := e.slots[i]
	s.annCall = 0
	e.stopTX(s, cut)
	now := e.cfg.Now()
	s.state, s.hangRF, s.since = StateHang, false, now
	s.until = now.Add(e.cfg.Hang)
	e.snap(s)
}
