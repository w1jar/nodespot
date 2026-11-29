package helper

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/w1jar/nodespot/internal/native/display"
)

// The I2C bus of the small OLED display (docs/DISPLAY.md). i2c-prepare turns
// the Pi's I2C bus on (dtparam=i2c_arm=on in config.txt) and loads the
// i2c-dev module at boot; i2c-device-check reports how the bus looks and
// whether the display answers. Both take the bus and address in
// SysRequest.I2C and check them against fixed limits.
const (
	OpI2CPrepare     = "i2c-prepare"
	OpI2CDeviceCheck = "i2c-device-check"
)

// I2CRequest is the typed argument of the i2c-* ops (SysRequest.I2C). Bus 0
// is bus 0; a missing request, or an address of 0, means the defaults (bus 1,
// address 0x3c).
type I2CRequest struct {
	Bus     int `json:"bus"`
	Address int `json:"address,omitempty"`
}

// I2CPaths are the files and probes of the i2c-* ops; the zero value means
// the defaults. Injectable for tests. The boot files and /dev come from
// Ops.RF.
type I2CPaths struct {
	ModulesDir string // default /etc/modules-load.d
	SysModule  string // default /sys/module/i2c_dev: present when the module is loaded
	// Probe reports whether something answers at addr on the device file.
	Probe func(dev string, addr uint8) (bool, error)
	// Groups lists the groups the node user is in (default: the system's).
	Groups func(username string) []string
}

const (
	i2cModulesFile = "nodespot-i2c.conf"
	i2cGroup       = "i2c"
	maxI2CBus      = 31
)

func (p I2CPaths) modulesDir() string { return orDefault(p.ModulesDir, "/etc/modules-load.d") }
func (p I2CPaths) sysModule() string  { return orDefault(p.SysModule, "/sys/module/i2c_dev") }

func init() {
	registerSysOp(OpI2CPrepare, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		return o.I2CPrepare(ctx, r.I2C)
	})
	registerSysOp(OpI2CDeviceCheck, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		return o.I2CDeviceCheck(ctx, r.I2C)
	})
}

// I2CPrepareResult is the result of i2c-prepare.
type I2CPrepareResult struct {
	Model string `json:"model"`
	// Changes says what was changed, in plain words; empty when I2C was
	// already prepared.
	Changes      []string `json:"changes"`
	RebootNeeded bool     `json:"rebootNeeded"`
	Reasons      []string `json:"reasons,omitempty"`
}

// I2CDeviceCheck is the result of i2c-device-check.
type I2CDeviceCheck struct {
	Model string `json:"model"`
	Pi    bool   `json:"pi"`
	// Device is the bus device file (/dev/i2c-1).
	Device string `json:"device"`
	Exists bool   `json:"exists"`
	Owner  string `json:"owner,omitempty"`
	Group  string `json:"group,omitempty"`
	Mode   string `json:"mode,omitempty"`
	// NodeAccess is true when the node service user can open the device.
	NodeAccess bool `json:"nodeAccess"`
	// ConfigEnabled is true when config.txt turns the I2C bus on.
	ConfigEnabled bool `json:"configEnabled"`
	// Address is the display address that was probed ("0x3c"); Found is
	// true when something answered there.
	Address string `json:"address"`
	Found   bool   `json:"found"`
	// RebootNeeded is true when config.txt is right but the bus is not
	// there yet.
	RebootNeeded bool     `json:"rebootNeeded"`
	Problems     []string `json:"problems,omitempty"`
}

// i2cArgs checks the request and fills in the defaults.
func i2cArgs(r *I2CRequest) (bus int, addr uint8, err error) {
	bus, a := 1, 0x3c
	if r != nil {
		bus = r.Bus
		if r.Address != 0 {
			a = r.Address
		}
	}
	if bus < 0 || bus > maxI2CBus {
		return 0, 0, fmt.Errorf("i2c bus must be 0 to %d", maxI2CBus)
	}
	if a != 0x3c && a != 0x3d {
		return 0, 0, errors.New("the display address must be 0x3c or 0x3d")
	}
	return bus, uint8(a), nil
}

// i2cConfigPath is config.txt: /boot/firmware/config.txt, or on an older
// image /boot/config.txt when the former does not exist (only when the boot
// directory is the default one).
func (o *Ops) i2cConfigPath() string {
	p := filepath.Join(o.RF.boot(), "config.txt")
	if o.RF.BootDir == "" {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			if _, err := os.Lstat("/boot/config.txt"); err == nil {
				return "/boot/config.txt"
			}
		}
	}
	return p
}

// dtparamEntries splits an active dtparam= line into its entries (nil for another line).
func dtparamEntries(l string) []string {
	v, ok := strings.CutPrefix(l, "dtparam=")
	if !ok {
		return nil
	}
	return strings.Split(v, ",")
}

