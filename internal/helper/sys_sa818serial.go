package helper

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// The SA818 serial port of the SHARI PiHat and Pi Zero board: the Pi's own
// UART on the GPIO header (/dev/serial0; on a Pi 5, /dev/ttyAMA0, because
// there serial0 is the debug UART). sa818-serial-prepare turns the UART
// on and takes the login console off it; sa818-serial-check reports how the
// port looks. The files and the device are fixed; the check's only argument
// is whether to send the SA818 one AT+DMOCONNECT.
const (
	OpSA818SerialPrepare = "sa818-serial-prepare"
	OpSA818SerialCheck   = "sa818-serial-check"
)

// SA818SerialPaths are the files the two ops read and edit; the zero value
// means the defaults. Injectable for tests.
type SA818SerialPaths struct {
	// BootDir holds cmdline.txt and config.txt (default /boot/firmware, else
	// /boot on older Raspberry Pi OS releases).
	BootDir     string
	ProcCmdline string // default /proc/cmdline: the running kernel's command line
	DevDir      string // default /dev
	Model       string // default /proc/device-tree/model
	// Probe sends AT+DMOCONNECT to a device (default sa818.Probe).
	Probe func(path string) error
}

func (p SA818SerialPaths) boot() string {
	if p.BootDir != "" {
		return p.BootDir
	}
	if _, err := os.Stat("/boot/firmware/config.txt"); err != nil {
		if _, err := os.Stat("/boot/config.txt"); err == nil {
			return "/boot"
		}
	}
	return "/boot/firmware"
}
func (p SA818SerialPaths) cmdline() string { return orDefault(p.ProcCmdline, "/proc/cmdline") }
func (p SA818SerialPaths) dev() string     { return orDefault(p.DevDir, "/dev") }
func (p SA818SerialPaths) model() string   { return orDefault(p.Model, "/proc/device-tree/model") }

// sa818MaxBootFile bounds cmdline.txt and config.txt.
const sa818MaxBootFile = 64 << 10

func init() {
	registerSysOp(OpSA818SerialPrepare, func(o *Ops, ctx context.Context, _ *SysRequest) (any, error) {
		return o.SA818SerialPrepare(ctx)
	})
	registerSysOp(OpSA818SerialCheck, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		return o.SA818SerialCheck(ctx, r.SA818Probe)
	})
}

// SA818SerialPrepareResult is the result of sa818-serial-prepare.
type SA818SerialPrepareResult struct {
	Model string `json:"model"`
	// Method is "raspi-config" or "files" (edited by the helper).
	Method string `json:"method"`
	// Changes says what changed, in plain words; empty when the port was
	// already prepared.
	Changes []string `json:"changes"`
	// Notes are things worth knowing, such as raspi-config failing and the
	// files being edited instead.
	Notes []string `json:"notes,omitempty"`
	// RebootNeeded is true until the Pi runs with the new boot settings;
	// Reasons say why.
	RebootNeeded bool     `json:"rebootNeeded"`
	Reasons      []string `json:"reasons,omitempty"`
}

// SA818SerialCheck is the result of sa818-serial-check.
type SA818SerialCheck struct {
	Model string `json:"model"`
	Pi    bool   `json:"pi"`
	// Device is the port the SA818 is opened on and Target the UART it is
	// ("ttyAMA0" or "ttyS0").
	Device string `json:"device"`
	Target string `json:"target,omitempty"`
	// Exists is true when the device node is there (the UART is enabled in
	// the running system).
	Exists bool `json:"exists"`
	// Group and Mode are the device node's; NodeAccess is true when the node
	// service can read and write it.
	Group      string `json:"group,omitempty"`
	Mode       string `json:"mode,omitempty"`
	NodeAccess bool   `json:"nodeAccess"`
	// UARTEnabled is enable_uart=1 in config.txt (on a Pi 5, dtparam=uart0
	// on). Pi5 says which.
	UARTEnabled bool `json:"uartEnabled"`
	Pi5         bool `json:"pi5,omitempty"`
	// ConsoleConfigured is a serial console still in cmdline.txt, and
	// ConsoleRunning one in the running kernel's command line (the console
	// argument is Console).
	ConsoleConfigured bool   `json:"consoleConfigured"`
	ConsoleRunning    bool   `json:"consoleRunning"`
	Console           string `json:"console,omitempty"`
	// Probed is true when AT+DMOCONNECT was sent (only when asked for, the
	// device exists and no console runs on it); Answered when the SA818
	// replied, else ProbeError says what happened.
	Probed     bool   `json:"probed"`
	Answered   bool   `json:"answered"`
	ProbeError string `json:"probeError,omitempty"`
	// Ready is true when the port can be used now; Prepared when the boot
	// files are right (a reboot may still be needed: RebootNeeded).
	Ready        bool     `json:"ready"`
	Prepared     bool     `json:"prepared"`
	RebootNeeded bool     `json:"rebootNeeded"`
	Problems     []string `json:"problems,omitempty"`
}

