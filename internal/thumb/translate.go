package thumb

import "slices"

// longest is about how many instructions are translated at a time.
const longest = 128

// labels is where addresses begin. A target below it is the number of a label,
// a place among the steps.
const labels = 1 << 16

// start is the step that an instruction begins with.
type start struct {
	step int
	addr uint32
}

// translate translates the code at addr and what follows it, until it jumps
// away or gets to code that is translated already. It returns the index of the
// operation to go on with.
func (m *Machine) translate(addr uint32) int32 {
	var (
		steps  []step
		starts []start
		places = map[uint32]int{} // where a label is
		label  = func() uint32 { return uint32(len(places)) }
		put    = func(l uint32) { places[l] = len(steps) }
	)
	for n := 0; ; n++ {
		if n > 0 && (n >= longest || m.translated(addr) != 0) {
			steps = append(steps, step{op{code: opB}, addr})
			break
		}
		starts = append(starts, start{len(steps), addr})
		in := m.decode(addr, false)
		addr += in.size
		steps = append(steps, in.ops...)
		if in.end {
			break
		}
		if in.mask == 0 {
			continue
		}

		// An IT block: up to four instructions, some on the condition and
		// some on its opposite.
		var then, other []instr
		var all []instr
		var yes []bool
		simple := true
		for mask := in.mask; mask&15 != 0; mask <<= 1 {
			one := m.decode(addr, true)
			if one.mask != 0 {
				one.unknown()
			}
			addr += one.size
			is := len(all) == 0 || (in.mask>>(4-len(all))^in.cond)&1 == 0
			all, yes = append(all, one), append(yes, is)
			if is {
				then = append(then, one)
			} else {
				other = append(other, one)
			}
			for _, s := range one.ops {
				_, w := s.use()
				if w != 0 || s.code >= opB { // the condition may change
					simple = false
				}
			}
		}
		unless := opEq + code(in.cond^1)
		if in.cond == 14 {
			for _, one := range all {
				steps = append(steps, one.ops...)
			}
			continue
		}
		if !simple && len(all) > 1 {
			for i, one := range all {
				skip := unless
				if !yes[i] {
					skip = opEq + code(in.cond)
				}
				l := label()
				places[l] = 0
				steps = append(steps, step{op{code: skip}, l})
				steps = append(steps, one.ops...)
				put(l)
			}
			continue
		}
		l := label()
		places[l] = 0
		steps = append(steps, step{op{code: unless}, l})
		for _, one := range then {
			steps = append(steps, one.ops...)
		}
		if len(other) == 0 {
			put(l)
			continue
		}
		l2 := label()
		places[l2] = 0
		steps = append(steps, step{op{code: opB}, l2})
		put(l)
		for _, one := range other {
			steps = append(steps, one.ops...)
		}
		put(l2)
	}

	live := m.thin(steps, places)
	starts = m.fuse(steps, starts, places, live)
	starts = paired(steps, starts, places)
	return m.commit(steps, starts, places)
}

// translated is the index of the operation for the instruction at addr, or 0.
func (m *Machine) translated(addr uint32) int32 {
	if i := (addr - ROMBase) / 2; i < uint32(len(m.index)) {
		return m.index[i]
	}
	return 0
}

// effects is which flags s reads and writes. For one that jumps away, what the
// code there does counts too.
func (m *Machine) effects(s *step) (reads, writes uint8) {
	reads, writes = s.use()
	if s.target < labels {
		return reads, writes
	}
	if s.code == opB || s.code == opBl {
		return m.liveAt(s.target), flagAll
	}
	return reads | m.liveAt(s.target), writes
}

// liveAt is which flags the code at addr may read before it writes them. It
// follows all ways the code can go for a number of instructions, and assumes
// the worst about the rest.
func (m *Machine) liveAt(addr uint32) uint8 {
	if live, ok := m.live[addr]; ok {
		return live
	}
	type state struct {
		addr    uint32
		pending uint8 // not written yet
	}
	live := uint8(0)
	todo, seen := []state{{addr, flagAll}}, map[state]bool{}
	for look := 200; len(todo) > 0; look-- {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if at.pending &^= live; at.pending == 0 || seen[at] {
			continue
		}
		if look <= 0 {
			live |= at.pending
			continue
		}
		seen[at] = true
		in := m.decode(at.addr, false)
		do := func(in *instr, sure bool) {
			for i := range in.ops {
				s := &in.ops[i]
				reads, writes := s.use()
				if s.target != 0 {
					todo = append(todo, state{s.target, at.pending &^ reads})
					if s.code == opB || s.code == opBl {
						reads, writes = 0, flagAll
					}
				}
				live |= reads & at.pending
				if sure {
					at.pending &^= writes
				}
			}
		}
		do(&in, true)
		next := at.addr + in.size
		if in.mask != 0 && in.cond < 14 {
			live |= condReads[in.cond] & at.pending
		}
		for mask := in.mask; mask&15 != 0; mask <<= 1 {
			one := m.decode(next, true)
			do(&one, false)
			next += one.size
		}
		if !in.end {
			todo = append(todo, state{next, at.pending})
		}
	}
	m.live[addr] = live
	return live
}

