package node

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// MMDVM defaults.
const (
	DefaultMMDVMDevice = "/dev/serial0"
	// DefaultMMDVMDevicePi5 is the default on a Raspberry Pi 5, where serial0
	// is the debug UART and the header's UART is ttyAMA0.
	DefaultMMDVMDevicePi5 = "/dev/ttyAMA0"
	DefaultMMDVMBaud      = 115200
	DefaultMMDVMColorCode = 1
	// MinVoiceLevelDb is the lowest radio volume (voiceLevelDb).
	MinVoiceLevelDb = -24
	// MinLevelerTargetDb, MaxLevelerTargetDb and DefaultLevelerTargetDb
	// bound the hat leveler's target loudness (levelerTargetDb), in dBov,
	// in 1 dB steps. The default is the level the DMR radio level check
	// judges the radio's own transmissions against (HatCheckTargetDb), but
	// the two are separate settings: the check's target never moves.
	MinLevelerTargetDb     = -44
	MaxLevelerTargetDb     = -30
	DefaultLevelerTargetDb = -38
	// DefaultMMDVMRFPower, DefaultMMDVMLevel and the TX invert default are
	// what a typical hotspot setup uses (RFLevel 100, RX and TX levels 50,
	// TXInvert on). They apply only where the setting is unset.
	DefaultMMDVMRFPower = 100
	DefaultMMDVMLevel   = 50
	// MaxMMDVMOffsetHz bounds the RX and TX trim offsets.
	MaxMMDVMOffsetHz = 100000
	// MinMMDVMFreqHz and MaxMMDVMFreqHz are a sanity range, not a band
	// plan: a frequency outside it is a typing mistake.
	MinMMDVMFreqHz = 100000000
	MaxMMDVMFreqHz = 1000000000
	// MaxGPIO is the largest Linux GPIO line number accepted for the
	// modem reset pin.
	MaxGPIO = 1023
	// DefaultCallGapMs is the idle gap left on a slot between back-to-back
	// network calls (callGapMs), 0 to MaxCallGapMs in AirStepMs steps.
	DefaultCallGapMs = 300
	MaxCallGapMs     = 2000
	// DefaultRadioDelayMs is how long a radio takes to play the audio it
	// receives (radioDelayMs), 0 to MaxRadioDelayMs in AirStepMs steps.
	DefaultRadioDelayMs = 500
	MaxRadioDelayMs     = 3000
	AirStepMs           = 50
)

// Hat modes: the mode the modem runs besides (instead of) DMR. HatDStar is
// experimental: it needs ExperimentalModes, without which it is refused on
// save, and a config that has it is read as DMR (LoadConfig).
const (
	HatDMR   = "dmr"
	HatDStar = "dstar"
	HatYSF   = "ysf"
	HatNXDN  = "nxdn"
	HatP25   = "p25"
)

// HatModes are the accepted hatMode values.
var HatModes = []string{HatDMR, HatYSF, HatNXDN, HatP25, HatDStar}

// MMDVMBauds are the UART speeds MMDVM boards use.
var MMDVMBauds = []int{38400, 57600, 115200, 230400, 460800}

