package node

import (
	"context"
	"errors"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

// splitEngine is slotEngine on a duplex DMR hat set to Split, with split
// transmit and receive frequencies.
func splitEngine(t *testing.T, envs map[string]mode.Env, set ...func(*Config)) (*Engine, *slotRF, map[string]*modetest.Fake) {
	t.Helper()
	return slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true, TXFreqHz: 446000000}, envs, set...)
}

// splitTwo selects TGIF on TS1 and BrandMeister on TS2.
func splitTwo(t *testing.T, e *Engine) {
	t.Helper()
	ctx := context.Background()
	if err := e.SelectSlot(ctx, 1, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, mode.BM, &mode.Target{ID: "3100"}); err != nil {
		t.Fatal(err)
	}
}

func (e *Engine) instanceNamed(n string) *instance {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modes[n]
}

// Each slot carries its own mode, built as a simplex hotspot.
func TestSplitTwoHosts(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := splitEngine(t, envs)
	splitTwo(t, e)
	tg, bm := e.instanceNamed(mode.TGIF), e.instanceNamed(mode.BM)
	if rfl.at(1) != tg.m.(mode.FrameMode) || rfl.at(2) != bm.m.(mode.FrameMode) {
		t.Fatalf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	for _, n := range []string{mode.TGIF, mode.BM} {
		env := envs[n]
		if !env.RFSplit || env.RFBothSlots || env.Hat.TXHz != env.Hat.RXHz {
			t.Errorf("%s env %+v, want a simplex login in Split", n, env)
		}
	}
	st := e.Status()
	if !st.Split || len(st.Slots) != 2 || st.Slots[0].Active != mode.TGIF || st.Slots[1].Active != mode.BM {
		t.Fatalf("status %+v", st)
	}
	if st.Active != mode.BM || st.Mode == nil {
		t.Errorf("legacy fields %q %v, want TS2's", st.Active, st.Mode)
	}
	for _, mi := range e.Modes() {
		switch mi.Name {
		case mode.TGIF:
			if !mi.Active || mi.OnSlot != 1 {
				t.Errorf("TGIF info active %v slot %d", mi.Active, mi.OnSlot)
			}
		case mode.BM:
			if !mi.Active || mi.OnSlot != 2 {
				t.Errorf("BM info active %v slot %d", mi.Active, mi.OnSlot)
			}
		}
	}
	c := e.Config()
	if c.Station.Active == nil || c.Station.Active.Mode != mode.BM || c.Station.ActiveTS1 == nil || c.Station.ActiveTS1.Mode != mode.TGIF {
		t.Errorf("saved %+v %+v", c.Station.Active, c.Station.ActiveTS1)
	}
	// Idle on TS1 leaves TS2 alone.
	if err := e.SelectSlot(context.Background(), 1, "", nil); err != nil {
		t.Fatal(err)
	}
	if rfl.at(1) != nil || rfl.at(2) != bm.m.(mode.FrameMode) {
		t.Errorf("after idle on TS1: %v %v", rfl.at(1), rfl.at(2))
	}
	if c := e.Config(); c.Station.ActiveTS1 != nil || c.Station.Active == nil {
		t.Errorf("saved %+v %+v", c.Station.Active, c.Station.ActiveTS1)
	}
}

// One network runs on one slot: asking for it on the other is refused, and
// the control socket names the refusal.
func TestSplitSameModeRefused(t *testing.T) {
	e, _, _ := splitEngine(t, nil)
	splitTwo(t, e)
	err := e.SelectSlot(context.Background(), 2, mode.TGIF, nil)
	if !errors.Is(err, ErrOtherSlot) {
		t.Fatalf("err %v, want ErrOtherSlot", err)
	}
	r := NewServer(e, ServerOptions{}).Do(context.Background(), Request{Op: OpSelect, Args: []byte(`{"mode":"tgif","slot":2}`)})
	if r.OK || r.Code != CodeOtherSlot {
		t.Errorf("reply %+v", r)
	}
	re := &RemoteError{Msg: r.Error, Code: r.Code}
	if !errors.Is(re, ErrOtherSlot) {
		t.Error("RemoteError does not match ErrOtherSlot")
	}
	// Slot 0 finds the slot the mode is on.
	if err := e.SelectSlot(context.Background(), 0, mode.TGIF, &mode.Target{ID: "92"}); err != nil {
		t.Fatal(err)
	}
	if st := e.Status(); st.Slots[0].Active != mode.TGIF || st.Active != mode.BM {
		t.Errorf("status %+v", st)
	}
}

// A disconnect on one slot leaves the other linked.
func TestSplitDisconnectSlot(t *testing.T) {
	e, _, f := splitEngine(t, nil)
	splitTwo(t, e)
	if err := e.DisconnectSlot(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if f[mode.TGIF].Status().Target != nil {
		t.Error("TGIF still linked")
	}
	if f[mode.BM].Status().Target == nil {
		t.Error("BrandMeister lost its link")
	}
	if err := e.DisconnectSlot(context.Background(), 1); err != nil {
		t.Fatal(err) // already unlinked: still the mode on TS1
	}
	if err := e.SelectSlot(context.Background(), 1, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.DisconnectSlot(context.Background(), 1); err == nil {
		t.Error("disconnect on an idle TS1 did not fail")
	}
}

// Both selections come back on a restart.
func TestSplitRestore(t *testing.T) {
	e, rfl, _ := splitEngine(t, nil, func(c *Config) {
		c.Station.Active = &Selection{Mode: mode.BM}
		c.Station.ActiveTS1 = &Selection{Mode: mode.TGIF}
	})
	st := e.Status()
	if !st.Split || st.Slots[0].Active != mode.TGIF || st.Slots[1].Active != mode.BM {
		t.Fatalf("status %+v", st)
	}
	if rfl.at(1) == nil || rfl.at(2) == nil {
		t.Errorf("slots %v %v", rfl.at(1), rfl.at(2))
	}
}

// A call on TS1 is shown on TS1 though the network carries it on its TS2,
// and the announcement for the mode on TS1 goes out on TS1.
func TestSplitCallerSlot(t *testing.T) {
	e, _, f := splitEngine(t, nil, func(c *Config) { c.Station.DMRID = 1234567 })
	splitTwo(t, e)
	f[mode.TGIF].KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2})
	c := e.NowCalling()
	if c == nil || c.Mode != mode.TGIF || c.Talker.Slot != 1 || len(c.Calls) != 1 {
		t.Fatalf("calling %+v", c)
	}
	f[mode.BM].KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2})
	if c := e.NowCalling(); c == nil || c.Mode != mode.BM || len(c.Calls) != 2 || c.Calls[1].Talker.Slot != 1 {
		t.Fatalf("calling %+v", c)
	}
	a, ok := e.hatCall(nil, e.instanceNamed(mode.TGIF))
	if !ok || a.Slot != 1 {
		t.Errorf("announcement %+v %v, want TS1", a, ok)
	}
	if a := e.announceHost("link:" + mode.TGIF); a == nil || a.name != mode.TGIF {
		t.Errorf("announce host %v", a)
	}
}