// i2cEntry reports whether a dtparam entry names the ARM I2C bus and what
// it sets ("i2c_arm" or its alias "i2c"; a bare name means on).
func i2cEntry(e string) (named, on bool) {
	k, v, _ := strings.Cut(strings.TrimSpace(e), "=")
	if k != "i2c_arm" && k != "i2c" {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "false", "no", "n", "0":
		return true, false
	}
	return true, true
}

// i2cConfigState reports whether config.txt turns the I2C bus on where it
// applies to every Pi: before any section or under [all]. The last setting
// wins.
func i2cConfigState(b []byte) bool {
	all, on := true, false
	for _, raw := range strings.Split(string(b), "\n") {
		l := configLine(raw)
		if isSection(l) {
			all = l == "[all]"
			continue
		}
		if !all {
			continue
		}
		for _, e := range dtparamEntries(l) {
			if named, v := i2cEntry(e); named {
				on = v
			}
		}
	}
	return on
}

// ensureI2CConfig turns the I2C bus on: an off setting under [all] is
// changed in place, otherwise "dtparam=i2c_arm=on" goes at the end under
// [all]. out is b unchanged when the bus was on already.
func ensureI2CConfig(b []byte) (out []byte, changed bool) {
	if i2cConfigState(b) {
		return b, false
	}
	lines := strings.Split(string(b), "\n")
	all := true
	for i, raw := range lines {
		l := configLine(raw)
		if isSection(l) {
			all = l == "[all]"
			continue
		}
		if !all || dtparamEntries(l) == nil {
			continue
		}
		code, comment := raw, ""
		if j := strings.IndexByte(raw, '#'); j >= 0 {
			code, comment = raw[:j], raw[j:]
		}
		v, _ := strings.CutPrefix(strings.TrimSpace(code), "dtparam=")
		parts := strings.Split(v, ",")
		hit := false
		for k, e := range parts {
			if named, on := i2cEntry(e); named && !on {
				parts[k] = "i2c_arm=on"
				hit = true
			}
		}
		if hit {
			lines[i] = "dtparam=" + strings.Join(parts, ",")
			if comment != "" {
				lines[i] += " " + comment
			}
			changed = true
		}
	}
	text := strings.Join(lines, "\n")
	if i2cConfigState([]byte(text)) {
		return []byte(text), changed
	}
	last := "[all]"
	for _, raw := range lines {
		if l := configLine(raw); isSection(l) {
			last = l
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if last != "[all]" {
		text += "\n[all]\n"
	}
	text += "# nodespot: the I2C bus for the display\ndtparam=i2c_arm=on\n"
	return []byte(text), true
}

const i2cModulesText = "# nodespot: the I2C device files (/dev/i2c-N) for the display\ni2c-dev\n"

// I2CPrepare turns the I2C bus on and loads i2c-dev at boot. Running it
// again changes nothing.
func (o *Ops) I2CPrepare(ctx context.Context, r *I2CRequest) (I2CPrepareResult, error) {
	res := I2CPrepareResult{Changes: []string{}}
	bus, _, err := i2cArgs(r)
	if err != nil {
		return res, err
	}
	model, pi := o.piModel()
	res.Model = model
	if !pi {
		return res, errors.New("this is not a Raspberry Pi; i2c-prepare edits the Raspberry Pi boot files only")
	}
	cfgPath := o.i2cConfigPath()
	cfg, mode, err := readBootFile(cfgPath)
	if errors.Is(err, fs.ErrNotExist) {
		cfg, mode, err = nil, 0o644, nil
	}
	if err != nil {
		return res, err
	}
	edited := false
	if out, changed := ensureI2CConfig(cfg); changed {
		edited = true
		if err := writeBootFile(cfgPath, out, mode); err != nil {
			return res, fmt.Errorf("write config.txt: %w", err)
		}
		res.Changes = append(res.Changes, "Set dtparam=i2c_arm=on under [all] in config.txt")
	}

	dir := o.I2C.modulesDir()
	path := filepath.Join(dir, i2cModulesFile)
	if cur, _, err := readRegular(path, 4096); err != nil || string(cur) != i2cModulesText {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, err
		}
		if err := writeBootTemp(dir, path, []byte(i2cModulesText), 0o644); err != nil {
			return res, fmt.Errorf("write %s: %w", path, err)
		}
		res.Changes = append(res.Changes, "Set i2c-dev to load at boot ("+path+")")
	}
	// Load the module now too, so the device appears without a reboot when
	// the bus is already on. A failure is not an error: the reboot covers it.
	if _, err := os.Stat(o.I2C.sysModule()); err != nil {
		if _, code, err := o.Run.Run(ctx, "modprobe", "i2c-dev"); err == nil && code == 0 {
			res.Changes = append(res.Changes, "Loaded the i2c-dev module")
		}
	}

	if edited {
		res.Reasons = append(res.Reasons, "The boot settings changed")
	}
	dev := filepath.Join(o.RF.dev(), fmt.Sprintf("i2c-%d", bus))
	if _, err := os.Stat(dev); err != nil {
		res.Reasons = append(res.Reasons, dev+" does not exist yet")
	}
	res.RebootNeeded = len(res.Reasons) > 0
	return res, nil
}

func (o *Ops) nodeGroups() []string {
	if o.I2C.Groups != nil {
		return o.I2C.Groups(o.nodeUser())
	}
	u, err := user.Lookup(o.nodeUser())
	if err != nil {
		return nil
	}
	ids, _ := u.GroupIds()
	var out []string
	for _, id := range ids {
		out = append(out, groupName(atoiOr(id)))
	}
	return out
}

func atoiOr(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// i2cAccess reports whether the node user can read and write a device with
// the given permissions and group: through "other", or through the group.
func i2cAccess(perm fs.FileMode, group string, nodeGroups []string) bool {
	if perm&0o006 == 0o006 {
		return true
	}
	if perm&0o060 != 0o060 {
		return false
	}
	for _, g := range nodeGroups {
		if g == group {
			return true
		}
	}
	return false
}

// I2CDeviceCheck reports the I2C bus and whether the display answers.
func (o *Ops) I2CDeviceCheck(_ context.Context, r *I2CRequest) (I2CDeviceCheck, error) {
	var c I2CDeviceCheck
	bus, addr, err := i2cArgs(r)
	if err != nil {
		return c, err
	}
	c.Model, c.Pi = o.piModel()
	c.Address = fmt.Sprintf("0x%02x", addr)
	c.Device = fmt.Sprintf("/dev/i2c-%d", bus)
	path := filepath.Join(o.RF.dev(), fmt.Sprintf("i2c-%d", bus))
	if fi, err := os.Stat(path); err == nil {
		c.Exists = fi.Mode()&fs.ModeCharDevice != 0
		c.Mode = fi.Mode().String()
		if uid, gid, ok := ownerIDs(fi); ok {
			c.Owner, c.Group = userName(uid), groupName(gid)
			c.NodeAccess = i2cAccess(fi.Mode().Perm(), c.Group, o.nodeGroups())
		}
	}
	if b, _, err := readBootFile(o.i2cConfigPath()); err == nil {
		c.ConfigEnabled = i2cConfigState(b)
	}
	if c.Exists {
		probe := o.I2C.Probe
		if probe == nil {
			probe = display.Probe
		}
		if found, err := probe(path, addr); err == nil {
			c.Found = found
		}
	}
	switch {
	case !c.Pi:
		c.Problems = append(c.Problems, "This is not a Raspberry Pi")
	case !c.Exists && !c.ConfigEnabled:
		c.Problems = append(c.Problems, "I2C is off (Prepare I2C)")
	case !c.Exists:
		c.RebootNeeded = true
		c.Problems = append(c.Problems, "Reboot to turn on the I2C bus")
	}
	if c.Exists && !c.NodeAccess {
		c.Problems = append(c.Problems, "The node service cannot open "+c.Device+" (group "+c.Group+", "+c.Mode+"); the node user must be in the "+i2cGroup+" group")
	}
	if c.Exists && c.NodeAccess && !c.Found {
		c.Problems = append(c.Problems, "Nothing answers at "+c.Address+" on "+c.Device+" (check the wiring and the address)")
	}
	return c, nil
}

// I2CPrepare calls i2c-prepare.
func (c *Client) I2CPrepare(ctx context.Context, bus int, addr uint8) (I2CPrepareResult, error) {
	var v I2CPrepareResult
	return v, c.sys(ctx, OpI2CPrepare, &SysRequest{I2C: &I2CRequest{Bus: bus, Address: int(addr)}}, &v, 1<<20)
}

// I2CDeviceCheck calls i2c-device-check.
func (c *Client) I2CDeviceCheck(ctx context.Context, bus int, addr uint8) (I2CDeviceCheck, error) {
	var v I2CDeviceCheck
	return v, c.sys(ctx, OpI2CDeviceCheck, &SysRequest{I2C: &I2CRequest{Bus: bus, Address: int(addr)}}, &v, 1<<20)
}

// I2CPrepare simulates i2c-prepare: the demo Pi is already prepared.
func (d *DemoSystem) I2CPrepare(context.Context, int, uint8) (I2CPrepareResult, error) {
	return I2CPrepareResult{Model: "Raspberry Pi 3 Model B Plus Rev 1.3", Changes: []string{}}, nil
}

// I2CDeviceCheck simulates i2c-device-check on a Pi with a display.
func (d *DemoSystem) I2CDeviceCheck(_ context.Context, bus int, addr uint8) (I2CDeviceCheck, error) {
	return I2CDeviceCheck{Model: "Raspberry Pi 3 Model B Plus Rev 1.3", Pi: true,
		Device: fmt.Sprintf("/dev/i2c-%d", bus), Exists: true, Owner: "root", Group: i2cGroup,
		Mode: "Dcrw-rw----", NodeAccess: true, ConfigEnabled: true,
		Address: fmt.Sprintf("0x%02x", addr), Found: true}, nil
}
