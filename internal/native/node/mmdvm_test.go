package node

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

type testModem struct {
	mu      sync.Mutex
	st      radio.ModemStatus
	reopens int
}

func (m *testModem) Status() radio.ModemStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}

func (m *testModem) Reopen() {
	m.mu.Lock()
	m.reopens++
	m.mu.Unlock()
}

func ip(v int) *int { return &v }

func TestMMDVMConfigDefaults(t *testing.T) {
	var nilCfg *MMDVMConfig
	want := MMDVMSettings{Device: "/dev/serial0", Baud: 115200, Duplex: true, ColorCode: 1,
		RFPower: 100, TXInvert: true, RXLevel: 50, TXLevel: 50, CWIDLevel: 50, HatMode: HatDMR, P25NAC: DefaultP25NAC, LevelerOn: true, LevelerMemoryOn: true, LevelerTargetDb: -38,
		CallGapMs: 300, RadioDelayMs: 500, TXOff: TXOffNoFreq}
	if got := nilCfg.Resolved(); !got.Equal(want) {
		t.Errorf("nil: %+v", got)
	}
	if got := (&MMDVMConfig{}).Resolved(); !got.Equal(want) || got.TXHold {
		t.Errorf("empty: %+v", got)
	}
	if got := (&MMDVMConfig{LevelerTargetDb: ip(-33)}).Resolved(); got.LevelerTargetDb != -33 {
		t.Errorf("leveler target %d", got.LevelerTargetDb)
	}
	if got := (&MMDVMConfig{VoiceLevelDb: ip(-12)}).Resolved(); got.VoiceLevelDb != -12 {
		t.Errorf("voice level %d", got.VoiceLevelDb)
	}
	if got := (&MMDVMConfig{CallGapMs: ip(0), RadioDelayMs: ip(1200)}).Resolved(); got.CallGapMs != 0 || got.RadioDelayMs != 1200 {
		t.Errorf("air timing %d %d", got.CallGapMs, got.RadioDelayMs)
	}
	off := false
	got := (&MMDVMConfig{Device: "/dev/ttyAMA0", Baud: 460800, Duplex: &off, ColorCode: ip(0), RFPower: ip(50),
		ResetGPIO: ip(12), TXHold: true}).Resolved()
	if got.Device != "/dev/ttyAMA0" || got.Baud != 460800 || got.Duplex || got.ColorCode != 0 ||
		got.RFPower != 50 || got.ResetGPIO == nil || *got.ResetGPIO != 12 || !got.TXHold {
		t.Errorf("set: %+v", got)
	}
	a, b := got, got
	b.ResetGPIO = ip(12)
	if !a.Equal(b) {
		t.Error("equal reset pins compare different")
	}
	b.ResetGPIO = ip(13)
	if a.Equal(b) {
		t.Error("different reset pins compare equal")
	}
	b.ResetGPIO = nil
	if a.Equal(b) {
		t.Error("a reset pin and none compare equal")
	}
}

// The leveler's target loudness is not written to node.json at its default.
func TestLevelerTargetOmittedAtDefault(t *testing.T) {
	for _, tc := range []struct {
		v    int
		want string
	}{{-38, ""}, {-35, `"levelerTargetDb":-35`}} {
		c := &Config{Version: ConfigVersion, Station: Station{Radio: RadioConfig{Preset: "mmdvm", MMDVM: &MMDVMConfig{LevelerTargetDb: ip(tc.v)}}}}
		c.Normalize()
		b, err := json.Marshal(c.Station.Radio.MMDVM)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(b), "levelerTargetDb"); got != (tc.want != "") || (tc.want != "" && !strings.Contains(string(b), tc.want)) {
			t.Errorf("%d: %s", tc.v, b)
		}
		if got := c.Station.Radio.MMDVM.Resolved().LevelerTargetDb; got != tc.v {
			t.Errorf("%d: resolved %d", tc.v, got)
		}
	}
}

