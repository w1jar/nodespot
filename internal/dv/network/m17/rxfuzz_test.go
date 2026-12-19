package m17

// A seeded randomized regression test of the M17 receiver (onStream and the
// rx timeout in housekeeping). It makes up traffic offline: calls with frame
// number restarts, counter wrap, loss, duplicates, reordering, stalls, late
// copies of older packets, steady sounds and callers taking over, and hands
// the packets to onStream directly (no sockets, no reflector).
//
// The test knows what the receiver does not: which transmission and which
// packet each arrival is (fzPkt.c and .i), and so whether it is fresh, late
// or a copy. It checks what reaches the sink against rules that say nothing
// of how the receiver decides:
//
//   - stale: audio does not go back. Within a call the packets played go
//     forward (transmission, then index) and no packet plays twice.
//   - recovery: three fresh packets in a row, in order, play by the time the
//     third arrives (after a restart too).
//   - end: a call's fresh last packet ends it there (or a copy of it, if
//     the first did not); nothing else ends a call at a packet, but a
//     stream switch.
//   - ahead: a packet ahead of the count (lost packets before it) plays when
//     it arrives, but soon after a restart (oldWindow packets played), when
//     a jump of more than 2 that does not pass where the old count stopped
//     may be a late copy of it (limitAhead).
//   - guard and timeout: only a packet played keeps a call open. Another
//     stream takes over when, and only when, 200 ms have passed since the
//     last packet played; housekeeping ends a call when, and only when, more
//     than the rx timeout has passed since then.
//
// Where the receiver has only frame numbers and payloads to go on, some
// cases cannot be told apart. These are the documented limits, and they
// are the only exemptions, each named where it is used:
//
//   - limitRun: packets behind the count that count up, 3 of them or 2
//     ending with the last frame, are a restart, though they can be late
//     copies; ahead of it soon after a restart (or a lone last frame there),
//     the count going on after lost packets, or the call's end. Copies of
//     packets played in such a run ahead are dropped, and what counts up
//     from the last of them plays at once (a fresh packet after them), though
//     it can be a late packet of the old count.
//   - limitAhead: a packet ahead of the count plays at once (lost packets),
//     except soon after a restart, when a jump of more than 2 that does not
//     pass where the old count stopped is held.
//   - limitLeads: packets held that way that count up into a packet past
//     where the old count stopped are the new count after lost packets,
//     though they can be late packets of the old count (after limitRun took
//     late ones for a restart).
//   - limitShort: a restart with fewer than 3 packets behind the count looks
//     like 1 or 2 late copies and is dropped.
//   - limitSame: a packet with the frame number and payload of one that came
//     before in the call is a copy for all anyone can tell. With no call open,
//     or on another stream, so is one with the stream ID, frame number,
//     payload and caller of a packet one of the last keepEnded calls played
//     (among its last playedKeep), within endedAge of its last packet played:
//     the receiver must drop it (endedCopy), and must not drop any other.
//   - limitLoneEnd: a lone last frame behind the count can be an old end.
//   - limitFirst: with no call open a packet starts one, whatever it is: a
//     late packet of an older call on its stream (stream IDs get reused)
//     looks like a new call, and its last frame ends it. So does a copy of a
//     packet played that limitSame does not tell (an older call, or too
//     late).
//
// Run more calls with -m17fuzz.calls=N, or one seed with its steps logged
// with -m17fuzz.seed=N. A failing seed is shrunk to a short packet list that
// still fails, printed as a Go literal for TestRxFuzzCases; with
// -m17fuzz.survey every seed runs, and the failing ones are counted by rule.

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/m17"
	"github.com/w1jar/nodespot/internal/dv/network"
)

var (
	fzSeedFlag  = flag.Uint64("m17fuzz.seed", 0, "TestRxFuzz: run only this seed and log its steps")
	fzCallsFlag = flag.Int("m17fuzz.calls", 12000, "TestRxFuzz: how many calls to make up")
	fzSurvey    = flag.Bool("m17fuzz.survey", false, "TestRxFuzz: run every seed and count the failing ones by rule, without shrinking")
)

// fzPkt is one packet as it reaches the receiver, with what the test knows
// of it: the transmission it is from (c), its index there (i) and the count
// epoch (ep: how many times the sender's frame number started again before
// it).
type fzPkt struct {
	at   int    // ms
	s    uint16 // stream ID
	c, i int
	ep   int
	fn   uint16 // frame number, without the last frame bit
	last bool   // the transmission's last packet
	snd  int    // 0: a payload of its own; k > 0: steady sound k (see payload)
	src  int    // the caller: N<src>CALL
}

// payload is a packet's payload. One of its own names the packet. A steady
// sound has the same payload at a frame number in every transmission, count
// and copy: the receiver compares payloads only at the same frame number
// (copyOfPlayed, holdRestart, endedCopy), so to it these packets are as
// alike as a steady tone or silence, and the sink shows which frame number
// played.
func (p *fzPkt) payload() (b [proto.PayloadLen]byte) {
	if p.snd > 0 {
		b[0], b[1], b[2], b[3] = 0x5A, byte(p.snd), byte(p.fn), byte(p.fn>>8)
		for j := 4; j < len(b); j++ {
			b[j] = byte(p.snd)
		}
		return b
	}
	b[0], b[1], b[2], b[3], b[4] = 0xA5, byte(p.c), byte(p.c>>8), byte(p.i), byte(p.i>>8)
	for j := 5; j < len(b); j++ {
		b[j] = byte(p.c*31 + p.i*7 + j)
	}
	return b
}

func (p *fzPkt) bytes() []byte {
	dst, _ := proto.EncodeCallsign("M17-XXX C")
	src, _ := proto.EncodeCallsign(fmt.Sprintf("N%dCALL", p.src))
	ty, _ := proto.VoiceType(0)
	fn := p.fn & proto.FNMask
	if p.last {
		fn |= proto.LastFrame
	}
	s := proto.Stream{StreamID: p.s, FN: fn, LSF: proto.LSF{Dst: dst, Src: src, Type: ty}, Payload: p.payload()}
	b := s.Marshal()
	return b[:]
}

func (p fzPkt) String() string {
	l := ""
	if p.last {
		l = " last"
	}
	snd := ""
	if p.snd > 0 {
		snd = fmt.Sprintf(" sound %d", p.snd)
	}
	return fmt.Sprintf("%5d ms stream %04X N%dCALL call %d #%d ep %d fn %d%s%s", p.at, p.s, p.src, p.c, p.i, p.ep, p.fn, l, snd)
}

// ---- traffic ----

type fzGen struct {
	r  *rand.Rand
	pk []fzPkt
}

func (g *fzGen) chance(p float64) bool { return g.r.Float64() < p }
func (g *fzGen) between(a, b int) int  { return a + g.r.IntN(b-a+1) }

