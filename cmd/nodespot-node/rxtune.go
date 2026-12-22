package main

import (
	"log/slog"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/calib"
)

// startRXTuner opens the hat for the receive tuner: DMR, receive only, RF
// power 0 (the session forces it too), and starts the automatic search
// around the saved offset.
func startRXTuner(ms node.MMDVMSettings, log *slog.Logger) *calib.Tuner {
	log = log.With("radio", "mmdvm", "tuner", true)
	m := ms
	m.TXOff = node.TXOffHold
	m.HatMode = node.HatDMR // only DMR has the bursts the tuner counts
	freq := func(off int) mmdvm.Freq {
		c := m // DMR: the offset being tried, not the NXDN one
		c.RXOffsetHz = off
		rx, tx, _ := c.ModemFreq()
		return mmdvm.Freq{RX: rx, TX: tx}
	}
	s := calib.NewSession(modemSettings(m, log), freq, ms.Rules(), ms.RXOffsetHz)
	return calib.NewTuner(s, calib.AutoOptions{Saved: ms.RXOffsetHz, Log: log.Info}, 20*time.Second)
}
