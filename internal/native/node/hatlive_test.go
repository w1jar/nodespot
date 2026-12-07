package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// hatRF is a slotRF that also reports slot statuses, as *rf.Endpoint does.
type hatRF struct {
	slotRF
	smu sync.Mutex
	st  []rf.SlotStatus
}

func (r *hatRF) Status() []rf.SlotStatus {
	r.smu.Lock()
	defer r.smu.Unlock()
	return append([]rf.SlotStatus(nil), r.st...)
}

func (r *hatRF) set(slot int, s rf.State, mode string) {
	r.smu.Lock()
	defer r.smu.Unlock()
	r.st[slot-1] = rf.SlotStatus{Slot: slot, State: s, Mode: mode}
}

func hatEngine(t *testing.T) (*Engine, *hatRF, *testModem, map[string]*modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &hatRF{slotRF: slotRF{slots: []int{1, 2}}, st: []rf.SlotStatus{{Slot: 1, State: rf.StateIdle}, {Slot: 2, State: rf.StateIdle}}}
	modem := &testModem{st: radio.ModemStatus{Open: true}}
	var mu sync.Mutex
	fakes := map[string]*modetest.Fake{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: modem, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now, AMBE: numberAMBE{},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			mu.Lock()
			defer mu.Unlock()
			f := modetest.New(n)
			fakes[n] = f
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl, modem, fakes
}

// hatEvents collects the PTT, COS and Rx events published since the last call.
func hatEvents(ch <-chan Event) (out []string) {
	for {
		select {
		case ev := <-ch:
			if ev.On == nil {
				continue
			}
			s := string(ev.Kind)
			if *ev.On {
				s += " on"
			} else {
				s += " off"
			}
			out = append(out, s)
		default:
			return
		}
	}
}

func wantEvents(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: events %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: events %v, want %v", what, got, want)
		}
	}
}

// The hat's COS follows an RF call on either slot, its PTT a network call on
// the air or the modem's TX flag; each is published once, on the change only,
// and Status agrees with the events.
func TestHatCOSPTTEvents(t *testing.T) {
	e, rfl, modem, _ := hatEngine(t)
	ch, stop := e.Subscribe()
	defer stop()
	now := time.Now()
	e.stepHat(now)
	wantEvents(t, "idle", hatEvents(ch))

	rfl.set(1, rf.StateRF, "")
	e.stepHat(now)
	e.stepHat(now) // no change, no event
	wantEvents(t, "RF call starts (no mode)", hatEvents(ch), "cos on")
	if st := e.Status(); !st.Radio.COS || st.Radio.PTT || st.Radio.RxActive {
		t.Errorf("status %+v", st.Radio)
	}
	rfl.set(1, rf.StateHang, "")
	e.stepHat(now)
	wantEvents(t, "RF call ends", hatEvents(ch), "cos off")
	if st := e.Status(); st.Radio.COS {
		t.Errorf("COS after the call")
	}

	rfl.set(2, rf.StateNet, "tgif")
	e.stepHat(now)
	wantEvents(t, "network call on air", hatEvents(ch), "ptt on")
	if st := e.Status(); !st.Radio.PTT || st.Radio.COS {
		t.Errorf("status %+v", st.Radio)
	}
	// An RF call on the other slot while the network call is on the air.
	rfl.set(1, rf.StateRF, "tgif")
	e.stepHat(now)
	wantEvents(t, "both", hatEvents(ch), "cos on", "rx on")
	rfl.set(1, rf.StateIdle, "tgif")
	rfl.set(2, rf.StateHang, "tgif")
	e.stepHat(now)
	wantEvents(t, "both end", hatEvents(ch), "ptt off", "cos off", "rx off")

	// The modem's TX flag keys PTT too, and its RX call lights COS.
	modem.mu.Lock()
	modem.st.TX = true
	modem.mu.Unlock()
	e.stepHat(now)
	wantEvents(t, "modem TX", hatEvents(ch), "ptt on")
	modem.mu.Lock()
	modem.st.TX = false
	modem.mu.Unlock()
	e.stepHat(now)
	wantEvents(t, "modem TX off", hatEvents(ch), "ptt off")
}

