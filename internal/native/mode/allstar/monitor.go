package allstar

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/statpost"
)

// Monitored nodes (docs/ASL_MONITOR.md): links that only receive, for the
// time the node is not linked, as the statics of a DMR network are. One call
// plays at a time, a call hang keeps the channel for the node heard last, and
// a keyup during the hang connects to it.
//
// A monitor's link never transmits: this file never calls Key(true) or Send.
// Only Mode.link does, and a monitored node's call becomes that by being
// taken over (takeMonitor) by the link's own goroutine, which hands it back
// unkeyed (giveBack).

const (
	maxMonitors     = 3 // each one costs its owner a stream of audio
	defaultCallHang = 10
	maxCallHang     = 300
	defaultTuneHold = 15
	maxTuneHold     = 24 * 60

	// monitorMinSpeech is how many frames with sound (20 ms each) a call needs
	// to start the call hang and to hold a tune, as on DMR: a kerchunk does not.
	monitorMinSpeech = 10
	// monitorStale is how long the call that plays may go without sound
	// before another node's call takes the channel: a hub that stays keyed
	// with nobody talking must not hold it.
	monitorStale = 5 * time.Second
	// monitorGrace is how long a monitor's link is kept while nobody can hear
	// it (the node is linked, or in the background). Its owner pays for the
	// audio; but a node that has just been left may refuse a new call, so a
	// short detour does not hang up.
	monitorGrace = 2 * time.Minute
	// monitorRefusedWait is how long a node that refused a monitor is left
	// alone: other nodes may refuse one that has just registered for so long.
	monitorRefusedWait = 10 * time.Minute
	// monitorSettled is how long a link must have been up for a hangup to be
	// the far operator's wish, not a refusal.
	monitorSettled = 15 * time.Second
	// monitorStart is how long a monitor waits before its first call, so that
	// a link remembered from before is made first.
	monitorStart = time.Second
)

// errLeft is pump's end when we leave a link that is still up: the caller
// hangs up, or hands the call back to the monitor. errLapsed is the same
// after the tune hold.
var (
	errLeft   = errors.New("left")
	errLapsed = errors.New("tune hold over")
)

// monitor is one monitored node. All of it is guarded by Mode.mu but node and
// kick.
type monitor struct {
	node string
	kick chan struct{} // something changed: monitorLoop looks again

	state mode.State
	err   string
	// ended: the far node ended the link; it is not called again until the
	// operator connects to it or the mode starts again.
	ended bool

	cur      *monCall           // the call being pumped
	returned Link               // a call handed back, not yet pumped
	dialing  context.CancelFunc // a dial in progress
	dialDone chan struct{}      // closed when that dial is over

	speech    int       // frames with sound in the call that plays
	lastSound time.Time // the last of them
}

// monCall is a monitor's call while pumpMonitor runs it.
type monCall struct {
	l    Link
	take chan chan Link // takeMonitor asks for the call
	done chan struct{}  // closed when pumpMonitor ends
}

// heardLast is the last call with speech on a monitored node.
type heardLast struct {
	node    string
	at      time.Time
	offered bool
}

// keyup is the start of a local transmission that connects to the call hang's
// node: its audio is kept until the link is there.
type keyup struct {
	node   string
	frames []audio.Frame
	ended  bool // unkeyed before that
}

// parseMonitors parses the KeyMonitor setting.
func parseMonitors(s, own string) ([]string, error) {
	l, err := ParseList(s)
	if err != nil {
		return nil, err
	}
	for _, n := range l {
		switch {
		case !ValidNode(n):
			return nil, fmt.Errorf("%q is not a node number (4 to 7 digits)", n)
		case n == own:
			return nil, fmt.Errorf("%s is this node", n)
		}
	}
	if len(l) > maxMonitors {
		return nil, fmt.Errorf("at most %d nodes", maxMonitors)
	}
	return l, nil
}

