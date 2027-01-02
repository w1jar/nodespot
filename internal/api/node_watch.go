package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/nowcalling"
	"github.com/w1jar/nodespot/internal/system"
)

// Node is the node daemon's control API as the server uses it.
// *node.Client implements it.
type Node interface {
	Status(ctx context.Context) (node.Status, error)
	Modes(ctx context.Context) ([]node.ModeInfo, error)
	Station(ctx context.Context) (node.Station, error)
	SaveStation(ctx context.Context, st node.Station) (node.Status, error)
	DialPlan(ctx context.Context) (node.DialPlanInfo, error)
	SaveDialPlan(ctx context.Context, p mode.DialPlan) (node.DialPlanInfo, error)
	SaveMode(ctx context.Context, name string, s mode.Settings) ([]node.ModeInfo, error)
	DeleteMode(ctx context.Context, name string) error
	Select(ctx context.Context, name string, t *mode.Target) (node.Status, error)
	SelectAnnounced(ctx context.Context, name string, t *mode.Target) (node.Status, error)
	SelectSlot(ctx context.Context, slot int, name string, t *mode.Target) (node.Status, error)
	SelectSlotAnnounced(ctx context.Context, slot int, name string, t *mode.Target) (node.Status, error)
	StopBackground(ctx context.Context, name string) (node.Status, error)
	Connect(ctx context.Context, t mode.Target) (node.Status, error)
	ConnectSlot(ctx context.Context, slot int, t mode.Target) (node.Status, error)
	Disconnect(ctx context.Context) (node.Status, error)
	DisconnectSlot(ctx context.Context, slot int) (node.Status, error)
	DisconnectSlotAnnounced(ctx context.Context, slot int) (node.Status, error)
	LastHeard(ctx context.Context, limit int) ([]mode.Heard, error)
	RadioLevels(ctx context.Context) (radio.Levels, error)
	InputLevel(ctx context.Context) (node.InputLevel, error)
	HatForget(ctx context.Context) (node.HatLevel, error)
	ReleaseVocoder(ctx context.Context) (node.Status, error)
	HatSample(ctx context.Context, stop bool) (node.HatLevel, error)
	RadioTune(ctx context.Context, rx, tx *float64, boost *bool) (radio.Levels, error)
	AutosetRx(ctx context.Context, cancel bool) (node.AutosetStatus, error)
	AutosetStatus(ctx context.Context) (node.AutosetStatus, error)
	TuneStatus(ctx context.Context) (node.TuneStatus, error)
	TuneStart(ctx context.Context) (node.TuneStatus, error)
	TuneCancel(ctx context.Context) (node.TuneStatus, error)
	TuneApply(ctx context.Context) (node.TuneStatus, error)
	TuneStep(ctx context.Context, a node.TuneAction) (node.TuneStatus, error)
	DStarRec(ctx context.Context, action string) (node.DStarRec, error)
	DStarRecRead(ctx context.Context, name string, offset int64) (node.DStarRecPart, error)
	VoiceRec(ctx context.Context, action string) (node.VoiceRec, error)
	VoiceRecRead(ctx context.Context, name string, offset int64) (node.VoiceRecPart, error)
	RadioInfo(ctx context.Context) (node.RadioDetail, error)
	RadioProgram(ctx context.Context) (node.Status, error)
	K4H818Read(ctx context.Context) (k4h818.Result, error)
	RadioTuningDismiss(ctx context.Context) (node.Status, error)
	ModemStatus(ctx context.Context) (node.ModemInfo, error)
	ModemReset(ctx context.Context) (node.ModemInfo, error)
	RXTune(ctx context.Context, action string, offsetHz *int) (node.RXTune, error)
	BMCard(ctx context.Context) (node.BMState, error)
	BMAction(ctx context.Context, action string, slot, group int) (node.BMState, error)
	BMKey(ctx context.Context, key string, clear bool) (node.BMState, error)
	TGIFCard(ctx context.Context, refresh bool) (node.TGIFState, error)
	TGIFAction(ctx context.Context, action string, slot, group int) (node.TGIFState, error)
	DMRStatic(ctx context.Context, action string, slot, group int) (node.DMRStatics, error)
	DMRStaticOn(ctx context.Context, id, action string, slot, group int) (node.DMRStatics, error)
	AddConnection(ctx context.Context, preset, name string) (mode.Connection, error)
	RenameConnection(ctx context.Context, id, name string) (mode.Connection, error)
	DeleteConnection(ctx context.Context, id string) error
	DisplayStatus(ctx context.Context) (display.Status, error)
	DisplayTest(ctx context.Context) (display.Status, error)
	TestTone(ctx context.Context, seconds float64, stop bool) (node.Status, error)
	Reload(ctx context.Context) (node.Status, error)
	SearchDirectory(ctx context.Context, name, q string, limit int) (mode.DirResult, error)
	Subscribe(ctx context.Context) (node.Status, <-chan node.Event, error)
}

