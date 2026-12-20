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

	rxOn   bool
	rxCall nxdnCall // the units of the call on the air

	l3  air.Layer3
	pos int
	buf [][7]byte
}

func (n *nxdnHat) codec() network.Codec { return network.CodecAMBE }
func (n *nxdnHat) size() int            { return 7 }
func (n *nxdnHat) space(s Status) int   { return s.NXDNSpace }
func (n *nxdnHat) rxReset()             { n.rxOn, n.rxCall = false, nxdnCall{} }

// nxdnCall is who a call is from and to. A VCALL that names another call (a
// new caller, destination or call type) means the old call's TX release was
// lost: it ends the old call and starts the new one.
type nxdnCall struct {
	src, dst uint16
	group    bool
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
// ok is false when the sync word or the LICH is wrong.
func rfToPayload(rf []byte) (p [air.PayloadLen]byte, ok bool) {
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
		return p, false
	}
	l, lok := air.DecodeLICH(fr)
	if !lok {
		return p, false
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
				d, _ := dmr.DecodeAMBE(a)
				f[k] = d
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
	return p, true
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

func (n *nxdnHat) rx(data []byte, lost bool, o hatOut) {
	if lost {
		if n.rxOn {
			o.end()
		}
		return
	}
	if len(data) != air.FrameBytes {
		return
	}
	p, ok := rfToPayload(data)
	if !ok {
		return
	}
	pr, err := air.ParsePayload(p[:])
	if err != nil {
		return
	}
	startCall := func(src, dst uint16, group bool) {
		o.start(network.CallHeader{Src: strconv.Itoa(int(src)), SrcID: uint32(src),
			TG: uint32(dst), Private: !group})
		n.rxOn, n.rxCall = true, nxdnCall{src, dst, group}
	}
	voice := func() {
		for _, f := range pr.Frames {
			o.voice(f[:])
		}
	}
	// vcall starts the call of a VCALL message (a header, or a FACCH1
	// stolen from a voice frame), ending another call first.
	vcall := func(l3 air.Layer3) {
		if n.rxOn && n.rxCall != (nxdnCall{l3.Src(), l3.Dst(), l3.IsGroup()}) {
			o.end()
		}
		if !n.rxOn {
			startCall(l3.Src(), l3.Dst(), l3.IsGroup())
		}
	}
	switch pr.Kind {
	case air.KindVCall:
		vcall(pr.L3)
	case air.KindVoice:
		if pr.HasL3 && pr.L3.Type() == air.MsgVCall {
			// Late entry on a FACCH1 VCALL (CRC good) in one half: the
			// call gets its units; the other half's voice still goes out.
			vcall(pr.L3)
		}
		if !n.rxOn {
			// Late entry with no VCALL: the source is in the SACCH
			// superframe, which is not assembled here; the call starts
			// with unit 0.
			startCall(0, 0, true)
		}
		voice()
	case air.KindTxRel:
		if n.rxOn {
			voice()
			o.end()
		}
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
