package mmdvm

import (
	"log/slog"
	"strings"
	"time"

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
// another repeater on the channel is not passed on. Nor is one with a link or
// unlink command in UR (dstar.ParseCommand): the command is reported when the
// radio unkeys, so that what the node then hears from the reflector does not
// go on the air over the radio. Calls with anything else in UR (a callsign,
// the echo and info commands) are dropped.
// Late entry (a call heard without its header) is not supported.
type dstarHat struct {
	call string // station callsign, upper case
	log  *slog.Logger

	rxOn   bool
	rxSkip bool // the call on the air is not for this node
	module byte // the node's module: from the last header for it, default B

	cmd     *dstar.Command // the command of the call on the air, not reported yet
	cmdFrom string
	cmdLast time.Time // when the call was last heard

	txPos  int // place of the next frame in its superframe
	txText dstar.TextFiller
}

func newDStarHat(callsign string, log *slog.Logger) *dstarHat {
	return &dstarHat{call: strings.ToUpper(strings.TrimSpace(callsign)), log: log, module: 'B'}
}

func (h *dstarHat) codec() network.Codec { return network.CodecDStar }
func (h *dstarHat) size() int            { return dstar.FrameLen }
func (h *dstarHat) space(s Status) int   { return s.DStarSpace }
func (h *dstarHat) rxReset()             { h.rxOn, h.rxSkip = false, false }

// runCommand reports the command of the call that has ended, if it had one.
func (h *dstarHat) runCommand(o hatOut) {
	if h.cmd == nil {
		return
	}
	c := *h.cmd
	h.cmd = nil
	o.dstarCommand(h.cmdFrom, c)
}

// tick ends a call with a command whose end was not heard.
func (h *dstarHat) tick(o hatOut) {
	if h.cmd != nil && o.at().Sub(h.cmdLast) > o.timeout() {
		h.runCommand(o)
	}
}

// rx handles DSTAR_DATA and DSTAR_LOST.
func (h *dstarHat) rx(data []byte, lost bool, o hatOut) {
	h.cmdLast = o.at()
	if lost {
		h.runCommand(o)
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
	h.runCommand(o) // the call before this header, or the one that ends here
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
			h.rxSkip = true
			c, ok := dstar.ParseCommand(hdr.UR)
			switch {
			case !ok:
				h.log.Info("mmdvm: D-Star call with UR other than CQCQCQ not passed on "+
					"(the node knows only link commands such as REF001CL, and U to unlink)",
					"my", my, "ur", dstar.Trim(hdr.UR))
			case err != nil:
				h.log.Info("mmdvm: D-Star command ignored: its header has errors", "my", my, "ur", hdr.UR)
			default:
				h.cmd, h.cmdFrom, h.cmdLast = &c, my, o.at()
			}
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
	h.txPos, h.txText = 0, dstar.TextFiller{}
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
	h.txText.Frame(f, h.txPos)
	dstar.SetSync(f, h.txPos)
	h.txPos = (h.txPos + 1) % dstar.SuperFrame
	return [][]byte{encode(CmdDStarData, f...)}
}

func (h *dstarHat) setText(s string) { h.txText.Set(s) }

func (h *dstarHat) txEnd() [][]byte { return [][]byte{DStarEOT()} }