// MMDVMConfig is the MMDVM modem, used when the radio preset is "mmdvm".
// Unset values take the defaults above. Frequencies are in Hz; 0 is unset.
type MMDVMConfig struct {
	// Device is the serial port (default /dev/serial0), Baud its speed
	// (default 115200).
	Device string `json:"device,omitempty"`
	Baud   int    `json:"baud,omitempty"`
	// Duplex runs both DMR slots (default on, for a dual hat).
	Duplex *bool `json:"duplex,omitempty"`
	// Split runs a different mode on each timeslot of a duplex DMR hat: TS1
	// one mode, TS2 another, each network logged in as a simplex hotspot
	// (default off: one mode on both slots). It has no effect unless the
	// hat is duplex and runs DMR.
	Split bool `json:"split,omitempty"`
	// RXFreqHz and TXFreqHz are the receive and transmit frequencies. The
	// offsets of the hat modes below (DMRRXOffsetHz and so on) trim the
	// receive one; the hat transmits exactly on the transmit one.
	RXFreqHz uint32 `json:"rxFreqHz,omitempty"`
	TXFreqHz uint32 `json:"txFreqHz,omitempty"`
	// RFPower is the transmit level in percent, 0 to 100 (unset: 100, as a
	// typical hotspot setup). It is sent to the hat only while Allow
	// transmit is on; a receive-only modem always gets 0.
	RFPower *int `json:"rfPower,omitempty"`
	// TXInvert inverts the modem's transmit signal (unset: on). RXLevel and
	// TXLevel are the receive and transmit levels in percent, 0 to 100 (unset:
	// 50). TXLevel is the deviation, not the power, in whichever mode the
	// hat runs: 50 is the firmware's nominal deviation for each.
	TXInvert *bool `json:"txInvert,omitempty"`
	RXLevel  *int  `json:"rxLevel,omitempty"`
	TXLevel  *int  `json:"txLevel,omitempty"`
	// ColorCode is the DMR color code, 0 to 15 (default 1).
	ColorCode *int `json:"colorCode,omitempty"`
	// VoiceLevelDb lowers the DMR or P25 calls the hat transmits, in dB, -24
	// to 0 (default 0: as received). It is applied live.
	VoiceLevelDb *int `json:"voiceLevelDb,omitempty"`
	// OutLevelDb shifts the radio's own AMBE+2 voice on its way to a DMR
	// network, YSF, NXDN or the Parrot by a fixed amount, in dB, -12 to +6 in
	// 0.5 steps (default 0: frames untouched). The Bridge and the transcoded
	// modes are not changed. It is applied live, from the next transmission.
	OutLevelDb *float64 `json:"outLevelDb,omitempty"`
	// LevelerOn evens out the incoming DMR network calls sent to the hat:
	// each is measured over its first second of speech, then raised
	// (at most 6 dB, after about two seconds) or lowered toward the fixed
	// target of the level check, and kept adjusting during the call (unset:
	// on; a call that reads below -50 dBov is never raised). It is applied
	// live, from the next call.
	LevelerOn *bool `json:"levelerOn,omitempty"`
	// LevelerMemoryOn makes the leveler remember each station's level (by
	// its DMR ID, in memory only) and level a station heard before from its
	// first frame (unset: on). It only matters with the leveler on, and is
	// applied live, from the next call.
	LevelerMemoryOn *bool `json:"levelerMemoryOn,omitempty"`
	// LevelerTargetDb is the leveler's target loudness, in dBov, -44 to -30
	// in 1 dB steps (unset: -38, omitted from node.json at the default). A
	// higher target makes every network call louder on the radio: quiet
	// stations get more boost (still at most +6 dB) and loud ones are
	// limited harder. It is applied live, from the next poll of the call
	// on the air. It does not change the DMR radio level check, which
	// always judges the radio's own transmissions against -38 dBov.
	LevelerTargetDb *int `json:"levelerTargetDb,omitempty"`
	// CallGapMs is the idle gap, in ms, the hat leaves on a slot between a
	// network call and the next one queued directly behind it, 0 to 2000 in
	// steps of 50 (unset: 300). Some radios keep the previous caller on
	// screen without it. RadioDelayMs is how long the radio takes to play
	// the audio it receives, 0 to 3000 in steps of 50 (unset: 500): "now
	// calling" clears that long after the hat's buffer has played out. Both
	// are applied live, without reopening the modem.
	CallGapMs    *int `json:"callGapMs,omitempty"`
	RadioDelayMs *int `json:"radioDelayMs,omitempty"`
	// CWID makes the modem send the station callsign in Morse by itself (SEND_CWID):
	// within the ID interval after the hat transmits (the station's ID interval,
	// default 10 minutes), in a quiet moment, and once more when the activity
	// ends. Off by default. It is independent of the station's ID switch (the
	// ID of a sound-chip radio), and is applied live. It does nothing unless
	// the hat transmits.
	CWID bool `json:"cwId,omitempty"`
	// CWIDLevel is the Morse tone's level in percent, 0 to 100 (unset: 50), the
	// modem's CW ID TX level. It is part of the modem's
	// settings, so a change reopens the modem.
	CWIDLevel *int `json:"cwIdLevel,omitempty"`
	// TXHold pauses transmit after a backup is restored (or a hotspot
	// import): the node listens only until the owner checks the settings
	// and saves them in Settings > Radio, which clears it. The web form
	// never sends it, so a save from the Channel card drops it.
	TXHold bool `json:"txHold,omitempty"`
	// ResetGPIO is the GPIO line that resets the modem, if it is wired.
	ResetGPIO *int `json:"resetGpio,omitempty"`
	// HatMode is the mode the modem runs: "dmr" (default), or "ysf",
	// "nxdn", "p25" or "dstar". A hat runs one of them in simplex.
	HatMode string `json:"hatMode,omitempty"`
	// ExperimentalModes is the Experimental modes setting. The D-Star hat
	// mode needs it: it has been tried with one radio only.
	ExperimentalModes bool `json:"experimentalModes,omitempty"`
	// P25NAC is the P25 network access code, 0 to 4095 (default 659, hex
	// 293). NXDNRAN is the NXDN radio access number, 0 to 63 (default 0).
	P25NAC  *int `json:"p25Nac,omitempty"`
	NXDNRAN *int `json:"nxdnRan,omitempty"`
	// The receive offset of each hat mode, used while the hat runs it
	// (unset: 0). A radio can be off frequency by another amount in each
	// mode, and NXDN tolerates the least. The receive tuner and calibrate
	// measure the mode the hat runs (SetRXOffset).
	DMRRXOffsetHz   *int `json:"dmrRxOffsetHz,omitempty"`
	YSFRXOffsetHz   *int `json:"ysfRxOffsetHz,omitempty"`
	DStarRXOffsetHz *int `json:"dstarRxOffsetHz,omitempty"`
	NXDNRXOffsetHz  *int `json:"nxdnRxOffsetHz,omitempty"`
	P25RXOffsetHz   *int `json:"p25RxOffsetHz,omitempty"`
	// LegacySlot1 and LegacySlot2 only let a config saved by a development
	// build (which had per-slot destinations, since removed) load: the keys
	// slot1 and slot2 are read, ignored and dropped by Normalize.
	LegacySlot1 json.RawMessage `json:"slot1,omitempty"`
	LegacySlot2 json.RawMessage `json:"slot2,omitempty"`
}