// fzScenario makes up a stretch of traffic from one seed: 1 to 6 calls, back
// to back or overlapping, as they reach the receiver. It returns the packets
// in the order they arrive and the number of calls.
func fzScenario(seed uint64) ([]fzPkt, int) {
	g := &fzGen{r: rand.New(rand.NewPCG(seed, 0x4d3137))}
	// The callers come from a random source of their own, so that a seed
	// makes the same traffic as before they did.
	who := rand.New(rand.NewPCG(seed, 0x737263))
	calls := g.between(1, 6)
	var sid uint16
	at, src := 0, 0
	var prev []fzPkt
	for c := 0; c < calls; c++ {
		if c == 0 || !g.chance(0.12) { // else the stream ID of the call before, again
			sid = uint16(g.between(1, 0xFFFF))
		}
		if c == 0 || who.Float64() >= 0.3 { // else the caller of the call before, again
			src = c % 10
		}
		tx := g.call(c, sid, at)
		for i := range tx {
			tx[i].src = src
		}
		end := g.deliver(tx)
		if len(prev) > 0 && g.chance(0.2) {
			// late copies of the end of the call before, during this one
			k := g.between(1, min(3, len(prev)))
			t := tx[0].at + 5*g.r.IntN(200)
			for _, p := range prev[len(prev)-k:] {
				p.at = t
				g.pk = append(g.pk, p)
				t += 5 * g.between(0, 10)
			}
		}
		prev = tx
		switch x := g.r.IntN(10); {
		case x < 1: // the next caller doubles with this one
			at = tx[0].at + 5*g.r.IntN(max(1, (end-tx[0].at)/5))
		case x < 4:
			at = end + 5*g.between(0, 52)
		case x < 7:
			at = end + 5*g.between(52, 340)
		default:
			at = end + 5*g.between(340, 600)
		}
	}
	slices.SortStableFunc(g.pk, func(a, b fzPkt) int { return a.at - b.at })
	return g.pk, calls
}

// call makes up what one transmission sends, when.
func (g *fzGen) call(c int, sid uint16, at int) []fzPkt {
	var n int
	switch x := g.r.IntN(20); {
	case x < 3:
		n = g.between(1, 8)
	case x < 15:
		n = g.between(8, 48)
	default:
		n = g.between(48, 160)
	}
	var fn uint16
	switch x := g.r.IntN(20); {
	case x < 3:
		fn = uint16(g.r.IntN(0x8000))
	case x < 6: // wraps soon
		fn = uint16(0x8000 - g.between(1, 40))
	}
	restart := map[int]bool{}
	for k := []int{0, 0, 0, 1, 1, 1, 1, 2, 2, 3}[g.r.IntN(10)]; k > 0 && n > 1; k-- {
		if g.chance(0.5) {
			restart[1+g.r.IntN(min(n-1, 40))] = true
		} else {
			restart[1+g.r.IntN(n-1)] = true
		}
	}
	mode := g.r.IntN(10) // 0-4 payloads of their own, 5-6 one steady sound, 7-9 stretches of both
	snd := 0
	if mode == 5 || mode == 6 {
		snd = g.between(1, 3)
	}
	hasLast := g.chance(0.9)
	ep := 0
	tx := make([]fzPkt, n)
	for i := range tx {
		if restart[i] { // urfd starts the count again at 0 when the header repeats
			ep++
			fn = 0
			if g.chance(0.15) {
				fn = uint16(g.r.IntN(64))
			}
		}
		if mode >= 7 && (i == 0 || g.chance(0.15)) {
			snd = 0
			if g.chance(0.5) {
				snd = g.between(1, 3)
			}
		}
		tx[i] = fzPkt{at: at, s: sid, c: c, i: i, ep: ep, fn: fn & proto.FNMask, last: hasLast && i == n-1, snd: snd}
		fn++
		at += 40
	}
	return tx
}

// deliver puts a transmission's packets on their way: loss (alone and in
// bursts), stalls that end in a burst, reordering, duplicates and late
// copies of older packets of the call. It returns when the last one arrives.
func (g *fzGen) deliver(tx []fzPkt) int {
	loss := []float64{0, 0, 0.03, 0.1, 0.25}[g.r.IntN(5)]
	burst, stallTo, end := 0, 0, 0
	add := func(p fzPkt, at int) {
		p.at = at
		g.pk = append(g.pk, p)
		end = max(end, at)
	}
	for j, p := range tx {
		at := p.at
		if g.chance(0.02) {
			stallTo = at + 5*g.between(20, 400)
		}
		if at < stallTo {
			at = stallTo + 5*g.r.IntN(3)
		}
		if burst == 0 && g.chance(0.02) {
			burst = g.between(1, 5)
		}
		if burst > 0 {
			burst--
			continue
		}
		if g.chance(loss) {
			continue
		}
		if j > 0 && g.chance(0.04) { // late copies of older packets, just before this one
			k := g.between(1, min(j, 48))
			run := g.between(1, 4)
			for m := 0; m < run && j-k+m < j; m++ {
				add(tx[j-k+m], at-30+5*m)
			}
		}
		if g.chance(0.03) {
			at += 5 * g.between(8, 64) // arrives after later ones
		}
		add(p, at)
		if g.chance(0.04) {
			add(p, at+5*g.r.IntN(25))
		}
	}
	return end
}

// ---- running the receiver ----

// fzEv is what reached the sink: 'h' a header, 'p' a packet played (its two
// frames), 'e' an end.
type fzEv struct {
	k    byte
	call uint64
	pay  [proto.PayloadLen]byte
}

type fzSink struct {
	ev   []fzEv
	half *network.VoiceFrame
	bad  string
}

func (s *fzSink) Header(h network.CallHeader)  { s.ev = append(s.ev, fzEv{k: 'h', call: h.Call}) }
func (s *fzSink) End(c uint64)                 { s.ev = append(s.ev, fzEv{k: 'e', call: c}) }
func (s *fzSink) Login(ctl.LoginState, string) {}

func (s *fzSink) Voice(f network.VoiceFrame) {
	if s.half == nil {
		s.half = &f
		return
	}
	h := s.half
	s.half = nil
	if h.Call != f.Call || len(h.Data) != proto.CodecFrame || len(f.Data) != proto.CodecFrame {
		s.bad = "voice frames not in pairs of one packet"
	}
	e := fzEv{k: 'p', call: f.Call}
	copy(e.pay[:proto.CodecFrame], h.Data)
	copy(e.pay[proto.CodecFrame:], f.Data)
	s.ev = append(s.ev, e)
}

// fzStep is one call into the receiver: a packet (d its index) or a
// housekeeping tick (d -1), and what reached the sink.
type fzStep struct {
	at int
	d  int
	ev []fzEv
}

const fzTick = 100 // ms between housekeeping ticks

