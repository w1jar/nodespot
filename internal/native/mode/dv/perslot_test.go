package dv

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// slotNet is a chanNet with a target per slot (network.SlotUnlinker).
type slotNet struct {
	*chanNet
	unlSlot chan int
	fgtSlot chan int
	fgt     chan struct{}
}

func (n *slotNet) UnlinkSlot(_ context.Context, s int) error { n.unlSlot <- s; return nil }
func (n *slotNet) ForgetSlot(_ context.Context, s int) error { n.fgtSlot <- s; return nil }
func (n *slotNet) Forget(context.Context) error              { n.fgt <- struct{}{}; return nil }

// startSlots starts the DMR mode on both slots of a duplex hat, logged in
// and linked to nothing.
func startSlots(t *testing.T, login bool) (*Mode, *slotNet, network.Sink) {
	t.Helper()
	n := &slotNet{chanNet: newChanNet(network.CodecAMBE), unlSlot: make(chan int, 4), fgtSlot: make(chan int, 4), fgt: make(chan struct{}, 4)}
	s := mode.Settings{Values: base[mode.DMR]}
	m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL", DMRID: 1234567, RFBothSlots: true}, s, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !m.PerSlot() {
		t.Fatal("not per slot")
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	if login {
		sink.Login(ctl.LoginOK, "")
		waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	}
	return m, n, sink
}

// slotTargets is the target ID of TS1 and TS2 in the status ("" for none).
func slotTargets(t *testing.T, st mode.Status) (ts1, ts2 string) {
	t.Helper()
	if len(st.Slots) != 2 || st.Slots[0].Slot != 1 || st.Slots[1].Slot != 2 {
		t.Fatalf("slots %+v", st.Slots)
	}
	if tg := st.Slots[0].Target; tg != nil {
		ts1 = tg.ID
	}
	if tg := st.Slots[1].Target; tg != nil {
		ts2 = tg.ID
	}
	return
}

