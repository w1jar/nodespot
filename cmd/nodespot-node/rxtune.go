package main

import (
	"log/slog"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/calib"
)

// startRXTuner opens the hat for the receive tuner in the mode it runs,
// receive only, RF power 0 (the session forces it too), and starts the
// automatic search.
func startRXTuner(ms node.MMDVMSettings, log *slog.Logger) *calib.Tuner {
	log = log.With("radio", "mmdvm", "tuner", true)
	m := ms
	m.TXOff = node.TXOffHold
	freq := func(off int) mmdvm.Freq {
		rx, tx, _ := m.WithRXOffset(off).ModemFreq()
		return mmdvm.Freq{RX: rx, TX: tx}
	}
	saved := m.RXOffset()
	s := calib.NewSession(modemSettings(m, log), freq, ms.Rules(), saved)
	return calib.NewTuner(s, m.HatMode, s.Mode().Auto(saved, log.Info), 20*time.Second)
}
