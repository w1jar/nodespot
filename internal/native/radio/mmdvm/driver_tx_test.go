package mmdvm_test

import (
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// decodeBursts decodes the BS-sourced bursts a duplex modem was given.
func decodeBursts(bursts []dmr.Burst) (lc dmr.LC, voice []dmr.AMBE, ended bool) {
	rx := dmr.NewRX()
	vseq := 0
	for _, b := range bursts {
		s, _ := dmr.MatchSync(&b, dmr.SyncMaxBitError)
		var res dmr.RXResult
		switch s {
		case dmr.SyncBSData:
			st, _ := b.SlotType()
			res = rx.Push(dmr.FrameDataSync, uint8(st.DataType), &b)
		case dmr.SyncBSVoice:
			vseq = 0
			res = rx.Push(dmr.FrameVoiceSync, 0, &b)
		default:
			vseq++
			res = rx.Push(dmr.FrameVoice, uint8(vseq), &b)
		}
		if res.LCValid {
			lc = res.LC
		}
		if res.HasVoice {
			voice = append(voice, res.Voice[:]...)
		}
		ended = ended || res.End
	}
	return lc, voice, ended
}

// A network call for slot 2 reaches the serial side as DMR_DATA2 frames: the
// header, the voice bursts with the AMBE bytes unchanged, and the terminator,
// after SET_MODE DMR and DMR_START 1, with nothing on slot 1.
func TestNetworkCallFrames(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, nil)
	h.waitOpen()
	ambe := testAMBE(12)
	if err := h.d.StartTX(network.CallHeader{Call: 11, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for _, a := range ambe {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 11, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	want := len(voiceCall(ambe, false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= want })
	lc, got, ended := decodeBursts(h.m.Sent(2))
	if lc.Src != testSrc || lc.Dst != testTG || lc.Private() || !ended {
		t.Errorf("LC %+v ended %v", lc, ended)
	}
	if len(got) < len(ambe) {
		t.Fatalf("%d frames on the air, want %d", len(got), len(ambe))
	}
	for i, a := range ambe {
		if got[i] != a {
			t.Fatalf("frame %d: % X, want % X", i, got[i], a)
		}
	}
	if n := len(h.m.Sent(1)); n != 0 {
		t.Errorf("%d bursts on slot 1", n)
	}
	cmds := h.m.Commands()
	mode, st, data := cmdIndex(cmds, mmdvm.CmdSetMode, mmdvm.ModeDMR), cmdIndex(cmds, mmdvm.CmdDMRStart, 1), cmdIndex(cmds, mmdvm.CmdDMRData2)
	if mode < 0 || st < mode || data < st {
		t.Errorf("SET_MODE DMR at %d, DMR_START 1 at %d, first data at %d", mode, st, data)
	}
	if s := h.d.Status(); s.NAKs != 0 || !s.TXAllowed {
		t.Errorf("status %+v", s)
	}
}

// The driver never writes into a full FIFO: with a small FIFO that drains
// slowly, a long call arrives complete, in order, with no NAK 5 and no
// overflow flag, and the FIFO never holds more than it can.
func TestFIFOSpaceRespected(t *testing.T) {
	const space = 4
	h := start(t, fake.Options{Space: space}, nil)
	h.waitOpen()
	ambe := testAMBE(45)
	if err := h.d.StartTX(network.CallHeader{Call: 4, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for _, a := range ambe {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 4, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	want := len(voiceCall(ambe, false))
	for len(h.m.Sent(2)) < want {
		h.waitModem(func(s fake.State) bool { return s.FIFO[1] > 0 || len(h.m.Sent(2)) >= want })
		if f := h.m.State().FIFO[1]; f > space {
			t.Fatalf("FIFO holds %d of %d", f, space)
		}
		h.m.Drain(2, 2) // the air takes two bursts at a time
		time.Sleep(time.Millisecond)
	}
	if s := h.d.Status(); s.NAKs != 0 || s.TXOverflows != 0 || s.Dropped != 0 {
		t.Errorf("NAKs %d, overflows %d, dropped %d (%s)", s.NAKs, s.TXOverflows, s.Dropped, s.Error)
	}
	if _, got, ended := decodeBursts(h.m.Sent(2)); !ended || len(got) < len(ambe) {
		t.Errorf("%d frames, ended %v", len(got), ended)
	} else {
		for i, a := range ambe {
			if got[i] != a {
				t.Fatalf("frame %d differs", i)
			}
		}
	}
}

// A transmission longer than the TX timeout is ended with a terminator, the
// rest of its audio is dropped, and the modem is not left keyed: the next
// call goes out normally.
func TestTXTimeout(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) {
		s.TXTimeout = 60 * time.Millisecond
		s.TXHang = 20 * time.Millisecond
	})
	h.waitOpen()
	if err := h.d.StartTX(network.CallHeader{Call: 1, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for _, a := range testAMBE(6) {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	h.waitModem(func(fake.State) bool { return h.d.Status().TXTimeouts == 1 })
	h.waitModem(func(fake.State) bool { _, _, ended := decodeBursts(h.m.Sent(2)); return ended })
	n := len(h.m.Sent(2))
	// More audio for the cut call is dropped, not an error and not on air.
	for _, a := range testAMBE(9) {
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	// The hat is released although the call was never ended.
	h.waitModem(func(s fake.State) bool { return !s.TX && s.Mode == mmdvm.ModeIdle })
	if got := len(h.m.Sent(2)); got != n {
		t.Errorf("%d bursts after the timeout, %d before", got, n)
	}
	if st := h.d.Status(); st.TXTimeouts != 1 {
		t.Errorf("timeouts %d", st.TXTimeouts)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Errorf("EndTX of the cut call: %v", err)
	}
	// A new call transmits again.
	if err := h.d.StartTX(network.CallHeader{Call: 2, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(s fake.State) bool { return s.TX && len(h.m.Sent(2)) > n })
}

// Abort drops everything queued and releases the modem; AbortSlot cuts one
// slot short and leaves the other alone.
func TestAbortSlot(t *testing.T) {
	h := start(t, fake.Options{Space: 4}, nil)
	h.waitOpen()
	for slot := 1; slot <= 2; slot++ {
		if err := h.d.StartTX(network.CallHeader{Call: uint64(slot), SrcID: testSrc, TG: testTG, Slot: slot}); err != nil {
			t.Fatal(err)
		}
		for _, a := range testAMBE(30) {
			if err := h.d.WriteVoice(network.VoiceFrame{Call: uint64(slot), Data: a[:]}); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.waitModem(func(s fake.State) bool { return s.FIFO == [2]int{3, 3} })
	before := len(h.m.Sent(2))
	if err := h.d.AbortSlot(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(s fake.State) bool { return s.Aborts == [2]int{0, 1} })
	// The terminator follows the abort, and the audio queued behind it never
	// goes out.
	h.m.Drain(2, 4)
	h.waitModem(func(fake.State) bool { _, _, ended := decodeBursts(h.m.Sent(2)); return ended })
	cmds := h.m.Commands()
	if cmdIndex(cmds, mmdvm.CmdDMRAbort, 2) < 0 || cmdIndex(cmds, mmdvm.CmdDMRAbort, 1) >= 0 {
		t.Error("DMR_ABORT is not for slot 2 only")
	}
	if got := len(h.m.Sent(2)); got > before+2 {
		t.Errorf("%d bursts on slot 2 after the abort (%d before)", got-before, before)
	}
	// Slot 1 plays on.
	n := len(h.m.Sent(1))
	h.m.Drain(1, 4)
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(1)) > n })
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 2, Data: make([]byte, 7)}); !errors.Is(err, mmdvm.ErrNoCall) {
		t.Errorf("write to the aborted call: %v", err)
	}
	if err := h.d.AbortSlot(3); !errors.Is(err, mmdvm.ErrBadSlot) {
		t.Errorf("slot 3: %v", err)
	}
	// Abort of everything.
	h.d.Abort()
	h.waitModem(func(s fake.State) bool { return !s.TX && s.Mode == mmdvm.ModeIdle && s.Aborts[0] >= 1 })
}

// With transmit not allowed nothing reaches the modem to transmit: no calls,
// no DMR_START, no DMR_DATA, even when a radio wakes the hat or audio is
// offered.
func TestTXOffSendsNothing(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.AllowTX = false })
	h.waitOpen()
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2}); !errors.Is(err, mmdvm.ErrTXInhibited) {
		t.Fatalf("StartTX: %v", err)
	}
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: make([]byte, 7)}); !errors.Is(err, mmdvm.ErrNoCall) {
		t.Errorf("WriteVoice: %v", err)
	}
	if err := h.m.InjectWakeUp(1, 1); err != nil {
		t.Fatal(err)
	}
	n := h.m.Count(mmdvm.CmdGetStatus)
	h.waitModem(func(fake.State) bool { return h.m.Count(mmdvm.CmdGetStatus) >= n+5 })
	for _, c := range []byte{mmdvm.CmdDMRStart, mmdvm.CmdDMRData1, mmdvm.CmdDMRData2, mmdvm.CmdDMRShortLC} {
		if h.m.Count(c) != 0 {
			t.Errorf("%s sent with transmit off", mmdvm.CommandName(c))
		}
	}
	if s := h.m.State(); s.TX || s.Mode == mmdvm.ModeDMR {
		t.Errorf("modem %+v", s)
	}
	if h.d.Status().TXAllowed {
		t.Error("status says transmit is allowed")
	}
}

