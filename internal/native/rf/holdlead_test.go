package rf

import (
	"bytes"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// A station that keys up and waits before it talks: the call keys the radio
// on its leading silence, the hold starts at the first speech frame (the
// radio stays keyed and is fed silence), and the queued speech plays in order
// at the decided correction when the decision comes.

var fLead = levelAMBE(125, 31) // a silence frame the network sends before the first word

// word is the i'th speech frame of a call: loud, and different from the others.
func word(i int) []byte { return levelAMBE(30+i%80, 31) }

// leadRig is a hold rig that tracks the air: every frame the radio was given
// since the call keyed, and the time it keyed.
type leadRig struct {
	*harness
	f      *fakeHold
	call   uint64
	n      int // frames fed
	t0     time.Time
	writes []network.VoiceFrame
}

func newLeadRig(t *testing.T, cfg Config, call uint64) *leadRig {
	h, f := holdRig(t, cfg, nil)
	r := &leadRig{harness: h, f: f, call: call}
	h.holdHeader(call)
	return r
}

// drain collects what the radio has been given since the last call.
func (r *leadRig) drain() []network.VoiceFrame {
	var out []network.VoiceFrame
	for {
		select {
		case w := <-r.r.writes:
			out = append(out, w)
			r.writes = append(r.writes, w)
		default:
			return out
		}
	}
}

// step delivers one network frame, runs housekeeping at the same moment and
// moves the clock one frame on, as a call arriving in real time.
func (r *leadRig) step(data []byte) []network.VoiceFrame {
	r.t.Helper()
	r.holdFrames(r.call, r.n, 1, data)
	r.n++
	r.sync()
	r.tick()
	got := r.drain()
	r.clk.add(20 * time.Millisecond)
	return got
}

// tickOnly is a step with no frame from the network.
func (r *leadRig) tickOnly() []network.VoiceFrame {
	r.tick()
	got := r.drain()
	r.clk.add(20 * time.Millisecond)
	return got
}

func isFill(w network.VoiceFrame) bool { return bytes.Equal(w.Data, dmr.SilenceAMBE[:]) }

// keyedOnSilence feeds n leading silence frames and checks that the radio
// keyed on them and every one went out, in order, ungained.
func (r *leadRig) keyedOnSilence(n int) {
	r.t.Helper()
	for i := range n {
		got := r.step(fLead)
		if i < DefaultPrebuffer-1 {
			if len(got) != 0 {
				r.t.Fatalf("silence frame %d: %d writes before the prebuffer", i, len(got))
			}
			continue
		}
		if i == DefaultPrebuffer-1 {
			r.t0 = r.clk.Now().Add(-20 * time.Millisecond)
			recv(r.t, r.r.starts, "StartTX on the leading silence")
			if len(got) != DefaultPrebuffer {
				r.t.Fatalf("keying wrote %d frames, want the prebuffer", len(got))
			}
			continue
		}
		if len(got) != 1 {
			r.t.Fatalf("silence frame %d: %d writes", i, len(got))
		}
	}
	if len(r.writes) != n {
		r.t.Fatalf("%d frames on the air for %d silence frames", len(r.writes), n)
	}
	for i, w := range r.writes {
		if !bytes.Equal(w.Data, fLead) || w.GainDb != 0 {
			r.t.Fatalf("frame %d on the air: %x gain %v, want the leading silence at 0", i, w.Data, w.GainDb)
		}
	}
	if s := r.status(2); s.State != StateNet {
		r.t.Fatalf("state %v, want on the air", s.State)
	}
	if r.f.doneN() != 0 {
		r.t.Fatal("the hold ended during the silence")
	}
}

// notDry fails when the radio has been given fewer frames than the air has
// consumed plus the cushion the call keyed with.
func (r *leadRig) notDry() {
	r.t.Helper()
	elapsed := int(r.clk.Now().Add(-20*time.Millisecond).Sub(r.t0) / (20 * time.Millisecond))
	if want := elapsed + DefaultPrebuffer; len(r.writes) < want {
		r.t.Fatalf("the radio ran dry: %d frames written at %d frames of air, want at least %d", len(r.writes), elapsed, want)
	}
}

// 1.5 s of silence, then speech: the radio keys on the silence, and from the
// first word the speech is queued and silence goes out at the air rate. The
// decision plays the queue in order from the first word at the correction,
// and nothing more is inserted.
func TestLeadSilenceKeysThenHoldsFromFirstWord(t *testing.T) {
	r := newLeadRig(t, Config{}, 100)
	r.keyedOnSilence(75) // 1.5 s: past the old limit, which counted from the first frame
	const words = 40
	var fills int
	for i := range words {
		for _, w := range r.step(word(i)) {
			if !isFill(w) {
				t.Fatalf("word %d reached the radio during the hold: %x", i, w.Data)
			}
			fills++
		}
		r.notDry()
		if s := r.status(2); s.State != StateNet {
			t.Fatalf("state %v during the hold", s.State)
		}
		none(t, r.r.ends, "EndTX during the hold")
	}
	if fills != words {
		t.Errorf("%d silence frames for %d held frames, want one for each", fills, words)
	}
	if r.f.doneN() != 0 {
		t.Fatal("the hold ended before a decision")
	}
	// The decision releases the queue, in order, at the correction, from the
	// first word.
	r.f.set(HoldPoll{Ready: true, Db: -9})
	got := r.tickOnly()
	if len(got) != words {
		t.Fatalf("%d frames released, want the %d held ones", len(got), words)
	}
	for i, w := range got {
		if !bytes.Equal(w.Data, word(i)) || w.GainDb != -9 {
			t.Fatalf("released frame %d: %x gain %v, want word %d at -9", i, w.Data, w.GainDb, i)
		}
	}
	if r.f.doneN() != 1 || r.f.done[0] != (words-1)*20*time.Millisecond+20*time.Millisecond {
		t.Errorf("Done %v, want the time the speech was held", r.f.done)
	}
	// The call carries on: each frame goes straight out, and fill adds no
	// silence on top of what the hold already put out.
	for i := words; i < words+30; i++ {
		got := r.step(word(i))
		if len(got) != 1 || !bytes.Equal(got[0].Data, word(i)) || got[0].GainDb != -9 {
			t.Fatalf("frame %d after the release: %d writes %+v", i, len(got), got)
		}
	}
	// A stall of the network now is absorbed by what the radio holds ahead.
	r.clk.add(300 * time.Millisecond)
	if got := r.tickOnly(); len(got) != 0 {
		t.Errorf("fill inserted %d frames over a short gap that the radio's queue covers", len(got))
	}
	r.f.set(HoldPoll{})
	r.m[1].end(r.call)
	r.sync()
	recv(t, r.r.ends, "EndTX")
}

// The limit counts from the first speech frame: with no decision, the queue
// plays after LevelHoldMax of speech, at the estimate from the speech frames
// (here -6, the leveler's answer to the first marks), never earlier because of the silence.
func TestLeadSilenceLimitCountsFromFirstWord(t *testing.T) {
	var asked []LevelRequest
	r := newLeadRig(t, Config{}, 101)
	r.e.SetLeveler(func(q LevelRequest) float64 {
		asked = append(asked, q)
		return -6
	})
	r.keyedOnSilence(100) // 2 s of silence
	max := int(DefaultLevelHoldMax / (20 * time.Millisecond))
	for i := range max {
		for _, w := range r.step(word(i)) {
			if !isFill(w) {
				t.Fatalf("word %d played before the limit", i)
			}
		}
	}
	// max frames fed over max-1 frame times: the last tick is one frame short.
	if r.f.doneN() != 0 {
		t.Fatalf("released at %v of speech: %v", time.Duration(max-1)*20*time.Millisecond, r.f.done)
	}
	got := r.step(word(max))
	if r.f.doneN() != 1 || r.f.done[0] != DefaultLevelHoldMax {
		t.Fatalf("Done %v, want one at %v", r.f.done, DefaultLevelHoldMax)
	}
	var words int
	for _, w := range got {
		if isFill(w) {
			continue
		}
		if !bytes.Equal(w.Data, word(words)) || w.GainDb != -6 {
			t.Fatalf("released frame %d: %x gain %v, want word %d at the estimate -6", words, w.Data, w.GainDb, words)
		}
		words++
	}
	if words != max+1 {
		t.Errorf("%d frames released, want %d", words, max+1)
	}
	if len(asked) == 0 || !asked[0].Early {
		t.Errorf("the leveler was not asked from the speech frames: %+v", asked)
	}
}

// A call that opens with speech (or with fewer silence frames than the
// prebuffer) is held before the radio keys: nothing has gone out, so the
// queue is the prebuffer, and it plays in order when decided.
func TestLeadNoSilenceHoldsBeforeKeying(t *testing.T) {
	r := newLeadRig(t, Config{}, 102)
	r.step(fLead)
	for i := range 10 {
		if got := r.step(word(i)); len(got) != 0 {
			t.Fatalf("word %d written before the decision", i)
		}
	}
	none(t, r.r.starts, "StartTX before the decision")
	r.f.set(HoldPoll{Ready: true, Db: -4})
	got := r.tickOnly()
	recv(t, r.r.starts, "StartTX on the decision")
	if len(got) != 11 || !bytes.Equal(got[0].Data, fLead) || got[0].GainDb != -4 {
		t.Fatalf("%d frames released, first %x gain %v", len(got), got[0].Data, got[0].GainDb)
	}
	for i := range 10 {
		if !bytes.Equal(got[i+1].Data, word(i)) || got[i+1].GainDb != -4 {
			t.Fatalf("frame %d: %x gain %v", i, got[i+1].Data, got[i+1].GainDb)
		}
	}
}

// A call that ends during the hold on the air: the queue is decided with what
// there is, played in order, and the call ends normally behind it.
func TestLeadEndDuringHoldFlushes(t *testing.T) {
	r := newLeadRig(t, Config{}, 103)
	r.keyedOnSilence(10)
	for i := range 8 {
		r.step(word(i))
	}
	r.f.set(HoldPoll{Ready: true, Db: -7})
	r.m[1].end(r.call)
	r.sync()
	got := r.drain()
	var words int
	for _, w := range got {
		if isFill(w) {
			continue
		}
		if !bytes.Equal(w.Data, word(words)) || w.GainDb != -7 {
			t.Fatalf("flushed frame %d: %x gain %v", words, w.Data, w.GainDb)
		}
		words++
	}
	if words != 8 {
		t.Errorf("%d words flushed, want 8", words)
	}
	recv(t, r.r.ends, "EndTX")
	if s := r.status(2); s.State != StateHang {
		t.Errorf("state %v, want hang", s.State)
	}
	if r.f.doneN() != 1 {
		t.Errorf("Done %d times", r.f.doneN())
	}
	// A call that ends in its leading silence, before any word, is just a call.
	h2 := newLeadRig(t, Config{}, 104)
	h2.keyedOnSilence(6)
	h2.m[1].end(104)
	h2.sync()
	recv(t, h2.r.ends, "EndTX of the silent call")
	if h2.f.doneN() != 1 || h2.f.done[0] != 0 {
		t.Errorf("Done %v, want one with nothing held", h2.f.done)
	}
}

// A network stall during the hold on the air is counted from the last network
// frame, not from the silence the node feeds the radio; the queue is flushed,
// the call ends on the air, and it resumes with its voice.
func TestLeadStallDuringHold(t *testing.T) {
	r := newLeadRig(t, Config{LevelHoldMax: 10 * time.Second}, 105)
	r.keyedOnSilence(6)
	for i := range 6 {
		r.step(word(i))
	}
	last := r.clk.Now().Add(-20 * time.Millisecond) // the last frame arrived then
	// Time passes with no frame, the hold feeding silence all along: not a
	// stall until NetFrameTimeout after the last network frame.
	var fills, words int
	flushed := false
	for n := 0; n < 200 && !flushed; n++ {
		now := r.clk.Now()
		for _, w := range r.tickOnly() {
			switch {
			case isFill(w):
				fills++
			case bytes.Equal(w.Data, word(words)):
				words++
				flushed = true
			default:
				t.Fatalf("unexpected frame %x", w.Data)
			}
		}
		if gap := now.Sub(last); flushed && gap <= DefaultNetFrameTimeout {
			t.Fatalf("stalled after %v, before NetFrameTimeout from the last network frame", gap)
		}
	}
	if s := r.status(2); s.Stalls != 1 || s.State != StateHang {
		t.Fatalf("status %+v, want the stall counted once and the slot hanging", s)
	}
	if fills < 50 {
		t.Errorf("only %d silence frames fed during the hold", fills)
	}
	if words != 6 {
		t.Errorf("%d words flushed at the stall, want 6", words)
	}
	recv(t, r.r.ends, "EndTX at the stall")
	if r.f.doneN() != 1 {
		t.Errorf("Done %d times", r.f.doneN())
	}
}
