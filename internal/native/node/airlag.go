package node

import (
	"slices"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
)

// The slot lag readout of a DMR hat (TEST READOUT, to be removed once the
// field tests are done): how far the audio on each slot's air is behind the
// network, and its ten-minute peak, from the modem's status
// (radio.ModemStatus.Lag). To remove it, delete this file and airlag_test.go,
// RadioStatus.AirLag and the airLag and lagTick calls (ops.go, air.go), and
// the driver's part (internal/native/radio/mmdvm/lag.go says what).

// airLag is the modem's slot lag readout, nil without one.
func (e *Engine) airLag() []radio.SlotLag {
	if e.o.Modem == nil {
		return nil
	}
	return e.o.Modem.Status().Lag
}

// lagTick refreshes the status (EventAir, at most once a second: it is
// called from the air view's one-second tick) while the lag readout shows
// something, and once more when it clears.
func (e *Engine) lagTick() {
	lag := e.airLag()
	e.hatMu.Lock()
	changed := len(lag) > 0 || !slices.Equal(lag, e.lagShown)
	e.lagShown = lag
	e.hatMu.Unlock()
	if changed {
		e.hub.publish(Event{Kind: EventAir, At: time.Now()})
	}
}
