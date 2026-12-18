package node

import (
	"fmt"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
)

// rfCallEnded handles an RF call the MMDVM hat finished receiving: its BER
// and loss go to its row in Last heard and one line in the log. A call the
// hat could not measure (a mode other than DMR) is left alone. Called from
// stepHat with hatMu.
func (e *Engine) rfCallEnded(c radio.RXCall, now time.Time) {
	if c.Quality == nil {
		return
	}
	q := *c.Quality
	who := strconv.FormatUint(uint64(c.Src), 10)
	if h, ok := e.heard.setRF(c.Src, c.Since, q); ok && h.Callsign != "" {
		who = h.Callsign
	}
	e.log.Info(rfCallLine(who, c, q))
	e.hub.publish(Event{Kind: EventRFQuality, At: now, Text: "call"})
}

// rfCallLine is the log line of an RF call: "RF call from N0CALL to TG 91:
// 4.2 s, BER 0.8 %, loss 0.0 %".
func rfCallLine(who string, c radio.RXCall, q radio.RFQuality) string {
	to := "TG " + strconv.FormatUint(uint64(c.Dst), 10)
	if c.Private {
		to = strconv.FormatUint(uint64(c.Dst), 10)
	}
	return fmt.Sprintf("RF call from %s to %s: %.1f s, BER %.1f %%, loss %.1f %%",
		who, to, c.End.Sub(c.Since).Seconds(), q.BER*100, q.Loss*100)
}
