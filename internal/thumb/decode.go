package thumb

import "math/bits"

// instr is one instruction as operations. A branch among them has the address
// it goes to in target.
type instr struct {
	addr uint32
	size uint32
	ops  []step
	end  bool // what comes after it is reached some other way, if at all

	// For an IT instruction, its condition and mask; else mask is 0.
	cond, mask uint32
}

type step struct {
	op
	target uint32
}

func (in *instr) emit(o op) { in.ops = append(in.ops, step{op: o}) }

func (in *instr) branch(o op, target uint32) { in.ops = append(in.ops, step{o, target}) }

func (in *instr) unknown() {
	in.ops = in.ops[:0]
	in.emit(op{code: opBad, imm: in.addr})
	in.end = true
}

// Data processing, by the numbers of the 32-bit instructions.
const (
	dpAnd = 0
	dpBic = 1
	dpOrr = 2 // MOV without n
	dpOrn = 3 // MVN without n
	dpEor = 4
	dpAdd = 8
	dpAdc = 10
	dpSbc = 11
	dpSub = 13
	dpRsb = 14
)

// decode reads the instruction at addr. Inside an IT block, most short
// instructions leave the flags alone.
func (m *Machine) decode(addr uint32, inIT bool) (in instr) {
	in = instr{addr: addr, size: 2}
	w, ok := m.load(addr, 2)
	if !ok || addr >= RAMBase {
		in.unknown()
		return in
	}
	if w>>11 >= 0b11101 {
		w2, ok := m.load(addr+2, 2)
		if !ok {
			in.unknown()
			return in
		}
		in.size = 4
		if !m.long(&in, w, w2) {
			in.unknown()
		}
	} else if !m.short(&in, w, !inIT) {
		in.unknown()
	}
	for _, o := range in.ops {
		// The program counter is dealt with where it is allowed.
		if o.code != opBad && (o.d == regPC && writes(o.code) || o.n == regPC || o.m == regPC && !numberM(o.code)) {
			in.unknown()
			break
		}
	}
	return in
}

// writes reports whether the operation has a result in d.
func writes(c code) bool {
	return !(c >= opStr && c <= opStrb || c >= opStrR && c <= opStrbR || c == opLdm || c == opStm || c >= opB || c == opNZ || c >= opC && c <= opCRor)
}

// numberM reports whether m is a number and not a register.
func numberM(c code) bool { return c == opSbfx || c == opUbfx }

func reg3(w uint32, at uint) uint8 { return uint8(w >> at & 7) }
func reg4(w uint32, at uint) uint8 { return uint8(w >> at & 15) }

func signed(v uint32, bits uint) uint32 { return uint32(int32(v<<(32-bits)) >> (32 - bits)) }

// shifted emits a shift of register n by a constant, as instructions give it,
// into d; with carry, also the carry flag it leaves.
func (in *instr) shifted(d, n uint8, kind, by uint32, carry bool) {
	c := func(bit uint32) {
		if carry {
			in.emit(op{code: opC, n: n, imm: bit})
		}
	}
	switch {
	case kind == 0 && by == 0:
		if d != n {
			in.emit(op{code: opMov, d: d, n: n})
		}
	case kind == 0:
		c(32 - by)
		in.emit(op{code: opLslI, d: d, n: n, imm: by})
	case kind == 1 && by == 0: // means 32
		c(31)
		in.emit(op{code: opMovI, d: d})
	case kind == 1:
		c(by - 1)
		in.emit(op{code: opLsrI, d: d, n: n, imm: by})
	case kind == 2:
		if by == 0 { // means 32
			c(31)
			by = 31
		} else {
			c(by - 1)
		}
		in.emit(op{code: opAsrI, d: d, n: n, imm: by})
	case by == 0:
		in.emit(op{code: opRrx, d: tmp, n: n})
		c(0)
		in.emit(op{code: opMov, d: d, n: tmp})
	default:
		c(by - 1)
		in.emit(op{code: opRorI, d: d, n: n, imm: by})
	}
}

