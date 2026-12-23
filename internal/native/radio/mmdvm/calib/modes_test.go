package calib_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/calib"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// hatCase is a hat mode under test: errs counts the errors the voice FEC
// corrects in a frame of it.
type hatCase struct {
	hat   string
	mode  byte
	cmd   byte
	codec network.Codec
	voice int // vocoder frames in an air frame
	size  int // bytes in one
	bits  int // the protected bits in an air frame
	errs  func(fr []byte) int
}

var hatCases = []hatCase{
	{node.HatYSF, mmdvm.ModeYSF, mmdvm.CmdYSFData, network.CodecAMBE, 5, 7, 405, func(fr []byte) (n int) {
		for j := range 5 {
			_, e := ysf.ReadVCH(fr, j)
			n += e
		}
		return n
	}},
	{node.HatNXDN, mmdvm.ModeNXDN, mmdvm.CmdNXDNData, network.CodecAMBE, 4, 7, 188, func(fr []byte) (n int) {
		fr = append([]byte(nil), fr...)
		nxdn.Scramble(fr)
		for _, off := range []int{nxdn.FACCH1Offset1, nxdn.FACCH1Offset1 + 72, nxdn.FACCH1Offset2, nxdn.FACCH1Offset2 + 72} {
			var a dmr.AMBE72
			for i := range 72 {
				if fr[(off+i)/8]&(0x80>>((off+i)%8)) != 0 {
					a[i/8] |= 0x80 >> (i % 8)
				}
			}
			_, e := dmr.DecodeAMBE(a)
			n += e
		}
		return n
	}},
	{node.HatP25, mmdvm.ModeP25, mmdvm.CmdP25LDU, network.CodecIMBE, 9, 11, 1233, func(fr []byte) int {
		l, ok := p25air.DecodeLDU(fr)
		if !ok {
			return -1
		}
		return l.VoiceErrs
	}},
}

func (h hatCase) settings(m *fake.Modem) mmdvm.Settings {
	s := fastSettings(m)
	s.Hat, s.P25NAC = h.mode, mmdvm.DefaultP25NAC
	return s
}

