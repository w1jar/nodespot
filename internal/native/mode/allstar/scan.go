package allstar

import (
	"context"
	"errors"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Scan links: one receive-only link per favorite node, so the favorites
// show at once whether a node is keyed, without polling a stats service.
//
// A scan link is an ordinary IAX2 link that never keys and whose audio is
// dropped unread, like app_rpt's local monitor (ilink 8): app_rpt does not
// tell the far node about the link mode, so the far node sees a normal
// link and sends its traffic (its local receiver and its other links)
// whenever it carries any; we only read the key state. Scan links are not
// reported in our link list or to the AllStarLink status server, so they
// never show as our node's links.
//
// While AllStar is the active mode every AllStar favorite is scanned;
// while it runs in the background only the pinned ones; when it is not
// started, none. The node we are linked to is not scanned (the link
// carries the same traffic), nor are the nodes on the "never scan" list
// (KeyScanSkip), such as parrots.
//
// A node that ends a scan link itself (a disconnect or hangup once the
// link is up) does not want it: it is not dialed again until the mode
// stops or the operator adds or edits its favorite (RetryScan).
//
// When we disconnect from a node we dialed, or link elsewhere, and the node
// is to be scanned, the call is not hung up: it goes on as the node's scan
// link (handOver), as app_rpt turns a transceive link into a monitor link
// without redialing. Some nodes hang up a link from a node that has just
// left them. Otherwise (the node dropped us, the link was incoming, or it
// left from the IAX port, which the next link needs) the
// scan link waits ScanSettle before dialing, and if that first dial fails
// it is retried after the usual short delay, not scanRedial.

// scanRedial is how long a scan link waits before dialing a node again
// after the node refused or dropped it on purpose, or is unknown: such a
// node is not hammered.
const scanRedial = 10 * time.Minute

// scanLink is one running scan link.
type scanLink struct {
	cancel context.CancelFunc
	done   chan struct{}
	st     mode.ScanNode
	call   Link // the answered call, while scanOnce reads it (under m.mu)
	keep   bool // takeScan: end without hanging up the call (under m.mu)
}

// takeScan stops node n's scan link and returns its call, still up, for
// the main link (Connect), as app_rpt turns a monitor link into a
// transceive link without redialing: some nodes hang up a link from a node
// that has just left them. Nil when no scan link to n is up.
func (m *Mode) takeScan(n string) (Link, bool) {
	m.scan.opMu.Lock()
	defer m.scan.opMu.Unlock()
	m.mu.Lock()
	sl := m.scan.links[n]
	if sl == nil || sl.call == nil {
		m.mu.Unlock()
		return nil, false
	}
	sl.keep = true
	call := sl.call
	m.mu.Unlock()
	// Listed until scanOnce stops, so a key event it reads meanwhile still
	// sets the state read here.
	sl.cancel()
	<-sl.done
	m.mu.Lock()
	tracked := sl.st.State == mode.ScanKeyed
	if m.scan.links[n] == sl {
		delete(m.scan.links, n)
	}
	m.mu.Unlock()
	select {
	case <-call.Done():
		return nil, false // ended meanwhile: dial as usual
	default:
	}
	keyed := rxKeyed(call, tracked)
	m.env.Logger().Info("allstar: scan link kept as the link", "node", m.node, "to", n, "keyed", keyed, "tracked", tracked)
	m.publishScan()
	return call, keyed
}

// scanner is the AllStar mode's set of scan links.
type scanner struct {
	opMu   sync.Mutex // orders rescans
	all    []string   // favorites to scan while active
	pinned []string   // favorites to scan in the background
	links  map[string]*scanLink
	ended  map[string]bool // nodes that ended a scan link; not dialed again
	// unlinked holds when our link to a node last ended (scanUnlinked),
	// until its next scan link starts.
	unlinked map[string]time.Time
	// handover is the node whose call pump hands to its scan link instead
	// of hanging up (leaving); adopt holds handed-over calls until rescan
	// starts their scan links.
	handover string
	adopt    map[string]keptCall
	// held: Connect or Disconnect is moving the link (holdScan), and
	// rescans wait for its own at the end. In between, the status still
	// names the old target: a rescan would hang up the call handed back
	// to its scan link and dial the node being linked.
	held bool
}

// holdScan stops rescans until releaseScan, which rescans. It waits for
// a rescan in progress, which may have read the status before the hold.
func (m *Mode) holdScan() {
	m.scan.opMu.Lock()
	defer m.scan.opMu.Unlock()
	m.mu.Lock()
	m.scan.held = true
	m.mu.Unlock()
}

func (m *Mode) releaseScan() {
	m.mu.Lock()
	m.scan.held = false
	m.mu.Unlock()
	m.rescan()
}

// rxKeyed is whether the far node of l is transmitting: the call's own
// key state when it keeps one (an iax2 call), else tracked, what its key
// events said.
func rxKeyed(l Link, tracked bool) bool {
	if k, ok := l.(interface{ RxKeyed() bool }); ok {
		return k.RxKeyed()
	}
	return tracked
}

// keptCall is a call handed over to a scan link, and whether the far node
// was transmitting then.
type keptCall struct {
	l     Link
	keyed bool
}

// leaving prepares the end of our link to t (Connect, Disconnect): its
// scan link settles first, and when we dialed it and it is to be scanned,
// the call is handed to the scan link instead of hung up.
func (m *Mode) leaving(t *mode.Target) {
	if t == nil || t.App {
		return
	}
	m.scanUnlinked(t.ID)
	// A call from the IAX port is not kept: the next link needs the port.
	if t.Incoming || m.fixedPort() || !m.scanWants(t.ID, false) {
		return
	}
	m.mu.Lock()
	m.scan.handover = t.ID
	m.mu.Unlock()
}

// handOver keeps the ending call l to t for t's scan link, if leaving asked
// for it. False: hang it up.
func (m *Mode) handOver(t mode.Target, l Link, keyed bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.Incoming || m.scan.handover != t.ID {
		return false
	}
	m.scan.handover = ""
	if m.scan.adopt == nil {
		m.scan.adopt = map[string]keptCall{}
	}
	k := rxKeyed(l, keyed)
	m.scan.adopt[t.ID] = keptCall{l, k}
	m.env.Logger().Info("allstar: link kept as a scan link", "node", m.node, "to", t.ID, "keyed", k, "tracked", keyed)
	return true
}

// scanUnlinked records that our link to node has ended, so its next scan
// link settles first.
func (m *Mode) scanUnlinked(node string) {
	m.mu.Lock()
	if m.scan.unlinked == nil {
		m.scan.unlinked = map[string]time.Time{}
	}
	now := time.Now()
	for n, at := range m.scan.unlinked {
		if now.Sub(at) > m.opt.ScanSettle {
			delete(m.scan.unlinked, n) // not a favorite to scan, or long settled
		}
	}
	m.scan.unlinked[node] = now
	m.mu.Unlock()
}

// scanEndedMsg is the scan error of a node that ended its scan link.
const scanEndedMsg = "the node ended the scan link"

// RetryScan lets the given nodes be scanned again after they ended a scan
// link (their favorite was added or edited).
func (m *Mode) RetryScan(nodes []string) {
	m.mu.Lock()
	for _, n := range nodes {
		if !m.scan.ended[n] {
			continue
		}
		delete(m.scan.ended, n)
		if sl := m.scan.links[n]; sl != nil && sl.st.State == mode.ScanEnded {
			delete(m.scan.links, n) // its goroutine is gone; rescan starts a new one
		}
	}
	m.mu.Unlock()
	m.rescan()
}

// SetScan sets the favorites to scan (mode.Scanner).
func (m *Mode) SetScan(all, pinned []string) {
	m.mu.Lock()
	m.scan.all = append([]string(nil), all...)
	m.scan.pinned = append([]string(nil), pinned...)
	m.mu.Unlock()
	m.rescan()
}

// SetMuted moves the mode between active and background (mode.Muter):
// the background scans only the pinned favorites.
func (m *Mode) SetMuted(on bool) {
	m.Base.SetMuted(on)
	m.rescan()
}

// scanWanted is the set of nodes to scan now.
func (m *Mode) scanWanted() map[string]bool {
	m.mu.Lock()
	started := m.started
	list := m.scan.all
	if m.Muted() {
		list = m.scan.pinned
	}
	m.mu.Unlock()
	want := map[string]bool{}
	if !started {
		return want
	}
	linked := ""
	if t := m.Status().Target; t != nil && !t.App {
		linked = t.ID
	}
	for _, n := range list {
		if scannable(n) && n != m.node && n != linked && !m.scanSkip[n] {
			want[n] = true
		}
	}
	return want
}

// scanWants reports whether node n is to be scanned once we are not linked
// to it: a favorite on the current list that may be scanned and has not
// ended a scan link. withEnded counts a node that ended one too.
func (m *Mode) scanWants(n string, withEnded bool) bool {
	m.mu.Lock()
	started := m.started
	list := m.scan.all
	if m.Muted() {
		list = m.scan.pinned
	}
	ended := m.scan.ended[n]
	m.mu.Unlock()
	if !started || (ended && !withEnded) || !scannable(n) || n == m.node || m.scanSkip[n] {
		return false
	}
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

// scannable reports whether n is a public AllStar node number: private
// nodes (below 2000) and EchoLink numbers (3000000 to 3999999) have no
// address to dial.
func scannable(n string) bool {
	if !ValidNode(n) {
		return false
	}
	v, err := strconv.Atoi(n)
	if err != nil {
		return false
	}
	return v >= 2000 && (v < 3000000 || v > 3999999)
}

// rescan starts and stops scan links to match scanWanted.
func (m *Mode) rescan() {
	m.scan.opMu.Lock()
	defer m.scan.opMu.Unlock()
	m.mu.Lock()
	held := m.scan.held
	m.mu.Unlock()
	if held {
		return // releaseScan rescans
	}
	want := m.scanWanted()
	var stop []*scanLink
	m.mu.Lock()
	if m.scan.links == nil {
		m.scan.links = map[string]*scanLink{}
	}
	if !m.started {
		m.scan.ended = nil // a node that ended a scan link is tried again after a restart
		m.scan.unlinked = nil
	}
	var orphans []Link // handed-over calls no scan link takes
	for n, sl := range m.scan.links {
		if !want[n] {
			stop = append(stop, sl)
			delete(m.scan.links, n)
		}
	}
	for n := range want {
		if _, ok := m.scan.links[n]; ok {
			continue
		}
		if m.scan.ended[n] {
			done := make(chan struct{})
			close(done)
			m.scan.links[n] = &scanLink{cancel: func() {}, done: done,
				st: mode.ScanNode{Node: n, State: mode.ScanEnded, Since: m.env.Clock()(), Error: scanEndedMsg}}
			continue
		}
		var settle time.Duration
		kept, adopted := m.scan.adopt[n]
		if adopted {
			delete(m.scan.adopt, n)
			delete(m.scan.unlinked, n) // nothing to settle: the call is up
		} else if at, ok := m.scan.unlinked[n]; ok {
			delete(m.scan.unlinked, n)
			settle = m.opt.ScanSettle - time.Since(at)
			if settle <= 0 {
				settle = time.Nanosecond // settled already; still the first dial after an unlink
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		sl := &scanLink{cancel: cancel, done: make(chan struct{}),
			st: mode.ScanNode{Node: n, State: mode.ScanConnecting, Since: m.env.Clock()()}}
		if adopted { // the call is up: its state at once, no "connecting" flash
			sl.call = kept.l // takeScan can take it before runScan starts
			sl.st.State = mode.ScanIdle
			if kept.keyed {
				sl.st.State, sl.st.LastKeyed = mode.ScanKeyed, sl.st.Since
			}
		}
		m.scan.links[n] = sl
		go m.runScan(ctx, sl, settle, kept)
	}
	for n, k := range m.scan.adopt {
		orphans = append(orphans, k.l)
		delete(m.scan.adopt, n)
	}
	m.mu.Unlock()
	for _, l := range orphans {
		_ = l.Hangup()
	}
	for _, sl := range stop {
		sl.cancel()
	}
	for _, sl := range stop {
		<-sl.done
	}
	m.publishScan()
}

// publishScan copies the scan links into the status and tells the node.
func (m *Mode) publishScan() {
	m.mu.Lock()
	l := make([]mode.ScanNode, 0, len(m.scan.links))
	for _, sl := range m.scan.links {
		l = append(l, sl.st)
	}
	m.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].Node < l[j].Node })
	if len(l) == 0 {
		l = nil
	}
	m.SetScanNodes(l)
	m.Emit(mode.Event{Kind: mode.EventScan})
}

// setScan changes one scan link's state, if it is still running.
func (m *Mode) setScan(sl *scanLink, f func(st *mode.ScanNode)) {
	m.mu.Lock()
	if m.scan.links[sl.st.Node] != sl {
		m.mu.Unlock()
		return
	}
	prev := sl.st
	f(&sl.st)
	if sl.st.State != prev.State {
		sl.st.Since = m.env.Clock()()
	}
	changed := sl.st != prev
	m.mu.Unlock()
	if changed {
		m.publishScan()
	}
}

// runScan keeps one scan link up until ctx ends. settle, when not zero,
// is the wait before the first dial after our link to the node ended; that
// dial, if it fails, is retried after the short delay. kept, if its call is set, is
// a call handed over by the main link, used instead of the first dial.
func (m *Mode) runScan(ctx context.Context, sl *scanLink, settle time.Duration, kept keptCall) {
	defer close(sl.done)
	defer func() {
		// Stopped before scanOnce took the handed-over call: hang it up,
		// unless takeScan keeps it as the link.
		if kept.l == nil {
			return
		}
		m.mu.Lock()
		keep := sl.keep
		sl.call = nil
		m.mu.Unlock()
		if !keep {
			_ = kept.l.Hangup()
		}
	}()
	n := sl.st.Node
	delay := m.opt.RetryMin
	afterUnlink := settle > 0
	if afterUnlink {
		select {
		case <-ctx.Done():
			return
		case <-time.After(settle):
		}
	}
	for {
		if !m.scanReady(ctx) {
			return
		}
		up := false
		err := m.scanOnce(ctx, sl, func() { up = true }, kept)
		kept = keptCall{}
		if ctx.Err() != nil {
			return
		}
		msg := "link dropped"
		if err != nil {
			msg = err.Error()
		}
		m.env.Logger().Debug("allstar: scan link", "node", n, "err", msg)
		if up && farEnded(err) {
			m.env.Logger().Info("allstar: node ended the scan link; not scanned again until AllStar restarts or its favorite is edited", "node", n)
			m.mu.Lock()
			current := m.scan.links[n] == sl
			if current {
				if m.scan.ended == nil {
					m.scan.ended = map[string]bool{}
				}
				m.scan.ended[n] = true
			}
			m.mu.Unlock()
			m.setScan(sl, func(st *mode.ScanNode) { st.State, st.Error = mode.ScanEnded, scanEndedMsg })
			return
		}
		m.setScan(sl, func(st *mode.ScanNode) { st.State, st.Error = mode.ScanConnecting, msg })
		wait := delay
		first := afterUnlink
		afterUnlink = false
		switch {
		case first && !up:
			// The node may still have been dropping our old link.
		case farEnded(err) || errors.Is(err, iax2.ErrRejected) || errors.Is(err, iax2.ErrAuth) || errors.Is(err, iax2.ErrNodeNotFound):
			wait = scanRedial
		case up:
			delay = m.opt.RetryMin // it was up: start over from the short delay
			wait = delay
		default:
			delay *= 2
			if delay > m.opt.RetryMax {
				delay = m.opt.RetryMax
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// scanReady holds a scan link until the registration is ready, as
// waitReady does for the main link, without changing the mode's state.
func (m *Mode) scanReady(ctx context.Context) bool { return m.regWait(ctx, nil) }

// scanOnce dials one scan link, or takes over the call kept, and reads
// its key state until it ends. up is called once the far node answers.
func (m *Mode) scanOnce(ctx context.Context, sl *scanLink, up func(), kept keptCall) error {
	n := sl.st.Node
	l := kept.l
	if l == nil {
		addr, err := m.opt.Resolve(ctx, n)
		if err != nil {
			return err
		}
		// Always from an ephemeral port: the IAX port belongs to the main
		// link or the listener (app_rpt checks only the IP).
		cfg := iax2.Config{LocalNode: m.node, RemoteNode: n, Addr: addr,
			Secret: m.password, Callsign: m.callsign, Logger: m.env.Logger(),
			ListenAddr: netip.AddrPort{}}
		if l, err = m.opt.Dial(ctx, cfg); err != nil {
			return err
		}
	}
	up()
	m.mu.Lock()
	sl.call = l
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		sl.call = nil
		m.mu.Unlock()
	}()
	m.setScan(sl, func(st *mode.ScanNode) {
		st.State, st.Error = mode.ScanIdle, ""
		if kept.keyed { // handed over mid-transmission: no key-up comes
			st.State, st.LastKeyed = mode.ScanKeyed, m.env.Clock()()
		}
	})
	recv, events := l.Recv(), l.Events()
	for {
		select {
		case <-ctx.Done():
			m.mu.Lock()
			keep := sl.keep
			m.mu.Unlock()
			if !keep {
				_ = l.Hangup()
			}
			return nil
		case _, ok := <-recv:
			// The audio is never played: drop it.
			if !ok {
				recv = nil
			}
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Kind != iax2.EventRxKey {
				continue
			}
			keyed := ev.Keyed
			m.setScan(sl, func(st *mode.ScanNode) {
				st.LastKeyed = m.env.Clock()()
				if keyed {
					st.State = mode.ScanKeyed
				} else {
					st.State = mode.ScanIdle
				}
			})
		case <-l.Done():
			if err := l.Err(); err != nil {
				return err
			}
			return errors.New("call ended")
		}
	}
}
