package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// captureLog collects what the migration logs while the test runs.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func legacyModes(essid map[string]string) map[string]mode.Settings {
	out := map[string]mode.Settings{}
	for n, v := range essid {
		vals := map[string]string{"dmr_id": "1234567", "password": "x", "address": n + ".example.net"}
		if v != "" {
			vals["essid"] = v
		}
		out[n] = mode.Settings{Values: vals}
	}
	return out
}

func hatConfig(m *MMDVMConfig) RadioConfig { return RadioConfig{Preset: "mmdvm", MMDVM: m} }

// BrandMeister's ESSID wins; else the first of TGIF and DMR+ that has one.
func TestMigrateESSIDPicksBrandMeister(t *testing.T) {
	logs := captureLog(t)
	c := &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "3", mode.TGIF: "5", mode.DMR: "7"})}
	c.Normalize()
	if c.Station.ESSID != "03" || c.Station.ESSIDDuplex != "" {
		t.Errorf("station ESSID %q, Duplex %q", c.Station.ESSID, c.Station.ESSIDDuplex)
	}
	for n, s := range c.Modes {
		if _, has := s.Values["essid"]; has {
			t.Errorf("%s still has its ESSID", n)
		}
	}
	if !strings.Contains(logs.String(), "different ESSIDs") {
		t.Errorf("no note that the ESSIDs differed: %s", logs)
	}
	// Idempotent: a second pass changes nothing and logs nothing.
	logs.Reset()
	before, _ := json.Marshal(c)
	c.Normalize()
	after, _ := json.Marshal(c)
	if string(before) != string(after) || logs.Len() != 0 {
		t.Errorf("second pass changed %s -> %s or logged %q", before, after, logs)
	}

	// Without BrandMeister's, TGIF's comes before DMR+'s.
	c = &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "", mode.TGIF: "5", mode.DMR: "7"})}
	c.Normalize()
	if c.Station.ESSID != "05" {
		t.Errorf("station ESSID %q, want 05", c.Station.ESSID)
	}
	c = &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.DMR: "07"})}
	c.Normalize()
	if c.Station.ESSID != "07" {
		t.Errorf("station ESSID %q, want 07", c.Station.ESSID)
	}
}

func TestMigrateESSIDSameEverywhereLogsNothingAboutDifferences(t *testing.T) {
	logs := captureLog(t)
	c := &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "02", mode.TGIF: "2"})}
	c.Normalize()
	if c.Station.ESSID != "02" || strings.Contains(logs.String(), "different") {
		t.Errorf("ESSID %q, log %s", c.Station.ESSID, logs)
	}
}

// A hat whose Timeslots is Duplex takes the ESSID as its Duplex one.
func TestMigrateESSIDDuplexHat(t *testing.T) {
	for name, tc := range map[string]struct {
		radio  RadioConfig
		simp   string
		duplex string
	}{
		"duplex hat":      {hatConfig(&MMDVMConfig{}), "", "03"},
		"simplex setting": {hatConfig(&MMDVMConfig{Duplex: off()}), "03", ""},
		"split":           {hatConfig(&MMDVMConfig{Split: true}), "03", ""},
		"no hat":          {RadioConfig{Preset: "sa818"}, "03", ""},
	} {
		c := &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "3"})}
		c.Station.Radio = tc.radio
		c.Normalize()
		if c.Station.ESSID != tc.simp || c.Station.ESSIDDuplex != tc.duplex {
			t.Errorf("%s: ESSID %q Duplex %q, want %q %q", name, c.Station.ESSID, c.Station.ESSIDDuplex, tc.simp, tc.duplex)
		}
	}
}

