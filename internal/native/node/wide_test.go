package node

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// opusFake is a mode on an AllStar link with Opus.
type opusFake struct {
	*modetest.Fake
	mode.WideRecv

	mu     sync.Mutex
	ulaw   bool // the link is a µ-law one
	sentW  []audio.Wide
	queued int
}

func (o *opusFake) WideTx() bool { o.mu.Lock(); defer o.mu.Unlock(); return !o.ulaw }
func (o *opusFake) SendWide(w audio.Wide) {
	o.mu.Lock()
	o.sentW = append(o.sentW, w)
	o.mu.Unlock()
}
func (o *opusFake) sentWide() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.sentW) }

// tone plays n more frames of a call with a tone of hz.
func (o *opusFake) tone(hz float64, n int) {
	for i := 0; i < n; i++ {
		o.DeliverWide(&o.Base, wideTone(hz, 6000, o.queued))
		o.queued++
	}
}

func wideTone(hz, amp float64, n int) audio.Wide {
	var w audio.Wide
	for i := range w {
		w[i] = int16(amp * math.Sin(2*math.Pi*hz*float64(n*len(w)+i)/audio.WideRate))
	}
	return w
}

// wideRig is a rig on the given radio preset with AllStar linked over Opus.
func wideRig(t *testing.T, p radio.Preset, over radio.Overrides, set func(*Advanced)) (*rig, *opusFake) {
	t.Helper()
	in, err := radio.Resolve(p, over, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := quietConfig()
	if set != nil {
		set(&cfg.Station.Advanced)
	}
	var as *opusFake
	g := newRig(t, cfg, func(o *Options) {
		o.RadioInfo = radio.Info{Present: true, Interface: in}
		build := o.Build
		o.Build = func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			m, err := build(n, env, s)
			if err != nil || n != mode.AllStar {
				return m, err
			}
			as = &opusFake{Fake: m.(*modetest.Fake)}
			as.InitWide()
			return as, nil
		}
	})
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	g.step(1) // the node takes the mode's 48 kHz audio from its first step
	return g, as
}

// callTone plays a call of 60 frames of a tone at 48 kHz, one per step, and
// lets it end.
func callTone(g *rig, as *opusFake, hz float64) {
	as.Key("N1CALL")
	for i := 0; i < 60; i++ {
		as.tone(hz, 1)
		g.step(1)
	}
	as.Unkey()
	g.step(60)
}

// powerAt is the power of hz in x, sampled at rate.
func powerAt(x []int16, hz, rate float64) float64 {
	var c, s float64
	for i, v := range x {
		a := 2 * math.Pi * hz * float64(i) / rate
		c += float64(v) * math.Cos(a)
		s += float64(v) * math.Sin(a)
	}
	return (c*c + s*s) / float64(len(x)) / float64(len(x))
}

func joinWide(ws []audio.Wide) []int16 {
	var x []int16
	for i := range ws {
		x = append(x, ws[i][:]...)
	}
	return x
}

// A radio gets of an Opus call exactly what it gets of the same call at
// 8 kHz, through its filters and pre-emphasis, whatever the sound card could
// do and even with WideAudio left on from another device.
func TestOpusChangesNothingOnTheRadio(t *testing.T) {
	sa818 := true
	for _, tt := range []struct {
		name string
		p    radio.Preset
		over radio.Overrides
		set  func(*Advanced)
	}{
		{"SHARI", radio.PresetSHARIUSB, radio.Overrides{}, func(a *Advanced) { a.FlatAudio = bp(true) }},
		{"SHARI, WideAudio set", radio.PresetSHARIUSB, radio.Overrides{}, func(a *Advanced) { a.FlatAudio = bp(true); a.WideAudio = true }},
		{"URI", radio.PresetURI, radio.Overrides{}, func(a *Advanced) { a.FlatAudio = bp(true); a.PLFilter = bp(true) }},
		{"URI with an SA818, WideAudio set", radio.PresetURI, radio.Overrides{SA818: &sa818}, func(a *Advanced) { a.WideAudio = true }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, as := wideRig(t, tt.p, tt.over, tt.set)
			callTone(g, as, 2500)
			ref, ras := wideRig(t, tt.p, tt.over, tt.set)
			ras.ulaw = true
			down := audio.NewDown()
			ras.Key("N1CALL")
			for i := 0; i < 60; i++ {
				w := wideTone(2500, 6000, i)
				ras.Deliver(down.Frame(&w))
				ref.step(1)
			}
			ras.Unkey()
			ref.step(60)

			if n := len(g.r.PlayedWide()); n != 0 || g.r.IsWide() {
				t.Fatalf("%d frames at 48 kHz went to the radio (wide %v)", n, g.r.IsWide())
			}
			if keyings(g.r.PTTLog()) != 1 {
				t.Fatalf("PTT %v", g.r.PTTLog())
			}
			got, want := g.r.Played(), ref.r.Played()
			if len(got) != len(want) || countLoud(want) < 50 {
				t.Fatalf("%d frames, at 8 kHz %d (%d loud)", len(got), len(want), countLoud(want))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("frame %d is not what the radio gets at 8 kHz", i)
				}
			}
		})
	}
}