// A duplex hat that hears the radio's wake-up CSBK starts its downlink
// (SET_MODE DMR, DMR_START 1); the radio's call is then received, and the
// downlink stops again after the hang with the modem back to idle, ready for
// the next wake-up.
func TestDuplexWakeUp(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.TXHang = 150 * time.Millisecond })
	h.waitOpen()
	// Before the wake-up a duplex hat hears no voice.
	if err := h.m.PlayCall(h.ctx, fake.RXCall{Src: testSrc, Dst: testTG, CC: 1}); !errors.Is(err, fake.ErrNoRX) {
		t.Fatalf("PlayCall before the wake-up: %v", err)
	}
	if err := h.m.InjectWakeUp(1, 1); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(s fake.State) bool { return s.TX && s.Mode == mmdvm.ModeDMR })
	cmds := h.m.Commands()
	if cmdIndex(cmds, mmdvm.CmdSetMode, mmdvm.ModeDMR) < 0 || cmdIndex(cmds, mmdvm.CmdDMRStart, 1) < 0 {
		t.Error("no SET_MODE DMR and DMR_START 1")
	}
	if n := h.m.Count(mmdvm.CmdDMRData1) + h.m.Count(mmdvm.CmdDMRData2); n != 0 {
		t.Errorf("%d data frames sent for a wake-up", n)
	}
	// Now the radio's call is heard on its slot.
	call := fake.RXCall{Slot: 1, Src: testSrc, Dst: testTG, CC: 1, AMBE: testAMBE(6), Interval: time.Millisecond}
	if err := h.m.PlayCall(h.ctx, call); err != nil {
		t.Fatal(err)
	}
	if hd := h.s.expect(t, h.ctx, "header").h; hd.Src != "1234567" || hd.TG != testTG || hd.Slot != 1 {
		t.Errorf("header %+v", hd)
	}
	for range 6 {
		h.s.expect(t, h.ctx, "voice")
	}
	h.s.expect(t, h.ctx, "end")
	// The downlink stops after the hang and the modem idles.
	h.waitModem(func(s fake.State) bool { return !s.TX && s.Mode == mmdvm.ModeIdle })
	if cmdIndex(h.m.Commands(), mmdvm.CmdDMRStart, 0) < 0 {
		t.Error("no DMR_START 0")
	}
	// The next wake-up works again.
	if err := h.m.InjectWakeUp(2, 1); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(s fake.State) bool { return s.TX })
	if st := h.d.Status(); st.NAKs != 0 {
		t.Errorf("NAKs %d: %s", st.NAKs, st.Error)
	}
}