// operand is the register that holds rm after a shift.
func (in *instr) operand(rm uint8, kind, by uint32, carry bool) uint8 {
	if kind == 0 && by == 0 {
		return rm
	}
	in.shifted(tmp, rm, kind, by, carry)
	return tmp
}

// data emits an operation on two registers. d is void for one that is only
// for its flags.
func (in *instr) data(what uint32, set bool, d, n, m uint8) bool {
	pick := func(plain, flags code) code {
		if set {
			return flags
		}
		return plain
	}
	logic := func(c code, n, m uint8) {
		in.emit(op{code: c, d: d, n: n, m: m})
		if set {
			in.emit(op{code: opNZ, n: d})
		}
	}
	switch what {
	case dpAnd:
		logic(opAnd, n, m)
	case dpBic:
		logic(opBic, n, m)
	case dpOrr:
		if n == regPC {
			logic(opMov, m, 0)
		} else {
			logic(opOrr, n, m)
		}
	case dpOrn:
		if n == regPC {
			logic(opMvn, m, 0)
		} else {
			in.emit(op{code: opMvn, d: tmp2, n: m})
			logic(opOrr, n, tmp2)
		}
	case dpEor:
		logic(opEor, n, m)
	case dpAdd:
		in.emit(op{code: pick(opAdd, opAddS), d: d, n: n, m: m})
	case dpAdc:
		in.emit(op{code: pick(opAdc, opAdcS), d: d, n: n, m: m})
	case dpSbc:
		in.emit(op{code: pick(opSbc, opSbcS), d: d, n: n, m: m})
	case dpSub:
		in.emit(op{code: pick(opSub, opSubS), d: d, n: n, m: m})
	case dpRsb:
		in.emit(op{code: pick(opSub, opSubS), d: d, n: m, m: n})
	default:
		return false
	}
	return true
}

// dataI is data with a constant.
func (in *instr) dataI(what uint32, set bool, d, n uint8, imm uint32) bool {
	logic := func(c code, imm uint32) {
		in.emit(op{code: c, d: d, n: n, imm: imm})
		if set {
			in.emit(op{code: opNZ, n: d})
		}
	}
	if n == regPC {
		n = 0
		switch what {
		case dpOrr:
			logic(opMovI, imm)
			return true
		case dpOrn:
			logic(opMovI, ^imm)
			return true
		}
		return false
	}
	switch what {
	case dpAnd:
		logic(opAndI, imm)
	case dpBic:
		logic(opAndI, ^imm)
	case dpOrr:
		logic(opOrrI, imm)
	case dpOrn:
		logic(opOrrI, ^imm)
	case dpEor:
		logic(opEorI, imm)
	case dpAdd:
		if set {
			in.emit(op{code: opAddSI, d: d, n: n, imm: imm})
		} else {
			in.emit(op{code: opAddI, d: d, n: n, imm: imm})
		}
	case dpSub:
		if set {
			in.emit(op{code: opSubSI, d: d, n: n, imm: imm})
		} else {
			in.emit(op{code: opAddI, d: d, n: n, imm: -imm})
		}
	case dpRsb:
		if !set {
			in.emit(op{code: opRsbI, d: d, n: n, imm: imm})
			break
		}
		fallthrough
	default:
		in.emit(op{code: opMovI, d: tmp, imm: imm})
		return in.data(what, set, d, n, tmp)
	}
	return true
}

// shiftBy emits a shift by a register.
func (in *instr) shiftBy(kind uint32, set bool, d, n, m uint8) {
	if set {
		in.emit(op{code: opCLsl + code(kind), n: n, m: m})
	}
	in.emit(op{code: opLsl + code(kind), d: d, n: n, m: m})
	if set {
		in.emit(op{code: opNZ, n: d})
	}
}

// loadMany emits a load of several registers from n up. If the program counter
// is one of them, jump is to follow.
func (in *instr) loadMany(n uint8, list uint32) {
	if list>>regPC&1 != 0 {
		list = list&^(1<<regPC) | 1<<tmp
	}
	in.emit(op{code: opLdm, n: n, imm: list})
}

