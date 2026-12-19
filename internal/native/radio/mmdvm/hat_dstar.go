package mmdvm

import (
	"log/slog"
	"strings"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// dstarHat passes D-Star calls between the modem and a D-Star network as
// 12-byte frames (network.CodecDStar): AMBE and slow data as on the air,
// never decoded. The modem sends a call as DSTAR_HEADER (the 41-byte radio
// header), DSTAR_DATA frames and DSTAR_EOT, or DSTAR_LOST when the signal
// goes.
//
// Like MMDVMHost, a call is only taken when its header is a voice header
// for this node: RPT1 is the station callsign (any module). A call to
// another repeater on the channel, or one with a link command in UR
// (nodespot links from its web app, not from the radio), is not passed on.
// Late entry (a call heard without its header) is not supported.
type dstarHat struct {
	call string // station callsign, upper case
	log  *slog.Logger

	rxOn   bool
	rxSkip bool // the call on the air is not for this node
	module byte // the node's module: from the last header for it, default B

	txPos int // place of the next frame in its superframe
}

func newDStarHat(callsign string, log *slog.Logger) *dstarHat {
	return &dstarHat{call: strings.ToUpper(strings.TrimSpace(callsign)), log: log, module: 'B'}
}

func (h *dstarHat) codec() network.Codec { return network.CodecDStar }
func (h *dstarHat) size() int            { return dstar.FrameLen }
func (h *dstarHat) space(s Status) int   { return s.DStarSpace }
func (h *dstarHat) rxReset()             { h.rxOn, h.rxSkip = false, false }

// rx handles DSTAR_DATA and DSTAR_LOST.
func (h *dstarHat) rx(data []byte, lost bool, o hatOut) {
	if lost {
		if h.rxOn {
			o.end()
		}
		h.rxReset()
		return
	}
	if !h.rxOn || len(data) != dstar.FrameLen {
		return
	}
	o.voice(data)
}

// rxControl handles DSTAR_HEADER and DSTAR_EOT.
func (h *dstarHat) rxControl(cmd byte, data []byte, o hatOut) {
	switch cmd {
	case CmdDStarEOT:
		if h.rxOn {
			o.end()
		}
		h.rxReset()
	case CmdDStarHeader:
		if h.rxOn {
			o.end()
		}
		h.rxReset()
		hdr, err := dstar.UnmarshalHeader(data)
		if err != nil && err != dstar.ErrHeaderCRC {
			h.rxSkip = true
			return
		}
		my := dstar.Trim(hdr.MY)
		rpt1 := hdr.RPT1
		switch {
		case hdr.Data():
			h.log.Debug("mmdvm: D-Star data call not passed on", "my", my)
			h.rxSkip = true
			return
		case h.call == "" || len(rpt1) != dstar.CallsignLen || dstar.Trim(rpt1[:dstar.CallsignLen-1]) != h.call:
			h.log.Info("mmdvm: D-Star call for another repeater not passed on", "my", my, "rpt1", dstar.Trim(rpt1))
			h.rxSkip = true
			return
		case dstar.Trim(hdr.UR) != dstar.Trim(dstar.CQ):
			h.log.Info("mmdvm: D-Star call with UR other than CQCQCQ not passed on "+
				"(link and routing commands from the radio are not supported: link from the web app)",
				"my", my, "ur", dstar.Trim(hdr.UR))
			h.rxSkip = true
			return
		}
		if err != nil {
			h.log.Debug("mmdvm: D-Star header CRC mismatch, taken anyway", "my", my)
		}
		if m := rpt1[dstar.CallsignLen-1]; dstar.ValidModule(m) {
			h.module = m
		}
		o.start(network.CallHeader{Src: my, Suffix: dstar.Trim(hdr.Suffix)})
		h.rxOn = true
	}
}

func (h *dstarHat) txStart(c network.CallHeader) [][]byte {
	h.txPos = 0
	rpt := dstar.Pad(h.call, dstar.CallsignLen-1) + string(h.module)
	my := strings.TrimSpace(c.Src)
	if my == "" || len(my) > dstar.CallsignLen {
		my = h.call
	}
	hdr := dstar.Header{Flags: [3]byte{dstar.FlagRepeater}, RPT1: rpt, RPT2: rpt, UR: dstar.CQ,
		MY: my, Suffix: c.Suffix}
	b := hdr.Marshal()
	return [][]byte{encode(CmdDStarHeader, b[:]...)}
}

func (h *dstarHat) txVoice(data []byte) [][]byte {
	f := append([]byte(nil), data...)
	if dstar.IsSync(f) {
		h.txPos = 0
	}
	dstar.SetSync(f, h.txPos)
	h.txPos = (h.txPos + 1) % dstar.SuperFrame
	return [][]byte{encode(CmdDStarData, f...)}
}

func (h *dstarHat) txEnd() [][]byte { return [][]byte{DStarEOT()} }
