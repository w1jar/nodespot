package node

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// lastWeb is the newest state waiting for o ("" when none).
func lastWeb(o *WebOwner) WebState {
	var st WebState
	for {
		select {
		case s := <-o.C:
			st = s
		default:
			return st
		}
	}
}

// webTalk sends a frame from o on slot before each of n steps.
func (g *rig) webTalk(o *WebOwner, slot, n int) {
	for i := 0; i < n; i++ {
		g.e.WebFrame(o, slot, frame(1234))
		g.step(1)
	}
}

// webRig is an analog rig with BrandMeister linked to TG 91.
func webRig(t *testing.T, set ...func(*Config)) (*rig, *modetest.Fake) {
	t.Helper()
	cfg := quietConfig()
	for _, f := range set {
		f(cfg)
	}
	g := newRig(t, cfg)
	g.sel(mode.BM, &mode.Target{ID: "91"})
	return g, g.fake(mode.BM)
}

func wantWeb(t *testing.T, got WebState, ptt, why string) {
	t.Helper()
	if got.PTT != ptt || got.Why != why {
		t.Fatalf("state %+v, want %s/%s", got, ptt, why)
	}
}

// The browser's audio goes to the mode, shown as the station via the web, and
// never to the radio, Listen or the station ID.
func TestWebTxToTheNetworkOnly(t *testing.T) {
	g, bm := webRig(t, func(c *Config) { c.Station.ID.Enabled = nil }) // the ID is on
	l, _ := g.e.Listen().Add()
	defer l.Close()
	evs, stop := g.e.Subscribe()
	defer stop()
	o := NewWebOwner()
	st := g.e.WebKey(o, 0)
	if st.PTT != WebTX || st.Talker != "N0CALL" || st.Left != 180 {
		t.Fatalf("key: %+v", st)
	}
	g.webTalk(o, 0, 60)
	sent := bm.Sent()
	if len(sent) < 55 || countLoud(sent) < 55 {
		t.Fatalf("the mode got %d frames (%d loud)", len(sent), countLoud(sent))
	}
	if h := g.e.Heard(1); len(h) != 1 || h[0].Via != mode.ViaWeb || h[0].Callsign != "N0CALL" || h[0].Target != "91" {
		t.Fatalf("heard %+v", h)
	}
	if st := lastWeb(o); st.PTT != WebTX || st.Left != 179 {
		t.Fatalf("countdown %+v", st)
	}
	g.e.WebUnkey(o)
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
	wantWeb(t, lastWeb(o), WebIdle, "")
	if h := g.e.Heard(1); h[0].End.IsZero() {
		t.Fatal("the talker did not end")
	}
	var start, end bool
	for len(evs) > 0 {
		ev := <-evs
		if ev.Kind == EventMode && ev.Mode.Talker != nil && ev.Mode.Talker.Via == mode.ViaWeb {
			start = start || ev.Mode.Kind == mode.EventTalkStart
			end = end || ev.Mode.Kind == mode.EventTalkEnd
		}
	}
	if !start || !end {
		t.Fatalf("talk events start %v end %v", start, end)
	}
	g.run(12 * time.Minute) // past the ID interval
	if keyings(g.r.PTTLog()) != 0 || len(g.r.Played()) != 0 {
		t.Fatal("the web transmission keyed the radio")
	}
	if len(l.C) != 0 {
		t.Fatal("the web audio reached Listen")
	}
}