var errSA818NotPi = errors.New("The PiHat needs a Raspberry Pi. This computer is not one.")

func (o *Ops) sa818PiModel() (string, bool) {
	b, _, err := readRegular(o.SA818Serial.model(), 4096)
	if err != nil {
		return "", false
	}
	m := strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	return m, strings.HasPrefix(m, "Raspberry Pi")
}

func (o *Ops) sa818BootFiles() (cmdline, config string) {
	b := o.SA818Serial.boot()
	return filepath.Join(b, "cmdline.txt"), filepath.Join(b, "config.txt")
}

// SA818SerialPrepare enables the UART and removes the serial console:
// "raspi-config nonint do_serial_hw 0" and "do_serial_cons 1" when
// raspi-config is installed, otherwise (or when it fails) enable_uart=1 in
// config.txt (dtparam=uart0=on on a Pi 5, as raspi-config does there) and no
// console on the UART in cmdline.txt, keeping a copy of each original file.
// Running it again changes nothing.
func (o *Ops) SA818SerialPrepare(ctx context.Context) (SA818SerialPrepareResult, error) {
	res := SA818SerialPrepareResult{Changes: []string{}}
	model, pi := o.sa818PiModel()
	res.Model = model
	if !pi {
		return res, errSA818NotPi
	}
	pi5 := sa818.IsPi5Model(model)
	cmdPath, cfgPath := o.sa818BootFiles()
	beforeCmd, _, _ := readRegular(cmdPath, sa818MaxBootFile)
	beforeCfg, _, _ := readRegular(cfgPath, sa818MaxBootFile)

	lp := o.LookPath
	if lp == nil {
		lp = exec.LookPath
	}
	if _, err := lp("raspi-config"); err == nil {
		res.Method = "raspi-config"
		if err := o.sa818RaspiConfig(ctx); err != nil {
			res.Notes = append(res.Notes, "The Pi's setup tool did not finish ("+err.Error()+"), so nodespot changed the settings itself.")
			res.Method = "files"
		}
	} else {
		res.Method = "files"
	}
	// raspi-config may leave either file as it was (or a version may not
	// handle one), so check both and finish the job by hand where needed.
	if err := o.sa818EditBootFiles(pi5); err != nil {
		return res, err
	}
	afterCmd, _, _ := readRegular(cmdPath, sa818MaxBootFile)
	afterCfg, _, _ := readRegular(cfgPath, sa818MaxBootFile)
	if !bytes.Equal(beforeCmd, afterCmd) {
		res.Changes = append(res.Changes, "Switched off the login screen on the serial port.")
	}
	if !bytes.Equal(beforeCfg, afterCfg) {
		res.Changes = append(res.Changes, "Turned on the Pi's serial port.")
	}
	res.Reasons = o.sa818RebootReasons(len(res.Changes) > 0, pi5)
	res.RebootNeeded = len(res.Reasons) > 0
	return res, nil
}

func (o *Ops) sa818RaspiConfig(ctx context.Context) error {
	for _, args := range [][]string{{"do_serial_hw", "0"}, {"do_serial_cons", "1"}} {
		argv := append([]string{"raspi-config", "nonint"}, args...)
		out, code, err := o.Run.Run(ctx, argv...)
		if err != nil {
			return fmt.Errorf("raspi-config %s: %w", args[0], err)
		}
		if code != 0 {
			return fmt.Errorf("raspi-config %s failed: %s", args[0], LastLines(out, 2))
		}
	}
	return nil
}

