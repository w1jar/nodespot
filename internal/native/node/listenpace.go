package node

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// The hat's decoded audio reaches the listeners paced at real time. The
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
)

type listenPacer struct {
	hub *ListenHub
	log *slog.Logger
	mu  sync.Mutex
	q   map[int]*paceQ
}

type paceQ struct {
	f       []audio.Frame
	playing bool
	first   time.Time // when the oldest queued frame arrived while not playing

	// What the log reports (take): the most frames queued at once, and the
	// frames cut from a backlog, since the last take; logAt is the last cut line.
	peak, cut int
	logAt     time.Time
}

func newListenPacer(h *ListenHub, log *slog.Logger) *listenPacer {
	return &listenPacer{hub: h, log: log, q: map[int]*paceQ{}}
}

// take returns the most frames tag had queued at once and the frames cut from
// its backlog since the last take, and resets both.
func (p *listenPacer) take(tag int) (peak, cut int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if q := p.q[tag]; q != nil {
		peak, cut, q.peak, q.cut = q.peak, q.cut, len(q.f), 0
	}
	return peak, cut
}

// peek is take without the reset.
func (p *listenPacer) peek(tag int) (peak, cut int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if q := p.q[tag]; q != nil {
		return q.peak, q.cut
	}
	return 0, 0
}

// push queues a frame for tag. Any goroutine may call it.
func (p *listenPacer) push(tag int, f *audio.Frame, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.q[tag]
	if q == nil {
		q = &paceQ{}
		p.q[tag] = q
	}
	if len(q.f) == 0 {
		q.first = now
	}
	q.f = append(q.f, *f)
	q.peak = max(q.peak, len(q.f))
	if len(q.f) > listenPaceMax {
		cut := len(q.f) - listenPaceKeep
		q.f = append(q.f[:0], q.f[cut:]...)
		q.cut += cut
		if p.log != nil && now.Sub(q.logAt) >= listenLogEvery {
			q.logAt = now
			p.log.Debug("listen: backlog cut", "slot", tag, "cut", cut, "cutTotal", q.cut, "kept", len(q.f))
		}
	}
}

// tick gives each tag its next frame. A tag starts once it has
// listenPacePre frames, or when its first has waited that long (a short
// tail), and stops when it runs dry.
func (p *listenPacer) tick(now time.Time) {
	var out []ListenFrame
	p.mu.Lock()
	for tag, q := range p.q {
		if !p.hub.Active() {
			q.f, q.playing = q.f[:0], false
			continue
		}
		if !q.playing {
			if len(q.f) == 0 || len(q.f) < listenPacePre && now.Sub(q.first) < listenPacePre*listenPaceTick {
				continue
			}
			q.playing = true
		}
		out = append(out, ListenFrame{Slot: uint8(tag), PCM: q.f[0]})
		q.f = q.f[:copy(q.f, q.f[1:])]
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
