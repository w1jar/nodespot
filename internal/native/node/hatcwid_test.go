package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// cwRF is an RF endpoint whose activity the test sets.
type cwRF struct {
	slotRF
	amu sync.Mutex
	act rf.Activity
}

func (r *cwRF) Activity() rf.Activity {
	r.amu.Lock()
	defer r.amu.Unlock()
	return r.act
}

func (r *cwRF) set(a rf.Activity) {
	r.amu.Lock()
	r.act = a
	r.amu.Unlock()
}

// cwModem is a modem that records the CW IDs it is asked to send.
type cwModem struct {
	testModem
	cmu  sync.Mutex
	busy bool
	err  error
	sent []string
}

func (m *cwModem) CWIDIdle() bool {
	m.cmu.Lock()
	defer m.cmu.Unlock()
	return !m.busy
}

func (m *cwModem) SendCWID(call string) error {
	m.cmu.Lock()
	defer m.cmu.Unlock()
	if m.err != nil {
		return m.err
	}
	if m.busy {
		return mmdvm.ErrBusy
	}
	m.sent = append(m.sent, call)
	return nil
}

func (m *cwModem) setBusy(b bool) { m.cmu.Lock(); m.busy = b; m.cmu.Unlock() }
func (m *cwModem) ids() []string {
	m.cmu.Lock()
	defer m.cmu.Unlock()
	return append([]string(nil), m.sent...)
}

// cwEngine is a DMR hat engine with the CW ID as set says; not started: the
// test drives hatCWIDStep itself.
func cwEngine(t *testing.T, set func(*Config, *MMDVMConfig)) (*Engine, *cwRF, *cwModem) {
	t.Helper()
	cfg := quietConfig()
	cfg.Station.DMRID = 1234567
	cfg.Station.Callsign = "k1abc"
	mc := &MMDVMConfig{RXFreqHz: 441000000, CWID: true}
	if set != nil {
		set(cfg, mc)
	}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &cwRF{}
	rfl.slots = []int{1, 2}
	m := &cwModem{testModem: testModem{st: radio.ModemStatus{Open: true}}}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: m, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e, rfl, m
}