var _ Node = (*node.Client)(nil)

// errNoNode is returned when the server has no node client at all.
var errNoNode = errors.New("no node is configured")

// Mode names the server treats specially.
const (
	modeAllStar  = mode.AllStar
	modeEchoLink = mode.EchoLink
)

// NodeJSON is the API Node object (GET /api/node, the SSE event "node"):
// the node's status plus whether the daemon answers and whether the
// one-screen station setup still has to run.
type NodeJSON struct {
	node.Status
	// Running is false while the node daemon cannot be reached (Error says
	// why; the rest is the last status known).
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
	// SetupNeeded is true until the station has a callsign.
	SetupNeeded bool `json:"setupNeeded"`
	// AmbeOnly is set on a machine that is only an AMBE server: the node is
	// turned off.
	AmbeOnly bool `json:"ambeOnly,omitempty"`
}

// nodeWatch is the node's status as last reported, kept fresh from its
// event stream so that most reads never touch the socket.
type nodeWatch struct {
	mu      sync.RWMutex
	st      node.Status
	folded  uint64 // counts the events folded into st (fold)
	running bool
	err     string
	modes   []string // every mode name the node knows
	allstar string   // this station's AllStar node number ("" when none)
	perSlot map[string]bool
	// beaconSet is true when the Beacon mode is set up (configured).
	beaconSet bool
	onBeacon  func() // called when beaconSet changed
}

func newNodeWatch() *nodeWatch { return &nodeWatch{err: "not connected yet"} }

func (n *nodeWatch) status() (node.Status, bool) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.st, n.running
}

func (n *nodeWatch) json() NodeJSON {
	n.mu.RLock()
	defer n.mu.RUnlock()
	out := NodeJSON{Status: n.st, Running: n.running, Error: n.err}
	out.SetupNeeded = n.running && !n.st.Configured
	return out
}

func (n *nodeWatch) set(st node.Status) {
	n.mu.Lock()
	n.st, n.running, n.err = st, true, ""
	n.mu.Unlock()
}

// fold puts an event into the status without reading it again.
func (n *nodeWatch) fold(f func(*node.RadioStatus)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f(&n.st.Radio)
	n.folded++
}

func (n *nodeWatch) foldedSoFar() uint64 {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.folded
}

// setRead is set for a status asked for when foldedSoFar was at. It returns
// false if events were folded in since: st may be from before them, so what
// they changed stays as they left it, and the status must be read again.
func (n *nodeWatch) setRead(st node.Status, at uint64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	same := n.folded == at
	if !same {
		was := n.st.Radio
		st.Radio.PTT, st.Radio.COS, st.Radio.TestTone = was.PTT, was.COS, was.TestTone
		st.Radio.RxActive, st.Radio.RxNotLinked = was.RxActive, was.RxNotLinked
	}
	n.st, n.running, n.err = st, true, ""
	return same
}

func (n *nodeWatch) down(err error) {
	n.mu.Lock()
	n.running = false
	n.err = "the node is not running"
	if err != nil && !errors.Is(err, node.ErrUnavailable) {
		n.err = err.Error()
	}
	n.mu.Unlock()
}

func (n *nodeWatch) setModes(l []node.ModeInfo) {
	names := make([]string, 0, len(l))
	as := ""
	beacon := false
	per := map[string]bool{}
	for _, m := range l {
		names = append(names, m.Name)
		if len(m.Slots) == 2 {
			per[m.Name] = true
		}
		if m.Name == mode.Beacon {
			beacon = m.Configured
		}
		if m.Name == modeAllStar {
			as = m.Settings.Get("node", "")
		}
	}
	n.mu.Lock()
	n.modes, n.allstar, n.perSlot = names, as, per
	changed := n.beaconSet != beacon
	n.beaconSet = beacon
	cb := n.onBeacon
	n.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
}