// A saved Hotspot ID (DMR ID * 100 + NN) folds into the same migration; another value stays honored.
func TestMigrateESSIDSavedHotspotID(t *testing.T) {
	c := &Config{Version: ConfigVersion, Modes: map[string]mode.Settings{
		mode.TGIF: {Values: map[string]string{"dmr_id": "1234567", "repeater_id": "123456704"}},
		mode.DMR:  {Values: map[string]string{"dmr_id": "1234567", "repeater_id": "7654321"}},
	}}
	c.Normalize()
	if c.Station.ESSID != "04" {
		t.Errorf("ESSID %q, want 04", c.Station.ESSID)
	}
	if _, has := c.Modes[mode.TGIF].Values["repeater_id"]; has {
		t.Error("TGIF kept the converted Hotspot ID")
	}
	if c.Modes[mode.DMR].Values["repeater_id"] != "7654321" {
		t.Error("DMR+ lost its unusual Hotspot ID")
	}
}

// A station ESSID that is set already is not overwritten; a bad old one is dropped.
func TestMigrateESSIDKeepsStationValue(t *testing.T) {
	captureLog(t)
	c := &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "3"})}
	c.Station.ESSID = "09"
	c.Normalize()
	if c.Station.ESSID != "09" || c.Modes[mode.BM].Values["essid"] != "" {
		t.Errorf("ESSID %q, mode %v", c.Station.ESSID, c.Modes[mode.BM].Values)
	}
	c = &Config{Version: ConfigVersion, Modes: legacyModes(map[string]string{mode.BM: "123"})}
	c.Normalize()
	if c.Station.ESSID != "" || c.Modes[mode.BM].Values["essid"] != "" {
		t.Errorf("bad ESSID: station %q mode %v", c.Station.ESSID, c.Modes[mode.BM].Values)
	}
}