// A simplex modem with transmit allowed is put in DMR mode at start-up so
// it listens, and transmits on its one slot with no DMR_START.
func TestSimplexTXSetup(t *testing.T) {
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.Modem.Duplex = false })
	h.waitOpen()
	if cmdIndex(h.m.Commands(), mmdvm.CmdSetMode, mmdvm.ModeDMR) < 0 {
		t.Error("no SET_MODE DMR in simplex")
	}
	if err := h.m.PlayCall(h.ctx, fake.RXCall{Src: testSrc, Dst: testTG, CC: 1, AMBE: testAMBE(3), Interval: time.Millisecond}); err != nil {
		t.Fatalf("a simplex hat hears at once: %v", err)
	}
	h.s.expect(t, h.ctx, "header")
}

// With a voice level of -12 dB the voice bursts carry frames with only the
// gain field rewritten (and lower); with 0 dB they are the frames as given.
func TestVoiceLevel(t *testing.T) {
	// Frames with a plain voice pitch and a loud gain index (b2 = 24).
	frames := make([]dmr.AMBE, 12)
	for i := range frames {
		a := testAMBE(12)[i]
		a[0] &= 0x0F            // d[0..3] = 0: pitch below 120
		a[1] = a[1]&0x0F | 0xC0 // d[8..11] = 1100
		a[4] &^= 0x08           // d[36] = 0: b2 = 11000 = 24
		frames[i] = a
	}
	run := func(call uint64, db int) []dmr.AMBE {
		h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.VoiceLevelDb = db })
		h.waitOpen()
		if err := h.d.StartTX(network.CallHeader{Call: call, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		for _, a := range frames {
			if err := h.d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.d.EndTX(2); err != nil {
			t.Fatal(err)
		}
		h.waitModem(func(fake.State) bool {
			_, _, ended := decodeBursts(h.m.Sent(2))
			return ended
		})
		_, got, _ := decodeBursts(h.m.Sent(2))
		if len(got) < len(frames) {
			t.Fatalf("%d frames of %d", len(got), len(frames))
		}
		return got
	}
	gain := func(a dmr.AMBE) int {
		v := 0
		for _, p := range []int{8, 9, 10, 11, 36} {
			v <<= 1
			if a[p>>3]&(0x80>>(p&7)) != 0 {
				v |= 1
			}
		}
		return v
	}
	for i, got := range run(1, 0)[:len(frames)] {
		if got != frames[i] {
			t.Fatalf("0 dB: frame %d changed", i)
		}
	}
	adj := run(2, -12)
	changed := 0
	for i, a := range frames {
		g := adj[i]
		if g != a {
			changed++
		}
		if gain(g) >= gain(a) {
			t.Errorf("frame %d: gain index %d, was %d", i, gain(g), gain(a))
		}
		// everything but the five gain bits is as sent
		x := g
		for k := range x {
			x[k] = g[k] ^ a[k]
		}
		x[1] &= 0x0F  // d[8..11]
		x[4] &^= 0x08 // d[36]
		if x != (dmr.AMBE{}) {
			t.Errorf("frame %d: bits outside the gain field changed", i)
		}
	}
	if changed == 0 {
		t.Error("no frame was adjusted")
	}
}

// TestVoiceLevelMidCall checks that SetVoiceLevelDb changes the level of the
// frames written after it, in the call already running.
func TestVoiceLevelMidCall(t *testing.T) {
	const n = 6
	frames := make([]dmr.AMBE, 2*n)
	for i := range frames {
		a := testAMBE(12)[i]
		a[0] &= 0x0F
		a[1] = a[1]&0x0F | 0xC0
		a[4] &^= 0x08 // loud gain index (24)
		frames[i] = a
	}
	h := start(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) { s.VoiceLevelDb = 0 })
	h.waitOpen()
	if err := h.d.StartTX(network.CallHeader{Call: 1, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	for i, a := range frames {
		if i == n {
			h.d.SetVoiceLevelDb(-12)
		}
		if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool {
		_, _, ended := decodeBursts(h.m.Sent(2))
		return ended
	})
	_, got, _ := decodeBursts(h.m.Sent(2))
	if len(got) < len(frames) {
		t.Fatalf("%d frames of %d", len(got), len(frames))
	}
	for i, a := range frames {
		switch {
		case i < n && got[i] != a:
			t.Errorf("frame %d, before the change: altered", i)
		case i >= n && got[i] == a:
			t.Errorf("frame %d, after the change: not cut", i)
		}
	}
}

// startLogged runs a duplex driver whose log is captured.
func startLogged(t *testing.T, o fake.Options, set func(*mmdvm.Settings)) (*harness, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	h := start(t, o, func(s *mmdvm.Settings) {
		s.Logger = slog.New(slog.NewTextHandler(io.Writer(lb), nil))
		if set != nil {
			set(s)
		}
	})
	h.waitOpen()
	return h, lb
}

// waitLog waits until the log holds want.
func waitLog(t *testing.T, lb *logBuf, want string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if strings.Contains(lb.String(), want) {
			return
		}
	}
	t.Fatalf("log has no %q:\n%s", want, lb.String())
}

func writeCall(t *testing.T, d *mmdvm.Driver, call uint64, n int, gap time.Duration) {
	t.Helper()
	if err := d.StartTX(network.CallHeader{Call: call, SrcID: testSrc, TG: testTG, Slot: 2, Private: true}); err != nil {
		t.Fatal(err)
	}
	for _, a := range testAMBE(n) {
		if err := d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(gap)
	}
}

// A modem that takes no bursts (its space stays at 1) gets the slot's
// transmission dropped after the stall timeout, with DMR_ABORT, a warning
// and a "tx done" line with reason stall. min_space is not checked: the slot
// can be seen before the modem's first status (space 0).
func TestStallDropsTransmission(t *testing.T) {
	h, lb := startLogged(t, fake.Options{Space: 1}, func(s *mmdvm.Settings) { s.StallTimeout = 100 * time.Millisecond })
	writeCall(t, h.d, 1, 6, 0)
	waitLog(t, lb, "mmdvm: modem accepted no bursts for 2s, dropping the slot's transmission")
	waitLog(t, lb, "mmdvm: tx done")
	h.waitModem(func(s fake.State) bool { return s.Aborts[1] >= 1 })
	log := lb.String()
	for _, want := range []string{"reason=stall", "written=0", "private=true", "slot=2"} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %q:\n%s", want, log)
		}
	}
	if n := strings.Count(log, "mmdvm: tx done"); n != 1 {
		t.Errorf("%d tx done lines", n)
	}
	// The slot is released: the dropped call takes no more audio.
	if err := h.d.WriteVoice(network.VoiceFrame{Call: 1, Data: make([]byte, 7)}); !errors.Is(err, mmdvm.ErrNoCall) {
		t.Errorf("write after the stall: %v", err)
	}
}