func (in *instr) jump(list uint32) {
	if list>>regPC&1 != 0 {
		in.emit(op{code: opBx, n: tmp})
		in.end = true
	}
}

// short is for the instructions of 16 bits.
func (m *Machine) short(in *instr, w uint32, set bool) bool {
	pc := in.addr + 4
	d, n := reg3(w, 0), reg3(w, 3)
	nz := func(r uint8) {
		if set {
			in.emit(op{code: opNZ, n: r})
		}
	}
	switch w >> 11 {
	case 0, 1, 2:
		in.shifted(d, n, w>>11, w>>6&31, set)
		nz(d)
	case 3:
		what := uint32(dpAdd)
		if w>>9&1 != 0 {
			what = dpSub
		}
		if w>>10&1 != 0 {
			return in.dataI(what, set, d, n, w>>6&7)
		}
		return in.data(what, set, d, n, reg3(w, 6))
	case 4:
		in.emit(op{code: opMovI, d: reg3(w, 8), imm: w & 255})
		nz(reg3(w, 8))
	case 5:
		return in.dataI(dpSub, true, void, reg3(w, 8), w&255)
	case 6:
		return in.dataI(dpAdd, set, reg3(w, 8), reg3(w, 8), w&255)
	case 7:
		return in.dataI(dpSub, set, reg3(w, 8), reg3(w, 8), w&255)
	case 8:
		if w>>10&1 == 0 {
			return in.shortData(w>>6&15, set, d, n)
		}
		d, rm := uint8(w&7|w>>4&8), reg4(w, 3)
		switch w >> 8 & 3 {
		case 0:
			return in.data(dpAdd, false, d, d, rm)
		case 1:
			return in.data(dpSub, true, void, d, rm)
		case 2:
			in.emit(op{code: opMov, d: d, n: rm})
		case 3:
			if w>>7&1 != 0 {
				in.emit(op{code: opBlx, n: rm, imm: in.addr + 2 | 1})
			} else {
				in.emit(op{code: opBx, n: rm})
				in.end = true
			}
		}
	case 9:
		return m.literal(in, reg3(w, 8), pc&^3+w&255*4, opLdr)
	case 10, 11:
		c := [8]code{opStrR, opStrhR, opStrbR, opLdrsbR, opLdrR, opLdrhR, opLdrbR, opLdrshR}[w>>9&7]
		in.emit(op{code: c, d: d, n: n, m: reg3(w, 6)})
	case 12:
		in.emit(op{code: opStr, d: d, n: n, imm: w >> 6 & 31 * 4})
	case 13:
		in.emit(op{code: opLdr, d: d, n: n, imm: w >> 6 & 31 * 4})
	case 14:
		in.emit(op{code: opStrb, d: d, n: n, imm: w >> 6 & 31})
	case 15:
		in.emit(op{code: opLdrb, d: d, n: n, imm: w >> 6 & 31})
	case 16:
		in.emit(op{code: opStrh, d: d, n: n, imm: w >> 6 & 31 * 2})
	case 17:
		in.emit(op{code: opLdrh, d: d, n: n, imm: w >> 6 & 31 * 2})
	case 18:
		in.emit(op{code: opStr, d: reg3(w, 8), n: regSP, imm: w & 255 * 4})
	case 19:
		in.emit(op{code: opLdr, d: reg3(w, 8), n: regSP, imm: w & 255 * 4})
	case 20:
		in.emit(op{code: opMovI, d: reg3(w, 8), imm: pc&^3 + w&255*4})
	case 21:
		in.emit(op{code: opAddI, d: reg3(w, 8), n: regSP, imm: w & 255 * 4})
	case 22, 23:
		return in.misc(w)
	case 24, 25:
		n, list := reg3(w, 8), w&255
		if list == 0 {
			return false
		}
		size := uint32(4 * bits.OnesCount32(list))
		if w>>11 == 24 {
			in.emit(op{code: opStm, n: n, imm: list})
			in.emit(op{code: opAddI, d: n, n: n, imm: size})
			return true
		}
		in.loadMany(n, list)
		if list>>n&1 == 0 {
			in.emit(op{code: opAddI, d: n, n: n, imm: size})
		}
	case 26, 27:
		cond := w >> 8 & 15
		if cond >= 14 {
			return false
		}
		in.branch(op{code: opEq + code(cond)}, pc+signed(w, 8)*2)
	case 28:
		in.branch(op{code: opB}, pc+signed(w, 11)*2)
		in.end = true
	}
	return true
}

