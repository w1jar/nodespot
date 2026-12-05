package rf

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The speech gate: a followed call's leading silence is dropped and the radio
// is not keyed until the first speech frame; a new station is then held, with
// no time limit, until the leveler decides, and a remembered one keys at once.

var fLead = levelAMBE(125, 31) // a silence frame the network sends before the first word

// word is the i'th speech frame of a call: loud, and different from the others.
func word(i int) []byte { return levelAMBE(30+i%80, 31) }

// leadRig is a hold rig that tracks what the radio was given.
type leadRig struct {
	*harness
	f      *fakeHold
	call   uint64
	n      int // frames fed
	writes []network.VoiceFrame
	air    *airRec
}

// airRec records the endpoint's air events.
type airRec struct {
	mu  sync.Mutex
	evs []AirEvent
}

func (a *airRec) add(ev AirEvent) { a.mu.Lock(); a.evs = append(a.evs, ev); a.mu.Unlock() }

func (a *airRec) kinds() []AirKind {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []AirKind
	for _, e := range a.evs {
		if e.Kind != AirDrift {
			out = append(out, e.Kind)
		}
	}
	return out
}

func newLeadRig(t *testing.T, cfg Config, call uint64) *leadRig {
	return newLeadRigWith(t, cfg, call, nil)
}

