package network

// maxLostPackets is the longest run of lost packets [Order] reports: a longer
// jump in the numbers is a stream that starts anew, or a hole too long to fill.
const maxLostPackets = 10

// Order follows the voice packets of a call to tell which were lost on the
// way. A packet has two numbers: its own, counted by the sender (seq, modulo
// seqMod), and that of its voice in the mode's frame cycle (idx, modulo
// idxMod: 6 bursts of a DMR superframe, FT+1 frames in YSF). Packets count as
// lost only when both numbers jumped alike, as not every server numbers its
// packets as it should.
type Order struct {
	have     bool
	seq, idx int
}

// Step is what [Order.Next] found out about a packet.
type Step struct {
	// Lost is how many packets are missing just before this one.
	Lost int
	// Stale is a packet that was overtaken, or came twice: its place in the
	// voice is past.
	Stale bool
	// Jump: the voice does not follow on, and the packet numbers do not say
	// why. What is missing was lost before the packets were numbered.
	Jump bool
}

// Reset forgets the last packet: the next one follows on from nothing.
func (o *Order) Reset() { *o = Order{} }

// Next takes the next voice packet.
func (o *Order) Next(seq, seqMod, idx, idxMod int) (s Step) {
	last := *o
	*o = Order{have: true, seq: seq, idx: idx}
	if !last.have || idxMod < 2 {
		return s
	}
	mod := func(a, m int) int { return ((a % m) + m) % m }
	ahead, step := mod(seq-last.seq, seqMod), mod(idx-last.idx, idxMod)
	back := mod(last.seq-seq, seqMod)
	switch {
	case ahead > 1 && ahead <= maxLostPackets+1 && ahead%idxMod == step:
		s.Lost = ahead - 1
	case step == 1:
	case back <= maxLostPackets && back%idxMod == mod(-step, idxMod):
		s.Stale = true
		*o = last
	default:
		s.Jump = true
	}
	return s
}

// Skip takes a packet whose voice number could not be read: it is taken to
// follow on.
func (o *Order) Skip(seq, seqMod, idxMod int) {
	if !o.have || idxMod < 1 {
		return
	}
	ahead := ((seq-o.seq)%seqMod + seqMod) % seqMod
	o.seq, o.idx = seq, (o.idx+ahead)%idxMod
}