func (in *instr) shortData(what uint32, set bool, d, n uint8) bool {
	switch what {
	case 0:
		return in.data(dpAnd, set, d, d, n)
	case 1:
		return in.data(dpEor, set, d, d, n)
	case 2, 3, 4:
		in.shiftBy(what-2, set, d, d, n)
	case 5:
		return in.data(dpAdc, set, d, d, n)
	case 6:
		return in.data(dpSbc, set, d, d, n)
	case 7:
		in.shiftBy(3, set, d, d, n)
	case 8:
		return in.data(dpAnd, true, void, d, n)
	case 9:
		return in.dataI(dpRsb, set, d, n, 0)
	case 10:
		return in.data(dpSub, true, void, d, n)
	case 11:
		return in.data(dpAdd, true, void, d, n)
	case 12:
		return in.data(dpOrr, set, d, d, n)
	case 13:
		in.emit(op{code: opMul, d: d, n: d, m: n})
		if set {
			in.emit(op{code: opNZ, n: d})
		}
	case 14:
		return in.data(dpBic, set, d, d, n)
	case 15:
		return in.data(dpOrn, set, d, regPC, n)
	}
	return true
}

// misc is for the short instructions that begin with 1011.
func (in *instr) misc(w uint32) bool {
	d, n := reg3(w, 0), reg3(w, 3)
	switch w >> 8 & 15 {
	case 0:
		imm := w & 127 * 4
		if w>>7&1 != 0 {
			imm = -imm
		}
		in.emit(op{code: opAddI, d: regSP, n: regSP, imm: imm})
	case 1, 3, 9, 11:
		c := opEqI
		if w>>11&1 != 0 {
			c = opNeI
		}
		in.branch(op{code: c, n: d}, in.addr+4+w>>3&31*2+w>>9&1*64)
	case 2:
		switch w >> 6 & 3 {
		case 0:
			in.emit(op{code: opSxth, d: d, n: n})
		case 1:
			in.emit(op{code: opSxtb, d: d, n: n})
		case 2:
			in.emit(op{code: opAndI, d: d, n: n, imm: 0xffff})
		case 3:
			in.emit(op{code: opAndI, d: d, n: n, imm: 0xff})
		}
	case 4, 5:
		return in.push(w&255 | w>>8&1<<regLR)
	case 10:
		switch w >> 6 & 3 {
		case 0:
			in.emit(op{code: opRev, d: d, n: n})
		case 1:
			in.emit(op{code: opRev16, d: d, n: n})
		case 3:
			in.emit(op{code: opRevsh, d: d, n: n})
		default:
			return false
		}
	case 12, 13:
		return in.pop(w&255 | w>>8&1<<regPC)
	case 15:
		in.cond, in.mask = w>>4&15, w&15 // mask 0: a hint, such as NOP
		if in.mask != 0 && in.cond == 15 {
			return false
		}
	default:
		return false
	}
	return true
}

func (in *instr) push(list uint32) bool {
	if list == 0 {
		return false
	}
	in.emit(op{code: opAddI, d: tmp, n: regSP, imm: -uint32(4 * bits.OnesCount32(list))})
	in.emit(op{code: opStm, n: tmp, imm: list})
	in.emit(op{code: opMov, d: regSP, n: tmp})
	return true
}

func (in *instr) pop(list uint32) bool {
	if list == 0 {
		return false
	}
	in.loadMany(regSP, list)
	in.emit(op{code: opAddI, d: regSP, n: regSP, imm: uint32(4 * bits.OnesCount32(list))})
	in.jump(list)
	return true
}

