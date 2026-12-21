package homebrew

import (
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
)

// IPSC3 (https://wiki.ipsc3.net) logs a hotspot in like DMR+, but links a
// dynamic talkgroup differently (the ipsc3 option turns this on):
//
//   - The first stream to a talkgroup the hotspot is not linked ("camped") on
//     only links it; it is not routed, however long. After it the server
//     says "<tg> now linked". Later streams to it are routed.
//   - The link drops after the talkgroup's idle timeout (30 to 300 s on the
//     public servers, most 90 s): voice sent or received on it keeps it.
//   - Keying another talkgroup replaces the link, TG 400 ends it, a private
//     call ends it. The static call channel needs no link.
//   - Each slot holds its own link on a duplex hotspot; a simplex hotspot has
//     one.
//
// The client keeps its own idea of each link (camps, by rxKey). A tune links
// at once, as on DMR+ (the operator hears "now linked"). A call to a
// talkgroup whose link has lapsed is preceded by a short link key-up and a
// gap (LinkGap), so the operator's first over is routed; the audio waits in
// the mode's queue meanwhile. Nothing is ever re-linked in the background:
// once a link lapses the slot plays whatever the server sends (the call
// channel) until the next key-up or tune. A tune is not dropped when its link
// lapses.

// LinkGap is the pause between the link key-up a call needs (its talkgroup
// is not linked) and the call itself, so the server has ended the link
// stream before the call starts. The "now linked" prompt is not waited for.
const LinkGap = 100 * time.Millisecond

// DefaultCampTimeout is the link timeout of a talkgroup the server's list
// does not give: the shortest of the public servers, so a link is never
// thought up when it is not (that loses an over; the other error only sends
// a needless link key-up).
const DefaultCampTimeout = 30 * time.Second

// campMargin is taken off a link's timeout: the client counts from when it
// sent or heard the last voice, the server from when it got or sent it.
const campMargin = 2 * time.Second

// The talkgroups every IPSC3 server has (besides unlinkTG, 400).
const (
	ipsc3ScanTG   = 777
	ipsc3DataTG   = 9998
	ipsc3ParrotTG = 9990
)

// campState is the talkgroup linked on an rx index and when voice was last
// sent or heard on it (or the link key-up was sent), and on which login
// (Net.loginN).
type campState struct {
	tg    uint32
	last  time.Time
	login uint64
}

func (n *Net) clock() time.Time {
	if n.now != nil {
		return n.now()
	}
	return time.Now()
}

// SetCampTimeouts gives the link timeout of each talkgroup (network.Camper);
// f returns 0 for one it does not know (DefaultCampTimeout).
func (n *Net) SetCampTimeouts(f func(tg uint32) time.Duration) {
	n.mu.Lock()
	n.campTO = f
	n.mu.Unlock()
}

// Camp is the talkgroup linked on slot and whether its link is up as far as
// the client knows (network.Camper). tg is 0 without IPSC3 or a link.
func (n *Net) Camp(slot int) (tg uint32, live bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.ipsc3 {
		return 0, false
	}
	c := n.camps[n.rxKey(slot)]
	return c.tg, c.tg != 0 && n.liveLocked(slot, c.tg)
}

// CampUntil is the talkgroup linked on slot, when the client takes its link
// as lapsed (Camp's live turns false) and the window a voice gives it
// (network.CampClock). tg is 0 without IPSC3 or a link.
func (n *Net) CampUntil(slot int) (tg uint32, until time.Time, window time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.ipsc3 {
		return 0, time.Time{}, 0
	}
	c := n.camps[n.rxKey(slot)]
	if c.tg == 0 {
		return 0, time.Time{}, 0
	}
	window = n.campTimeoutLocked(c.tg) - campMargin
	return c.tg, c.last.Add(window), window
}

func (n *Net) campTimeoutLocked(tg uint32) time.Duration {
	if n.campTO != nil {
		if d := n.campTO(tg); d > 0 {
			return d
		}
	}
	return DefaultCampTimeout
}

// liveLocked reports whether tg is linked on slot and its link has not
// lapsed.
func (n *Net) liveLocked(slot int, tg uint32) bool {
	c := n.camps[n.rxKey(slot)]
	return tg != 0 && c.tg == tg && n.clock().Sub(c.last) < n.campTimeoutLocked(tg)-campMargin
}