func TestCWIDCallsign(t *testing.T) {
	for in, want := range map[string]string{
		"k1abc": "K1ABC", " k1abc/p ": "K1ABC/P", "K1ABC-7": "K1ABC7", "w1.awé": "W1AW", "": "",
	} {
		if got := cwidCallsign(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestHatCWIDOffByDefault(t *testing.T) {
	if (&MMDVMConfig{}).Resolved().CWID || (*MMDVMConfig)(nil).Resolved().CWID {
		t.Fatal("the hat CW ID is on by default")
	}
	e, r, m := cwEngine(t, func(_ *Config, mc *MMDVMConfig) { mc.CWID = false })
	now := t0
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)
	r.set(rf.Activity{LastTX: now})
	for range 30 {
		now = now.Add(time.Minute)
		if why := e.hatCWIDStep(now); why != idNone {
			t.Fatalf("sent %q with the setting off", why)
		}
	}
	if len(m.ids()) != 0 {
		t.Errorf("sent %v", m.ids())
	}
}

// The analog ID switch does not turn the hat's CW ID on or off.
func TestHatCWIDIgnoresStationIDSwitch(t *testing.T) {
	for _, v := range []bool{true, false} {
		e, r, m := cwEngine(t, func(c *Config, _ *MMDVMConfig) { c.Station.ID.Enabled = &v })
		r.set(rf.Activity{Sending: true, Busy: true, LastTX: t0})
		e.hatCWIDStep(t0)
		r.set(rf.Activity{LastTX: t0})
		e.hatCWIDStep(t0.Add(time.Hour))
		if len(m.ids()) != 1 {
			t.Errorf("analog ID switch %v: sent %v", v, m.ids())
		}
	}
}

// Nothing is owed until the hat transmits; the CW ID is not a transmission.
func TestHatCWIDOwedAfterTX(t *testing.T) {
	e, r, m := cwEngine(t, nil)
	now := t0
	for range 5 {
		now = now.Add(time.Hour)
		e.hatCWIDStep(now)
	}
	if len(m.ids()) != 0 {
		t.Fatalf("sent %v with nothing transmitted", m.ids())
	}
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)
	if !e.hatID.t.owed {
		t.Fatal("not owed after a transmission")
	}
	if want := now.Add(DefaultIDInterval); !e.hatID.t.deadline.Equal(want) {
		t.Errorf("deadline %v, want %v", e.hatID.t.deadline, want)
	}
}

// Never while the hat is busy; at the first idle moment in the tail window,
// and when the deadline passes while busy, at the first idle moment after it.
func TestHatCWIDTimingAndBusy(t *testing.T) {
	e, r, m := cwEngine(t, nil)
	now := t0
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)
	// A call all through the interval, then past its deadline: busy, so no ID.
	for i := 0; i < 11; i++ {
		now = now.Add(time.Minute)
		r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
		if why := e.hatCWIDStep(now); why != idNone {
			t.Fatalf("sent %q while busy", why)
		}
	}
	if len(m.ids()) != 0 {
		t.Fatal("sent during a call")
	}
	// The call ends and hangs (busy), then the hat is idle: the deadline is past.
	now = now.Add(time.Second)
	r.set(rf.Activity{Busy: true, LastTX: now})
	if why := e.hatCWIDStep(now); why != idNone {
		t.Fatalf("sent %q during the hang", why)
	}
	now = now.Add(time.Second)
	r.set(rf.Activity{LastTX: now})
	m.setBusy(true) // the modem is not idle yet
	if why := e.hatCWIDStep(now); why != idNone {
		t.Fatalf("sent %q with the modem busy", why)
	}
	m.setBusy(false)
	if why := e.hatCWIDStep(now); why != idDeadline {
		t.Fatalf("reason %q, want deadline", why)
	}
	if got := m.ids(); len(got) != 1 || got[0] != "K1ABC" {
		t.Fatalf("sent %v", got)
	}
	// Sent: nothing more is owed, however long the hat stays idle.
	for range 10 {
		now = now.Add(time.Hour)
		e.hatCWIDStep(now)
	}
	if len(m.ids()) != 1 {
		t.Errorf("sent again with nothing transmitted: %v", m.ids())
	}
}

// Within the tail window before the deadline the first idle moment is taken
// (reason tail); earlier, the ID waits for the activity to end (reason end).
func TestHatCWIDTailAndEnd(t *testing.T) {
	e, r, m := cwEngine(t, nil)
	now := t0
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)

	// A call ends early in the interval: idle but not yet quiet for long enough.
	now = now.Add(2 * time.Minute)
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)
	r.set(rf.Activity{LastTX: now})
	now = now.Add(10 * time.Second)
	if why := e.hatCWIDStep(now); why != idNone {
		t.Fatalf("sent %q at 10 s of quiet", why)
	}
	now = now.Add(DefaultIDEndQuiet)
	if why := e.hatCWIDStep(now); why != idEnd {
		t.Fatalf("reason %q, want end", why)
	}

	// Another call, started so that it ends inside the tail window.
	start := now.Add(time.Minute)
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: start})
	e.hatCWIDStep(start)
	end := start.Add(DefaultIDInterval - DefaultIDTail + time.Second)
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: end})
	e.hatCWIDStep(end)
	r.set(rf.Activity{LastTX: end})
	if why := e.hatCWIDStep(end.Add(time.Second)); why != idTail {
		t.Fatalf("reason %q, want tail", why)
	}
	if len(m.ids()) != 2 {
		t.Errorf("sent %v", m.ids())
	}
}

// A transmission shorter than a tick still owes an ID (LastTX), and one made
// before the setting was on does not.
func TestHatCWIDShortTXAndEarlierTX(t *testing.T) {
	e, r, m := cwEngine(t, nil)
	r.set(rf.Activity{LastTX: t0.Add(-time.Hour)})
	e.hatCWIDStep(t0)
	e.hatCWIDStep(t0.Add(time.Hour))
	if len(m.ids()) != 0 {
		t.Fatalf("an earlier transmission owed an ID: %v", m.ids())
	}
	now := t0.Add(2 * time.Hour)
	r.set(rf.Activity{LastTX: now.Add(-time.Second)}) // began and ended between two ticks
	e.hatCWIDStep(now)
	if why := e.hatCWIDStep(now.Add(DefaultIDEndQuiet)); why != idEnd {
		t.Errorf("reason %q, want end", why)
	}
}

