package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The DMR+ Static button: a change saves the static talkgroups, builds the
// mode again with them (a new login) and answers the list. On a node without a
// duplex hat every static is on TS2.
func TestDMRStatic(t *testing.T) {
	cfg := quietConfig()
	cfg.Connections = []mode.Connection{{ID: mode.DMR, Name: "DMR+"}}
	cfg.Modes[mode.DMR] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "address": "master.example.net", "options": "options=TS1_1=11"}}
	var mu sync.Mutex
	var built []mode.Settings
	e, err := New(cfg, Options{Radio: radio.NewFake(), Now: time.Now,
		Build: func(n string, _ mode.Env, s mode.Settings) (mode.Mode, error) {
			if n == mode.DMR {
				mu.Lock()
				built = append(built, s)
				mu.Unlock()
			}
			return modetest.New(n), nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	ctx := context.Background()

	st, err := e.DMRStatic(ctx, DMRAddStatic, 1, 91)
	if err != nil {
		t.Fatal(err)
	}
	if st.Duplex || len(st.Statics) != 2 || st.Statics[0] != (dv.Static{Slot: 2, TG: 11}) || st.Statics[1] != (dv.Static{Slot: 2, TG: 91}) {
		t.Errorf("after add: %+v", st)
	}
	saved := e.Config().Modes[mode.DMR]
	if saved.Get(dv.KeyStatics, "") != "1:11,2:91" || saved.Get(dv.KeyOptions, "") != "" {
		t.Errorf("saved %+v: the hand-typed entry must move into the list", saved.Values)
	}
	mu.Lock()
	n := len(built)
	last := built[len(built)-1]
	mu.Unlock()
	if n < 2 || last.Get(dv.KeyStatics, "") != "1:11,2:91" {
		t.Errorf("the mode was not built again with the new list (%d builds, last %v)", n, last.Values)
	}
	if mi := dmrInfo(e); len(mi.Statics) != 2 || mi.StaticsDuplex {
		t.Errorf("ModeInfo statics %+v duplex %v", mi.Statics, mi.StaticsDuplex)
	}

	// Adding a talkgroup already saved on TS1 changes nothing.
	if _, err = e.DMRStatic(ctx, DMRAddStatic, 2, 11); err != nil {
		t.Fatal(err)
	}
	if got := e.Config().Modes[mode.DMR].Get(dv.KeyStatics, ""); got != "1:11,2:91" {
		t.Errorf("re-adding a TS1 talkgroup on simplex saved %q", got)
	}
	st, err = e.DMRStatic(ctx, DMRRemoveStatic, 2, 11)
	if got := e.Config().Modes[mode.DMR].Get(dv.KeyStatics, ""); got != "2:91" {
		t.Errorf("remove saved %q", got)
	}
	if err != nil || len(st.Statics) != 1 || st.Statics[0].TG != 91 {
		t.Errorf("after remove: %+v, %v", st, err)
	}
	for _, c := range []struct {
		slot, group int
	}{{0, 91}, {3, 91}, {2, 0}, {2, dv.MaxStaticTG + 1}} {
		if _, err := e.DMRStatic(ctx, DMRAddStatic, c.slot, c.group); err == nil {
			t.Errorf("slot %d group %d accepted", c.slot, c.group)
		}
	}
	if _, err := e.DMRStatic(ctx, "nope", 2, 91); err == nil {
		t.Error("an unknown action was accepted")
	}
}

func TestDMRStaticNeedsSavedSettings(t *testing.T) {
	e, err := New(quietConfig(), Options{Radio: radio.NewFake(), Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.DMRStatic(context.Background(), DMRAddStatic, 2, 91); err == nil {
		t.Error("no DMR+ settings, no error")
	}
}

func dmrInfo(e *Engine) ModeInfo {
	for _, m := range e.Modes() {
		if m.Name == mode.DMR {
			return m
		}
	}
	return ModeInfo{}
}

func TestDMRStaticsOneSlot(t *testing.T) {
	s := mode.Settings{Values: map[string]string{dv.KeyStatics: "1:11,2:21", dv.KeyTimeslots: "1"}}
	if got := dmrStatics(true, s); got.Duplex || len(got.Statics) != 2 || got.Statics[0].Slot != 1 || got.Statics[1].Slot != 1 {
		t.Errorf("one slot: %+v", got)
	}
	delete(s.Values, dv.KeyTimeslots)
	if got := dmrStatics(true, s); !got.Duplex || got.Statics[1].Slot != 2 {
		t.Errorf("both slots: %+v", got)
	}
}
