package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// hatParrotEngine is a node on a simplex DMR hat with the real Parrot (its own
// ticker, as on a node) and numberAMBE as the vocoder.
func hatParrotEngine(t *testing.T) (*Engine, *slotRF, *radio.Fake, func() *echotest.Mode) {
	t.Helper()
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	cfg.Station.DMRID = 1234567
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &slotRF{slots: []int{2}}
	r := radio.NewFake()
	var mu sync.Mutex
	var echo *echotest.Mode
	e, err := New(cfg, Options{Radio: r, RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now,
		AMBE: numberAMBE{},
		Build: func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			if n != mode.EchoTest {
				return modetest.New(n), nil
			}
			m, err := echotest.New(env, s, echotest.Options{AMBE: numberAMBE{}})
			mu.Lock()
			echo = m
			mu.Unlock()
			return m, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl, r, func() *echotest.Mode { mu.Lock(); defer mu.Unlock(); return echo }
}

// The browser's push-to-talk into the Parrot on a DMR hat: the idle Parrot
// takes the key, the browser's audio is recorded by rf.Parrot (the mode's own
// audio path, which nothing on a hat plays, is not used) and plays back after
// the delay as a DMR call to the echo talkgroup, which the RF endpoint gives
// the radio and Listen (rf.netTapped). The radio is never keyed while the
// browser talks, and the Parrot takes the key again once it is quiet.
func TestWebTxParrotOnDMRHat(t *testing.T) {
	e, rfl, r, echo := hatParrotEngine(t)
	if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
		t.Fatal(err)
	}
	pr, ok := rfl.at(2).(*rf.Parrot)
	if !ok {
		t.Fatalf("slot 2 is %T", rfl.at(2))
	}
	pr.SetFrames(true) // as the RF endpoint does when it links the slot
	defer pr.SetFrames(false)
	var emu sync.Mutex
	var evs []mode.FrameEvent
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case ev := <-pr.RecvFrames():
				emu.Lock()
				evs = append(evs, ev)
				emu.Unlock()
			case <-stop:
				return
			}
		}
	}()

	now := time.Now()
	talk := func(o *WebOwner) {
		if st := e.WebKey(o, 0); st.PTT != WebTX {
			t.Fatalf("key on the idle Parrot: %+v", st)
		}
		for i := 0; i < 75; i++ { // 1.5 s of tone
			e.WebFrame(o, 0, sine(3277, i))
			now = now.Add(audio.FrameDuration)
			e.Step(now)
		}
		e.WebUnkey(o)
	}
	o := NewWebOwner()
	talk(o)
	if r.PTT() || keyings(r.PTTLog()) != 0 {
		t.Fatal("the web transmission keyed the radio")
	}
	ended := func() bool {
		emu.Lock()
		defer emu.Unlock()
		return len(evs) > 0 && evs[len(evs)-1].Kind == mode.FrameEnd
	}
	for end := time.Now().Add(5 * time.Second); !ended() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	emu.Lock()
	got := append([]mode.FrameEvent(nil), evs...)
	emu.Unlock()
	if len(got) == 0 || got[0].Kind != mode.FrameHeader {
		t.Fatalf("no playback: %d events", len(got))
	}
	if h := got[0].Header; h.TG != rf.EchoTG || h.Slot != 2 || h.SrcID != 1234567 {
		t.Fatalf("playback header %+v", h)
	}
	voice := 0
	for _, ev := range got {
		if ev.Kind == mode.FrameVoice {
			voice++
		}
	}
	if voice < 70 || !ended() {
		t.Fatalf("%d voice frames, ended %v; want about 75", voice, ended())
	}
	if m := echo(); m.Talking() || len(m.Recv()) != 0 {
		t.Fatal("the Parrot mode's own audio path was used: it would never finish on a hat")
	}
	// Quiet again: the next press keys.
	for end := time.Now().Add(time.Second); echo().Talking() && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	talk(o)
}