// The configured ID interval is the CW ID's interval.
func TestHatCWIDUsesStationInterval(t *testing.T) {
	e, r, _ := cwEngine(t, func(c *Config, _ *MMDVMConfig) { c.Station.ID.IntervalS = 120 })
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: t0})
	e.hatCWIDStep(t0)
	if want := t0.Add(2 * time.Minute); !e.hatID.t.deadline.Equal(want) {
		t.Errorf("deadline %v, want %v", e.hatID.t.deadline, want)
	}
}

// Nothing is sent when the hat does not transmit at all.
func TestHatCWIDNeedsTransmit(t *testing.T) {
	for name, set := range map[string]func(*Config, *MMDVMConfig){
		"no frequency": func(_ *Config, mc *MMDVMConfig) { mc.RXFreqHz = 0 },
		"power 0":      func(_ *Config, mc *MMDVMConfig) { p := 0; mc.RFPower = &p },
		"restore hold": func(_ *Config, mc *MMDVMConfig) { mc.TXHold = true },
		"no DMR ID":    func(c *Config, _ *MMDVMConfig) { c.Station.DMRID = 0 },
		"no callsign":  func(c *Config, _ *MMDVMConfig) { c.Station.Callsign = "" },
	} {
		e, r, m := cwEngine(t, set)
		now := t0
		r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
		e.hatCWIDStep(now)
		r.set(rf.Activity{LastTX: now})
		for range 20 {
			now = now.Add(time.Minute)
			e.hatCWIDStep(now)
		}
		if len(m.ids()) != 0 {
			t.Errorf("%s: sent %v", name, m.ids())
		}
	}
}

// The CW ID is sent in the hat modes too: they transmit.
func TestHatCWIDInHatMode(t *testing.T) {
	e, r, m := cwEngine(t, func(_ *Config, mc *MMDVMConfig) { mc.HatMode, mc.ExperimentalModes = HatYSF, true })
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: t0})
	e.hatCWIDStep(t0)
	r.set(rf.Activity{LastTX: t0})
	if why := e.hatCWIDStep(t0.Add(DefaultIDEndQuiet)); why != idEnd || len(m.ids()) != 1 {
		t.Errorf("reason %q, sent %v", why, m.ids())
	}
}

// A refused send keeps the ID owed, and is tried again.
func TestHatCWIDRetriesWhenBusy(t *testing.T) {
	e, r, m := cwEngine(t, nil)
	now := t0
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: now})
	e.hatCWIDStep(now)
	r.set(rf.Activity{LastTX: now})
	now = now.Add(DefaultIDEndQuiet)
	m.cmu.Lock()
	m.err = mmdvm.ErrBusy
	m.cmu.Unlock()
	if why := e.hatCWIDStep(now); why != idNone || !e.hatID.t.owed {
		t.Fatalf("a refused ID: %q, owed %v", why, e.hatID.t.owed)
	}
	m.cmu.Lock()
	m.err = nil
	m.cmu.Unlock()
	if why := e.hatCWIDStep(now.Add(time.Second)); why != idEnd {
		t.Fatalf("reason %q, want end", why)
	}
}

