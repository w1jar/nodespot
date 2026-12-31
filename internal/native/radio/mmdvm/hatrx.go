package mmdvm

import (
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// hatRX connects a hat translator to the driver's receive state (the
// one-slot queue 1, as a simplex DMR modem uses).
type hatRX struct {
	d   *Driver
	now time.Time
}

// onHatRX handles a D-Star, YSF, NXDN or P25 frame from the modem.
func (d *Driver) onHatRX(f Frame) {
	if d.hat == nil {
		return
	}
	dataCmd, lostCmd := hatCommands(d.s.Hat)
	d.rxMu.Lock()
	defer d.rxMu.Unlock()
	now := time.Now()
	o := hatRX{d: d, now: now}
	// Silence before this frame ends what was received before it, held or
	// not, as the timer would have: the frame cannot join it.
	d.hatSilenceLocked(o)
	switch f.Cmd {
	case lostCmd:
		d.monitor(RXEvent{Kind: RXLost, Slot: d.slotNumber(1), Time: now})
		d.hat.rx(nil, true, o)
	case dataCmd:
		fr, ok := hatRXFrame(f.Cmd, f.Payload)
		if !ok {
			d.log.Debug("mmdvm: received hat frame of an unknown layout dropped",
				"cmd", CommandName(f.Cmd), "len", len(f.Payload))
			return
		}
		if d.foreignLocked(fr) {
			return
		}
		d.rx[1].last = now
		d.hat.rx(fr, false, o)
	case CmdP25Hdr:
		if c, ok := d.hat.(hatControl); ok && d.s.Hat == ModeP25 {
			// A header data unit or a terminator (the firmware sends a
			// TDU this way): it ends the transmission before it.
			fr, ok := hatRXFrame(f.Cmd, f.Payload)
			if ok && d.foreignLocked(fr) {
				return
			}
			d.rx[1].last = now
			if ok {
				c.rxControl(f.Cmd, fr, o)
			}
		}
	case CmdDStarHeader, CmdDStarEOT:
		if c, ok := d.hat.(hatControl); ok && d.s.Hat == ModeDStar {
			d.rx[1].last = now
			// a header of an unknown layout still ends the call before it;
			// the hat skips the call it opens
			fr, _ := hatRXFrame(f.Cmd, f.Payload)
			c.rxControl(f.Cmd, fr, o)
		}
	}
}

// hatRXFrame gives the air frame in a received hat payload, laid out as the
// MMDVM and MMDVM_HS firmware send it, and false for any other length:
//
//   - D-Star: the 41-byte radio header or the 12-byte voice frame, each
//     with two RSSI bytes after it when the firmware is built with
//     SEND_RSSI_DATA (43 and 14 bytes).
//   - YSF, NXDN and P25: a byte in front of the frame (1 when the modem
//     found the frame's sync, 0 when it carries on without), the frame
//     (YSF 120 bytes, NXDN 48, a P25 LDU 216, a P25 terminator shorter)
//     and, with SEND_RSSI_DATA, two RSSI bytes after it.
//   - P25_HDR: a byte in front, then a header data unit or a terminator.
//
// Other commands carry no frame and come back as they are. What the host
// sends the other way is not changed here.
func hatRXFrame(cmd byte, p []byte) ([]byte, bool) {
	switch cmd {
	case CmdDStarHeader:
		return fitRSSI(p, DStarHeaderLen)
	case CmdDStarData:
		return fitRSSI(p, DStarDataLen)
	case CmdYSFData:
		if len(p) == 0 {
			return nil, false
		}
		return fitRSSI(p[1:], YSFFrameLen)
	case CmdNXDNData:
		if len(p) == 0 {
			return nil, false
		}
		return fitRSSI(p[1:], NXDNFrameLen)
	case CmdP25Hdr:
		// A sync byte, then a header data unit or a terminator (and maybe
		// RSSI): the NID at its start is all that is read.
		if len(p) < 2 {
			return nil, false
		}
		return p[1:], true
	case CmdP25LDU:
		if len(p) < 2 {
			return nil, false
		}
		f := p[1:]
		if len(f) == P25LDULen+2 {
			f = f[:P25LDULen]
		}
		if len(f) > P25LDULen {
			return nil, false
		}
		return f, true
	}
	return p, true
}

// fitRSSI gives the n-byte frame at the start of p when p is the frame
// alone or the frame and two RSSI bytes.
func fitRSSI(p []byte, n int) ([]byte, bool) {
	if len(p) != n && len(p) != n+2 {
		return nil, false
	}
	return p[:n], true
}

func (o hatRX) open() bool { return o.d.rx[1].active }

func (o hatRX) at() time.Time { return o.now }

func (o hatRX) timeout() time.Duration { return o.d.s.RXTimeout }

// foreignLocked reports whether fr is another station's (hatForeign): it
// is not activity of the transmission being received.
func (d *Driver) foreignLocked(fr []byte) bool {
	f, ok := d.hat.(hatForeign)
	return ok && f.foreign(fr)
}

// hatSilenceLocked ends a received call, or a hat's held one, that has
// heard nothing for longer than the receive timeout. checkRXTimeout does
// the same on the timer.
func (d *Driver) hatSilenceLocked(o hatRX) {
	if t, ok := d.hat.(hatTicker); ok {
		t.tick(o)
	}
	if r := &d.rx[1]; r.active && o.now.Sub(r.last) > d.s.RXTimeout {
		d.endRXLocked(1)
	}
}

func (o hatRX) start(h network.CallHeader) { o.startAt(h, o.now) }

func (o hatRX) startAt(h network.CallHeader, since time.Time) {
	d := o.d
	r := &d.rx[1]
	if r.active {
		d.endRXLocked(1)
	}
	d.ids++
	// r.last is the newest data frame (onHatRX stamps each one, call or
	// not), so a held call started by the timer times out from its last
	// frame, not from the timer.
	last := r.last
	if last.Before(since) {
		last = since
	}
	r.active, r.call, r.seq, r.last, r.since = true, d.ids, 0, last, since
	r.lc = hatLC(h)
	h.Call, h.Slot = r.call, d.slotNumber(1)
	if since.Before(o.now) {
		// Held: the node passes it on only if its link has not changed
		// since the radio keyed up.
		h.Keyed = since
	}
	d.rxCall = &radio.RXCall{Slot: h.Slot, Src: h.SrcID, Dst: h.TG, Private: h.Private, Since: since}
	d.monitor(RXEvent{Kind: RXCallStart, Slot: h.Slot, Time: since, Src: h.SrcID, Dst: h.TG, Private: h.Private})
	d.sinkHeader(h)
}

// hatLC records a hat call as a DMR link control, so that the last call
// (LastRXCall) keeps whether it was private.
func hatLC(h network.CallHeader) dmr.LC {
	lc := dmr.LC{FLCO: dmr.FLCOGroup, Src: h.SrcID, Dst: h.TG}
	if h.Private {
		lc.FLCO = dmr.FLCOPrivate
	}
	return lc
}

func (o hatRX) identify(h network.CallHeader) {
	d := o.d
	r := &d.rx[1]
	if !r.active {
		return
	}
	r.lc = hatLC(h)
	if d.rxCall != nil {
		c := *d.rxCall
		c.Src, c.Dst, c.Private = h.SrcID, h.TG, h.Private
		d.rxCall = &c
	}
	d.log.Info("mmdvm: received call identified late (the network keeps the header it was sent)",
		"call", r.call, "src", h.SrcID, "dst", h.TG, "private", h.Private)
}

func (o hatRX) voice(data []byte) {
	d := o.d
	r := &d.rx[1]
	if !r.active {
		return
	}
	d.sinkVoice(network.VoiceFrame{Call: r.call, Seq: r.seq, Codec: d.hat.codec(),
		Data: append([]byte(nil), data...)})
	r.seq++
}

func (o hatRX) heard(errs, bits int) {
	o.d.monitor(RXEvent{Kind: RXBurst, Slot: o.d.slotNumber(1), Time: o.now,
		Voice: bits > 0, FECErrors: errs, FECBits: bits})
}

func (o hatRX) command(r wiresx.Request) {
	d := o.d
	d.log.Info("mmdvm: Wires-X command received", "command", r.Kind.String(), "src", r.Source, "room", r.Room)
	if s, ok := d.sink.(radio.WiresXSink); ok && d.rx[1].active {
		s.WiresX(d.rx[1].call, r)
	}
}

func (o hatRX) dstarCommand(from string, c dstar.Command) {
	o.d.log.Info("mmdvm: D-Star command received", "command", c.String(), "src", from)
	if s, ok := o.d.sink.(radio.DStarSink); ok {
		s.DStarCommand(from, c)
	}
}

func (o hatRX) end() { o.d.endRXLocked(1) }
