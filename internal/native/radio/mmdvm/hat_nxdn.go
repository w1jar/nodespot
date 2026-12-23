package mmdvm

import (
	"log/slog"
	"strconv"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/nxdn"
)

// fswWord is the 20-bit NXDN frame sync word.
const fswWord = 0xCDF59

// nxdnHat carries NXDN EHR voice between the modem and the node. The 48-byte
// air frame is converted to and from the 33-byte payload that package nxdn
// (and the NXDN network client) use, so the call logic is the network
// client's.
//
// The AMBE+2 72-bit frame FEC is taken to be the one of DMR (package dmr):
// the same Golay and PRNG scheme and interleave. That is unverified on the
// air (docs/MMDVM-NXDN.md).
type nxdnHat struct {
	ran int
	log *slog.Logger

	rxOn    bool
	rxIdent bool     // rxCall is known (false: a call started as unit 0 to 0)
	rxCall  nxdnCall // the units of the call on the air
	hold    lateHold // voice of a transmission with no caller yet
	sacch   sacchCall

	l3  air.Layer3
	pos int
	buf [][7]byte
}

func (n *nxdnHat) codec() network.Codec { return network.CodecAMBE }
func (n *nxdnHat) size() int            { return 7 }
func (n *nxdnHat) space(s Status) int   { return s.NXDNSpace }
func (n *nxdnHat) rxReset() {
	n.rxOn, n.rxIdent, n.rxCall = false, false, nxdnCall{}
	n.hold.reset()
	n.sacch.reset()
}

// nxdnCall is who a call is from and to. A VCALL that names another call (a
// new caller, destination or call type) means the old call's TX release was
// lost: it ends the old call and starts the new one.
type nxdnCall struct {
	src, dst uint16
	group    bool
}

func nxdnCallOf(l3 air.Layer3) nxdnCall { return nxdnCall{l3.Src(), l3.Dst(), l3.IsGroup()} }

func (c nxdnCall) header() network.CallHeader {
	return network.CallHeader{Src: strconv.Itoa(int(c.src)), SrcID: uint32(c.src),
		TG: uint32(c.dst), Private: !c.group}
}

func getBitN(p []byte, i int) bool { return p[i>>3]&(0x80>>uint(i&7)) != 0 }
func setBitN(p []byte, i int, b bool) {
	if b {
		p[i>>3] |= 0x80 >> uint(i&7)
	} else {
		p[i>>3] &^= 0x80 >> uint(i&7)
	}
}

// halfKinds says which of the two halves of a frame carry voice.
func halfKinds(l air.LICH) (isVoice [2]bool) {
	switch l.USC() {
	case air.USCSACCHNS, air.USCSACCHIdle, air.USCUDCH:
		return
	}
	switch l.Option() {
	case air.StealNone:
		return [2]bool{true, true}
	case air.StealFACCH1First:
		return [2]bool{false, true}
	case air.StealFACCH1Second:
		return [2]bool{true, false}
	}
	return
}

// rfToPayload turns a received 48-byte frame into the 33-byte payload.
// ok is false when the sync word or the LICH is wrong. errs counts the bit
// errors the voice FEC corrected, of the bits it protects in the frame.
func rfToPayload(rf []byte) (p [air.PayloadLen]byte, errs, bits int, ok bool) {
	fr := append([]byte(nil), rf...)
	air.Scramble(fr)
	var fsw uint32
	for i := 0; i < air.FSWBits; i++ {
		fsw <<= 1
		if getBitN(fr, i) {
			fsw |= 1
		}
	}
	if fsw != fswWord {
		return p, 0, 0, false
	}
	l, lok := air.DecodeLICH(fr)
	if !lok {
		return p, 0, 0, false
	}
	p[0] = byte(l)
	if s, sok := air.DecodeSACCH(fr); sok {
		raw := s.Raw()
		copy(p[1:5], raw[:])
	} else {
		copy(p[1:5], []byte{0xFF, 0xFF, 0xFF, 0xFF}) // CRC fails
	}
	voice := halfKinds(l)
	offs := [2]int{air.FACCH1Offset1, air.FACCH1Offset2}
	for h := 0; h < 2; h++ {
		dst := p[5+14*h : 5+14*h+14]
		if voice[h] {
			var f [2][7]byte
			for k := 0; k < 2; k++ {
				var a dmr.AMBE72
				for i := 0; i < 72; i++ {
					setBitN(a[:], i, getBitN(fr, offs[h]+72*k+i))
				}
				d, e := dmr.DecodeAMBE(a)
				f[k] = d
				errs, bits = errs+e, bits+ambeFECBits
			}
			pk := air.PackFrames(f[0], f[1])
			copy(dst, pk[:])
			continue
		}
		msg, mok := air.DecodeFACCH1(fr, offs[h])
		raw := air.FACCH1Raw(msg)
		if !mok {
			raw[11] ^= 0xFF // fail the CRC
		}
		copy(dst, raw[:])
	}
	return p, errs, bits, true
}