// The mode ended the browser's transmission after it was let through
// (dv.Mode.TxRefused): the AMBE chip taken by the other timeslot, a rate the
// chip does not code, the chip down, or the D-Star link the call was keyed
// on retuned or unlinked (network.ErrSessionEnded, Codex finding on
// fd4a8924: "mode", not "vocoder"). The push-to-talk ends at once, the
// browser is told why, and nothing of it is left: its frames go nowhere,
// the talker ends, and the next key-up works once the vocoder does.
func TestWebTxEndsWhenTheVocoderRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		why  string
	}{
		{"pinned", vocoder.ErrPinned, WebWhyPinned},
		{"unsupported", fmt.Errorf("%w (the D-Star rate)", vocoder.ErrUnsupported), WebWhyVocoder},
		{"chip down", errors.New("dv: the AMBE vocoder is down"), WebWhyVocoder},
		{"retuned", fmt.Errorf("dstar: %w", network.ErrSessionEnded), WebWhyMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, bm := webRig(t)
			o := NewWebOwner()
			wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
			g.webTalk(o, 0, 20)
			lastWeb(o)
			bm.RefuseTx(tc.err)
			g.webTalk(o, 0, 1)
			wantWeb(t, lastWeb(o), WebEnded, tc.why)
			sent := len(bm.Sent())
			g.webTalk(o, 0, 5)
			if n := len(bm.Sent()) - sent; n != 0 {
				t.Fatalf("%d frames after the end", n)
			}
			if _, _, _, ends := bm.Counts(); ends != 1 {
				t.Fatalf("EndTx %d times", ends)
			}
			if h := g.e.Heard(1); len(h) != 1 || h[0].End.IsZero() {
				t.Fatalf("talker %+v", h)
			}
			g.e.WebUnkey(o)
			wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
			g.webTalk(o, 0, 10)
			if st := lastWeb(o); st.PTT == WebEnded {
				t.Fatalf("the next transmission ended: %+v", st)
			}
			g.e.WebUnkey(o)
		})
	}
}

// One browser at a time, and not over someone else.
func TestWebTxBusy(t *testing.T) {
	g, bm := webRig(t)
	o, o2 := NewWebOwner(), NewWebOwner()
	g.e.WebKey(o, 0)
	if st := g.e.WebKey(o2, 0); st.PTT != WebBusy || st.Talker != "Web" || st.Why != WebWhyOther {
		t.Fatalf("second browser: %+v", st)
	}
	g.e.WebFrame(o2, 0, frame(9)) // not the talker's: dropped
	g.e.WebUnkey(o)

	// A network caller.
	bm.Key("N1CALL")
	if st := g.e.WebKey(o, 0); st.PTT != WebBusy || st.Why != WebWhyNet || st.Talker != "N1CALL" {
		t.Fatalf("over a network call: %+v", st)
	}
	bm.Unkey()
	g.step(1)

	// A local station on the radio.
	g.r.SetCarrier(true)
	g.run(300 * time.Millisecond)
	wantWeb(t, g.e.WebKey(o, 0), WebBusy, WebWhyRF)
	g.r.SetCarrier(false)
	g.run(time.Second)

	// The test tone.
	if err := g.e.TestTone(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	wantWeb(t, g.e.WebKey(o, 0), WebBusy, WebWhyTone)
	g.e.StopTestTone()
	g.run(time.Second)

	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("on a quiet channel: %+v", st)
	}
	for _, f := range bm.Sent() {
		if f == frame(9) {
			t.Fatal("the second browser's audio was sent")
		}
	}
}

// No mode, a mode with no link, a bad slot, a missing vocoder: denied.
func TestWebTxDenied(t *testing.T) {
	g := newRig(t, quietConfig())
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyMode)
	g.sel(mode.BM, nil)
	wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyMode)
	wantWeb(t, g.e.WebKey(o, 3), WebDenied, WebWhyOther)
}

// A DMR network whose vocoder is missing cannot send the browser's audio.
func TestWebTxVocoderDenied(t *testing.T) {
	h := newHatRig(t, false)
	if err := h.e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	h.dv(mode.BM).voc.Store(true)
	wantWeb(t, h.e.WebKey(NewWebOwner(), 0), WebDenied, WebWhyVocoder)
}

