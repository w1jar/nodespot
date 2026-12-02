package helper

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestI2CConfigState(t *testing.T) {
	for _, tc := range []struct {
		name, cfg string
		on        bool
	}{
		{"empty", "", false},
		{"on", "dtparam=i2c_arm=on\n", true},
		{"bare", "dtparam=i2c_arm\n", true},
		{"alias", "dtparam=i2c=on\n", true},
		{"list", "dtparam=audio=on,i2c_arm=on,spi=on\n", true},
		{"off", "dtparam=i2c_arm=off\n", false},
		{"last wins", "dtparam=i2c_arm=on\ndtparam=i2c_arm=off\n", false},
		{"commented", "#dtparam=i2c_arm=on\n", false},
		{"other section", "[pi4]\ndtparam=i2c_arm=on\n", false},
		{"all section", "[pi4]\narm_boost=1\n[all]\ndtparam=i2c_arm=on # display\n", true},
	} {
		if got := i2cConfigState([]byte(tc.cfg)); got != tc.on {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.on)
		}
	}
}

func TestEnsureI2CConfig(t *testing.T) {
	out, ch := ensureI2CConfig([]byte(rfConfigTX))
	if !ch || !strings.HasSuffix(string(out), "[all]\ndtparam=audio=on\n# nodespot: the I2C bus for the display\ndtparam=i2c_arm=on\n") {
		t.Errorf("append: %q", out)
	}
	if again, ch := ensureI2CConfig(out); ch || string(again) != string(out) {
		t.Error("second run changed the file")
	}
	// Ends in another section: a new [all] is added.
	out, _ = ensureI2CConfig([]byte("[all]\narm_boost=1\n[pi4]\nfoo=1\n"))
	if !strings.HasSuffix(string(out), "[pi4]\nfoo=1\n\n[all]\n# nodespot: the I2C bus for the display\ndtparam=i2c_arm=on\n") {
		t.Errorf("section: %q", out)
	}
	// An off setting is changed in place, a comma list and comment kept.
	out, ch = ensureI2CConfig([]byte("[all]\ndtparam=audio=on,i2c_arm=off # x\n"))
	if !ch || string(out) != "[all]\ndtparam=audio=on,i2c_arm=on # x\n" {
		t.Errorf("in place: %q", out)
	}
	// No trailing newline.
	out, _ = ensureI2CConfig([]byte("arm_boost=1"))
	if string(out) != "arm_boost=1\n# nodespot: the I2C bus for the display\ndtparam=i2c_arm=on\n" {
		t.Errorf("no newline: %q", out)
	}
}

func i2cOps(t *testing.T, g rfRig) (*Ops, *fakeRunner) {
	o, f := rfOps(t, g, map[string]resp{"modprobe i2c-dev": {}})
	o.I2C = I2CPaths{
		ModulesDir: filepath.Join(g.dir, "modules-load.d"),
		SysModule:  filepath.Join(g.dir, "no-such-module"),
		Probe:      func(string, uint8) (bool, error) { return false, nil },
		Groups:     func(string) []string { return []string{"nodespot-node", "audio"} },
	}
	return o, f
}

