package dv

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

const staticMsg = "TG 91 is static on TS1; not sent on TS2"

// syncBuf is a log sink that is safe to read while the mode writes.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// slotMode is a Homebrew BrandMeister mode on both slots of a duplex hat
// (only: the Timeslots limit, 0 for both), logged in and tuned to TG 91 on
// TS1, on a fake clock.
type slotMode struct {
	m       *Mode
	n       *chanNet
	sink    network.Sink
	log     *syncBuf
	advance func(time.Duration)
	now     func() time.Time
}

func newSlotMode(t *testing.T, only int) *slotMode {
	t.Helper()
	var mu sync.Mutex
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	sm := &slotMode{n: newChanNet(network.CodecAMBE), log: &syncBuf{}}
	sm.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	sm.advance = func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() }
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat, RFBothSlots: true, RFSlot: only, Now: sm.now,
		IsBMMaster: func(string) bool { return true }, Log: slog.New(slog.NewTextHandler(sm.log, nil))}
	m, err := New(mode.BM, env, bmSettings(""), Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return sm.n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	sm.m = m
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sm.sink = recvT(t, sm.n.ran, "network run")
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	sm.sink.Login(ctl.LoginOK, "")
	recvT(t, sm.n.tunes, "tune")
	m.SetFrames(true)
	return sm
}

func statics(tg, slot int) []bmapi.Subscription {
	return []bmapi.Subscription{{Slot: slot, Talkgroup: tg, Kind: bmapi.KindStatic}}
}

// Statics count as known for StaticFactsFresh, much longer than the 2
// minutes of the dynamic facts; only a talkgroup that is static on the
// other slot and not on this one blocks.
func TestStaticFactsTrustWindow(t *testing.T) {
	sm := newSlotMode(t, 0)
	m := sm.m
	blocked := func(tg uint32, slot int) bool { _, msg := m.slotBlock(tg, false, slot); return msg != "" }
	if blocked(91, 2) {
		t.Fatal("blocked with no facts")
	}
	m.BMFacts(statics(91, 1), sm.now())
	if !blocked(91, 2) || blocked(91, 1) || blocked(92, 2) {
		t.Errorf("blocked: 91/TS2 %v, 91/TS1 %v, 92/TS2 %v", blocked(91, 2), blocked(91, 1), blocked(92, 2))
	}
	short, msg := m.slotBlock(91, false, 2)
	if short != staticMsg || msg != staticMsg+". Set the radio channel to TS1." {
		t.Errorf("texts %q %q", short, msg)
	}
	sm.advance(BMFactsFresh + time.Second) // the dynamic facts are stale, the statics are not
	if !blocked(91, 2) {
		t.Error("static facts not trusted after the dynamic freshness")
	}
	sm.advance(StaticFactsFresh - BMFactsFresh - 2*time.Second)
	if !blocked(91, 2) {
		t.Error("static facts not trusted just before the window ends")
	}
	sm.advance(2 * time.Second)
	if blocked(91, 2) {
		t.Error("static facts trusted after the window")
	}
	// A fresh fetch brings them back; static on both slots, or only
	// dynamic on the other slot, does not block.
	m.BMFacts(statics(91, 1), sm.now())
	if !blocked(91, 2) {
		t.Fatal("not blocked after a new fetch")
	}
	m.BMFacts(append(statics(91, 1), statics(91, 2)...), sm.now())
	if blocked(91, 2) {
		t.Error("blocked although static on this slot too")
	}
	m.BMFacts([]bmapi.Subscription{{Slot: 1, Talkgroup: 91, Kind: bmapi.KindDynamic}}, sm.now())
	if blocked(91, 2) {
		t.Error("blocked by a dynamic talkgroup")
	}
	// Private calls are never blocked.
	m.BMFacts(statics(91, 1), sm.now())
	if _, msg := m.slotBlock(91, true, 2); msg != "" {
		t.Error("a private call was blocked")
	}
}

// An RF key-up on the wrong slot is consumed: no retune, nothing to the
// network, a log line and a note that the next call clears.
func TestRFWrongSlotBlocked(t *testing.T) {
	sm := newSlotMode(t, 0)
	m := sm.m
	m.BMFacts(statics(92, 1), sm.now())
	var told []*mode.Target
	m.OnRetune(func(tg *mode.Target) { told = append(told, tg) })
	err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 92, Slot: 2})
	if !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("SendHeader: %v", err)
	}
	quiet(t, sm.n.tunes, "retune")
	quiet(t, sm.n.starts, "StartTX")
	if len(told) != 0 || targetID(m) != "91" {
		t.Errorf("retuned: %v target %q", told, targetID(m))
	}
	want := "TG 92 is static on TS1; not sent on TS2. Set the radio channel to TS1."
	if got := m.Status().Note; got != want {
		t.Errorf("note %q, want %q", got, want)
	}
	if l := sm.log.String(); !strings.Contains(l, "level=INFO") || !strings.Contains(l, "TG 92 is static on TS1; not sent on TS2") {
		t.Errorf("log %q", l)
	}
	// The right slot goes through (a retune to TG 92 on TS1) and clears the note.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 92, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, sm.n.tunes, "retune"); tu.TG != 92 || tu.Slot != 1 {
		t.Errorf("retune %+v", tu)
	}
	if h := recvT(t, sm.n.starts, "StartTX"); h.TG != 92 || h.Slot != 1 {
		t.Errorf("StartTX %+v", h)
	}
	if got := m.Status().Note; got != "" {
		t.Errorf("note %q after a call that went through", got)
	}
}