// literal emits a load from an address that is known. ROM does not change, so
// that is a constant.
func (m *Machine) literal(in *instr, d uint8, addr uint32, c code) bool {
	size := uint32(4)
	switch c {
	case opLdrh, opLdrsh:
		size = 2
	case opLdrb, opLdrsb:
		size = 1
	}
	v, ok := m.load(addr, size)
	if !ok || addr >= RAMBase || d == regPC {
		return false
	}
	if c == opLdrsh || c == opLdrsb {
		v = signed(v, uint(8*size))
	}
	in.emit(op{code: opMovI, d: d, imm: v})
	return true
}

// constant is the immediate operand of a long data processing instruction,
// and whether it sets the carry flag.
func constant(v uint32) (imm uint32, rotated bool) {
	b := v & 255
	switch v >> 8 {
	case 0:
		return b, false
	case 1:
		return b * 0x00010001, false
	case 2:
		return b * 0x01000100, false
	case 3:
		return b * 0x01010101, false
	}
	return bits.RotateLeft32(b|0x80, -int(v>>7)), true
}

// long is for the instructions of 32 bits, of which w is the first half.
func (m *Machine) long(in *instr, w, x uint32) bool {
	switch {
	case w>>9 == 0b1110100:
		if w>>6&1 != 0 {
			return m.double(in, w, x)
		}
		return in.many(w, x)
	case w>>9 == 0b1110101:
		return in.dataShifted(w, x)
	case w>>11 == 0b11110 && x>>15 != 0:
		return in.branches(w, x)
	case w>>11 == 0b11110:
		return in.dataLong(w, x)
	case w>>9 == 0b1111100:
		return m.single(in, w, x)
	case w>>8 == 0b11111010:
		return in.dataRegister(w, x)
	case w>>7 == 0b111110110:
		return in.multiply(w, x)
	case w>>7 == 0b111110111:
		return in.multiplyLong(w, x)
	}
	return false
}

func (in *instr) many(w, x uint32) bool {
	n, load, back := reg4(w, 0), w>>4&1 != 0, w>>5&1 != 0
	size := uint32(4 * bits.OnesCount32(x))
	if size < 8 || x>>13&1 != 0 || back && x>>n&1 != 0 || !load && x>>15 != 0 || x>>14 == 3 {
		return false
	}
	switch w >> 7 & 3 {
	case 1: // from n up
		if load {
			in.loadMany(n, x)
		} else {
			in.emit(op{code: opStm, n: n, imm: x})
		}
		if back {
			in.emit(op{code: opAddI, d: n, n: n, imm: size})
		}
	case 2: // below n
		in.emit(op{code: opAddI, d: tmp2, n: n, imm: -size})
		if load {
			in.loadMany(tmp2, x)
		} else {
			in.emit(op{code: opStm, n: tmp2, imm: x})
		}
		if back {
			in.emit(op{code: opMov, d: n, n: tmp2})
		}
	default:
		return false
	}
	if load {
		in.jump(x)
	}
	return true
}

// double is for loads and stores of two registers.
func (m *Machine) double(in *instr, w, x uint32) bool {
	before, up, back, load := w>>8&1 != 0, w>>7&1 != 0, w>>5&1 != 0, w>>4&1 != 0
	n, d1, d2, imm := reg4(w, 0), reg4(x, 12), reg4(x, 8), x&255*4
	if !before && !back || d1 >= regSP || d2 >= regSP || back && (n == d1 || n == d2 || n == regPC) || load && d1 == d2 {
		return false // the first is for exclusive access and table branches
	}
	if !up {
		imm = -imm
	}
	if n == regPC {
		addr := (in.addr+4)&^3 + imm
		return load && m.literal(in, d1, addr, opLdr) && m.literal(in, d2, addr+4, opLdr)
	}
	at := uint32(0)
	if before {
		at = imm
	}
	c := opStr
	if load {
		c = opLdr
	}
	first, second := op{code: c, d: d1, n: n, imm: at}, op{code: c, d: d2, n: n, imm: at + 4}
	if load && d1 == n {
		first, second = second, first
	}
	in.emit(first)
	in.emit(second)
	if back {
		in.emit(op{code: opAddI, d: n, n: n, imm: imm})
	}
	return true
}