// slotMode reports whether mode m runs on both slots of the hat, with a
// talkgroup per slot.
func (n *nodeWatch) slotMode(m string) bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.perSlot[m]
}

// splitOn reports whether the node runs in Split (a mode per timeslot).
func (n *nodeWatch) splitOn() bool {
	st, _ := n.status()
	return st.Split
}

func (n *nodeWatch) modeNames() []string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.modes
}

func (n *nodeWatch) allStarNode() string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.allstar
}

// splitHost is the mode on radio slot (1 or 2) in Split. Slot 0 is the
// node's default: TS2's mode, else TS1's.
func splitHost(st node.Status, slot int) string {
	for _, ss := range st.Slots {
		if ss.Slot == slot {
			return ss.Active
		}
	}
	if slot == 0 {
		if st.Active != "" {
			return st.Active
		}
		for _, ss := range st.Slots {
			if ss.Active != "" {
				return ss.Active
			}
		}
	}
	return ""
}

// splitSlotFor is the radio slot a command for mode m with slot goes to in
// Split: 1 or 2 as given, else the slot m already runs on, else TS2 (the
// node's own rule).
func splitSlotFor(st node.Status, m string, slot int) int {
	if slot == 1 || slot == 2 {
		return slot
	}
	for _, ss := range st.Slots {
		if m != "" && ss.Active == m {
			return ss.Slot
		}
	}
	return 2
}

// splitLinked is linkedOn for the mode on radio slot in Split: m runs on
// that slot and is linked to target (any when empty).
func splitLinked(st node.Status, m, target string, slot int) bool {
	if slot != 1 {
		slot = 2 // a window with no slot is TS2's
	}
	for _, ss := range st.Slots {
		if ss.Slot != slot {
			continue
		}
		if ss.Active != m || ss.Mode == nil || ss.Mode.Target == nil {
			return false
		}
		switch ss.Mode.State {
		case mode.StateConnected, mode.StateConnecting:
		default:
			return false
		}
		return target == "" || strings.EqualFold(ss.Mode.Target.ID, target)
	}
	return false
}

// linkedOn is linkedTo for slot (1 or 2) of a mode with a talkgroup per
// slot: the target linked on that slot (with slot 0, on either slot). A
// mode with one target is linkedTo.
func linkedOn(st node.Status, m, target string, slot int) bool {
	if st.Mode == nil || len(st.Mode.Slots) == 0 {
		return linkedTo(st, m, target)
	}
	if slot == 0 {
		if target == "" {
			return linkedTo(st, m, "")
		}
		return slotOf(st, m, target) != 0
	}
	if st.Active != m {
		return false
	}
	switch st.Mode.State {
	case mode.StateConnected, mode.StateConnecting:
	default:
		return false
	}
	for _, ss := range st.Mode.Slots {
		if ss.Slot == slot && ss.Target != nil {
			return target == "" || strings.EqualFold(ss.Target.ID, target)
		}
	}
	return false
}

// slotOf is the slot target is linked on, with mode m active and keeping a
// talkgroup per slot (0: none).
func slotOf(st node.Status, m, target string) int {
	if st.Active != m || st.Mode == nil {
		return 0
	}
	switch st.Mode.State {
	case mode.StateConnected, mode.StateConnecting:
	default:
		return 0
	}
	for _, ss := range st.Mode.Slots {
		if ss.Target != nil && strings.EqualFold(ss.Target.ID, target) {
			return ss.Slot
		}
	}
	return 0
}

// linkedTo reports whether st has mode m active and linked to target (any
// target when target is empty).
func linkedTo(st node.Status, m, target string) bool {
	if st.Active != m || st.Mode == nil || st.Mode.Target == nil {
		return false
	}
	switch st.Mode.State {
	case mode.StateConnected, mode.StateConnecting:
	default:
		return false
	}
	return target == "" || strings.EqualFold(st.Mode.Target.ID, target)
}

// broadcastNodeStatus sends the cached status as the SSE event "node". One at
// a time: an older status sent after a newer one would stay on the pages.
func (s *Server) broadcastNodeStatus() {
	s.nodeSend.Lock()
	defer s.nodeSend.Unlock()
	f := frame("node", s.nodeJSON())
	s.hub.broadcast(sseMsg{all: f})
}