// initMonitors reads the monitor settings.
func (m *Mode) initMonitors(s mode.Settings) error {
	nodes, err := parseMonitors(s.Get(KeyMonitor, ""), m.node)
	if err != nil {
		return err
	}
	hang, err := s.Int(KeyCallHang, defaultCallHang)
	if err != nil {
		return err
	}
	hold, err := s.Int(KeyTuneHold, defaultTuneHold)
	if err != nil {
		return err
	}
	m.hangFor = time.Duration(min(max(hang, 0), maxCallHang)) * time.Second
	m.holdFor = time.Duration(min(max(hold, 0), maxTuneHold)) * time.Minute
	for _, n := range nodes {
		m.mons = append(m.mons, &monitor{node: n, kick: make(chan struct{}, 1), state: mode.StateIdle})
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&m.opt.MonitorStart, monitorStart)
	def(&m.opt.MonitorGrace, monitorGrace)
	def(&m.opt.MonitorSettled, monitorSettled)
	def(&m.opt.MonitorRefusedWait, monitorRefusedWait)
	def(&m.opt.MonitorTick, time.Second)
	return nil
}

// monitorOf is the monitor of node, or nil. The list never changes.
func (m *Mode) monitorOf(node string) *monitor {
	for _, mon := range m.mons {
		if mon.node == node {
			return mon
		}
	}
	return nil
}

// startMonitors and stopMonitors run with the mode. Called with opMu.
func (m *Mode) startMonitors() {
	if len(m.mons) == 0 || m.monCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.monCancel = cancel
	m.mu.Lock()
	for _, mon := range m.mons {
		mon.ended, mon.err, mon.state = false, "", mode.StateIdle
	}
	m.mu.Unlock()
	for _, mon := range m.mons {
		m.monWg.Add(1)
		go func() {
			defer m.monWg.Done()
			m.monitorLoop(ctx, mon)
		}()
	}
}

func (m *Mode) stopMonitors() {
	if m.monCancel == nil {
		return
	}
	m.monCancel()
	m.monCancel = nil
	m.monWg.Wait()
	m.mu.Lock()
	m.floor, m.hangNode, m.heard, m.up = nil, "", heardLast{}, nil
	m.mu.Unlock()
}

// kickMonitors has every monitor look at what it should do.
func (m *Mode) kickMonitors() {
	for _, mon := range m.mons {
		mon.wake()
	}
}

func (mon *monitor) wake() {
	select {
	case mon.kick <- struct{}{}:
	default:
	}
}

// monitorsHeardLocked reports whether the monitors can be heard now: the mode
// runs, in the foreground, and has no link and no attempt at one.
func (m *Mode) monitorsHeardLocked() bool {
	return m.started && !m.running && !m.dropping && !m.Muted()
}

// setMonitor records mon's state for the status, and tells the watchers.
func (m *Mode) setMonitor(mon *monitor, s mode.State, err string) {
	m.mu.Lock()
	changed := mon.state != s || mon.err != err
	mon.state, mon.err = s, err
	m.mu.Unlock()
	if changed {
		m.monitorsChanged()
		m.statKick()
	}
}

// monitorsChanged has the status read again.
func (m *Mode) monitorsChanged() {
	m.Emit(mode.Event{Kind: mode.EventState, State: m.State(), Text: "monitors changed"})
}