func (in *instr) dataShifted(w, x uint32) bool {
	what, set, n := w>>5&15, w>>4&1 != 0, reg4(w, 0)
	d, rm, kind, by := reg4(x, 8), reg4(x, 0), x>>4&3, x>>12&7<<2|x>>6&3
	if x>>15 != 0 {
		return false
	}
	if what == 6 {
		if set || kind&1 != 0 {
			return false
		}
		o := op{code: opPkhbt, d: d, n: n, m: rm, imm: by}
		if kind != 0 {
			if o.code = opPkhtb; by == 0 { // means 32
				o.imm = 31
			}
		}
		in.emit(o)
		return true
	}
	if d == regPC {
		if !set || what != dpAnd && what != dpEor && what != dpAdd && what != dpSub {
			return false
		}
		d = void
	}
	if n == regPC && (what == dpOrr || what == dpOrn) {
		if what == dpOrr {
			in.shifted(d, rm, kind, by, set)
		} else {
			in.emit(op{code: opMvn, d: d, n: in.operand(rm, kind, by, set)})
		}
		if set {
			in.emit(op{code: opNZ, n: d})
		}
		return true
	}
	if !set && by != 0 {
		c := opNop
		switch {
		case what == dpAdd && kind == 0:
			c = opAddLsl
		case what == dpAdd && kind == 2:
			c = opAddAsr
		case what == dpSub && kind == 2:
			c = opSubAsr
		case what == dpRsb && kind == 0:
			c = opRsbLsl
		}
		if c != opNop {
			in.emit(op{code: c, d: d, n: n, m: rm, imm: by})
			return true
		}
	}
	logic := what <= dpEor
	return in.data(what, set, d, n, in.operand(rm, kind, by, set && logic))
}

func (in *instr) dataLong(w, x uint32) bool {
	n, d := reg4(w, 0), reg4(x, 8)
	v := w>>10&1<<11 | x>>12&7<<8 | x&255
	if w>>9&1 == 0 {
		what, set := w>>5&15, w>>4&1 != 0
		imm, rotated := constant(v)
		if d == regPC {
			if !set || what != dpAnd && what != dpEor && what != dpAdd && what != dpSub {
				return false
			}
			d = void
		}
		if set && rotated && what <= dpEor {
			in.emit(op{code: opCI, imm: imm >> 31})
		}
		return in.dataI(what, set, d, n, imm)
	}
	if d == regPC {
		return false
	}
	lsb, width := x>>12&7<<2|x>>6&3, x&31+1
	switch w >> 4 & 31 {
	case 0, 10:
		if w>>4&31 != 0 {
			v = -v
		}
		if n == regPC {
			in.emit(op{code: opMovI, d: d, imm: (in.addr+4)&^3 + v})
		} else {
			in.emit(op{code: opAddI, d: d, n: n, imm: v})
		}
	case 4:
		in.emit(op{code: opMovI, d: d, imm: w&15<<12 | v})
	case 12:
		in.emit(op{code: opAndI, d: d, n: d, imm: 0xffff})
		in.emit(op{code: opOrrI, d: d, n: d, imm: (w&15<<12 | v) << 16})
	case 16, 18, 24, 26:
		kind := w >> 4 & 2
		if kind != 0 && lsb == 0 {
			return false // two halves at once
		}
		from := in.operand(n, kind, lsb, false)
		if w>>7&1 != 0 {
			in.emit(op{code: opUsat, d: d, n: from, a: uint8(x & 31)})
		} else {
			in.emit(op{code: opSsat, d: d, n: from, a: uint8(width)})
		}
	case 20, 28:
		if lsb+width > 32 {
			return false
		}
		c := opSbfx
		if w>>7&1 != 0 {
			c = opUbfx
		}
		in.emit(op{code: c, d: d, n: n, m: uint8(32 - lsb - width), a: uint8(32 - width)})
	case 22:
		msb := x & 31
		if msb < lsb {
			return false
		}
		mask := uint32(1<<(msb-lsb+1)-1) << lsb
		if n == regPC {
			in.emit(op{code: opAndI, d: d, n: d, imm: ^mask})
		} else {
			in.emit(op{code: opBfi, d: d, n: n, a: uint8(lsb), imm: mask})
		}
	default:
		return false
	}
	return true
}