// newLeadRigWith is newLeadRig with the fake's answers set before the header.
func newLeadRigWith(t *testing.T, cfg Config, call uint64, set func(*fakeHold)) *leadRig {
	h, f := holdRig(t, cfg)
	if set != nil {
		set(f)
	}
	r := &leadRig{harness: h, f: f, call: call, air: &airRec{}}
	h.e.SetAirHandler(r.air.add)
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

// silenceDropped feeds n leading silence frames and checks that nothing keyed.
func (r *leadRig) silenceDropped(n int) {
	r.t.Helper()
	for i := range n {
		if got := r.step(fLead); len(got) != 0 {
			r.t.Fatalf("silence frame %d: %d writes", i, len(got))
		}
	}
	none(r.t, r.r.starts, "StartTX on the leading silence")
	if s := r.status(2); s.State != StatePending {
		r.t.Fatalf("state %v, want pending", s.State)
	}
}

// 1.5 s of silence, then speech: the silence is dropped, the radio is not
// keyed, and from the first word the speech is queued. The decision keys the
// radio and plays the queue in order from the first word at the correction.
// Pauses after that are kept, marked silent.
func TestGateDropsLeadingSilenceThenHolds(t *testing.T) {
	r := newLeadRig(t, Config{}, 100)
	r.silenceDropped(75)
	const words = 40
	for i := range words {
		if got := r.step(word(i)); len(got) != 0 {
			t.Fatalf("word %d reached the radio during the hold", i)
		}
	}
	none(t, r.r.starts, "StartTX during the hold")
	r.f.set(FollowPoll{Release: true, Have: true, Db: -9})
	got := r.tickOnly()
	recv(t, r.r.starts, "StartTX on the decision")
	if len(got) != words {
		t.Fatalf("%d frames released, want the %d held ones", len(got), words)
	}
	for i, w := range got {
		if !bytes.Equal(w.Data, word(i)) || w.GainDb != -9 || w.Silent || w.At.IsZero() {
			t.Fatalf("released frame %d: %x gain %v silent %v at %v, want word %d at -9", i, w.Data, w.GainDb, w.Silent, w.At, i)
		}
	}
	// A pause between words is played as it came, marked silent.
	for i := range 10 {
		got := r.step(fLead)
		if len(got) != 1 || !bytes.Equal(got[0].Data, fLead) || !got[0].Silent {
			t.Fatalf("pause frame %d: %+v", i, got)
		}
	}
	for i := words; i < words+5; i++ {
		got := r.step(word(i))
		if len(got) != 1 || !bytes.Equal(got[0].Data, word(i)) || got[0].Silent {
			t.Fatalf("frame %d after the pause: %+v", i, got)
		}
	}
	r.f.set(FollowPoll{})
	r.m[1].end(r.call)
	r.sync()
	recv(t, r.r.ends, "EndTX")
	if r.f.doneN() != 1 || r.f.done[0] != time.Duration(words)*20*time.Millisecond {
		t.Errorf("Done %v, want the time the speech was held", r.f.done)
	}
	if k := r.air.kinds(); len(k) != 2 || k[0] != AirOn || k[1] != AirOff {
		t.Errorf("air events %v, want on, off", k)
	}
}

// The hold has no time limit: 10 s of speech with no decision stay queued,
// and all of it plays when the decision comes.
func TestGateHoldHasNoTimeCap(t *testing.T) {
	r := newLeadRig(t, Config{NetFrameTimeout: time.Hour}, 101)
	const words = 500
	for i := range words {
		if got := r.step(word(i)); len(got) != 0 {
			t.Fatalf("word %d played before the decision", i)
		}
	}
	none(t, r.r.starts, "StartTX before the decision")
	r.f.set(FollowPoll{Release: true, Have: true, Db: -3})
	got := r.tickOnly()
	recv(t, r.r.starts, "StartTX")
	if len(got) != words {
		t.Fatalf("%d frames released, want %d", len(got), words)
	}
	for i, w := range got {
		if !bytes.Equal(w.Data, word(i)) || w.GainDb != -3 {
			t.Fatalf("frame %d: %x gain %v", i, w.Data, w.GainDb)
		}
	}
}

// A station the memory knows keys on its first word (behind the usual
// prebuffer), at its remembered correction: the gate adds no wait.
func TestGateKnownStationKeysOnFirstWord(t *testing.T) {
	r := newLeadRigWith(t, Config{}, 102, func(f *fakeHold) { f.known, f.knownD = true, -8 })
	r.silenceDropped(20)
	var got []network.VoiceFrame
	for i := range DefaultPrebuffer {
		got = append(got, r.step(word(i))...)
	}
	recv(t, r.r.starts, "StartTX on the first word")
	if len(got) != DefaultPrebuffer {
		t.Fatalf("%d frames written, want the prebuffer", len(got))
	}
	for i, w := range got {
		if !bytes.Equal(w.Data, word(i)) || w.GainDb != -8 {
			t.Fatalf("frame %d: %x gain %v", i, w.Data, w.GainDb)
		}
	}
}

// A followed call with no speech never keys the radio and is reported as
// silent.
func TestGateSilentCallNeverKeys(t *testing.T) {
	r := newLeadRig(t, Config{}, 104)
	r.silenceDropped(30)
	r.m[1].end(r.call)
	r.sync()
	none(t, r.r.starts, "StartTX of a silent call")
	none(t, r.r.ends, "EndTX of a silent call")
	if k := r.air.kinds(); len(k) != 1 || k[0] != AirSilent {
		t.Errorf("air events %v, want silent", k)
	}
	if r.f.doneN() != 1 || r.f.done[0] != 0 {
		t.Errorf("Done %v, want one with nothing held", r.f.done)
	}
	if s := r.status(2); s.State != StateHang {
		t.Errorf("state %v, want hang", s.State)
	}
}

// A call that is not followed is not gated: its silence keys the radio.
func TestGateOnlyForFollowedCalls(t *testing.T) {
	r := newLeadRigWith(t, Config{}, 105, func(f *fakeHold) { f.off = true })
	var got []network.VoiceFrame
	for range DefaultPrebuffer {
		got = append(got, r.step(fLead)...)
	}
	recv(t, r.r.starts, "StartTX on the silence")
	for _, w := range got {
		if w.Silent {
			t.Error("a frame of a call that is not followed is marked silent")
		}
	}
}

// A call that ends during the hold is decided with what there is, played in
// order, and ends normally behind it.
func TestGateEndDuringHoldFlushes(t *testing.T) {
	r := newLeadRig(t, Config{}, 107)
	r.silenceDropped(10)
	for i := range 8 {
		r.step(word(i))
	}
	r.f.set(FollowPoll{Release: true, Have: true, Db: -7})
	r.m[1].end(r.call)
	r.sync()
	recv(t, r.r.starts, "StartTX")
	got := r.drain()
	if len(got) != 8 {
		t.Fatalf("%d frames flushed, want 8", len(got))
	}
	for i, w := range got {
		if !bytes.Equal(w.Data, word(i)) || w.GainDb != -7 {
			t.Fatalf("flushed frame %d: %x gain %v", i, w.Data, w.GainDb)
		}
	}
	recv(t, r.r.ends, "EndTX")
	if s := r.status(2); s.State != StateHang {
		t.Errorf("state %v, want hang", s.State)
	}
}

// A network stall during the hold is counted from the last network frame; the
// queue is flushed, the call ends on the air, and the stall is counted once.
func TestGateStallDuringHold(t *testing.T) {
	r := newLeadRig(t, Config{}, 108)
	r.silenceDropped(6)
	for i := range 6 {
		r.step(word(i))
	}
	last := r.clk.Now().Add(-20 * time.Millisecond)
	words := 0
	for n := 0; n < 200 && words == 0; n++ {
		now := r.clk.Now()
		got := r.tickOnly()
		words += len(got)
		if gap := now.Sub(last); words > 0 && gap <= DefaultNetFrameTimeout {
			t.Fatalf("stalled after %v", gap)
		}
	}
	if words != 6 {
		t.Errorf("%d words flushed at the stall, want 6", words)
	}
	if s := r.status(2); s.Stalls != 1 || s.State != StateHang {
		t.Fatalf("status %+v", s)
	}
	recv(t, r.r.ends, "EndTX at the stall")
}

// A call the slot cannot take is reported as never on the air.
func TestAirSkipWhenBusy(t *testing.T) {
	r := newLeadRigWith(t, Config{}, 110, func(f *fakeHold) { f.known = true })
	for i := range DefaultPrebuffer {
		r.step(word(i))
	}
	recv(t, r.r.starts, "StartTX")
	r.m[1].header(111, src+5) // a second call while the first is on the air
	r.sync()
	r.m[1].end(110)
	r.sync()
	recv(t, r.r.ends, "EndTX")
	k := r.air.kinds()
	if len(k) != 3 || k[0] != AirOn || k[1] != AirSkip || k[2] != AirOff {
		t.Errorf("air events %v, want on, skip, off", k)
	}
}

// airRadio is a fake radio that reports its own air.
type airRadio struct {
	*fakeRadio
	fn func(radio.AirEvent)
}

func (r *airRadio) SetAirFunc(f func(radio.AirEvent)) { r.fn = f }
func (r *airRadio) ReportsAir() bool                  { return true }

// With a radio that reports its air, the endpoint passes on what the radio
// says, mapped to the network call; the transmission's start and end are not
// taken for the air. Transmissions that are not network calls are ignored.
func TestAirFromTheRadio(t *testing.T) {
	r := &airRadio{fakeRadio: newFakeRadio(2)}
	e := New(r, Config{})
	if r.fn == nil {
		t.Fatal("the endpoint did not hook the radio's air reports")
	}
	rec := &airRec{}
	e.SetAirHandler(rec.add)
	s := e.slots[1]
	s.txCall, s.netHdr = 42, network.CallHeader{SrcID: src, TG: 9}
	e.airStart(s, time.Now())
	e.airStop(s, time.Now())
	if k := rec.kinds(); len(k) != 0 {
		t.Fatalf("events %v before the radio reported", k)
	}
	at := time.Now()
	r.fn(radio.AirEvent{Kind: radio.AirOn, Slot: 2, Call: 42, At: at, Drift: time.Second})
	r.fn(radio.AirEvent{Kind: radio.AirDrift, Slot: 2, Call: 42, Drift: 2 * time.Second})
	r.fn(radio.AirEvent{Kind: radio.AirOn, Slot: 2, Call: 7}) // an announcement
	r.fn(radio.AirEvent{Kind: radio.AirOff, Slot: 2, Call: 42})
	r.fn(radio.AirEvent{Kind: radio.AirOff, Slot: 2, Call: 42}) // once only
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.evs) != 3 || rec.evs[0].Kind != AirOn || rec.evs[1].Kind != AirDrift || rec.evs[2].Kind != AirOff {
		t.Fatalf("events %+v", rec.evs)
	}
	if ev := rec.evs[0]; ev.Slot != 2 || ev.Hdr.SrcID != src || !ev.At.Equal(at) || ev.Drift != time.Second {
		t.Errorf("on %+v", ev)
	}
	if rec.evs[1].Drift != 2*time.Second {
		t.Errorf("drift %+v", rec.evs[1])
	}
}
