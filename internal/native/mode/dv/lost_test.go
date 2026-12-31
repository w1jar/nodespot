package dv

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ambe2400"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
)

func rmsOf(f []int16) float64 {
	var s float64
	for _, v := range f {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(f)))
}

// A D-Star frame lost in the middle of speech: the silent frame the network
// puts in its place, for a radio, is not played as silence. The sound goes on
// in its place, and no frame is added or left out.
func TestDStarLostFrameIsNotSilence(t *testing.T) {
	const frames, gone = 40, 25
	enc := ambe2400.NewEncoder()
	var coded [frames][vocoder.DStarBytes]byte
	for k := range coded { // a voice of 125 Hz
		var pcm [vocoder.PCMSamples]int16
		for i := range pcm {
			for h := 1; h < 20; h++ {
				pcm[i] += int16(2500 / float64(h) * math.Sin(2*math.Pi*125*float64(h)*float64(k*160+i)/8000))
			}
		}
		coded[k] = enc.Encode(&pcm)
	}
	play := func(told bool) (out []int16, m *Mode) {
		m, fn := startDStar(t, nil, func(o *Options) { o.RxSilence = time.Hour })
		fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL"})
		waitFor(t, "talking", m.Talking)
		for k, c := range coded {
			f := network.VoiceFrame{Call: 50, Seq: uint32(k), Codec: network.CodecDStar}
			switch {
			case k == gone:
				n := dstar.NullFrame(k)
				f.Data, f.Fill = n[:], told
			default:
				f.Data = append(append([]byte(nil), c[:]...), 0, 0, 0)
				if told {
					f.Pkt = &network.PacketInfo{}
					if k == gone+1 {
						f.Pkt.Lost, f.Pkt.LostFrames = 1, 1
					}
				}
			}
			fn.sink.Voice(f)
		}
		for range frames {
			select {
			case f := <-m.Recv():
				out = append(out, f[:]...)
			case <-time.After(2 * time.Second):
				t.Fatalf("%d frames", len(out)/160)
			}
		}
		time.Sleep(20 * time.Millisecond)
		if n := len(m.Recv()); n != 0 {
			t.Fatalf("%d frames too many", n)
		}
		return out, m
	}
	quietest := func(out []int16) float64 { // 5 ms of the lost frame and the one after it
		q := math.Inf(1)
		for i := gone * 160; i < (gone+2)*160; i += 40 {
			q = min(q, rmsOf(out[i:i+40]))
		}
		return q / rmsOf(out[(gone-3)*160:gone*160])
	}
	was, _ := play(false)
	out, m := play(true)
	t.Logf("quietest 5 ms against the speech before: %.2f, played as silence %.2f", quietest(out), quietest(was))
	if q := quietest(out); q < 0.3 {
		t.Errorf("the sound falls to %.2f", q)
	}
	if q := quietest(was); q > 0.1 {
		t.Errorf("control: the sound falls to %.2f only", q)
	}
	if q := m.NetQuality(); !q.Counted || q.Frames != frames-1 || q.Lost != 1 || q.Filled != 1 {
		t.Errorf("counts %+v", q)
	}
}

// slowChip needs a while for a frame, as an AMBE stick does.
type slowChip struct{ fakeChip }

func (c slowChip) DecodeDStar(ctx context.Context, f [vocoder.DStarBytes]byte) ([vocoder.PCMSamples]int16, error) {
	time.Sleep(10 * time.Millisecond)
	return c.fakeChip.DecodeDStar(ctx, f)
}

// The frames that still wait for the vocoder when the network ends the call
// are played; when a tune cuts it they are not.
func TestCallEndPlaysWhatWaits(t *testing.T) {
	for _, cut := range []bool{false, true} {
		m, fn := startDStar(t, slowChip{}, func(o *Options) { o.RxSilence = time.Hour })
		fn.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL"})
		waitFor(t, "talking", m.Talking)
		for range 8 {
			fn.sink.Voice(network.VoiceFrame{Call: 50, Codec: network.CodecDStar, Data: make([]byte, network.DStarFrameLen)})
		}
		if cut {
			waitFor(t, "a frame", func() bool { return len(m.Recv()) > 0 })
			m.cutRX()
		} else {
			fn.sink.End(50)
		}
		waitFor(t, "end", func() bool { return !m.Talking() })
		time.Sleep(200 * time.Millisecond)
		n := 0
		for len(m.Recv()) > 0 {
			var f audio.Frame = <-m.Recv()
			if f[0] != 500 {
				t.Errorf("a frame of %d", f[0])
			}
			n++
		}
		if !cut && n != 8 || cut && n > 3 {
			t.Errorf("cut %v: %d frames played of 8", cut, n)
		}
	}
}