// fzRun hands the packets to a receiver at their times. Housekeeping ticks
// every fzTick ms, and also right at and 1 ms past the rx timeout after the
// last packet played, so the timeout is checked to the millisecond. A tick
// due at the same time as a packet goes first.
func fzRun(pk []fzPkt) ([]fzStep, string) {
	s := &fzSink{}
	n := &Net{sink: s, rxTO: DefaultRxTimeout}
	t0 := time.Unix(1000, 0)
	rxTO := int(DefaultRxTimeout / time.Millisecond)
	if len(pk) == 0 {
		return nil, ""
	}
	base := pk[0].at
	stop := pk[len(pk)-1].at + rxTO + 3*fzTick
	nextTick := base
	var armed []int
	open, lastV := false, 0
	var steps []fzStep
	for j := 0; ; {
		t, tick := nextTick, true
		for _, b := range armed {
			t = min(t, b)
		}
		if j < len(pk) && pk[j].at < t {
			t, tick = pk[j].at, false
		}
		if tick && t > stop {
			break
		}
		s.ev = nil
		now := t0.Add(time.Duration(t) * time.Millisecond)
		st := fzStep{at: t, d: -1}
		if tick {
			n.housekeeping(context.Background(), now)
			if t == nextTick {
				nextTick += fzTick
			}
			armed = slices.DeleteFunc(armed, func(b int) bool { return b == t })
		} else {
			st.d = j
			b := pk[j].bytes()
			n.mu.Lock()
			n.onStream(b, now)
			n.unlock()
			j++
		}
		st.ev = s.ev
		steps = append(steps, st)
		heard := false
		for _, e := range s.ev {
			switch e.k {
			case 'h', 'p':
				open, heard = true, true
			case 'e':
				open = false
			}
		}
		if heard {
			lastV = t
		}
		if !open {
			armed = nil
		} else if heard {
			armed = []int{lastV + rxTO, lastV + rxTO + 1}
		}
	}
	return steps, s.bad
}

// ---- checking ----

type fzViol struct {
	cat  string // stale, recovery, ahead, end, guard, timeout, start, sink
	step int
	msg  string
}

func (v fzViol) String() string { return fmt.Sprintf("%s at step %d: %s", v.cat, v.step, v.msg) }

const (
	fzFresh = iota
	fzLate  // first arrival, after a later packet of its transmission
	fzCopy  // arrived before
)

// fzCall is what the test saw of one call at the sink.
type fzCall struct {
	id   uint64
	s    uint16
	dels []int // packets that arrived on its stream while it was open
	pend []int // of those, the ones not played (yet)

	cnt     uint16 // frame number of the last packet played: the count
	cpy     uint16 // cnt, or a copy dropped after it where a run played on
	mcpy    uint16 // the end of a run of copies the receiver may have dropped
	haveM   bool
	haveCnt bool
	no      int    // how many calls came before it
	back    int    // len(dels) when the count last went back, -1 never
	oldCnt  uint16 // the count before it went back
	sinceUp int    // packets played since it went back (the receiver's oldLeft runs down by them)
	maxCI   [2]int // newest (transmission, index) played with a payload of its own
	anyCI   bool
	mark    int // len(dels) at the last play: what arrived before cannot play now
	nPlay   int
	playAt  map[fzKey]int // the last play (nPlay then) of a frame number and payload
	// As playAt, with the caller too, and when the last packet played: what
	// endedCopy goes by once the call ended.
	fromAt   map[fzFromKey]int
	lastPlay int // ms
}

// fzKey is a packet's stream, frame number and payload: all the receiver
// has to tell a copy by.
type fzKey struct {
	s, fn uint16
	pay   [proto.PayloadLen]byte
}

// fzFromKey is fzKey and the caller: what tells a late copy of a packet a
// call that ended played (endedCopy).
type fzFromKey struct {
	fzKey
	src int
}

