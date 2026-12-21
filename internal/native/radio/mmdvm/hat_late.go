package mmdvm

import (
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/nxdn"
)

// Late entry: a received NXDN or P25 transmission whose first frames do
// not name the caller (no header heard, a damaged or non-voice link
// control) is held, voice and all, until a frame names it. Then the call
// starts with its units and the held voice follows at once, so the network
// gets one call with the right caller instead of a call from unit 0 that
// is split when the caller turns up. If nothing names it before the hold
// runs out, the call starts as unit 0 to 0 with the held voice; a caller
// named later in the same transmission is then given to that call in place
// (hatOut.identify), with no second header to the network.
//
// A hold ends early when its transmission does: a TX release or
// terminator, a lost signal, a header (NXDN HDU or VCALL, P25 HDU), or no
// frame for longer than the receive timeout, which may be shorter than
// the hold. The held voice then goes out as a call from unit 0 to 0, on
// its own: it is never given to a call that starts after it.
//
// A held call reaches the network late, so its header carries when the
// radio keyed up (network.CallHeader.Keyed): if the node's link changed in
// between (another reflector, an unlink), the call goes nowhere instead of
// to the new link.
//
// The hold is one identification interval and a little more:
//
//   - P25: a link control comes in every LDU1, 360 ms apart (LDU1, 180 ms
//     later LDU2, 180 ms later the next LDU1). 450 ms leaves 90 ms for the
//     modem and serial link to deliver it late.
//   - NXDN: the SACCH carries the VCALL in four parts, one per 80 ms voice
//     frame, and only a superframe read in order from part 1/4 counts.
//     Joining at part 2/4 waits 480 ms for a whole one (3/4: 400 ms, 4/4:
//     320 ms, 1/4: 240 ms). 560 ms leaves one frame for lateness.
const (
	p25LateHold  = 450 * time.Millisecond
	nxdnLateHold = 560 * time.Millisecond
	// lateHoldMax caps the held frames (P25 holds up to 27 in 450 ms,
	// NXDN 28): more starts the call at once.
	lateHoldMax = 64
	// nxdnSACCHGap is the longest wait for the next part of a SACCH
	// superframe. NXDN frames come every 80 ms; a gap of 160 ms or more
	// is a frame the modem never delivered, and the parts on either side
	// of it may be from two transmissions. Half way leaves 40 ms for a
	// late frame.
	nxdnSACCHGap = 120 * time.Millisecond
)

// anonHeader is the header of a call whose units are not known.
var anonHeader = network.CallHeader{Src: "0"}

// lateHold is the voice of a received transmission held until its caller
// is known.
type lateHold struct {
	on    bool
	first time.Time // the first held frame
	last  time.Time // the newest frame of the transmission, held or not
	voice [][]byte
}

// add holds voice frames (none is fine: the hold still starts).
func (l *lateHold) add(now time.Time, frames ...[]byte) {
	if !l.on {
		l.on, l.first = true, now
	}
	l.last = now
	for _, f := range frames {
		l.voice = append(l.voice, append([]byte(nil), f...))
	}
}

func (l *lateHold) full() bool { return len(l.voice) >= lateHoldMax }

func (l *lateHold) due(now time.Time, hold time.Duration) bool {
	return l.on && now.Sub(l.first) >= hold
}

// heard notes a frame of the held transmission, whether it decodes or not.
func (l *lateHold) heard(now time.Time) {
	if l.on {
		l.last = now
	}
}

// silent reports whether the held transmission has sent nothing for longer
// than timeout (the receive timeout): it has ended.
func (l *lateHold) silent(now time.Time, timeout time.Duration) bool {
	return l.on && now.Sub(l.last) > timeout
}

// release starts the held call with header h, as of its first frame, and
// plays its voice. The hold is emptied first: starting a call can reset the
// hat.
func (l *lateHold) release(h network.CallHeader, o hatOut) {
	first, voice := l.first, l.voice
	l.reset()
	o.startAt(h, first)
	for _, v := range voice {
		o.voice(v)
	}
}

func (l *lateHold) reset() { *l = lateHold{} }

// sacchCall assembles an NXDN VCALL from the SACCH of the voice frames of
// one superframe: parts 1/4 to 4/4 (structure 3 down to 0) in that order,
// each with a good CRC-6, all with one RAN, each within nxdnSACCHGap of the
// one before. Anything else (a bad CRC, a part out of turn, another RAN, a
// gap, a frame that is not a voice frame or does not decode at all) drops
// what was assembled; a part 1/4 always starts afresh. MMDVMHost assembles
// with a mask instead (CNXDNControl::processVoice); the order is kept here
// so that parts of two transmissions are never joined.
type sacchCall struct {
	next int // the part expected next (1 to 3), 0 when none is started
	ran  int
	at   time.Time // when the last part came
	l3   air.Layer3
}

// add reads the SACCH of one voice frame, received at now. It returns the
// VCALL when the frame completes one.
func (s *sacchCall) add(now time.Time, sc air.SACCH, ok bool) (air.Layer3, bool) {
	if !ok {
		s.reset()
		return air.Layer3{}, false
	}
	part := air.SR14 - sc.Structure()
	if part == 0 {
		*s = sacchCall{next: 1, ran: sc.RAN(), at: now}
		s.l3.SetSACCHPart(0, sc.Data())
		return air.Layer3{}, false
	}
	if s.next == 0 || part != s.next || sc.RAN() != s.ran || now.Sub(s.at) > nxdnSACCHGap {
		s.reset()
		return air.Layer3{}, false
	}
	s.at = now
	s.l3.SetSACCHPart(part, sc.Data())
	if s.next++; s.next < 4 {
		return air.Layer3{}, false
	}
	l3 := s.l3
	s.reset()
	return l3, l3.Type() == air.MsgVCall
}

func (s *sacchCall) reset() { *s = sacchCall{} }