// The transmit timeout ends it and locks the browser out until it unkeys.
func TestWebTxTimeoutLocks(t *testing.T) {
	g, bm := webRig(t, func(c *Config) { c.Station.Advanced.TxTimeoutS = 2 })
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 110)
	wantWeb(t, lastWeb(o), WebTimeout, "")
	n := len(bm.Sent())
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
	g.webTalk(o, 0, 10)
	wantWeb(t, g.e.WebKey(o, 0), WebTimeout, "")
	g.webTalk(o, 0, 10)
	if len(bm.Sent()) != n {
		t.Fatal("audio sent after the timeout")
	}
	g.e.WebUnkey(o)
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("after unkey: %+v", st)
	}
}

// A second without audio ends it; a short gap is sent as silence.
func TestWebTxDeadMan(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 10)
	g.step(20) // 400 ms gap: still on
	if g.e.web.owner != o {
		t.Fatal("a short gap ended it")
	}
	if sent := bm.Sent(); len(sent) < 25 || countLoud(sent) == len(sent) {
		t.Fatalf("no silence in the gap: %d frames, %d loud", len(sent), countLoud(sent))
	}
	g.webTalk(o, 0, 5)
	g.step(49)
	if g.e.web.owner != o {
		t.Fatal("ended before a second")
	}
	g.step(2)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyOther)
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
}

// A browser that keys and sends nothing is ended too.
func TestWebTxDeadManNoAudio(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.run(1100 * time.Millisecond)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyOther)
	if len(bm.Sent()) != 0 {
		t.Fatal("silence sent before any audio")
	}
}

// Selecting another mode ends it.
func TestWebTxModeSwitch(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 10)
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
	g.webTalk(o, 0, 10)
	if len(g.fake(mode.AllStar).Sent()) != 0 {
		t.Fatal("audio went to the new mode")
	}
	// The link going (no target) ends it too.
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 10)
	if err := g.e.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.webTalk(o, 0, 60)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
}

// A local station keying the radio pre-empts the browser.
func TestWebTxRFPreempts(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 10)
	g.r.SetCarrier(true)
	g.webTalk(o, 0, 20)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyRF)
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
}

// The engine stopping ends it: Run returning, and Close.
func TestWebTxEngineStop(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	clk := audio.NewFakeClock(t0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.e.Run(ctx, clk); close(done) }()
	for i := 0; i < 10; i++ {
		g.e.WebFrame(o, 0, frame(1))
		clk.Tick()
	}
	cancel()
	<-done
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times after Run", ends)
	}

	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 5)
	g.e.Close()
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	if g.e.web.owner != nil {
		t.Fatal("still transmitting after Close")
	}
}

// The connection going releases the key at once.
func TestWebTxRelease(t *testing.T) {
	g, bm := webRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webTalk(o, 0, 10)
	g.e.WebRelease(o)
	if g.e.web.owner != nil {
		t.Fatal("still transmitting")
	}
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
	if st := g.e.WebKey(NewWebOwner(), 0); st.PTT != WebTX {
		t.Fatalf("another browser after the release: %+v", st)
	}
}

// --- On an MMDVM hat ---

// webRF is an RF endpoint whose slots' calls the test sets.
type webRF struct {
	slotRF
	smu sync.Mutex
	st  []rf.SlotStatus
}

func (r *webRF) Status() []rf.SlotStatus {
	r.smu.Lock()
	defer r.smu.Unlock()
	return append([]rf.SlotStatus(nil), r.st...)
}

func (r *webRF) set(st ...rf.SlotStatus) { r.smu.Lock(); r.st = st; r.smu.Unlock() }

// webDV is a DMR network mode like dv.Mode: it sends the browser's audio on
// a slot (SendSlot) and, with per set, keeps a talkgroup per slot.
type webDV struct {
	*frameFake
	per   atomic.Bool
	voc   atomic.Bool // VocoderDown
	wmu   sync.Mutex
	slots map[int]mode.Target
	sends []int // the slot of each SendSlot
	ends  int
	hang  *mode.Target // HangTarget's answer
}