// monitorLoop keeps the link to one monitored node while it can be heard.
func (m *Mode) monitorLoop(ctx context.Context, mon *monitor) {
	delay := m.opt.RetryMin
	next := time.Now().Add(m.opt.MonitorStart) // not before
	for {
		c := m.waitMonitor(ctx, mon, next)
		if ctx.Err() != nil {
			if c != nil {
				_ = c.l.Hangup()
				close(c.done)
			}
			return
		}
		var up time.Time // when the call came up; zero for one that did not
		var err error
		if c == nil {
			if c, err = m.dialMonitor(ctx, mon); c == nil && err == nil {
				continue // no longer wanted
			}
		}
		if err == nil {
			up = time.Now()
			m.setMonitor(mon, mode.StateConnected, "")
			err = m.pumpMonitor(ctx, mon, c)
			if errors.Is(err, errLeft) {
				// Handed over to the link, or left because nobody hears it.
				m.setMonitor(mon, mode.StateIdle, "")
				delay, next = m.opt.RetryMin, time.Now()
				continue
			}
		}
		if ctx.Err() != nil {
			return
		}
		m.env.Logger().Info("allstar: monitored node lost", "node", mon.node, "err", err)
		settled := !up.IsZero() && time.Since(up) >= m.opt.MonitorSettled
		_, _, newReg := m.newReg()
		switch {
		case farEnded(err) && settled && !newReg, !m.retry:
			// As on a link: the far operator must be able to end it.
			m.endMonitor(mon.node, monitorErr(err))
			next = time.Now()
		case farEnded(err), errors.Is(err, iax2.ErrRejected), errors.Is(err, iax2.ErrAuth), errors.Is(err, iax2.ErrNodeNotFound):
			m.setMonitor(mon, mode.StateError, monitorErr(err))
			next = time.Now().Add(m.opt.MonitorRefusedWait)
		default:
			if settled {
				delay = m.opt.RetryMin
			}
			m.setMonitor(mon, mode.StateError, monitorErr(err))
			next = time.Now().Add(delay)
			delay = min(2*delay, m.opt.RetryMax)
		}
	}
}

func monitorErr(err error) string {
	if err == nil {
		return "the link ended"
	}
	return err.Error()
}

// endMonitor marks the monitor of node (if it is one) as ended by the far
// node, so it is not called again.
func (m *Mode) endMonitor(node, why string) {
	mon := m.monitorOf(node)
	if mon == nil {
		return
	}
	m.mu.Lock()
	mon.ended = true
	m.mu.Unlock()
	m.setMonitor(mon, mode.StateIdle, why)
}

// waitMonitor waits until mon has something to do: a call handed back to it,
// which it returns, or (nil) a call to make, not before next.
func (m *Mode) waitMonitor(ctx context.Context, mon *monitor, next time.Time) *monCall {
	for {
		m.mu.Lock()
		if l := mon.returned; l != nil {
			mon.returned = nil
			c := mon.setCallLocked(l)
			m.mu.Unlock()
			return c
		}
		wait := time.Until(next)
		want := m.monitorsHeardLocked() && !mon.ended
		m.mu.Unlock()
		if want && wait <= 0 {
			return nil
		}
		var due <-chan time.Time
		var t *time.Timer
		if want {
			t = time.NewTimer(wait)
			due = t.C
		}
		select {
		case <-ctx.Done():
		case <-mon.kick:
		case <-due:
		}
		if t != nil {
			t.Stop()
		}
		if ctx.Err() != nil {
			m.mu.Lock()
			defer m.mu.Unlock()
			if l := mon.returned; l != nil {
				mon.returned = nil
				return mon.setCallLocked(l)
			}
			return nil
		}
	}
}

func (mon *monitor) setCallLocked(l Link) *monCall {
	mon.cur = &monCall{l: l, take: make(chan chan Link), done: make(chan struct{})}
	return mon.cur
}

// dialMonitor calls mon's node. Both results are nil when the call is no
// longer wanted (the operator connected meanwhile).
func (m *Mode) dialMonitor(ctx context.Context, mon *monitor) (*monCall, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	m.mu.Lock()
	if !m.monitorsHeardLocked() {
		m.mu.Unlock()
		return nil, nil
	}
	mon.dialing, mon.dialDone = cancel, done
	m.mu.Unlock()
	m.setMonitor(mon, mode.StateConnecting, "")
	var l Link
	var err error
	if m.regWait(ctx, nil) {
		// Always from a free port: a set one belongs to the node's own link.
		l, err = m.dial(ctx, mon.node, false)
	}
	m.mu.Lock()
	mon.dialing = nil
	if ctx.Err() == nil && err == nil && m.monitorsHeardLocked() {
		c := mon.setCallLocked(l)
		m.mu.Unlock()
		m.env.Logger().Info("allstar: monitoring", "node", mon.node)
		return c, nil
	}
	gone := ctx.Err() != nil || !m.monitorsHeardLocked()
	m.mu.Unlock()
	if l != nil {
		_ = l.Hangup()
	}
	if gone {
		m.setMonitor(mon, mode.StateIdle, "")
		return nil, nil
	}
	return nil, err
}