// frame has the driver transmit in the mode and returns a voice frame it sent.
func (h hatCase) frame(t *testing.T) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m := fake.New(fake.Options{})
	s := h.settings(m)
	s.Freq, s.AllowTX = freqFor(0), true
	d := mmdvm.New(s)
	done := make(chan struct{})
	go func() { defer close(done); _ = d.Run(ctx, discard{}) }()
	defer func() { _ = d.Close(); <-done }()
	waitFor(t, func() bool { return d.Status().Open })
	if err := d.StartTX(network.CallHeader{Call: 1, Slot: 2, SrcID: 1997, TG: 2002, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 * h.voice {
		v := make([]byte, h.size)
		for j := range v {
			v[j] = byte(i*29 + j*37 + 1)
		}
		if err := d.WriteVoice(network.VoiceFrame{Call: 1, Seq: uint32(i), Codec: h.codec, Data: v}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	// P25 has no header frame, the others one.
	n := 2
	if h.mode == mmdvm.ModeP25 {
		n = 1
	}
	waitFor(t, func() bool { return len(m.HatSent(h.cmd)) >= n })
	return m.HatSent(h.cmd)[n-1]
}

// flips are bit positions that each add one corrected error to the frame.
func (h hatCase) flips(t *testing.T, frame []byte, n int) (out []int) {
	t.Helper()
	fr := append([]byte(nil), frame...)
	if e := h.errs(fr); e != 0 {
		t.Fatalf("%s: a clean frame has %d errors", h.hat, e)
	}
	// Past the sync and what is in front of the voice, spread over the frame.
	size, start := len(fr)*8, 240
	if h.mode == mmdvm.ModeNXDN {
		start = nxdn.FACCH1Offset1
	}
	for k := 0; k < size && len(out) < n; k++ {
		i := (k*97 + 300) % size
		if i < start {
			continue
		}
		fr[i/8] ^= 0x80 >> (i % 8)
		if h.errs(fr) == len(out)+1 {
			out = append(out, i)
			continue
		}
		fr[i/8] ^= 0x80 >> (i % 8)
	}
	if len(out) < n {
		t.Fatalf("%s: only %d bits to flip", h.hat, len(out))
	}
	return out
}

// key keeps a radio keyed until ctx ends.
func (h hatCase) key(ctx context.Context, m *fake.Modem, frame []byte, flips []int) {
	for ctx.Err() == nil {
		if err := m.HearHat(h.mode, frame, flips); err != nil && !errors.Is(err, fake.ErrNoRX) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// The tuner in the other hat modes: the radio's best frequency is 650 Hz
// high, which DMR's range would not reach. Every mode measures its 21
// offsets, tells the deaf ones and finds the middle.
func TestTunerHatModes(t *testing.T) {
	for _, h := range hatCases {
		t.Run(h.hat, func(t *testing.T) {
			t.Parallel()
			frame := h.frame(t)
			flips := h.flips(t, frame, fake.MaxBurstErrors)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			m := fake.New(fake.Options{})
			m.SetRXErrors(&fake.RXErrorModel{CenterHz: baseRX + 650, ErrsPerKHz: 150, DeadbandHz: 60, DeafHz: 1300})
			s := calib.NewSession(h.settings(m), freqFor, mmdvm.FreqRules{UHFOnly: true}, 0)
			if s.Mode().Hat != h.mode {
				t.Fatalf("session mode %+v", s.Mode())
			}
			o, f := s.Mode().Auto(0, nil), fastAuto(0)
			o.Settle, o.Deaf, o.Probe, o.Quiet, o.Tick = f.Settle, f.Deaf, f.Probe, f.Quiet, f.Tick
			tn := calib.NewTuner(s, h.hat, o, 5*time.Second)
			defer tn.Close()
			kctx, stop := context.WithCancel(ctx)
			keyed := make(chan struct{})
			go func() { defer close(keyed); h.key(kctx, m, frame, flips) }()
			defer func() { stop(); <-keyed }()
			var st node.RXTune
			for st = tn.Status(); st.State != "done" && st.State != "failed"; st = tn.Status() {
				if ctx.Err() != nil {
					t.Fatalf("timed out: %+v", st)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if st.Mode != h.hat || st.SpanHz != 1000 || st.Result == nil || st.Result.OffsetHz != 650 || st.Result.Edge {
				t.Fatalf("%+v result %+v", st, st.Result)
			}
			if len(st.Points) != 21 || st.Measured != 21 || st.Planned != 21 {
				t.Errorf("measured %d of %d, %d points", st.Measured, st.Planned, len(st.Points))
			}
			for _, p := range st.Points {
				far := max(p.OffsetHz-650, 650-p.OffsetHz)
				if p.Deaf != (far > 1300) {
					t.Errorf("offset %d: deaf %v", p.OffsetHz, p.Deaf)
				}
				want := min(float64(max(0, far-60))*0.15, fake.MaxBurstErrors) / float64(h.bits)
				if !p.Deaf && (p.BER < want-0.01 || p.BER > want+0.01) {
					t.Errorf("offset %d: BER %.4f, want about %.4f", p.OffsetHz, p.BER, want)
				}
			}
			noTX(t, m)
			if n := len(m.HatSent(h.cmd)); n != 0 {
				t.Errorf("%d frames transmitted", n)
			}
		})
	}
}

// The bursts' air time, the lost ones and noise are counted by the mode's own
// frame.
func TestTrackerModes(t *testing.T) {
	for _, h := range hatCases {
		m := calib.ModeOf(h.mode)
		tr := calib.NewTracker(m, 0)
		t0 := time.Now()
		for i, errs := range []int{0, h.bits / 50, 0, h.bits / 4} {
			at := t0.Add(time.Duration(i) * m.Frame)
			if i == 3 {
				at = at.Add(2 * m.Frame) // two frames never came
			}
			tr.Observe(mmdvm.RXEvent{Kind: mmdvm.RXBurst, Time: at, Voice: true, FECErrors: errs, FECBits: h.bits})
		}
		tr.Observe(mmdvm.RXEvent{Kind: mmdvm.RXLost})
		c := <-tr.Calls()
		ber, ok := c.BER()
		want := float64(h.bits/50+h.bits/4) / float64(4*h.bits)
		if !ok || ber != want || c.Missing != 2 || c.Unusable != 1 || c.Duration != 4*m.Frame || !c.Lost {
			t.Errorf("%s: %+v, BER %v want %v", h.hat, c, ber, want)
		}
	}
	if calib.ModeOf(0).Hat != mmdvm.ModeDMR {
		t.Error("the default mode is not DMR")
	}
}

// A sweep of the command in NXDN saves NXDN's offset and no other.
func TestRunSweepNXDN(t *testing.T) {
	h := hatCases[1]
	frame := h.frame(t)
	flips := h.flips(t, frame, fake.MaxBurstErrors)
	r := newRun(t, func(c *node.Config) { c.Station.Radio.MMDVM.HatMode = h.hat })
	inner := r.opts.Settings
	r.opts.Settings = func(ms node.MMDVMSettings) mmdvm.Settings {
		s := inner(ms)
		s.Hat = ms.HatByte()
		return s
	}
	r.m.SetRXErrors(&fake.RXErrorModel{CenterHz: baseRX + 500, ErrsPerKHz: 30})
	r.opts.Yes, r.opts.Sweep, r.opts.From, r.opts.To, r.opts.Step = true, true, 0, 1000, 250
	r.opts.Prompt = func(int) {
		for range 40 {
			_ = r.m.HearHat(h.mode, frame, flips)
			time.Sleep(time.Millisecond)
		}
		_ = r.m.InjectHatLost(h.mode)
	}
	if code := r.run(t); code != 0 {
		t.Fatalf("exit %d: %s", code, r.out.String())
	}
	if out := r.out.String(); !strings.Contains(out, "NXDN, any RAN") || !strings.Contains(out, "saved NXDN receive offset: +0 Hz -> +500 Hz") {
		t.Errorf("output:\n%s", out)
	}
	c, err := node.LoadConfig(r.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Station.Radio.MMDVM; m.NXDNRXOffsetHz == nil || *m.NXDNRXOffsetHz != 500 || *m.DMRRXOffsetHz != 100 {
		t.Errorf("saved %+v", m)
	}
}

type discard struct{ network.Sink }