func (d *webDV) HangTarget(int) *mode.Target {
	d.wmu.Lock()
	defer d.wmu.Unlock()
	return d.hang
}

func (d *webDV) VocoderDown() bool                              { return d.voc.Load() }
func (d *webDV) PerSlot() bool                                  { return d.per.Load() }
func (d *webDV) DisconnectSlot(context.Context, int) error      { return nil }
func (d *webDV) DisconnectQuietSlot(context.Context, int) error { return nil }
func (d *webDV) SendSlot(slot int, f audio.Frame) {
	d.wmu.Lock()
	d.sends = append(d.sends, slot)
	d.wmu.Unlock()
	d.Send(f)
}
func (d *webDV) EndSlotTx() { d.wmu.Lock(); d.ends++; d.wmu.Unlock() }
func (d *webDV) sent() (slots []int, ends int) {
	d.wmu.Lock()
	defer d.wmu.Unlock()
	return append([]int(nil), d.sends...), d.ends
}
func (d *webDV) Status() mode.Status {
	st := d.Fake.Status()
	if !d.per.Load() {
		return st
	}
	d.wmu.Lock()
	defer d.wmu.Unlock()
	for s := 1; s <= 2; s++ {
		ss := mode.SlotStatus{Slot: s, State: mode.StateReady}
		if t, ok := d.slots[s]; ok {
			c := t
			ss.Target, ss.State = &c, mode.StateConnected
		}
		st.Slots = append(st.Slots, ss)
	}
	return st
}

type hatRig struct {
	e   *Engine
	rf  *webRF
	mu  sync.Mutex
	now time.Time
	dvs map[string]*webDV
	fks map[string]*modetest.Fake
	// dest: the DMR modes send the browser's audio only to the target
	// keyed up on (destDV)
	dest bool
}

func (h *hatRig) clock() time.Time { h.mu.Lock(); defer h.mu.Unlock(); return h.now }

func (h *hatRig) step(n int) {
	for i := 0; i < n; i++ {
		h.mu.Lock()
		h.now = h.now.Add(audio.FrameDuration)
		now := h.now
		h.mu.Unlock()
		h.e.Step(now)
		h.e.stepHat(now)
	}
}

func (h *hatRig) talk(o *WebOwner, slot, n int) {
	for i := 0; i < n; i++ {
		h.e.WebFrame(o, slot, frame(1234))
		h.step(1)
	}
}

func (h *hatRig) dv(n string) *webDV { h.mu.Lock(); defer h.mu.Unlock(); return h.dvs[n] }

// newHatRig is a node on a duplex DMR hat (Split when split).
func newHatRig(t *testing.T, split bool) *hatRig { return newHatRigDest(t, split, false) }