// takeMonitor takes over the call to node from its monitor, which stops
// using it; nil when there is none. It ends a dial in progress, so that the
// far node never gets two calls from us. Called by the link's goroutine, with
// m.running set.
func (m *Mode) takeMonitor(node string) Link {
	mon := m.monitorOf(node)
	if mon == nil {
		return nil
	}
	m.mu.Lock()
	mon.ended = false
	if l := mon.returned; l != nil {
		mon.returned = nil
		m.mu.Unlock()
		return l
	}
	cancel, dialDone, c := mon.dialing, mon.dialDone, mon.cur
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		<-dialDone
		return nil
	}
	if c == nil {
		return nil
	}
	got := make(chan Link, 1)
	select {
	case c.take <- got:
		return <-got
	case <-c.done:
		return nil
	}
}

// giveBack hands the call l to node back to its monitor, unkeyed. False: node
// is not monitored (now), and the caller hangs up.
func (m *Mode) giveBack(node string, l Link) bool {
	mon := m.monitorOf(node)
	if mon == nil {
		return false
	}
	m.mu.Lock()
	ok := m.started && !mon.ended && mon.returned == nil && mon.cur == nil
	if ok {
		mon.returned = l
	}
	m.mu.Unlock()
	mon.wake()
	return ok
}

// pumpMonitor plays mon's call when it has the channel, until the call ends
// (its error), is taken over or is no longer heard (errLeft), or ctx ends.
func (m *Mode) pumpMonitor(ctx context.Context, mon *monitor, c *monCall) error {
	l := c.l
	defer func() {
		m.mu.Lock()
		m.releaseLocked(mon)
		mon.cur = nil
		m.mu.Unlock()
		close(c.done)
	}()
	recv, events := l.Recv(), l.Events()
	tick := time.NewTicker(m.opt.MonitorTick)
	defer tick.Stop()
	var unheard time.Time
	for {
		select {
		case <-ctx.Done():
			_ = l.Hangup()
			return ctx.Err()
		case got := <-c.take:
			m.mu.Lock()
			m.releaseLocked(mon)
			mon.cur = nil // before the link can hand it back
			m.mu.Unlock()
			got <- l
			return errLeft
		case f, ok := <-recv:
			if !ok {
				recv = nil
				continue
			}
			m.monitorFrame(mon, l, f)
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Kind == iax2.EventRxKey && !ev.Keyed {
				for len(recv) > 0 { // the call's last frames
					if f, ok := <-recv; ok {
						m.monitorFrame(mon, l, f)
					}
				}
				m.monitorUnkeyed(mon)
			}
		case <-l.Done():
			m.monitorUnkeyed(mon)
			if err := l.Err(); err != nil {
				return err
			}
			return errors.New("call ended")
		case <-tick.C:
			if !rxKeyed(l) && len(recv) == 0 {
				m.monitorUnkeyed(mon) // its event was lost
			}
			m.mu.Lock()
			heard := m.monitorsHeardLocked()
			m.mu.Unlock()
			switch {
			case heard:
				unheard = time.Time{}
			case unheard.IsZero():
				unheard = time.Now()
			case time.Since(unheard) >= m.opt.MonitorGrace:
				m.env.Logger().Info("allstar: not monitoring while nobody hears it", "node", mon.node)
				_ = l.Hangup()
				return errLeft
			}
		}
	}
}

// monitorFrame plays one frame of mon's call when mon has the channel or can
// take it. The first call wins; during the call hang only its node can.
// Everything is done under mu, so nothing plays or shows once a link owns the
// mode.
func (m *Mode) monitorFrame(mon *monitor, l Link, f audio.Frame) {
	sound := hasSound(&f)
	keyed := rxKeyed(l)
	now := m.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running || m.dropping || !m.started {
		return
	}
	if m.floor != mon {
		if !sound || !keyed {
			return // the channel is taken by a voice, not by a carrier
		}
		if o := m.floor; o != nil {
			if now.Sub(o.lastSound) < monitorStale {
				return
			}
			m.releaseLocked(o)
		}
		if h := m.hangLocked(now); h != "" && h != mon.node {
			return
		}
		m.floor, mon.speech = mon, 0
		m.TalkStart(mode.Talker{Callsign: mon.node, Name: nodeName(mon.node), Target: mon.node})
	}
	if sound {
		mon.speech++
		mon.lastSound = now
	}
	m.Deliver(f)
}