func TestMMDVMConfigValidate(t *testing.T) {
	cases := []struct {
		name string
		m    MMDVMConfig
		want string
	}{
		{"defaults", MMDVMConfig{}, ""},
		{"all set", MMDVMConfig{Device: "/dev/ttyAMA0", Baud: 115200, RXFreqHz: 441000000, TXFreqHz: 446000000,
			DMRRXOffsetHz: ip(-500), RFPower: ip(100), ColorCode: ip(15), ResetGPIO: ip(0)}, ""},
		{"relative device", MMDVMConfig{Device: "serial0"}, "serial port"},
		{"device outside /dev", MMDVMConfig{Device: "/etc/passwd"}, "serial port"},
		{"device with dots", MMDVMConfig{Device: "/dev/../etc/passwd"}, "serial port"},
		{"baud", MMDVMConfig{Baud: 9600}, "baud"},
		{"rx freq", MMDVMConfig{RXFreqHz: 1000}, "receive frequency"},
		{"tx freq", MMDVMConfig{TXFreqHz: 2000000000}, "transmit frequency"},
		{"offset", MMDVMConfig{NXDNRXOffsetHz: ip(200000)}, "offset"},
		{"vhf on a dual hat", MMDVMConfig{RXFreqHz: 144800000}, "below 420 MHz"},
		{"vhf simplex", MMDVMConfig{RXFreqHz: 144800000, Duplex: bp(false)}, ""},
		{"banned 70 cm", MMDVMConfig{RXFreqHz: 436000000}, "bans"},
		{"banned 2 m", MMDVMConfig{RXFreqHz: 145900000, Duplex: bp(false)}, "bans"},
		{"gap", MMDVMConfig{RXFreqHz: 300000000, Duplex: bp(false)}, "none of the bands"},
		{"offset pushes into the ban", MMDVMConfig{RXFreqHz: 434950000, DMRRXOffsetHz: ip(100000)}, "bans"},
		{"tx default is rx", MMDVMConfig{RXFreqHz: 441000000}, ""},
		{"power", MMDVMConfig{RFPower: ip(101)}, "RF power"},
		{"color code", MMDVMConfig{ColorCode: ip(16)}, "color code"},
		{"reset gpio", MMDVMConfig{ResetGPIO: ip(-1)}, "reset GPIO"},
		{"rx level", MMDVMConfig{RXLevel: ip(101)}, "level"},
		{"tx level", MMDVMConfig{TXLevel: ip(-1)}, "level"},
		{"cw id level high", MMDVMConfig{CWIDLevel: ip(101)}, "level"},
		{"cw id level low", MMDVMConfig{CWIDLevel: ip(-1)}, "level"},
		{"cw id level 0 and 100", MMDVMConfig{CWIDLevel: ip(0)}, ""},
		{"levels set", MMDVMConfig{RXLevel: ip(0), TXLevel: ip(100), TXInvert: bp(false)}, ""},
		{"voice level too low", MMDVMConfig{VoiceLevelDb: ip(-25)}, "radio volume"},
		{"voice level positive", MMDVMConfig{VoiceLevelDb: ip(3)}, "radio volume"},
		{"voice level min", MMDVMConfig{VoiceLevelDb: ip(-24)}, ""},
		{"leveler target min", MMDVMConfig{LevelerTargetDb: ip(-44)}, ""},
		{"leveler target max", MMDVMConfig{LevelerTargetDb: ip(-30)}, ""},
		{"leveler target too low", MMDVMConfig{LevelerTargetDb: ip(-45)}, "target loudness"},
		{"leveler target too high", MMDVMConfig{LevelerTargetDb: ip(-29)}, "target loudness"},
		{"dmr hat", MMDVMConfig{HatMode: "dmr"}, ""},
		{"ysf hat", MMDVMConfig{HatMode: "ysf"}, ""},
		{"nxdn hat", MMDVMConfig{HatMode: "nxdn"}, ""},
		{"p25 hat", MMDVMConfig{HatMode: "p25"}, ""},
		{"ysf experimental", MMDVMConfig{HatMode: "ysf", ExperimentalModes: true, Duplex: bp(false)}, ""},
		{"p25 experimental", MMDVMConfig{HatMode: "p25", ExperimentalModes: true}, ""},
		{"unknown hat", MMDVMConfig{HatMode: "pocsag", ExperimentalModes: true}, "hat mode"},
		{"dstar hat", MMDVMConfig{HatMode: HatDStar, ExperimentalModes: true}, ""},
		{"dstar hat, not experimental", MMDVMConfig{HatMode: HatDStar}, "D-Star hat mode is experimental"},
		{"dstar offset too far", MMDVMConfig{DStarRXOffsetHz: ip(100001)}, "D-Star receive offset"},
		{"nac", MMDVMConfig{P25NAC: ip(4096)}, "NAC"},
		{"ran", MMDVMConfig{NXDNRAN: ip(64)}, "RAN"},
		{"nxdn offset", MMDVMConfig{NXDNRXOffsetHz: ip(-100000)}, ""},
		{"nxdn offset too far", MMDVMConfig{NXDNRXOffsetHz: ip(100001)}, "NXDN receive offset"},
		{"nxdn offset into a banned range", MMDVMConfig{HatMode: HatNXDN, ExperimentalModes: true, RXFreqHz: 438000100, NXDNRXOffsetHz: ip(-200)}, "435"},
		{"dmr offset too far", MMDVMConfig{DMRRXOffsetHz: ip(-100001)}, "DMR receive offset"},
		{"ysf offset too far", MMDVMConfig{YSFRXOffsetHz: ip(100001)}, "YSF receive offset"},
		{"p25 offset too far", MMDVMConfig{P25RXOffsetHz: ip(100001)}, "P25 receive offset"},
		{"nxdn offset unused in dmr", MMDVMConfig{RXFreqHz: 438000100, NXDNRXOffsetHz: ip(-200)}, ""},
		{"call gap set", MMDVMConfig{CallGapMs: ip(0), RadioDelayMs: ip(3000)}, ""},
		{"call gap max", MMDVMConfig{CallGapMs: ip(2000), RadioDelayMs: ip(0)}, ""},
		{"call gap too long", MMDVMConfig{CallGapMs: ip(2050)}, "gap between calls"},
		{"call gap negative", MMDVMConfig{CallGapMs: ip(-50)}, "gap between calls"},
		{"call gap step", MMDVMConfig{CallGapMs: ip(310)}, "gap between calls"},
		{"radio delay too long", MMDVMConfig{RadioDelayMs: ip(3050)}, "radio delay"},
		{"radio delay step", MMDVMConfig{RadioDelayMs: ip(125)}, "radio delay"},
	}
	for _, tc := range cases {
		m := tc.m
		c := &Config{Version: ConfigVersion, Station: Station{Radio: RadioConfig{Preset: " MMDVM ", MMDVM: &m}}}
		c.Normalize()
		err := c.Validate()
		if (tc.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
		if c.Station.Radio.Preset != "mmdvm" {
			t.Errorf("%s: preset %q", tc.name, c.Station.Radio.Preset)
		}
	}
}

// The mmdvm settings load from node.json (the strict decoder knows them).
func TestMMDVMConfigLoads(t *testing.T) {
	var c Config
	raw := `{"version":1,"station":{"radio":{"preset":"mmdvm","mmdvm":{"device":"/dev/serial0","baud":115200,
		"duplex":true,"rxFreqHz":441000000,"txFreqHz":446000000,"colorCode":1,"allowTx":false,"resetGpio":20,
		"callGapMs":250,"radioDelayMs":700}}}}`
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if m := c.Station.Radio.MMDVM; m == nil || *m.ResetGPIO != 20 || m.RXFreqHz != 441000000 {
		t.Errorf("mmdvm %+v", m)
	}
}

// A node.json or backup from before the Allow transmit switch was removed still loads, whatever
// allowTx said: the key is ignored, not written again, and the hat transmits when it is set up.
func TestMMDVMOldAllowTxLoads(t *testing.T) {
	for _, v := range []string{"false", "true"} {
		var m MMDVMConfig
		if err := json.Unmarshal([]byte(`{"rxFreqHz":441000000,"allowTx":`+v+`}`), &m); err != nil {
			t.Fatalf("allowTx %s: %v", v, err)
		}
		if b, _ := json.Marshal(m); strings.Contains(string(b), "allowTx") {
			t.Errorf("written again: %s", b)
		}
		if got := m.ResolvedFor(Station{Callsign: "N0CALL", DMRID: 1234567}); !got.Transmits() {
			t.Errorf("allowTx %s: does not transmit: %q", v, got.TXOff)
		}
	}
}

// Each condition turns transmit off with its own reason, and the hold clears with a save that does not carry it.
func TestMMDVMTXOff(t *testing.T) {
	st := Station{Callsign: "N0CALL", DMRID: 1234567}
	zero := 0
	for _, tc := range []struct {
		name string
		m    MMDVMConfig
		st   Station
		want string
	}{
		{"set up", MMDVMConfig{RXFreqHz: 441000000}, st, ""},
		{"no frequency", MMDVMConfig{}, st, TXOffNoFreq},
		{"bad frequency", MMDVMConfig{RXFreqHz: 146520000}, st, TXOffNoFreq}, // duplex takes UHF only
		{"no callsign", MMDVMConfig{RXFreqHz: 441000000}, Station{DMRID: 1234567}, TXOffCallsign},
		{"no DMR ID", MMDVMConfig{RXFreqHz: 441000000}, Station{Callsign: "N0CALL"}, TXOffDMRID},
		{"hold", MMDVMConfig{RXFreqHz: 441000000, TXHold: true}, st, TXOffHold},
		{"power 0", MMDVMConfig{RXFreqHz: 441000000, RFPower: &zero}, st, TXOffPower0},
		{"hat mode", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatP25, ExperimentalModes: true}, st, ""},
		{"hat mode, no callsign", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatYSF, ExperimentalModes: true}, Station{DMRID: 1234567}, TXOffCallsign},
		{"hat mode, hold", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatNXDN, ExperimentalModes: true, TXHold: true}, st, TXOffHold},
		{"hat mode, power 0", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatYSF, ExperimentalModes: true, RFPower: &zero}, st, TXOffPower0},
	} {
		if got := tc.m.ResolvedFor(tc.st).TXOff; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The modem card says why the hat is not transmitting, and a Save from the
// Channel card (a station without txHold) clears the hold and asks for a restart to transmit.
func TestMMDVMTXHoldClearedBySave(t *testing.T) {
	m := &testModem{st: radio.ModemStatus{Open: true, DuplexCapable: true, Duplex: true}}
	e := mmdvmEngineWith(t, m, nil, &MMDVMConfig{RXFreqHz: 441000000, TXHold: true})
	mi := e.ModemInfo()
	if mi.Transmit || !mi.TXHold || mi.TXOff != TXOffHold || !strings.Contains(strings.Join(mi.Notes, "|"), TXHoldNote) {
		t.Errorf("held: %+v", mi)
	}
	st := e.Config().Station
	st.Radio.MMDVM = &MMDVMConfig{RXFreqHz: 441000000} // what the web form sends: no txHold
	if err := e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if got := e.Config().Station.Radio.MMDVM; got.TXHold {
		t.Errorf("hold kept: %+v", got)
	}
}

func mmdvmEngine(t *testing.T, m Modem, changed func()) *Engine {
	t.Helper()
	return mmdvmEngineWith(t, m, changed, nil)
}

func mmdvmEngineWith(t *testing.T, m Modem, changed func(), mm *MMDVMConfig) *Engine {
	t.Helper()
	cfg := quietConfig()
	cfg.Modes = nil
	cfg.Station.DMRID = 1234567
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mm}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: m, ModemConfig: cfg.Station.Radio.MMDVM.ResolvedFor(cfg.Station), RadioChanged: changed, Now: time.Now,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestModemInfo(t *testing.T) {
	m := &testModem{st: radio.ModemStatus{Open: true, Protocol: 1,
		Description: "MMDVM_HS-v1.6.1 20231115 14.7456MHz dual ADF7021 FW by AUTHORS. GitID #7e16099",
		Board:       "MMDVM_HS", Firmware: "1.6.1", BuildDate: "2023-11-15", DuplexCapable: true, Duplex: true,
		Modes: []string{"dmr"}, State: "idle", Flags: 0x04, RXOverflow: true, RXOverflows: 3, Space: [2]int{10, 25},
		Reopens: 2, NAKs: 1, Error: "mmdvm: no answer"}}
	e := mmdvmEngine(t, m, nil)
	if e.Status().RestartRequired || e.RadioInfo().RestartRequired {
		t.Error("restart required with the settings the modem runs")
	}
	if e.Status().Radio.Present {
		t.Error("the sound-chip radio reads as present")
	}
	mi := e.ModemInfo()
	if !mi.Configured || !mi.Running || !mi.Connected || !mi.DetectOnly || mi.Device != "/dev/serial0" ||
		mi.Baud != 115200 || mi.Protocol != 1 || mi.Board != "MMDVM_HS" || mi.Firmware != "1.6.1" ||
		mi.BuildDate != "2023-11-15" || !mi.DuplexCapable || mi.State != "idle" || mi.Flags.Raw != 4 ||
		!mi.Flags.RXOverflow || mi.RXOverflows != 3 || mi.Reopens != 2 || mi.LastError != "mmdvm: no answer" {
		t.Errorf("modem info %+v", mi)
	}
	if err := e.ResetModem(); err != nil || m.reopens != 1 {
		t.Errorf("reset: %v, %d reopens", err, m.reopens)
	}
	s := NewServer(e, ServerOptions{})
	r := do(t, s, OpModemStatus, nil)
	if !r.OK {
		t.Fatal(r.Error)
	}
	b := mustJSON(t, r.Data)
	for _, k := range []string{`"board":"MMDVM_HS"`, `"firmware":"1.6.1"`, `"buildDate":"2023-11-15"`, `"duplexCapable":true`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("modem_status lacks %s: %s", k, b)
		}
	}
	if strings.Contains(strings.ToLower(string(b)), "udid") {
		t.Errorf("modem_status names a unique ID: %s", b)
	}
	if r := do(t, s, OpModemReset, nil); !r.OK || m.reopens != 2 {
		t.Errorf("modem_reset: %+v, %d reopens", r, m.reopens)
	}
}