// MMDVMSettings is an MMDVMConfig with the defaults filled in.
type MMDVMSettings struct {
	Device string `json:"device"`
	Baud   int    `json:"baud"`
	Duplex bool   `json:"duplex"`
	// Split is MMDVMConfig.Split, set only on a duplex DMR hat.
	Split     bool   `json:"split,omitempty"`
	RXFreqHz  uint32 `json:"rxFreqHz"`
	TXFreqHz  uint32 `json:"txFreqHz"`
	RFPower   int    `json:"rfPower"`
	ColorCode int    `json:"colorCode"`
	// TXHold is MMDVMConfig.TXHold. TXOff is why the hat does not transmit
	// ("" when it does), one of the TXOff constants; Resolved sets it for a
	// station with no callsign, ResolvedFor for the station given.
	TXHold   bool   `json:"txHold,omitempty"`
	TXOff    string `json:"txOff,omitempty"`
	TXInvert bool   `json:"txInvert"`
	RXLevel  int    `json:"rxLevel"`
	TXLevel  int    `json:"txLevel"`
	// VoiceLevelDb is the radio volume of a DMR or P25 hat, -24 to 0 dB.
	VoiceLevelDb int `json:"voiceLevelDb"`
	// OutLevelDb is the outgoing level of the radio's own calls, -12 to +6 dB
	// in 0.5 steps (see MMDVMConfig).
	OutLevelDb float64 `json:"outLevelDb"`
	// LevelerOn is the DMR leveler of the level check (see MMDVMConfig).
	LevelerOn bool `json:"levelerOn"`
	// LevelerMemoryOn is the leveler's station memory (see MMDVMConfig).
	LevelerMemoryOn bool `json:"levelerMemoryOn"`
	// LevelerTargetDb is the leveler's target loudness, -44 to -30 dBov
	// (see MMDVMConfig).
	LevelerTargetDb int `json:"levelerTargetDb"`
	// CallGapMs and RadioDelayMs are the gap between back-to-back calls and
	// the radio's playout delay (see MMDVMConfig).
	CallGapMs    int `json:"callGapMs"`
	RadioDelayMs int `json:"radioDelayMs"`
	// CWID is the hat's CW ID (see MMDVMConfig).
	CWID bool `json:"cwId"`
	// CWIDLevel is the CW ID's level in percent (see MMDVMConfig).
	CWIDLevel int  `json:"cwIdLevel"`
	ResetGPIO *int `json:"resetGpio,omitempty"`
	// HatMode is "dmr", "ysf", "nxdn", "p25" or "dstar".
	HatMode           string `json:"hatMode"`
	ExperimentalModes bool   `json:"experimentalModes"`
	P25NAC            int    `json:"p25Nac"`
	NXDNRAN           int    `json:"nxdnRan"`
	// The receive offset of each hat mode; RXOffset gives the one in use.
	DMRRXOffsetHz   int `json:"dmrRxOffsetHz"`
	YSFRXOffsetHz   int `json:"ysfRxOffsetHz"`
	DStarRXOffsetHz int `json:"dstarRxOffsetHz"`
	NXDNRXOffsetHz  int `json:"nxdnRxOffsetHz"`
	P25RXOffsetHz   int `json:"p25RxOffsetHz"`
}

// defaultMMDVMDevice is the serial port used when none is set: /dev/serial0,
// or /dev/ttyAMA0 on a Pi 5.
func defaultMMDVMDevice() string {
	if radio.IsPi5("") {
		return DefaultMMDVMDevicePi5
	}
	return DefaultMMDVMDevice
}