// sa818EditBootFiles makes sure cmdline.txt has no console on the UART and
// config.txt turns the UART on for every Pi (enable_uart=1; on a Pi 5
// dtparam=uart0=on).
func (o *Ops) sa818EditBootFiles(pi5 bool) error {
	cmdPath, cfgPath := o.sa818BootFiles()
	cmd, mode, err := sa818ReadBootFile(cmdPath)
	if err != nil {
		return err
	}
	if out, removed := sa818RemoveConsole(cmd); len(removed) > 0 {
		if err := sa818WriteBootFile(cmdPath, out, mode); err != nil {
			return fmt.Errorf("write cmdline.txt: %w", err)
		}
	}
	cfg, mode, err := sa818ReadBootFile(cfgPath)
	if errors.Is(err, fs.ErrNotExist) {
		cfg, mode, err = nil, 0o644, nil
	}
	if err != nil {
		return err
	}
	if out, changed := sa818EnableUART(cfg, pi5); changed {
		if err := sa818WriteBootFile(cfgPath, out, mode); err != nil {
			return fmt.Errorf("write config.txt: %w", err)
		}
	}
	return nil
}

// sa818RebootReasons says why the running system does not match the boot
// files yet. edited is true when a boot file just changed.
func (o *Ops) sa818RebootReasons(edited, pi5 bool) []string {
	var why []string
	if edited {
		why = append(why, "The Pi needs a restart to use the new settings.")
	}
	if b, _, err := readRegular(o.SA818Serial.cmdline(), sa818MaxBootFile); err == nil {
		if _, on := sa818.ConsoleOnUART(string(b), ""); on {
			why = append(why, "The Pi still shows a login screen on the serial port until it restarts.")
		}
	}
	if _, err := o.sa818Env(pi5).FindUART(); err != nil {
		why = append(why, "The serial port is not available until the Pi restarts.")
	}
	return why
}

func (o *Ops) sa818Env(pi5 bool) sa818.PortEnv {
	return sa818.PortEnv{DevRoot: o.SA818Serial.dev(), Pi5: pi5, Exists: func(p string) bool { _, err := os.Stat(p); return err == nil }}
}

// SA818SerialCheck reports the SA818's serial port. With probe, and only when
// the device exists and the running kernel has no console on it, it sends
// AT+DMOCONNECT and nothing else.
func (o *Ops) SA818SerialCheck(_ context.Context, probe bool) (SA818SerialCheck, error) {
	var c SA818SerialCheck
	c.Model, c.Pi = o.sa818PiModel()
	c.Pi5 = c.Pi && sa818.IsPi5Model(c.Model)
	dev := o.SA818Serial.dev()
	c.Device = filepath.Join(dev, sa818.UARTNamesFor(c.Pi5)[0])
	if p, err := o.sa818Env(c.Pi5).FindUART(); err == nil {
		c.Device = p
	}
	if t, err := os.Readlink(c.Device); err == nil {
		c.Target = filepath.Base(t)
	} else if n := filepath.Base(c.Device); n != "serial0" {
		c.Target = n
	}
	if fi, err := os.Stat(c.Device); err == nil {
		c.Exists = true
		c.Mode = fi.Mode().String()
		if _, gid, ok := ownerIDs(fi); ok {
			c.Group = sa818GroupName(gid)
			perm := fi.Mode().Perm()
			c.NodeAccess = perm&0o006 == 0o006 || (perm&0o060 == 0o060 && o.sa818NodeInGroup(gid, c.Group))
		}
	}
	cmdPath, cfgPath := o.sa818BootFiles()
	if b, _, err := sa818ReadBootFile(cfgPath); err == nil {
		c.UARTEnabled = sa818UARTEnabled(b, c.Pi5)
	}
	if b, _, err := sa818ReadBootFile(cmdPath); err == nil {
		_, c.ConsoleConfigured = sa818.ConsoleOnUART(string(b), "")
	}
	if b, _, err := readRegular(o.SA818Serial.cmdline(), sa818MaxBootFile); err == nil {
		target := c.Target
		if c.Pi5 {
			target = "" // the debug UART's console can reach the header pins too
		}
		c.Console, c.ConsoleRunning = sa818.ConsoleOnUART(string(b), target)
	}
	c.Prepared = c.Pi && c.UARTEnabled && !c.ConsoleConfigured
	c.Ready = c.Exists && !c.ConsoleRunning
	c.RebootNeeded = c.Prepared && !c.Ready
	// Plain sentences, each with the action to take; the fields above stay machine-readable.
	switch {
	case !c.Pi:
		c.Problems = append(c.Problems, "The PiHat needs a Raspberry Pi. This computer is not one.")
	case c.RebootNeeded:
		c.Problems = append(c.Problems, "The Pi needs a restart to finish switching the serial port.")
	case c.ConsoleRunning:
		c.Problems = append(c.Problems, "Something else is using the serial port (a login screen). Press Prepare serial port to switch it over.")
	case !c.Exists:
		c.Problems = append(c.Problems, "The Pi's serial port is turned off. Press Prepare serial port to turn it on.")
	}
	if c.Pi && c.Exists && !c.NodeAccess {
		c.Problems = append(c.Problems, "nodespot is not allowed to use the serial port yet. Restarting the Pi usually fixes this.")
	}
	if probe && c.Ready {
		p := o.SA818Serial.Probe
		if p == nil {
			p = sa818DefaultProbe
		}
		c.Probed = true
		if err := p(c.Device); err != nil {
			c.ProbeError = err.Error()
			c.Problems = append(c.Problems, "The radio module did not answer. Check that the PiHat is seated firmly on the Pi's pins, then press Check again.")
		} else {
			c.Answered = true
		}
	}
	return c, nil
}

