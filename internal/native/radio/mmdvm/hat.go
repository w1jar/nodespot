package mmdvm

import (
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
)

// hatOut is what a hat translator reports for a received call.
type hatOut interface {
	// start begins a call (ending one that is open); startAt begins it as
	// of since, the time of its first frame (a call held for late entry).
	start(h network.CallHeader)
	startAt(h network.CallHeader, since time.Time)
	// identify gives the open call the units it was missing (a call started
	// as unit 0 to 0, identified later in the same transmission): the call
	// keeps its number and voice, and no new header goes to the network.
	identify(h network.CallHeader)
	voice(data []byte)
	// heard reports one received air frame to the RX monitor, whether or
	// not a call is open: errs bit errors corrected in the bits bits the
	// voice FEC protects in it (0 bits: no voice).
	heard(errs, bits int)
	// command reports a Wires-X command the open call carried (YSF).
	command(r wiresx.Request)
	// dstarCommand reports the link or unlink command of a call (D-Star)
	// from callsign from, once the radio has unkeyed.
	dstarCommand(from string, c dstar.Command)
	end()
	open() bool
	// at is the time of the frame (or timer check) being handled.
	at() time.Time
	// timeout is the receive timeout: silence that ends a transmission.
	timeout() time.Duration
}

// hatTicker is a hat translator that holds received voice for late entry
// and must be told when time passes: on every timer check and before each
// received frame (hold expiry, and silence that ends a held transmission).
type hatTicker interface {
	tick(o hatOut)
}

// hatCodec translates between the modem's air frames and the network's
// codec frames for one hat mode. It is used under the driver's locks, so it
// holds no locks of its own.
type hatCodec interface {
	// codec is the codec of the voice frames, and size their length.
	codec() network.Codec
	size() int
	// rx handles one data frame (lost false) or a lost-signal report.
	rx(data []byte, lost bool, o hatOut)
	// rxReset forgets the receive state (the call ended).
	rxReset()
	// txStart, txVoice and txEnd return the modem command frames to send.
	txStart(h network.CallHeader) [][]byte
	txVoice(data []byte) [][]byte
	txEnd() [][]byte
	// space is the free-space field of a status reply for this mode.
	space(s Status) int
}

// hatControl is a hat translator with receive commands besides data and
// lost (D-Star's header and end of transmission).
type hatControl interface {
	rxControl(cmd byte, data []byte, o hatOut)
}

// hatForeign is a hat translator that can tell a frame of another station
// (P25: another NAC). Such a frame is dropped before anything else: it
// neither keeps a received call open nor extends a hold.
type hatForeign interface {
	foreign(data []byte) bool
}

// newHat returns the translator of a hat mode, nil for DMR.
func newHat(s *Settings, log *slog.Logger, dropped *atomic.Uint64) hatCodec {
	switch s.Hat {
	case ModeYSF:
		return &ysfHat{log: log, dropped: dropped}
	case ModeNXDN:
		return &nxdnHat{ran: s.NXDNRAN, log: log}
	case ModeP25:
		return &p25Hat{nac: s.P25NAC, log: log}
	case ModeDStar:
		return newDStarHat(s.Callsign, log)
	}
	return nil
}