// fzCheck checks what the receiver did with the packets against the rules
// (see the top of the file) and returns what broke them.
func fzCheck(pk []fzPkt, steps []fzStep) []fzViol {
	rxTO := int(DefaultRxTimeout / time.Millisecond)
	guard := int(streamSwitchIdle / time.Millisecond)

	// What the test knows of each packet: fresh, late or a copy; stale if
	// not fresh or a later transmission on its stream came before it.
	kind := make([]int, len(pk))
	stale := make([]bool, len(pk))
	older := make([]bool, len(pk)) // a later transmission on its stream came before it
	{
		seen := map[[2]int]bool{}
		maxI := map[int]int{}
		newest := map[uint16]int{}
		for d, p := range pk {
			k := [2]int{p.c, p.i}
			mi, ok := maxI[p.c]
			switch {
			case seen[k]:
				kind[d] = fzCopy
			case ok && p.i < mi:
				kind[d] = fzLate
			}
			seen[k] = true
			if !ok || p.i > mi {
				maxI[p.c] = p.i
			}
			if c, ok := newest[p.s]; ok && c > p.c {
				stale[d], older[d] = true, true
			} else {
				newest[p.s] = p.c
			}
			if kind[d] != fzFresh {
				stale[d] = true
			}
		}
	}

	// Per packet, as it arrived.
	call := make([]*fzCall, len(pk)) // the call it arrived into, nil if dropped by the guard
	pos := make([]int, len(pk))      // its index in call.dels
	behind := make([]bool, len(pk))  // its frame number was not newer than the count
	cntAt := make([]uint16, len(pk))
	cpyAt := make([]uint16, len(pk))
	mcpyAt := make([]uint16, len(pk))
	haveMAt := make([]bool, len(pk))
	// afterCopy: d counts up from a copy a run dropped.
	afterCopy := func(d int) bool { return countsUp(pk[d].fn, cpyAt[d]) }
	haveCnt := make([]bool, len(pk))
	since := make([]int, len(pk)) // packets in the call since the count went back, -1 if it did not
	oldCnt := make([]uint16, len(pk))
	oldLeft := make([]int, len(pk)) // the receiver's oldLeft: packets to play before oldWindow runs out
	stepOf := make([]int, len(pk))
	first := make([]bool, len(pk)) // it started its call
	// knownCopy: it had the frame number and payload of one of the last
	// playedKeep packets its call played: the receiver can tell it is a copy
	// (copyOfPlayed).
	knownCopy := make([]bool, len(pk))
	played := make([]int, len(pk)) // step it played at, -1 if not
	for d := range played {
		played[d] = -1
	}

	var v []fzViol
	bad := func(cat string, st int, f string, a ...any) {
		v = append(v, fzViol{cat, st, fmt.Sprintf(f, a...)})
	}
	type cand struct {
		cat, msg string
		st, d    int
	}
	var later []cand           // judged once everything is known (exemptions)
	everCI := map[[2]int]int{} // (transmission, index) played: 1 + the call it played in
	nCalls := 0

	var cur *fzCall
	lastV := 0
	ids := map[uint64]bool{}
	// What played on each stream, by frame number and payload, in any call.
	playedKey := map[fzKey]bool{}
	keyOf := func(d int) fzKey { return fzKey{pk[d].s, pk[d].fn, pk[d].payload()} }
	fromKey := func(d int) fzFromKey { return fzFromKey{keyOf(d), pk[d].src} }
	// The receiver's last keepEnded calls that ended, newest first, and
	// whether d, at ms, is a late copy of a packet one of them played: the
	// same stream, frame number, payload and caller, among its last
	// playedKeep packets played, within endedAge of its last one (limitSame).
	var endedCalls []*fzCall
	age := int(endedAge / time.Millisecond)
	endedCopy := func(d, at int) bool {
		for _, e := range endedCalls {
			if n, ok := e.fromAt[fromKey(d)]; ok && e.nPlay-n <= playedKeep && at-e.lastPlay <= age {
				return true
			}
		}
		return false
	}
	endCall := func() {
		endedCalls = append([]*fzCall{cur}, endedCalls[:min(len(endedCalls), keepEnded-1)]...)
		cur = nil
	}
	for si, st := range steps {
		ev := st.ev
		if st.d < 0 {
			due := cur != nil && st.at-lastV > rxTO
			switch {
			case due && (len(ev) != 1 || ev[0].k != 'e' || ev[0].call != cur.id):
				bad("timeout", si, "%d ms after the last packet played (rx timeout %d ms): want the call ended, got %s", st.at-lastV, rxTO, fzEvs(ev))
			case !due && len(ev) > 0:
				if cur != nil {
					bad("timeout", si, "%d ms after the last packet played (rx timeout %d ms): want nothing, got %s", st.at-lastV, rxTO, fzEvs(ev))
				} else {
					bad("timeout", si, "no call open: want nothing, got %s", fzEvs(ev))
				}
			}
			for _, e := range ev {
				if e.k == 'e' && cur != nil && e.call == cur.id {
					endCall()
				}
			}
			continue
		}

		d, p := st.d, pk[st.d]
		stepOf[d] = si
		i := 0
		// A stream switch or a new call first.
		if (cur == nil || p.s != cur.s) && endedCopy(d, st.at) { // limitSame
			if len(ev) > 0 {
				bad("stale", si, "a late copy of a packet a call that ended played: want it dropped, got %s", fzEvs(ev))
			}
			continue
		}
		if cur != nil && p.s != cur.s {
			if st.at-lastV < guard {
				if len(ev) > 0 {
					bad("guard", si, "another stream %d ms after the last packet played: want it dropped, got %s", st.at-lastV, fzEvs(ev))
				}
				continue
			}
			if len(ev) == 0 || ev[0].k != 'e' || ev[0].call != cur.id {
				bad("guard", si, "another stream %d ms after the last packet played: want the call ended and a new one, got %s", st.at-lastV, fzEvs(ev))
				continue
			}
			i = 1
			endCall()
		}
		newCall := false
		if cur == nil {
			if len(ev) <= i || ev[i].k != 'h' || ids[ev[i].call] {
				bad("start", si, "no call open: want a new call, got %s", fzEvs(ev))
				continue
			}
			cur = &fzCall{id: ev[i].call, s: p.s, back: -1, no: nCalls, playAt: map[fzKey]int{}, fromAt: map[fzFromKey]int{}}
			nCalls++
			ids[cur.id] = true
			lastV = st.at
			i++
			newCall = true
		}
		c := cur
		call[d], pos[d] = c, len(c.dels)
		c.dels = append(c.dels, d)
		c.pend = append(c.pend, d)
		cntAt[d], cpyAt[d], haveCnt[d] = c.cnt, c.cpy, c.haveCnt
		mcpyAt[d], haveMAt[d] = c.mcpy, c.haveM
		if at, ok := c.playAt[keyOf(d)]; ok && c.nPlay-at <= playedKeep {
			knownCopy[d] = true
		}
		behind[d] = c.haveCnt && !newerFN(p.fn, c.cnt)
		since[d], oldCnt[d] = -1, c.oldCnt
		if c.back >= 0 {
			oldLeft[d] = max(0, oldWindow-c.sinceUp)
		}
		if c.back >= 0 {
			since[d] = pos[d] - c.back
		}

		// Then packets played and maybe the end.
		var pays [][proto.PayloadLen]byte
		ended := false
		for ; i < len(ev); i++ {
			e := ev[i]
			switch {
			case ended || e.call != c.id || e.k == 'h':
				bad("sink", si, "unexpected events %s", fzEvs(ev))
				i = len(ev)
			case e.k == 'p':
				pays = append(pays, e.pay)
			default:
				ended = true
			}
		}
		plays := fzAttribute(pk, c, d, pays, pos, func(f string, a ...any) { bad("sink", si, f, a...) })
		since := c.mark // what arrived since the last play
		if len(plays) > 0 {
			c.mark = len(c.dels)
		}
		for k, a := range plays {
			played[a.credit] = si
			playedKey[keyOf(a.credit)], playedKey[keyOf(a.subject)] = true, true
			c.playAt[keyOf(a.subject)] = c.nPlay
			c.fromAt[fromKey(a.credit)], c.fromAt[fromKey(a.subject)] = c.nPlay, c.nPlay
			c.nPlay++
			c.lastPlay = st.at
			if e := heldWith(pk, c.dels[since:], a.subject, knownCopy); e >= 0 {
				bad("stale", si, "%s played, a copy of a packet played, while %s was held with it at its frame number", pk[a.subject], pk[e])
			}
			lastV = st.at
			q := pk[a.subject]
			// The count went back (a restart) when the first packet a step
			// played is not newer than it: otherwise a step plays newer
			// packets first, and one after them at the same frame number
			// does not take it back.
			if k == 0 && c.haveCnt && !newerFN(q.fn, c.cnt) {
				c.back, c.oldCnt, c.sinceUp = len(c.dels), c.cnt, 0
			}
			c.sinceUp++
			c.cnt, c.cpy, c.haveCnt, c.haveM = q.fn, q.fn, true, false
			if q.snd == 0 {
				ci := [2]int{q.c, q.i}
				switch prev := everCI[ci] - 1; {
				case prev >= 0 && newCall:
					// limitFirst: not a copy the receiver can tell
					// (endedCopy above).
				case prev >= 0:
					later = append(later, cand{"stale", fmt.Sprintf("call %d #%d played again (%s)", q.c, q.i, q), si, a.subject})
				case c.anyCI && (ci[0] < c.maxCI[0] || ci[0] == c.maxCI[0] && ci[1] < c.maxCI[1]):
					later = append(later, cand{"stale", fmt.Sprintf("call %d #%d played after call %d #%d (%s)", q.c, q.i, c.maxCI[0], c.maxCI[1], q), si, a.subject})
				}
				everCI[ci] = c.no + 1
				if !c.anyCI || ci[0] > c.maxCI[0] || ci[0] == c.maxCI[0] && ci[1] > c.maxCI[1] {
					c.maxCI, c.anyCI = ci, true
				}
			}
		}
		// limitRun: a run the receiver plays on after lost packets drops
		// copies in it (limitSame), and what counts up from the last one
		// plays at once.
		if len(plays) > 0 && played[d] != si && c.haveCnt && countsUp(p.fn, c.cnt) {
			c.cpy = p.fn
		}
		// A run held ahead that is all copies plays nothing at all: d ends
		// one if it is a copy of a packet played and the packets since the
		// last play count up into it ahead of the count, 3 frame numbers
		// or more. What counts up from it may play at once.
		if len(plays) == 0 && c.haveCnt && playedKey[keyOf(d)] {
			fns := map[uint16]bool{}
			for j := pos[d]; j >= c.mark; j-- {
				e := c.dels[j]
				if behind[e] || (pk[e].fn-c.cnt)&proto.FNMask <= restartGap ||
					j < pos[d] && (pk[c.dels[j+1]].fn-pk[e].fn)&proto.FNMask > restartGap {
					break
				}
				fns[pk[e].fn] = true
			}
			if len(fns) >= restartRun {
				c.mcpy, c.haveM = p.fn, true
			}
		}
		first[d] = newCall
		// ahead: the receiver cannot take a packet ahead of the count for a
		// late copy of the old count unless it is soon after a restart, a
		// jump of more than 2 and not past where the old count stopped.
		if !newCall && haveCnt[d] && !behind[d] && !slices.Contains(pays, p.payload()) &&
			(oldLeft[d] == 0 || (p.fn-cntAt[d])&proto.FNMask <= restartGap || newerFN(p.fn, oldCnt[d])) {
			bad("ahead", si, "a packet ahead of the count did not play at once (%s, the count at %d)", p, cntAt[d])
		}
		if newCall && played[d] != si {
			bad("start", si, "the first packet of a call did not play (%s)", p)
		}
		if ended {
			endCall()
			if !p.last || older[d] { // a copy of the last packet ends the call if the first did not
				later = append(later, cand{"end", fmt.Sprintf("the call ended at a packet that is not its last one (%s)", p), si, d})
			}
		} else if p.last && !stale[d] {
			later = append(later, cand{"noend", fmt.Sprintf("a fresh last packet did not end the call (%s)", p), si, d})
		}
	}

	// A packet ahead of the count that the receiver may hold as a late copy
	// of the count before a restart (a jump of more than 2, soon after the
	// restart, not past where the old count stopped), and one it may play at
	// once. The window is taken loosely (oldWindow, give or take 2 packets):
	// packets the receiver drops count in it too.
	ahead := func(d int) uint16 { return (pk[d].fn - cntAt[d]) & proto.FNMask }
	mayHoldAhead := func(d int) bool {
		return call[d] != nil && haveCnt[d] && !behind[d] && ahead(d) > 2 &&
			since[d] >= 0 && since[d] < oldWindow+2 && !newerFN(pk[d].fn, oldCnt[d]) && !afterCopy(d)
	}
	mayPlayAhead := func(d int) bool {
		return call[d] != nil && haveCnt[d] && !behind[d] &&
			(ahead(d) <= 2 || since[d] < 0 || since[d] >= oldWindow-2 || newerFN(pk[d].fn, oldCnt[d]) || afterCopy(d) ||
				haveMAt[d] && countsUp(pk[d].fn, mcpyAt[d]))
	}
	held := func(d int) bool { return behind[d] || mayHoldAhead(d) }
	// limitRun: d is in a run of packets the receiver may hold, counting up
	// (steps of 0 to 2), with 3 frame numbers or 2 ending with the last
	// frame (1 ahead of the count): back, a restart; forward, a gap of lost
	// packets.
	limitRun := func(d int) bool {
		c := call[d]
		if c == nil || !held(d) {
			return false
		}
		lo, hi := pos[d], pos[d]
		for lo > 0 && held(c.dels[lo-1]) && (pk[c.dels[lo]].fn-pk[c.dels[lo-1]].fn)&proto.FNMask <= 2 {
			lo--
		}
		for hi+1 < len(c.dels) && held(c.dels[hi+1]) && (pk[c.dels[hi+1]].fn-pk[c.dels[hi]].fn)&proto.FNMask <= 2 {
			hi++
		}
		fns, last := map[uint16]bool{}, false
		for _, e := range c.dels[lo : hi+1] {
			fns[pk[e].fn] = true
			last = last || pk[e].last
		}
		return len(fns) >= 3 || last && (len(fns) >= 2 || !behind[c.dels[hi]])
	}
	// limitAhead: d is ahead of the count and the receiver may play it at
	// once (lost packets).
	limitAhead := mayPlayAhead
	// limitLeads: d is held ahead of the count and it and the packets held
	// after it count up (steps of 0 to 2) into one past where the old count
	// stopped.
	limitLeads := func(d int) bool {
		c := call[d]
		if c == nil || !mayHoldAhead(d) {
			return false
		}
		for j := pos[d]; j+1 < len(c.dels); j++ {
			e, f := c.dels[j], c.dels[j+1]
			s := (pk[f].fn - pk[e].fn) & proto.FNMask
			if s > restartGap {
				return false
			}
			if !mayHoldAhead(f) {
				return s > 0 && newerFN(pk[f].fn, oldCnt[d])
			}
		}
		return false
	}
	// limitSame: a packet before d in its call had d's frame number and payload.
	limitSame := func(d int) bool {
		c := call[d]
		for _, e := range c.dels[:pos[d]] {
			if pk[e].fn == pk[d].fn && pk[e].payload() == pk[d].payload() {
				return true
			}
		}
		return false
	}

	// limitLoneEnd: a last packet behind the count, not 1 or 2 after a
	// packet held behind it.
	limitLoneEnd := func(d int) bool {
		if !behind[d] {
			return false
		}
		if j := pos[d]; j > 0 {
			e := call[d].dels[j-1]
			s := (pk[d].fn - pk[e].fn) & proto.FNMask
			return !behind[e] || s < 1 || s > 2
		}
		return true
	}

	for _, k := range later {
		switch k.cat {
		case "stale", "end":
			if limitRun(k.d) || limitAhead(k.d) || limitLeads(k.d) || k.cat == "end" && first[k.d] { // limitFirst
				continue
			}
		case "noend":
			if limitLoneEnd(k.d) {
				continue
			}
		}
		bad(strings.TrimPrefix(k.cat, "no"), k.st, "%s", k.msg)
	}

	// recovery: three fresh packets in a row on a call's stream, in order,
	// play by the time the third arrives.
	seenCall := map[*fzCall]bool{}
	for d := range pk {
		c := call[d]
		if c == nil || seenCall[c] {
			continue
		}
		seenCall[c] = true
		for j := 0; j+2 < len(c.dels); j++ {
			t := c.dels[j : j+3]
			ok := true
			for m, e := range t {
				q := pk[e]
				if stale[e] || q.c != pk[t[0]].c || q.ep != pk[t[0]].ep || q.i != pk[t[0]].i+m {
					ok = false
				}
			}
			if !ok {
				continue
			}
			end := stepOf[t[2]]
			for m, e := range t {
				if played[e] >= 0 && played[e] <= end {
					continue
				}
				// limitShort: behind the count while a later one of the
				// three is not: the restart was too short to tell.
				short := false
				for _, f := range t[m+1:] {
					short = short || behind[e] && !behind[f]
				}
				if short || limitSame(e) {
					continue
				}
				bad("recovery", end, "fresh packet not played by the third in a row (%s)", pk[e])
			}
		}
	}
	slices.SortStableFunc(v, func(a, b fzViol) int { return a.step - b.step })
	return v
}