// A transmission started and never ended, with nothing written for the hang
// plus the stall timeout, is ended: the terminator goes out and the
// transmitter is turned off.
func TestStuckOpenTransmissionEnded(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) {
		s.TXHang = 50 * time.Millisecond
		s.StallTimeout = 100 * time.Millisecond
	})
	writeCall(t, h.d, 1, 6, 0)
	waitLog(t, lb, "mmdvm: transmission left open with nothing to send, ending it")
	h.waitModem(func(fake.State) bool { _, _, ended := decodeBursts(h.m.Sent(2)); return ended })
	h.waitModem(func(s fake.State) bool { return !s.TX && s.Mode == mmdvm.ModeIdle })
	waitLog(t, lb, "mmdvm: duplex tx off")
	log := lb.String()
	for _, want := range []string{"mmdvm: duplex tx on", "reason=timeout", "reason=stall"} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %q:\n%s", want, log)
		}
	}
}

// A normal call, even one longer than the hang plus the stall timeout, is
// not cut, and logs one "tx done" with every burst written.
func TestNormalCallLogsOnce(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) {
		s.TXHang = 30 * time.Millisecond
		s.StallTimeout = 60 * time.Millisecond
	})
	writeCall(t, h.d, 1, 60, 5*time.Millisecond)
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	waitLog(t, lb, "mmdvm: tx done")
	waitLog(t, lb, "reason=idle")
	log := lb.String()
	if strings.Contains(log, "accepted no bursts") || strings.Contains(log, "left open") {
		t.Errorf("a normal call was cut:\n%s", log)
	}
	if n := strings.Count(log, "mmdvm: tx done"); n != 1 {
		t.Errorf("%d tx done lines:\n%s", n, log)
	}
	want := len(voiceCall(testAMBE(60), false))
	sent := len(h.m.Sent(2))
	if sent != want {
		t.Errorf("modem got %d bursts, want %d", sent, want)
	}
	for _, w := range []string{"reason=ended", "private=true", "bursts=" + itoa(want), "written=" + itoa(want)} {
		if !strings.Contains(log, w) {
			t.Errorf("log has no %q:\n%s", w, log)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// guardClock is the driver's clock in the call guard tests.
type guardClock struct {
	mu sync.Mutex
	t  time.Time
}

func newGuardClock() *guardClock { return &guardClock{t: time.Now()} }

func (c *guardClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *guardClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// callOn sends a whole call (start, n voice frames, end) on slot.
func callOn(t *testing.T, d *mmdvm.Driver, slot int, call uint64, n int) {
	t.Helper()
	if err := d.StartTX(network.CallHeader{Call: call, SrcID: testSrc, TG: testTG, Slot: slot}); err != nil {
		t.Fatal(err)
	}
	for _, a := range testAMBE(n) {
		if err := d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.EndTX(slot); err != nil {
		t.Fatal(err)
	}
}

const (
	guardFIFO   = 21
	guardFrames = 36 // a call that nearly fills the FIFO
)

// guardHarness runs a duplex driver on a fake clock, a modem with a 21-burst
// FIFO that never drains by itself, and sends call 1 (slot 2) at once. It
// returns after call 1 is on the modem; the clock has not moved.
func guardHarness(t *testing.T) (h *harness, lb *logBuf, clk *guardClock, first int) {
	t.Helper()
	clk = newGuardClock()
	h, lb = startLogged(t, fake.Options{Space: guardFIFO}, func(s *mmdvm.Settings) {
		s.Now = clk.Now
		s.TXHang = mmdvm.DefaultTXHang
		s.MaxLead = -1 // the clock is frozen: the lead cap has its own test
	})
	// The idle FIFO depth is known from the first status replies.
	h.waitModem(func(fake.State) bool { return h.d.Status().Space[1] >= guardFIFO })
	first = len(voiceCall(testAMBE(guardFrames), false))
	if first < 15 || first > guardFIFO-2 {
		t.Fatalf("call 1 is %d bursts", first)
	}
	callOn(t, h.d, 2, 1, guardFrames)
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) == first })
	waitLog(t, lb, "mmdvm: tx done")
	return h, lb, clk, first
}

// A call that follows another within the window waits for the previous
// call's estimated on-air end (its write time plus the bursts still in the
// FIFO at 60 ms each) plus the guard. Nothing is lost, the header goes out
// first (three LC header bursts, then voice with the embedded LC), and the
// tx done line says how long the guard held it.
func TestCallGuardHoldsNextCall(t *testing.T) {
	h, lb, clk, first := guardHarness(t)
	clk.add(100 * time.Millisecond)
	const frames = 18
	callOn(t, h.d, 2, 2, frames)
	second := len(voiceCall(testAMBE(frames), false))
	h.m.Drain(2, first) // the modem has room, so only the guard holds the call
	until := time.Duration(first)*mmdvm.BurstDuration + mmdvm.CallGuard - 100*time.Millisecond

	time.Sleep(60 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != first {
		t.Fatalf("%d bursts on the modem before the guard ended, want %d", n, first)
	}
	clk.add(until - time.Millisecond)
	time.Sleep(60 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != first {
		t.Fatalf("%d bursts on the modem 1 ms before the guard ended, want %d", n, first)
	}
	if st := h.d.Status(); st.Dropped != 0 {
		t.Errorf("%d bursts dropped", st.Dropped)
	}
	clk.add(2 * time.Millisecond)
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) == first+second })
	sent := h.m.Sent(2)
	for i := first; i < first+3; i++ {
		st, ok := sent[i].SlotType()
		if !ok || st.DataType != dmr.DataVoiceLCHeader {
			t.Errorf("burst %d of call 2: slot type %+v, want a voice LC header", i-first, st)
		}
	}
	lc, voice, ended := decodeBursts(sent[first+3:])
	if lc.Src != testSrc || lc.Dst != testTG || !ended || len(voice) < frames {
		t.Errorf("call 2 after its header: LC %+v, %d voice frames, ended %v", lc, len(voice), ended)
	}
	waitDone(t, lb, 2)
	line := tailLine(lb.String(), "mmdvm: tx done")
	if w := logInt(t, line, "waitMs"); w < int(mmdvm.CallGuard.Milliseconds()) {
		t.Errorf("waitMs %d, want at least the guard: %s", w, line)
	}
	for _, f := range []string{"dropped", "naks"} {
		if n := logInt(t, line, f); n != 0 {
			t.Errorf("%s %d: %s", f, n, line)
		}
	}
	if !strings.Contains(line, "written="+itoa(second)) || !strings.Contains(line, "bursts="+itoa(second)) {
		t.Errorf("not every burst of call 2 was written: %s", line)
	}
	if w := logInt(t, firstLine(lb.String(), "mmdvm: tx done"), "waitMs"); w != 0 {
		t.Errorf("call 1 waitMs %d", w)
	}
}