// newHatRigDest is newHatRig whose DMR modes, with dest, send the browser's
// audio only to the target keyed up on (destDV).
func newHatRigDest(t *testing.T, split, dest bool) *hatRig {
	t.Helper()
	h := &hatRig{now: t0, rf: &webRF{slotRF: slotRF{slots: []int{1, 2}}}, dvs: map[string]*webDV{}, fks: map[string]*modetest.Fake{}, dest: dest}
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	if split {
		mc.Split, mc.TXFreqHz = true, 446000000
	}
	cfg := quietConfig()
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: h.rf, Now: h.clock,
		AMBE: numberAMBE{},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			f := modetest.New(n)
			h.fks[n] = f
			if n == mode.BM || n == mode.TGIF {
				d := &webDV{frameFake: &frameFake{Fake: f, ch: make(chan mode.FrameEvent, 4)}, slots: map[int]mode.Target{}}
				h.dvs[n] = d
				if h.dest {
					return &destDV{webDV: d}, nil
				}
				return d, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	h.e = e
	return h
}

// In Split, TS1's tile transmits on the mode on TS1, TS2's on TS2's.
func TestWebTxSplit(t *testing.T) {
	h := newHatRig(t, true)
	splitTwo(t, h.e)
	o := NewWebOwner()
	if st := h.e.WebKey(o, 1); st.PTT != WebTX {
		t.Fatalf("TS1: %+v", st)
	}
	h.talk(o, 1, 10)
	if s, _ := h.dv(mode.TGIF).sent(); len(s) == 0 || s[0] != 1 {
		t.Fatalf("TGIF (TS1) sends %v", s)
	}
	if len(h.dv(mode.BM).Sent()) != 0 {
		t.Fatal("TS1's audio reached TS2's mode")
	}
	h.e.WebUnkey(o)
	if _, ends := h.dv(mode.TGIF).sent(); ends != 1 {
		t.Fatalf("TGIF ends %d", ends)
	}
	// A network call on TS1 does not stop TS2's tile; an RF call on TS2 does.
	h.rf.set(rf.SlotStatus{Slot: 1, State: rf.StateNet})
	h.step(1)
	wantWeb(t, h.e.WebKey(o, 1), WebBusy, WebWhyNet)
	if st := h.e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("TS2 beside a call on TS1: %+v", st)
	}
	h.talk(o, 2, 10)
	if s, _ := h.dv(mode.BM).sent(); len(s) == 0 || s[0] != 2 {
		t.Fatalf("BM (TS2) sends %v", s)
	}
	h.rf.set(rf.SlotStatus{Slot: 2, State: rf.StateRF})
	h.talk(o, 2, 2)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyRF)
	// Idle on TS2 with TS1 still selected: TS2's tile has no mode.
	h.rf.set()
	h.step(1)
	if err := h.e.SelectSlot(context.Background(), 2, "", nil); err != nil {
		t.Fatal(err)
	}
	wantWeb(t, h.e.WebKey(o, 2), WebDenied, WebWhyMode)
}

// A DMR network on both slots transmits on the tile's slot; an RF call on
// either slot takes its one transmission.
func TestWebTxPerSlot(t *testing.T) {
	h := newHatRig(t, false)
	if err := h.e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	d := h.dv(mode.BM)
	d.wmu.Lock()
	d.slots[1], d.slots[2] = mode.Target{ID: "3100"}, mode.Target{ID: "91"}
	d.wmu.Unlock()
	d.per.Store(true)
	o := NewWebOwner()
	h.rf.set(rf.SlotStatus{Slot: 2, State: rf.StateNet})
	h.step(1)
	wantWeb(t, h.e.WebKey(o, 2), WebBusy, WebWhyNet)
	if st := h.e.WebKey(o, 1); st.PTT != WebTX {
		t.Fatalf("TS1 beside a network call on TS2: %+v", st)
	}
	h.talk(o, 1, 10)
	if s, _ := d.sent(); len(s) == 0 || s[0] != 1 {
		t.Fatalf("sends %v, want slot 1", s)
	}
	if hd := h.e.Heard(1); len(hd) == 0 || hd[0].Via != mode.ViaWeb || hd[0].Slot != 1 || hd[0].Target != "3100" {
		t.Fatalf("heard %+v", hd)
	}
	h.rf.set(rf.SlotStatus{Slot: 2, State: rf.StateRF})
	h.talk(o, 1, 2)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyRF)
	if _, ends := d.sent(); ends != 1 {
		t.Fatalf("ends %d", ends)
	}
	wantWeb(t, h.e.WebKey(o, 1), WebBusy, WebWhyRF)
}

// A per-slot mode with only statics on a slot (no selected target) refuses
// that slot's tile with "target", not "mode".
func TestWebTxNoTarget(t *testing.T) {
	h := newHatRig(t, false)
	if err := h.e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	d := h.dv(mode.BM)
	d.wmu.Lock()
	d.slots[1] = mode.Target{ID: "3100"}
	d.wmu.Unlock()
	d.per.Store(true)
	o := NewWebOwner()
	wantWeb(t, h.e.WebKey(o, 2), WebDenied, WebWhyTarget)
	if st := h.e.WebKey(o, 1); st.PTT != WebTX {
		t.Fatalf("TS1 with a target: %+v", st)
	}
}