type fzPlay struct{ credit, subject int }

// countsUp reports whether fn is 1 to restartGap after from.
func countsUp(fn, from uint16) bool {
	a := (fn - from) & proto.FNMask
	return a > 0 && a <= restartGap
}

// heldWith gives a packet arrived since the last play (since) at the frame
// number of d, a copy the receiver can tell (knownCopy), with a payload of
// its own that is not such a copy, if any, -1 if none. The receiver holds
// both (nothing between them broke the count up) and has the fresh one to
// play: it should not play the copy.
func heldWith(pk []fzPkt, since []int, d int, knownCopy []bool) int {
	if !knownCopy[d] {
		return -1
	}
	at := slices.Index(since, d)
	if at < 0 {
		return -1
	}
	for j, e := range since {
		if e == d || pk[e].fn != pk[d].fn || knownCopy[e] || pk[e].payload() == pk[d].payload() {
			continue
		}
		lo, hi := min(j, at), max(j, at)
		ok := true
		for m := lo; m < hi; m++ {
			ok = ok && (pk[since[m+1]].fn-pk[since[m]].fn)&proto.FNMask <= restartGap
		}
		if ok {
			return e
		}
	}
	return -1
}

// fzAttribute tells which packets the payloads played at a step were. A
// payload of its own names its packet; when that packet arrived more than
// once, the first arrival not played yet gets the credit (it is the same
// audio) and the latest is taken as the one the receiver played.
//
// A steady sound names its frame number, but the packets with that sound
// at that frame number are all alike. The receiver holds nothing past a
// play (whatever plays clears what it held), so only those that arrived
// since the last play (c.mark) can have played. The first of them gets the
// credit, as above (the others are copies for all anyone can tell,
// limitSame).
func fzAttribute(pk []fzPkt, c *fzCall, d int, pays [][proto.PayloadLen]byte, pos []int, bad func(string, ...any)) []fzPlay {
	out := make([]fzPlay, 0, len(pays))
	for j, pay := range pays {
		var is func(e int) bool
		switch pay[0] {
		case 0xA5:
			pc, pi := int(pay[1])|int(pay[2])<<8, int(pay[3])|int(pay[4])<<8
			is = func(e int) bool { return pk[e].snd == 0 && pk[e].c == pc && pk[e].i == pi }
		case 0x5A:
			k, fn := int(pay[1]), uint16(pay[2])|uint16(pay[3])<<8
			is = func(e int) bool { return pk[e].snd == k && pk[e].fn == fn && pos[e] >= c.mark }
		default:
			bad("played a payload that was never sent")
			continue
		}
		first, latest := -1, -1
		for _, e := range c.pend {
			if is(e) {
				if first < 0 {
					first = e
				}
				latest = e
			}
		}
		if first < 0 {
			bad("played %s, not waiting to play in this call", fzPay(pay))
			continue
		}
		if j == len(pays)-1 && is(d) {
			latest = d
		}
		c.pend = slices.DeleteFunc(c.pend, func(x int) bool { return x == first })
		out = append(out, fzPlay{first, latest})
	}
	return out
}

