package node

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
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
	down *audio.Down // what the link decodes

	mu     sync.Mutex
	ulaw   bool         // the link is a µ-law one
	sentW  []audio.Wide // what it sends at 48 kHz; Sent has all of it at 8 kHz
	queued int
}

func (o *opusFake) WideTx() bool { o.mu.Lock(); defer o.mu.Unlock(); return !o.ulaw }
func (o *opusFake) SendSound(s audio.Sound) {
	o.Send(s.PCM)
	if s.Wide != nil && o.WideTx() {
		o.mu.Lock()
		o.sentW = append(o.sentW, *s.Wide)
		o.mu.Unlock()
	}
}
func (o *opusFake) sentWide() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.sentW) }

// tone plays n more frames of a call with a tone of hz.
func (o *opusFake) tone(hz float64, n int) {
	for i := 0; i < n; i++ {
		w := wideTone(hz, 6000, o.queued)
		o.DeliverSound(o.down.Sound(&w))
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
	return wideStationRig(t, p, over, func(s *Station) {
		if set != nil {
			set(&s.Advanced)
		}
	})
}

func wideStationRig(t *testing.T, p radio.Preset, over radio.Overrides, set func(*Station)) (*rig, *opusFake) {
	t.Helper()
	in, err := radio.Resolve(p, over, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := quietConfig()
	set(&cfg.Station)
	var as *opusFake
	g := newRig(t, cfg, func(o *Options) {
		o.RadioInfo = radio.Info{Present: true, Interface: in}
		build := o.Build
		o.Build = func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			m, err := build(n, env, s)
			if err != nil || n != mode.AllStar {
				return m, err
			}
			as = &opusFake{Fake: m.(*modetest.Fake), down: audio.NewDown()}
			return as, nil
		}
	})
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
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

			if rx, tx := g.r.IsWide(); len(g.r.PlayedWide()) != 0 || rx || tx {
				t.Fatalf("%d frames at 48 kHz went to the radio (wide %v, %v)", len(g.r.PlayedWide()), rx, tx)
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

// A call with a 48 kHz side is the same call: whatever the node does with it
// (queues that overflow, the timeouts, a local station that cuts in, keypad
// commands, silence that is not sent, the levels) it does as at 8 kHz, and to
// both sides. Each part is played twice, the second time without the 48 kHz
// side.
func TestBothRatesOneBehaviour(t *testing.T) {
	type put func(w audio.Wide)
	on := func(a *Advanced) {
		a.ModeAGC, a.RadioAGC, a.TxTimeoutS = bp(true), bp(true), 2
		a.TxGainDB, a.RxGainDB = 3, 3
	}
	device := func(a *Advanced) { on(a); a.WideAudio = true }
	talk := func(g *rig, from, n int, p put) {
		for i := from; i < from+n; i++ {
			p(wideTone(700, 4000, i))
			g.step(1)
		}
	}
	net := func(g *rig, as *opusFake, p put) {
		as.Key("N1CALL")
		talk(g, 0, 20, p)
		g.step(7) // late
		for i := 20; i < 150; i++ {
			p(wideTone(700, 4000, i)) // a burst: the queue overflows
		}
		g.step(20)
		g.r.SetCarrier(true) // a local station has priority
		talk(g, 150, 10, p)
		g.r.SetCarrier(false)
		talk(g, 160, 130, p) // to the transmit timeout
		as.Unkey()
		g.step(60)
	}
	rf := func(g *rig, _ *opusFake, p put) {
		g.r.SetCarrier(true)
		for i := 0; i < 10; i++ {
			p(audio.Wide{}) // leading silence
			g.step(1)
		}
		talk(g, 0, 30, p)
		for _, k := range "*12" {
			for i := 0; i < 8; i++ {
				var w audio.Wide
				if i < 5 {
					w = wideTone(dtmfFreq[byte(k)][0], 3000, i)
					hi := wideTone(dtmfFreq[byte(k)][1], 3000, i)
					audio.Mix(w[:], hi[:])
				}
				p(w)
				g.step(1)
			}
		}
		g.r.SetCarrier(false)
		g.step(5)
		g.r.SetCarrier(true)
		for i := 0; i < 70; i++ {
			p(wideTone(700, 4000, i)) // a burst
		}
		talk(g, 70, 120, p) // to the receive timeout
		g.r.SetCarrier(false)
		g.step(10)
	}
	web := func(g *rig, _ *opusFake, p put) {
		talk(g, 0, 20, p)
		g.step(5)
		for i := 20; i < 100; i++ {
			p(wideTone(700, 4000, i)) // a burst
		}
		talk(g, 100, 80, p)
	}
	type result struct {
		played, sent, heard []audio.Frame
		ptt                 []bool
		dropped             uint64
		playedW, sentW      []audio.Wide
		heardW              int
	}
	for _, tt := range []struct {
		name   string
		preset radio.Preset
		set    func(*Advanced)
		from   string
		play   func(*rig, *opusFake, put)
	}{
		{"network to a radio", radio.PresetSHARIUSB, on, "net", net},
		{"network to a USB device", radio.PresetURI, device, "net", net},
		{"USB device to the network", radio.PresetURI, device, "rf", rf},
		{"browser to the network", radio.PresetSHARIUSB, on, "web", web},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := func(wide bool) (r result) {
				g, as := wideRig(t, tt.preset, radio.Overrides{}, tt.set)
				l, _ := g.e.Listen().Add()
				defer l.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					for {
						select {
						case f := <-l.C:
							r.heard = append(r.heard, f.PCM)
							if f.Wide != nil {
								r.heardW++
							}
						case <-l.Done:
							return
						}
					}
				}()
				down, o := audio.NewDown(), NewWebOwner()
				if tt.from == "web" {
					wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
				}
				tt.play(g, as, func(w audio.Wide) {
					s := down.Sound(&w)
					if !wide {
						s.Wide = nil
					}
					switch {
					case tt.from == "net":
						as.DeliverSound(s)
					case tt.from == "rf":
						g.r.InjectSound(s)
					case wide:
						g.e.WebFrameWide(o, 0, &w)
					default:
						g.e.WebFrame(o, 0, s.PCM)
					}
				})
				g.e.WebUnkey(o)
				g.step(5)
				waitFor(t, func() bool { return len(l.C) == 0 })
				l.Close()
				<-done
				g.e.mu.Lock()
				r.dropped = g.e.sx.netDropped
				g.e.mu.Unlock()
				r.played, r.sent, r.ptt = g.r.Played(), as.Sent(), g.r.PTTLog()
				r.playedW, r.sentW = g.r.PlayedWide(), as.sentW
				return r
			}
			a, b := run(true), run(false)
			if !slices.Equal(a.played, b.played) || !slices.Equal(a.sent, b.sent) || !slices.Equal(a.heard, b.heard) {
				t.Errorf("with 48 kHz %d frames played, %d sent, %d heard; without %d, %d, %d, or other audio",
					len(a.played), len(a.sent), len(a.heard), len(b.played), len(b.sent), len(b.heard))
			}
			if !slices.Equal(a.ptt, b.ptt) || a.dropped != b.dropped {
				t.Errorf("with 48 kHz PTT %v, %d dropped; without %v, %d", a.ptt, a.dropped, b.ptt, b.dropped)
			}
			if b.heardW != 0 || len(b.sentW) != 0 {
				t.Errorf("%d heard, %d sent at 48 kHz in an 8 kHz call", b.heardW, len(b.sentW))
			}
			// Both sides have the same sound at the same level.
			same := func(what string, pcm []audio.Frame, wide []audio.Wide) {
				if len(pcm) != len(wide) || len(pcm) < 50 {
					t.Errorf("%d frames %s, %d at 48 kHz", len(pcm), what, len(wide))
					return
				}
				for i := range pcm {
					if d := math.Abs(rmsSamples(pcm[i][:]) - rmsSamples(wide[i][:])); d > 400 {
						t.Fatalf("%s, frame %d: level %.0f at 8 kHz, %.0f at 48 kHz", what, i, rmsSamples(pcm[i][:]), rmsSamples(wide[i][:]))
					}
				}
			}
			if tt.from == "web" { // the silence while its queue fills again has one side
				a.sent = slices.DeleteFunc(a.sent, func(f audio.Frame) bool { return f == audio.Frame{} })
			}
			switch {
			case tt.from != "net":
				same("sent", a.sent, a.sentW)
			case tt.preset == radio.PresetURI:
				same("played", a.played, a.playedW)
			case len(a.played) < 50 || len(a.playedW) != 0:
				t.Errorf("%d frames played, %d at 48 kHz", len(a.played), len(a.playedW))
			}
			if tt.from == "net" && a.heardW < 50 {
				t.Errorf("Listen got %d of %d frames at 48 kHz", a.heardW, len(a.heard))
			}
		})
	}
}

func rmsSamples(x []int16) float64 {
	var s float64
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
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
	if rx, tx := g.r.IsWide(); !rx || !tx || keyings(g.r.PTTLog()) != 0 || g.r.PTT() {
		t.Fatalf("wide %v, %v, PTT %v", rx, tx, g.r.PTTLog())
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
			g.r.InjectSound(down.Sound(&w))
			g.step(1)
		}
		g.r.SetCarrier(false)
		g.step(5)
		wide, narrow := as.sentWide(), countLoud(as.Sent())
		if narrow < 38 || ulaw && wide != 0 || !ulaw && wide < 38 {
			t.Errorf("µ-law %v: %d frames at 48 kHz, %d in all", ulaw, wide, narrow)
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
		if narrow < 25 || ulaw && wide != 0 || !ulaw && wide < 25 {
			t.Errorf("µ-law %v: %d frames at 48 kHz, %d in all", ulaw, wide, narrow)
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
	g.e.Listen().PublishSound(0, &audio.Sound{PCM: f, Wide: &w}, false)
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