// monitorUnkeyed ends mon's call: one with speech starts the call hang.
func (m *Mode) monitorUnkeyed(mon *monitor) {
	now := m.Now()
	m.mu.Lock()
	had := m.floor == mon
	if had && mon.speech >= monitorMinSpeech && !m.Muted() {
		if m.hangFor > 0 {
			m.hangNode, m.hangUntil = mon.node, now.Add(m.hangFor)
		}
		m.heard = heardLast{node: mon.node, at: now}
	}
	m.releaseLocked(mon)
	m.mu.Unlock()
	if had {
		m.monitorsChanged() // the hang shows
	}
}

// releaseLocked frees the channel when mon has it.
func (m *Mode) releaseLocked(mon *monitor) {
	if m.floor == mon {
		m.floor = nil
		m.TalkEnd()
	}
}

// ownLocked makes the mode the link's: the monitors are silent from here
// until release.
func (m *Mode) ownLocked() {
	m.running, m.dropping = true, false
	m.hangNode = ""
	if m.floor != nil {
		m.releaseLocked(m.floor)
		m.Flush()
	}
}

// hangLocked is the node of the running call hang, "" for none.
func (m *Mode) hangLocked(now time.Time) string {
	if m.hangNode != "" && now.Before(m.hangUntil) {
		return m.hangNode
	}
	return ""
}

// keyupNodeLocked is the monitored node a keyup connects to: the call hang's.
func (m *Mode) keyupNodeLocked(now time.Time) string {
	if !m.started || m.running || m.dropping || m.nowhere {
		return ""
	}
	return m.hangLocked(now)
}

// sendUnlinkedLocked is Send with no link up: during the call hang the first
// frame connects to its node, and the audio waits for the link. A transmission
// that had nowhere to go when it started goes nowhere until it ends, as on
// DMR: a hang that starts meanwhile never connects it in mid-sentence.
func (m *Mode) sendUnlinkedLocked(f audio.Frame) {
	if m.nowhere {
		return
	}
	if m.up == nil {
		node := m.keyupNodeLocked(m.Now())
		if node == "" {
			m.nowhere = len(m.mons) > 0
			return
		}
		m.up = &keyup{node: node}
		go m.connectKeyup(m.up)
	}
	if m.up.ended {
		m.up.ended, m.up.frames = false, nil // keyed again
	}
	if len(m.up.frames) >= iax2.TxQueueMax {
		m.up.frames = m.up.frames[1:]
	}
	m.up.frames = append(m.up.frames, f)
}

// connectKeyup connects to the call hang's node for the keyup u, unless
// something else was linked first.
func (m *Mode) connectKeyup(u *keyup) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	if m.up != u || !m.started || m.running {
		if m.up == u {
			m.up = nil
		}
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	m.env.Logger().Info("allstar: keyup during the call hang, connecting", "node", u.node)
	t := mode.Target{ID: u.node}
	m.connectLocked(t)
	m.retuned(&t)
}

// takeKeyupLocked is the audio kept for the link to node, which is up now. It
// ends the keyup; audio kept for another node is dropped, never sent.
func (m *Mode) takeKeyupLocked(node string) []audio.Frame {
	u := m.up
	m.up = nil
	if u == nil || u.node != node || u.ended {
		return nil
	}
	return u.frames
}

// OnRetune implements mode.Retuner: f is told when a keyup connected to a
// monitored node and when the tune hold ended a link.
func (m *Mode) OnRetune(f func(*mode.Target)) {
	m.mu.Lock()
	m.onRetune = f
	m.mu.Unlock()
}

func (m *Mode) retuned(t *mode.Target) {
	m.mu.Lock()
	f := m.onRetune
	m.mu.Unlock()
	if f != nil {
		f(t)
	}
}