func sa818GroupName(gid int) string {
	if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil {
		return g.Name
	}
	return strconv.Itoa(gid)
}

// sa818NodeInGroup reports whether the node user is in the device's group
// (its own group, or dialout on Raspberry Pi OS).
func (o *Ops) sa818NodeInGroup(gid int, name string) bool {
	if name == o.nodeUser() {
		return true
	}
	u, err := user.Lookup(o.nodeUser())
	if err != nil {
		return false
	}
	ids, err := u.GroupIds()
	return err == nil && (u.Gid == strconv.Itoa(gid) || slices.Contains(ids, strconv.Itoa(gid)))
}

// sa818RemoveConsole drops console= arguments on the Pi's UART (serial0,
// ttyAMA0, ttyS0, and the Pi 5's debug UART ttyAMA10) from a kernel command line, keeping everything else in
// order. out is b unchanged when nothing was removed.
func sa818RemoveConsole(b []byte) (out []byte, removed []string) {
	line, rest, _ := bytes.Cut(b, []byte("\n"))
	var kept []string
	for _, f := range strings.Fields(string(line)) {
		if _, on := sa818.ConsoleOnUART(f, ""); on {
			removed = append(removed, f)
			continue
		}
		kept = append(kept, f)
	}
	if len(removed) == 0 {
		return b, nil
	}
	out = []byte(strings.Join(kept, " ") + "\n")
	if len(bytes.TrimSpace(rest)) > 0 { // cmdline.txt is one line; keep anything after it
		out = append(out, rest...)
	}
	return out, removed
}

// sa818ConfigLine is an active config.txt setting, without comment or space.
func sa818ConfigLine(l string) string {
	if i := strings.IndexByte(l, '#'); i >= 0 {
		l = l[:i]
	}
	return strings.TrimSpace(l)
}

