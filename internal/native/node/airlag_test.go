package node

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
)

// The slot lag readout (a test readout) reaches the status and is refreshed
// while it shows something, then once more when it clears.
func TestAirLagReadout(t *testing.T) {
	lag := []radio.SlotLag{{Slot: 1, LagMs: 3200, PeakMs: 8600}}
	m := &testModem{st: radio.ModemStatus{Open: true, Lag: lag}}
	e := mmdvmEngine(t, m, nil)
	if got := e.Status().Radio.AirLag; !slices.Equal(got, lag) {
		t.Fatalf("status lag %+v", got)
	}
	ch, stop := e.Subscribe()
	defer stop()
	airs := func() int {
		n := 0
		for {
			select {
			case ev := <-ch:
				if ev.Kind == EventAir {
					n++
				}
			case <-time.After(50 * time.Millisecond):
				return n
			}
		}
	}
	e.lagTick()
	if n := airs(); n != 1 {
		t.Errorf("%d air events while the lag shows", n)
	}
	m.mu.Lock()
	m.st.Lag = nil
	m.mu.Unlock()
	e.lagTick()
	e.lagTick()
	if n := airs(); n != 1 {
		t.Errorf("%d air events after the lag cleared, want 1", n)
	}
	if e.Status().Radio.AirLag != nil {
		t.Error("a cleared lag still in the status")
	}
}

type timingModem struct {
	testModem
	mu         sync.Mutex
	gap, delay time.Duration
}

func (m *timingModem) SetAirTiming(gap, delay time.Duration) {
	m.mu.Lock()
	m.gap, m.delay = gap, delay
	m.mu.Unlock()
}

// The call gap and radio delay reach the modem from the config, defaults
// when unset.
func TestAirTimingApplied(t *testing.T) {
	m := &timingModem{}
	e := mmdvmEngine(t, m, nil)
	c := e.Config()
	c.Station.Radio.MMDVM = &MMDVMConfig{RXFreqHz: 441000000}
	e.applyModemTimers(c)
	m.mu.Lock()
	gap, delay := m.gap, m.delay
	m.mu.Unlock()
	if gap != 300*time.Millisecond || delay != 500*time.Millisecond {
		t.Errorf("defaults %v %v", gap, delay)
	}
	c.Station.Radio.MMDVM = &MMDVMConfig{RXFreqHz: 441000000, CallGapMs: ip(0), RadioDelayMs: ip(1250)}
	e.applyModemTimers(c)
	m.mu.Lock()
	gap, delay = m.gap, m.delay
	m.mu.Unlock()
	if gap != 0 || delay != 1250*time.Millisecond {
		t.Errorf("set %v %v", gap, delay)
	}
}