// fzPay names a payload played.
func fzPay(pay [proto.PayloadLen]byte) string {
	switch pay[0] {
	case 0xA5:
		return fmt.Sprintf("call %d #%d", int(pay[1])|int(pay[2])<<8, int(pay[3])|int(pay[4])<<8)
	case 0x5A:
		return fmt.Sprintf("sound%d@%d", pay[1], uint16(pay[2])|uint16(pay[3])<<8)
	}
	return "?"
}

func fzEvs(ev []fzEv) string {
	if len(ev) == 0 {
		return "nothing"
	}
	var b []string
	for _, e := range ev {
		switch {
		case e.k != 'p':
			b = append(b, fmt.Sprintf("%c%d", e.k, e.call))
		case e.pay[0] == 0x5A:
			b = append(b, fzPay(e.pay))
		default:
			b = append(b, fmt.Sprintf("c%d#%d", int(e.pay[1])|int(e.pay[2])<<8, int(e.pay[3])|int(e.pay[4])<<8))
		}
	}
	return strings.Join(b, " ")
}

// ---- seeds, shrinking ----

func fzVerdict(pk []fzPkt) []fzViol {
	steps, sinkBad := fzRun(pk)
	v := fzCheck(pk, steps)
	if sinkBad != "" {
		v = append(v, fzViol{"sink", 0, sinkBad})
	}
	return v
}

// fzShrink drops packets from a failing list for as long as it still fails
// the same rule (delta debugging), and starts the times at 0.
func fzShrink(pk []fzPkt, cat string) []fzPkt {
	fails := func(q []fzPkt) bool {
		for _, v := range fzVerdict(q) {
			if v.cat == cat {
				return true
			}
		}
		return false
	}
	for n := 2; len(pk) >= 2; {
		size := (len(pk) + n - 1) / n
		cut := false
		for lo := 0; lo < len(pk); lo += size {
			q := append(slices.Clone(pk[:lo]), pk[min(lo+size, len(pk)):]...)
			if len(q) > 0 && fails(q) {
				pk, n, cut = q, max(n-1, 2), true
				break
			}
		}
		if !cut {
			if n >= len(pk) {
				break
			}
			n = min(2*n, len(pk))
		}
	}
	pk = slices.Clone(pk)
	for i := len(pk) - 1; i >= 0; i-- {
		pk[i].at -= pk[0].at
	}
	return pk
}

func fzLiteral(pk []fzPkt) string {
	var b strings.Builder
	b.WriteString("[]fzPkt{ // at ms, stream, call, index, epoch, fn, last, sound, caller\n")
	for _, p := range pk {
		fmt.Fprintf(&b, "\t{%d, 0x%04X, %d, %d, %d, %d, %t, %d, %d},\n", p.at, p.s, p.c, p.i, p.ep, p.fn, p.last, p.snd, p.src)
	}
	b.WriteString("}")
	return b.String()
}

