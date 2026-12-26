package thumb

// op is an operation. d, n, m and a are registers unless it says otherwise.
type op struct {
	code       code
	d, n, m, a uint8
	imm        uint32
	to         int32 // for a branch, where to: an index of Machine.ops
}

type code uint8

const (
	regSP = 13
	regLR = 14
	regPC = 15 // is never read or written: its value is known when translating

	tmp  = 16 // for operands that need an operation of their own
	tmp2 = 17
	void = 18 // for results that nobody wants
)

const (
	opBad  code = iota // imm: address of an instruction that is not known
	opStub             // imm: address of code to translate; n: 1 if to is a branch to put right
	opNop              // only while translating

	// Data. "I" is for an immediate operand, "S" for setting all flags.
	opMovI
	opMov
	opMvn
	opAdd
	opAddI
	opSub
	opRsbI // imm - n
	opAnd
	opAndI
	opOrr
	opOrrI
	opEor
	opEorI
	opBic
	opAdc
	opSbc
	opAddS
	opAddSI
	opSubS
	opSubSI
	opAdcS
	opSbcS

	// Shifts, with a constant from 1 to 31 or by a register.
	opLslI
	opLsrI
	opAsrI
	opRorI
	opRrx
	opLsl
	opLsr
	opAsr
	opRor

	// Flags alone.
	opNZ   // from n
	opC    // from bit imm of n
	opCI   // imm
	opCLsl // the carry of shifts by a register
	opCLsr
	opCAsr
	opCRor

	// An operation that takes a shifted operand is common enough.
	opAddLsl // n + m<<imm
	opAddAsr // n + m>>imm, signed
	opSubAsr // n - m>>imm, signed
	opRsbLsl // m<<imm - n

	opSxth
	opSxtb
	opSbfx // n << m >> a, signed; m and a are numbers
	opUbfx
	opBfi   // imm: mask; a: shift, a number
	opPkhbt // m<<imm
	opPkhtb // m>>imm, signed
	opClz
	opRbit
	opRev
	opRev16
	opRevsh

	opMul
	opMla
	opMls
	opSmul // halves of n and m; which ones is in imm, see halves
	opSmla
	opSmulw // n by half of m
	opSmlaw
	opSmuad // for this and the like, m is rotated by imm
	opSmusd
	opSmlad
	opSmlsd
	opSmmul // imm is added: 0, or what rounds
	opSmmla
	opSmmls
	opUmull // a:d
	opSmull
	opUmlal
	opSmlal
	opUmaal
	opSmlalxy
	opSmlald
	opSmlsld
	opSdiv
	opUdiv

	opQadd
	opQsub
	opQdadd
	opQdsub
	opSsat // to a bits, a number
	opUsat
	opSadd16
	opSsub16
	opQadd16
	opQsub16
	opShadd16
	opShsub16

	// Memory, at n+imm, and with "R" at n + m<<imm.
	opLdr
	opLdrh
	opLdrsh
	opLdrb
	opLdrsb
	opStr
	opStrh
	opStrb
	opLdrR
	opLdrhR
	opLdrshR
	opLdrbR
	opLdrsbR
	opStrR
	opStrhR
	opStrbR
	opLdrP // at n, which then goes on by imm; n is not d
	opLdrhP
	opLdrshP
	opStrP
	opStrhP
	opLdrd // d and a, one after the other
	opLdm  // from n up, the registers in imm; no change of n
	opStm

	// Control.
	opB
	opBl  // imm: return address
	opBlx // to n; imm: return address
	opBx  // to n
	opEq  // to branch on a condition, in the order of the processor's codes
	opNe
	opCs
	opCc
	opMi
	opPl
	opVs
	opVc
	opHi
	opLs
	opGe
	opLt
	opGt
	opLe
	opSubSNe // opSubS and opNe in one
	opSubSINe
	opEqR // to compare n and m, and branch
	opNeR
	opCsR
	opCcR
	opHiR
	opLsR
	opGeR
	opLtR
	opGtR
	opLeR
	opEqI // to compare n and imm, and branch
	opNeI
	opCsI
	opCcI
	opHiI
	opLsI
	opGeI
	opLtI
	opGtI
	opLeI

	codes // how many there are
)

// halves says which halves of two registers a product is of.
func halves(nTop, mTop uint32) uint32 { return nTop<<4 | mTop<<12 }

// Sets of flags.
const (
	flagNZ = 1 << iota
	flagC
	flagV
	flagAll = flagNZ | flagC | flagV
)

// condReads is which flags each condition depends on.
var condReads = [14]uint8{
	flagNZ, flagNZ, flagC, flagC, flagNZ, flagNZ, flagV, flagV,
	flagNZ | flagC, flagNZ | flagC, flagNZ | flagV, flagNZ | flagV, flagNZ | flagV, flagNZ | flagV,
}

// use is which flags o reads and which it writes. An operation that leaves
// the translated code counts as reading all.
func (o *op) use() (reads, writes uint8) {
	switch o.code {
	case opAddS, opAddSI, opSubS, opSubSI:
		return 0, flagAll
	case opAdcS, opSbcS:
		return flagC, flagAll
	case opAdc, opSbc, opRrx:
		return flagC, 0
	case opNZ:
		return 0, flagNZ
	case opC, opCI:
		return 0, flagC
	case opCLsl, opCLsr, opCAsr, opCRor: // no change for a shift by 0
		return flagC, flagC
	case opBad, opStub, opB, opBl, opBlx, opBx:
		return flagAll, 0
	}
	if o.code >= opEq && o.code <= opLe {
		return condReads[o.code-opEq], 0
	}
	return 0, 0
}

// plain is what is left of o when nobody reads the flags it writes.
func (o op) plain() op {
	switch o.code {
	case opNZ, opC, opCI, opCLsl, opCLsr, opCAsr, opCRor:
		return op{code: opNop}
	case opAddS:
		o.code = opAdd
	case opAddSI:
		o.code = opAddI
	case opSubS:
		o.code = opSub
	case opSubSI:
		o.code, o.imm = opAddI, -o.imm
	case opAdcS:
		o.code = opAdc
	case opSbcS:
		o.code = opSbc
	}
	if o.d == void && o.code != opNop {
		o = op{code: opNop}
	}
	return o
}