// nodeChanged refreshes the cached status soon (after a command; the event
// stream reports most changes too, this makes the reply and the next read
// agree).
func (s *Server) nodeChanged() {
	select {
	case s.nwKick <- struct{}{}:
	default:
	}
}

// adopt caches a status a command returned, then asks for a fresh read. That
// status is from the moment of the command: the node's events may have been
// folded in since (a refresh that ran first), and this would put the older
// state back ("Connecting…" for good). The kick reads the node's current
// state again, so the cache ends up there whatever the order. refreshLoop
// adopts its own reads with setRead, and kicks only if an event came meanwhile.
func (s *Server) adopt(st node.Status) {
	s.setAndBroadcast(st)
	s.nodeChanged()
}

// setAndBroadcast caches st and sends it as the SSE event "node".
func (s *Server) setAndBroadcast(st node.Status) {
	s.nw.set(st)
	s.broadcastNodeStatus()
}

// dropHiddenBackground stops every mode that runs in the background but is
// not in the Dashboard's mode row (addedModes, see st): a mode taken off the
// row is not left connected to its network out of sight. A node that never
// saved the row (from before 1.5.0) keeps them all. An error leaves the mode
// running until the next try (the next change of the row, or the node
// connecting again).
func (s *Server) dropHiddenBackground(ctx context.Context, st node.Status) {
	a := s.settings().AddedModes
	if a == nil || s.d.Node == nil {
		return
	}
	for _, b := range st.Background {
		if slices.Contains(*a, b.Mode) {
			continue
		}
		if nst, err := s.d.Node.StopBackground(ctx, b.Mode); err == nil {
			s.adopt(nst)
		}
	}
}

// watchNode follows the node's event stream until ctx is done, and
// subscribes again (with backoff) whenever the stream ends.
func (s *Server) watchNode(ctx context.Context) {
	if s.d.Node == nil {
		return
	}
	go s.refreshLoop(ctx)
	wait := s.NodeRetry
	for ctx.Err() == nil {
		st, ch, err := s.d.Node.Subscribe(ctx)
		if err != nil {
			s.nw.down(err)
			s.broadcastNodeStatus()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait < 8*s.NodeRetry {
				wait *= 2
			}
			continue
		}
		wait = s.NodeRetry
		// Modes first: once the status says running, the mode names
		// (for validating favorites and schedules) are known.
		s.refreshModes(ctx)
		s.nw.set(st)
		s.dropHiddenBackground(ctx, st) // a mode taken off the row before this release may still run
		if h, err := s.d.Node.LastHeard(ctx, 2*nowcalling.RecentMax); err == nil {
			s.nc.tr.Seed(h)
		}
		s.broadcastNodeStatus()
		s.nodeChanged() // st is from before the reads above; a command may have changed the node since
		for ev := range ch {
			s.nodeEvent(ctx, ev)
		}
		if ctx.Err() != nil {
			return
		}
		s.nw.down(nil)
		s.nc.tr.TalkEnd("")
		s.broadcastNodeStatus()
	}
}

