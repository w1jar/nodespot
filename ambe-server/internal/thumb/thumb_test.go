package thumb

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// The programs in testdata/programs.txt are random, a few instructions each,
// with what a processor makes of them according to another emulator, Unicorn.
// To make new ones:
//
//	go test ./internal/thumb -run Programs -v -generate 5000 >programs
//	python3 internal/thumb/testdata/expect.py <programs >internal/thumb/testdata/programs.txt
var generate = flag.Int("generate", 0, "print so many random programs instead of testing")

const (
	codeAt = ROMBase + 0x100
	dataAt = RAMBase + 0x1000 // where pointers go
	window = 0x400            // of RAM around there that is looked at
)

// numbers is a small generator that expect.py has too.
type numbers uint32

func (x *numbers) next() uint32 {
	*x ^= *x << 13
	*x ^= *x >> 17
	*x ^= *x << 5
	return uint32(*x)
}

var special = [8]uint32{0, 1, 0xffffffff, 0x7fffffff, 0x80000000, 0x8000, 0xffff, 0x7fff}

// prepare sets a machine up for a program. pointers and indexes are the
// registers, a bit each, that must be an address or small.
func prepare(code []byte, seed, pointers, indexes uint32) *Machine {
	rom := make([]byte, 0x400)
	copy(rom[codeAt-ROMBase:], code)
	copy(rom[codeAt-ROMBase+len(code):], []byte{0x70, 0x47}) // BX LR
	m := New(rom, nil)
	x := numbers(seed)
	for i := range 15 {
		v := x.next()
		if k := x.next(); k&3 == 0 {
			v = special[k>>2&7]
		}
		if pointers>>i&1 != 0 || i == regSP {
			v = dataAt + v&0xfc
		} else if indexes>>i&1 != 0 {
			v &= 31
		}
		m.r[i] = v
	}
	m.flags = [3]flags{{1, 0, 0}, {0, 0, 0}, {1 << 31, 0, 0}}[x.next()>>8%3]
	m.flags.c, m.flags.v = x.next()>>9&1, x.next()&(1<<31)
	mem := m.RAM(dataAt-window/2, window)
	for i := 0; i < window; i += 4 {
		binary.LittleEndian.PutUint32(mem[i:], x.next())
	}
	return m
}

// state is a checksum of all that a program can have changed.
func (m *Machine) state(lr uint32) uint32 {
	var b []byte
	for i := range 14 {
		b = binary.LittleEndian.AppendUint32(b, m.r[i])
	}
	b = binary.LittleEndian.AppendUint32(b, lr)
	var nzcv uint32
	if int32(m.flags.nz) < 0 {
		nzcv |= 8
	}
	if m.flags.nz == 0 {
		nzcv |= 4
	}
	nzcv |= m.flags.c<<1 | m.flags.v>>31
	b = binary.LittleEndian.AppendUint32(b, nzcv)
	return crc32.ChecksumIEEE(append(b, m.RAM(dataAt-window/2, window)...))
}