// HangTarget is the monitored node a keyup connects to now, or is connecting
// to, nil for none. The browser's push-to-talk asks it (as dv.Mode's).
func (m *Mode) HangTarget(int) *mode.Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	node := m.keyupNodeLocked(m.Now())
	if m.up != nil {
		node = m.up.node
	}
	if node == "" {
		return nil
	}
	return &mode.Target{ID: node, Name: nodeName(node)}
}

// LastHeard implements mode.LastHearer.
func (m *Mode) LastHeard() *mode.Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started || m.running || m.heard.node == "" || m.heard.offered || m.Now().Sub(m.heard.at) >= mode.LastHeardFor {
		return nil
	}
	return &mode.Target{ID: m.heard.node, Name: nodeName(m.heard.node)}
}

// OfferHang implements mode.LastHearer.
func (m *Mode) OfferHang(t mode.Target) {
	now := m.Now()
	m.mu.Lock()
	h := m.hangLocked(now)
	ok := m.monitorsHeardLocked() && m.hangFor > 0 && m.floor == nil && (h == "" || h == t.ID) &&
		m.heard.node == t.ID && !m.heard.offered
	if ok {
		m.heard.offered = true
		m.hangNode, m.hangUntil = t.ID, now.Add(m.hangFor)
	}
	m.mu.Unlock()
	if ok {
		m.monitorsChanged()
	}
}

// SetMuted puts the mode in the background or brings it back: the monitors
// are not kept up for a mode nobody hears.
func (m *Mode) SetMuted(on bool) {
	m.Base.SetMuted(on)
	m.kickMonitors()
}

// Status adds the monitors, the call hang and the tune hold to the snapshot.
func (m *Mode) Status() mode.Status {
	st := m.Base.Status()
	if len(m.mons) == 0 {
		return st
	}
	now := m.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		for _, mon := range m.mons {
			st.Monitors = append(st.Monitors, mode.Monitor{Node: mon.node, State: mon.state, Error: mon.err})
		}
	}
	if h := m.hangLocked(now); h != "" && m.started && !m.running && st.Talker == nil {
		if n, err := strconv.ParseUint(h, 10, 32); err == nil {
			st.Hang = &mode.Hang{TG: uint32(n), Until: m.hangUntil}
		}
	}
	if st.State == mode.StateConnected && m.holds(st.Target) {
		mins := int((m.holdFor - now.Sub(m.heldAt) + time.Minute - 1) / time.Minute)
		st.Detail += fmt.Sprintf(" · hang %d min", max(mins, 1))
	}
	return st
}

// holds reports whether the link to t ends by itself after the tune hold: it
// does to a monitored node, which then goes on being monitored.
func (m *Mode) holds(t *mode.Target) bool {
	return t != nil && !t.Incoming && m.holdFor > 0 && m.monitorOf(t.ID) != nil
}

// monitorLinks are the monitors for the status report, as app_rpt reports
// them: "R" for a link that only receives, "C" while it is dialed.
func (m *Mode) monitorLinks() []statpost.Link {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []statpost.Link
	for _, mon := range m.mons {
		switch mon.state {
		case mode.StateConnected:
			out = append(out, statpost.Link{Node: mon.node, Mode: statpost.ModeMonitor})
		case mode.StateConnecting:
			out = append(out, statpost.Link{Node: mon.node, Mode: statpost.ModeConnecting})
		}
	}
	return out
}

func nodeName(node string) string { return "Node " + node }

// rxKeyed reports whether the far side of l is keyed.
func rxKeyed(l Link) bool {
	k, ok := l.(interface{ RxKeyed() bool })
	return ok && k.RxKeyed()
}

// hasSound reports whether f is louder than the floor of the level reports
// (audio.VoicedFloorDb): silence and an idle hub's hiss are not.
func hasSound(f *audio.Frame) bool {
	var sum float64
	for _, v := range f {
		sum += float64(v) * float64(v)
	}
	rms := math.Sqrt(sum/float64(len(f))) / 32768
	return rms > 0 && 20*math.Log10(rms) >= audio.VoicedFloorDb
}
