package node

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// keysOf is the sorted top-level keys of v marshaled to JSON.
func keysOf(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// With Split off nothing changes on the wire: the saved radio config, the
// status and "now calling" carry the same keys as before Split existed.
func TestSplitDefaultDuplex(t *testing.T) {
	e, _, f := slotEngine(t, []int{1, 2}, &MMDVMConfig{TXFreqHz: 446000000}, nil)
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	f[mode.TGIF].KeyTalker(mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2})

	c := e.Config()
	b, err := json.Marshal(c.Station.Radio)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"preset":"mmdvm","mmdvm":{"rxFreqHz":441000000,"txFreqHz":446000000}}`; string(b) != want {
		t.Errorf("radio config\n got %s\nwant %s", b, want)
	}
	if got := keysOf(t, c.Station); slices.Contains(got, "activeTs1") {
		t.Errorf("station keys %v", got)
	}
	wantStatus := []string{"active", "callsign", "configured", "id", "mode", "radio", "since", "started"}
	if got := keysOf(t, e.Status()); !reflect.DeepEqual(got, wantStatus) {
		t.Errorf("status keys %v, want %v", got, wantStatus)
	}
	wantCalling := []string{"mode", "talker", "target"}
	if got := keysOf(t, e.NowCalling()); !reflect.DeepEqual(got, wantCalling) {
		t.Errorf("calling keys %v, want %v", got, wantCalling)
	}
	if e.splitOn() {
		t.Error("Split on by default")
	}
}

// Split needs a duplex DMR hat with both slots; anywhere else it is ignored.
func TestSplitIgnoredOnSimplexHat(t *testing.T) {
	if (&MMDVMConfig{Split: true, Duplex: off()}).Resolved().Split {
		t.Error("Split resolved on a simplex hat")
	}
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{2}, &MMDVMConfig{Split: true}, envs)
	if e.splitOn() {
		t.Fatal("Split on a one-slot endpoint")
	}
	if err := e.SelectSlot(context.Background(), 1, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if envs[mode.TGIF].RFSplit || rfl.at(2) == nil {
		t.Errorf("env %+v slot 2 %v", envs[mode.TGIF], rfl.at(2))
	}
	if st := e.Status(); st.Split || st.Slots != nil || st.Active != mode.TGIF {
		t.Errorf("status %+v", st)
	}
	if c := e.Config(); c.Station.ActiveTS1 != nil {
		t.Errorf("TS1 selection saved without Split: %+v", c.Station.ActiveTS1)
	}
}

// Turning Split on (or off) drops every mode and the saved selections, and
// rebuilds the networks with the new login.
func TestSplitSwitchDisconnects(t *testing.T) {
	envs := map[string]mode.Env{}
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, envs, func(c *Config) {
		// Complete settings: saving the station checks every mode.
		c.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x"}}
		delete(c.Modes, mode.BM)
	})
	if err := e.Select(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	st := e.Config().Station
	m := *st.Radio.MMDVM
	m.Split = true
	st.Radio.MMDVM = &m
	if err := e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if s := e.Status(); !s.Split || s.Active != "" || s.Slots[0].Active != "" {
		t.Errorf("status %+v", s)
	}
	if c := e.Config(); c.Station.Active != nil || !c.Station.Radio.MMDVM.Split {
		t.Errorf("saved %+v split %v", c.Station.Active, c.Station.Radio.MMDVM.Split)
	}
	if rfl.at(1) != nil || rfl.at(2) != nil {
		t.Errorf("slots %v %v", rfl.at(1), rfl.at(2))
	}
	if err := e.SelectSlot(context.Background(), 1, mode.TGIF, nil); err != nil {
		t.Fatal(err)
	}
	if !envs[mode.TGIF].RFSplit || rfl.at(1) == nil || rfl.at(2) != nil {
		t.Errorf("env %+v slots %v %v", envs[mode.TGIF], rfl.at(1), rfl.at(2))
	}
	// And back to Duplex.
	st = e.Config().Station
	m = *st.Radio.MMDVM
	m.Split = false
	st.Radio.MMDVM = &m
	st.ESSIDDuplex = "02" // Duplex needs an ESSID of its own
	if err := e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if s := e.Status(); s.Split || s.Active != "" || rfl.at(1) != nil {
		t.Errorf("status %+v slot 1 %v", s, rfl.at(1))
	}
	if c := e.Config(); c.Station.ActiveTS1 != nil {
		t.Errorf("TS1 selection kept: %+v", c.Station.ActiveTS1)
	}
	if err := e.Select(context.Background(), mode.TGIF, nil); err != nil {
		t.Fatal(err)
	}
	if !envs[mode.TGIF].RFBothSlots || rfl.at(1) == nil || rfl.at(2) == nil {
		t.Errorf("Duplex not back: env %+v", envs[mode.TGIF])
	}
}

// Switching Duplex and Split drops BrandMeister's dynamic talkgroups through
// the API, quietly, before every mode stops (an ordinary disconnect's way).
func TestSplitToggleDropsBM(t *testing.T) {
	r := newDropRigMC(t, true, &MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}, dropKey)
	r.tune(t, "91", 2)
	old := r.fake // the toggle rebuilds the mode
	st := r.e.Config().Station
	st.Radio.MMDVM.Split = true
	if err := r.e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if d := r.drops(); !eq(d, []string{"2"}) {
		t.Fatalf("drops %v", d)
	}
	old.mu2.Lock()
	quiets := old.quiets
	old.mu2.Unlock()
	if quiets != 1 {
		t.Errorf("quiet disconnects %d, want 1", quiets)
	}
	if got := r.e.Status(); got.Active != "" {
		t.Errorf("still active: %q", got.Active)
	}
}

// A reload that turns Split off runs exactly the new Active mode in Duplex:
// the modes that ran on TS1 and TS2 stop first and are not restarted onto
// the main slot in map order.
func TestSplitReloadToDuplex(t *testing.T) {
	e, rfl, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, reloadDMR)
	path := filepath.Join(t.TempDir(), "config.json")
	e.o.ConfigPath = path
	ctx := context.Background()
	if err := e.SelectSlot(ctx, 1, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	c := e.Config()
	m := *c.Station.Radio.MMDVM
	m.Split = false
	c.Station.Radio.MMDVM = &m
	c.Station.Active = &Selection{Mode: mode.BM}
	c.Station.ActiveTS1 = nil
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	if err := e.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if s := e.Status(); s.Split || s.Active != mode.BM {
		t.Fatalf("status split=%v active=%q", s.Split, s.Active)
	}
	if h := e.hostFor(1); h == nil || h.name != mode.BM || e.active1 != nil {
		t.Errorf("hosts: %v %v", h, e.active1)
	}
	if in := e.modeNamed(mode.TGIF); in != nil && in.running {
		t.Error("TGIF still running")
	}
	if rfl.at(1) == nil || rfl.at(2) == nil {
		t.Errorf("Duplex not linked: %v %v", rfl.at(1), rfl.at(2))
	}
}

// A reload that turns Split on restores Active on TS2 and ActiveTS1 on TS1.
func TestSplitReloadToSplit(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, reloadDMR)
	path := filepath.Join(t.TempDir(), "config.json")
	e.o.ConfigPath = path
	ctx := context.Background()
	if err := e.Select(ctx, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	c := e.Config()
	m := *c.Station.Radio.MMDVM
	m.Split = true
	c.Station.Radio.MMDVM = &m
	c.Station.Active = &Selection{Mode: mode.BM}
	c.Station.ActiveTS1 = &Selection{Mode: mode.TGIF}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	if err := e.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	s := e.Status()
	if !s.Split || len(s.Slots) != 2 || s.Slots[0].Active != mode.TGIF || s.Slots[1].Active != mode.BM {
		t.Fatalf("status %+v", s)
	}
}

// reloadDMR gives BrandMeister and TGIF the complete settings a saved config needs.
func reloadDMR(c *Config) {
	v := func() mode.Settings {
		return mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x", dv.KeyAddress: "master.example.net"}}
	}
	c.Modes[mode.BM], c.Modes[mode.TGIF] = v(), v()
	c.Modes[mode.TGIF].Values[dv.KeyAddress] = "tgif.example.net" // another network than BrandMeister's (see dv.SameLoginNetwork)
}

// A Split toggle whose save fails leaves the config as it was and the modes
// running.
func TestSplitToggleSaveFailsKeepsModes(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, reloadDMR)
	ctx := context.Background()
	if err := e.Select(ctx, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	e.o.ConfigPath = filepath.Join(t.TempDir(), "missing", "config.json")
	st := e.Config().Station
	m := *st.Radio.MMDVM
	m.Split = true
	st.Radio.MMDVM = &m
	if err := e.SaveStation(st); err == nil {
		t.Fatal("save did not fail")
	}
	if e.splitOn() {
		t.Error("Split on after a failed save")
	}
	if s := e.Status(); s.Active != mode.BM {
		t.Errorf("active %q, want %s", s.Active, mode.BM)
	}
}
