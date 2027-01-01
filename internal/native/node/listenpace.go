package node

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// The hat's decoded audio reaches the listeners in step with the radio.
//
// A network call (BrandMeister and the others) goes to the modem through the
// endpoint's leveler, which can hold it until it hears speech, drop the
// leading silence and refuse or cut the call, and through the prebuffer, so
// the decoded copy the meter makes of a frame is ready long before the radio
// plays it. The decoded frames therefore wait in the pacer, and the endpoint
// tells it what became of each tapped frame (rf.NetSentEvent): one decoded
// frame is released per frame handed to the radio, and one is discarded per
// frame the radio side discards. Events and decoded frames both follow the
// order of the call's frames, so they match one to one: a decision that comes
// before its frame (the decoder is behind) is kept (at most listenOwedMax) and
// applied when the frame arrives; a frame cut from a backlog while it waits
// is skipped in the decisions. At the call's end what has no partner is
// discarded. The released frames still leave at one per 20 ms tick per tag
// (the radio plays a burst of frames, a held call's whole queue, at that
// rate too), so a burst never reaches the browser faster than real time.
//
// A call on a hat whose endpoint has no frame events is pushed ready, and plays on the clock as
// described next.
//
// On the clock: the
// worker decodes a frame as it arrives from the network, so what it publishes
// follows the network's bursts (a BrandMeister packet carries three frames),
// its jitter and, after a decoder stall (a timed out request, a slow
// vocoder), a catch-up burst far faster than real time. The browser holds
// 250 ms and trims past 600 ms, and the listener queue (listenQueue) drops
// what does not fit, so unpaced audio sounds choppy. The pacer takes what the
// worker decodes, per slot tag, and hands the listeners one frame per 20 ms
// tick per tag, whatever the arrival pattern. A backlog beyond listenPaceMax
// frames is cut to its newest listenPaceKeep, so the delay stays bounded.
const (
	listenPaceTick = audio.FrameDuration
	// listenPacePre is how many frames a tag collects before it starts
	// playing (60 ms: one BrandMeister packet, so a burst does not run dry).
	listenPacePre = 3
	// listenPaceMax and listenPaceKeep bound the delay: five seconds, cut to
	// one second.
	listenPaceMax  = 250
	listenPaceKeep = 50
	// listenOwedMax bounds the decisions that wait for a decoded frame, so a
	// dead decoder builds no unbounded debt: the oldest are forgotten.
	listenOwedMax = 250
)

type listenPacer struct {
	hub *ListenHub
	log *slog.Logger
	mu  sync.Mutex
	q   map[int]*paceQ
}

// paceFrame is a decoded frame. Frames [0, ready) of a queue are cleared for
// release; the rest wait for the endpoint to say what became of them.
type paceFrame struct {
	pcm  audio.Frame
	call uint64
}

// paceDec is n decisions about the frames of call that have not decoded yet:
// release (send) or discard.
type paceDec struct {
	call uint64
	send bool
	n    int
}

type paceQ struct {
	f       []paceFrame
	ready   int // frames cleared for release
	dec     []paceDec
	owed    int // the decisions in dec
	skip    int // decisions that belong to frames cut from a backlog
	synced  bool
	playing bool
	first   time.Time // when the oldest queued frame arrived while not playing

	st    paceStats // what the log reports (take), since the last take
	logAt time.Time // the last cut line
}

// paceStats is what a tag's queue did with the frames pushed to it: every
// frame pushed is released, dropped, cut or discarded (or still queued).
type paceStats struct {
	peak     int // the most frames queued at once
	pushed   int // decoded frames handed to the pacer
	cut      int // frames cut from a backlog
	released int // frames given to the listeners
	dropped  int // frames discarded in step with the radio
	// discarded is frames thrown away with no decision: those of a call that
	// ended before the radio side said what became of them, and those queued
	// when the last listener left.
	discarded int
	forgot    int // decisions forgotten because no frame came for them (listenOwedMax)
}

func newListenPacer(h *ListenHub, log *slog.Logger) *listenPacer {
	return &listenPacer{hub: h, log: log, q: map[int]*paceQ{}}
}

func (p *listenPacer) queue(tag int) *paceQ {
	q := p.q[tag]
	if q == nil {
		q = &paceQ{}
		p.q[tag] = q
	}
	return q
}

// take returns what tag's log line reports and resets the counters.
func (p *listenPacer) take(tag int) (st paceStats) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if q := p.q[tag]; q != nil {
		st = q.st
		q.st = paceStats{peak: len(q.f)}
	}
	return
}

// peek is take without the reset.
func (p *listenPacer) peek(tag int) (peak, cut int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if q := p.q[tag]; q != nil {
		return q.st.peak, q.st.cut
	}
	return 0, 0
}

// push queues a decoded frame of call for tag. Any goroutine may call it. A
// synced frame waits for the endpoint's decision (sent, dropped); any other
// plays on the clock.
func (p *listenPacer) push(tag int, call uint64, f *audio.Frame, synced bool, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.queue(tag)
	if len(q.f) == 0 {
		q.first = now
	}
	q.synced = synced
	q.f = append(q.f, paceFrame{pcm: *f, call: call})
	q.st.pushed++
	if !synced {
		q.ready = len(q.f)
	}
	q.st.peak = max(q.st.peak, len(q.f))
	if len(q.f) > listenPaceMax {
		cut := len(q.f) - listenPaceKeep
		rd := min(cut, q.ready)
		q.ready -= rd
		q.skip += cut - rd // their decisions are still to come
		q.f = append(q.f[:0], q.f[cut:]...)
		q.st.cut += cut
		if p.log != nil && now.Sub(q.logAt) >= listenLogEvery {
			q.logAt = now
			p.log.Debug("listen: backlog cut", "slot", tag, "cut", cut, "cutTotal", q.st.cut, "kept", len(q.f))
		}
	}
	// A decision that was waiting for this frame.
	if synced && len(q.dec) > 0 {
		d := &q.dec[0]
		send := d.send
		if d.n--; d.n == 0 {
			q.dec = q.dec[1:]
		}
		q.owed--
		q.apply(send, 1)
	}
}