// Unknown statics allow the call as before.
func TestRFUnknownStaticsAllowed(t *testing.T) {
	sm := newSlotMode(t, 0)
	if err := sm.m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 92, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, sm.n.tunes, "retune"); tu.TG != 92 || tu.Slot != 2 {
		t.Errorf("retune %+v", tu)
	}
	recvT(t, sm.n.starts, "StartTX")
	if got := sm.m.Status().Note; got != "" {
		t.Errorf("note %q", got)
	}
}

// A tune on the wrong slot is refused with the same message and changes nothing.
func TestTuneWrongSlotRefused(t *testing.T) {
	sm := newSlotMode(t, 0)
	m := sm.m
	m.BMFacts(statics(92, 1), sm.now())
	err := m.Connect(context.Background(), mode.Target{ID: "92", Slot: 2})
	var sb *mode.SlotBlockedError
	if !errors.As(err, &sb) || sb.Msg != "TG 92 is static on TS1; not sent on TS2. Set the radio channel to TS1." {
		t.Fatalf("Connect: %v", err)
	}
	quiet(t, sm.n.tunes, "tune")
	if got := targetID(m); got != "91" {
		t.Errorf("target %q", got)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "92", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	recvT(t, sm.n.tunes, "tune")
	// Unknown (stale) statics: allowed.
	sm.advance(StaticFactsFresh + time.Second)
	if err := m.Connect(context.Background(), mode.Target{ID: "92", Slot: 2}); err != nil {
		t.Fatal(err)
	}
}

// With one slot only a call on the other slot is blocked, a target takes
// the slot whatever it says, and the other slot's network calls are dropped.
func TestSingleSlot(t *testing.T) {
	sm := newSlotMode(t, 1)
	m := sm.m
	err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91, Slot: 2})
	if !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("SendHeader on TS2: %v", err)
	}
	quiet(t, sm.n.tunes, "retune")
	quiet(t, sm.n.starts, "StartTX")
	if got := m.Status().Note; got != "TS2 is off (Timeslots: TS1 only)" {
		t.Errorf("note %q", got)
	}
	if l := sm.log.String(); !strings.Contains(l, "level=INFO") || !strings.Contains(l, "TS2 is off (Timeslots: TS1 only)") {
		t.Errorf("log %q", l)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, sm.n.starts, "StartTX"); h.Slot != 1 {
		t.Errorf("StartTX %+v", h)
	}
	if got := m.Status().Note; got != "" {
		t.Errorf("note %q after a call on TS1", got)
	}
	_ = m.EndFrames()
	recvT(t, sm.n.ends, "EndTX")
	// A target on the other slot is tuned on TS1.
	if err := m.Connect(context.Background(), mode.Target{ID: "93", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, sm.n.tunes, "tune"); tu.TG != 93 || tu.Slot != 1 {
		t.Errorf("tune %+v", tu)
	}
	if tg := m.Status().Target; tg == nil || tg.Slot != 1 {
		t.Errorf("target %+v", tg)
	}
	// Network calls: TS2 is dropped, TS1 reaches the radio.
	sm.sink.Header(network.CallHeader{Call: 50, Src: "N1CALL", SrcID: 1234568, TG: 93, Slot: 2})
	quiet(t, m.RecvFrames(), "frame of a TS2 call")
	sm.sink.Header(network.CallHeader{Call: 51, Src: "N1CALL", SrcID: 1234568, TG: 93, Slot: 1})
	if ev := recvT(t, m.RecvFrames(), "header"); ev.Kind != mode.FrameHeader || ev.Header.Slot != 1 {
		t.Errorf("event %+v", ev)
	}
}

// One slot only keeps the duplex login and sets the network's own slot.
func TestSingleSlotNetConfig(t *testing.T) {
	d, _ := lookupDef(mode.BM)
	for _, c := range []struct {
		only int
		slot string
	}{{0, ""}, {1, "1"}, {2, "2"}} {
		env := mode.Env{Hat: duplexHat, RFBothSlots: true, RFSlot: c.only}
		cfg, _, err := d.netConfig(env, bmSettings(""))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Options["rptc_slots"] != "3" || cfg.Options["rf_slots"] != "3" {
			t.Errorf("only %d: login %v", c.only, cfg.Options)
		}
		if cfg.Options["slot"] != c.slot {
			t.Errorf("only %d: slot %q, want %q", c.only, cfg.Options["slot"], c.slot)
		}
		if _, ok := cfg.Options[KeyTimeslots]; ok {
			t.Errorf("only %d: the setting leaked to the network options", c.only)
		}
	}
	for in, want := range map[string]int{"": 0, "both": 0, "1": 1, "2": 2, "x": 0} {
		if got := OnlySlot(mode.Settings{Values: map[string]string{KeyTimeslots: in}}); got != want {
			t.Errorf("OnlySlot(%q) = %d, want %d", in, got, want)
		}
	}
}
