package node

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

const emphHz, emphAmp = 3000, 3000.0

// tailDb is the mean level of the frames after the first few (the filter and
// any AGC have settled).
func tailDb(fs []ListenFrame) float64 {
	var sum float64
	n := 0
	for _, f := range fs[len(fs)/2:] {
		sum += frameDb(&f.PCM)
		n++
	}
	return sum / float64(n)
}

// emphFrames is how many frames a test call has. After them the node fades
// out, as the call has no end mark yet (audio.Concealer).
const emphFrames = 40

// emphGain is the pre-emphasis gain at the test tone in dB.
func emphGain() float64 { return audio.NewPreemphasisNode().Response(emphHz, audio.SampleRate) }

func adv(set func(*Advanced)) func(*Config) {
	return func(c *Config) { set(&c.Station.Advanced) }
}

// hatNetAudio keys a network mode carrying audio on a DMR hat (YSF is not
// bridged, so its audio goes through Step) and returns what Listen got.
func hatNetAudio(t *testing.T, set func(*Advanced)) []ListenFrame {
	t.Helper()
	e, _, fakes := slotEngine(t, []int{2}, &MMDVMConfig{}, nil, adv(set))
	if err := e.Select(context.Background(), mode.YSF, &mode.Target{ID: "12345"}); err != nil {
		t.Fatal(err)
	}
	l, _ := e.Listen().Add()
	defer l.Close()
	var fr []audio.Frame
	for i := 0; i < emphFrames; i++ {
		fr = append(fr, sineFrame(emphHz, emphAmp, i))
	}
	fakes[mode.YSF].Key("N0CALL", fr...)
	now := time.Now()
	var got []ListenFrame
	for i := 0; i < 120; i++ {
		e.Step(now.Add(time.Duration(i) * audio.FrameDuration))
		for len(l.C) > 0 {
			f := <-l.C
			if loud(f.PCM) && len(got) < emphFrames {
				got = append(got, f)
			}
		}
	}
	if len(got) < 10 {
		t.Fatalf("%d loud frames reached Listen", len(got))
	}
	return got
}

// (a) and (c): Step's audio on a hat is emphasised once with the setting on
// (the default), and once, not twice, when flatAudio already emphasised it.
// (b): off, it is flat.
func TestHatListenEmphasisOnceForStepAudio(t *testing.T) {
	flat := tailDb(hatNetAudio(t, func(a *Advanced) { a.ListenEmphasis = bp(false); a.FlatAudio = bp(false) }))
	if want := frameDb(ptr(sineFrame(emphHz, emphAmp, 0))); math.Abs(flat-want) > 0.5 {
		t.Fatalf("off: %.1f dB, want flat %.1f", flat, want)
	}
	g := emphGain()
	on := tailDb(hatNetAudio(t, func(a *Advanced) { a.FlatAudio = bp(false) })) // unset is on
	if d := on - flat; math.Abs(d-g) > 0.7 {
		t.Errorf("setting on: %+.1f dB over flat, want one emphasis %+.1f", d, g)
	}
	both := tailDb(hatNetAudio(t, func(a *Advanced) { a.FlatAudio = bp(true) })) // transmit chain emphasised it, setting on
	if d := both - flat; math.Abs(d-g) > 0.7 {
		t.Errorf("flatAudio and setting on: %+.1f dB over flat, want exactly one emphasis %+.1f", d, g)
	}
	onlyFlat := tailDb(hatNetAudio(t, func(a *Advanced) { a.FlatAudio = bp(true); a.ListenEmphasis = bp(false) }))
	if d := onlyFlat - flat; math.Abs(d-g) > 0.7 {
		t.Errorf("flatAudio, setting off: %+.1f dB over flat, want %+.1f", d, g)
	}
}

func ptr(f audio.Frame) *audio.Frame { return &f }

// A bridged mode's PCM (ASL, EchoLink, ...) reaches Listen through the
// bridge's tap: emphasised once with the setting on, flat with it off.
func TestHatListenEmphasisBridgedPCM(t *testing.T) {
	run := func(set func(*Advanced)) []ListenFrame {
		e, _, _ := slotEngine(t, []int{2}, &MMDVMConfig{}, nil, adv(set))
		l, _ := e.Listen().Add()
		defer l.Close()
		tap := e.bridgeTap(2)
		var got []ListenFrame
		for i := 0; i < emphFrames; i++ {
			f := sineFrame(emphHz, emphAmp, i)
			tap(&f)
			got = append(got, <-l.C)
		}
		return got
	}
	flat := tailDb(run(func(a *Advanced) { a.ListenEmphasis = bp(false) }))
	on := tailDb(run(func(a *Advanced) {}))
	if d := on - flat; math.Abs(d-emphGain()) > 0.7 {
		t.Errorf("bridged: %+.1f dB over flat, want one emphasis %+.1f", d, emphGain())
	}
	// Flat stays flat: a flatAudio on a hat does not touch the bridge's PCM.
	flatAudioOff := tailDb(run(func(a *Advanced) { a.ListenEmphasis = bp(false); a.FlatAudio = bp(true) }))
	if math.Abs(flatAudioOff-flat) > 0.2 {
		t.Errorf("flatAudio on a hat changed bridged PCM: %.1f vs %.1f dB", flatAudioOff, flat)
	}
}