func sa818IsSection(l string) bool { return strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") }

// sa818UARTSetting returns the config.txt setting that turns the UART on, the
// values that mean on and off, and the line nodespot adds. A Pi 5 has no
// enable_uart effect on the header's UART0 (/dev/ttyAMA0): it needs
// dtparam=uart0, which raspi-config sets (do_serial_hw 0) as dtparam=uart0=on.
func sa818UARTSetting(pi5 bool) (key string, on, off []string, add string) {
	if pi5 {
		return "dtparam=uart0", []string{"", "on", "1", "true", "yes"}, []string{"off", "0", "false", "no"}, "dtparam=uart0=on"
	}
	return "enable_uart", []string{"1"}, []string{"0"}, "enable_uart=1"
}

// sa818UARTValue splits an active config.txt line into the setting's value
// when the line is the UART setting: ok is false for any other line. The
// dtparam form with no value (dtparam=uart0) is the empty value.
func sa818UARTValue(l, key string) (val string, ok bool) {
	if k, v, found := strings.Cut(l, "="); found && strings.TrimSpace(k) == key {
		return strings.TrimSpace(v), true
	}
	if key == "dtparam=uart0" {
		if l == key {
			return "", true
		}
		if v, found := strings.CutPrefix(l, key+"="); found {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

// sa818UARTEnabled reports whether the UART is turned on in config.txt where
// it applies to every Pi: before any section or under [all]. The last setting
// wins.
func sa818UARTEnabled(b []byte, pi5 bool) bool {
	key, onV, offV, _ := sa818UARTSetting(pi5)
	all, on := true, false
	for _, raw := range strings.Split(string(b), "\n") {
		l := sa818ConfigLine(raw)
		if sa818IsSection(l) {
			all = l == "[all]"
			continue
		}
		if !all {
			continue
		}
		if v, ok := sa818UARTValue(l, key); ok {
			switch {
			case slices.Contains(onV, v):
				on = true
			case slices.Contains(offV, v):
				on = false
			}
		}
	}
	return on
}

// sa818EnableUART turns the UART on for every Pi: an "off" setting that
// applies to all is changed in place, else the line is added at the end, after
// an [all] line unless the file already ends in the [all] section.
func sa818EnableUART(b []byte, pi5 bool) ([]byte, bool) {
	if sa818UARTEnabled(b, pi5) {
		return b, false
	}
	key, _, offV, add := sa818UARTSetting(pi5)
	lines := strings.Split(string(b), "\n")
	all, last := true, "[all]"
	for i, raw := range lines {
		l := sa818ConfigLine(raw)
		if sa818IsSection(l) {
			all, last = l == "[all]", l
		} else if v, ok := sa818UARTValue(l, key); all && ok && slices.Contains(offV, v) {
			lines[i] = add
		}
	}
	text := strings.Join(lines, "\n")
	if out := []byte(text); sa818UARTEnabled(out, pi5) {
		return out, true
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if last != "[all]" {
		text += "\n[all]\n"
	}
	text += "# nodespot: the Pi's serial port for the SA818\n" + add + "\n"
	return []byte(text), true
}

// sa818ReadBootFile reads a boot file (a regular file, not a symlink, bounded).
func sa818ReadBootFile(path string) ([]byte, fs.FileMode, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s is not a regular file", path)
	}
	b, _, err := readRegular(path, sa818MaxBootFile)
	if err != nil {
		return nil, 0, err
	}
	return b, fi.Mode().Perm(), nil
}

// sa818WriteBootFile replaces path atomically (a temp file in the same
// directory, fsync, rename). The first edit keeps a copy of the original as
// <name>.nodespot-orig. The boot partition is FAT, so a failed chmod is not
// an error.
func sa818WriteBootFile(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	orig := path + ".nodespot-orig"
	if _, err := os.Lstat(orig); errors.Is(err, fs.ErrNotExist) {
		if old, _, err := readRegular(path, sa818MaxBootFile); err == nil {
			if err := sa818WriteTemp(dir, orig, old, mode); err != nil {
				return err
			}
		}
	}
	return sa818WriteTemp(dir, path, data, mode)
}

func sa818WriteTemp(dir, path string, data []byte, mode fs.FileMode) error {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".nodespot-tmp-"+hex.EncodeToString(rnd[:]))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if mode != 0 {
		_ = f.Chmod(mode)
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// SA818SerialPrepare calls sa818-serial-prepare.
func (c *Client) SA818SerialPrepare(ctx context.Context) (SA818SerialPrepareResult, error) {
	var v SA818SerialPrepareResult
	return v, c.sys(ctx, OpSA818SerialPrepare, nil, &v, 1<<20)
}

// SA818SerialCheck calls sa818-serial-check.
func (c *Client) SA818SerialCheck(ctx context.Context, probe bool) (SA818SerialCheck, error) {
	var v SA818SerialCheck
	return v, c.sys(ctx, OpSA818SerialCheck, &SysRequest{SA818Probe: probe}, &v, 1<<20)
}

const demoPiModel = "Raspberry Pi Zero 2 W Rev 1.0"

// SA818SerialPrepare simulates sa818-serial-prepare: the demo Pi is ready.
func (d *DemoSystem) SA818SerialPrepare(context.Context) (SA818SerialPrepareResult, error) {
	return SA818SerialPrepareResult{Model: demoPiModel, Method: "raspi-config", Changes: []string{}}, nil
}

// SA818SerialCheck simulates sa818-serial-check on a prepared Pi.
func (d *DemoSystem) SA818SerialCheck(_ context.Context, probe bool) (SA818SerialCheck, error) {
	return SA818SerialCheck{Model: demoPiModel, Pi: true, Device: "/dev/serial0", Target: "ttyS0", Exists: true,
		Group: "dialout", Mode: "Dcrw-rw----", NodeAccess: true, UARTEnabled: true, Prepared: true, Ready: true,
		Probed: probe, Answered: probe}, nil
}