// refreshLoop re-reads the status when nodeChanged asked, at most a few
// times a second.
func (s *Server) refreshLoop(ctx context.Context) {
	failed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.nwKick:
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		folded := s.nw.foldedSoFar()
		st, err := s.d.Node.Status(cctx)
		cancel()
		if err == nil {
			failed = 0
			if !s.nw.setRead(st, folded) {
				s.nodeChanged()
			}
			s.broadcastNodeStatus()
		} else if failed++; failed <= 3 {
			// A failed read must not drop the request: with no further
			// event the cache would keep the status from before the change
			// (a guided test running, say) until something else happens.
			// Bounded, so a node that is down is not polled forever (the
			// subscription's own retry brings the status back then).
			s.nodeChanged()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// refreshModes re-reads the mode list (names and the AllStar node number).
func (s *Server) refreshModes(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if l, err := s.d.Node.Modes(cctx); err == nil {
		s.nw.setModes(l)
	}
}

// nodeEvent folds one event of the node's stream.
func (s *Server) nodeEvent(ctx context.Context, ev node.Event) {
	switch ev.Kind {
	case node.EventPTT, node.EventCOS, node.EventRx, node.EventNotLinked, node.EventTone:
		if ev.On != nil {
			s.nw.fold(func(r *node.RadioStatus) {
				switch ev.Kind {
				case node.EventPTT:
					r.PTT = *ev.On
				case node.EventCOS:
					r.COS = *ev.On
				case node.EventTone:
					r.TestTone = *ev.On
				case node.EventNotLinked:
					r.RxNotLinked = *ev.On
				default:
					// A local station's audio started or stopped going to
					// the active mode: the Dashboard's own-transmission tile.
					r.RxActive = *ev.On
				}
			})
			s.broadcastNodeStatus()
		}
	case node.EventModem, node.EventVocoder:
		// The hat and the vocoder open on their own time (and may come back): read the
		// status again so the Dashboard follows without a command.
		s.nodeChanged()
	case node.EventMode:
		if ev.Mode == nil {
			return
		}
		if ev.Background {
			s.backgroundEvent(ev)
			return
		}
		switch ev.Mode.Kind {
		case mode.EventTalkStart:
			if ev.Mode.Talker != nil {
				s.nc.tr.TalkStart(ev.Mode.Mode, *ev.Mode.Talker)
			}
			s.nodeChanged()
		case mode.EventTalkEnd:
			slot := 0
			if ev.Mode.Talker != nil {
				slot = ev.Mode.Talker.Slot
			}
			s.nc.tr.TalkEndSlot(ev.Mode.Mode, slot)
			s.nodeChanged()
		case mode.EventState:
			s.nodeChanged()
		case mode.EventError, mode.EventText:
			s.nodeChanged()
			s.broadcastNodeEvent(ev)
		}
	case node.EventSelect:
		s.nc.tr.TalkEnd("")
		s.nodeChanged()
	case node.EventConfig:
		s.refreshModes(ctx)
		s.nodeChanged()
		s.broadcastNodeEvent(ev)
	case node.EventTGIF:
		// The TGIF statics card changed (a read finished): clients re-read it.
		s.broadcastNodeEvent(ev)
	case node.EventLevel:
		s.nodeChanged()
	case node.EventRFQuality:
		// The live BER of an RF call on the hat; "call": a call ended and
		// its Last heard row has its BER, which the web reads again.
		s.nodeChanged()
		if ev.Text == "call" {
			s.broadcastNodeEvent(ev)
		}
	case node.EventHeard:
		// A network call that never reached the radio (busy, or no audio).
		if ev.Heard != nil {
			s.nc.tr.Heard(*ev.Heard)
		}
		s.nodeChanged()
	case node.EventID, node.EventLog:
		s.nodeChanged()
		s.broadcastNodeEvent(ev)
	}
}

// backgroundEvent folds an event of a mode running in the background: its
// call lights its chip (the node status lists it) and, once over, goes to
// the recent calls; it never shows in Now calling, which is the active
// mode's.
func (s *Server) backgroundEvent(ev node.Event) {
	switch ev.Mode.Kind {
	case mode.EventTalkStart:
		s.nodeChanged()
	case mode.EventTalkEnd:
		if t := ev.Mode.Talker; t != nil && !t.Since.IsZero() && ev.Mode.At.Sub(t.Since) >= nowcalling.MinDuration {
			s.nc.tr.Heard(mode.Heard{Mode: ev.Mode.Mode, Callsign: t.Callsign, Name: t.Name, Place: t.Place, ID: t.ID,
				Target: t.Target, Slot: t.Slot, Start: t.Since, End: ev.Mode.At, Duration: ev.Mode.At.Sub(t.Since)})
		}
		s.nodeChanged()
	case mode.EventState:
		s.nodeChanged()
	}
}

// broadcastNodeEvent forwards an event worth showing (a log line, a mode
// error or text, a station ID, a config change) as the SSE event
// "nodeevent" to logged-in clients.
func (s *Server) broadcastNodeEvent(ev node.Event) {
	f := frame("nodeevent", ev)
	s.hub.broadcast(sseMsg{all: f})
}

// SystemNode adapts a node client to system.New: the start time and the
// active mode, for the System tab.
func SystemNode(n Node) func(ctx context.Context) (system.NodeInfo, error) {
	return func(ctx context.Context) (system.NodeInfo, error) {
		if n == nil {
			return system.NodeInfo{}, errNoNode
		}
		st, err := n.Status(ctx)
		if err != nil {
			return system.NodeInfo{}, err
		}
		return system.NodeInfo{Started: st.Started, Mode: st.Active}, nil
	}
}
