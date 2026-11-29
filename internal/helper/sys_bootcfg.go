package helper

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// The Raspberry Pi boot files (cmdline.txt and config.txt) and the Pi's
// UART, shared by every op that edits them: rf-prepare and rf-device-check
// (the MMDVM hat), i2c-prepare and i2c-device-check (the display) and
// sa818-serial-prepare and sa818-serial-check (the SHARI PiHat). One place
// finds the boot directory, reads and writes the files and keeps the
// <name>.nodespot-orig copy of each file's first original.

// BootPaths are the files and device directory the Raspberry Pi ops read
// and edit; the zero value means the defaults. Injectable for tests.
type BootPaths struct {
	// BootDir holds cmdline.txt and config.txt (default /boot/firmware, else
	// /boot on older Raspberry Pi OS releases).
	BootDir     string
	ProcCmdline string // default /proc/cmdline: the running kernel's command line
	DevDir      string // default /dev
	Model       string // default /proc/device-tree/model
	// Probe sends AT+DMOCONNECT to a device (default sa818.Probe); only the
	// sa818-serial-check op uses it.
	Probe func(path string) error
}

// RFPaths are the BootPaths of the rf-* ops (Ops.RF; the i2c-* ops use them
// too).
type RFPaths = BootPaths

// SA818SerialPaths are the BootPaths of the sa818-serial-* ops
// (Ops.SA818Serial).
type SA818SerialPaths = BootPaths

func (p BootPaths) boot() string {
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
func (p BootPaths) cmdline() string { return orDefault(p.ProcCmdline, "/proc/cmdline") }
func (p BootPaths) dev() string     { return orDefault(p.DevDir, "/dev") }
func (p BootPaths) model() string   { return orDefault(p.Model, "/proc/device-tree/model") }

// files returns the paths of cmdline.txt and config.txt.
func (p BootPaths) files() (cmdline, config string) {
	b := p.boot()
	return filepath.Join(b, "cmdline.txt"), filepath.Join(b, "config.txt")
}

// piModel returns the board model and whether it is a Raspberry Pi.
func (p BootPaths) piModel() (string, bool) {
	b, _, err := readRegular(p.model(), 4096)
	if err != nil {
		return "", false
	}
	m := strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	return m, strings.HasPrefix(m, "Raspberry Pi")
}

// maxBootFile bounds cmdline.txt and config.txt.
const maxBootFile = 64 << 10

// readBootFile reads a boot file (a regular file, not a symlink, bounded).
func readBootFile(path string) ([]byte, fs.FileMode, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s is not a regular file", path)
	}
	b, _, err := readRegular(path, maxBootFile)
	if err != nil {
		return nil, 0, err
	}
	return b, fi.Mode().Perm(), nil
}

// readConfigFile is readBootFile for config.txt, which may not exist yet: a
// missing file reads as empty with mode 0644.
func readConfigFile(path string) ([]byte, fs.FileMode, error) {
	b, mode, err := readBootFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0o644, nil
	}
	return b, mode, err
}

// writeBootFile replaces path: a temp file in the same directory, fsync,
// rename. The boot partition is FAT, which has no owners or modes, so a
// failed chmod is not an error. The first edit keeps a copy of the
// original as <name>.nodespot-orig.
func writeBootFile(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	orig := path + ".nodespot-orig"
	if _, err := os.Lstat(orig); errors.Is(err, fs.ErrNotExist) {
		if old, _, err := readRegular(path, maxBootFile); err == nil {
			if err := writeBootTemp(dir, orig, old, mode); err != nil {
				return err
			}
		}
	}
	return writeBootTemp(dir, path, data, mode)
}

func writeBootTemp(dir, path string, data []byte, mode fs.FileMode) error {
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

// removeConsoleArgs drops the arguments of a kernel command line for which
// match is true, keeping everything else in order. removed lists what was
// dropped; out is b unchanged when nothing was.
func removeConsoleArgs(b []byte, match func(arg string) bool) (out []byte, removed []string) {
	line, rest, _ := bytes.Cut(b, []byte("\n"))
	var kept []string
	for _, f := range strings.Fields(string(line)) {
		if match(f) {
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

// configLine is an active config.txt setting: "key=value", with comments
// and surrounding space removed.
func configLine(l string) string {
	if i := strings.IndexByte(l, '#'); i >= 0 {
		l = l[:i]
	}
	return strings.TrimSpace(l)
}

func isSection(l string) bool {
	return strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]")
}

// appendUnderAll adds comment and lines at the end of config.txt text, after
// an [all] line unless the file already ends in the [all] section. last is
// the file's last section header ("[all]" when it has none).
func appendUnderAll(text, last, comment string, lines []string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if last != "[all]" {
		text += "\n[all]\n"
	}
	return text + "# nodespot: " + comment + "\n" + strings.Join(lines, "\n") + "\n"
}

// lastSection returns the last section header in lines ("[all]" if none).
func lastSection(lines []string) string {
	last := "[all]"
	for _, raw := range lines {
		if l := configLine(raw); isSection(l) {
			last = l
		}
	}
	return last
}

// uartSetting returns the config.txt setting that turns the Pi's header UART
// on, the values that mean on and off, and the line nodespot adds. A Pi 5
// has no enable_uart effect on the header's UART0 (/dev/ttyAMA0): it needs
// dtparam=uart0, which raspi-config sets (do_serial_hw 0) as
// dtparam=uart0=on.
func uartSetting(pi5 bool) (key string, on, off []string, add string) {
	if pi5 {
		return "dtparam=uart0", []string{"", "on", "1", "true", "yes"}, []string{"off", "0", "false", "no"}, "dtparam=uart0=on"
	}
	return "enable_uart", []string{"1"}, []string{"0"}, "enable_uart=1"
}

// uartValue splits an active config.txt line into the setting's value when
// the line is the UART setting: ok is false for any other line. The dtparam
// form with no value (dtparam=uart0) is the empty value.
func uartValue(l, key string) (val string, ok bool) {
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

// uartEnabled reports whether the header UART is turned on in config.txt
// where it applies to every Pi: before any section or under [all]. The last
// setting wins.
func uartEnabled(b []byte, pi5 bool) bool {
	key, onV, offV, _ := uartSetting(pi5)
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
		if v, ok := uartValue(l, key); ok {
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

// enableUART turns the header UART on for every Pi: an "off" setting that
// applies to all is changed in place, else the line is added at the end
// (see appendUnderAll) after comment.
func enableUART(b []byte, pi5 bool, comment string) ([]byte, bool) {
	if uartEnabled(b, pi5) {
		return b, false
	}
	key, _, offV, add := uartSetting(pi5)
	lines := strings.Split(string(b), "\n")
	all, last := true, "[all]"
	for i, raw := range lines {
		l := configLine(raw)
		if isSection(l) {
			all, last = l == "[all]", l
		} else if v, ok := uartValue(l, key); all && ok && slices.Contains(offV, v) {
			lines[i] = add
		}
	}
	text := strings.Join(lines, "\n")
	if out := []byte(text); uartEnabled(out, pi5) {
		return out, true
	}
	return []byte(appendUnderAll(text, last, comment, []string{add})), true
}