func TestModemInfoNoModem(t *testing.T) {
	g := newRig(t, quietConfig())
	mi := g.e.ModemInfo()
	if mi.Configured || mi.Running || mi.Connected || mi.Device != "/dev/serial0" {
		t.Errorf("modem info %+v", mi)
	}
	if err := g.e.ResetModem(); err != ErrNoModem {
		t.Errorf("reset: %v", err)
	}
	if r := do(t, NewServer(g.e, ServerOptions{}), OpModemReset, nil); r.OK {
		t.Error("modem_reset with no modem succeeded")
	}
}

func TestMMDVMChangeAsksForRestart(t *testing.T) {
	tests := []struct {
		name string
		edit func(*RadioConfig)
		want bool
	}{
		{"nothing", func(*RadioConfig) {}, false},
		{"defaults spelled out", func(r *RadioConfig) {
			r.MMDVM = &MMDVMConfig{Device: "/dev/serial0", Baud: 115200, ColorCode: ip(1), RFPower: ip(100),
				TXInvert: bp(true), RXLevel: ip(50), TXLevel: ip(50), CWIDLevel: ip(50)}
		}, false},
		{"device", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{Device: "/dev/ttyAMA0"} }, true},
		{"color code", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{ColorCode: ip(2)} }, true},
		{"restore hold", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{TXHold: true} }, true},
		{"preset", func(r *RadioConfig) { r.Preset = "none" }, true},
		// The CW ID level is in SET_CONFIG: the modem is reopened (CW ID on or off is not).
		{"cw id level", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{CWIDLevel: ip(30)} }, true},
		{"cw id on", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{CWID: true} }, false},
		// The DMR receive level is applied live: no restart.
		{"voice level", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{VoiceLevelDb: ip(-12)} }, false},
		// So is the leveler's target loudness.
		{"leveler target", func(r *RadioConfig) { r.MMDVM = &MMDVMConfig{LevelerTargetDb: ip(-32)} }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := make(chan struct{}, 1)
			e := mmdvmEngine(t, &testModem{}, func() { called <- struct{}{} })
			st := e.Config().Station
			tt.edit(&st.Radio)
			if err := e.SaveStation(st); err != nil {
				t.Fatal(err)
			}
			wait := 100 * time.Millisecond
			if tt.want {
				wait = 10 * time.Second
			}
			got := false
			select {
			case <-called:
				got = true
			case <-time.After(wait):
			}
			if got != tt.want || e.Status().RestartRequired != tt.want {
				t.Fatalf("restart asked %v, status %v, want %v", got, e.Status().RestartRequired, tt.want)
			}
		})
	}
}