func (in *instr) branches(w, x uint32) bool {
	pc := in.addr + 4
	s, j1, j2 := w>>10&1, x>>13&1, x>>11&1
	if x>>12&1 == 0 {
		cond := w >> 6 & 15
		if x>>14&1 != 0 || cond >= 14 {
			// DMB, DSB and ISB have nothing to wait for.
			return w == 0xf3bf && x>>8 == 0x8f && x>>4&15 >= 4 && x>>4&15 <= 6
		}
		to := signed(s<<19|j2<<18|j1<<17|w&63<<11|x&0x7ff, 20) * 2
		in.branch(op{code: opEq + code(cond)}, pc+to)
		return true
	}
	to := pc + signed(s<<23|(^(j1^s)&1)<<22|(^(j2^s)&1)<<21|w&0x3ff<<11|x&0x7ff, 24)*2
	if x>>14&1 != 0 {
		in.branch(op{code: opBl, imm: pc | 1}, to)
	} else {
		in.branch(op{code: opB}, to)
		in.end = true
	}
	return true
}

// single is for loads and stores of one register.
func (m *Machine) single(in *instr, w, x uint32) bool {
	n, d, size, load, sign := reg4(w, 0), reg4(x, 12), w>>5&3, w>>4&1 != 0, w>>8&1 != 0
	if size == 3 || sign && (!load || size == 2) {
		return false
	}
	c := [3]code{opStrb, opStrh, opStr}[size]
	if load {
		c = [3]code{opLdrb, opLdrh, opLdr}[size]
		if sign {
			c = [3]code{opLdrsb, opLdrsh}[size]
		}
	}
	jump := false
	if d == regPC {
		if !load {
			return false
		}
		if size != 2 {
			return true // a hint to the cache
		}
		d, jump = tmp, true
	}
	if n == regPC {
		if !load || jump {
			return false
		}
		imm := x & 0xfff
		if w>>7&1 == 0 {
			imm = -imm
		}
		return m.literal(in, d, (in.addr+4)&^3+imm, c)
	}
	imm := x & 255
	switch {
	case w>>7&1 != 0:
		in.emit(op{code: c, d: d, n: n, imm: x & 0xfff})
	case x>>6&63 == 0:
		in.emit(op{code: c - opLdr + opLdrR, d: d, n: n, m: reg4(x, 0), imm: x >> 4 & 3})
	case x>>8&15 == 0b1100:
		in.emit(op{code: c, d: d, n: n, imm: -imm})
	case x>>11&1 != 0 && x>>8&1 != 0:
		if d == n {
			return false
		}
		if x>>9&1 == 0 {
			imm = -imm
		}
		if x>>10&1 != 0 {
			in.emit(op{code: c, d: d, n: n, imm: imm})
		} else {
			in.emit(op{code: c, d: d, n: n})
		}
		in.emit(op{code: opAddI, d: n, n: n, imm: imm})
	default:
		return false
	}
	if jump {
		in.emit(op{code: opBx, n: tmp})
		in.end = true
	}
	return true
}

