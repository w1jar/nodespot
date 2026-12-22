package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// modemTXDelay is the transmit delay of a typical hotspot setup.
const modemTXDelay = 100 * time.Millisecond

// modemSettings are the driver settings for the mmdvm preset.
//
// With no receive frequency the driver only detects the modem: GET_VERSION
// and status polls.
//
// With a receive frequency but no transmit (no callsign or DMR ID, RF power 0,
// or the hold after a restore: m.TXOff says which) it is set up to receive in
// simplex and never transmits (RXOnly: SET_FREQ with RF power 0, simplex
// SET_CONFIG with the levels at 0, SET_MODE to the hat's mode, and a write
// filter that drops every transmit frame).
//
// Otherwise the modem is configured as the settings say (duplex by default)
// with the invert flags, levels, TX delay and RF power, and network calls are
// sent over the hat. D-Star, YSF, NXDN and P25 hats run simplex whatever the
// duplex setting (the driver sees to it). The transmit level is the deviation,
// and goes to the mode the hat runs: a level of 0 is a carrier with no voice.
func modemSettings(m node.MMDVMSettings, log *slog.Logger) mmdvm.Settings {
	rx, tx, receive := m.ModemFreq()
	transmit := receive && m.Transmits()
	s := mmdvm.Settings{
		Port: m.Device, Baud: m.Baud,
		Modem:        mmdvm.Config{Duplex: false, ColorCode: uint8(m.ColorCode)},
		Freq:         mmdvm.Freq{RX: rx, TX: tx, Power: 0},
		Hat:          m.HatByte(),
		VoiceLevelDb: m.VoiceLevelDb,
		CallGap:      time.Duration(m.CallGapMs) * time.Millisecond,
		RadioDelay:   time.Duration(m.RadioDelayMs) * time.Millisecond,
		MarkSlot:     mode.DefaultRadioSlot, // simplex: direct mode TS2 until a mode sets its slot
		P25NAC:       uint16(m.P25NAC),
		NXDNRAN:      m.NXDNRAN,
		AllowTX:      transmit,
		RXOnly:       receive && !transmit,
		DetectOnly:   !receive,
		Logger:       log,
	}
	if transmit {
		s.Modem = mmdvm.Config{Duplex: m.Duplex && s.Hat == mmdvm.ModeDMR, ColorCode: uint8(m.ColorCode), TXInvert: m.TXInvert,
			TXDelay: modemTXDelay, RXLevel: float64(m.RXLevel), CWIDLevel: float64(m.CWIDLevel)}
		level := float64(m.TXLevel)
		switch s.Hat {
		case mmdvm.ModeDStar:
			s.Modem.DStarLevel = level
		case mmdvm.ModeYSF:
			s.Modem.YSFLevel = level
		case mmdvm.ModeNXDN:
			s.Modem.NXDNLevel = level
		case mmdvm.ModeP25:
			s.Modem.P25Level = level
		default:
			s.Modem.DMRLevel = level
		}
		s.Freq.Power = float64(m.RFPower)
	}
	return s
}

// modemRunner is the MMDVM driver and its RF endpoint, run for the mmdvm
// preset in place of the sound-chip radio.
type modemRunner struct {
	d  *mmdvm.Driver
	ep *rf.Endpoint
	wg sync.WaitGroup
}

func startModem(ctx context.Context, cfg *node.Config, m node.MMDVMSettings, log *slog.Logger) *modemRunner {
	log = log.With("radio", "mmdvm")
	adv := cfg.Station.Advanced
	ms := modemSettings(m, log)
	ms.Callsign = cfg.Station.Callsign
	ms.TXTimeout = adv.TxTimeout() + node.ModemTXTimeoutMargin
	d := mmdvm.New(ms)
	codec := network.CodecAMBE
	switch m.HatMode {
	case node.HatP25:
		codec = network.CodecIMBE
	case node.HatDStar:
		codec = network.CodecDStar // passed through to a D-Star reflector, never decoded
	}
	ep := rf.New(d, rf.Config{Hang: adv.Hang(), TXTimeout: adv.TxTimeout(), ReceiveOnly: !ms.AllowTX, Codec: codec, Logger: log})
	ep.SetOutLevel(m.OutLevelDb)
	r := &modemRunner{d: d, ep: ep}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		if err := ep.Run(ctx); err != nil {
			log.Error("mmdvm", "err", err)
		}
	}()
	if ms.AllowTX {
		log.Info("mmdvm modem (transmits)", "mode", m.HatMode, "device", m.Device, "baud", m.Baud, "duplex", ms.Modem.Duplex, "rfPower", m.RFPower)
	} else if ms.RXOnly {
		log.Info("mmdvm modem (receive only, simplex)", "txOff", m.TXOff, "mode", m.HatMode, "device", m.Device, "baud", m.Baud, "duplexConfigured", m.Duplex)
	} else {
		log.Info("mmdvm modem (detect only: no receive frequency set)", "device", m.Device, "baud", m.Baud)
	}
	return r
}

// stop closes the modem and waits for the endpoint to return.
func (r *modemRunner) stop() {
	_ = r.d.Close()
	r.wg.Wait()
}
