package thumb

import (
	"math"
	"math/bits"
	"unsafe"
)

// run carries out the code at pc until it returns to exit.
func (m *Machine) run(pc uint32, limit int) error {
	var (
		r   = &m.r
		ram = m.ram
		f   = m.flags
		ops = m.ops
		i   int32
	)
	// This is where the time goes. & 31 is for the compiler: it then needs no
	// check of the index. The memory is read and written in place, words also
	// where they are not aligned: all processors this is built for are little
	// endian and can do that.
jump:
	if pc == exit|1 {
		m.flags = f
		return nil
	}
	if i = m.translated(pc); i == 0 {
		if pc-ROMBase >= uint32(len(m.rom)) {
			return &Fault{"jump to a wrong address", pc}
		}
		i = m.translate(pc &^ 1)
		ops = m.ops
	}
	if pc&1 == 0 {
		return &Fault{"jump to code of another kind", pc}
	}
	for {
		o := &ops[i]
		i++
		switch o.code {
		case opStub:
			to := m.translated(o.imm)
			if to == 0 {
				from, at := o.to, i-1
				to = m.translate(o.imm)
				ops = m.ops
				ops[from].to = to
				ops[at] = op{code: opB, to: to}
			} else {
				ops[o.to].to = to
				*o = op{code: opB, to: to}
			}
			i = to

		case opMovI:
			r[o.d&31] = o.imm
		case opMov:
			r[o.d&31] = r[o.n&31]
		case opMvn:
			r[o.d&31] = ^r[o.n&31]
		case opAdd:
			r[o.d&31] = r[o.n&31] + r[o.m&31]
		case opAddI:
			r[o.d&31] = r[o.n&31] + o.imm
		case opSub:
			r[o.d&31] = r[o.n&31] - r[o.m&31]
		case opRsbI:
			r[o.d&31] = o.imm - r[o.n&31]
		case opAnd:
			r[o.d&31] = r[o.n&31] & r[o.m&31]
		case opAndI:
			r[o.d&31] = r[o.n&31] & o.imm
		case opOrr:
			r[o.d&31] = r[o.n&31] | r[o.m&31]
		case opOrrI:
			r[o.d&31] = r[o.n&31] | o.imm
		case opEor:
			r[o.d&31] = r[o.n&31] ^ r[o.m&31]
		case opEorI:
			r[o.d&31] = r[o.n&31] ^ o.imm
		case opBic:
			r[o.d&31] = r[o.n&31] &^ r[o.m&31]
		case opAdc:
			r[o.d&31] = r[o.n&31] + r[o.m&31] + f.c
		case opSbc:
			r[o.d&31] = r[o.n&31] + ^r[o.m&31] + f.c
		case opAddS:
			a, b := r[o.n&31], r[o.m&31]
			v := a + b
			r[o.d&31] = v
			f = flags{v, below(v, a), (a ^ v) & (b ^ v)}
		case opAddSI:
			a, b := r[o.n&31], o.imm
			v := a + b
			r[o.d&31] = v
			f = flags{v, below(v, a), (a ^ v) & (b ^ v)}
		case opSubS:
			a, b := r[o.n&31], r[o.m&31]
			v := a - b
			r[o.d&31] = v
			f = flags{v, below(a, b) ^ 1, (a ^ b) & (a ^ v)}
		case opSubSI:
			a, b := r[o.n&31], o.imm
			v := a - b
			r[o.d&31] = v
			f = flags{v, below(a, b) ^ 1, (a ^ b) & (a ^ v)}
		case opAdcS:
			a, b := r[o.n&31], r[o.m&31]
			sum := uint64(a) + uint64(b) + uint64(f.c)
			v := uint32(sum)
			r[o.d&31] = v
			f = flags{v, uint32(sum >> 32), (a ^ v) & (b ^ v)}
		case opSbcS:
			a, b := r[o.n&31], ^r[o.m&31]
			sum := uint64(a) + uint64(b) + uint64(f.c)
			v := uint32(sum)
			r[o.d&31] = v
			f = flags{v, uint32(sum >> 32), (a ^ v) & (b ^ v)}

		case opLslI:
			r[o.d&31] = r[o.n&31] << (o.imm & 31)
		case opLsrI:
			r[o.d&31] = r[o.n&31] >> (o.imm & 31)
		case opAsrI:
			r[o.d&31] = uint32(int32(r[o.n&31]) >> (o.imm & 31))
		case opRorI:
			r[o.d&31] = bits.RotateLeft32(r[o.n&31], -int(o.imm))
		case opRrx:
			r[o.d&31] = r[o.n&31]>>1 | f.c<<31
		case opLsl:
			r[o.d&31] = r[o.n&31] << (r[o.m&31] & 255)
		case opLsr:
			r[o.d&31] = r[o.n&31] >> (r[o.m&31] & 255)
		case opAsr:
			r[o.d&31] = uint32(int32(r[o.n&31]) >> (r[o.m&31] & 255))
		case opRor:
			r[o.d&31] = bits.RotateLeft32(r[o.n&31], -int(r[o.m&31]&31))

		case opNZ:
			f.nz = r[o.n&31]
		case opC:
			f.c = r[o.n&31] >> (o.imm & 31) & 1
		case opCI:
			f.c = o.imm
		case opCLsl:
			if by := r[o.m&31] & 255; by != 0 {
				f.c = uint32(uint64(r[o.n&31]) << by >> 32 & 1)
			}
		case opCLsr:
			if by := r[o.m&31] & 255; by != 0 {
				f.c = r[o.n&31] >> (by - 1) & 1
			}
		case opCAsr:
			if by := r[o.m&31] & 255; by != 0 {
				f.c = uint32(int32(r[o.n&31])>>(by-1)) & 1
			}
		case opCRor:
			if by := r[o.m&31] & 255; by != 0 {
				f.c = r[o.n&31] >> ((by - 1) & 31) & 1
			}

		case opAddLsl:
			r[o.d&31] = r[o.n&31] + r[o.m&31]<<(o.imm&31)
		case opAddAsr:
			r[o.d&31] = r[o.n&31] + uint32(int32(r[o.m&31])>>(o.imm&31))
		case opSubAsr:
			r[o.d&31] = r[o.n&31] - uint32(int32(r[o.m&31])>>(o.imm&31))
		case opRsbLsl:
			r[o.d&31] = r[o.m&31]<<(o.imm&31) - r[o.n&31]

		case opSxth:
			r[o.d&31] = uint32(int16(r[o.n&31]))
		case opSxtb:
			r[o.d&31] = uint32(int8(r[o.n&31]))
		case opSbfx:
			r[o.d&31] = uint32(int32(r[o.n&31]<<(o.m&31)) >> (o.a & 31))
		case opUbfx:
			r[o.d&31] = r[o.n&31] << (o.m & 31) >> (o.a & 31)
		case opBfi:
			r[o.d&31] = r[o.d&31]&^o.imm | r[o.n&31]<<(o.a&31)&o.imm
		case opPkhbt:
			r[o.d&31] = r[o.n&31]&0xffff | r[o.m&31]<<(o.imm&31)&^0xffff
		case opPkhtb:
			r[o.d&31] = r[o.n&31]&^0xffff | uint32(int32(r[o.m&31])>>(o.imm&31))&0xffff
		case opClz:
			r[o.d&31] = uint32(bits.LeadingZeros32(r[o.n&31]))
		case opRbit:
			r[o.d&31] = bits.Reverse32(r[o.n&31])
		case opRev:
			r[o.d&31] = bits.ReverseBytes32(r[o.n&31])
		case opRev16:
			r[o.d&31] = bits.RotateLeft32(bits.ReverseBytes32(r[o.n&31]), 16)
		case opRevsh:
			r[o.d&31] = uint32(int16(bits.ReverseBytes16(uint16(r[o.n&31]))))

		case opMul:
			r[o.d&31] = r[o.n&31] * r[o.m&31]
		case opMla:
			r[o.d&31] = r[o.a&31] + r[o.n&31]*r[o.m&31]
		case opMls:
			r[o.d&31] = r[o.a&31] - r[o.n&31]*r[o.m&31]
		case opSmul:
			r[o.d&31] = uint32(half(r[o.n&31], o.imm) * half(r[o.m&31], o.imm>>8))
		case opSmla:
			r[o.d&31] = r[o.a&31] + uint32(half(r[o.n&31], o.imm)*half(r[o.m&31], o.imm>>8))
		case opSmulw:
			r[o.d&31] = uint32(int64(int32(r[o.n&31])) * int64(half(r[o.m&31], o.imm>>8)) >> 16)
		case opSmlaw:
			r[o.d&31] = r[o.a&31] + uint32(int64(int32(r[o.n&31]))*int64(half(r[o.m&31], o.imm>>8))>>16)
		case opSmuad:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			r[o.d&31] = uint32(b + t)
		case opSmusd:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			r[o.d&31] = uint32(b - t)
		case opSmlad:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			r[o.d&31] = r[o.a&31] + uint32(b+t)
		case opSmlsd:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			r[o.d&31] = r[o.a&31] + uint32(b-t)
		case opSmmul:
			r[o.d&31] = uint32((product(r[o.n&31], r[o.m&31]) + int64(o.imm)) >> 32)
		case opSmmla:
			r[o.d&31] = uint32((int64(r[o.a&31])<<32 + product(r[o.n&31], r[o.m&31]) + int64(o.imm)) >> 32)
		case opSmmls:
			r[o.d&31] = uint32((int64(r[o.a&31])<<32 - product(r[o.n&31], r[o.m&31]) + int64(o.imm)) >> 32)
		case opUmull:
			r[o.a&31], r[o.d&31] = bits.Mul32(r[o.n&31], r[o.m&31])
		case opSmull:
			v := product(r[o.n&31], r[o.m&31])
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opUmlal:
			v := uint64(r[o.a&31])<<32 + uint64(r[o.d&31]) + uint64(r[o.n&31])*uint64(r[o.m&31])
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opUmaal:
			v := uint64(r[o.a&31]) + uint64(r[o.d&31]) + uint64(r[o.n&31])*uint64(r[o.m&31])
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opSmlal:
			v := long(r[o.a&31], r[o.d&31]) + product(r[o.n&31], r[o.m&31])
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opSmlalxy:
			v := long(r[o.a&31], r[o.d&31]) + int64(half(r[o.n&31], o.imm)*half(r[o.m&31], o.imm>>8))
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opSmlald:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			v := long(r[o.a&31], r[o.d&31]) + int64(b) + int64(t)
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opSmlsld:
			n, m := r[o.n&31], bits.RotateLeft32(r[o.m&31], int(o.imm))
			b, t := half(n, 0)*half(m, 0), half(n, 16)*half(m, 16)
			v := long(r[o.a&31], r[o.d&31]) + int64(b) - int64(t)
			r[o.d&31], r[o.a&31] = uint32(v), uint32(v>>32)
		case opSdiv:
			if by := int32(r[o.m&31]); by != 0 { // by 0, the processor gives 0
				r[o.d&31] = uint32(int32(r[o.n&31]) / by)
			} else {
				r[o.d&31] = 0
			}
		case opUdiv:
			if by := r[o.m&31]; by != 0 {
				r[o.d&31] = r[o.n&31] / by
			} else {
				r[o.d&31] = 0
			}

		case opQadd:
			r[o.d&31] = saturate(int64(int32(r[o.n&31])) + int64(int32(r[o.m&31])))
		case opQsub:
			r[o.d&31] = saturate(int64(int32(r[o.n&31])) - int64(int32(r[o.m&31])))
		case opQdadd:
			twice := saturate(2 * int64(int32(r[o.m&31])))
			r[o.d&31] = saturate(int64(int32(r[o.n&31])) + int64(int32(twice)))
		case opQdsub:
			twice := saturate(2 * int64(int32(r[o.m&31])))
			r[o.d&31] = saturate(int64(int32(r[o.n&31])) - int64(int32(twice)))
		case opSsat:
			top := int32(1)<<((o.a-1)&31) - 1
			r[o.d&31] = uint32(min(max(int32(r[o.n&31]), ^top), top))
		case opUsat:
			r[o.d&31] = uint32(min(max(int32(r[o.n&31]), 0), 1<<(o.a&31)-1))
		case opSadd16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = (a+b)&0xffff | (a&^0xffff + b&^0xffff)
		case opSsub16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = (a-b)&0xffff | (a&^0xffff - b&^0xffff)
		case opQadd16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = pack(saturate16(half(a, 0)+half(b, 0)), saturate16(half(a, 16)+half(b, 16)))
		case opQsub16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = pack(saturate16(half(a, 0)-half(b, 0)), saturate16(half(a, 16)-half(b, 16)))
		case opShadd16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = pack((half(a, 0)+half(b, 0))>>1, (half(a, 16)+half(b, 16))>>1)
		case opShsub16:
			a, b := r[o.n&31], r[o.m&31]
			r[o.d&31] = pack((half(a, 0)-half(b, 0))>>1, (half(a, 16)-half(b, 16))>>1)

		case opLdr:
			at := r[o.n&31] + o.imm
			if off := at - RAMBase; off <= RAMSize-4 {
				r[o.d&31] = *(*uint32)(unsafe.Pointer(&ram[off]))
			} else if v, ok := m.load(at, 4); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrh:
			at := r[o.n&31] + o.imm
			if off := at - RAMBase; off <= RAMSize-2 {
				r[o.d&31] = uint32(*(*uint16)(unsafe.Pointer(&ram[off])))
			} else if v, ok := m.load(at, 2); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrsh:
			at := r[o.n&31] + o.imm
			if off := at - RAMBase; off <= RAMSize-2 {
				r[o.d&31] = uint32(int16(*(*uint16)(unsafe.Pointer(&ram[off]))))
			} else if v, ok := m.load(at, 2); ok {
				r[o.d&31] = uint32(int16(v))
			} else {
				return &Fault{"load", at}
			}
		case opLdrb:
			at := r[o.n&31] + o.imm
			if v, ok := m.load(at, 1); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrsb:
			at := r[o.n&31] + o.imm
			if v, ok := m.load(at, 1); ok {
				r[o.d&31] = uint32(int8(v))
			} else {
				return &Fault{"load", at}
			}
		case opStr:
			at := r[o.n&31] + o.imm
			off := at - RAMBase
			if off > RAMSize-4 {
				return &Fault{"store", at}
			}
			*(*uint32)(unsafe.Pointer(&ram[off])) = r[o.d&31]
		case opStrh:
			at := r[o.n&31] + o.imm
			off := at - RAMBase
			if off > RAMSize-2 {
				return &Fault{"store", at}
			}
			*(*uint16)(unsafe.Pointer(&ram[off])) = uint16(r[o.d&31])
		case opStrb:
			at := r[o.n&31] + o.imm
			off := at - RAMBase
			if off >= RAMSize {
				return &Fault{"store", at}
			}
			ram[off] = byte(r[o.d&31])

		case opLdrP:
			at := r[o.n&31]
			r[o.n&31] = at + o.imm
			if off := at - RAMBase; off <= RAMSize-4 {
				r[o.d&31] = *(*uint32)(unsafe.Pointer(&ram[off]))
			} else if v, ok := m.load(at, 4); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrhP:
			at := r[o.n&31]
			r[o.n&31] = at + o.imm
			if off := at - RAMBase; off <= RAMSize-2 {
				r[o.d&31] = uint32(*(*uint16)(unsafe.Pointer(&ram[off])))
			} else if v, ok := m.load(at, 2); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrshP:
			at := r[o.n&31]
			r[o.n&31] = at + o.imm
			if off := at - RAMBase; off <= RAMSize-2 {
				r[o.d&31] = uint32(int16(*(*uint16)(unsafe.Pointer(&ram[off]))))
			} else if v, ok := m.load(at, 2); ok {
				r[o.d&31] = uint32(int16(v))
			} else {
				return &Fault{"load", at}
			}
		case opStrP:
			at := r[o.n&31]
			off := at - RAMBase
			if off > RAMSize-4 {
				return &Fault{"store", at}
			}
			*(*uint32)(unsafe.Pointer(&ram[off])) = r[o.d&31]
			r[o.n&31] = at + o.imm
		case opStrhP:
			at := r[o.n&31]
			off := at - RAMBase
			if off > RAMSize-2 {
				return &Fault{"store", at}
			}
			*(*uint16)(unsafe.Pointer(&ram[off])) = uint16(r[o.d&31])
			r[o.n&31] = at + o.imm
		case opLdrd:
			at := r[o.n&31] + o.imm
			if off := at - RAMBase; off <= RAMSize-8 {
				r[o.d&31] = *(*uint32)(unsafe.Pointer(&ram[off]))
				r[o.a&31] = *(*uint32)(unsafe.Pointer(&ram[off+4]))
			} else if v, ok := m.load(at, 4); !ok {
				return &Fault{"load", at}
			} else if v2, ok := m.load(at+4, 4); !ok {
				return &Fault{"load", at + 4}
			} else {
				r[o.d&31], r[o.a&31] = v, v2
			}

		case opLdrR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			if off := at - RAMBase; off <= RAMSize-4 {
				r[o.d&31] = *(*uint32)(unsafe.Pointer(&ram[off]))
			} else if v, ok := m.load(at, 4); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrhR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			if v, ok := m.load(at, 2); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrshR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			if off := at - RAMBase; off <= RAMSize-2 {
				r[o.d&31] = uint32(int16(*(*uint16)(unsafe.Pointer(&ram[off]))))
			} else if v, ok := m.load(at, 2); ok {
				r[o.d&31] = uint32(int16(v))
			} else {
				return &Fault{"load", at}
			}
		case opLdrbR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			if v, ok := m.load(at, 1); ok {
				r[o.d&31] = v
			} else {
				return &Fault{"load", at}
			}
		case opLdrsbR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			if v, ok := m.load(at, 1); ok {
				r[o.d&31] = uint32(int8(v))
			} else {
				return &Fault{"load", at}
			}
		case opStrR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			off := at - RAMBase
			if off > RAMSize-4 {
				return &Fault{"store", at}
			}
			*(*uint32)(unsafe.Pointer(&ram[off])) = r[o.d&31]
		case opStrhR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			off := at - RAMBase
			if off > RAMSize-2 {
				return &Fault{"store", at}
			}
			*(*uint16)(unsafe.Pointer(&ram[off])) = uint16(r[o.d&31])
		case opStrbR:
			at := r[o.n&31] + r[o.m&31]<<(o.imm&31)
			off := at - RAMBase
			if off >= RAMSize {
				return &Fault{"store", at}
			}
			ram[off] = byte(r[o.d&31])

		case opLdm:
			at := r[o.n&31]
			for list := o.imm; list != 0; list &= list - 1 {
				v, off := uint32(0), at-RAMBase
				if off <= RAMSize-4 {
					v = *(*uint32)(unsafe.Pointer(&ram[off]))
				} else if v2, ok := m.load(at, 4); ok {
					v = v2
				} else {
					return &Fault{"load", at}
				}
				r[bits.TrailingZeros32(list)&31] = v
				at += 4
			}
		case opStm:
			at := r[o.n&31]
			for list := o.imm; list != 0; list &= list - 1 {
				off := at - RAMBase
				if off > RAMSize-4 {
					return &Fault{"store", at}
				}
				*(*uint32)(unsafe.Pointer(&ram[off])) = r[bits.TrailingZeros32(list)&31]
				at += 4
			}

		case opB:
			i = o.to
			goto taken
		case opBl:
			r[regLR] = o.imm
			i = o.to
			goto taken
		case opBlx:
			pc = r[o.n&31]
			r[regLR] = o.imm
			goto jump
		case opBx:
			pc = r[o.n&31]
			goto jump

		case opEq:
			if f.nz == 0 {
				i = o.to
				goto taken
			}
		case opNe:
			if f.nz != 0 {
				i = o.to
				goto taken
			}
		case opCs:
			if f.c != 0 {
				i = o.to
				goto taken
			}
		case opCc:
			if f.c == 0 {
				i = o.to
				goto taken
			}
		case opMi:
			if int32(f.nz) < 0 {
				i = o.to
				goto taken
			}
		case opPl:
			if int32(f.nz) >= 0 {
				i = o.to
				goto taken
			}
		case opVs:
			if int32(f.v) < 0 {
				i = o.to
				goto taken
			}
		case opVc:
			if int32(f.v) >= 0 {
				i = o.to
				goto taken
			}
		case opHi:
			if f.c != 0 && f.nz != 0 {
				i = o.to
				goto taken
			}
		case opLs:
			if f.c == 0 || f.nz == 0 {
				i = o.to
				goto taken
			}
		case opGe:
			if int32(f.nz^f.v) >= 0 {
				i = o.to
				goto taken
			}
		case opLt:
			if int32(f.nz^f.v) < 0 {
				i = o.to
				goto taken
			}
		case opGt:
			if int32(f.nz^f.v) >= 0 && f.nz != 0 {
				i = o.to
				goto taken
			}
		case opLe:
			if int32(f.nz^f.v) < 0 || f.nz == 0 {
				i = o.to
				goto taken
			}

		case opSubSNe:
			a, b := r[o.n&31], r[o.m&31]
			v := a - b
			r[o.d&31] = v
			f = flags{v, below(a, b) ^ 1, (a ^ b) & (a ^ v)}
			if v != 0 {
				i = o.to
				goto taken
			}
		case opSubSINe:
			a, b := r[o.n&31], o.imm
			v := a - b
			r[o.d&31] = v
			f = flags{v, below(a, b) ^ 1, (a ^ b) & (a ^ v)}
			if v != 0 {
				i = o.to
				goto taken
			}

		case opEqR:
			if r[o.n&31] == r[o.m&31] {
				i = o.to
				goto taken
			}
		case opNeR:
			if r[o.n&31] != r[o.m&31] {
				i = o.to
				goto taken
			}
		case opCsR:
			if r[o.n&31] >= r[o.m&31] {
				i = o.to
				goto taken
			}
		case opCcR:
			if r[o.n&31] < r[o.m&31] {
				i = o.to
				goto taken
			}
		case opHiR:
			if r[o.n&31] > r[o.m&31] {
				i = o.to
				goto taken
			}
		case opLsR:
			if r[o.n&31] <= r[o.m&31] {
				i = o.to
				goto taken
			}
		case opGeR:
			if int32(r[o.n&31]) >= int32(r[o.m&31]) {
				i = o.to
				goto taken
			}
		case opLtR:
			if int32(r[o.n&31]) < int32(r[o.m&31]) {
				i = o.to
				goto taken
			}
		case opGtR:
			if int32(r[o.n&31]) > int32(r[o.m&31]) {
				i = o.to
				goto taken
			}
		case opLeR:
			if int32(r[o.n&31]) <= int32(r[o.m&31]) {
				i = o.to
				goto taken
			}

		case opEqI:
			if r[o.n&31] == o.imm {
				i = o.to
				goto taken
			}
		case opNeI:
			if r[o.n&31] != o.imm {
				i = o.to
				goto taken
			}
		case opCsI:
			if r[o.n&31] >= o.imm {
				i = o.to
				goto taken
			}
		case opCcI:
			if r[o.n&31] < o.imm {
				i = o.to
				goto taken
			}
		case opHiI:
			if r[o.n&31] > o.imm {
				i = o.to
				goto taken
			}
		case opLsI:
			if r[o.n&31] <= o.imm {
				i = o.to
				goto taken
			}
		case opGeI:
			if int32(r[o.n&31]) >= int32(o.imm) {
				i = o.to
				goto taken
			}
		case opLtI:
			if int32(r[o.n&31]) < int32(o.imm) {
				i = o.to
				goto taken
			}
		case opGtI:
			if int32(r[o.n&31]) > int32(o.imm) {
				i = o.to
				goto taken
			}
		case opLeI:
			if int32(r[o.n&31]) <= int32(o.imm) {
				i = o.to
				goto taken
			}

		default:
			return &Fault{"unknown instruction", o.imm}
		}
		continue
	taken:
		if limit--; limit < 0 {
			return ErrTooLong
		}
	}
}

// half is 16 bits of v from bit by&16 on, with their sign.
func half(v, by uint32) int32 { return int32(int16(v >> (by & 16))) }

// below is 1 if a < b, else 0.
func below(a, b uint32) (c uint32) {
	if a < b {
		c = 1
	}
	return c
}

func product(n, m uint32) int64 { return int64(int32(n)) * int64(int32(m)) }

func long(hi, lo uint32) int64 { return int64(hi)<<32 | int64(lo) }

func pack(b, t int32) uint32 { return uint32(b)&0xffff | uint32(t)<<16 }

func saturate(v int64) uint32 {
	return uint32(min(max(v, math.MinInt32), math.MaxInt32))
}

func saturate16(v int32) int32 { return min(max(v, math.MinInt16), math.MaxInt16) }