func (in *instr) dataRegister(w, x uint32) bool {
	n, d, rm, x4 := reg4(w, 0), reg4(x, 8), reg4(x, 0), x>>4&15
	if x>>12 != 15 {
		return false
	}
	what := w >> 4 & 15
	switch {
	case x4 == 0:
		if what >= 8 {
			return false
		}
		in.shiftBy(what>>1, what&1 != 0, d, n, rm)
	case x4 >= 8 && what < 8:
		from := rm
		if by := x4 & 3 * 8; by != 0 {
			from = in.operand(rm, 3, by, false)
		}
		to := d
		if n != regPC {
			to = tmp
		}
		switch what {
		case 0:
			in.emit(op{code: opSxth, d: to, n: from})
		case 1:
			in.emit(op{code: opAndI, d: to, n: from, imm: 0xffff})
		case 4:
			in.emit(op{code: opSxtb, d: to, n: from})
		case 5:
			in.emit(op{code: opAndI, d: to, n: from, imm: 0xff})
		default:
			return false // two bytes at once
		}
		if n != regPC {
			in.emit(op{code: opAdd, d: d, n: n, m: tmp})
		}
	case what >= 8 && x4 < 8:
		var c code
		switch what<<4 | x4 {
		case 0x90:
			c = opSadd16
		case 0xd0:
			c = opSsub16
		case 0x91:
			c = opQadd16
		case 0xd1:
			c = opQsub16
		case 0x92:
			c = opShadd16
		case 0xd2:
			c = opShsub16
		default:
			return false
		}
		in.emit(op{code: c, d: d, n: n, m: rm})
	case what == 8 && x4 < 12:
		in.emit(op{code: [4]code{opQadd, opQdadd, opQsub, opQdsub}[x4&3], d: d, n: rm, m: n})
	case what == 9 && x4 < 12 && n == rm:
		in.emit(op{code: [4]code{opRev, opRev16, opRbit, opRevsh}[x4&3], d: d, n: rm})
	case what == 11 && x4 == 8 && n == rm:
		in.emit(op{code: opClz, d: d, n: rm})
	default:
		return false
	}
	return true
}

func (in *instr) multiply(w, x uint32) bool {
	n, a, d, rm, x4 := reg4(w, 0), reg4(x, 12), reg4(x, 8), reg4(x, 0), x>>4&15
	add := a != regPC
	pick := func(plain, sum code) op {
		if add {
			return op{code: sum, d: d, n: n, m: rm, a: a}
		}
		return op{code: plain, d: d, n: n, m: rm}
	}
	swap := func(o op) op {
		o.imm = x4 * 16
		return o
	}
	what := w >> 4 & 7
	if x4 > 3 || x4 > 1 && what != 1 {
		return false
	}
	var o op
	switch what {
	case 0:
		if o = pick(opMul, opMla); x4 != 0 {
			if !add {
				return false
			}
			o.code = opMls
		}
	case 1:
		o = pick(opSmul, opSmla)
		o.imm = halves(x4>>1, x4&1)
	case 2:
		o = swap(pick(opSmuad, opSmlad))
	case 3:
		o = pick(opSmulw, opSmlaw)
		o.imm = halves(0, x4)
	case 4:
		o = swap(pick(opSmusd, opSmlsd))
	case 5:
		o = pick(opSmmul, opSmmla)
		o.imm = x4 << 31
	case 6:
		if !add {
			return false
		}
		o = pick(opSmmls, opSmmls)
		o.imm = x4 << 31
	default:
		return false
	}
	in.emit(o)
	return true
}

func (in *instr) multiplyLong(w, x uint32) bool {
	n, lo, hi, rm, x4 := reg4(w, 0), reg4(x, 12), reg4(x, 8), reg4(x, 0), x>>4&15
	o := op{d: lo, a: hi, n: n, m: rm}
	switch what := w >> 4 & 7; {
	case what == 1 && x4 == 15:
		o = op{code: opSdiv, d: hi, n: n, m: rm}
	case what == 3 && x4 == 15:
		o = op{code: opUdiv, d: hi, n: n, m: rm}
	case lo == hi || lo == regPC || hi == regPC:
		return false
	case what == 0 && x4 == 0:
		o.code = opSmull
	case what == 2 && x4 == 0:
		o.code = opUmull
	case what == 4 && x4 == 0:
		o.code = opSmlal
	case what == 4 && x4>>2 == 2:
		o.code, o.imm = opSmlalxy, halves(x4>>1&1, x4&1)
	case (what == 4 || what == 5) && x4>>1 == 6:
		if o.code = opSmlald; what == 5 {
			o.code = opSmlsld
		}
		o.imm = x4 & 1 * 16
	case what == 6 && x4 == 0:
		o.code = opUmlal
	case what == 6 && x4 == 6:
		o.code = opUmaal
	default:
		return false
	}
	in.emit(o)
	return true
}