// LoadConfig migrates, validates the result, and a saved file loads again unchanged.
func TestLoadConfigMigratesESSID(t *testing.T) {
	captureLog(t)
	path := filepath.Join(t.TempDir(), "node.json")
	old := `{"version":1,"station":{"callsign":"N0CALL","radio":{"preset":"mmdvm","mmdvm":{"rxFreqHz":441000000}},"id":{},"advanced":{}},
	"modes":{"bm":{"values":{"dmr_id":"1234567","essid":"1","password":"x","address":"bm.example.net"}},"tgif":{"values":{"dmr_id":"1234567","essid":"5","password":"x"}}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Station.ESSIDDuplex != "01" || c.Station.ESSID != "" {
		t.Errorf("ESSID %q Duplex %q", c.Station.ESSID, c.Station.ESSIDDuplex)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), `"essid":`) && strings.Contains(string(b), `"values"`) && strings.Count(string(b), `"essid"`) != 0 {
		t.Errorf("the per-mode ESSID is still written:\n%s", b)
	}
	if !strings.Contains(string(b), `"essidDuplex": "01"`) {
		t.Errorf("the Duplex ESSID is not written:\n%s", b)
	}
	c2, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := json.Marshal(c)
	b2, _ := json.Marshal(c2)
	if string(b1) != string(b2) {
		t.Errorf("a second load changed it:\n%s\n%s", b1, b2)
	}
}

func TestESSIDValidation(t *testing.T) {
	for _, v := range []string{"", "1", "01", "99"} {
		c := &Config{Version: ConfigVersion, Station: Station{ESSID: v, ESSIDDuplex: v}}
		c.Normalize()
		if err := c.Validate(); err != nil {
			t.Errorf("ESSID %q refused: %v", v, err)
		}
	}
	for _, v := range []string{"0", "00", "100", "abc", "1.5"} {
		for _, dup := range []bool{false, true} {
			c := &Config{Version: ConfigVersion}
			if dup {
				c.Station.ESSIDDuplex = v
			} else {
				c.Station.ESSID = v
			}
			c.Normalize()
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "ESSID") {
				t.Errorf("ESSID %q (duplex %v) accepted: %v", v, dup, err)
			}
		}
	}
	c := &Config{Version: ConfigVersion, Station: Station{ESSID: "7"}}
	c.Normalize()
	if c.Station.ESSID != "07" {
		t.Errorf("not normalized: %q", c.Station.ESSID)
	}
}

// SaveStation refuses Duplex with the same ESSID for both (empty counts), and takes different ones.
func TestSaveStationDuplexESSIDsMustDiffer(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, reloadDMR)
	st := e.Config().Station
	toDuplex := func(s Station) Station {
		m := *s.Radio.MMDVM
		m.Split = false
		s.Radio.MMDVM = &m
		return s
	}
	// Split -> Duplex with both empty: refused, and nothing changed.
	err := e.SaveStation(toDuplex(st))
	if err == nil || !strings.Contains(err.Error(), "Use different ESSIDs for Duplex and Simplex/Split") {
		t.Fatalf("both empty: %v", err)
	}
	if !e.Config().Station.Radio.MMDVM.Split {
		t.Error("the refused save changed the config")
	}
	// Equal values are refused too, and different ones saved (empty is a value).
	eq := toDuplex(st)
	eq.ESSID, eq.ESSIDDuplex = "03", "03"
	if err := e.SaveStation(eq); err == nil {
		t.Error("equal ESSIDs saved")
	}
	ok := toDuplex(st)
	ok.ESSIDDuplex = "03"
	if err := e.SaveStation(ok); err != nil {
		t.Fatalf("different ESSIDs: %v", err)
	}
	// Changing one of them to the other's value is refused; unrelated saves of a good state are not.
	st = e.Config().Station
	st.ESSID = "03"
	if err := e.SaveStation(st); err == nil {
		t.Error("making them equal saved")
	}
	st = e.Config().Station
	st.Callsign = "N0CALL"
	if err := e.SaveStation(st); err != nil {
		t.Errorf("an unrelated save: %v", err)
	}
	// Split and Simplex do not need different ESSIDs.
	st = e.Config().Station
	m := *st.Radio.MMDVM
	m.Split = true
	st.Radio.MMDVM = &m
	st.ESSID, st.ESSIDDuplex = "03", "03"
	if err := e.SaveStation(st); err != nil {
		t.Errorf("Split with equal ESSIDs: %v", err)
	}
	// An invalid ESSID is refused with its own message.
	st.ESSID = "123"
	if err := e.SaveStation(st); err == nil || !strings.Contains(err.Error(), "ESSID") {
		t.Errorf("bad ESSID: %v", err)
	}
}

// A station already saved as Duplex with equal ESSIDs can still save other settings.
func TestSaveStationKeepsEqualDuplexESSIDsUntouched(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, reloadDMR)
	st := e.Config().Station
	st.Callsign = "N0CALL"
	if err := e.SaveStation(st); err != nil {
		t.Fatalf("equal and unchanged: %v", err)
	}
}

// The ESSID the networks log in with follows the hat's Timeslots.
func TestEnvESSIDFollowsTimeslots(t *testing.T) {
	for name, tc := range map[string]struct {
		slots []int
		mc    *MMDVMConfig
		want  string
	}{
		"duplex":                  {[]int{1, 2}, &MMDVMConfig{}, "22"},
		"split":                   {[]int{1, 2}, &MMDVMConfig{Split: true}, "11"},
		"simplex":                 {[]int{2}, &MMDVMConfig{Duplex: off()}, "11"},
		"simplex-only hat":        {[]int{2}, &MMDVMConfig{}, "11"},
		"hat mode other than DMR": {[]int{1, 2}, &MMDVMConfig{ExperimentalModes: true, HatMode: HatYSF}, "11"},
	} {
		envs := map[string]mode.Env{}
		e, _, _ := slotEngine(t, tc.slots, tc.mc, envs, func(c *Config) { c.Station.ESSID, c.Station.ESSIDDuplex = "11", "22" })
		cfg := e.Config()
		env := e.env(cfg)
		if env.ESSID != tc.want {
			t.Errorf("%s: env ESSID %q, want %q", name, env.ESSID, tc.want)
		}
		// The BrandMeister device ID and login ID are the plain ID with this ESSID.
		s := mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyConnection: "homebrew"}}
		id, err := dv.BMDeviceID(env, s)
		if want := 1234567*100 + map[string]uint32{"11": 11, "22": 22}[tc.want]; err != nil || id != want {
			t.Errorf("%s: BM device ID %d, %v; want %d", name, id, err, want)
		}
	}
	// No hat: the plain ESSID.
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, func(c *Config) { c.Station.ESSID, c.Station.ESSIDDuplex = "11", "22" })
	c := e.Config()
	c.Station.Radio = RadioConfig{Preset: "sa818"}
	if got := e.env(c).ESSID; got != "11" {
		t.Errorf("no hat: ESSID %q", got)
	}
	c.Station.ESSID = ""
	if got := e.env(c).ESSID; got != "" {
		t.Errorf("no hat, empty: ESSID %q", got)
	}
}

// Changing the ESSID rebuilds the running mode: it logs in again with the new ID.
func TestESSIDChangeRebuildsMode(t *testing.T) {
	envs := map[string]mode.Env{}
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, envs, reloadDMR)
	if err := e.SelectSlot(context.Background(), 2, mode.TGIF, nil); err != nil {
		t.Fatal(err)
	}
	if envs[mode.TGIF].ESSID != "" {
		t.Fatalf("env %+v", envs[mode.TGIF])
	}
	st := e.Config().Station
	st.ESSID = "05"
	if err := e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if envs[mode.TGIF].ESSID != "05" {
		t.Errorf("the mode was not rebuilt with the new ESSID: %+v", envs[mode.TGIF])
	}
}

// In Split, a second mode that would log in to a network the other timeslot is on with the same hotspot ID is refused.
func TestSplitRefusesSameNetwork(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{Split: true}, nil, func(c *Config) {
		vals := func() map[string]string {
			return map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x", dv.KeyAddress: "bm.example.net"}
		}
		bm := vals()
		bm[dv.KeyConnection] = "homebrew"
		c.Modes[mode.BM] = mode.Settings{Values: bm}
		c.Modes[mode.DMR] = mode.Settings{Values: vals()}
		c.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyPassword: "x"}}
	})
	ctx := context.Background()
	if err := e.SelectSlot(ctx, 1, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	err := e.SelectSlot(ctx, 2, mode.DMR, &mode.Target{ID: "91"})
	if !errors.Is(err, ErrSameNetwork) || !strings.Contains(err.Error(), "BrandMeister already uses this hotspot ID on TS1") {
		t.Fatalf("DMR+ on BrandMeister's master: %v", err)
	}
	if s := e.Status(); s.Slots[0].Active != mode.BM || s.Slots[1].Active != "" {
		t.Errorf("slots after the refusal: %+v", s.Slots)
	}
	// Another network is fine, and so is the mode that is there already (a new target).
	if err := e.SelectSlot(ctx, 2, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatalf("TGIF: %v", err)
	}
	if err := e.SelectSlot(ctx, 1, mode.BM, &mode.Target{ID: "9"}); err != nil {
		t.Fatalf("BM retune: %v", err)
	}
	// Once the other timeslot is free the mode can come.
	if err := e.SelectSlot(ctx, 2, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, mode.DMR, &mode.Target{ID: "91"}); !errors.Is(err, ErrSameNetwork) {
		t.Errorf("still BrandMeister on TS1: %v", err)
	}
	if err := e.SelectSlot(ctx, 1, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectSlot(ctx, 2, mode.DMR, &mode.Target{ID: "91"}); err != nil {
		t.Errorf("BrandMeister is gone: %v", err)
	}
}

// Duplex has one mode at a time: no check.
func TestDuplexNeverRefusesSameNetwork(t *testing.T) {
	e, _, _ := slotEngine(t, []int{1, 2}, &MMDVMConfig{}, nil, reloadDMR)
	ctx := context.Background()
	if err := e.Select(ctx, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Select(ctx, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
}
