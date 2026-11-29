package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// A config written with the old "shari" preset loads unchanged, runs as the
// SHARI USB and is not rewritten by loading.
func TestLegacySHARIPreset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.json")
	old := `{"version":1,"station":{"callsign":"N0CALL","radio":{"preset":"shari","frequencyMHz":446.1,"pttActiveLow":true},` +
		`"audioTuned":{"at":"2026-01-02T03:04:05Z","interface":"shari:0d8c:0012"},"id":{},"advanced":{}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Station.Radio.Preset != "shari" {
		t.Errorf("preset rewritten to %q", c.Station.Radio.Preset)
	}
	iface, err := c.Station.Radio.InterfaceFor(radio.PresetNone)
	if err != nil || iface.Preset != radio.PresetSHARIUSB || !iface.SA818 || !iface.PTTActiveLow || iface.SA818Port != "usb" {
		t.Fatalf("legacy shari: %+v, %v", iface, err)
	}
	// The tuning record made under the old name counts for the SHARI USB.
	hw := HardwareID(radio.Info{Interface: iface, USBID: "0d8c:0012"})
	if hw != "shari-usb:0d8c:0012" || !c.Station.Tuned(hw) {
		t.Errorf("tuned %q: %v", hw, c.Station.Tuned(hw))
	}
	if c.Station.Tuned("shari-pihat:0d8c:0012") || c.Station.Tuned("shari-usb:0d8c:013a") {
		t.Error("tuned for other hardware")
	}
	// A node opened as the SHARI USB from that config needs no restart.
	info := radio.Info{Present: true, Detected: true, SHARI: true, Guess: radio.PresetSHARIUSB, Interface: iface}
	e := newRadioEngine(t, c, info, nil)
	if e.wiringChanged(c.Station.Radio) {
		t.Error("the legacy name counts as a wiring change")
	}
	b, _ := os.ReadFile(path)
	if string(b) != old {
		t.Error("loading rewrote the file")
	}
}

// With the automatic preset and a PiHat detected, the node programs over the
// UART and does not ask for a restart.
func TestPiHatProgramsOverUART(t *testing.T) {
	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{FrequencyMHz: 446.1}
	iface, _ := radio.ResolveAuto(radio.PresetAuto, radio.Overrides{}, radio.PresetSHARIPiHat)
	info := radio.Info{Present: true, Detected: true, SHARI: true, Guess: radio.PresetSHARIPiHat, Interface: iface, Chip: "CM108AH", USBID: "0d8c:013c"}
	var ports []string
	e := newRadioEngine(t, cfg, info, func(rc radio.Config, _ sa818.Settings) error { ports = append(ports, rc.SA818Port); return nil })
	if e.wiringChanged(cfg.Station.Radio) {
		t.Error("auto resolved to the guess counts as a change")
	}
	if err := e.ProgramRadio(); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 1 || ports[0] != "uart" {
		t.Errorf("programmed on %q", ports)
	}
	d := e.RadioInfo()
	if d.Guess != radio.PresetSHARIPiHat || d.Resolved == nil || d.Resolved.Preset != radio.PresetSHARIPiHat || d.RestartRequired {
		t.Errorf("detail %+v", d)
	}
	// Picking a port is a wiring change and takes effect on programming.
	st := e.Config().Station
	st.Radio.SA818Port = " /dev/ttyAMA0 "
	if err := e.SaveStation(st); err != nil {
		t.Fatal(err)
	}
	if got := e.Config().Station.Radio.SA818Port; got != "/dev/ttyAMA0" {
		t.Errorf("saved port %q", got)
	}
	if !e.RadioInfo().RestartRequired {
		t.Error("a new port does not ask for a restart")
	}
	_ = e.ProgramRadio()
	if ports[len(ports)-1] != "/dev/ttyAMA0" {
		t.Errorf("programmed on %q", ports)
	}
}

func TestSaveStationChecksPort(t *testing.T) {
	e := newRadioEngine(t, quietConfig(), openInfo(radio.PresetSHARIUSB, false), func(radio.Config, sa818.Settings) error { return nil })
	st := e.Config().Station
	for _, ok := range []string{"", "AUTO", "usb", "uart", "/dev/ttyUSB1"} {
		st.Radio.SA818Port = ok
		if err := e.SaveStation(st); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	if got := e.Config().Station.Radio.SA818Port; got != "/dev/ttyUSB1" {
		t.Errorf("port %q", got)
	}
	for _, bad := range []string{"serial0", "/etc/passwd", "/dev/../tmp/x"} {
		st.Radio.SA818Port = bad
		if err := e.SaveStation(st); err == nil || !strings.Contains(err.Error(), "SA818 serial port") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