// UnmarshalJSON reads the MMDVM settings strictly (an unknown key is an
// error, as everywhere in the config), except for the removed receive offset
// for every mode (rxOffsetHz, up to 1.7), which each mode without an offset of
// its own takes, and the removed keys it ignores: the transmit offset
// (txOffsetHz), the call recorder (recordCalls, recordMaxMb, recordDays) and
// the Allow transmit switch (allowTx). A node.json or a saved station that
// still has them loads, and they are dropped at the next save.
func (m *MMDVMConfig) UnmarshalJSON(b []byte) error {
	type plain MMDVMConfig // no methods: no recursion
	var v struct {
		plain
		RXOffsetHz  int             `json:"rxOffsetHz"`  // removed: see above
		TXOffsetHz  json.RawMessage `json:"txOffsetHz"`  // removed: the hat transmits on the transmit frequency
		RecordCalls json.RawMessage `json:"recordCalls"` // removed
		RecordMaxMB json.RawMessage `json:"recordMaxMb"` // removed
		RecordDays  json.RawMessage `json:"recordDays"`  // removed
		AllowTX     json.RawMessage `json:"allowTx"`     // removed: a hat with the frequencies set transmits (see TXOff)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*m = MMDVMConfig(v.plain)
	if v.RXOffsetHz != 0 {
		for _, p := range []**int{&m.DMRRXOffsetHz, &m.YSFRXOffsetHz, &m.NXDNRXOffsetHz, &m.P25RXOffsetHz, &m.DStarRXOffsetHz} {
			if *p == nil {
				off := v.RXOffsetHz // a copy each: a mode's offset is changed on its own
				*p = &off
			}
		}
	}
	return nil
}

// Resolved fills in the defaults. A nil config is all defaults.
func (m *MMDVMConfig) Resolved() MMDVMSettings {
	s := MMDVMSettings{Device: defaultMMDVMDevice(), Baud: DefaultMMDVMBaud, Duplex: true, ColorCode: DefaultMMDVMColorCode,
		RFPower: DefaultMMDVMRFPower, TXInvert: true, LevelerOn: true, LevelerMemoryOn: true, LevelerTargetDb: DefaultLevelerTargetDb, RXLevel: DefaultMMDVMLevel, TXLevel: DefaultMMDVMLevel, CWIDLevel: DefaultMMDVMLevel,
		HatMode: HatDMR, P25NAC: DefaultP25NAC,
		CallGapMs: DefaultCallGapMs, RadioDelayMs: DefaultRadioDelayMs}
	if m == nil {
		s.TXOff = s.txOff("", 0)
		return s
	}
	if m.Device != "" {
		s.Device = m.Device
	}
	if m.Baud != 0 {
		s.Baud = m.Baud
	}
	s.Duplex = on(m.Duplex, true)
	s.RXFreqHz, s.TXFreqHz = m.RXFreqHz, m.TXFreqHz
	if m.RFPower != nil {
		s.RFPower = *m.RFPower
	}
	if m.ColorCode != nil {
		s.ColorCode = *m.ColorCode
	}
	s.TXHold = m.TXHold
	s.CWID = m.CWID
	s.TXInvert = on(m.TXInvert, true)
	if m.RXLevel != nil {
		s.RXLevel = *m.RXLevel
	}
	if m.TXLevel != nil {
		s.TXLevel = *m.TXLevel
	}
	if m.CWIDLevel != nil {
		s.CWIDLevel = *m.CWIDLevel
	}
	if m.VoiceLevelDb != nil {
		s.VoiceLevelDb = *m.VoiceLevelDb
	}
	if m.OutLevelDb != nil {
		s.OutLevelDb = rf.ClampOutLevel(*m.OutLevelDb)
	}
	s.LevelerOn = on(m.LevelerOn, true)
	s.LevelerMemoryOn = on(m.LevelerMemoryOn, true)
	if m.LevelerTargetDb != nil {
		s.LevelerTargetDb = min(max(*m.LevelerTargetDb, MinLevelerTargetDb), MaxLevelerTargetDb)
	}
	if m.CallGapMs != nil {
		s.CallGapMs = min(max(*m.CallGapMs, 0), MaxCallGapMs)
	}
	if m.RadioDelayMs != nil {
		s.RadioDelayMs = min(max(*m.RadioDelayMs, 0), MaxRadioDelayMs)
	}
	s.ExperimentalModes = m.ExperimentalModes
	if m.P25NAC != nil {
		s.P25NAC = *m.P25NAC
	}
	if m.NXDNRAN != nil {
		s.NXDNRAN = *m.NXDNRAN
	}
	own := func(p *int) int {
		if p != nil {
			return *p
		}
		return 0
	}
	s.DMRRXOffsetHz, s.YSFRXOffsetHz = own(m.DMRRXOffsetHz), own(m.YSFRXOffsetHz)
	s.NXDNRXOffsetHz, s.P25RXOffsetHz = own(m.NXDNRXOffsetHz), own(m.P25RXOffsetHz)
	s.DStarRXOffsetHz = own(m.DStarRXOffsetHz)
	if validHat(m.HatMode) && m.HatMode != "" {
		s.HatMode = m.HatMode
	}
	if m.ResetGPIO != nil {
		v := *m.ResetGPIO
		s.ResetGPIO = &v
	}
	s.Split = m.Split && s.Duplex && s.HatMode == HatDMR
	s.TXOff = s.txOff("", 0)
	return s
}

// The reasons the hat does not transmit (MMDVMSettings.TXOff).
const (
	TXOffNoFreq   = "nofreq" // no receive frequency (or one the modem would refuse)
	TXOffCallsign = "nocallsign"
	TXOffDMRID    = "nodmrid"
	TXOffHold     = "restore" // paused after a restore or import, until Save
	TXOffPower0   = "power0"  // RF power 0 means listen only
)

// txOff is why a hat with these settings, for a station with this callsign
// and DMR ID, does not transmit; "" when it does. A hat, in any mode,
// transmits once the callsign, DMR ID and frequencies are set, the frequencies
// pass the modem's rules, the RF power is above 0 and no restore hold is on.
func (s MMDVMSettings) txOff(callsign string, dmrID uint32) string {
	switch {
	case s.RXFreqHz == 0 || s.CheckFreq() != nil:
		return TXOffNoFreq
	case callsign == "":
		return TXOffCallsign
	case dmrID == 0:
		return TXOffDMRID
	case s.TXHold:
		return TXOffHold
	case s.RFPower <= 0:
		return TXOffPower0
	}
	return ""
}

// Transmits is true when the hat sends network calls over RF.
func (s MMDVMSettings) Transmits() bool { return s.TXOff == "" }

// ResolvedFor is Resolved for the station that owns the modem: TXOff says
// whether its callsign and DMR ID let the hat transmit.
func (m *MMDVMConfig) ResolvedFor(st Station) MMDVMSettings {
	s := m.Resolved()
	s.TXOff = s.txOff(st.Callsign, st.DMRID)
	return s
}

func validHat(h string) bool {
	if h == "" {
		return true
	}
	for _, v := range HatModes {
		if v == h {
			return true
		}
	}
	return false
}

// DefaultP25NAC is the P25 network access code used when none is set.
const DefaultP25NAC = 0x293

// HatByte is the modem mode of the hat mode.
func (s MMDVMSettings) HatByte() byte {
	switch s.HatMode {
	case HatDStar:
		return mmdvm.ModeDStar
	case HatYSF:
		return mmdvm.ModeYSF
	case HatNXDN:
		return mmdvm.ModeNXDN
	case HatP25:
		return mmdvm.ModeP25
	}
	return mmdvm.ModeDMR
}

// RFFrames says what RF voice frames the modem carries, for the notes.
func (s MMDVMSettings) RFFrames() string {
	switch s.HatMode {
	case HatDStar:
		return "D-Star (AMBE)"
	case HatYSF:
		return "YSF DN (AMBE+2)"
	case HatNXDN:
		return "NXDN (AMBE+2)"
	case HatP25:
		return "P25 (IMBE)"
	}
	return "DMR AMBE"
}

// RXOffset is the receive offset of the mode the hat runs.
func (s MMDVMSettings) RXOffset() int {
	switch s.HatMode {
	case HatYSF:
		return s.YSFRXOffsetHz
	case HatNXDN:
		return s.NXDNRXOffsetHz
	case HatP25:
		return s.P25RXOffsetHz
	case HatDStar:
		return s.DStarRXOffsetHz
	}
	return s.DMRRXOffsetHz
}

// WithRXOffset returns s with another receive offset for the mode the hat
// runs.
func (s MMDVMSettings) WithRXOffset(off int) MMDVMSettings {
	switch s.HatMode {
	case HatYSF:
		s.YSFRXOffsetHz = off
	case HatNXDN:
		s.NXDNRXOffsetHz = off
	case HatP25:
		s.P25RXOffsetHz = off
	case HatDStar:
		s.DStarRXOffsetHz = off
	default:
		s.DMRRXOffsetHz = off
	}
	return s
}

// SetRXOffset saves an offset measured in a hat mode (the receive tuner and
// calibrate) as that mode's own and returns the one it had.
func (m *MMDVMConfig) SetRXOffset(hat string, off int) (old int, err error) {
	var p **int
	switch hat {
	case HatDMR:
		p = &m.DMRRXOffsetHz
	case HatYSF:
		p = &m.YSFRXOffsetHz
	case HatNXDN:
		p = &m.NXDNRXOffsetHz
	case HatP25:
		p = &m.P25RXOffsetHz
	case HatDStar:
		p = &m.DStarRXOffsetHz
	default:
		return 0, fmt.Errorf("MMDVM: hat mode %q has no receive offset", hat)
	}
	if *p != nil {
		old = **p
	}
	*p = &off
	return old, nil
}

// ModemFreq is what the node sends the modem in SET_FREQ: the receive
// frequency and the transmit frequency (the receive one when no transmit
// frequency is set). The receive one has the trim offset of the hat mode (see
// RXOffset). receive is false when no receive frequency is
// set: the node then only detects the modem.
func (s MMDVMSettings) ModemFreq() (rx, tx uint32, receive bool) {
	if s.RXFreqHz == 0 {
		return 0, 0, false
	}
	t := s.TXFreqHz
	if t == 0 {
		t = s.RXFreqHz
	}
	return uint32(int64(s.RXFreqHz) + int64(s.RXOffset())), t, true
}

// Rules are the SET_FREQ rules of this board setting: a duplex setting
// (the default, for a dual-chip hat) takes UHF only. A dual-chip hat set to
// simplex is still refused below 420 MHz by the modem itself, which the
// modem status then shows.
func (s MMDVMSettings) Rules() mmdvm.FreqRules { return mmdvm.FreqRules{UHFOnly: s.Duplex} }

// CheckFreq reports why the modem would refuse these frequencies, or nil.
// The same rules are in web/src/lib/mmdvm.ts.
func (s MMDVMSettings) CheckFreq() error {
	rx, tx, ok := s.ModemFreq()
	if !ok {
		return nil
	}
	return mmdvm.CheckFreq(rx, tx, s.Rules())
}

// Equal reports whether two resolved settings are the same.
func (s MMDVMSettings) Equal(o MMDVMSettings) bool {
	g := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	a, b := s, o
	a.ResetGPIO, b.ResetGPIO = nil, nil
	return a == b && g(s.ResetGPIO) == g(o.ResetGPIO)
}

// validate reports the problems with m.
func (m *MMDVMConfig) validate() []error {
	if m == nil {
		return nil
	}
	var errs []error
	if m.Device != "" && (!filepath.IsAbs(m.Device) || filepath.Clean(m.Device) != m.Device ||
		filepath.Dir(m.Device) != "/dev") {
		errs = append(errs, fmt.Errorf("MMDVM: serial port %q must be a device in /dev, such as %s", m.Device, DefaultMMDVMDevice))
	}
	if m.Baud != 0 {
		ok := false
		for _, b := range MMDVMBauds {
			ok = ok || b == m.Baud
		}
		if !ok {
			errs = append(errs, fmt.Errorf("MMDVM: baud %d is not one of %v", m.Baud, MMDVMBauds))
		}
	}
	for name, f := range map[string]uint32{"receive": m.RXFreqHz, "transmit": m.TXFreqHz} {
		if f != 0 && (f < MinMMDVMFreqHz || f > MaxMMDVMFreqHz) {
			errs = append(errs, fmt.Errorf("MMDVM: %s frequency %d Hz must be 100 to 1000 MHz", name, f))
		}
	}
	for _, o := range []struct {
		mode string
		v    *int
	}{{"DMR", m.DMRRXOffsetHz}, {"YSF", m.YSFRXOffsetHz}, {"NXDN", m.NXDNRXOffsetHz}, {"P25", m.P25RXOffsetHz}, {"D-Star", m.DStarRXOffsetHz}} {
		if o.v != nil && (*o.v < -MaxMMDVMOffsetHz || *o.v > MaxMMDVMOffsetHz) {
			errs = append(errs, fmt.Errorf("MMDVM: %s receive offset must be -%d to %d Hz", o.mode, MaxMMDVMOffsetHz, MaxMMDVMOffsetHz))
		}
	}
	if res := m.Resolved(); len(errs) == 0 {
		if err := res.CheckFreq(); err != nil {
			errs = append(errs, fmt.Errorf("MMDVM: %w", err))
		}
	}
	if m.RFPower != nil && (*m.RFPower < 0 || *m.RFPower > 100) {
		errs = append(errs, errors.New("MMDVM: RF power must be 0 to 100%"))
	}
	for name, v := range map[string]*int{"receive level": m.RXLevel, "transmit level": m.TXLevel, "CW ID level": m.CWIDLevel} {
		if v != nil && (*v < 0 || *v > 100) {
			errs = append(errs, fmt.Errorf("MMDVM: %s must be 0 to 100%%", name))
		}
	}
	if m.ColorCode != nil && (*m.ColorCode < 0 || *m.ColorCode > 15) {
		errs = append(errs, errors.New("MMDVM: color code must be 0 to 15"))
	}
	if m.VoiceLevelDb != nil && (*m.VoiceLevelDb < MinVoiceLevelDb || *m.VoiceLevelDb > 0) {
		errs = append(errs, fmt.Errorf("MMDVM: the radio volume must be %d to 0 dB", MinVoiceLevelDb))
	}
	if m.OutLevelDb != nil && (math.IsNaN(*m.OutLevelDb) || *m.OutLevelDb < rf.MinOutLevelDb || *m.OutLevelDb > rf.MaxOutLevelDb) {
		errs = append(errs, fmt.Errorf("MMDVM: outgoing level must be %g to +%g dB", rf.MinOutLevelDb, rf.MaxOutLevelDb))
	}
	if v := m.LevelerTargetDb; v != nil && (*v < MinLevelerTargetDb || *v > MaxLevelerTargetDb) {
		errs = append(errs, fmt.Errorf("MMDVM: leveler target loudness must be %d to %d dBov", MinLevelerTargetDb, MaxLevelerTargetDb))
	}
	if v := m.CallGapMs; v != nil && (*v < 0 || *v > MaxCallGapMs || *v%AirStepMs != 0) {
		errs = append(errs, fmt.Errorf("MMDVM: gap between calls must be 0 to %d ms in steps of %d", MaxCallGapMs, AirStepMs))
	}
	if v := m.RadioDelayMs; v != nil && (*v < 0 || *v > MaxRadioDelayMs || *v%AirStepMs != 0) {
		errs = append(errs, fmt.Errorf("MMDVM: radio delay must be 0 to %d ms in steps of %d", MaxRadioDelayMs, AirStepMs))
	}
	if m.HatMode == HatDStar && !m.ExperimentalModes {
		errs = append(errs, errors.New("MMDVM: the D-Star hat mode is experimental: turn on Experimental modes first"))
	} else if !validHat(m.HatMode) {
		errs = append(errs, fmt.Errorf("MMDVM: hat mode %q is not one of %v", m.HatMode, HatModes))
	}
	if m.P25NAC != nil && (*m.P25NAC < 0 || *m.P25NAC > 0xFFF) {
		errs = append(errs, errors.New("MMDVM: P25 NAC must be 0 to 4095"))
	}
	if m.NXDNRAN != nil && (*m.NXDNRAN < 0 || *m.NXDNRAN > 63) {
		errs = append(errs, errors.New("MMDVM: NXDN RAN must be 0 to 63"))
	}
	if m.ResetGPIO != nil && (*m.ResetGPIO < 0 || *m.ResetGPIO > MaxGPIO) {
		errs = append(errs, fmt.Errorf("MMDVM: reset GPIO must be 0 to %d", MaxGPIO))
	}
	return errs
}

// Modem is the MMDVM modem the node daemon runs for the mmdvm preset.
type Modem interface {
	Status() radio.ModemStatus
	// Reopen closes the modem and opens it again.
	Reopen()
}

// ErrNoModem is returned by ResetModem when the node runs no modem.
var ErrNoModem = errors.New("node: no MMDVM modem is in use (the radio preset is not mmdvm)")

// ModemInfo is the modem for the API. It never carries the modem's unique
// ID.
type ModemInfo struct {
	// Configured is true when the radio preset is mmdvm; Running when the
	// daemon runs the modem (false until it restarts on a new preset).
	Configured bool `json:"configured"`
	Running    bool `json:"running"`
	// Tuning is true while the node runs the receive tuner (rxtune.go)
	// instead of the modem.
	Tuning bool `json:"tuning,omitempty"`
	// Connected is true while the modem is open and answering.
	Connected bool   `json:"connected"`
	Device    string `json:"device"`
	Baud      int    `json:"baud"`
	// DetectOnly is true when no receive frequency is set: the node only
	// identifies and watches the modem. Receive is true when it is set up
	// to receive. Transmit is true when the hat also sends network calls to
	// RF (the callsign, DMR ID and frequencies set and RF power above 0),
	// and a duplex modem in DMR then runs duplex. TXOff is why it does not
	// ("nofreq", "nocallsign", "nodmrid", "restore" or
	// "power0"); TXHold is true while transmit is paused after a restore.
	DetectOnly bool   `json:"detectOnly"`
	Receive    bool   `json:"receive"`
	Transmit   bool   `json:"transmit"`
	TXOff      string `json:"txOff,omitempty"`
	TXHold     bool   `json:"txHold,omitempty"`
	// RXState is "" (not running), "detect", "configured" (set up, the
	// modem not open yet), "listening" or "receiving".
	RXState string `json:"rxState,omitempty"`
	// RXCall is the call being received from RF.
	RXCall *ModemCall `json:"rxCall,omitempty"`
	// LastRXCall is the last RF call the modem finished receiving since it
	// started, with its end and quality.
	LastRXCall *ModemCall `json:"lastRxCall,omitempty"`
	// Notes are plain-words remarks for the operator.
	Notes []string `json:"notes,omitempty"`

	Protocol      int      `json:"protocol,omitempty"`
	Description   string   `json:"description,omitempty"`
	Board         string   `json:"board,omitempty"`
	Firmware      string   `json:"firmware,omitempty"`
	BuildDate     string   `json:"buildDate,omitempty"`
	DuplexCapable bool     `json:"duplexCapable"`
	Duplex        bool     `json:"duplex"`
	Modes         []string `json:"modes,omitempty"`
	State         string   `json:"state,omitempty"`

	Flags       ModemFlags `json:"flags"`
	RXOverflows uint64     `json:"rxOverflows"`
	TXOverflows uint64     `json:"txOverflows"`
	Space       [2]int     `json:"space"`

	LastStatus time.Time `json:"lastStatus,omitempty"`
	Reopens    int       `json:"reopens"`
	NAKs       uint64    `json:"naks"`
	LastError  string    `json:"lastError,omitempty"`
}

// ModemCall is a call received on the modem.
type ModemCall struct {
	Slot    int       `json:"slot"`
	Src     uint32    `json:"src"`
	Dst     uint32    `json:"dst"`
	Private bool      `json:"private,omitempty"`
	Since   time.Time `json:"since"`
	// End is when it ended (LastRXCall only).
	End time.Time `json:"end,omitzero"`
	// Quality is its BER and loss (DMR only), so far for a call in progress.
	Quality *radio.RFQuality `json:"quality,omitempty"`
}

func modemCall(c *radio.RXCall) *ModemCall {
	if c == nil {
		return nil
	}
	return &ModemCall{Slot: c.Slot, Src: c.Src, Dst: c.Dst, Private: c.Private, Since: c.Since, End: c.End, Quality: c.Quality}
}

// ModemFlags are the status flags the modem last reported.
type ModemFlags struct {
	Raw           int  `json:"raw"`
	TX            bool `json:"tx"`
	RXOverflow    bool `json:"rxOverflow"`
	TXOverflow    bool `json:"txOverflow"`
	ADCOverflow   bool `json:"adcOverflow"`
	DACOverflow   bool `json:"dacOverflow"`
	Lockout       bool `json:"lockout"`
	CarrierDetect bool `json:"carrierDetect"`
}

// ModemInfo reports the MMDVM modem.
func (e *Engine) ModemInfo() ModemInfo {
	e.mu.Lock()
	st := e.cfg.Station
	e.mu.Unlock()
	r := st.Radio
	cur := r.MMDVM.ResolvedFor(st)
	if e.o.Modem != nil {
		cur = e.o.ModemConfig
	}
	rxHz, _, receive := cur.ModemFreq()
	mi := ModemInfo{Configured: radio.Preset(r.Preset) == radio.PresetMMDVM, Running: e.o.Modem != nil,
		Device: cur.Device, Baud: cur.Baud, DetectOnly: !receive, Receive: receive, Transmit: receive && cur.Transmits(), TXOff: cur.TXOff, TXHold: cur.TXHold}
	if e.o.RXTuner != nil {
		mi.Tuning = true
		mi.Notes = append(mi.Notes, "The receive tuner has the hat. Save or close it to go back to normal.")
	}
	if e.o.Modem == nil {
		return mi
	}
	s := e.o.Modem.Status()
	switch {
	case !receive:
		mi.RXState = "detect"
		mi.Notes = append(mi.Notes, "Set the receive frequency to start receiving. Until then the node only detects the modem.")
	case !s.Open:
		mi.RXState = "configured"
	case s.RXCall != nil:
		mi.RXState = "receiving"
		mi.RXCall = modemCall(s.RXCall)
	default:
		mi.RXState = "listening"
	}
	mi.LastRXCall = modemCall(s.LastRXCall)
	if receive {
		dmrHat := cur.HatMode == HatDMR
		if !dmrHat {
			mi.Notes = append(mi.Notes, "The modem runs in simplex.")
		} else if cur.Duplex && !cur.Transmits() {
			mi.Notes = append(mi.Notes, "A duplex hat hears nothing from a handheld until it transmits, so while transmit is off the modem listens in simplex on slot 2.")
		}
		switch n := txOffNote(cur.TXOff); {
		case n != "":
			mi.Notes = append(mi.Notes, n)
		case dmrHat:
			mi.Notes = append(mi.Notes, "Transmit is on: network calls are sent over the hat on the slot they belong to.")
		default:
			mi.Notes = append(mi.Notes, "Transmit is on: network calls are sent over the hat.")
		}
		if !s.Open && s.DuplexCapable && rxHz < mmdvm.UHFMinHz {
			mi.Notes = append(mi.Notes, "A dual-chip hat takes only UHF (420 MHz and up).")
		}
		if n := e.rfNoteText(); n != "" {
			mi.Notes = append(mi.Notes, n)
		}
	}
	mi.Connected = s.Open
	mi.Protocol, mi.Description = s.Protocol, s.Description
	mi.Board, mi.Firmware, mi.BuildDate = s.Board, s.Firmware, s.BuildDate
	mi.DuplexCapable, mi.Duplex = s.DuplexCapable, s.Duplex
	mi.Modes = append([]string(nil), s.Modes...)
	mi.State = s.State
	mi.Flags = ModemFlags{Raw: s.Flags, TX: s.TX, RXOverflow: s.RXOverflow, TXOverflow: s.TXOverflow,
		ADCOverflow: s.ADCOverflow, DACOverflow: s.DACOverflow, Lockout: s.Lockout, CarrierDetect: s.CarrierDetect}
	mi.RXOverflows, mi.TXOverflows, mi.Space = s.RXOverflows, s.TXOverflows, s.Space
	mi.LastStatus, mi.Reopens, mi.NAKs, mi.LastError = s.LastStatus, s.Reopens, s.NAKs, s.Error
	return mi
}

// ResetModem closes the modem and opens it again.
func (e *Engine) ResetModem() error {
	if e.o.Modem == nil {
		return ErrNoModem
	}
	e.o.Modem.Reopen()
	return nil
}

// splitSet reports whether r asks for Split: the mmdvm preset with
// MMDVMConfig.Split on a duplex DMR hat. Whether the modem has two slots is
// the engine's to check (see Engine.splitFor).
func (r RadioConfig) splitSet() bool {
	return radio.Canonical(radio.Preset(r.Preset)) == radio.PresetMMDVM && r.MMDVM.Resolved().Split
}

// TXHoldNote is the modem card's text while transmit is paused after a restore.
const TXHoldNote = "Transmit is paused after a restore. Check the frequencies and press Save in the Channel card."

// txOffNote says in plain words why the hat does not transmit; "" when it does.
func txOffNote(reason string) string {
	switch reason {
	case TXOffHold:
		return TXHoldNote
	case TXOffCallsign:
		return "Transmit is off until the station callsign is set."
	case TXOffDMRID:
		return "Transmit is off until the station DMR ID is set."
	case TXOffNoFreq:
		return "Transmit is off: the frequencies are not ones the modem accepts."
	case TXOffPower0:
		return "RF power is 0, so the hat listens only and never transmits."
	}
	return ""
}