// A tune on one slot leaves the other slot's tune; Target is the slot tuned
// last; a slot disconnect drops only its slot.
func TestPerSlotTunes(t *testing.T) {
	m, n, _ := startSlots(t, true)
	ctx := context.Background()
	if err := m.Connect(ctx, mode.Target{ID: "91", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.TG != 91 || tu.Slot != 2 {
		t.Fatalf("tune %+v", tu)
	}
	if err := m.Connect(ctx, mode.Target{ID: "3100", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.TG != 3100 || tu.Slot != 1 {
		t.Fatalf("tune %+v", tu)
	}
	st := m.Status()
	if a, b := slotTargets(t, st); a != "3100" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	if st.Target == nil || st.Target.ID != "3100" || st.State != mode.StateConnected {
		t.Fatalf("status %+v", st)
	}
	for _, ss := range st.Slots {
		if ss.State != mode.StateConnected || ss.Detail == "" {
			t.Fatalf("slot %+v", ss)
		}
	}
	// Retuning TS2 changes TS2 only.
	if err := m.Connect(ctx, mode.Target{ID: "92", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	if a, b := slotTargets(t, m.Status()); a != "3100" || b != "92" {
		t.Fatalf("slots %q %q", a, b)
	}
	// Dropping TS2: TS1 stays linked and becomes the target.
	if err := m.DisconnectSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if s := recvT(t, n.unlSlot, "UnlinkSlot"); s != 2 {
		t.Fatalf("unlinked TS%d", s)
	}
	st = m.Status()
	if a, b := slotTargets(t, st); a != "3100" || b != "" {
		t.Fatalf("slots %q %q", a, b)
	}
	if st.Target == nil || st.Target.ID != "3100" || st.State != mode.StateConnected || st.Slots[1].State != mode.StateReady {
		t.Fatalf("status %+v", st)
	}
	// A slot with nothing linked: nothing happens.
	if err := m.DisconnectSlot(ctx, 2); err != nil {
		t.Fatal(err)
	}
	quiet(t, n.unlSlot, "UnlinkSlot")
	// The last slot, quietly: the network forgets, the mode is Ready.
	if err := m.DisconnectQuietSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.fgt, "Forget")
	if st := m.Status(); st.Target != nil || st.State != mode.StateReady {
		t.Fatalf("status %+v", st)
	}
}

// Without a slot a tune takes the slot tuned last, and a full disconnect
// drops both slots.
func TestPerSlotDefaultAndDisconnectAll(t *testing.T) {
	m, n, _ := startSlots(t, true)
	ctx := context.Background()
	_ = m.Connect(ctx, mode.Target{ID: "91"})
	if tu := recvT(t, n.tunes, "tune"); tu.Slot != 2 {
		t.Fatalf("default slot %d", tu.Slot)
	}
	_ = m.Connect(ctx, mode.Target{ID: "3100", Slot: 1})
	recvT(t, n.tunes, "tune")
	_ = m.Connect(ctx, mode.Target{ID: "3101"})
	if tu := recvT(t, n.tunes, "tune"); tu.Slot != 1 {
		t.Fatalf("slot %d, want the last one", tu.Slot)
	}
	if err := m.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.unl, "Unlink")
	if a, b := slotTargets(t, m.Status()); a != "" || b != "" {
		t.Fatalf("slots %q %q", a, b)
	}
}

// Tunes made before the login are all tuned once logged in.
func TestPerSlotTunesAfterLogin(t *testing.T) {
	m, n, sink := startSlots(t, false)
	ctx := context.Background()
	_ = m.Connect(ctx, mode.Target{ID: "91", Slot: 2})
	_ = m.Connect(ctx, mode.Target{ID: "3100", Slot: 1})
	sink.Login(ctl.LoginOK, "")
	got := map[int]uint32{}
	for i := 0; i < 2; i++ {
		tu := recvT(t, n.tunes, "tune")
		got[tu.Slot] = tu.TG
	}
	if got[1] != 3100 || got[2] != 91 {
		t.Fatalf("tunes %v", got)
	}
}

// Network calls on the two slots run at once, each with its own talker.
func TestPerSlotSimultaneousRX(t *testing.T) {
	m, n, sink := startSlots(t, true)
	ctx := context.Background()
	_ = m.Connect(ctx, mode.Target{ID: "91", Slot: 2})
	recvT(t, n.tunes, "tune")
	_ = m.Connect(ctx, mode.Target{ID: "3100", Slot: 1})
	recvT(t, n.tunes, "tune")
	m.SetFrames(true)
	sink.Header(network.CallHeader{Call: 11, SrcID: 2345678, TG: 3100, Slot: 1})
	sink.Header(network.CallHeader{Call: 12, SrcID: 3456789, TG: 91, Slot: 2})
	h1 := recvT(t, m.RecvFrames(), "TS1 header")
	h2 := recvT(t, m.RecvFrames(), "TS2 header")
	if h1.Header.Slot != 1 || h2.Header.Slot != 2 || h1.Call == h2.Call {
		t.Fatalf("headers %+v %+v", h1, h2)
	}
	waitFor(t, "two talkers", func() bool { return len(m.Status().Talkers) == 2 })
	st := m.Status()
	if st.Talkers[0].Slot != 1 || st.Talkers[0].ID != 2345678 || st.Talkers[1].Slot != 2 || st.Talkers[1].ID != 3456789 {
		t.Fatalf("talkers %+v", st.Talkers)
	}
	if st.Slots[0].Talker == nil || st.Slots[0].Talker.ID != 2345678 || st.Slots[1].Talker == nil {
		t.Fatalf("slot talkers %+v", st.Slots)
	}
	sink.Voice(network.VoiceFrame{Call: 12, Data: ambeFrame(1)})
	if f := recvT(t, m.RecvFrames(), "TS2 voice"); f.Kind != mode.FrameVoice || f.Call != h2.Call {
		t.Fatalf("voice %+v", f)
	}
	sink.End(11)
	if f := recvT(t, m.RecvFrames(), "TS1 end"); f.Kind != mode.FrameEnd || f.Call != h1.Call {
		t.Fatalf("end %+v", f)
	}
	waitFor(t, "one talker", func() bool { return len(m.Status().Talkers) == 1 })
	if tk := m.Status().Talker; tk == nil || tk.Slot != 2 {
		t.Fatalf("talker %+v", tk)
	}
	// An RF call on TS1 does not cut the TS2 call.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.starts, "StartTX")
	if !m.Talking() {
		t.Fatal("the TS2 call was cut")
	}
	// A second network call on TS2 waits for the first.
	sink.Header(network.CallHeader{Call: 13, SrcID: 4567890, TG: 91, Slot: 2})
	quiet(t, m.RecvFrames(), "second TS2 header")
}

// An RF call retunes or unlinks only its own slot.
func TestPerSlotRFRetune(t *testing.T) {
	m, n, _ := startSlots(t, true)
	ctx := context.Background()
	var mu sync.Mutex
	type told struct {
		slot int
		id   string
	}
	var got []told
	m.OnSlotRetune(func(s int, tg *mode.Target) {
		mu.Lock()
		defer mu.Unlock()
		id := ""
		if tg != nil {
			id = tg.ID
		}
		got = append(got, told{s, id})
	})
	_ = m.Connect(ctx, mode.Target{ID: "91", Slot: 2})
	recvT(t, n.tunes, "tune")
	_ = m.Connect(ctx, mode.Target{ID: "3100", Slot: 1})
	recvT(t, n.tunes, "tune")
	m.SetFrames(true)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3101, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "retune"); tu.TG != 3101 || tu.Slot != 1 {
		t.Fatalf("retune %+v", tu)
	}
	recvT(t, n.starts, "StartTX")
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")
	if a, b := slotTargets(t, m.Status()); a != "3101" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	// The same talkgroup as the other slot's is a tune of this slot.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "retune"); tu.TG != 91 || tu.Slot != 1 {
		t.Fatalf("retune %+v", tu)
	}
	recvT(t, n.starts, "StartTX")
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")
	// TG 4000 on TS1 unlinks TS1 only.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Slot: 1}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("TG 4000: %v", err)
	}
	if s := recvT(t, n.unlSlot, "UnlinkSlot"); s != 1 {
		t.Fatalf("unlinked TS%d", s)
	}
	if a, b := slotTargets(t, m.Status()); a != "" || b != "91" {
		t.Fatalf("slots %q %q", a, b)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []told{{1, "3101"}, {1, "91"}, {1, ""}}
	if len(got) != len(want) {
		t.Fatalf("told %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("told %+v, want %+v", got, want)
		}
	}
}

// With Timeslots set to one slot the mode keeps one target, as before.
func TestOneSlotIsNotPerSlot(t *testing.T) {
	s := mode.Settings{Values: base[mode.DMR]}
	m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL", DMRID: 1234567, RFBothSlots: true, RFSlot: 1}, s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m.PerSlot() || len(m.Status().Slots) != 0 {
		t.Fatal("per slot with one slot")
	}
	m2, err := New(mode.DMR, mode.Env{Callsign: "N0CALL", DMRID: 1234567}, s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m2.PerSlot() {
		t.Fatal("per slot without both slots")
	}
}
