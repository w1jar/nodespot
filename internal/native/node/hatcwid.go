package node

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The hat's CW ID. A hat transmits through the modem, so the audio ID of a
// sound-chip radio never runs for it. With MMDVMConfig.CWID on, the modem
// sends the callsign in Morse itself (SEND_CWID) on the rules of the audio ID
// (idTimer): an ID is owed once the hat transmits anything, it goes out within
// the station's ID interval, and once more when the activity ends. A CW ID
// cannot ride the hang of a call, so it only ever starts in a quiet moment:
// the endpoint has no call on either side (and no hang), and the modem is idle
// (mmdvm.Driver.CWIDIdle). One owed past its deadline waits for that moment;
// a call that arrives while the CW ID plays waits for it in the driver.

// hatCWIDTick is how often the hat's CW ID is looked at. It must be shorter
// than the shortest transmission the endpoint counts (see rf.Activity.LastTX
// for those it could miss).
const hatCWIDTick = 500 * time.Millisecond

// cwidModem is the modem's CW ID (*mmdvm.Driver).
type cwidModem interface {
	SendCWID(call string) error
	CWIDIdle() bool
}

// cwidActivity is what the endpoint says of its slots (*rf.Endpoint).
type cwidActivity interface {
	Activity() rf.Activity
}

// hatCWID is the hat's ID timer.
type hatCWID struct {
	mu     sync.Mutex
	t      idTimer
	init   bool
	seenTX time.Time // the last rf.Activity.LastTX taken
	errAt  time.Time // the last failure logged
}

// cwidCallsign is the callsign as the modem sends it: uppercase, A to Z, 0 to
// 9 and '/' only.
func cwidCallsign(call string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(call) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '/' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// hatCWIDParams are the CW ID's settings and the callsign it sends. It is on
// when the setting is, and the running modem transmits at all (frequencies
// set, RF power above 0, no restore hold, a hat mode that transmits).
func (e *Engine) hatCWIDParams() (idParams, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.cfg.Station
	call := cwidCallsign(st.Callsign)
	mc := st.Radio.MMDVM.Resolved()
	return idParams{
		on:       mc.CWID && e.o.Modem != nil && e.o.ModemConfig.Transmits() && call != "",
		interval: st.ID.Interval(),
		tail:     st.ID.TailWindow(),
		endQuiet: st.ID.EndQuiet(),
	}, call
}

// startHatCWID runs the hat's CW ID until the engine stops.
func (e *Engine) startHatCWID() {
	if _, ok := e.o.Modem.(cwidModem); !ok {
		return
	}
	if _, ok := e.o.RF.(cwidActivity); !ok {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		t := time.NewTicker(hatCWIDTick)
		defer t.Stop()
		for {
			select {
			case <-e.ctx.Done():
				return
			case <-t.C:
				e.hatCWIDStep(e.now())
			}
		}
	}()
}

// hatCWIDStep notes what the hat did and sends the CW ID when it is due. It
// returns why one was sent ("" when none was).
func (e *Engine) hatCWIDStep(now time.Time) idReason {
	m, ok := e.o.Modem.(cwidModem)
	if !ok {
		return idNone
	}
	ra, ok := e.o.RF.(cwidActivity)
	if !ok {
		return idNone
	}
	p, call := e.hatCWIDParams()
	h := &e.hatID
	h.mu.Lock()
	defer h.mu.Unlock()
	a := ra.Activity()
	if !p.on {
		h.t, h.init = idTimer{}, false // off: nothing is owed, and turning it on starts afresh
		return idNone
	}
	if !h.init { // what the hat did before the CW ID was on does not count
		h.init, h.seenTX = true, a.LastTX
	}
	if a.Sending || a.LastTX.After(h.seenTX) {
		h.seenTX = a.LastTX
		h.t.transmitted(now, p)
	}
	why := h.t.dueIdle(now, p, a.Busy || !m.CWIDIdle())
	if why == idNone {
		return idNone
	}
	if err := m.SendCWID(call); err != nil {
		if !errors.Is(err, mmdvm.ErrBusy) && now.Sub(h.errAt) > time.Minute { // busy: try again next tick
			h.errAt = now
			e.log.Warn("mmdvm: CW ID not sent", "err", err)
		}
		return idNone
	}
	h.t.sent(now, why)
	e.log.Info("mmdvm: CW ID sent", "reason", string(why), "callsign", call)
	e.hub.publish(Event{Kind: EventID, At: now, Text: string(why)})
	return why
}
