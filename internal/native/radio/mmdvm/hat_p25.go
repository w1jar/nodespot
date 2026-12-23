package mmdvm

import (
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/dv/p25air"
)

// DefaultP25NAC is the network access code used when none is set, and
// P25NACAny is the "receive any NAC" code.
const (
	DefaultP25NAC = 0x293
	P25NACAny     = 0xF7E
)

// p25Hat carries P25 Phase 1 voice between the modem and the node: one
// IMBE frame per 20 ms, nine to an LDU, as the P25 network client does.
type p25Hat struct {
	nac uint16
	log *slog.Logger

	rxOn    bool
	rxIdent bool    // rxCall is known (false: a call started as unit 0 to 0)
	rxCall  p25Call // the units of the call on the air
	hold    lateHold
	ldus    int // LDUs of the transmission, and the bit errors in their voice
	errs    int
	ignored p25Ignored // the last ignored frame that was logged

	lc    [p25air.LCLen]byte
	voice [][11]byte
	ldu2  bool // the next LDU to send is an LDU2
}

func (p *p25Hat) codec() network.Codec { return network.CodecIMBE }
func (p *p25Hat) size() int            { return p25.IMBELen }
func (p *p25Hat) space(s Status) int   { return s.P25Space }
func (p *p25Hat) rxReset() {
	p.rxOn, p.rxIdent, p.rxCall = false, false, p25Call{}
	p.ldus, p.errs = 0, 0
	p.hold.reset()
}

// p25Ignored is why the last frame was ignored, and when.
type p25Ignored struct {
	why string
	at  time.Time
}

// p25IgnoredGap is how long no frame is ignored for a reason before that
// reason is logged again: once per transmission.
const p25IgnoredGap = 2 * time.Second

// ignore logs why a received frame is dropped, so that a radio that is heard
// but shows no call leaves a trace.
func (p *p25Hat) ignore(why string) {
	now := time.Now()
	if why != p.ignored.why || now.Sub(p.ignored.at) > p25IgnoredGap {
		p.log.Info("mmdvm: P25 frame received and ignored: " + why)
	}
	p.ignored = p25Ignored{why, now}
}

// p25VoiceBits is how many bits of an LDU's voice have error correction (nine
// frames of four Golay (23,12) and three Hamming (15,11) words).
const p25VoiceBits = 9 * (4*23 + 3*15)

// p25Call is who a call is from and to. A link control that names another
// call (a new caller, destination or call type) means the old call's
// terminator was lost: it ends the old call and starts the new one.
type p25Call struct {
	src, dst uint32
	priv     bool
}

func (c p25Call) header() network.CallHeader {
	return network.CallHeader{Src: strconv.FormatUint(uint64(c.src), 10), SrcID: c.src, TG: c.dst, Private: c.priv}
}

// rx follows a received transmission. An LDU1 whose link control is a
// voice call starts the call at once. An LDU1 without one (damaged, or
// another format) is held (lateHold), with the LDUs after it, until an
// LDU1 names the caller; the hold ends with the call starting from unit 0
// to 0 when it runs out (p25LateHold) or the transmission ends (TDU, lost
// signal, no frame for the receive timeout), and on its own when a header
// data unit starts the next one (rxControl). An LDU2 with nothing before
// it is ignored.
func (p *p25Hat) rx(data []byte, lost bool, o hatOut) {
	if lost {
		p.finish(o)
		return
	}
	p.hold.heard(o.at())
	duid, ok := p.duid(data)
	if !ok {
		return
	}
	switch duid {
	case p25air.DUIDHDU, p25air.DUIDTDU, p25air.DUIDTDULC:
		o.heard(0, 0)
		p.finish(o)
	case p25air.DUIDLDU1, p25air.DUIDLDU2:
		l, ok := p25air.DecodeLDU(data)
		if !ok {
			return
		}
		o.heard(l.VoiceErrs, p25VoiceBits)
		defer func() { // after a call it starts has reset the counts
			p.ldus++
			p.errs += l.VoiceErrs
		}()
		if duid == p25air.DUIDLDU1 {
			if src, dst, priv, known := voiceLC(l); known {
				p.named(p25Call{src, dst, priv}, o)
			}
		} else if !p.rxOn && !p.hold.on {
			p.ignore("an LDU2 with no LDU1 before it")
			return
		}
		if p.rxOn {
			for _, v := range l.Voice {
				o.voice(v[:])
			}
			return
		}
		for _, v := range l.Voice {
			p.hold.add(o.at(), v[:])
		}
		if p.hold.full() {
			p.startAnon(o)
		}
	}
}

// rxControl handles a P25_HDR from the modem: a header data unit, which
// starts a transmission, or a terminator (the firmware sends a TDU this
// way). With the right NAC, either ends the transmission before it: a
// held one goes out as a call from unit 0 on its own, never joined to the
// call that follows. Anything else in it is ignored. One with another NAC
// never gets here (foreign).
func (p *p25Hat) rxControl(cmd byte, data []byte, o hatOut) {
	if cmd != CmdP25Hdr {
		return
	}
	p.hold.heard(o.at())
	if duid, ok := p.duid(data); ok {
		switch duid {
		case p25air.DUIDHDU, p25air.DUIDTDU, p25air.DUIDTDULC:
			o.heard(0, 0)
			p.finish(o)
		}
	}
}