func fzTrace(pk []fzPkt, steps []fzStep) string {
	var b strings.Builder
	for si, st := range steps {
		if st.d < 0 {
			if len(st.ev) > 0 {
				fmt.Fprintf(&b, "step %3d %5d ms tick -> %s\n", si, st.at, fzEvs(st.ev))
			}
			continue
		}
		fmt.Fprintf(&b, "step %3d %s -> %s\n", si, pk[st.d], fzEvs(st.ev))
	}
	return b.String()
}

func TestRxFuzz(t *testing.T) {
	if *fzSeedFlag != 0 {
		pk, _ := fzScenario(*fzSeedFlag)
		steps, _ := fzRun(pk)
		t.Logf("seed %d:\n%s", *fzSeedFlag, fzTrace(pk, steps))
		for _, v := range fzVerdict(pk) {
			t.Error(v)
		}
		return
	}
	calls, pkts, fails := 0, 0, 0
	byRule, firstSeed := map[string]int{}, map[string]uint64{}
	seed := uint64(1)
	for ; calls < *fzCallsFlag; seed++ {
		pk, n := fzScenario(seed)
		calls += n
		pkts += len(pk)
		v := fzVerdict(pk)
		if len(v) == 0 {
			continue
		}
		if *fzSurvey {
			seen := map[string]bool{}
			for _, x := range v {
				if !seen[x.cat] {
					seen[x.cat] = true
					if byRule[x.cat]++; byRule[x.cat] == 1 {
						firstSeed[x.cat] = seed
					}
				}
			}
			fails++
			continue
		}
		small := fzShrink(pk, v[0].cat)
		steps, _ := fzRun(small)
		var sv []string
		for _, x := range fzVerdict(small) {
			sv = append(sv, x.String())
		}
		t.Errorf("seed %d: %s\nshrunk to %d packets:\n%s\n%s\n%s\nreplay: go test ./internal/dv/network/m17 -run 'TestRxFuzz$' -m17fuzz.seed=%d",
			seed, v[0], len(small), strings.Join(sv, "\n"), fzTrace(small, steps), fzLiteral(small), seed)
		if fails++; fails == 5 {
			t.Fatalf("stopped after %d failing seeds", fails)
		}
	}
	t.Logf("%d seeds, %d calls, %d packets", seed-1, calls, pkts)
	if fails > 0 {
		var rules []string
		for r, k := range byRule {
			rules = append(rules, fmt.Sprintf("%s: %d (first seed %d)", r, k, firstSeed[r]))
		}
		slices.Sort(rules)
		t.Errorf("%d seeds failed; seeds by rule broken:\n%s", fails, strings.Join(rules, "\n"))
	}
}