// A slot with nothing tuned takes the browser's transmission during the call
// hang: it goes to the hang's talkgroup (the mode tunes it), and it is not
// ended while the tune is on its way.
func TestWebTxDuringHang(t *testing.T) {
	h := newHatRig(t, false)
	if err := h.e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	d := h.dv(mode.BM)
	d.per.Store(true)
	o := NewWebOwner()
	wantWeb(t, h.e.WebKey(o, 2), WebDenied, WebWhyTarget)
	d.wmu.Lock()
	d.hang = &mode.Target{ID: "3100", Slot: 2}
	d.wmu.Unlock()
	if st := h.e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("key during the hang: %+v", st)
	}
	h.talk(o, 2, 100) // two seconds: past the once-a-second link check
	if st := lastWeb(o); st.PTT != WebTX {
		t.Fatalf("ended during the hang: %+v", st)
	}
	if s, _ := d.sent(); len(s) == 0 || s[0] != 2 {
		t.Fatalf("sends %v, want slot 2", s)
	}
	if hd := h.e.Heard(1); len(hd) == 0 || hd[0].Via != mode.ViaWeb || hd[0].Target != "3100" {
		t.Fatalf("heard %+v", hd)
	}
}

// A bridged mode (AllStar on the DMR hat) takes the audio with Send.
func TestWebTxBridged(t *testing.T) {
	h := newHatRig(t, false)
	if err := h.e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	if !h.e.bridged.Load() {
		t.Fatal("not bridged")
	}
	o := NewWebOwner()
	if st := h.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key: %+v", st)
	}
	h.talk(o, 0, 10)
	h.mu.Lock()
	as := h.fks[mode.AllStar]
	h.mu.Unlock()
	if len(as.Sent()) < 5 {
		t.Fatalf("AllStar got %d frames", len(as.Sent()))
	}
	if h.e.Status().Radio.PTT {
		t.Fatal("the radio keyed")
	}
}

// webLevelTalk sends n tone frames of amp from o on slot, one per step.
func (g *rig) webLevelTalk(o *WebOwner, slot, n int, amp float64) {
	for i := 0; i < n; i++ {
		g.e.WebFrame(o, slot, sineFrame(440, amp, i))
		g.step(1)
	}
}

// The browser's audio is leveled to the mode's network target before it is
// encoded, as the radio's audio is: a quiet voice comes out at the target of
// the path (vocoder -25 dBFS RMS), and a hot one comes down to it.
func TestWebTxIsLeveledToTheNetworkTarget(t *testing.T) {
	for _, amp := range []float64{600, 28000} {
		g, bm := webRig(t, func(c *Config) { c.Station.Advanced.RadioAGC = bp(true) })
		o := NewWebOwner()
		g.e.WebKey(o, 0)
		g.webLevelTalk(o, 0, 250, amp)
		sent := bm.Sent()
		if len(sent) < 200 {
			t.Fatalf("amp %v: the mode got %d frames", amp, len(sent))
		}
		last := sent[len(sent)-25:]
		if got := rmsDb(last); math.Abs(got-TargetVocoderDb) > 1.5 {
			t.Fatalf("amp %v: level %.1f dBFS, want about %d", amp, got, TargetVocoderDb)
		}
	}
}

// With the radio AGC off the browser's audio is sent as it is.
func TestWebTxUnleveledWithRadioAGCOff(t *testing.T) {
	g, bm := webRig(t, func(c *Config) { c.Station.Advanced.RadioAGC = bp(false) })
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webLevelTalk(o, 0, 100, 600)
	sent := bm.Sent()
	if got, in := rmsDb(sent[len(sent)-10:]), 20*math.Log10(600/math.Sqrt2/32768); math.Abs(got-in) > 0.3 {
		t.Fatalf("level %.1f dBFS, want the input's %.1f: leveled with the radio AGC off", got, in)
	}
}

