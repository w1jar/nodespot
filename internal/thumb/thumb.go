// Package thumb runs machine code of a Cortex-M4 processor: the integer and
// DSP instructions of Thumb-2, on a machine that is nothing but registers,
// ROM and RAM. The code has no way to reach anything outside.
//
// An instruction is translated once, the first time it is reached, into one
// or a few simple operations (decode.go, translate.go), which Run then
// carries out (run.go).
//
// Not there, because the code this is for does without: floating point,
// interrupts, the special registers, and with them the Q and GE flags.
// Reaching such an instruction ends Run with an error.
package thumb

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// The memory. RAM is that of the processor and room for a stack above it.
const (
	ROMBase = 0x08000000
	RAMBase = 0x20000000
	RAMSize = 0x30000
)

// exit is where a function called by Call returns to.
const exit = 0xfffffff0

// ErrTooLong is returned by Call for a function that does not come to an end.
var ErrTooLong = errors.New("the emulated program does not end")

// Machine is a processor with its memory. It is for one goroutine at a time.
type Machine struct {
	rom   []byte
	ram   *[RAMSize]byte
	r     [32]uint32 // 16 and up are for the operations of one instruction
	flags flags

	ops   []op
	index []int32          // by halfword of ROM: the operation it begins with, 0 for none yet
	live  map[uint32]uint8 // see liveAt
}

// flags are the condition flags. N and Z are those of the value nz, C is 0 or
// 1, and V is the top bit of v; its other bits are to be ignored.
type flags struct{ nz, c, v uint32 }

// New returns a machine with this ROM, which it only reads, and with RAM that
// begins with what is in ram.
func New(rom, ram []byte) *Machine {
	m := &Machine{rom: rom, ram: new([RAMSize]byte), index: make([]int32, len(rom)/2), live: map[uint32]uint8{}}
	copy(m.ram[:], ram)
	m.ops = append(m.ops, op{code: opBad}) // 0 is no operation
	return m
}

// Call calls the function at addr. The arguments after the fourth go on the
// stack, as the calling convention has it. limit is how many branches it may
// take.
func (m *Machine) Call(addr uint32, limit int, args ...uint32) error {
	sp := uint32(RAMBase + RAMSize)
	if len(args) > 4 {
		sp -= uint32(4*(len(args)-4)+7) &^ 7
		for i, v := range args[4:] {
			binary.LittleEndian.PutUint32(m.ram[sp-RAMBase+uint32(4*i):], v)
		}
		args = args[:4]
	}
	copy(m.r[:], args)
	m.r[regSP], m.r[regLR] = sp, exit|1
	return m.run(addr|1, limit)
}

// RAM is the memory at addr. The slice is the memory itself.
func (m *Machine) RAM(addr, size uint32) []byte {
	return m.ram[addr-RAMBase:][:size:size]
}

// load is for what run does not do itself. It is false where there is no
// memory.
func (m *Machine) load(addr, size uint32) (uint32, bool) {
	mem, off := m.rom, addr-ROMBase
	if addr >= RAMBase {
		mem, off = m.ram[:], addr-RAMBase
	}
	if uint64(off)+uint64(size) > uint64(len(mem)) {
		return 0, false
	}
	var v uint32
	for i := range size {
		v |= uint32(mem[off+i]) << (8 * i)
	}
	return v, true
}

// Fault is an instruction that cannot be carried out.
type Fault struct {
	What string
	Addr uint32 // what the instruction wanted to reach, or where it is
}

func (f *Fault) Error() string { return fmt.Sprintf("emulated program: %s at %#08x", f.What, f.Addr) }