// Transmit shows in the modem info only with a receive frequency, the callsign and DMR ID set,
// RF power above 0 and no restore hold; the notes say which mode the hat is in and why not.
func TestModemInfoTransmit(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    MMDVMConfig
		want bool
	}{
		{"on", MMDVMConfig{RXFreqHz: 441000000}, true},
		{"restore hold", MMDVMConfig{RXFreqHz: 441000000, TXHold: true}, false},
		{"RF power 0", MMDVMConfig{RXFreqHz: 441000000, RFPower: ip(0)}, false},
		{"no frequency", MMDVMConfig{}, false},
		{"hat mode", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatYSF, ExperimentalModes: true, Duplex: bp(false)}, true},
		{"hat mode, RF power 0", MMDVMConfig{RXFreqHz: 441000000, HatMode: HatYSF, ExperimentalModes: true, RFPower: ip(0)}, false},
	} {
		m := &testModem{st: radio.ModemStatus{Open: true, DuplexCapable: true, Duplex: true}}
		mi := mmdvmEngineWith(t, m, nil, &tc.m).ModemInfo()
		if mi.Transmit != tc.want {
			t.Errorf("%s: transmit %v", tc.name, mi.Transmit)
		}
		notes := strings.Join(mi.Notes, "|")
		if got := strings.Contains(notes, "Transmit is on"); got != tc.want {
			t.Errorf("%s: notes %q", tc.name, notes)
		}
	}
}