// payloadToRF turns a payload into the 48-byte frame to transmit.
func payloadToRF(p [air.PayloadLen]byte) []byte {
	fr := make([]byte, air.FrameBytes)
	for i := 0; i < air.FSWBits; i++ {
		setBitN(fr, i, fswWord>>uint(air.FSWBits-1-i)&1 != 0)
	}
	l := air.LICH(p[0])
	l.Encode(fr)
	air.SACCHFromRaw(p[1:5]).Encode(fr)
	voice := halfKinds(l)
	offs := [2]int{air.FACCH1Offset1, air.FACCH1Offset2}
	for h := 0; h < 2; h++ {
		half := p[5+14*h : 5+14*h+14]
		if voice[h] {
			a, b := air.UnpackFrames(half)
			for k, f := range [2][7]byte{a, b} {
				e := dmr.EncodeAMBE(dmr.AMBE(f))
				for i := 0; i < 72; i++ {
					setBitN(fr, offs[h]+72*k+i, getBitN(e[:], i))
				}
			}
			continue
		}
		var msg [10]byte
		copy(msg[:], half[:10])
		air.EncodeFACCH1(fr, offs[h], msg)
	}
	air.Scramble(fr)
	return fr
}

// rx follows a received transmission. A call header starts the call at
// once, as does a voice frame whose stolen FACCH1 is a VCALL. A voice frame
// with neither is held (lateHold) until a VCALL names the caller: in a
// FACCH1, or assembled from the SACCH of a whole superframe. The hold ends
// with the call starting from unit 0 to 0 when it runs out
// (nxdnLateHold), or the transmission ends (TX release, lost signal, no
// frame for the receive timeout), or a call header shows a new
// transmission began; the held voice is never given to a call that header
// starts.
func (n *nxdnHat) rx(data []byte, lost bool, o hatOut) {
	if lost {
		n.finish(o)
		return
	}
	n.hold.heard(o.at())
	if len(data) != air.FrameBytes {
		n.sacch.reset()
		return
	}
	p, errs, bits, ok := rfToPayload(data)
	if !ok {
		// A frame that does not decode may be a part of the SACCH that
		// was lost: the parts after it are not joined to those before.
		n.sacch.reset()
		return
	}
	pr, err := air.ParsePayload(p[:])
	if err != nil {
		n.sacch.reset()
		return
	}
	o.heard(errs, bits)
	switch pr.Kind {
	case air.KindVCall:
		n.sacch.reset()
		n.header(nxdnCallOf(pr.L3), o)
	case air.KindVoice:
		sl3, sok := n.sacch.add(o.at(), pr.SACCH, pr.SACCHOK)
		switch {
		case pr.HasL3 && pr.L3.Type() == air.MsgVCall:
			// A FACCH1 (CRC-12): the voice of the other half still goes out.
			n.named(nxdnCallOf(pr.L3), true, o)
		case sok && !n.rxIdent:
			// The SACCH's CRC-6 is too weak to end a call on: it only
			// names a call that has no caller yet.
			n.named(nxdnCallOf(sl3), false, o)
		}
		n.play(pr.Frames, o)
	case air.KindTxRel:
		if n.hold.on || n.rxOn {
			n.play(pr.Frames, o)
			n.finish(o)
		}
	default:
		n.sacch.reset()
	}
}