// Config: default off, saved and loaded, and a change needs no modem restart.
func TestHatCWIDConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "node.json")
	c := quietConfig()
	c.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{RXFreqHz: 441000000}}
	c.Modes = nil
	c.Normalize()
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "cwId") {
		t.Errorf("cwId saved at its default:\n%s", b)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.Radio.MMDVM.CWID {
		t.Fatalf("loaded %+v", got.Station.Radio.MMDVM)
	}
	c.Station.Radio.MMDVM.CWID = true
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	got, err = LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Station.Radio.MMDVM.CWID || !got.Station.Radio.MMDVM.Resolved().CWID {
		t.Fatalf("round trip %+v", got.Station.Radio.MMDVM)
	}
	if got.Station.Radio.MMDVM.CWIDLevel != nil || got.Station.Radio.MMDVM.Resolved().CWIDLevel != 50 {
		t.Errorf("an old config without cwIdLevel must resolve to 50: %+v", got.Station.Radio.MMDVM)
	}
	a, b := got.Station.Radio.MMDVM.ResolvedFor(got.Station), (&MMDVMConfig{RXFreqHz: 441000000}).ResolvedFor(got.Station)
	if a.Equal(b) || !sameWiring(a, b) {
		t.Errorf("CWID: Equal %v, sameWiring %v; it applies live", a.Equal(b), sameWiring(a, b))
	}
}

// The engine runs the CW ID by itself once started: it notes the hat's
// transmission.
func TestHatCWIDRuns(t *testing.T) {
	e, r, _ := cwEngine(t, nil)
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * hatCWIDTick) // the first look: nothing before it counts
	r.set(rf.Activity{Sending: true, Busy: true, LastTX: time.Now()})
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		e.hatID.mu.Lock()
		owed := e.hatID.t.owed
		e.hatID.mu.Unlock()
		if owed {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the loop did not note the transmission")
		}
	}
}

// The CW ID level (percent, unset 50) round trips, is left out at its default,
// keeps an explicit 0, and a change is a modem setting: it reopens the modem.
func TestHatCWIDLevelConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	c := quietConfig()
	c.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{RXFreqHz: 441000000}}
	c.Modes = nil
	c.Normalize()
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "cwIdLevel") {
		t.Errorf("cwIdLevel saved at its default:\n%s", b)
	}
	for _, v := range []int{70, 0} {
		lv := v
		c.Station.Radio.MMDVM.CWIDLevel = &lv
		if err := SaveConfig(path, c); err != nil {
			t.Fatal(err)
		}
		got, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		m := got.Station.Radio.MMDVM
		if m.CWIDLevel == nil || *m.CWIDLevel != v || m.Resolved().CWIDLevel != v {
			t.Errorf("level %d round trip %+v", v, m)
		}
	}
	a := (&MMDVMConfig{RXFreqHz: 441000000, CWIDLevel: ip(70)}).Resolved()
	b := (&MMDVMConfig{RXFreqHz: 441000000}).Resolved()
	if a.Equal(b) || sameWiring(a, b) {
		t.Error("the CW ID level must differ in sameWiring")
	}
}

// The status ID follows the hat's CW ID on a hat, ignores the analog switch,
// and is the analog ID without one.
func TestHatIDStatus(t *testing.T) {
	for _, sw := range []bool{true, false} {
		for _, cw := range []bool{true, false} {
			e, r, _ := cwEngine(t, func(c *Config, mc *MMDVMConfig) { c.Station.ID.Enabled = &sw; mc.CWID = cw })
			if id := e.Status().ID; id.Kind != "cw-hat" || id.Enabled != cw || id.Owed {
				t.Errorf("switch %v cwId %v: %+v", sw, cw, id)
			}
			if !cw {
				continue
			}
			r.set(rf.Activity{Sending: true, Busy: true, LastTX: t0})
			e.hatCWIDStep(t0)
			if id := e.Status().ID; !id.Owed || id.Due.IsZero() {
				t.Errorf("switch %v: not owed after TX: %+v", sw, id)
			}
			r.set(rf.Activity{LastTX: t0})
			e.hatCWIDStep(t0.Add(time.Hour))
			if id := e.Status().ID; id.Owed || id.Last.IsZero() || id.Why == "" {
				t.Errorf("switch %v: after the ID: %+v", sw, id)
			}
		}
	}
	for _, sw := range []bool{true, false} {
		cfg := quietConfig()
		cfg.Station.ID.Enabled = &sw
		e, err := New(cfg, Options{Radio: radio.NewFake(), Now: time.Now})
		if err != nil {
			t.Fatal(err)
		}
		if id := e.Status().ID; id.Kind != "" || id.Enabled != sw {
			t.Errorf("no hat, switch %v: %+v", sw, id)
		}
		_ = e.Close()
	}
}