// The AGC starts again at every transmission: no gain carried over from a
// loud one, no gate floor of the last.
func TestWebTxAGCResetsPerTransmission(t *testing.T) {
	g, _ := webRig(t, func(c *Config) { c.Station.Advanced.RadioAGC = bp(true) })
	gain := func() float64 {
		g.e.mu.Lock()
		defer g.e.mu.Unlock()
		return g.e.web.agc.GainDb()
	}
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.webLevelTalk(o, 0, 200, 600)
	if v := gain(); v < 5 {
		t.Fatalf("gain %.1f dB after a quiet voice", v)
	}
	g.e.WebUnkey(o)
	g.e.WebKey(o, 0)
	if v := gain(); v != 0 {
		t.Fatalf("gain %.1f dB at a new transmission, want 0", v)
	}
}

// AllStar linked to a remote parrot: the echo of the browser's transmission
// comes back as a network call right after the unkey, and it plays on the
// radio and in Listen: the web transmission leaves no talker, busy or hang
// behind that would hold it back.
func TestWebTxNetworkEchoAfterwardIsHeard(t *testing.T) {
	g := newRig(t, quietConfig())
	g.sel(mode.AllStar, &mode.Target{ID: "2000"})
	as := g.fake(mode.AllStar)
	l, _ := g.e.Listen().Add()
	defer l.Close()
	o := NewWebOwner()
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key: %+v", st)
	}
	g.webTalk(o, 0, 75)
	g.e.WebUnkey(o)
	if keyings(g.r.PTTLog()) != 0 {
		t.Fatal("the web transmission keyed the radio")
	}
	echo := make([]audio.Frame, 50)
	for i := range echo {
		echo[i] = frame(2000)
	}
	g.step(1)
	as.Key("PARROT")
	heard := 0
	for i := 0; i < 50; i++ {
		as.Deliver(echo[i])
		g.step(1)
		for len(l.C) > 0 {
			if f := <-l.C; loud(f.PCM) {
				heard++
			}
		}
	}
	as.Unkey()
	g.step(5)
	for len(l.C) > 0 {
		if f := <-l.C; loud(f.PCM) {
			heard++
		}
	}
	if n := countLoud(g.r.Played()); n < 45 {
		t.Fatalf("%d loud frames of the echo on the radio, want about 50", n)
	}
	if heard < 45 {
		t.Fatalf("%d loud frames of the echo in Listen, want about 50", heard)
	}
}

// The browser's audio is leveled to the network's target, unless the operator
// sets the level by hand: then it goes out as it came. The choice belongs to
// one transmission: a repeated key does not change it, and the next key-up
// without it is leveled again.
func TestWebTxNoLevel(t *testing.T) {
	g, bm := webRig(t, func(c *Config) { c.Station.Advanced.RadioAGC = bp(true) })
	o := NewWebOwner()
	in := frame(400) // quiet: about -38 dBFS
	talk := func() (last audio.Frame) {
		before := len(bm.Sent())
		for i := 0; i < 100; i++ {
			g.e.WebFrame(o, 0, in)
			g.step(1)
		}
		sent := bm.Sent()[before:]
		if len(sent) < 90 {
			t.Fatalf("%d frames sent", len(sent))
		}
		return sent[len(sent)-1]
	}
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	if got := talk(); got == in {
		t.Fatal("not leveled")
	}
	g.e.WebUnkey(o)
	wantWeb(t, g.e.WebKeyNoLevel(o, 0), WebTX, "")
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "") // repeated while on the air
	if got := talk(); got != in {
		t.Fatalf("the level was changed: %d, want %d", got[0], in[0])
	}
	g.e.WebUnkey(o)
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	if got := talk(); got == in {
		t.Fatal("the next transmission is not leveled")
	}
}