// A call that starts after the previous one's on-air end plus the guard
// has passed is not held.
func TestCallGuardPassed(t *testing.T) {
	h, lb, clk, first := guardHarness(t)
	clk.add(time.Duration(first)*mmdvm.BurstDuration + mmdvm.CallGuard + time.Millisecond)
	h.m.Drain(2, first)
	callOn(t, h.d, 2, 2, 12)
	second := len(voiceCall(testAMBE(12), false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) == first+second })
	waitDone(t, lb, 2)
	if w := logInt(t, tailLine(lb.String(), "mmdvm: tx done"), "waitMs"); w != 0 {
		t.Errorf("waitMs %d, want 0", w)
	}
}

// The guard is per slot: a call on the other slot is written at once.
func TestCallGuardOtherSlot(t *testing.T) {
	h, lb, clk, first := guardHarness(t)
	clk.add(100 * time.Millisecond)
	callOn(t, h.d, 1, 2, 12)
	second := len(voiceCall(testAMBE(12), false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(1)) == second })
	if n := len(h.m.Sent(2)); n != first {
		t.Errorf("%d bursts on slot 2, want %d", n, first)
	}
	waitDone(t, lb, 2)
	if w := logInt(t, tailLine(lb.String(), "mmdvm: tx done"), "waitMs"); w != 0 {
		t.Errorf("waitMs %d, want 0", w)
	}
}

