package helper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const piCmdline = "console=serial0,115200 console=tty1 root=PARTUUID=00000000-02 rootfstype=ext4 fsck.repair=yes rootwait\n"

// sa818Pi is a fake Raspberry Pi: boot files, /proc and /dev. uart adds
// /dev/serial0 (a link to a ttyS0 file), running the console of running.
func sa818Pi(t *testing.T, cmdline, config, running string, uart bool) (*Ops, *fakeRunner, SA818SerialPaths) {
	t.Helper()
	return sa818PiModel(t, "Raspberry Pi Zero 2 W Rev 1.0", cmdline, config, running, uart)
}

func sa818PiModel(t *testing.T, model, cmdline, config, running string, uart bool) (*Ops, *fakeRunner, SA818SerialPaths) {
	t.Helper()
	dir := t.TempDir()
	p := SA818SerialPaths{BootDir: filepath.Join(dir, "boot"), ProcCmdline: filepath.Join(dir, "cmdline"),
		DevDir: filepath.Join(dir, "dev"), Model: filepath.Join(dir, "model")}
	for _, d := range []string{p.BootDir, p.DevDir} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(p.Model, []byte(model+"\x00"), 0o644)
	os.WriteFile(filepath.Join(p.BootDir, "cmdline.txt"), []byte(cmdline), 0o644)
	if config != "" {
		os.WriteFile(filepath.Join(p.BootDir, "config.txt"), []byte(config), 0o644)
	}
	os.WriteFile(p.ProcCmdline, []byte(running), 0o644)
	if uart {
		// The Pi 5's header UART is ttyAMA0 (after dtparam=uart0); its
		// serial0 is the debug UART, ttyAMA10.
		hdr, link := "ttyS0", "ttyS0"
		if strings.Contains(model, "Raspberry Pi 5") {
			hdr, link = "ttyAMA0", "ttyAMA10"
			os.WriteFile(filepath.Join(p.DevDir, link), nil, 0o666)
			os.Symlink(link, filepath.Join(p.DevDir, "serial0"))
		} else {
			os.Symlink(link, filepath.Join(p.DevDir, "serial0"))
		}
		os.WriteFile(filepath.Join(p.DevDir, hdr), nil, 0o666)
		os.Chmod(filepath.Join(p.DevDir, hdr), 0o666)
	}
	f := &fakeRunner{rules: map[string]resp{}}
	o := &Ops{Run: f, SA818Serial: p, LookPath: func(string) (string, error) { return "", errors.New("not found") }}
	return o, f, p
}