// Every hat mode takes effect without the experimental setting.
func TestMMDVMHatResolved(t *testing.T) {
	for hat, b := range map[string]byte{HatDMR: 2, HatYSF: 3, HatP25: 4, HatNXDN: 5} {
		if got := (&MMDVMConfig{HatMode: hat}).Resolved(); got.HatMode != hat || byte(got.HatByte()) != b {
			t.Errorf("%s without the experimental setting: %+v", hat, got)
		}
	}
	if got := (&MMDVMConfig{HatMode: "p25"}).Resolved(); got.HatMode != HatP25 || got.HatByte() != 4 {
		t.Errorf("p25 without the experimental setting: %+v", got)
	}
	got := (&MMDVMConfig{HatMode: "p25", ExperimentalModes: true, P25NAC: ip(0x123), NXDNRAN: ip(7)}).Resolved()
	if got.HatMode != HatP25 || got.P25NAC != 0x123 || got.NXDNRAN != 7 || got.HatByte() != 4 {
		t.Errorf("p25 experimental: %+v", got)
	}
	if (&MMDVMConfig{}).Resolved().ExperimentalModes {
		t.Error("experimental modes are on by default")
	}
	// An omitted NAC is the default; an explicit 0 is kept.
	if n := (&MMDVMConfig{}).Resolved().P25NAC; n != DefaultP25NAC {
		t.Errorf("omitted NAC: %#x", n)
	}
	if n := (&MMDVMConfig{P25NAC: ip(0)}).Resolved().P25NAC; n != 0 {
		t.Errorf("explicit NAC 0 resolved to %#x", n)
	}
	var c MMDVMConfig
	if err := json.Unmarshal([]byte(`{"p25Nac":0}`), &c); err != nil || c.P25NAC == nil || c.Resolved().P25NAC != 0 {
		t.Errorf("NAC 0 from JSON: %v %+v", err, c.P25NAC)
	}
}