// Bursts the full queue discards are counted on the call's tx done line.
func TestTXDoneCountsDropped(t *testing.T) {
	h, lb := startLogged(t, fake.Options{Space: 1}, func(s *mmdvm.Settings) {
		s.StallTimeout = 100 * time.Millisecond
		s.QueueLen = 10
	})
	writeCall(t, h.d, 1, 30, 0)
	waitLog(t, lb, "mmdvm: tx done")
	line := tailLine(lb.String(), "mmdvm: tx done")
	d := logInt(t, line, "dropped")
	if d == 0 || uint64(d) != h.d.Status().Dropped || !strings.Contains(line, "bursts=10 ") {
		t.Errorf("dropped %d (status %d): %s", d, h.d.Status().Dropped, line)
	}
}

// waitDone waits for n tx done lines.
func waitDone(t *testing.T, lb *logBuf, n int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if strings.Count(lb.String(), "mmdvm: tx done") >= n {
			return
		}
	}
	t.Fatalf("fewer than %d tx done lines:\n%s", n, lb.String())
}

func tailLine(log, sub string) string {
	var out string
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, sub) {
			out = l
		}
	}
	return out
}

func firstLine(log, sub string) string {
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

// logInt is the integer value of key=N in a log line.
func logInt(t *testing.T, line, key string) int {
	t.Helper()
	_, rest, ok := strings.Cut(line, " "+key+"=")
	if !ok {
		t.Fatalf("no %s in %q", key, line)
	}
	v, _, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(v)
	if err != nil {
		t.Fatalf("%s=%q in %q", key, v, line)
	}
	return n
}

// idleOff moves the fake clock until the driver unkeys the hat for being
// idle, and returns the clock at that moment.
func idleOff(t *testing.T, lb *logBuf, clk *guardClock) time.Time {
	t.Helper()
	clk.add(mmdvm.DefaultTXHang + 100*time.Millisecond)
	waitLog(t, lb, "mmdvm: duplex tx off")
	return clk.Now()
}

// The duplex hat stays keyed for 10 s after the last activity, so a call
// that follows within seconds finds the carrier up.
func TestIdleHangIsTenSeconds(t *testing.T) {
	if mmdvm.DefaultTXHang != 10*time.Second {
		t.Fatalf("DefaultTXHang %v, want 10s", mmdvm.DefaultTXHang)
	}
	_, lb, clk, _ := guardHarness(t)
	clk.add(4*time.Second + 500*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	if strings.Contains(lb.String(), "duplex tx off") {
		t.Fatalf("hat unkeyed after 4.5 s:\n%s", lb.String())
	}
	clk.add(5*time.Second + 600*time.Millisecond) // 10.1 s since the last write
	waitLog(t, lb, "mmdvm: duplex tx off")
	if l := firstLine(lb.String(), "duplex tx off"); !strings.Contains(l, "reason=idle") {
		t.Errorf("unkey line: %s", l)
	}
}

// A call that starts shortly after the idle unkey is keyed up at once, but
// its first burst waits for the unkey time plus the guard. Nothing is lost.
func TestRekeyGuardHoldsCall(t *testing.T) {
	h, lb, clk, first := guardHarness(t)
	off := idleOff(t, lb, clk)
	clk.add(300 * time.Millisecond)
	h.m.Drain(2, first)
	const frames = 18
	callOn(t, h.d, 2, 2, frames)
	second := len(voiceCall(testAMBE(frames), false))
	waitLog(t, lb, "mmdvm: duplex tx on")
	time.Sleep(80 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != first {
		t.Fatalf("%d bursts on the modem inside the rekey guard, want %d", n, first)
	}
	clk.add(mmdvm.CallGuard - 300*time.Millisecond - time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	if n := len(h.m.Sent(2)); n != first {
		t.Fatalf("%d bursts 1 ms before txOff+guard, want %d", n, first)
	}
	clk.add(2 * time.Millisecond)
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) == first+second })
	sent := h.m.Sent(2)
	for i := first; i < first+3; i++ {
		st, ok := sent[i].SlotType()
		if !ok || st.DataType != dmr.DataVoiceLCHeader {
			t.Errorf("burst %d of call 2: slot type %+v, want a voice LC header", i-first, st)
		}
	}
	if st := h.d.Status(); st.Dropped != 0 {
		t.Errorf("%d bursts dropped", st.Dropped)
	}
	waitDone(t, lb, 2)
	line := tailLine(lb.String(), "mmdvm: tx done")
	if w := logInt(t, line, "waitMs"); w <= 0 || time.Duration(w)*time.Millisecond > clk.Now().Sub(off) {
		t.Errorf("waitMs %d: %s", w, line)
	}
	if !strings.Contains(line, "written="+itoa(second)) {
		t.Errorf("not every burst was written: %s", line)
	}
}

// A call long after the unkey is not held.
func TestRekeyGuardPassed(t *testing.T) {
	h, lb, clk, first := guardHarness(t)
	idleOff(t, lb, clk)
	clk.add(mmdvm.CallGuard + 500*time.Millisecond)
	h.m.Drain(2, first)
	callOn(t, h.d, 2, 2, 12)
	second := len(voiceCall(testAMBE(12), false))
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) == first+second })
	waitDone(t, lb, 2)
	if w := logInt(t, tailLine(lb.String(), "mmdvm: tx done"), "waitMs"); w != 0 {
		t.Errorf("waitMs %d, want 0", w)
	}
}