// apply applies n decisions to the oldest undecided frames; those with no
// frame yet wait in dec (the caller has put them there when n is left over).
// It returns what is left over.
func (q *paceQ) apply(send bool, n int) int {
	k := min(q.skip, n)
	q.skip -= k
	n -= k
	for ; n > 0 && q.ready < len(q.f); n-- {
		if send {
			q.ready++
		} else {
			q.f = append(q.f[:q.ready], q.f[q.ready+1:]...)
			q.st.dropped++
		}
	}
	return n
}

// decide records what became of n tapped frames of call on tag: handed to the
// radio (send) or discarded.
func (p *listenPacer) decide(tag int, call uint64, send bool, n int) {
	if n <= 0 || !p.hub.Active() {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.queue(tag)
	if len(q.dec) == 0 {
		n = q.apply(send, n)
	}
	if n <= 0 {
		return
	}
	if l := len(q.dec) - 1; l >= 0 && q.dec[l].call == call && q.dec[l].send == send {
		q.dec[l].n += n
	} else {
		q.dec = append(q.dec, paceDec{call: call, send: send, n: n})
	}
	q.owed += n
	// A dead decoder must not build a debt without bound: forget the oldest.
	for q.owed > listenOwedMax && len(q.dec) > 0 {
		d := &q.dec[0]
		k := min(d.n, q.owed-listenOwedMax)
		if d.n -= k; d.n == 0 {
			q.dec = q.dec[1:]
		}
		q.owed -= k
		q.st.forgot += k
	}
}

// end settles a call that ended on tag: what has no partner is discarded (a
// decision whose frame never decoded, a frame no decision came for), and what
// has one plays on.
func (p *listenPacer) end(tag int, call uint64) {
	p.hub.ResetEmphasis(tag) // the next call starts with a clean filter
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.q[tag]
	if q == nil {
		return
	}
	dec := q.dec[:0]
	for _, d := range q.dec {
		if d.call == call {
			q.owed -= d.n
		} else {
			dec = append(dec, d)
		}
	}
	q.dec = dec
	f := q.f[:q.ready]
	for _, x := range q.f[q.ready:] {
		if x.call != call {
			f = append(f, x)
		} else {
			q.st.discarded++
		}
	}
	q.f = f
	q.skip = 0
}

// flush discards every queued frame, as when the last listener leaves, but
// keeps the decisions in step: a frame that was still waiting for the
// endpoint's word gets it later (its call goes on, on a timeslot the switch
// did not touch) or never (its call ended, and end clears skip), so each one
// becomes a skip. Called when the mode or the target changes, so the old
// call's backlog never plays after the switch.
func (p *listenPacer) flush() {
	p.hub.ResetEmphasis(-1)
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, q := range p.q {
		q.st.discarded += len(q.f)
		if q.synced {
			q.skip += len(q.f) - q.ready
		}
		q.f, q.ready, q.playing = q.f[:0], 0, false
	}
}

// dropFrame accounts for a tapped frame of tag that is thrown away before it
// was decoded (hatMeter.flushListen): a decision already waiting for it is
// used up, else the decision still to come is skipped.
func (p *listenPacer) dropFrame(tag int) {
	if !p.hub.Active() {
		return // no decision is kept while nobody listens (decide)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.queue(tag)
	if !q.synced {
		return
	}
	if len(q.dec) > 0 {
		d := &q.dec[0]
		if d.n--; d.n == 0 {
			q.dec = q.dec[1:]
		}
		q.owed--
		return
	}
	q.skip++
}

// tick gives each tag its next frame. A synced tag releases the next frame
// cleared for it. A tag on the clock starts once it has listenPacePre
// frames, or when its first has waited that long (a short tail), and stops
// when it runs dry.
func (p *listenPacer) tick(now time.Time) {
	var out []ListenFrame
	p.mu.Lock()
	for tag, q := range p.q {
		if !p.hub.Active() {
			q.st.discarded += len(q.f)
			q.f, q.ready, q.dec, q.owed, q.skip, q.playing = q.f[:0], 0, nil, 0, 0, false
			continue
		}
		if q.synced {
			if q.ready == 0 {
				continue
			}
		} else if !q.playing {
			if len(q.f) == 0 || len(q.f) < listenPacePre && now.Sub(q.first) < listenPacePre*listenPaceTick {
				continue
			}
			q.playing = true
		}
		// A frame the leveler marked silent (rf.NetSentEvent.Silent) plays as
		// decoded: the radio plays it as it is too, and zeros in its place
		// would cut quiet speech out mid-call with a click.
		lf := ListenFrame{Slot: uint8(tag), Sound: audio.Sound{PCM: q.f[0].pcm}}
		out = append(out, lf)
		q.f = q.f[:copy(q.f, q.f[1:])]
		q.ready--
		q.st.released++
		if len(q.f) == 0 {
			q.playing = false
		}
	}
	p.mu.Unlock()
	for i := range out {
		p.hub.Publish(int(out[i].Slot), &out[i].PCM)
	}
}

func (p *listenPacer) run(ctx context.Context) {
	t := time.NewTicker(listenPaceTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p.tick(now)
		}
	}
}
