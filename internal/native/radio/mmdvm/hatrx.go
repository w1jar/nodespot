package mmdvm

import (
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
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
	switch f.Cmd {
	case lostCmd:
		d.hat.rx(nil, true, o)
	case dataCmd:
		d.rx[1].last = now
		d.hat.rx(f.Payload, false, o)
	case CmdP25Hdr:
		if d.s.Hat == ModeP25 {
			d.rx[1].last = now // activity only: no header data unit is decoded
		}
	case CmdDStarHeader, CmdDStarEOT:
		if c, ok := d.hat.(hatControl); ok && d.s.Hat == ModeDStar {
			d.rx[1].last = now
			c.rxControl(f.Cmd, f.Payload, o)
		}
	}
}

func (o hatRX) open() bool { return o.d.rx[1].active }

func (o hatRX) start(h network.CallHeader) {
	d := o.d
	r := &d.rx[1]
	if r.active {
		d.endRXLocked(1)
	}
	d.ids++
	r.active, r.call, r.seq, r.last, r.since = true, d.ids, 0, o.now, o.now
	r.lc = dmr.LC{Src: h.SrcID, Dst: h.TG}
	h.Call, h.Slot = r.call, d.slotNumber(1)
	d.rxCall = &radio.RXCall{Slot: h.Slot, Src: h.SrcID, Dst: h.TG, Private: h.Private, Since: o.now}
	d.monitor(RXEvent{Kind: RXCallStart, Slot: h.Slot, Time: o.now, Src: h.SrcID, Dst: h.TG, Private: h.Private})
	d.sinkHeader(h)
}

func (o hatRX) voice(data []byte) {
	d := o.d
	r := &d.rx[1]
	if !r.active {
		return
	}
	d.monitor(RXEvent{Kind: RXBurst, Slot: d.slotNumber(1), Time: o.now, Voice: true})
	d.sinkVoice(network.VoiceFrame{Call: r.call, Seq: r.seq, Codec: d.hat.codec(),
		Data: append([]byte(nil), data...)})
	r.seq++
}

func (o hatRX) end() { o.d.endRXLocked(1) }