// The tx done line names the caller, cleaned for the log.
func TestTXDoneHasCall(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, nil)
	for i, src := range []string{"N0CALL", "n0 call\n\"x\""} {
		call := uint64(i + 1)
		if err := h.d.StartTX(network.CallHeader{Call: call, Src: src, SrcID: testSrc, TG: testTG, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		for _, a := range testAMBE(6) {
			if err := h.d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.d.EndTX(2); err != nil {
			t.Fatal(err)
		}
		waitDone(t, lb, i+1)
	}
	lines := strings.Split(strings.TrimSpace(lb.String()), "\n")
	var done []string
	for _, l := range lines {
		if strings.Contains(l, "mmdvm: tx done") {
			done = append(done, l)
		}
	}
	if !strings.Contains(done[0], " src="+itoa(int(testSrc))+" call=N0CALL dst=") {
		t.Errorf("first line: %s", done[0])
	}
	if !strings.Contains(done[1], " call=N0CALLX ") {
		t.Errorf("second line: %s", done[1])
	}
}

// A network that sends the DMR ID's digits as the callsign (Homebrew style)
// gets the callsign from the ID lookup; an unknown ID leaves call= out rather
// than repeating the ID.
func TestTXDoneCallFromID(t *testing.T) {
	h, lb := startLogged(t, fake.Options{AutoDrain: true}, func(s *mmdvm.Settings) {
		s.Caller = func(id uint32) string {
			if id == testSrc {
				return "N0CALL"
			}
			return ""
		}
	})
	for i, src := range []uint32{testSrc, 7654321} {
		call := uint64(i + 1)
		if err := h.d.StartTX(network.CallHeader{Call: call, Src: itoa(int(src)), SrcID: src, TG: testTG, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		for _, a := range testAMBE(6) {
			if err := h.d.WriteVoice(network.VoiceFrame{Call: call, Data: a[:]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.d.EndTX(2); err != nil {
			t.Fatal(err)
		}
		waitDone(t, lb, i+1)
	}
	var done []string
	for _, l := range strings.Split(lb.String(), "\n") {
		if strings.Contains(l, "mmdvm: tx done") {
			done = append(done, l)
		}
	}
	if !strings.Contains(done[0], " src="+itoa(int(testSrc))+" call=N0CALL dst=") {
		t.Errorf("known ID: %s", done[0])
	}
	if !strings.Contains(done[1], " src=7654321 dst=") || strings.Contains(done[1], "call=") {
		t.Errorf("unknown ID: %s", done[1])
	}
}

// A call queued all at once (a held call let go) is not dumped into the
// modem: the driver stays at most MaxLead ahead of the on-air position, keeps
// the rest queued, and writes every burst in order as the FIFO drains.
func TestLeadCapPacesBurst(t *testing.T) {
	clk := newGuardClock()
	h, lb := startLogged(t, fake.Options{Space: guardFIFO}, func(s *mmdvm.Settings) {
		s.Now = clk.Now
		s.QueueLen = 200
	})
	h.waitModem(func(fake.State) bool { return h.d.Status().Space[1] >= guardFIFO })
	const frames = 40
	want := len(voiceCall(testAMBE(frames), false))
	callOn(t, h.d, 2, 1, frames)
	maxFIFO := func() int { return h.m.State().FIFO[1] }
	capBursts := int(mmdvm.MaxLead / mmdvm.BurstDuration)
	h.waitModem(func(fake.State) bool { return len(h.m.Sent(2)) >= capBursts })
	time.Sleep(100 * time.Millisecond) // the clock is frozen: nothing more may go
	if n := len(h.m.Sent(2)); n != capBursts {
		t.Fatalf("%d bursts written ahead with the clock still, want %d", n, capBursts)
	}
	peak := maxFIFO()
	for step := 0; len(h.m.Sent(2)) < want && step < 500; step++ {
		clk.add(mmdvm.BurstDuration)
		h.m.Drain(2, 1) // one burst went on the air
		time.Sleep(25 * time.Millisecond)
		peak = max(peak, maxFIFO())
	}
	if peak > capBursts {
		t.Errorf("the modem held %d bursts at once, want at most %d", peak, capBursts)
	}
	sent := h.m.Sent(2)
	if len(sent) != want {
		t.Fatalf("%d bursts written, want %d", len(sent), want)
	}
	lc, voice, ended := decodeBursts(sent[3:])
	if lc.Src != testSrc || !ended || len(voice) < frames {
		t.Errorf("call after its header: LC %+v, %d voice frames, ended %v", lc, len(voice), ended)
	}
	waitDone(t, lb, 1)
	line := tailLine(lb.String(), "mmdvm: tx done")
	for _, f := range []string{"dropped", "naks"} {
		if n := logInt(t, line, f); n != 0 {
			t.Errorf("%s %d: %s", f, n, line)
		}
	}
}