// needsLink reports whether a group call to tg on slot is a dynamic
// talkgroup that needs a link: not the server's own (unlink, scan, data,
// parrot) and not a static of the slot.
func (n *Net) needsLinkLocked(slot int, tg uint32) bool {
	switch tg {
	case 0, n.unlinkTG, ipsc3ScanTG, ipsc3DataTG, ipsc3ParrotTG:
		return false
	}
	return !n.statics.Has(slot, tg)
}

// claimLocked reports whether a group call or tune to tg on slot has to link
// it first and, when it does, counts it linked from now, so a tune and a
// call at the same moment send one link key-up between them.
func (n *Net) claimLocked(slot int, tg uint32) bool {
	if !n.ipsc3 || !n.needsLinkLocked(slot, tg) || n.liveLocked(slot, tg) {
		return false
	}
	n.camps[n.rxKey(slot)] = campState{tg: tg, last: n.clock(), login: n.loginN}
	return true
}

// keyedLocked notes a stream the client starts on slot (a call or a
// key-up): a private call, the unlink talkgroup and scan end the link; a
// call to the linked talkgroup keeps it; a call to another dynamic
// talkgroup replaces it (the stream links it).
func (n *Net) keyedLocked(slot int, tg uint32, private bool) {
	if !n.ipsc3 {
		return
	}
	k := n.rxKey(slot)
	switch {
	case private || tg == n.unlinkTG || tg == ipsc3ScanTG:
		n.camps[k] = campState{}
	case n.camps[k].tg == tg:
		n.camps[k].last, n.camps[k].login = n.clock(), n.loginN
	case n.needsLinkLocked(slot, tg):
		n.camps[k] = campState{tg: tg, last: n.clock(), login: n.loginN}
	}
}

// voiceLocked notes voice on tg on slot, sent or heard: it keeps the link of
// tg, and revives one the client thought lapsed (the server still sends it).
func (n *Net) voiceLocked(slot int, tg uint32) {
	if !n.ipsc3 || tg == 0 {
		return
	}
	if c := &n.camps[n.rxKey(slot)]; c.tg == tg {
		c.last, c.login = n.clock(), n.loginN
	}
}

// lapsedLocked reports whether t, tuned on slot, is a dynamic talkgroup whose
// link has lapsed (IPSC3): the slot then plays what the server sends, as if
// nothing were tuned, until the next key-up links it again.
func (n *Net) lapsedLocked(slot int, t *ctl.Target) bool {
	if !n.ipsc3 || t == nil || t.Private || !n.needsLinkLocked(slot, t.TG) {
		return false
	}
	return !n.liveLocked(slot, t.TG)
}

// relinkLocked reports whether relink() should link t again after a login:
// on IPSC3 only a dynamic talkgroup, and not when its link was known and has
// lapsed (that would say "now
// linked" for a talkgroup the operator left long ago).
func (n *Net) relinkLocked(slot int, t ctl.Target) bool {
	if !n.ipsc3 || t.Private {
		return true
	}
	if !n.needsLinkLocked(slot, t.TG) {
		return false // a static, or one of the server's own talkgroups
	}
	c := n.camps[n.rxKey(slot)]
	return c.tg != t.TG || n.liveLocked(slot, t.TG)
}

// keyGapLocked is how much longer a stream on slot has to wait after the
// last key-up there (LinkGap), so the server has ended the key-up's stream
// (and linked its talkgroup) before the call starts.
func (n *Net) keyGapLocked(slot int) time.Duration {
	if !n.ipsc3 {
		return 0
	}
	end := n.keyEnd[n.rxKey(slot)]
	if end.IsZero() {
		return 0
	}
	return n.linkGap - n.clock().Sub(end)
}

// ipsc3TGLocked is the talkgroup a tune to tg on slot keys (0: none), for
// Tune and for relink() of a tune made at the login. Another talkgroup
// simply replaces the link, no new login. A talkgroup linked already is not
// linked again (no second "now linked"); the call channel ends a link on
// its slot, which the server would otherwise play instead of it. Of the
// server's own talkgroups only the unlink and scan are keyed; parrot and
// data would only get a key-up back. A tune that links counts as linked from
// now (claimLocked).
func (n *Net) ipsc3TGLocked(slot int, tg uint32) uint32 {
	switch {
	case n.statics.Has(slot, tg):
		if c := n.camps[n.rxKey(slot)]; c.tg != 0 && n.liveLocked(slot, c.tg) {
			return n.unlinkTG
		}
		return 0
	case !n.needsLinkLocked(slot, tg):
		if tg == n.unlinkTG || tg == ipsc3ScanTG {
			return tg
		}
		return 0
	case !n.claimLocked(slot, tg):
		return 0 // linked already
	}
	return tg
}
