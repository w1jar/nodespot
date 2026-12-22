package rf

import "time"

// Activity is what the endpoint's slots are doing, for the station ID the
// modem sends by itself (CW ID).
type Activity struct {
	// Sending is true while the endpoint transmits on the hat: a network call
	// or an announcement is on the air, or hangs on the slot.
	Sending bool
	// Busy is true unless every slot is idle: a call of either side, a call
	// being prebuffered or held, a hang, or the notice guard after the
	// radio's own call. A CW ID is never started while Busy.
	Busy bool
	// LastTX is when the endpoint last started a transmission (zero: never).
	// A short one that began and ended between two reads still shows here.
	LastTX time.Time
}

// Activity reports what the slots do now. It never blocks on the radio.
func (e *Endpoint) Activity() Activity {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.cfg.Now()
	a := Activity{LastTX: e.txAt}
	for _, s := range e.slots {
		if s.state != StateIdle || s.annCall != 0 || s.wx.token != 0 || !s.holdUntil.IsZero() || now.Before(s.quietUntil) {
			a.Busy = true
		}
		if s.state == StateNet || s.state == StateHang && !s.hangRF || s.annCall != 0 || s.wx.air {
			a.Sending = true
		}
	}
	return a
}