// A mode code dialed on a slot always wins: a mode on the other slot moves to
// the dialed slot and the other slot goes idle.
func TestSplitDialSwitch(t *testing.T) {
	e, _, _ := splitEngine(t, nil)
	if err := e.SelectSlot(context.Background(), 2, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	e.switchFromRadio(mode.TGIF, 1, 9, 1234567)
	if st := e.Status(); st.Slots[0].Active != mode.TGIF || st.Active != mode.BM {
		t.Fatalf("status %+v", st)
	}
	e.switchFromRadio(mode.BM, 1, 9, 1234567) // BM is on TS2: it moves to TS1
	if st := e.Status(); st.Slots[0].Active != mode.BM || st.Slots[1].Active != "" || st.Active != "" {
		t.Fatalf("status %+v", st)
	}
}

// beaconSet sets Beacon up in a test config.
func beaconSet(c *Config) {
	c.Modes[mode.Beacon] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
}

// No mode is tied to one slot in Split: each one runs on TS1 and on TS2, is linked to the radio on that slot
// only, and answers there.
func TestSplitEveryModeOnEitherSlot(t *testing.T) {
	ctx := context.Background()
	for _, sp := range mode.Specs() {
		for _, slot := range []int{1, 2} {
			e, rfl, _ := splitEngine(t, nil, beaconSet)
			if err := e.SelectSlot(ctx, slot, sp.Name, nil); err != nil {
				t.Errorf("%s on TS%d: %v", sp.Name, slot, err)
				continue
			}
			st := e.Status()
			if st.Slots[slot-1].Active != sp.Name || st.Slots[2-slot].Active != "" {
				t.Errorf("%s on TS%d: status %+v", sp.Name, slot, st.Slots)
			}
			if rfl.at(3-slot) != nil {
				t.Errorf("%s on TS%d is linked to TS%d too", sp.Name, slot, 3-slot)
			}
			if got := e.radioSlot(e.instanceNamed(sp.Name)); got != slot {
				t.Errorf("%s on TS%d: radio slot %d", sp.Name, slot, got)
			}
		}
	}
}

// Beacon on TS1: its calls and announcements go out there though its server uses TS2, it moves like any other
// mode when dialed on the other slot, and with no slot named it goes on TS2.
func TestSplitBeaconOnTS1(t *testing.T) {
	e, rfl, f := splitEngine(t, nil, beaconSet, func(c *Config) { c.Station.DMRID = 1234567 })
	ctx := context.Background()
	r := NewServer(e, ServerOptions{}).Do(ctx, Request{Op: OpSelect, Args: []byte(`{"mode":"beacon","slot":1}`)})
	if !r.OK {
		t.Fatalf("reply %+v", r)
	}
	if err := e.SelectSlot(ctx, 2, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	in := e.instanceNamed(mode.Beacon)
	if rfl.at(1) != in.m.(mode.FrameMode) || rfl.at(2) == rfl.at(1) {
		t.Fatalf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	f[mode.Beacon].KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2})
	if c := e.NowCalling(); c == nil || c.Mode != mode.Beacon || c.Talker.Slot != 1 {
		t.Errorf("calling %+v, want TS1", c)
	}
	if a, ok := e.hatCall(nil, in); !ok || a.Slot != 1 {
		t.Errorf("announcement %+v %v, want TS1", a, ok)
	}
	if err := e.SelectSlot(ctx, 2, mode.Beacon, nil); !errors.Is(err, ErrOtherSlot) {
		t.Errorf("TS2 while on TS1: %v, want ErrOtherSlot", err)
	}
	e.switchFromRadio(mode.Beacon, 2, 9, 1234567) // dialed on TS2: it moves there
	if st := e.Status(); st.Slots[0].Active != "" || st.Slots[1].Active != mode.Beacon {
		t.Errorf("after the dial: %+v", st.Slots)
	}
	e.switchFromRadio(mode.Beacon, 1, 9, 1234567) // and back
	if st := e.Status(); st.Slots[0].Active != mode.Beacon || st.Slots[1].Active != "" {
		t.Errorf("after the dial back: %+v", st.Slots)
	}

	e2, _, _ := splitEngine(t, nil, beaconSet)
	if err := e2.SelectSlot(ctx, 0, mode.Beacon, nil); err != nil {
		t.Fatal(err)
	}
	if st := e2.Status(); st.Slots[1].Active != mode.Beacon {
		t.Errorf("no slot named: %+v", st.Slots)
	}
}

// Beacon comes back on TS1 after a restart.
func TestSplitBeaconRestoredOnTS1(t *testing.T) {
	e, _, _ := splitEngine(t, nil, beaconSet, func(c *Config) {
		c.Station.Active = &Selection{Mode: mode.BM}
		c.Station.ActiveTS1 = &Selection{Mode: mode.Beacon}
	})
	if st := e.Status(); st.Slots[0].Active != mode.Beacon || st.Slots[1].Active != mode.BM {
		t.Errorf("status %+v", st.Slots)
	}
}