// Each hat mode has its own receive offset, 0 when it is unset. Transmit is
// not changed.
func TestMMDVMHatRXOffsets(t *testing.T) {
	const f = 441000000
	all := MMDVMConfig{RXFreqHz: f,
		DMRRXOffsetHz: ip(200), YSFRXOffsetHz: ip(300), NXDNRXOffsetHz: ip(500), P25RXOffsetHz: ip(-100)}
	for hat, own := range map[string]int{"": 200, HatDMR: 200, HatYSF: 300, HatNXDN: 500, HatP25: -100} {
		m, unset := all, MMDVMConfig{RXFreqHz: f, HatMode: hat}
		m.HatMode = hat
		if rx, tx, ok := m.Resolved().ModemFreq(); int(rx) != f+own || tx != f || !ok {
			t.Errorf("%q, own offset: ModemFreq = %d, %d, %v; want %d, %d", hat, rx, tx, ok, f+own, f)
		}
		if rx, tx, ok := unset.Resolved().ModemFreq(); rx != f || tx != f || !ok {
			t.Errorf("%q, unset: ModemFreq = %d, %d, %v; want %d, %d", hat, rx, tx, ok, f, f)
		}
	}
}

// The one receive offset older versions had for every mode goes to each mode
// that has none of its own, and is not written again.
func TestMMDVMOldRXOffset(t *testing.T) {
	for _, c := range []struct {
		in   string
		want [4]int // dmr, ysf, nxdn, p25
		set  bool   // every mode has its own afterwards
	}{
		{`{"rxOffsetHz":150}`, [4]int{150, 150, 150, 150}, true},
		{`{"rxOffsetHz":-150,"dmrRxOffsetHz":-20}`, [4]int{-20, -150, -150, -150}, true},
		{`{"rxOffsetHz":150,"dmrRxOffsetHz":0}`, [4]int{0, 150, 150, 150}, true},
		{`{"rxOffsetHz":150,"nxdnRxOffsetHz":500,"p25RxOffsetHz":0}`, [4]int{150, 150, 500, 0}, true},
		{`{"rxOffsetHz":0}`, [4]int{}, false},
		{`{"dmrRxOffsetHz":150}`, [4]int{150, 0, 0, 0}, false}, // saved by 1.8: the other modes stay at 0
		{`{}`, [4]int{}, false},
	} {
		var m MMDVMConfig
		if err := json.Unmarshal([]byte(c.in), &m); err != nil {
			t.Fatal(err)
		}
		r := m.Resolved()
		if got := [4]int{r.DMRRXOffsetHz, r.YSFRXOffsetHz, r.NXDNRXOffsetHz, r.P25RXOffsetHz}; got != c.want {
			t.Errorf("%s: offsets %v, want %v", c.in, got, c.want)
		}
		if set := m.DMRRXOffsetHz != nil && m.YSFRXOffsetHz != nil && m.NXDNRXOffsetHz != nil && m.P25RXOffsetHz != nil; set != c.set {
			t.Errorf("%s: all set %v, want %v", c.in, set, c.set)
		}
		b, err := json.Marshal(m)
		if err != nil || strings.Contains(string(b), `"rxOffsetHz"`) {
			t.Errorf("%s: written as %s, %v", c.in, b, err)
		}
		var again MMDVMConfig
		if err := json.Unmarshal(b, &again); err != nil || !reflect.DeepEqual(again, m) {
			t.Errorf("%s: read back %+v, %v", c.in, again, err)
		}
	}
	// Measuring one mode afterwards leaves the others, and transmit, alone.
	var m MMDVMConfig
	if err := json.Unmarshal([]byte(`{"rxFreqHz":438800000,"rxOffsetHz":150}`), &m); err != nil {
		t.Fatal(err)
	}
	if old, err := m.SetRXOffset(HatP25, 500); err != nil || old != 150 {
		t.Errorf("SetRXOffset: old %d, %v", old, err)
	}
	for _, hat := range HatModes {
		m.HatMode = hat
		want := uint32(438800150)
		if hat == HatP25 {
			want = 438800500
		}
		if rx, tx, ok := m.Resolved().ModemFreq(); rx != want || tx != 438800000 || !ok {
			t.Errorf("%s: ModemFreq = %d, %d, %v; want %d, 438800000", hat, rx, tx, ok, want)
		}
	}
}