// header handles a call header: a new transmission. A held one goes out as
// its own call from unit 0 first, and so does the end of a call started
// from unit 0; a call with known units goes on if the header is its own
// (a repeated header) and ends if not.
func (n *nxdnHat) header(c nxdnCall, o hatOut) {
	switch {
	case n.hold.on:
		n.hold.release(anonHeader, o)
		o.end()
	case n.rxOn && (!n.rxIdent || c != n.rxCall):
		o.end()
	}
	if !n.rxOn {
		n.startCall(c, o)
	}
}

// named handles a VCALL inside a transmission (FACCH1 or SACCH): it starts
// a held call with its units, or names a call started from unit 0. split
// says whether another call's VCALL ends the running call (FACCH1 only).
func (n *nxdnHat) named(c nxdnCall, split bool, o hatOut) {
	switch {
	case n.hold.on:
		n.hold.release(c.header(), o)
		n.rxOn, n.rxIdent, n.rxCall = true, true, c
	case !n.rxOn:
		n.startCall(c, o)
	case !n.rxIdent:
		o.identify(c.header())
		n.rxIdent, n.rxCall = true, c
	case split && c != n.rxCall:
		o.end()
		n.startCall(c, o)
	}
}

func (n *nxdnHat) startCall(c nxdnCall, o hatOut) {
	o.start(c.header())
	n.rxOn, n.rxIdent, n.rxCall = true, true, c
}

// play sends voice frames, or holds them while the caller is not known.
func (n *nxdnHat) play(frames [][7]byte, o hatOut) {
	if n.rxOn {
		for _, f := range frames {
			o.voice(f[:])
		}
		return
	}
	for _, f := range frames {
		n.hold.add(o.at(), f[:])
	}
	if len(frames) == 0 {
		n.hold.add(o.at())
	}
	if n.hold.full() {
		n.startAnon(o)
	}
}

// startAnon starts a held call from unit 0 to 0.
func (n *nxdnHat) startAnon(o hatOut) {
	n.hold.release(anonHeader, o)
	n.rxOn, n.rxIdent, n.rxCall = true, false, nxdnCall{}
}

// finish ends the transmission: a held one goes out as a call from unit 0.
func (n *nxdnHat) finish(o hatOut) {
	if n.hold.on {
		n.startAnon(o)
	}
	if n.rxOn {
		o.end()
	}
	n.sacch.reset()
}

func (n *nxdnHat) tick(o hatOut) {
	switch {
	case n.hold.silent(o.at(), o.timeout()):
		n.finish(o) // the transmission ended unheard
	case n.hold.due(o.at(), nxdnLateHold):
		n.startAnon(o)
	}
}

func (n *nxdnHat) frameOf(p [air.PayloadLen]byte) []byte {
	out, _ := NXDNData(payloadToRF(p))
	return out
}

func (n *nxdnHat) txStart(h network.CallHeader) [][]byte {
	n.l3 = air.NewVCall(uint16(h.SrcID), uint16(h.TG), !h.Private)
	n.pos, n.buf = 0, nil
	return [][]byte{n.frameOf(air.BuildHeader(n.l3, n.ran))}
}

func (n *nxdnHat) sendVoice() []byte {
	var f [4][7]byte
	copy(f[:], n.buf)
	p := air.BuildVoice(n.l3, n.ran, n.pos, f)
	n.pos = (n.pos + 1) & 3
	n.buf = n.buf[:0]
	return n.frameOf(p)
}

func (n *nxdnHat) txVoice(data []byte) [][]byte {
	var a [7]byte
	copy(a[:], data)
	a[6] &= 0x80
	n.buf = append(n.buf, a)
	if len(n.buf) == 4 {
		return [][]byte{n.sendVoice()}
	}
	return nil
}

func (n *nxdnHat) txEnd() [][]byte {
	var out [][]byte
	if len(n.buf) > 0 {
		var sil [7]byte
		copy(sil[:], dmr.SilenceAMBE[:])
		sil[6] &= 0x80
		for len(n.buf) < 4 {
			n.buf = append(n.buf, sil)
		}
		out = append(out, n.sendVoice())
	}
	return append(out, n.frameOf(air.BuildHeader(n.l3.TxRel(), n.ran)))
}
