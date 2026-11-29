package radio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePi makes a /proc and /dev pair for a Raspberry Pi with cmdline and, when
// uart is true, /dev/serial0 linked to ttyAMA0.
func fakePi(t *testing.T, cmdline string, uart bool) (proc, dev string) {
	t.Helper()
	proc, dev = t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(proc, "device-tree"), 0o755)
	os.WriteFile(filepath.Join(proc, "device-tree", "model"), []byte("Raspberry Pi Zero 2 W Rev 1.0\x00"), 0o644)
	os.WriteFile(filepath.Join(proc, "cmdline"), []byte(cmdline+"\n"), 0o644)
	if uart {
		os.WriteFile(filepath.Join(dev, "ttyAMA0"), nil, 0o644)
		os.Symlink("ttyAMA0", filepath.Join(dev, "serial0"))
	}
	return proc, dev
}

func TestGuessPreset(t *testing.T) {
	answered := &UARTInfo{Exists: true, Probed: true, Answered: true}
	silent := &UARTInfo{Exists: true, Probed: true}
	tests := []struct {
		chip   string
		bridge bool
		uart   *UARTInfo
		want   Preset
	}{
		{"CM108", true, nil, PresetSHARIUSB},
		{"CM119A", true, answered, PresetSHARIUSB}, // the bridge wins
		{"CM108AH", false, answered, PresetSHARIPiHat},
		{"CM108B", false, answered, PresetSHARIPiHat},
		{"CM108B", false, silent, PresetSHARIUSB}, // as before 1.0.6
		{"CM108B", false, nil, PresetSHARIUSB},
		{"CM119A", false, silent, PresetNone},
		{"CM119A", false, nil, PresetNone},
	}
	for _, tc := range tests {
		if got := guessPreset(tc.chip, tc.bridge, tc.uart); got != tc.want {
			t.Errorf("%s bridge=%v uart=%+v: %s, want %s", tc.chip, tc.bridge, tc.uart, got, tc.want)
		}
	}
}

func TestAutoPreset(t *testing.T) {
	if (Info{}).AutoPreset() != PresetNone || (Info{SHARI: true}).AutoPreset() != PresetSHARIUSB ||
		(Info{SHARI: true, Guess: PresetSHARIPiHat}).AutoPreset() != PresetSHARIPiHat {
		t.Error("AutoPreset")
	}
}

func TestInspectUART(t *testing.T) {
	probed := 0
	answer := func(string) error { probed++; return nil }
	silent := func(string) error { probed++; return errors.New("no SA818 answered") }

	// Not a Pi: nothing looked at.
	if u := (Config{ProcRoot: t.TempDir(), DevRoot: t.TempDir(), ProbeSA818: answer}).inspectUART(true); u != nil || probed != 0 {
		t.Errorf("not a Pi: %+v, probed %d", u, probed)
	}
	// A Pi with the UART off.
	proc, dev := fakePi(t, "console=tty1", false)
	u := Config{ProcRoot: proc, DevRoot: dev, ProbeSA818: answer}.inspectUART(true)
	if u == nil || u.Exists || u.Probed || probed != 0 || !strings.Contains(u.Reason, "not enabled") {
		t.Errorf("UART off: %+v", u)
	}
	// The console on the UART: never probed.
	proc, dev = fakePi(t, "console=serial0,115200 console=tty1", true)
	u = Config{ProcRoot: proc, DevRoot: dev, ProbeSA818: answer}.inspectUART(true)
	if u == nil || !u.Exists || u.Probed || probed != 0 || u.Console != "console=serial0,115200" || !strings.Contains(u.Reason, "login screen") {
		t.Errorf("console on the UART: %+v, probed %d", u, probed)
	}
	// Free and enabled, but no probe asked for.
	proc, dev = fakePi(t, "console=tty1", true)
	u = Config{ProcRoot: proc, DevRoot: dev, ProbeSA818: answer}.inspectUART(false)
	if u == nil || u.Probed || probed != 0 || u.Target != "ttyAMA0" || u.Device != filepath.Join(dev, "serial0") {
		t.Errorf("no probe: %+v", u)
	}
	// Probed.
	u = Config{ProcRoot: proc, DevRoot: dev, ProbeSA818: answer}.inspectUART(true)
	if u == nil || !u.Probed || !u.Answered || probed != 1 {
		t.Errorf("answering: %+v", u)
	}
	u = Config{ProcRoot: proc, DevRoot: dev, ProbeSA818: silent}.inspectUART(true)
	if u == nil || !u.Probed || u.Answered || probed != 2 || u.Reason == "" {
		t.Errorf("silent: %+v", u)
	}
}