// Nothing over the 8 kHz side's bandwidth folds down into the radio's audio.
func TestOpusHighSoundsStayOffTheRadio(t *testing.T) {
	g, as := wideRig(t, radio.PresetSHARIUSB, radio.Overrides{}, nil)
	callTone(g, as, 7000) // would fold to 1 kHz
	peak, played := 0, g.r.Played()
	if len(played) < 50 {
		t.Fatalf("%d frames played", len(played))
	}
	for _, f := range played[3:] { // the tone starts with a click, which has every pitch
		for _, s := range f {
			peak = max(peak, int(s), -int(s))
		}
	}
	if peak > 30 { // of 6000: -46 dB
		t.Fatalf("a 7 kHz tone reached the radio with a peak of %d", peak)
	}
}

// With no radio behind the device it plays the call's full bandwidth, and its
// PTT line is never keyed.
func TestWideAudioPlaysFullBandwidth(t *testing.T) {
	g, as := wideRig(t, radio.PresetURI, radio.Overrides{}, func(a *Advanced) { a.WideAudio = true; a.FlatAudio = bp(true); a.PLFilter = bp(true) })
	if p := g.e.params; p.flatAudio || p.plFilter || !p.wideAudio {
		t.Fatalf("params: flat %v, PL %v, wide %v", p.flatAudio, p.plFilter, p.wideAudio)
	}
	callTone(g, as, 7000)
	if !g.r.IsWide() || keyings(g.r.PTTLog()) != 0 || g.r.PTT() {
		t.Fatalf("wide %v, PTT %v", g.r.IsWide(), g.r.PTTLog())
	}
	ws := g.r.PlayedWide()
	if len(ws) != len(g.r.Played()) || len(ws) < 60 {
		t.Fatalf("%d frames at 48 kHz, %d in all", len(ws), len(g.r.Played()))
	}
	x := joinWide(ws[20:50])
	if db := 10 * math.Log10(powerAt(x, 7000, audio.WideRate)/(6000*6000/4)); math.Abs(db) > 0.5 {
		t.Fatalf("the 7 kHz tone is played %+.1f dB off", db)
	}

	// A call at 8 kHz plays through the same path.
	before := len(ws)
	as.Key("N1CALL")
	for i := 0; i < 40; i++ {
		as.Deliver(sineFrame(1000, 6000, i))
		g.step(1)
	}
	as.Unkey()
	g.step(60)
	ws = g.r.PlayedWide()[before:]
	if len(ws) < 40 {
		t.Fatalf("%d frames of the 8 kHz call", len(ws))
	}
	if db := 10 * math.Log10(powerAt(joinWide(ws[15:35]), 1000, audio.WideRate)/(6000*6000/4)); math.Abs(db) > 0.5 {
		t.Fatalf("the 8 kHz call is played %+.1f dB off", db)
	}
}

// The last guard: while the device's PTT line is keyed, however it came to
// be, no 48 kHz audio is played.
func TestNoWideAudioWhileKeyed(t *testing.T) {
	g, as := wideRig(t, radio.PresetURI, radio.Overrides{}, func(a *Advanced) { a.WideAudio = true })
	if err := g.r.SetPTT(true); err != nil {
		t.Fatal(err)
	}
	callTone(g, as, 1000)
	if n := len(g.r.PlayedWide()); n != 0 {
		t.Fatalf("%d frames at 48 kHz with the PTT line keyed", n)
	}
	if countLoud(g.r.Played()) == 0 {
		t.Fatal("nothing played at 8 kHz")
	}
}

