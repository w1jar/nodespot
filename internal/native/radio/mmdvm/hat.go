package mmdvm

import (
	"log/slog"
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/dv/network"
)

// hatOut is what a hat translator reports for a received call.
type hatOut interface {
	// start begins a call (ending one that is open).
	start(h network.CallHeader)
	voice(data []byte)
	end()
	open() bool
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