func TestI2CPrepare(t *testing.T) {
	g := newRFRig(t, "Raspberry Pi 3 Model B Plus Rev 1.3", rfCmdline, rfConfigTX)
	o, f := i2cOps(t, g)
	res, err := o.I2CPrepare(context.Background(), &I2CRequest{Bus: 1, Address: 0x3c})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.read(t, "config.txt"), "dtparam=i2c_arm=on") {
		t.Error("config.txt not edited")
	}
	b, err := os.ReadFile(filepath.Join(o.I2C.ModulesDir, "nodespot-i2c.conf"))
	if err != nil || !strings.Contains(string(b), "i2c-dev") {
		t.Errorf("modules file %q, %v", b, err)
	}
	if !res.RebootNeeded || len(res.Changes) != 3 || f.called("modprobe") != 1 {
		t.Errorf("result %+v", res)
	}
	if _, err := os.Stat(filepath.Join(g.boot, "config.txt.nodespot-orig")); err != nil {
		t.Error("no backup of config.txt")
	}

	// Idempotent: nothing changes, and once the bus exists no reboot is needed.
	if err := os.WriteFile(filepath.Join(g.dev, "i2c-1"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	before := g.read(t, "config.txt")
	if err := os.Mkdir(o.I2C.SysModule, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err = o.I2CPrepare(context.Background(), &I2CRequest{Bus: 1, Address: 0x3c})
	if err != nil || len(res.Changes) != 0 || res.RebootNeeded || g.read(t, "config.txt") != before {
		t.Errorf("second run %+v, %v", res, err)
	}
}

func TestI2CPrepareRefusals(t *testing.T) {
	g := newRFRig(t, "Some Other Board", rfCmdline, rfConfigTX)
	o, _ := i2cOps(t, g)
	if _, err := o.I2CPrepare(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "not a Raspberry Pi") {
		t.Errorf("non-Pi: %v", err)
	}
	for _, r := range []*I2CRequest{{Bus: 40}, {Bus: -1}, {Bus: 1, Address: 0x20}} {
		if _, err := o.I2CPrepare(context.Background(), r); err == nil {
			t.Errorf("%+v accepted", r)
		}
		if _, err := o.I2CDeviceCheck(context.Background(), r); err == nil {
			t.Errorf("check %+v accepted", r)
		}
	}
}

func TestI2CDeviceCheck(t *testing.T) {
	g := newRFRig(t, "Raspberry Pi 3 Model B Plus Rev 1.3", rfCmdline, rfConfigTX)
	o, _ := i2cOps(t, g)
	ctx := context.Background()

	c, err := o.I2CDeviceCheck(ctx, nil)
	if err != nil || c.Exists || c.ConfigEnabled || c.RebootNeeded || c.Device != "/dev/i2c-1" || c.Address != "0x3c" ||
		len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "I2C is off") {
		t.Errorf("off: %+v, %v", c, err)
	}

	if _, err := o.I2CPrepare(ctx, nil); err != nil {
		t.Fatal(err)
	}
	c, _ = o.I2CDeviceCheck(ctx, nil)
	if !c.ConfigEnabled || !c.RebootNeeded || c.Exists {
		t.Errorf("prepared, not rebooted: %+v", c)
	}

	// After the reboot the device exists; nothing answers yet.
	dev := filepath.Join(g.dev, "i2c-1")
	if err := os.WriteFile(dev, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	c, _ = o.I2CDeviceCheck(ctx, &I2CRequest{Bus: 1, Address: 0x3d})
	// A regular file is not a character device, so this stands in for a
	// missing one; the probe must not run.
	if c.Exists || c.Found {
		t.Errorf("plain file read as a device: %+v", c)
	}
}

func TestI2CAccess(t *testing.T) {
	groups := []string{"nodespot-node", "i2c"}
	for _, tc := range []struct {
		perm  os.FileMode
		group string
		want  bool
	}{
		{0o660, "i2c", true},
		{0o660, "root", false},
		{0o640, "i2c", false},
		{0o666, "root", true},
		{0o600, "i2c", false},
	} {
		if got := i2cAccess(tc.perm, tc.group, groups); got != tc.want {
			t.Errorf("%o %s: %v", tc.perm, tc.group, got)
		}
	}
}

func TestI2CNodeGroups(t *testing.T) {
	o := &Ops{I2C: I2CPaths{Groups: func(u string) []string { return []string{u, "i2c"} }}}
	if g := o.nodeGroups(); len(g) != 2 || g[1] != "i2c" {
		t.Errorf("groups %v", g)
	}
	if atoiOr("12") != 12 || atoiOr("x") != -1 {
		t.Error("atoiOr")
	}
}

func TestI2CDemo(t *testing.T) {
	d := &DemoSystem{}
	c, err := d.I2CDeviceCheck(context.Background(), 1, 0x3c)
	if err != nil || !c.Found || c.Device != "/dev/i2c-1" || c.Address != "0x3c" {
		t.Errorf("%+v, %v", c, err)
	}
	if r, err := d.I2CPrepare(context.Background(), 1, 0x3c); err != nil || r.RebootNeeded {
		t.Errorf("%+v, %v", r, err)
	}
}