// Decoded calls (md380, here a tone vocoder) are emphasised once through the
// pacer; the setting off leaves them flat.
func TestHatListenEmphasisDecodedCalls(t *testing.T) {
	run := func(on bool) []ListenFrame {
		e, r := hatMeterEngine(t, &toneAMBE{}, func(c *Config) { c.Station.Advanced.ListenEmphasis = bp(on) })
		l, _ := e.Listen().Add()
		defer l.Close()
		wait := collectListen(l)
		r.netCall(1, 2345678, 999, 100, 5)
		got := wait(100)
		if len(got) < 100 {
			t.Fatalf("%d frames", len(got))
		}
		return got
	}
	flat, on := tailDb(run(false)), tailDb(run(true))
	g := audio.NewPreemphasisNode().Response(440, audio.SampleRate)
	if d := on - flat; math.Abs(d-g) > 0.7 {
		t.Errorf("decoded call: %+.1f dB over flat, want one emphasis %+.1f", d, g)
	}
}

// (d) An SA818 radio: the new setting changes nothing, and flatAudio's
// emphasis (Step's, on by default there) is still applied once.
func TestSA818ListenUnchangedBySetting(t *testing.T) {
	run := func(set func(*Advanced)) []ListenFrame {
		cfg := quietConfig()
		set(&cfg.Station.Advanced)
		g := newRig(t, cfg)
		g.sel(mode.BM, nil)
		l, _ := g.e.Listen().Add()
		defer l.Close()
		if g.e.Listen().emph.Load() {
			t.Fatal("the hub emphasises on an SA818")
		}
		var fr []audio.Frame
		for i := 0; i < emphFrames; i++ {
			fr = append(fr, sineFrame(emphHz, emphAmp, i))
		}
		g.fake(mode.BM).Key("N0CALL", fr...)
		var got []ListenFrame
		for i := 0; i < 120; i++ {
			g.step(1)
			for len(l.C) > 0 {
				if f := <-l.C; loud(f.PCM) && len(got) < emphFrames {
					got = append(got, f)
				}
			}
		}
		if len(got) < 10 {
			t.Fatalf("%d loud frames", len(got))
		}
		return got
	}
	a := run(func(a *Advanced) { a.ListenEmphasis = bp(false) })
	b := run(func(a *Advanced) { a.ListenEmphasis = bp(true) })
	if len(a) != len(b) {
		t.Fatalf("%d vs %d frames", len(a), len(b))
	}
	for i := range a {
		if a[i].PCM != b[i].PCM {
			t.Fatalf("frame %d differs with the setting", i)
		}
	}
	flat := tailDb(a) // flatAudio is off in the test config: Step's audio as sent
	if want := frameDb(ptr(sineFrame(emphHz, emphAmp, 0))); math.Abs(flat-want) > 0.5 {
		t.Errorf("SA818 Listen %.1f dB, want flat %.1f", flat, want)
	}
	pre := tailDb(run(func(a *Advanced) { a.FlatAudio = bp(true) }))
	if d := pre - flat; math.Abs(d-emphGain()) > 0.7 {
		t.Errorf("SA818 with flatAudio: %+.1f dB over flat, want one emphasis %+.1f", d, emphGain())
	}
}

// The filter's memory does not carry from one call to the next.
func TestListenEmphasisResetsBetweenCalls(t *testing.T) {
	var h ListenHub
	h.SetEmphasis(true)
	l, _ := h.Add()
	defer l.Close()
	f := sineFrame(emphHz, 20000, 0)
	h.Publish(0, &f)
	first := <-l.C
	h.ResetEmphasis(0)
	f = sineFrame(emphHz, 20000, 0)
	h.Publish(0, &f)
	if second := <-l.C; second.PCM != first.PCM {
		t.Error("a new call starts with the memory of the last")
	}
	// Frames given as already emphasised are left alone.
	g := sineFrame(emphHz, 1000, 0)
	h.PublishSound(0, &audio.Sound{PCM: g}, true)
	if got := <-l.C; got.PCM != g {
		t.Error("PublishSound changed the frame")
	}
}

// (e) A node with no radio: nothing else would lift its flat audio, so the
// setting applies as on a hat, once.
func TestNoRadioListenEmphasis(t *testing.T) {
	run := func(set func(*Advanced)) []ListenFrame {
		cfg := quietConfig()
		set(&cfg.Station.Advanced)
		g := newRig(t, cfg, func(o *Options) { o.RadioAbsent = true })
		g.sel(mode.BM, nil)
		l, _ := g.e.Listen().Add()
		defer l.Close()
		var fr []audio.Frame
		for i := 0; i < emphFrames; i++ {
			fr = append(fr, sineFrame(emphHz, emphAmp, i))
		}
		g.fake(mode.BM).Key("N0CALL", fr...)
		var got []ListenFrame
		for i := 0; i < 120; i++ {
			g.step(1)
			for len(l.C) > 0 {
				if f := <-l.C; loud(f.PCM) && len(got) < emphFrames {
					got = append(got, f)
				}
			}
		}
		if len(got) < 10 {
			t.Fatalf("%d loud frames", len(got))
		}
		return got
	}
	flat := tailDb(run(func(a *Advanced) { a.ListenEmphasis = bp(false) }))
	if want := frameDb(ptr(sineFrame(emphHz, emphAmp, 0))); math.Abs(flat-want) > 0.5 {
		t.Errorf("off: %.1f dB, want flat %.1f", flat, want)
	}
	for name, set := range map[string]func(*Advanced){
		"unset":          func(*Advanced) {},
		"with flatAudio": func(a *Advanced) { a.FlatAudio = bp(true) },
	} {
		if d := tailDb(run(set)) - flat; math.Abs(d-emphGain()) > 0.7 {
			t.Errorf("%s: %+.1f dB over flat, want one emphasis %+.1f", name, d, emphGain())
		}
	}
}