// An RF call passed on to the active mode lights the Dashboard's "Local
// station" (RxActive) with COS; one shown with no mode does not.
func TestHatRxEvent(t *testing.T) {
	e, rfl, _, _ := hatEngine(t)
	ch, stop := e.Subscribe()
	defer stop()
	rfl.set(2, rf.StateRF, "allstar")
	e.stepHat(time.Now())
	wantEvents(t, "RF to a mode", hatEvents(ch), "cos on", "rx on")
	if st := e.Status(); !st.Radio.RxActive || !st.Radio.COS {
		t.Errorf("status %+v", st.Radio)
	}
}

// Without a hat nothing is published by stepHat.
func TestStepHatNoHat(t *testing.T) {
	e, err := New(quietConfig(), Options{Radio: radio.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	ch, stop := e.Subscribe()
	defer stop()
	e.stepHat(time.Now())
	wantEvents(t, "no hat", hatEvents(ch))
}

// An RF call passed to a bridged mode shows in Last heard and the event stream
// under the mode, and ends with the call.
func TestBridgedRFTalkerHeard(t *testing.T) {
	e, rfl, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	ch, stop := e.Subscribe()
	defer stop()
	fm := rfl.at(2)
	if err := fm.SendHeader(network.CallHeader{Call: 1, Src: "N0CALL", SrcID: 1234567, TG: 2000, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	h := e.Heard(10)
	if len(h) != 1 || h[0].Mode != mode.AllStar || h[0].Callsign != "N0CALL" || h[0].ID != 1234567 ||
		h[0].Target != "2000" || h[0].Via != "rf" || h[0].Slot != 2 || !h[0].End.IsZero() {
		t.Fatalf("heard %+v", h)
	}
	if err := fm.EndFrames(); err != nil {
		t.Fatal(err)
	}
	if h = e.Heard(10); len(h) != 1 || h[0].End.IsZero() {
		t.Fatalf("heard after the call %+v", h)
	}
	var kinds []mode.EventKind
	for len(ch) > 0 {
		if ev := <-ch; ev.Kind == EventMode && ev.Mode.Mode == mode.AllStar &&
			(ev.Mode.Kind == mode.EventTalkStart || ev.Mode.Kind == mode.EventTalkEnd) {
			kinds = append(kinds, ev.Mode.Kind)
		}
	}
	if len(kinds) != 2 || kinds[0] != mode.EventTalkStart || kinds[1] != mode.EventTalkEnd {
		t.Errorf("events %v", kinds)
	}
}

// The Parrot on a DMR hat reports the radio's call as a talker of its mode
// itself (rf.Parrot), on the slot the call came in on.
func TestParrotRFTalkerHeard(t *testing.T) {
	e, rfl, _ := bridgeEngine(t, []int{1, 2}, &MMDVMConfig{}, nil)
	if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
		t.Fatal(err)
	}
	rfl.at(1).SetFrames(true) // what the endpoint's Link does
	defer rfl.at(1).SetFrames(false)
	if err := rfl.at(1).SendHeader(network.CallHeader{Call: 1, Src: "N0CALL", SrcID: 1234567, TG: 9, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var h []mode.Heard
	for time.Now().Before(deadline) {
		if h = e.Heard(10); len(h) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(h) != 1 || h[0].Mode != mode.EchoTest || h[0].Callsign != "N0CALL" || h[0].ID != 1234567 ||
		h[0].Target != "9" || h[0].Via != "rf" || h[0].Slot != 1 {
		t.Fatalf("heard %+v", h)
	}
	_ = rfl.at(1).EndFrames()
}

// The hat opens on its own time: a change of its state is published once
// (EventModem, Text the new state) so the API refreshes its cached status.
func TestHatModemEvent(t *testing.T) {
	e, _, modem, _ := hatEngine(t)
	modem.mu.Lock()
	modem.st = radio.ModemStatus{}
	modem.mu.Unlock()
	ch, stop := e.Subscribe()
	defer stop()
	texts := func() (out []string) {
		for {
			select {
			case ev := <-ch:
				if ev.Kind == EventModem {
					out = append(out, ev.Text)
				}
			default:
				return
			}
		}
	}
	now := time.Now()
	e.stepHat(now)
	e.stepHat(now) // no change, no event
	wantEvents(t, "starting", texts(), "starting")
	modem.mu.Lock()
	modem.st = radio.ModemStatus{Open: true}
	modem.mu.Unlock()
	e.stepHat(now)
	e.stepHat(now)
	wantEvents(t, "open", texts(), "ready")
}
