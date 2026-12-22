package node

import (
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// p25Speech is about six seconds of a voice at db (P.56, dBov) as IMBE frames.
func p25Speech(t *testing.T, db float64) [][11]byte {
	t.Helper()
	var in []audio.Frame
	for len(in) < 300 {
		for _, n := range []string{mode.BM, mode.YSF, mode.NXDN, mode.P25, mode.AllStar} {
			in = append(in, prompts.Frames(n)...)
		}
	}
	lv, _, ok := audio.P56Of(in)
	if !ok {
		t.Fatal("no speech in the sample")
	}
	enc := imbe.NewEncoder()
	out := make([][11]byte, len(in))
	for i := range in {
		audio.ApplyGain(&in[i], db-lv)
		pcm := [160]int16(in[i])
		out[i] = enc.Encode(&pcm)
	}
	return out
}

// p25Played sends a call through the meter as the RF endpoint does and is the
// P.56 level of what the radio decodes, over the call's last two thirds.
func p25Played(t *testing.T, m *hatMeter, tap func(rf.NetTapEvent), call uint64, src uint32, frames [][11]byte) (db float64, b rf.FollowBegin) {
	t.Helper()
	b = m.followBegin(rf.LevelStart{Slot: 2, Call: call, Mode: mode.P25, SrcID: src, TG: 10200})
	if !b.Follow {
		t.Fatal("the call is not leveled")
	}
	fol := rf.NewFollower(b.Params)
	if b.Known {
		fol.Start(b.Db)
	}
	dec := imbe.NewDecoder()
	var heard []audio.Frame
	for i, f := range frames {
		tap(rf.NetTapEvent{Slot: 2, Call: call, Mode: mode.P25, SrcID: src, TG: 10200, Codec: network.CodecIMBE, IMBE: f})
		for len(m.netJobs) > 0 { // the decoder keeps up, as it does in real time
			time.Sleep(50 * time.Microsecond)
		}
		p := m.followPoll(2, call, false)
		if p.Stop {
			t.Fatalf("frame %d: the leveler stopped: %+v", i, p)
		}
		if p.Have {
			fol.Want(p.Db)
			if i < 100 && !b.Known {
				fol.Jump() // the held start
			}
		}
		lv, voice := imbe.GainLevel(f)
		sent := imbe.ShiftGain(f, fol.Frame(lv, voice && lv > dmr.SpeechFloorDb))
		pcm := dec.Decode(&sent)
		if i >= len(frames)/3 {
			heard = append(heard, audio.Frame(pcm))
		}
	}
	m.followDone(2, call, rf.FollowDone{Stats: fol.Stats()})
	tap(rf.NetTapEvent{Slot: 2, Call: call, Mode: mode.P25, SrcID: src, End: true})
	hatWait(t, "the call's end", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.fol[2] == nil
	})
	db, _, ok := audio.P56Of(heard)
	if !ok {
		t.Fatal("no speech at the radio")
	}
	return db, b
}

// P25 calls to a P25 hat reach the radio at one level whatever level they came
// in at, with no vocoder on the node, and a station heard before starts at its
// remembered level. The limiter leaves these clips a few dB under the target,
// as it does the same speech in AMBE+2.
func TestP25HatLevelsCalls(t *testing.T) {
	e, r := hatModeEngine(t, nil, HatP25, nil)
	m := r.meter
	m.setLeveler(true)
	m.setMemory(true)
	r.mu.Lock()
	tap := r.ntap
	r.mu.Unlock()
	lo, hi := 0.0, -100.0
	for i, in := range []float64{-18, -25, -38, -43} {
		src := uint32(1234560 + i)
		frames := p25Speech(t, in)
		got, b := p25Played(t, m, tap, uint64(2*i+1), src, frames)
		t.Logf("a call at %.0f dBov reaches the radio at %.1f", in, got)
		lo, hi = min(lo, got), max(hi, got)
		if !b.Hold || got > HatCheckTargetDb+1 || got < HatCheckTargetDb-6.5 {
			t.Errorf("a call at %.0f dBov: held %v, %.1f dBov at the radio, want about %.0f", in, b.Hold, got, HatCheckTargetDb)
		}
		if _, b := p25Played(t, m, tap, uint64(2*i+2), src, frames[:150]); !b.Known || math.Abs(b.Db-(HatCheckTargetDb-in)) > 2.5 {
			t.Errorf("a call at %.0f dBov heard again starts at %.1f dB (known %v)", in, b.Db, b.Known)
		}
	}
	if hi-lo > 4 {
		t.Errorf("25 dB between the calls became %.1f dB, want 4 at most", hi-lo)
	}
	h := e.HatLevelNow()
	if h.VocoderMissing || h.LevelerError != nil {
		t.Errorf("the status blames a vocoder: missing %v, %+v", h.VocoderMissing, h.LevelerError)
	}
	// Bridged calls (every other mode on this hat) aim at the same loudness.
	e.mu.Lock()
	off := e.bridgeLevelsLocked(PathVocoder, CodecAMBE).HatOffsetDb
	e.mu.Unlock()
	if off != 13 {
		t.Errorf("bridge offset %v dB, want 13", off)
	}
}

// Listen plays the P25 calls of a P25 hat.
func TestP25HatListen(t *testing.T) {
	e, r := hatModeEngine(t, nil, HatP25, nil)
	l, ok := e.Listen().Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	wait := collectListen(l)
	r.mu.Lock()
	tap := r.ntap
	r.mu.Unlock()
	frames := p25Speech(t, -25)[:60]
	for _, f := range frames {
		tap(rf.NetTapEvent{Slot: 2, Call: 1, Mode: mode.P25, SrcID: 1234567, Codec: network.CodecIMBE, IMBE: f})
		r.sent(1, true, 1)
		time.Sleep(time.Millisecond)
	}
	tap(rf.NetTapEvent{Slot: 2, Call: 1, Mode: mode.P25, SrcID: 1234567, End: true})
	got := wait(len(frames))
	loud := -100.0
	for _, f := range got {
		loud = max(loud, frameDb(&f.PCM))
	}
	if len(got) != len(frames) || loud < -35 {
		t.Errorf("%d frames, the loudest %.0f dBFS; want %d with speech", len(got), loud, len(frames))
	}
}
