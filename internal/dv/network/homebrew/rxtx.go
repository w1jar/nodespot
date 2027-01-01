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
	if !d.Private && d.Src != d.Dst {
		// IPSC3: the server still sends it, so it is linked. Not the
		// server's own prompts ("91 now linked", "91 unlinked"), which
		// come from the talkgroup's number: the one at the link's timeout
		// would restart it.
		n.voiceLocked(d.Slot, d.Dst)
	}
	if n.mode == ctl.ModeDMR && n.statics.Known {
		// the statics are known: a group call plays only when its
		// talkgroup is tuned or static on its slot
		if drop, first, warn := n.unwantedLocked(d); drop {
			n.traceDropLocked(d, "not tuned or static on its slot")
			f := n.onUnwanted
			n.mu.Unlock()
			if warn {
				n.logf("TG %d not tuned or static on TS%d, not played", d.Dst, d.Slot)
			}
			if first && f != nil {
				f(d.Slot, d.Dst)
			}
			return
		}
	} else {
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
	}
	if reason := n.arbDropLocked(d); reason != "" {
		// another talkgroup is tuned on this slot, or the call hang keeps
		// it for the talkgroup heard last: dropped without a log line, it
		// is expected (docs/DMR_STATICS.md). After the filters above, so a
		// talkgroup neither tuned nor static is still logged and told to
		// OnUnwanted (the BrandMeister profile is read again).
		n.traceDropLocked(d, reason)
		n.mu.Unlock()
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
	if cur := n.rx[k]; n.arb && cur != nil && cur.stream != d.Stream {
		// first call wins: the call on air keeps the slot until its
		// terminator or the rx timeout; another stream meanwhile is not
		// heard (it used to replace it, and two calls took turns)
		n.traceDropLocked(d, "slot busy")
		n.mu.Unlock()
		return
	}
	var hdr *network.CallHeader
	if n.rx[k] == nil || n.rx[k].stream != d.Stream {
		old := n.rx[k]
		n.nextCall++
		n.rx[k] = &rxState{stream: d.Stream, slot: d.Slot, dst: d.Dst, private: d.Private, id: n.nextCall, rx: dmr.NewRX()}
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
	var pkt *network.PacketInfo
	if isVoice {
		idx := d.DType
		if d.FrameTyp != ftVoice {
			idx = 0 // the burst with the voice sync is the superframe's first
		}
		pkt = &network.PacketInfo{Step: rc.order.Next(int(d.Seq), 256, idx, 6), BitErrs: res.FECErrors}
		pkt.LostFrames = 3 * pkt.Lost
		rc.seq += 3
		for i := range res.Voice {
			rc.gain.Add(res.Voice[i])
			if rc.gain.LastSpeech() {
				rc.speech++
			}
		}
	}
	var told func()
	if end || res.End {
		end = true
		n.traceRXEnd(rc, "terminator")
		n.rx[k] = nil
		told = n.hangLocked(k, rc)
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
		f := network.VoiceFrame{Call: rc.id, Seq: seq + uint32(i), Data: append([]byte(nil), res.Voice[i][:]...)}
		f.Stale = pkt.Stale
		if i == 0 {
			f.Pkt = pkt
		}
		sink.Voice(f)
	}
	if end {
		sink.End(rc.id)
	}
	if told != nil {
		told()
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
	if n.mode != ctl.ModeDMR || t == nil || t.Private || t.TG == 0 || n.lapsedLocked(d.Slot, t) {
		return false
	}
	return !d.Private && d.Dst != t.TG
}

// SetStatics tells the network the static talkgroups of its login
// (network.StaticsSetter). While they are known, a group call on DMR plays
// only when its talkgroup is tuned or static on its slot.
func (n *Net) SetStatics(st network.Statics) {
	var c network.Statics
	c.Known = st.Known
	for i := range st.Slot {
		c.Slot[i] = append([]uint32(nil), st.Slot[i]...)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !sameStatics(n.statics, c) {
		n.unwanted = [3]map[uint32]bool{} // log again what is still not played
	}
	n.statics = c
}

// OnUnwanted sets f, told once per received group call that is not played
// because it is neither tuned nor static on its slot (network.StaticsSetter).
func (n *Net) OnUnwanted(f func(slot int, tg uint32)) {
	n.mu.Lock()
	n.onUnwanted = f
	n.mu.Unlock()
}

func sameStatics(a, b network.Statics) bool {
	if a.Known != b.Known {
		return false
	}
	for i := range a.Slot {
		if len(a.Slot[i]) != len(b.Slot[i]) {
			return false
		}
		for j := range a.Slot[i] {
			if a.Slot[i][j] != b.Slot[i][j] {
				return false
			}
		}
	}
	return true
}

// wantedLocked reports whether a group call to tg on slot is played: tg is
// the talkgroup tuned on slot (with dualSlot; else the one target) or one of
// the statics of slot (without dualSlot, of any slot).
func (n *Net) wantedLocked(slot int, tg uint32) bool {
	t := n.target
	both := !n.dualSlot || (slot != 1 && slot != 2)
	if !both {
		t = n.slotT[slot]
		if t == nil && n.target != nil && n.target.Slot != 1 && n.target.Slot != 2 {
			t = n.target // tuned without a slot: on either
		}
	}
	if t != nil && !t.Private && t.TG == tg {
		return true
	}
	for i, l := range n.statics.Slot {
		if i != 0 && !both && i != slot {
			continue
		}
		for _, s := range l {
			if s == tg {
				return true
			}
		}
	}
	return false
}

// unwantedLocked reports whether d is a group call that is not played
// (wantedLocked); first is true for the first frame of its stream seen, warn
// the first time its talkgroup is not played on its slot since the slot's
// last tune.
func (n *Net) unwantedLocked(d dmrd) (drop, first, warn bool) {
	if d.Private || n.wantedLocked(d.Slot, d.Dst) {
		return false, false, false
	}
	k := n.rxKey(d.Slot)
	first = n.unwantedStream[k] != d.Stream
	n.unwantedStream[k] = d.Stream
	if n.unwanted[k] == nil {
		n.unwanted[k] = map[uint32]bool{}
	}
	if !n.unwanted[k][d.Dst] {
		n.unwanted[k][d.Dst] = true
		warn = true
	}
	return true, first, warn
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
		n.endRXHang(k, stream)
	})
}

// tunedLocked is the group talkgroup tuned on slot (with dualSlot, that
// slot's; a target without a slot counts on either), or 0.
func (n *Net) tunedLocked(slot int) uint32 {
	t := n.target
	if n.dualSlot && (slot == 1 || slot == 2) {
		t = n.slotT[slot]
		if t == nil && n.target != nil && n.target.Slot != 1 && n.target.Slot != 2 {
			t = n.target
		}
	}
	if t == nil || t.Private || n.lapsedLocked(slot, t) {
		return 0 // IPSC3: a lapsed link plays what the server sends
	}
	return t.TG
}

// arbDropLocked is the timeslot arbitration of DMR and TGIF
// (docs/DMR_STATICS.md): it returns why the group call d is not played, or ""
// when it may be. A slot tuned to a talkgroup plays only that one; else,
// during the call hang, only the talkgroup heard last. Private calls pass.
func (n *Net) arbDropLocked(d dmrd) string {
	if !n.arb || d.Private {
		return ""
	}
	if tg := n.tunedLocked(d.Slot); tg != 0 {
		if d.Dst != tg {
			return "another talkgroup is tuned"
		}
		return ""
	}
	h := n.hang[n.rxKey(d.Slot)]
	if h.tg != 0 && time.Now().Before(h.until) && (d.Dst != h.tg || d.Slot != h.slot) {
		return "call hang"
	}
	return ""
}

// hangMinSpeech is how many speech frames (voice frames above
// dmr.SpeechFloorDb on the gain index, 20 ms each) a call needs to start the
// call hang: a kerchunk, or a call of silence or noise only, does not hold
// the slot (a hang that is running goes on).
const hangMinSpeech = 10

// hangLocked starts the call hang of index k after rc, a call that ended
// by its terminator or the rx timeout: a group call with speech holds its
// talkgroup on the slot for hangFor (HangAired restarts it when the radio
// has played the call out). It returns the OnSpeechCall callback to call,
// after n.mu is released, when rc was a group call with speech (nil
// otherwise), whether or not a call hang started.
func (n *Net) hangLocked(k int, rc *rxState) func() {
	if rc.private || rc.dst == 0 || rc.speech < hangMinSpeech {
		return nil
	}
	if n.arb && n.hangFor > 0 {
		n.hang[k] = hangTG{tg: rc.dst, slot: rc.slot, until: time.Now().Add(n.hangFor), call: rc.id}
	}
	if f := n.onSpeech; f != nil {
		slot, tg := rc.slot, rc.dst
		return func() { f(slot, tg) }
	}
	return nil
}

// OnSpeechCall sets f, told when a received group call with speech ends
// (network.SpeechTeller).
func (n *Net) OnSpeechCall(f func(slot int, tg uint32)) {
	n.mu.Lock()
	n.onSpeech = f
	n.mu.Unlock()
}

// endRXHang is endRX for a call whose end was lost (the rx timeout): it
// ends naturally, so the call hang starts.
func (n *Net) endRXHang(k int, stream uint32) {
	var told func()
	n.mu.Lock()
	if rc := n.rx[k]; rc != nil && rc.stream == stream {
		told = n.hangLocked(k, rc)
	}
	n.mu.Unlock()
	n.endRX(k, stream)
	if told != nil {
		told()
	}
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

// StartTX sends the voice LC header(s) and opens a new stream. On IPSC3 a
// group call to a talkgroup that is not linked is preceded by a link key-up
// and LinkGap (ipsc3.go): it returns after them.
func (n *Net) StartTX(h network.CallHeader) error {
	if n.ipsc3 {
		// A key-up on its way (a tune's link) ends first: two streams
		// would share the sequence counter.
		n.kcMu.Lock()
		n.kcMu.Unlock()
	}
	n.mu.Lock()
	if err := n.failIfNotReady(); err != nil {
		n.mu.Unlock()
		return err
	}
	if tg, slot := n.txDstLocked(h); n.ipsc3 {
		if tg != 0 && n.claimLocked(slot, tg) {
			n.mu.Unlock()
			n.logf("TG %d not linked on TS%d: linking it before the call", tg, slot)
			if err := n.kerchunkTo(tg, slot, false); err != nil {
				return err
			}
			n.mu.Lock()
		}
		if gap := n.keyGapLocked(slot); gap > 0 {
			n.mu.Unlock()
			time.Sleep(gap)
			n.mu.Lock()
		}
		if err := n.failIfNotReady(); err != nil {
			n.mu.Unlock()
			return err
		}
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
	n.keyedLocked(slot, dst, private)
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
	if !tx.private {
		n.voiceLocked(slot, tx.dst) // IPSC3: the link's idle time counts from here
	}
	n.mu.Unlock()
	n.trace("beacon tx end slot=%d src=%d dst=%d frames=%d duration=%s", slot, tx.src, tx.dst, tx.frames,
		time.Since(tx.start).Round(time.Millisecond))
	return n.sendFrames(*tx, slot, fs)
}

// txDstLocked is the group talkgroup and slot a call with header h goes to,
// as StartTX picks them; tg is 0 for a private call or no talkgroup.
func (n *Net) txDstLocked(h network.CallHeader) (tg uint32, slot int) {
	t := n.target
	if n.dualSlot && (h.Slot == 1 || h.Slot == 2) && n.slotT[h.Slot] != nil {
		t = n.slotT[h.Slot]
	}
	dst, private := h.TG, h.Private
	if dst == 0 && t != nil {
		dst, private = t.TG, t.Private
	}
	slot = n.slot
	if n.dualSlot && (h.Slot == 1 || h.Slot == 2) {
		slot = h.Slot
	}
	if private {
		return 0, slot
	}
	return dst, slot
}
