package homebrew

import (
	"errors"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// rxKey is the index of a call on slot in rx: the slot with dualSlot (the
// two slots carry calls at once), else 0.
func (n *Net) rxKey(slot int) int {
	if n.dualSlot && (slot == 1 || slot == 2) {
		return slot
	}
	return 0
}

// handleDMRD turns a received DMRD packet into Sink callbacks.
func (n *Net) handleDMRD(p []byte) {
	d, ok := parseDMRD(p)
	if !ok {
		return
	}
	n.mu.Lock()
	sink := n.sink
	if sink == nil || (d.Slot != n.slot && !n.rxAnySlot) {
		n.traceDropLocked(d, "wrong slot")
		n.mu.Unlock()
		return
	}
	if n.dropUntunedLocked(d) {
		n.traceDropLocked(d, "not the tuned talkgroup")
		// a group call of another talkgroup (the master keeps sending the
		// previous one for a while): not heard, and it must not take the
		// per-call slot lock either
		n.mu.Unlock()
		return
	}
	if drop, warn := n.dropGoneLocked(d); drop {
		n.traceDropLocked(d, "talkgroup unlinked")
		n.mu.Unlock()
		if warn {
			n.logf("TG %d still arriving on TS%d after it was unlinked (not played)", d.Dst, d.Slot)
		}
		return
	}
	k := n.rxKey(d.Slot)
	if cur := n.rx[k]; cur != nil && cur.slot != d.Slot {
		// a call is in progress on the other slot: a stray packet must not
		// end or replace it
		n.traceDropLocked(d, "call in progress on the other slot")
		n.mu.Unlock()
		return
	}
	var hdr *network.CallHeader
	if n.rx[k] == nil || n.rx[k].stream != d.Stream {
		old := n.rx[k]
		n.nextCall++
		n.rx[k] = &rxState{stream: d.Stream, slot: d.Slot, dst: d.Dst, id: n.nextCall, rx: dmr.NewRX()}
		if old != nil {
			n.traceRXEnd(old, "replaced by a new stream")
			n.mu.Unlock()
			sink.End(old.id)
			n.mu.Lock()
			if n.rx[k] == nil || n.rx[k].stream != d.Stream {
				n.mu.Unlock()
				return
			}
		}
		if d.FrameTyp == ftDataSync && d.DType == dtTerminator {
			// stray terminator of a call we never heard
			n.traceDropLocked(d, "stray terminator")
			n.rx[k] = nil
			n.mu.Unlock()
			return
		}
		n.rx[k].start = time.Now()
		n.trace("beacon rx start slot=%d src=%d dst=%d private=%t frame=%d dtype=%d stream=%d",
			d.Slot, d.Src, d.Dst, d.Private, d.FrameTyp, d.DType, d.Stream)
		hdr = &network.CallHeader{Call: n.rx[k].id, Src: strconv.FormatUint(uint64(d.Src), 10),
			SrcID: d.Src, TG: d.Dst, Slot: d.Slot, Private: d.Private}
	}
	rc := n.rx[k]
	rc.frames++
	end := d.FrameTyp == ftDataSync && d.DType == dtTerminator
	burst := dmr.Burst(d.Payload)
	res := rc.rx.Push(dmr.FrameType(d.FrameTyp), uint8(d.DType), &burst)
	isVoice := res.HasVoice
	seq := rc.seq
	if isVoice {
		rc.seq += 3
	}
	if end || res.End {
		end = true
		n.traceRXEnd(rc, "terminator")
		n.rx[k] = nil
		if n.rxTimer[k] != nil {
			n.rxTimer[k].Stop()
		}
	} else {
		n.armRXLocked(k, rc)
	}
	n.mu.Unlock()
	if hdr != nil {
		sink.Header(*hdr)
	}
	for i := 0; isVoice && i < 3; i++ {
		sink.Voice(network.VoiceFrame{Call: rc.id, Seq: seq + uint32(i), Data: append([]byte(nil), res.Voice[i][:]...)})
	}
	if end {
		sink.End(rc.id)
	}
}

// traceDropLocked logs a dropped incoming frame of Beacon, once per stream and slot.
func (n *Net) traceDropLocked(d dmrd, reason string) {
	if n.mode != ctl.ModeBeacon {
		return
	}
	s := d.Slot & 3
	if l := n.dropLogged[s]; l.ok && l.stream == d.Stream {
		return
	}
	n.dropLogged[s].stream, n.dropLogged[s].ok = d.Stream, true
	n.trace("beacon rx dropped reason=%q slot=%d src=%d dst=%d private=%t stream=%d", reason, d.Slot, d.Src, d.Dst, d.Private, d.Stream)
}

// traceRXEnd logs the end of a received call of Beacon.
func (n *Net) traceRXEnd(rc *rxState, reason string) {
	n.trace("beacon rx end slot=%d stream=%d reason=%s frames=%d duration=%s", rc.slot, rc.stream, reason, rc.frames,
		time.Since(rc.start).Round(time.Millisecond))
}

// dropUntunedLocked reports whether d is a group call to drop: DMR - Other
// tuned to a talkgroup hears only that talkgroup (with dualSlot, the one of
// d's slot when that slot is tuned). Private calls and any other mode or an
// untuned network pass.
func (n *Net) dropUntunedLocked(d dmrd) bool {
	t := n.target
	if n.dualSlot && (d.Slot == 1 || d.Slot == 2) && n.slotT[d.Slot] != nil {
		t = n.slotT[d.Slot]
	}
	if n.mode != ctl.ModeDMR || t == nil || t.Private || t.TG == 0 {
		return false
	}
	return !d.Private && d.Dst != t.TG
}

// dropGoneLocked reports whether d is a group call to the talkgroup unlinked
// last on its slot (goneTG), which is not heard: the rest of the call that
// was on air at the unlink, or a later one, when the master still has the
// talkgroup linked. warn is true for the first later call, logged once
// until the next tune or login, so a failed unlink shows in the log.
func (n *Net) dropGoneLocked(d dmrd) (drop, warn bool) {
	g := &n.gone[n.rxKey(d.Slot)]
	if g.tg == 0 || d.Private || d.Dst != g.tg {
		return false, false
	}
	if d.Stream != g.stream && !g.warned {
		g.warned = true
		return true, true
	}
	return true, false
}

// armRXLocked (re)starts the lost-end timer for rc, the call at index k.
func (n *Net) armRXLocked(k int, rc *rxState) {
	if n.rxTimer[k] != nil {
		n.rxTimer[k].Stop()
	}
	stream := rc.stream
	n.rxTimer[k] = time.AfterFunc(n.rxTO, func() {
		n.mu.Lock()
		if n.rx[k] == nil || n.rx[k].stream != stream {
			n.mu.Unlock()
			return
		}
		n.mu.Unlock()
		n.endRX(k, stream)
	})
}

// endRX ends the received call at index k (every one if k < 0; any stream
// if stream==0, else only that stream) and tells the sink.
func (n *Net) endRX(k int, stream uint32) {
	var ended []uint64
	reason := "timeout"
	if k < 0 {
		reason = "session end"
	}
	n.mu.Lock()
	sink := n.sink
	for i := range n.rx {
		rc := n.rx[i]
		if (k >= 0 && i != k) || rc == nil || (stream != 0 && rc.stream != stream) {
			continue
		}
		n.rx[i] = nil
		n.traceRXEnd(rc, reason)
		if n.rxTimer[i] != nil {
			n.rxTimer[i].Stop()
		}
		ended = append(ended, rc.id)
	}
	n.mu.Unlock()
	if sink != nil {
		for _, id := range ended {
			sink.End(id)
		}
	}
}

// ---- TX ----

func (n *Net) sendFrames(tx txState, slot int, fs []dmr.TXFrame) error {
	for _, f := range fs {
		d := dmrd{Src: tx.src, Dst: tx.dst, Slot: slot, Private: tx.private, FrameTyp: int(f.FrameType),
			DType: int(f.DTypeVSeq), Stream: tx.stream, Payload: f.Burst}
		if err := n.sendDMRD(d); err != nil {
			return err
		}
	}
	return nil
}

func (n *Net) newTXLocked(call uint64, src, dst uint32, private bool) *txState {
	return &txState{call: call, stream: n.newStream(), src: src, dst: dst, private: private,
		tx: dmr.NewTX(dmr.TXConfig{Src: src, Dst: dst, Private: private, CC: uint8(n.cc & 15)})}
}

// StartTX sends the voice LC header(s) and opens a new stream.
func (n *Net) StartTX(h network.CallHeader) error {
	n.mu.Lock()
	if err := n.failIfNotReady(); err != nil {
		n.mu.Unlock()
		return err
	}
	src := h.SrcID
	if src == 0 {
		src = n.srcDefault
	}
	if src == 0 {
		src = n.rid
	}
	dst := h.TG
	private := h.Private
	t := n.target
	if n.dualSlot && (h.Slot == 1 || h.Slot == 2) && n.slotT[h.Slot] != nil {
		t = n.slotT[h.Slot]
	}
	if dst == 0 && t != nil {
		dst, private = t.TG, t.Private
	}
	if n.mode == ctl.ModeBeacon && !private && t != nil && t.TG != 0 {
		dst = t.TG // Beacon: speech goes to the tuned room itself (also a radio's call on TG 9)
	}
	tx := n.newTXLocked(h.Call, src, dst, private)
	tx.slot = n.slot
	if n.dualSlot && (h.Slot == 1 || h.Slot == 2) {
		tx.slot = h.Slot
	}
	n.txCall = tx
	slot := tx.slot
	fs := tx.tx.Start()
	tx.frames, tx.start = len(fs), time.Now()
	n.mu.Unlock()
	n.trace("beacon tx start slot=%d src=%d dst=%d private=%t", slot, src, dst, private)
	return n.sendFrames(*tx, slot, fs)
}

// WriteVoice feeds the superframe builder; a burst goes out per three frames.
func (n *Net) WriteVoice(f network.VoiceFrame) error {
	if len(f.Data) != 7 {
		return errors.New("homebrew: need 7-byte AMBE frame")
	}
	n.mu.Lock()
	tx := n.txCall
	if tx == nil || tx.call != f.Call {
		n.mu.Unlock()
		return errors.New("homebrew: no tx call")
	}
	var a dmr.AMBE
	copy(a[:], f.Data)
	fs := tx.tx.Write(a)
	tx.frames += len(fs)
	slot := tx.slot
	n.mu.Unlock()
	return n.sendFrames(*tx, slot, fs)
}

// EndTX flushes a partial burst (the builder pads with silence) and sends
// the terminator.
func (n *Net) EndTX(call uint64) error {
	n.mu.Lock()
	tx := n.txCall
	if tx == nil || tx.call != call {
		n.mu.Unlock()
		return nil
	}
	n.txCall = nil
	fs := tx.tx.End()
	tx.frames += len(fs)
	slot := tx.slot
	n.mu.Unlock()
	n.trace("beacon tx end slot=%d src=%d dst=%d frames=%d duration=%s", slot, tx.src, tx.dst, tx.frames,
		time.Since(tx.start).Round(time.Millisecond))
	return n.sendFrames(*tx, slot, fs)
}