// A config with the removed transmit offset loads: the hat transmits on the
// transmit frequency, and the offset is not written again.
func TestMMDVMOldTXOffset(t *testing.T) {
	var m MMDVMConfig
	if err := json.Unmarshal([]byte(`{"rxFreqHz":438800000,"txFreqHz":431200000,"txOffsetHz":-300}`), &m); err != nil {
		t.Fatal(err)
	}
	if rx, tx, ok := m.Resolved().ModemFreq(); rx != 438800000 || tx != 431200000 || !ok {
		t.Errorf("ModemFreq = %d, %d, %v", rx, tx, ok)
	}
	if b, err := json.Marshal(m); err != nil || strings.Contains(string(b), "txOffsetHz") {
		t.Errorf("written as %s, %v", b, err)
	}
}

// A measured offset is saved for the mode it was measured in.
func TestSetRXOffset(t *testing.T) {
	for _, hat := range HatModes {
		m := MMDVMConfig{HatMode: HatDMR}
		for i, want := range []int{0, 300} {
			if old, err := m.SetRXOffset(hat, 300+i); err != nil || old != want {
				t.Errorf("%s: old %d, %v; want %d", hat, old, err, want)
			}
		}
		for _, other := range HatModes {
			m.HatMode = other
			want := 0
			if other == hat {
				want = 301
			}
			if got := m.Resolved().RXOffset(); got != want {
				t.Errorf("%s saved: %s has %d, want %d", hat, other, got, want)
			}
		}
	}
	var m MMDVMConfig
	if _, err := m.SetRXOffset("pocsag", 300); err == nil {
		t.Error("an offset for an unknown mode was taken")
	}
}