// What the device hears goes to an Opus link at 48 kHz, to another at 8 kHz.
func TestWideAudioSends(t *testing.T) {
	for _, ulaw := range []bool{false, true} {
		g, as := wideRig(t, radio.PresetURI, radio.Overrides{}, func(a *Advanced) { a.WideAudio = true })
		as.ulaw = ulaw
		g.step(1)
		down := audio.NewDown()
		g.r.SetCarrier(true)
		for i := 0; i < 40; i++ {
			w := wideTone(1000, 6000, i)
			g.r.InjectWide(radio.WideFrame{Frame: down.Frame(&w), Wide: w})
			g.step(1)
		}
		g.r.SetCarrier(false)
		g.step(5)
		wide, narrow := as.sentWide(), countLoud(as.Sent())
		if ulaw && (wide != 0 || narrow < 38) || !ulaw && (wide < 38 || narrow != 0) {
			t.Errorf("µ-law %v: %d frames at 48 kHz, %d at 8 kHz", ulaw, wide, narrow)
		}
	}
}

// Listen gets the call at 48 kHz too, with a radio or without; the same call
// at 8 kHz is beside it.
func TestListenGetsWide(t *testing.T) {
	g, as := wideRig(t, radio.PresetSHARIUSB, radio.Overrides{}, nil)
	l, _ := g.e.Listen().Add()
	defer l.Close()
	as.Key("N1CALL")
	var ws []audio.Wide
	narrow := 0
	for i := 0; i < 60; i++ {
		as.tone(7000, 1)
		g.step(1)
		for len(l.C) > 0 {
			if f := <-l.C; f.Wide != nil {
				ws = append(ws, *f.Wide)
			} else {
				narrow++
			}
		}
	}
	if len(ws) < 45 {
		t.Fatalf("%d frames at 48 kHz, %d at 8 kHz", len(ws), narrow)
	}
	if db := 10 * math.Log10(powerAt(joinWide(ws[10:40]), 7000, audio.WideRate)/(6000*6000/4)); math.Abs(db) > 0.5 {
		t.Fatalf("the 7 kHz tone is %+.1f dB off in Listen", db)
	}
}

// On an MMDVM hat the mode gives the node 8 kHz audio.
func TestHatTakesNoWide(t *testing.T) {
	e, _, _ := slotEngine(t, []int{2}, &MMDVMConfig{}, nil, func(*Config) {})
	as := &opusFake{Fake: modetest.New(mode.AllStar)}
	as.InitWide()
	as.SetWide(true)
	e.mu.Lock()
	was := e.active
	e.active = &instance{name: mode.AllStar, m: as}
	e.setNetWide(as)
	e.active = was
	e.mu.Unlock()
	as.tone(1000, 3)
	if n, w := len(as.Recv()), len(as.RecvWide()); n != 3 || w != 0 {
		t.Fatalf("%d frames at 8 kHz, %d at 48 kHz", n, w)
	}
}

// The browser's 48 kHz audio goes to an Opus link as it is; the state message
// says when the link takes it.
func TestWebTxWide(t *testing.T) {
	for _, ulaw := range []bool{false, true} {
		g, as := wideRig(t, radio.PresetSHARIUSB, radio.Overrides{}, nil)
		as.ulaw = ulaw
		o := NewWebOwner()
		st := g.e.WebKey(o, 0)
		wantWeb(t, st, WebTX, "")
		if want := map[bool]int{false: 48000, true: 0}[ulaw]; st.Rate != want {
			t.Fatalf("µ-law %v: rate %d", ulaw, st.Rate)
		}
		for i := 0; i < 30; i++ {
			w := wideTone(1000, 6000, i)
			g.e.WebFrameWide(o, 0, &w)
			g.step(1)
		}
		g.e.WebUnkey(o)
		g.step(5)
		wide, narrow := as.sentWide(), countLoud(as.Sent())
		if ulaw && (wide != 0 || narrow < 25) || !ulaw && (wide < 25 || narrow != 0) {
			t.Errorf("µ-law %v: %d frames at 48 kHz, %d at 8 kHz", ulaw, wide, narrow)
		}
		if len(g.r.Played()) != 0 {
			t.Error("the browser's audio reached the radio")
		}
	}
}