func TestPrograms(t *testing.T) {
	if *generate > 0 {
		for i := range *generate {
			fmt.Println(program(i))
		}
		return
	}
	f, err := os.Open("testdata/programs.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bad, n := 0, 0
	for lines := bufio.NewScanner(f); lines.Scan(); n++ {
		var text string
		var seed, pointers, indexes, want uint32
		if _, err := fmt.Sscanf(lines.Text(), "%s %x %x %x %x", &text, &seed, &pointers, &indexes, &want); err != nil {
			t.Fatal(err)
		}
		code, _ := hex.DecodeString(text)
		m := prepare(code, seed, pointers, indexes)
		lr := m.r[regLR]
		m.r[regLR] = exit | 1
		err := m.run(codeAt|1, 1000)
		if got := m.state(lr); err != nil || got != want {
			if bad++; bad < 40 {
				t.Errorf("%s: %08x %v", lines.Text(), got, err)
			}
		}
	}
	if bad > 0 || n < 1000 {
		t.Errorf("%d of %d programs are wrong", bad, n)
	}
}

// program is a random one: every other one is a single instruction.
func program(i int) string {
	var code []byte
	var pointers, indexes, seed uint32
	left := 1
	if i%2 != 0 {
		left = 3 + rand.IntN(8)
	}
	put := func(w uint32, size uint32) {
		if size == 4 {
			code = binary.LittleEndian.AppendUint16(code, uint16(w))
			w >>= 16
		}
		code = binary.LittleEndian.AppendUint16(code, uint16(w))
	}
	type gap struct{ at, over int } // a branch to be, and how many instructions it skips
	var gaps []gap
	for left > 0 || len(gaps) > 0 {
		single := i%2 == 0
		it := 0
		if !single && left > 4 && rand.IntN(4) == 0 {
			mask := 1 + rand.UintN(15)
			cond := rand.UintN(14)
			put(uint32(0xbf00|cond<<4|mask), 2)
			for ; mask&15 != 0; mask <<= 1 {
				it++
			}
		} else if !single && left > 2 && rand.IntN(3) == 0 {
			gaps = append(gaps, gap{len(code), 1 + rand.IntN(2)})
			put(0, 2)
		}
		for {
			w, size := random(it > 0, single, &pointers, &indexes)
			put(w, size)
			left--
			if it--; it <= 0 {
				break
			}
		}
		for k := 0; k < len(gaps); k++ {
			if g := &gaps[k]; g.over > 0 && g.at != len(code)-2 {
				if g.over--; g.over == 0 {
					binary.LittleEndian.PutUint16(code[g.at:], uint16(0xd000|rand.UintN(14)<<8|uint(len(code)-g.at-4)/2&255))
					gaps = append(gaps[:k], gaps[k+1:]...)
					k--
				}
			}
		}
	}
	for seed == 0 {
		seed = rand.Uint32()
	}
	return fmt.Sprintf("%x %x %x %x", code, seed, pointers, indexes)
}

// random is an instruction that the machine knows and that only computes, or
// also one that uses memory. The latter needs pointers.
func random(inIT, memory bool, pointers, indexes *uint32) (w, size uint32) {
next:
	for {
		w = rand.Uint32() & 0xffff
		if rand.IntN(5) < 3 { // the longer ones are more, and rarer among random numbers
			w = 0xe800 | w&0x7ff | rand.Uint32N(3)<<11
			if w>>11 == 0b11101 && w>>9&1 == 0 && !memory {
				continue
			}
		}
		if rand.IntN(12) == 0 { // DSP instructions are few
			w = 0xfa80 | w&0x7f
		}
		x := rand.Uint32() & 0xffff
		switch rand.IntN(4) { // fields that are often 0, or 15
		case 0:
			x |= 0xf000
		case 1:
			x &= 0x0fff
		case 2:
			x = x&0x0f0f | 0xf080
		}
		rom := binary.LittleEndian.AppendUint32(nil, w|x<<16)
		in := New(rom, nil).decode(ROMBase, inIT)
		if in.end || in.mask != 0 || len(in.ops) == 0 {
			continue
		}
		var p, q uint32
		for _, s := range in.ops {
			switch c := s.code; {
			case c >= opB, s.d == regSP || s.a == regSP, s.d == regLR || s.n == regLR || s.m == regLR || s.a == regLR:
				continue next
			case (c == opLdm || c == opStm) && s.imm>>regLR&1 != 0:
				continue next
			case c >= opLdr && c <= opStm:
				if !memory {
					continue next
				}
				if s.n < 16 {
					p |= 1 << s.n
				}
				if c >= opLdrR && c <= opStrbR {
					q |= 1 << s.m
				}
				if s.imm+0x80 >= 0x180 && c < opLdrR { // out of the window
					continue next
				}
			}
			if s.code == opAddI && s.d == tmp2 && s.n < 16 {
				p |= 1 << s.n
			}
		}
		if p&q != 0 {
			continue
		}
		*pointers |= p
		*indexes |= q
		return w | x<<16, in.size
	}
}

func TestFaults(t *testing.T) {
	for _, c := range []struct {
		code string
		want string
	}{
		{"0068", "load at 0x40000000"},            // LDR R0, [R0]
		{"0060", "store at 0x40000000"},           // STR R0, [R0]
		{"0047", "jump to a wrong address"},       // BX R0
		{"401c 0047", "jump to a wrong address"},  // ADDS R0, #1; BX R0
		{"00de", "unknown instruction at 0x0800"}, // UDF
		{"30ee100a", "unknown instruction"},       // VMOV R0, S0
	} {
		code, err := hex.DecodeString(strings.ReplaceAll(c.code, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		m := prepare(code, 1, 0, 0)
		if err := m.Call(codeAt, 100, 0x40000000); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.code, err)
		}
	}
	m := prepare([]byte{0xfe, 0xe7}, 1, 0, 0) // B .
	if err := m.Call(codeAt, 100); !errors.Is(err, ErrTooLong) {
		t.Errorf("%v", err)
	}
}

// TestJumps runs what random programs do not have: calls, returns, and
// constants among the code. The function is
//
//	     PUSH  {R4, LR}
//	     LDR   R4, =1000
//	     MOVS  R1, #0
//	loop: BL    add         ; R1 += R0
//	     SUBS  R0, #1
//	     CBZ   R0, done
//	     B     loop
//	done: ADR   R2, add
//	     ADDS  R2, #1
//	     MOVS  R0, #7
//	     BLX   R2
//	     ADDS  R0, R1, R4
//	     POP   {R4, PC}
//	add: ADD   R1, R0
//	     BX    LR
func TestJumps(t *testing.T) {
	code, _ := hex.DecodeString("10b5084c002100f00bf8013800b1fae703a2013207209047081910bd00bf00bf01447047e8030000")
	m := prepare(code, 1, 0, 0)
	m.r[4] = 1234
	for range 2 { // translated, then again
		if err := m.Call(codeAt, 100, 10); err != nil || m.r[0] != 1000+55+7 || m.r[4] != 1234 || m.r[regSP] != RAMBase+RAMSize {
			t.Fatalf("%v, %d", err, m.r[:15])
		}
	}
}

func TestCall(t *testing.T) {
	// LDRD R0, R1, [SP]; ADDS R0, R0, R3; BX LR
	m := prepare([]byte{0xdd, 0xe9, 0x00, 0x01, 0xc0, 0x18}, 1, 0, 0)
	if err := m.Call(codeAt, 100, 1, 2, 3, 4, 50, 60, 70); err != nil || m.r[0] != 54 || m.r[1] != 60 {
		t.Errorf("%v, %d and %d", err, m.r[0], m.r[1])
	}
}