// statusRF is an RF endpoint stub with fixed slot states.
type statusRF struct {
	fakeRF
	st []rf.SlotStatus
}

func (r *statusRF) Status() []rf.SlotStatus { return r.st }

func TestStatusHat(t *testing.T) {
	// No hat: no kind, the sound-chip PTT and COS are untouched.
	g := mmdvmEngine(t, nil, nil)
	g.o.Modem = nil
	if r := g.Status().Radio; r.Kind != "" || r.Modem != "" {
		t.Errorf("no modem: %+v", r)
	}
	m := &testModem{}
	e := mmdvmEngine(t, m, nil)
	rs := &statusRF{}
	e.o.RF = rs
	cases := []struct {
		name     string
		st       radio.ModemStatus
		slot     rf.State
		modem    string
		ptt, cos bool
	}{
		{"starting", radio.ModemStatus{}, rf.StateIdle, "starting", false, false},
		{"not found", radio.ModemStatus{Reopens: 1, NotFound: true, Error: "open: no such file"}, rf.StateIdle, "not found", false, false},
		{"not responding", radio.ModemStatus{Reopens: 2}, rf.StateIdle, "not responding", false, false},
		{"open failed", radio.ModemStatus{Error: "mmdvm: no answer"}, rf.StateIdle, "not responding", false, false},
		{"ready", radio.ModemStatus{Open: true}, rf.StateIdle, "ready", false, false},
		{"net call", radio.ModemStatus{Open: true}, rf.StateNet, "ready", true, false},
		{"hang", radio.ModemStatus{Open: true}, rf.StateHang, "ready", false, false},
		{"rf call", radio.ModemStatus{Open: true}, rf.StateRF, "ready", false, true},
		{"modem TX", radio.ModemStatus{Open: true, TX: true}, rf.StateIdle, "ready", true, false},
		{"modem RX call", radio.ModemStatus{Open: true, RXCall: &radio.RXCall{}}, rf.StateIdle, "ready", false, true},
	}
	for _, c := range cases {
		m.mu.Lock()
		m.st = c.st
		m.mu.Unlock()
		rs.st = []rf.SlotStatus{{Slot: 2, State: c.slot}}
		r := e.Status().Radio
		if r.Kind != "mmdvm" || r.Modem != c.modem || r.PTT != c.ptt || r.COS != c.cos || r.Present {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	// The sound-chip PTT does not leak into the hat's badge.
	e.mu.Lock()
	e.sx.ptt, e.sx.cos = true, true
	e.mu.Unlock()
	m.mu.Lock()
	m.st = radio.ModemStatus{Open: true}
	m.mu.Unlock()
	rs.st = nil
	if r := e.Status().Radio; r.PTT || r.COS {
		t.Errorf("sound-chip PTT or COS leaked: %+v", r)
	}
}