// thin takes out the flags that nobody reads. It returns which are read from
// each step on.
func (m *Machine) thin(steps []step, places map[uint32]int) []uint8 {
	live := make([]uint8, len(steps)+1)
	live[len(steps)] = flagAll
	for i := len(steps) - 1; i >= 0; i-- {
		s, after := &steps[i], live[i+1]
		reads, writes := m.effects(s)
		if s.code >= opB && s.target < labels && s.code != opBlx && s.code != opBx { // ahead
			there := live[places[s.target]]
			if s.code == opB {
				reads, after = 0, there
			}
			after |= there
		}
		if writes != 0 && writes&after == 0 && s.code < opB {
			s.op = s.plain()
			reads, writes = s.use()
		}
		live[i] = after&^writes | reads
	}
	return live
}

// fused has the branches that compare registers for those on a condition.
var fused = map[code]code{
	opEq: opEqR, opNe: opNeR, opCs: opCsR, opCc: opCcR, opHi: opHiR,
	opLs: opLsR, opGe: opGeR, opLt: opLtR, opGt: opGtR, opLe: opLeR,
}

// ofResult has those that compare a result with 0.
var ofResult = map[code]code{opEq: opEqI, opNe: opNeI, opMi: opLtI, opPl: opGeI}

// fuse makes one operation of a comparison and the branch after it, where
// nobody else reads the flags. It returns the starts that are left.
func (m *Machine) fuse(steps []step, starts []start, places map[uint32]int, live []uint8) []start {
	label := map[int]bool{} // one is here
	for _, i := range places {
		label[i] = true
	}
	for i := range steps {
		s := &steps[i]
		switch s.code {
		case opSubS, opSubSI, opAddS, opAddSI, opNZ:
		default:
			continue
		}
		j := i + 1
		for j < len(steps) && steps[j].code == opNop && !label[j] {
			j++
		}
		if j == len(steps) || label[j] {
			continue
		}
		next := &steps[j]
		there := uint8(0)
		if next.target < labels {
			there = live[places[next.target]]
		} else {
			there = m.liveAt(next.target)
		}
		if there|live[j+1] != 0 {
			if next.code != opNe || s.code != opSubS && s.code != opSubSI {
				continue
			}
			// Still one operation, only one that has the flags too.
			c := opSubSNe
			if s.code == opSubSI {
				c = opSubSINe
			}
			next.op, next.code = s.op, c
			s.op = op{code: opNop}
		} else if c, ok := ofResult[next.code]; ok && s.code == opNZ {
			next.op = op{code: c, n: s.n}
			s.op = op{code: opNop}
		} else if ok && s.d != void {
			next.op = op{code: c, n: s.d}
			s.op = s.plain()
		} else if c, ok := fused[next.code]; ok && s.d == void && s.code == opSubS {
			next.op = op{code: c, n: s.n, m: s.m}
			s.op = op{code: opNop}
		} else if ok && s.d == void && s.code == opSubSI {
			next.op = op{code: c - opEqR + opEqI, n: s.n, imm: s.imm}
			s.op = op{code: opNop}
		} else {
			continue
		}
		// Who comes in between them has flags from elsewhere.
		starts = slices.DeleteFunc(starts, func(at start) bool { return at.step > i && at.step <= j })
	}
	return starts
}

// afterwards has the operations that also move their pointer.
var afterwards = map[code]code{opLdr: opLdrP, opLdrh: opLdrhP, opLdrsh: opLdrshP, opStr: opStrP, opStrh: opStrhP}

// paired makes one operation of a load or store and a change of its pointer,
// and of two loads in a row.
func paired(steps []step, starts []start, places map[uint32]int) []start {
	label := map[int]bool{}
	for _, i := range places {
		label[i] = true
	}
	for i := 0; i+1 < len(steps); i++ {
		s, next := &steps[i], &steps[i+1]
		if c, ok := afterwards[s.code]; ok && s.imm == 0 && s.d != s.n && !label[i+1] &&
			next.code == opAddI && next.d == s.n && next.n == s.n {
			s.code, s.imm = c, next.imm
			next.op = op{code: opNop}
			starts = slices.DeleteFunc(starts, func(at start) bool { return at.step == i+1 })
		}
	}
	for i := 0; i+1 < len(steps); i++ {
		s, next := &steps[i], &steps[i+1]
		if s.code == opLdr && next.code == opLdr && s.n == next.n && s.imm+4 == next.imm && s.d != s.n && !label[i+1] {
			s.code, s.a = opLdrd, next.d
			next.op = op{code: opNop}
			starts = slices.DeleteFunc(starts, func(at start) bool { return at.step == i+1 })
		}
	}
	return starts
}

// commit puts the steps with the translated code.
func (m *Machine) commit(steps []step, starts []start, places map[uint32]int) int32 {
	base := int32(len(m.ops))
	where := make([]int32, len(steps)+1)
	for i, s := range steps {
		where[i] = int32(len(m.ops))
		if s.code != opNop {
			m.ops = append(m.ops, s.op)
		}
	}
	where[len(steps)] = int32(len(m.ops))
	for _, s := range starts {
		if at := (s.addr - ROMBase) / 2; at < uint32(len(m.index)) && m.index[at] == 0 {
			m.index[at] = where[s.step]
		}
	}
	for i, s := range steps {
		if s.code < opB || s.code == opBlx || s.code == opBx {
			continue
		}
		o := where[i]
		switch to := m.translated(s.target); {
		case s.target < labels:
			m.ops[o].to = where[places[s.target]]
		case to != 0:
			m.ops[o].to = to
		default:
			m.ops[o].to = int32(len(m.ops))
			m.ops = append(m.ops, op{code: opStub, n: 1, to: o, imm: s.target})
		}
	}
	return base
}