func readBoot(t *testing.T, p SA818SerialPaths, name string) string {
	b, err := os.ReadFile(filepath.Join(p.BootDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSA818SerialPrepareFiles(t *testing.T) {
	o, f, p := sa818Pi(t, piCmdline, "dtparam=audio=on\n[pi4]\narm_boost=1\n", piCmdline, false)
	res, err := o.SA818SerialPrepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "files" || len(res.Changes) != 2 || !res.RebootNeeded || len(f.calls) != 0 {
		t.Fatalf("%+v, calls %v", res, f.calls)
	}
	if got := readBoot(t, p, "cmdline.txt"); strings.Contains(got, "serial0") || !strings.HasPrefix(got, "console=tty1 root=") {
		t.Errorf("cmdline.txt = %q", got)
	}
	if got := readBoot(t, p, "config.txt"); !strings.HasSuffix(got, "[pi4]\narm_boost=1\n\n[all]\n# nodespot: the Pi's serial port for the SA818\nenable_uart=1\n") {
		t.Errorf("config.txt = %q", got)
	}
	if got := readBoot(t, p, "cmdline.txt.nodespot-orig"); got != piCmdline {
		t.Errorf("backup = %q", got)
	}
	// Again: nothing to change, but the running system still needs a reboot.
	res, err = o.SA818SerialPrepare(context.Background())
	if err != nil || len(res.Changes) != 0 || !res.RebootNeeded {
		t.Fatalf("second run: %+v, %v", res, err)
	}
	if got := readBoot(t, p, "cmdline.txt.nodespot-orig"); got != piCmdline {
		t.Errorf("backup overwritten: %q", got)
	}
}

func TestSA818SerialPrepareRaspiConfig(t *testing.T) {
	o, f, p := sa818Pi(t, piCmdline, "", piCmdline, false)
	o.LookPath = func(string) (string, error) { return "/usr/bin/raspi-config", nil }
	f.rules["raspi-config nonint do_serial_hw 0"] = resp{}
	f.rules["raspi-config nonint do_serial_cons 1"] = resp{}
	// raspi-config edits the files itself.
	f.hook = func(cmd string) {
		switch cmd {
		case "raspi-config nonint do_serial_hw 0":
			os.WriteFile(filepath.Join(p.BootDir, "config.txt"), []byte("[all]\nenable_uart=1\n"), 0o644)
		case "raspi-config nonint do_serial_cons 1":
			os.WriteFile(filepath.Join(p.BootDir, "cmdline.txt"), []byte("console=tty1 rootwait\n"), 0o644)
		}
	}
	res, err := o.SA818SerialPrepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "raspi-config" || len(res.Changes) != 2 || !res.RebootNeeded || f.called("raspi-config nonint") != 2 {
		t.Fatalf("%+v, calls %v", res, f.calls)
	}
	if _, err := os.Stat(filepath.Join(p.BootDir, "cmdline.txt.nodespot-orig")); err == nil {
		t.Error("the helper edited a file raspi-config had already fixed")
	}
}

func TestSA818SerialPrepareRaspiConfigFails(t *testing.T) {
	o, f, p := sa818Pi(t, piCmdline, "enable_uart=0\n", "console=tty1", true)
	o.LookPath = func(string) (string, error) { return "/usr/bin/raspi-config", nil }
	f.rules["raspi-config nonint"] = resp{code: 1, out: "whiptail: no terminal"}
	res, err := o.SA818SerialPrepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "files" || len(res.Notes) != 1 || len(res.Changes) != 2 {
		t.Fatalf("%+v", res)
	}
	if got := readBoot(t, p, "config.txt"); got != "enable_uart=1\n" {
		t.Errorf("config.txt = %q", got)
	}
}

func TestSA818SerialPrepareNotPi(t *testing.T) {
	o, _, p := sa818Pi(t, piCmdline, "", piCmdline, false)
	os.WriteFile(p.Model, []byte("Some Other Board\x00"), 0o644)
	if _, err := o.SA818SerialPrepare(context.Background()); !errors.Is(err, errSA818NotPi) {
		t.Fatalf("err = %v", err)
	}
	if readBoot(t, p, "cmdline.txt") != piCmdline {
		t.Error("edited off a Pi")
	}
}

func TestSA818SerialCheck(t *testing.T) {
	probes := 0
	answer := func(string) error { probes++; return nil }

	// Not prepared, the console running on the port: reported, never probed.
	o, _, _ := sa818Pi(t, piCmdline, "", piCmdline, true)
	o.SA818Serial.Probe = answer
	c, err := o.SA818SerialCheck(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Pi || !c.Exists || c.Target != "ttyS0" || c.UARTEnabled || !c.ConsoleConfigured || !c.ConsoleRunning ||
		c.Console != "console=serial0,115200" || c.Probed || probes != 0 || c.Ready || len(c.Problems) == 0 {
		t.Fatalf("unprepared: %+v", c)
	}
	// Prepared but not rebooted.
	o, _, _ = sa818Pi(t, "console=tty1\n", "enable_uart=1\n", piCmdline, true)
	o.SA818Serial.Probe = answer
	c, _ = o.SA818SerialCheck(context.Background(), true)
	if !c.Prepared || c.Ready || !c.RebootNeeded || c.Probed || probes != 0 {
		t.Fatalf("before the reboot: %+v", c)
	}
	// Ready: probed only when asked.
	o, _, _ = sa818Pi(t, "console=tty1\n", "enable_uart=1\n", "console=tty1", true)
	o.SA818Serial.Probe = answer
	c, _ = o.SA818SerialCheck(context.Background(), false)
	if !c.Ready || c.RebootNeeded || c.Probed || probes != 0 || !c.NodeAccess {
		t.Fatalf("ready, no probe: %+v", c)
	}
	c, _ = o.SA818SerialCheck(context.Background(), true)
	if !c.Probed || !c.Answered || probes != 1 {
		t.Fatalf("ready, probed: %+v", c)
	}
	o.SA818Serial.Probe = func(string) error { return errors.New("no SA818 answered") }
	c, _ = o.SA818SerialCheck(context.Background(), true)
	if !c.Probed || c.Answered || c.ProbeError == "" {
		t.Fatalf("silent: %+v", c)
	}
	// The UART off.
	o, _, _ = sa818Pi(t, "console=tty1\n", "", "console=tty1", false)
	c, _ = o.SA818SerialCheck(context.Background(), true)
	if c.Exists || c.Ready || c.Probed || !strings.Contains(strings.Join(c.Problems, " "), "turned off") {
		t.Fatalf("UART off: %+v", c)
	}
}

func TestSA818EnableUART(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "# nodespot: the Pi's serial port for the SA818\nenable_uart=1\n"},
		{"enable_uart=1\n", "enable_uart=1\n"},
		{"enable_uart=0 # off\n", "enable_uart=1\n"},
		{"[all]\nenable_uart=1\n", "[all]\nenable_uart=1\n"},
		{"[cm4]\nenable_uart=1\n", "[cm4]\nenable_uart=1\n\n[all]\n# nodespot: the Pi's serial port for the SA818\nenable_uart=1\n"},
		{"dtparam=audio=on", "dtparam=audio=on\n# nodespot: the Pi's serial port for the SA818\nenable_uart=1\n"},
	}
	for _, tc := range tests {
		got, _ := sa818EnableUART([]byte(tc.in), false)
		if string(got) != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
		if !sa818UARTEnabled(got, false) {
			t.Errorf("%q: not enabled after", tc.in)
		}
	}
	out, removed := sa818RemoveConsole([]byte("console=ttyAMA0,115200 console=serial0,9600 console=tty1 quiet\n"))
	if string(out) != "console=tty1 quiet\n" || len(removed) != 2 {
		t.Errorf("remove: %q %v", out, removed)
	}
}

func TestSA818SerialOverSocket(t *testing.T) {
	o, _, _ := sa818Pi(t, "console=tty1\n", "enable_uart=1\n", "console=tty1", true)
	o.SA818Serial.Probe = func(string) error { return nil }
	c, _ := startServer(t, o, PeerUID, []uint32{0, uint32(os.Getuid())})
	got, err := c.SA818SerialCheck(context.Background(), true)
	if err != nil || !got.Answered {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := c.SA818SerialPrepare(context.Background()); err != nil {
		t.Fatal(err)
	}
}

const pi5Model = "Raspberry Pi 5 Model B Rev 1.0"

// On a Pi 5 the header UART is ttyAMA0, turned on by dtparam=uart0 (what
// raspi-config does there), and serial0 is the debug UART, never used.
func TestSA818SerialPrepareFilesPi5(t *testing.T) {
	cmd := "console=ttyAMA10,115200 console=serial0,115200 console=tty1 root=PARTUUID=00000000-02 rootwait\n"
	o, _, p := sa818PiModel(t, pi5Model, cmd, "dtparam=audio=on\nenable_uart=1\n", cmd, false)
	res, err := o.SA818SerialPrepare(context.Background())
	if err != nil || res.Method != "files" || len(res.Changes) != 2 || !res.RebootNeeded {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := readBoot(t, p, "cmdline.txt"); strings.Contains(got, "ttyAMA10") || strings.Contains(got, "serial0") || !strings.HasPrefix(got, "console=tty1 root=") {
		t.Errorf("cmdline.txt = %q", got)
	}
	if got := readBoot(t, p, "config.txt"); got != "dtparam=audio=on\nenable_uart=1\n# nodespot: the Pi's serial port for the SA818\ndtparam=uart0=on\n" {
		t.Errorf("config.txt = %q", got)
	}
	// Again: nothing more to change.
	if res, err = o.SA818SerialPrepare(context.Background()); err != nil || len(res.Changes) != 0 {
		t.Fatalf("second run: %+v, %v", res, err)
	}
}

func TestSA818SerialPrepareRaspiConfigPi5(t *testing.T) {
	o, f, p := sa818PiModel(t, pi5Model, "console=tty1\n", "", "console=tty1", false)
	o.LookPath = func(string) (string, error) { return "/usr/bin/raspi-config", nil }
	f.rules["raspi-config nonint"] = resp{}
	// raspi-config's Pi 5 branch writes dtparam=uart0=on and leaves a
	// debug-UART console it does not know about.
	f.hook = func(cmd string) {
		if cmd == "raspi-config nonint do_serial_hw 0" {
			os.WriteFile(filepath.Join(p.BootDir, "config.txt"), []byte("dtparam=uart0=on\n"), 0o644)
			os.WriteFile(filepath.Join(p.BootDir, "cmdline.txt"), []byte("console=ttyAMA10,115200 console=tty1\n"), 0o644)
		}
	}
	if _, err := o.SA818SerialPrepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readBoot(t, p, "config.txt"); got != "dtparam=uart0=on\n" {
		t.Errorf("config.txt = %q", got)
	}
	if got := readBoot(t, p, "cmdline.txt"); got != "console=tty1\n" {
		t.Errorf("cmdline.txt = %q", got)
	}
}

func TestSA818SerialCheckPi5(t *testing.T) {
	probed := []string{}
	probe := func(p string) error { probed = append(probed, p); return nil }
	// Ready: the header UART, never serial0 (the debug UART).
	o, _, _ := sa818PiModel(t, pi5Model, "console=tty1\n", "dtparam=uart0=on\n", "console=tty1", true)
	o.SA818Serial.Probe = probe
	c, _ := o.SA818SerialCheck(context.Background(), true)
	if !c.Pi5 || !strings.HasSuffix(c.Device, "/ttyAMA0") || c.Target != "ttyAMA0" || !c.UARTEnabled || !c.Prepared || !c.Ready || !c.Answered {
		t.Fatalf("ready: %+v", c)
	}
	if len(probed) != 1 || !strings.HasSuffix(probed[0], "/ttyAMA0") {
		t.Errorf("probed %v", probed)
	}
	// enable_uart=1 alone does not turn the header UART on.
	o, _, _ = sa818PiModel(t, pi5Model, "console=tty1\n", "enable_uart=1\n", "console=tty1", false)
	c, _ = o.SA818SerialCheck(context.Background(), true)
	if c.UARTEnabled || c.Prepared || c.Exists || c.Probed || !strings.HasSuffix(c.Device, "/ttyAMA0") {
		t.Fatalf("enable_uart only: %+v", c)
	}
	// A console on the debug UART (ttyAMA10 or serial0) counts: nothing is sent.
	for _, run := range []string{"console=ttyAMA10,115200 console=tty1", "console=serial0,115200 console=tty1"} {
		probed = nil
		o, _, _ = sa818PiModel(t, pi5Model, "console=tty1\n", "dtparam=uart0=on\n", run, true)
		o.SA818Serial.Probe = probe
		c, _ = o.SA818SerialCheck(context.Background(), true)
		if !c.ConsoleRunning || c.Ready || c.Probed || len(probed) != 0 {
			t.Errorf("%q: %+v, probed %v", run, c, probed)
		}
	}
	// Another Pi still uses serial0 and enable_uart.
	o, _, _ = sa818Pi(t, "console=tty1\n", "enable_uart=1\n", "console=tty1", true)
	if c, _ = o.SA818SerialCheck(context.Background(), false); c.Pi5 || !strings.HasSuffix(c.Device, "/serial0") || !c.Ready {
		t.Errorf("non-Pi 5: %+v", c)
	}
}

func TestSA818EnableUARTPi5(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "# nodespot: the Pi's serial port for the SA818\ndtparam=uart0=on\n"},
		{"enable_uart=1\n", "enable_uart=1\n# nodespot: the Pi's serial port for the SA818\ndtparam=uart0=on\n"},
		{"dtparam=uart0=on\n", "dtparam=uart0=on\n"},
		{"dtparam=uart0\n", "dtparam=uart0\n"},
		{"dtparam=uart0=off # off\n", "dtparam=uart0=on\n"},
		{"dtparam=audio=on\n[pi5]\ndtparam=uart0=on\n", "dtparam=audio=on\n[pi5]\ndtparam=uart0=on\n\n[all]\n# nodespot: the Pi's serial port for the SA818\ndtparam=uart0=on\n"},
	}
	for _, tc := range tests {
		got, _ := sa818EnableUART([]byte(tc.in), true)
		if string(got) != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
		if !sa818UARTEnabled(got, true) {
			t.Errorf("%q: not enabled after", tc.in)
		}
	}
	if sa818UARTEnabled([]byte("enable_uart=1\n"), true) || sa818UARTEnabled([]byte("dtparam=uart0=on\n"), false) {
		t.Error("the Pi 5 and other Pis share a setting")
	}
	out, removed := sa818RemoveConsole([]byte("console=ttyAMA10,115200 console=tty1 quiet\n"))
	if string(out) != "console=tty1 quiet\n" || len(removed) != 1 {
		t.Errorf("remove: %q %v", out, removed)
	}
}