// TestRxFuzzCases replays packet lists TestRxFuzz found, shrunk from the
// seed named. Each one fails on the commit named (the receiver as it was
// there; 17567878 is the last before the fuzz test) and passes on the one
// after it.
func TestRxFuzzCases(t *testing.T) {
	for _, c := range []struct {
		name string
		pk   []fzPkt
	}{
		// 0cf000fe: a packet with the stream ID, frame number and payload of
		// one a call that ended played was dropped as a late copy of it, from
		// another caller (seed 274), or from the same caller long after the
		// call (seed 1090).
		{"another caller, the same stream and sound", []fzPkt{
			{0, 0xEC21, 0, 1, 1, 0, false, 3, 0},
			{3120, 0xEC21, 1, 0, 0, 0, false, 3, 1},
		}},
		{"the same caller and sound, long after", []fzPkt{
			{0, 0x8787, 0, 1, 0, 1, false, 3, 0},
			{7255, 0xCD30, 2, 5, 0, 5, false, 1, 2},
			{8040, 0x8787, 1, 13, 0, 1, false, 3, 0},
		}},
		// The check above must go by each packet's caller, not the call's:
		// a call plays another caller's packets on its stream when two
		// callers double with one stream ID (seed 1023).
		{"copy of another caller's packet the call played", []fzPkt{
			{0, 0x6D91, 0, 12, 0, 12, false, 0, 0},
			{640, 0x6D91, 1, 16, 2, 3, false, 0, 1},
			{680, 0x6D91, 1, 17, 2, 4, true, 0, 1},
			{730, 0x6D91, 1, 17, 2, 4, true, 0, 1},
		}},
		// 17567878: a copy of a packet played, arriving after its call ended
		// (by its last frame, or by the timeout), started a new call and played
		// again (seeds 32, 15).
		{"copy after the call's end", []fzPkt{
			{0, 0x3016, 0, 3, 1, 0, false, 0, 0},
			{40, 0x3016, 0, 4, 1, 1, true, 0, 0},
			{1125, 0x3016, 0, 3, 1, 0, false, 0, 0},
		}},
		{"copy after the call timed out", []fzPkt{
			{0, 0x3E49, 2, 17, 2, 7, false, 0, 2},
			{3205, 0x3E49, 2, 17, 2, 7, false, 0, 2},
		}},
		// 17567878: the frame number started again twice at 0; the second
		// 0 was dropped as a copy of the first (seeds 240, 151).
		{"two restarts at the same frame number", []fzPkt{
			{0, 0x72A7, 0, 2, 0, 2, false, 0, 0},
			{40, 0x72A7, 0, 3, 1, 0, false, 0, 0},
			{80, 0x72A7, 0, 4, 2, 0, false, 0, 0},
			{120, 0x72A7, 0, 5, 2, 1, false, 0, 0},
			{160, 0x72A7, 0, 6, 2, 2, false, 0, 0},
		}},
		{"two restarts at the same frame number, then the end", []fzPkt{
			{0, 0x0351, 4, 3, 0, 3, false, 0, 4},
			{40, 0x0351, 4, 4, 1, 0, false, 0, 4},
			{80, 0x0351, 4, 5, 2, 0, false, 0, 4},
			{120, 0x0351, 4, 6, 2, 1, false, 0, 4},
			{160, 0x0351, 4, 7, 2, 2, true, 0, 4},
		}},
		// e2ec0536 and 17567878: late copies of the old count, after a
		// restart, moved the count up to them, so the fresh last frame was
		// held as a lone end and the call ran on to the timeout (seed 1692).
		{"late copies after a restart do not move the count", []fzPkt{
			{0, 0x5E96, 3, 107, 1, 70, false, 3, 3},
			{40, 0x5E96, 3, 108, 1, 71, false, 3, 3},
			{80, 0x5E96, 3, 109, 1, 72, false, 3, 3},
			{760, 0x5E96, 3, 126, 2, 15, false, 3, 3},
			{800, 0x5E96, 3, 127, 2, 16, false, 3, 3},
			{840, 0x5E96, 3, 128, 2, 17, false, 3, 3},
			{850, 0x5E96, 3, 107, 1, 70, false, 3, 3},
			{855, 0x5E96, 3, 108, 1, 71, false, 3, 3},
			{860, 0x5E96, 3, 109, 1, 72, false, 3, 3},
			{980, 0x5E96, 3, 129, 2, 18, true, 3, 3},
		}},
		// e2ec0536: late copies dropped kept the call open past the rx
		// timeout (seed 461).
		{"copies dropped keep no call open", []fzPkt{
			{0, 0x136F, 0, 17, 0, 17, false, 0, 0},
			{40, 0x136F, 0, 18, 0, 18, false, 0, 0},
			{80, 0x136F, 0, 19, 0, 19, false, 0, 0},
			{840, 0x136F, 0, 38, 1, 2, false, 0, 0},
			{880, 0x136F, 0, 39, 1, 3, false, 0, 0},
			{920, 0x136F, 0, 40, 1, 4, false, 0, 0},
			{2115, 0x136F, 0, 17, 0, 17, false, 0, 0},
			{2120, 0x136F, 0, 18, 0, 18, false, 0, 0},
			{2125, 0x136F, 0, 19, 0, 19, false, 0, 0},
		}},
		// a5d110bd: a steady sound after a restart and lost packets was taken
		// for copies of the old count and went silent (seed 130).
		{"steady sound after a restart and lost packets", []fzPkt{
			{0, 0x689B, 2, 24, 0, 24, false, 3, 2},
			{40, 0x689B, 2, 25, 0, 25, false, 3, 2},
			{520, 0x689B, 2, 37, 0, 37, false, 1, 2},
			{1080, 0x689B, 2, 51, 1, 13, false, 3, 2},
			{1120, 0x689B, 2, 52, 1, 14, false, 3, 2},
			{1160, 0x689B, 2, 53, 1, 15, false, 3, 2},
			{2605, 0x689B, 2, 61, 1, 23, false, 3, 2},
			{2610, 0x689B, 2, 62, 1, 24, false, 3, 2},
			{2615, 0x689B, 2, 63, 1, 25, false, 3, 2},
			{2620, 0x689B, 2, 64, 1, 26, false, 0, 2},
		}},
		// 7900e49f: after the count wrapped, a last frame at the frame number
		// of a late packet held was dropped as a copy of it, and the call ran
		// on to the timeout (seed 1903).
		{"last frame at the frame number of a packet held", []fzPkt{
			{0, 0x19FF, 1, 29, 2, 48, false, 2, 1},
			{10, 0x19FF, 1, 5, 0, 32763, false, 0, 1},
			{15, 0x19FF, 1, 6, 0, 32764, false, 0, 1},
			{20, 0x19FF, 1, 7, 0, 32765, false, 0, 1},
			{25, 0x19FF, 1, 8, 1, 0, false, 0, 1},
			{40, 0x19FF, 1, 30, 3, 0, true, 2, 1},
		}},
		// 17567878 and before: a late packet held at a frame number kept the
		// fresh one there from playing (seed 140).
		{"late packet at the restart's frame number", []fzPkt{
			{0, 0xFC63, 0, 31, 1, 4, false, 0, 0},
			{0, 0xFC63, 0, 28, 1, 1, false, 0, 0},
			{30, 0xFC63, 0, 33, 2, 1, false, 0, 0},
			{70, 0xFC63, 0, 34, 2, 2, false, 0, 0},
			{110, 0xFC63, 0, 35, 2, 3, false, 0, 0},
		}},
		// 267d1f8f: the last frame after lost packets, soon after a restart,
		// did not end the call (seed 22); packets after lost ones, soon after a
		// restart, were held too long (seed 45).
		{"end after lost packets after a restart", []fzPkt{
			{0, 0xFAFD, 1, 114, 1, 90, false, 1, 1},
			{400, 0xFAFD, 1, 124, 2, 6, false, 1, 1},
			{440, 0xFAFD, 1, 125, 2, 7, false, 1, 1},
			{480, 0xFAFD, 1, 126, 2, 8, false, 1, 1},
			{1560, 0xFAFD, 1, 130, 2, 12, true, 1, 1},
		}},
		{"lost packets after a restart", []fzPkt{
			{0, 0x2E7A, 0, 18, 1, 13, false, 0, 0},
			{485, 0x2E7A, 0, 23, 2, 4, false, 0, 0},
			{485, 0x2E7A, 0, 24, 2, 5, false, 0, 0},
			{490, 0x2E7A, 0, 26, 2, 7, false, 0, 0},
			{560, 0x2E7A, 0, 32, 2, 13, false, 0, 0},
			{600, 0x2E7A, 0, 33, 2, 14, false, 0, 0},
			{640, 0x2E7A, 0, 34, 2, 15, false, 0, 0},
		}},
		// 03acb676: a late packet of the old count played after the restart
		// (seed 1).
		{"late packet of the old count after a restart", []fzPkt{
			{0, 0xD9AF, 1, 35, 0, 35, false, 0, 1},
			{0, 0xD9AF, 1, 38, 1, 2, false, 0, 1},
			{0, 0xD9AF, 1, 39, 1, 3, false, 0, 1},
			{0, 0xD9AF, 1, 40, 1, 4, false, 0, 1},
			{5, 0xD9AF, 1, 33, 0, 33, false, 0, 1},
		}},
		// d59ab1ad: a restart did not play (seed 1); a packet dropped kept
		// another stream out (seed 11).
		{"restart", []fzPkt{
			{0, 0xD9AF, 1, 33, 0, 33, false, 0, 1},
			{0, 0xD9AF, 1, 62, 1, 26, false, 0, 1},
			{0, 0xD9AF, 1, 63, 1, 27, false, 0, 1},
			{0, 0xD9AF, 1, 64, 1, 28, false, 0, 1},
		}},
		{"packet dropped keeps no other stream out", []fzPkt{
			{0, 0x8ED1, 0, 156, 1, 71, false, 0, 0},
			{310, 0x8ED1, 0, 144, 1, 59, false, 0, 0},
			{395, 0x7D8F, 1, 0, 0, 21064, false, 0, 1},
		}},
		// Before the M17 receive fixes (main at the start): a last frame
		// dropped kept another stream out (seed 16), and a packet dropped kept
		// the call open (seed 4).
		{"last frame dropped keeps no other stream out", []fzPkt{
			{0, 0x4489, 0, 19, 0, 2483, false, 0, 0},
			{520, 0x4489, 0, 32, 1, 12, true, 0, 0},
			{695, 0x7D03, 1, 1, 1, 0, false, 1, 1},
		}},
		{"packet dropped keeps no call open", []fzPkt{
			{0, 0x1D76, 1, 24, 0, 24113, false, 1, 1},
			{15, 0x1D76, 1, 70, 1, 38, false, 1, 1},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, v := range fzVerdict(c.pk) {
				t.Error(v)
			}
			if t.Failed() {
				steps, _ := fzRun(c.pk)
				t.Logf("\n%s", fzTrace(c.pk, steps))
			}
		})
	}
}
