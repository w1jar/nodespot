package helper

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunPreparePi(t *testing.T) {
	g := newRFRig(t, "Raspberry Pi 4 Model B Rev 1.4", "console=serial0,115200 console=tty1 rootwait\n", "[all]\n")
	o, _ := rfOps(t, g, map[string]resp{"modprobe i2c-dev": {}})
	o.I2C = I2CPaths{ModulesDir: t.TempDir(), SysModule: filepath.Join(g.dir, "no-module")}
	run := func(check bool) (int, string) {
		var b bytes.Buffer
		return o.RunPreparePi(context.Background(), check, &b), b.String()
	}
	before := g.read(t, "cmdline.txt") + g.read(t, "config.txt")
	if code, out := run(true); code != PreparePiNeeded || before != g.read(t, "cmdline.txt")+g.read(t, "config.txt") {
		t.Fatalf("check: %d %q", code, out)
	}
	if code, out := run(false); code != PreparePiRestart || !strings.Contains(out, "serial console") {
		t.Fatalf("prepare: %d %q", code, out)
	}
	if code, _ := run(true); code != PreparePiRestart {
		t.Fatalf("prepared, not restarted: %d", code)
	}
	// after the restart
	if err := os.WriteFile(g.proc, []byte(g.read(t, "cmdline.txt")), 0o644); err != nil {
		t.Fatal(err)
	}
	o.I2C.SysModule = g.dir // the module is loaded
	for _, n := range []string{"ttyAMA0", "i2c-1"} {
		if err := os.WriteFile(filepath.Join(g.dev, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("ttyAMA0", filepath.Join(g.dev, "serial0")); err != nil {
		t.Fatal(err)
	}
	if code, out := run(true); code != 0 {
		t.Fatalf("ready: %d %q", code, out)
	}
	if code, out := run(false); code != 0 || out != "" {
		t.Fatalf("again: %d %q", code, out)
	}

	pc := newRFRig(t, "Some PC", "x\n", "")
	o.RF = pc.paths()
	if code, _ := run(true); code != 0 {
		t.Fatalf("not a Pi: %d", code)
	}
}
