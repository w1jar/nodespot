package main

import (
	"context"
	"math"
	"math/rand/v2"
	"os"
	"time"

	"github.com/w1jar/nodespot/internal/demo"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/store"
)

// demoNodeConfig is the demo station: every mode set up with placeholder
// values, AllStar active. With NODESPOT_DEMO_HAT=1 the radio is a duplex
// MMDVM hat running DMR, so the Timeslots (Split) controls can be tried.
func demoNodeConfig() *node.Config {
	off := false
	cfg := demoStation(&off)
	if os.Getenv("NODESPOT_DEMO_HAT") == "1" {
		cfg.Station.Radio.Preset = "mmdvm"
		cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 439_000_000, TXFreqHz: 434_000_000}
	}
	return cfg
}

func demoStation(off *bool) *node.Config {
	return &node.Config{
		Version: node.ConfigVersion,
		Station: node.Station{
			Callsign: "N0CALL",
			ID:       node.IDConfig{Enabled: off},
			Active:   &node.Selection{Mode: mode.AllStar},
		},
		Modes: map[string]mode.Settings{
			mode.AllStar:  {Values: map[string]string{"node": demo.LocalNode, "password": "demo-node-secret"}},
			mode.EchoLink: {Values: map[string]string{"password": "demo-echolink-secret"}},
			mode.BM:       {Values: map[string]string{"dmr_id": "1234567", "password": "demo-bm-secret", "address": "master.example.net"}},
			mode.YSF:      {},
			mode.M17:      {},
		},
	}
}

// startDemoNode runs a fake node (no network, no radio) on a socket in dir.
func startDemoNode(dir string) (*nodetest.Rig, error) {
	o := nodetest.Options{Dir: dir, Modem: &nodetest.DemoModem{}, StepWeb: true}
	if os.Getenv("NODESPOT_DEMO_HAT") == "1" {
		o.RF = nodetest.DemoRF{}
	}
	return nodetest.Start(demoNodeConfig(), o)
}

// demoCallers are the made-up stations that talk on the demo node.
var demoCallers = []string{"N1CALL", "N2CALL", "N3CALL", "N0DEMO", "N0TEST"}

// simulateTalk keys the active demo mode now and then, so Now calling and
// Last heard have something to show.
func simulateTalk(ctx context.Context, rig *nodetest.Rig) {
	c := rig.Client()
	for {
		if !sleep(ctx, time.Duration(8+rand.IntN(10))*time.Second) {
			return
		}
		st, err := c.Status(ctx)
		if err != nil || st.Active == "" {
			continue
		}
		f := rig.Fake(st.Active)
		if f == nil {
			continue
		}
		f.Key(demoCallers[rand.IntN(len(demoCallers))])
		tctx, stopVoice := context.WithCancel(ctx)
		go demoVoice(tctx, rig.Engine.Listen())
		ok := sleep(ctx, time.Duration(2+rand.IntN(5))*time.Second)
		stopVoice()
		f.Unkey()
		if !ok {
			return
		}
	}
}

// demoVoice publishes a soft, voice-like sound to the listeners until ctx
// ends: a few harmonics of a slowly gliding pitch with a syllable-rate
// envelope, plus a little noise.
func demoVoice(ctx context.Context, hub *node.ListenHub) {
	t := time.NewTicker(audio.FrameDuration)
	defer t.Stop()
	var n int
	phase := 0.0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var f audio.Frame
		for i := range f {
			k := float64(n*len(f) + i)
			pitch := 130 + 25*math.Sin(2*math.Pi*0.7*k/audio.SampleRate)
			phase += 2 * math.Pi * pitch / audio.SampleRate
			env := 0.5 + 0.5*math.Sin(2*math.Pi*3.5*k/audio.SampleRate)
			v := math.Sin(phase) + 0.5*math.Sin(2*phase) + 0.3*math.Sin(3*phase) + 0.1*(rand.Float64()*2-1)
			f[i] = int16(2500 * env * v)
		}
		n++
		hub.Publish(0, &f)
	}
}

// seedDemo adds a few favorites and two example schedules to an empty demo
// database, and turns push-to-talk from the browser on.
func seedDemo(st *store.Store, now time.Time) {
	if favs, _ := st.ListFavorites(""); len(favs) == 0 {
		for _, f := range []struct{ mode, target, label string }{
			{mode.AllStar, "1998", "Demo hub"},
			{mode.AllStar, "1999", "Demo test hub"},
			{mode.AllStar, "2000", "Demo reflector"},
			{mode.BM, "91", "Worldwide"},
			{mode.EchoLink, "2001", "Demo conference"},
		} {
			_, _ = st.AddFavorite(f.mode, f.target, f.label, "")
		}
	}
	// The demo's mode row shows the modes the demo station has set up.
	if v, err := st.GetSetting("modes.added"); err != nil || v == "" || v == "[]" {
		_ = st.SetSetting("modes.added", `["allstar","echolink","bm","ysf","m17"]`)
	}
	// Push-to-talk from the browser is off on a real node until the owner
	// turns it on; the demo has it on, so it can be tried.
	if v, err := st.GetSetting("ptt.web"); err != nil || v == "" {
		_ = st.SetSetting("ptt.web", "true")
	}
	seedDemoSchedules(st, now)
	seedDemoQSOs(st, now)
}

// seedDemoQSOs adds a few made-up QSOs to an empty demo log (the last has no band).
func seedDemoQSOs(st *store.Store, now time.Time) {
	if _, n, _ := st.ListQSOs(qsolog.Filter{}, 1, 0); n > 0 {
		return
	}
	now = now.UTC().Truncate(time.Second)
	for i, q := range []qsolog.QSO{
		{Call: "K1ABC", Mode: mode.BM, TG: "91", DMRID: "3100001", Name: "Pat", Grid: "AA00aa", RSTSent: "59", RSTRcvd: "57", FreqMHz: 438.8},
		{Call: "N0DEMO", Mode: mode.YSF, Link: "YSF-TEST", Name: "Sam", Grid: "BB11bb", RSTSent: "59", RSTRcvd: "59", FreqMHz: 438.8},
		{Call: "N1CALL", Mode: mode.AllStar, Link: "1999", Notes: "Tuesday net", RSTSent: "59", RSTRcvd: "59", FreqMHz: 438.8},
		{Call: "N2CALL", Mode: mode.EchoLink, Link: "2001", Name: "Alex", Grid: "CC22cc", RSTSent: "59", RSTRcvd: "58", FreqMHz: 438.8},
		{Call: "N3CALL", Mode: mode.BM, TG: "3100", DMRID: "3100002", RSTSent: "59", RSTRcvd: "59"}, // no band, to show the marker,
	} {
		q.TimeOn = now.Add(-time.Duration(5+i*7) * time.Hour)
		off := q.TimeOn.Add(time.Duration(2+i) * time.Minute)
		q.TimeOff = &off
		q.StationCallsign, q.MyGrid = "N0CALL", "AA00aa"
		if err := q.Normalize(); err == nil {
			_, _ = st.AddQSO(q, true)
		}
	}
}
