// SPDX-License-Identifier: GPL-3.0-or-later

package node

import (
	"bytes"
	"context"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// lossNet is a DV network whose sink the test feeds.
type lossNet struct{ sink chan network.Sink }

func (n *lossNet) Mode() string                           { return "TEST" }
func (n *lossNet) Codec() network.Codec                   { return network.CodecAMBE }
func (n *lossNet) Status() ctl.NetStatus                  { return ctl.NetStatus{} }
func (n *lossNet) Tune(context.Context, ctl.Target) error { return nil }
func (n *lossNet) Unlink(context.Context) error           { return nil }
func (n *lossNet) StartTX(network.CallHeader) error       { return nil }
func (n *lossNet) WriteVoice(network.VoiceFrame) error    { return nil }
func (n *lossNet) EndTX(uint64) error                     { return nil }
func (n *lossNet) Run(ctx context.Context, s network.Sink) error {
	n.sink <- s
	<-ctx.Done()
	return nil
}

// sineAMBE decodes the frame whose number is in its first two bytes to that
// piece of one long tone.
type sineAMBE struct{}

func (sineAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) (f [vocoder.AMBEBytes]byte, err error) {
	return f, nil
}
func (sineAMBE) Decode(_ context.Context, f [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	return sineFrame(210, 8000, int(f[0])<<8|int(f[1])), nil
}

// lossyCall plays a DMR call of 300 packets with packets missing through the
// real mode and engine, as with an AMBE server, and gives the largest step
// between two samples on the air and the log. told false is a network that
// says nothing of its losses, as before.
func lossyCall(t *testing.T, missing map[int]bool, told bool) (step int, log string) {
	t.Helper()
	var buf bytes.Buffer
	cfg := quietConfig()
	cfg.Station.Advanced.Vocoder, cfg.Station.Advanced.AMBEServer = VocoderServer, "192.0.2.10"
	n := &lossNet{sink: make(chan network.Sink, 1)}
	var m *dv.Mode
	g := newRig(t, cfg, func(o *Options) {
		o.Log = slog.New(slog.NewTextHandler(&buf, nil))
		o.Build = func(string, mode.Env, mode.Settings) (mode.Mode, error) {
			var err error
			m, err = dv.New(mode.YSF, mode.Env{Callsign: "N0CALL"}, mode.Settings{}, dv.Options{
				NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
				AMBE:       sineAMBE{}, RxSilence: time.Hour,
			})
			return m, err
		}
	})
	g.sel(mode.YSF, nil)
	s := <-n.sink
	s.Header(network.CallHeader{Call: 1, Src: "N1CALL"})
	waitFor(t, m.Talking)
	lost, sent := 0, uint64(0)
	for p := range 300 {
		if missing[p] {
			lost++
		} else {
			sent += 3
			for i := range 3 {
				k := p*3 + i
				f := network.VoiceFrame{Call: 1, Data: []byte{byte(k >> 8), byte(k), 0, 0, 0, 0, 0}}
				if i == 0 && told {
					f.Pkt = &network.PacketInfo{Step: network.Step{Lost: lost}, LostFrames: 3 * lost}
				}
				s.Voice(f)
			}
			lost = 0
			waitFor(t, func() bool { return m.Decoded() == sent })
		}
		g.step(3)
	}
	s.End(1)
	waitFor(t, func() bool { return !m.Talking() })
	g.step(20)
	var last int16
	for _, f := range g.r.Played() {
		for _, v := range f {
			step = max(step, int(math.Abs(float64(v)-float64(last))))
			last = v
		}
	}
	for l := range strings.Lines(buf.String()) {
		if strings.Contains(l, "network call audio") {
			log += l
		}
	}
	return step, log
}

// A packet lost now and then is filled in its place: nothing steps on the air,
// and the frames held against late packets stay, so that no later packet is late.
func TestLostPacketsAreFilled(t *testing.T) {
	missing := map[int]bool{50: true, 100: true, 150: true, 200: true, 250: true}
	tone := 1400 // the tone itself steps by up to about 1320
	step, log := lossyCall(t, missing, true)
	if step > tone {
		t.Errorf("a step of %d on the air", step)
	}
	for _, want := range []string{"late=0 ", "lost_packets=5 ", "filled=15 ", "played=900 ", "underruns=0 ", "voice_jumps=0 "} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in %q", want, log)
		}
	}
	if n := strings.Count(log, "\n"); n != 1 {
		t.Errorf("%d lines for one call", n)
	}
	// The same call from a network that does not tell.
	s, l := lossyCall(t, missing, false)
	t.Logf("largest step: filled %d, not told %d", step, s)
	if s <= tone || strings.Contains(l, "late=0 ") || strings.Contains(l, "lost_packets") {
		t.Errorf("control: step %d, %q", s, l)
	}
}

// A long hole is not made up for after the fact: the voice goes on with no
// more delay than before.
func TestLongHoleAddsNoDelay(t *testing.T) {
	missing := map[int]bool{}
	for p := 100; p < 108; p++ {
		missing[p] = true
	}
	_, log := lossyCall(t, missing, true)
	for _, want := range []string{"lost_packets=8 ", "filled=3 ", "late=21 "} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in %q", want, log)
		}
	}
}