// Only a connection that asked for it gets 48 kHz audio on the socket.
func TestAudioSocketWide(t *testing.T) {
	g, as := wideRig(t, radio.PresetSHARIUSB, radio.Overrides{}, nil)
	dir, err := os.MkdirTemp("", "nswide")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	control := filepath.Join(dir, "control.sock")
	ln, err := Listen(AudioSocketFor(control))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = NewServer(g.e, ServerOptions{}).ServeAudio(ctx, ln) }()
	open := func(wide bool) *AudioStream {
		a, err := NewClient(control).OpenAudio(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close() })
		if wide {
			if err := a.Send(AudioWide, 0, nil); err != nil {
				t.Fatal(err)
			}
		}
		// An answered key: the messages before it were read.
		if err := a.Send(AudioKey, 0, nil); err != nil {
			t.Fatal(err)
		}
		typ, _, p, err := a.Next()
		var st WebState
		if err != nil || typ != AudioState || json.Unmarshal(p, &st) != nil || st.PTT != WebTX || st.Rate != 48000 {
			t.Fatalf("key: %d %s %v", typ, p, err)
		}
		if err := a.Send(AudioUnkey, 0, nil); err != nil {
			t.Fatal(err)
		}
		if typ, _, p, err = a.Next(); err != nil || typ != AudioState {
			t.Fatalf("unkey: %d %s %v", typ, p, err)
		}
		return a
	}
	plain := open(false)
	wide := open(true)

	w, f := wideTone(1000, 6000, 1), sineFrame(1000, 6000, 1)
	g.e.Listen().PublishWide(0, &f, &w, false)
	g.e.Listen().Publish(0, &f)
	next := func(a *AudioStream) (byte, []byte) {
		for {
			typ, _, p, err := a.Next()
			if err != nil {
				t.Fatal(err)
			}
			if typ != AudioState {
				return typ, p
			}
		}
	}
	for i := 0; i < 2; i++ {
		if typ, p := next(plain); typ != AudioRX || len(p) != AudioFrameLen {
			t.Fatalf("plain, frame %d: type %d, %d bytes", i, typ, len(p))
		}
	}
	typ, p := next(wide)
	if got, err := DecodeAudioWide(p); typ != AudioRXWide || err != nil || *got != w {
		t.Fatalf("wide: type %d, %v", typ, err)
	}
	if typ, p := next(wide); typ != AudioRX || len(p) != AudioFrameLen {
		t.Fatalf("an 8 kHz frame came as type %d, %d bytes", typ, len(p))
	}

	// The microphone at 48 kHz.
	if err := wide.Send(AudioKey, 0, nil); err != nil {
		t.Fatal(err)
	}
	if typ, _, _, err := wide.Next(); err != nil || typ != AudioState {
		t.Fatalf("key: %d %v", typ, err)
	}
	pcm := AppendAudioWide(nil, 0, &w)[AudioHeaderLen:]
	for i := 0; i < 5; i++ {
		if err := wide.Send(AudioTXWide, 0, pcm); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool {
		g.e.mu.Lock()
		defer g.e.mu.Unlock()
		return len(g.e.web.q) == 5
	})
	g.step(5)
	if as.sentWide() == 0 {
		t.Fatal("the browser's 48 kHz audio did not reach the mode")
	}
}

// A level set by hand (KeyNoLevel) goes out as it comes at 48 kHz too; without
// it the AGC levels the audio.
func TestWebTxWideNoLevel(t *testing.T) {
	for _, manual := range []bool{false, true} {
		g, as := wideRig(t, radio.PresetSHARIUSB, radio.Overrides{}, func(a *Advanced) { a.RadioAGC = bp(true) })
		o := NewWebOwner()
		key := g.e.WebKey
		if manual {
			key = g.e.WebKeyNoLevel
		}
		wantWeb(t, key(o, 0), WebTX, "")
		in := map[audio.Wide]bool{}
		for i := 0; i < 60; i++ {
			w := wideTone(1000, 800, i)
			in[w] = true
			g.e.WebFrameWide(o, 0, &w)
			g.step(1)
		}
		as.mu.Lock()
		last := as.sentW[len(as.sentW)-1]
		as.mu.Unlock()
		if in[last] != manual {
			t.Errorf("by hand %v: the audio went out unchanged %v", manual, in[last])
		}
	}
}