// foreign reports whether a frame's NID decodes to another NAC
// (hatForeign): another system's transmission, not activity of this one.
// A frame whose NID does not decode is not foreign: it may be this
// transmission's, damaged. Every received frame passes here first, so both
// are logged here.
func (p *p25Hat) foreign(data []byte) bool {
	nac, _, ok := p25air.ParseHeader(data)
	if !ok {
		p.ignore("too many bit errors to read its NAC (check the RX offset)")
		return false
	}
	if p.nac != P25NACAny && nac != p.nac {
		p.ignore(fmt.Sprintf("NAC %03X, this hat is set to %03X", nac, p.nac))
		return true
	}
	return false
}

// duid reads a frame's NID: ok is false unless it decodes and its NAC is
// the one received.
func (p *p25Hat) duid(data []byte) (duid byte, ok bool) {
	nac, duid, ok := p25air.ParseHeader(data)
	return duid, ok && (p.nac == P25NACAny || nac == p.nac)
}

// named handles a voice call link control: it starts a held call with its
// units, names a call started from unit 0, and ends a call with other
// units (its terminator was lost) to start the new one.
func (p *p25Hat) named(c p25Call, o hatOut) {
	switch {
	case p.hold.on:
		p.hold.release(c.header(), o)
	case !p.rxOn:
		o.start(c.header())
	case !p.rxIdent:
		o.identify(c.header())
	case c != p.rxCall:
		o.end()
		o.start(c.header())
	default:
		return
	}
	p.rxOn, p.rxIdent, p.rxCall = true, true, c
}

// startAnon starts a held call from unit 0 to 0.
func (p *p25Hat) startAnon(o hatOut) {
	p.hold.release(anonHeader, o)
	p.rxOn, p.rxIdent, p.rxCall = true, false, p25Call{}
}

// finish ends the transmission: a held one goes out as a call from unit 0.
func (p *p25Hat) finish(o hatOut) {
	if p.hold.on {
		p.startAnon(o)
	}
	if p.rxOn {
		if p.ldus > 0 {
			p.log.Info("mmdvm: P25 transmission received", "ldus", p.ldus,
				"ber", fmt.Sprintf("%.1f%%", 100*float64(p.errs)/float64(p.ldus*p25VoiceBits)))
		}
		o.end()
	}
}

func (p *p25Hat) tick(o hatOut) {
	switch {
	case p.hold.silent(o.at(), o.timeout()):
		p.finish(o) // the transmission ended unheard
	case p.hold.due(o.at(), p25LateHold):
		p.startAnon(o)
	}
}

// voiceLC reads the units of an LDU1's link control. known is false unless
// the link control decoded and is a voice call format: a group voice
// channel user (LCF 0x00, 16-bit talkgroup) or a unit to unit voice channel
// user (LCF 0x03, 24-bit unit), compared as the whole first byte as
// MMDVMHost does (CP25Data::decodeLDU1). Any other link control (a channel
// grant, a protected one, a manufacturer's) says nothing about who is
// talking: it neither starts a call with its units nor replaces the
// caller.
func voiceLC(l p25air.LDU) (src, dst uint32, priv, known bool) {
	if !l.InfoOK {
		return 0, 0, false, false
	}
	src = uint32(l.Info[6])<<16 | uint32(l.Info[7])<<8 | uint32(l.Info[8])
	switch l.Info[0] {
	case p25.LCFGroup:
		return src, uint32(l.Info[4])<<8 | uint32(l.Info[5]), false, true
	case p25.LCFUnit:
		return src, uint32(l.Info[3])<<16 | uint32(l.Info[4])<<8 | uint32(l.Info[5]), true, true
	}
	return 0, 0, false, false
}

func (p *p25Hat) txStart(h network.CallHeader) [][]byte {
	p.lc = [p25air.LCLen]byte{}
	if h.Private {
		p.lc[0] = p25.LCFUnit
		p.lc[3] = byte(h.TG >> 16)
	} else { // a group is 16 bits: octet 3 is reserved
		p.lc[0] = p25.LCFGroup
	}
	p.lc[4], p.lc[5] = byte(h.TG>>8), byte(h.TG)
	p.lc[6], p.lc[7], p.lc[8] = byte(h.SrcID>>16), byte(h.SrcID>>8), byte(h.SrcID)
	p.voice, p.ldu2 = nil, false
	return nil // no header data unit: receivers join on the first LDU1
}

func (p *p25Hat) sendLDU() []byte {
	var v [9][11]byte
	copy(v[:], p.voice)
	var f []byte
	if p.ldu2 {
		es := make([]byte, p25air.ESLen)
		es[9] = p25.AlgClear
		f = p25air.EncodeLDU(p.nac, p25air.DUIDLDU2, v, es, [2]byte{})
	} else {
		f = p25air.EncodeLDU(p.nac, p25air.DUIDLDU1, v, p.lc[:], [2]byte{})
	}
	p.ldu2 = !p.ldu2
	p.voice = p.voice[:0]
	out, _ := P25LDU(f)
	return out
}

func (p *p25Hat) txVoice(data []byte) [][]byte {
	var v [11]byte
	copy(v[:], data)
	p.voice = append(p.voice, v)
	if len(p.voice) == 9 {
		return [][]byte{p.sendLDU()}
	}
	return nil
}

func (p *p25Hat) txEnd() [][]byte {
	var out [][]byte
	if len(p.voice) > 0 {
		for len(p.voice) < 9 {
			p.voice = append(p.voice, p25.IMBESilence)
		}
		out = append(out, p.sendLDU())
	}
	if p.ldu2 { // the last LDU was an LDU1: finish the pair
		for len(p.voice) < 9 {
			p.voice = append(p.voice, p25.IMBESilence)
		}
		out = append(out, p.sendLDU())
	}
	tdu, _ := P25LDU(p25air.EncodeTDU(p.nac))
	return append(out, tdu)
}
